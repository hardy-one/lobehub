package steerqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// QueueTTLSeconds matches QUEUE_TTL_SECONDS = 24h in apps/server/src/services/redis/steerQueue.ts.
	QueueTTLSeconds = 24 * 60 * 60
	// QueueTTL is the queue expiry duration.
	QueueTTL = time.Duration(QueueTTLSeconds) * time.Second
	// ProcessingLease matches PROCESSING_LEASE_MS = 5min in steerQueue.ts.
	ProcessingLease = 5 * time.Minute
	// MaxEntries matches STEER_QUEUE_MAX_ENTRIES = 20 in steerQueue.ts.
	MaxEntries = 20

	unboundMarker = "*"
	heldPrefix    = "="
)

// Scope identifies one user's steer queue on a topic spine or thread.
type Scope struct {
	UserID   string
	TopicID  string
	ThreadID string
}

// Entry is the base wire shape of a queued follow-up (mirrors SteerQueueEntry).
// Arbitrary caller fields can be carried via Raw or typed generic helpers.
type Entry struct {
	ID        string `json:"id"`
	CreatedAt int64  `json:"createdAt"`
	JoinOnly  bool   `json:"joinOnly,omitempty"`
	// Raw optionally holds the full JSON object when preserving custom caller fields.
	// When set during Append, Raw is written verbatim as the JSON body; when empty,
	// Entry itself is marshaled.
	Raw json.RawMessage `json:"-"`
}

// AppendStatus classifies the outcome of Append.
type AppendStatus string

const (
	AppendQueued      AppendStatus = "queued"
	AppendFull        AppendStatus = "full"
	AppendTaken       AppendStatus = "taken"
	AppendNotStored   AppendStatus = "notStored"
	AppendUnavailable AppendStatus = "unavailable"
)

// AppendResult is returned by Append.
type AppendResult struct {
	Status AppendStatus
	// Length is set when Status == AppendQueued.
	Length int
}

// EntryState mirrors SteerQueueEntryState.
type EntryState string

const (
	EntryStateAbsent     EntryState = "absent"
	EntryStateDelivering EntryState = "delivering"
	EntryStateQueued     EntryState = "queued"
	EntryStateRemoved    EntryState = "removed"
	EntryStateTaken      EntryState = "taken"
)

// DrainOptions configures Drain.
type DrainOptions struct {
	// IncludeJoinOnly defaults to true when nil (matching `{ joinOnly = true }`).
	IncludeJoinOnly *bool
}

// BoundOperationsResult is returned by BoundOperations.
type BoundOperationsResult struct {
	OperationIDs []string
	Total        int
}

// SnapshotResult holds atomically read waiting and delivering entries.
type SnapshotResult struct {
	Waiting    []Entry
	Delivering []Entry
}

// WriteUnknownError mirrors SteerQueueWriteUnknownError.
type WriteUnknownError struct {
	Cause error
}

func (e *WriteUnknownError) Error() string {
	return "the follow-up may or may not have been queued; retry with the same id"
}

func (e *WriteUnknownError) Unwrap() error { return e.Cause }

// UnavailableError mirrors SteerQueueUnavailableError.
type UnavailableError struct {
	Action string
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("redis is unavailable to %s", e.Action)
}

const luaHelpers = `
local SEP = string.char(30)
local function header(item)
  local nl = string.find(item, '\n', 1, true)
  if not nl then return nil, nil end
  local head = string.sub(item, 1, nl - 1)
  local tab = string.find(head, '\t', 1, true)
  if not tab then return nil, nil end
  return string.sub(head, 1, tab - 1), string.sub(head, tab + 1)
end
local function takes(item, op)
  local _, behind = header(item)
  return behind == op or behind == '*' or behind == '=' .. op
end
local function held(behind)
  return behind ~= nil and string.sub(behind, 1, 1) == '='
end
local function unbind(item)
  local id, behind = header(item)
  if held(behind) then return item end
  local nl = string.find(item, '\n', 1, true)
  return id .. '\t*' .. string.sub(item, nl)
end
local function splitBatch(batch)
  local parts = {}
  local from = 1
  while true do
    local at = string.find(batch, SEP, from, true)
    if not at then
      table.insert(parts, string.sub(batch, from))
      break
    end
    table.insert(parts, string.sub(batch, from, at - 1))
    from = at + 1
  end
  local expiry = tonumber(table.remove(parts, 1))
  return expiry, parts
end
local function joinBatch(expiry, items)
  return tostring(expiry) .. SEP .. table.concat(items, SEP)
end
local function pushFront(qkey, items)
  if #items == 0 then return end
  for i = #items, 1, -1 do redis.call('LPUSH', qkey, unbind(items[i])) end
  redis.call('EXPIRE', qkey, 86400)
end
local function reclaimLapsed(qkey, pkey, now)
  local all = redis.call('HGETALL', pkey)
  for i = 1, #all, 2 do
    local expiry, items = splitBatch(all[i + 1])
    if expiry <= now then
      pushFront(qkey, items)
      redis.call('HDEL', pkey, all[i])
    end
  end
end
local function inFlight(pkey)
  local n = 0
  for _, batch in ipairs(redis.call('HVALS', pkey)) do
    local _, items = splitBatch(batch)
    n = n + #items
  end
  return n
end
`

var (
	appendScript = platformredis.NewScript(luaHelpers + `
if redis.call('SISMEMBER', KEYS[2], ARGV[1]) == 1 then return -2 end
local items = redis.call('LRANGE', KEYS[1], 0, -1)
for _, item in ipairs(items) do
  local id = header(item)
  if id == ARGV[1] then return #items end
end
if #items + inFlight(KEYS[3]) >= tonumber(ARGV[4]) then return -1 end
local length = redis.call('RPUSH', KEYS[1], ARGV[2])
redis.call('EXPIRE', KEYS[1], ARGV[3])
return length
`)

	listScript = platformredis.NewScript(`return redis.call('LRANGE', KEYS[1], 0, -1)`)

	inFlightScript = platformredis.NewScript(luaHelpers + `
return inFlight(KEYS[1])
`)

	snapshotScript = platformredis.NewScript(luaHelpers + `
reclaimLapsed(KEYS[1], KEYS[2], tonumber(ARGV[1]))
local delivering = {}
for _, batch in ipairs(redis.call('HVALS', KEYS[2])) do
  local _, items = splitBatch(batch)
  for _, item in ipairs(items) do table.insert(delivering, item) end
end
return { redis.call('LRANGE', KEYS[1], 0, -1), delivering }
`)

	entryStateScript = platformredis.NewScript(luaHelpers + `
reclaimLapsed(KEYS[1], KEYS[3], tonumber(ARGV[3]))
for _, item in ipairs(redis.call('LRANGE', KEYS[1], 0, -1)) do
  if header(item) == ARGV[1] then
    if ARGV[2] == 'remove' then
      redis.call('LREM', KEYS[1], 1, item)
      return 'removed'
    end
    return 'queued'
  end
end
for _, batch in ipairs(redis.call('HVALS', KEYS[3])) do
  local _, items = splitBatch(batch)
  for _, item in ipairs(items) do
    if header(item) == ARGV[1] then return 'delivering' end
  end
end
if redis.call('SISMEMBER', KEYS[2], ARGV[1]) == 1 then return 'taken' end
return 'absent'
`)

	lengthScript = platformredis.NewScript(luaHelpers + `
local count = 0
for _, item in ipairs(redis.call('LRANGE', KEYS[1], 0, -1)) do
  if takes(item, ARGV[1]) then count = count + 1 end
end
for _, batch in ipairs(redis.call('HVALS', KEYS[2])) do
  local expiry, items = splitBatch(batch)
  if expiry <= tonumber(ARGV[2]) then
    for _, item in ipairs(items) do
      local _, behind = header(item)
      if not held(behind) or takes(item, ARGV[1]) then count = count + 1 end
    end
  end
end
return count
`)

	peekScript = platformredis.NewScript(luaHelpers + `
local items = {}
for _, batch in ipairs(redis.call('HVALS', KEYS[2])) do
  local expiry, batchItems = splitBatch(batch)
  if expiry <= tonumber(ARGV[2]) then
    local front = {}
    for _, item in ipairs(batchItems) do
      local _, behind = header(item)
      if not held(behind) or takes(item, ARGV[1]) then table.insert(front, item) end
    end
    for _, item in ipairs(items) do table.insert(front, item) end
    items = front
  end
end
for _, item in ipairs(redis.call('LRANGE', KEYS[1], 0, -1)) do
  if takes(item, ARGV[1]) then table.insert(items, item) end
end
return items
`)

	removeScript = platformredis.NewScript(luaHelpers + `
for _, item in ipairs(redis.call('LRANGE', KEYS[1], 0, -1)) do
  local id = header(item)
  if id == ARGV[1] then return redis.call('LREM', KEYS[1], 1, item) end
end
return 0
`)

	drainScript = platformredis.NewScript(luaHelpers + `
local now = tonumber(ARGV[3])
local withHeld = ARGV[6] == '1'
reclaimLapsed(KEYS[1], KEYS[3], now)
local existing = redis.call('HGET', KEYS[3], ARGV[2])
if existing then
  local _, items = splitBatch(existing)
  return items
end
local ended = {}
for i = 7, #ARGV do ended[ARGV[i]] = true end
local taken = {}
local kept = {}
for _, item in ipairs(redis.call('LRANGE', KEYS[1], 0, -1)) do
  local id, behind = header(item)
  local owned
  if held(behind) then
    owned = withHeld and behind == '=' .. ARGV[1]
  else
    owned = takes(item, ARGV[1]) or (behind and ended[behind])
  end
  if owned then
    table.insert(taken, item)
    if id then redis.call('SADD', KEYS[2], id) end
  else
    table.insert(kept, item)
  end
end
if #taken == 0 then return taken end
redis.call('HSET', KEYS[3], ARGV[2], joinBatch(now + tonumber(ARGV[4]), taken))
redis.call('EXPIRE', KEYS[3], ARGV[5])
redis.call('EXPIRE', KEYS[2], ARGV[5])
local ttl = redis.call('TTL', KEYS[1])
redis.call('DEL', KEYS[1])
if #kept > 0 then
  redis.call('RPUSH', KEYS[1], unpack(kept))
  redis.call('EXPIRE', KEYS[1], ttl > 0 and ttl or ARGV[5])
end
return taken
`)

	settleScript = platformredis.NewScript(luaHelpers + `
local batch = redis.call('HGET', KEYS[2], ARGV[1])
if not batch then return 0 end
local back = {}
for i = 3, #ARGV do back[ARGV[i]] = true end
local expiry, items = splitBatch(batch)
local returned = {}
local kept = {}
for _, item in ipairs(items) do
  local id = header(item)
  if #ARGV >= 3 and back[id] then table.insert(returned, item) else table.insert(kept, item) end
end
if #returned > 0 then
  pushFront(KEYS[1], returned)
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
if #ARGV < 3 or #kept == 0 then
  redis.call('HDEL', KEYS[2], ARGV[1])
else
  redis.call('HSET', KEYS[2], ARGV[1], joinBatch(expiry, kept))
end
return #returned
`)

	renewScript = platformredis.NewScript(luaHelpers + `
local batch = redis.call('HGET', KEYS[1], ARGV[1])
if not batch then return 0 end
local _, items = splitBatch(batch)
redis.call('HSET', KEYS[1], ARGV[1], joinBatch(tonumber(ARGV[2]), items))
redis.call('EXPIRE', KEYS[1], ARGV[3])
return 1
`)
)

func threadSegment(threadID string) string {
	if threadID == "" {
		return "main"
	}
	return threadID
}

// FollowUpsKey returns `follow_ups:v1:{userId}:{topicId}:{threadId|main}`.
func FollowUpsKey(scope Scope) string {
	return "follow_ups:v1:" + scope.UserID + ":" + scope.TopicID + ":" + threadSegment(scope.ThreadID)
}

// TakenFollowUpsKey returns `follow_ups_taken:v1:{userId}:{topicId}:{threadId|main}`.
func TakenFollowUpsKey(scope Scope) string {
	return "follow_ups_taken:v1:" + scope.UserID + ":" + scope.TopicID + ":" + threadSegment(scope.ThreadID)
}

// DrainedFollowUpsKey returns `follow_ups_drained:v1:{userId}:{topicId}:{threadId|main}`.
func DrainedFollowUpsKey(scope Scope) string {
	return "follow_ups_drained:v1:" + scope.UserID + ":" + scope.TopicID + ":" + threadSegment(scope.ThreadID)
}

// HeteroDeliveriesKey returns `hetero_deliveries:v1:{operationId}`.
func HeteroDeliveriesKey(operationID string) string {
	return "hetero_deliveries:v1:" + operationID
}

// SealedRunKey returns `sealed_run:v1:{operationId}`.
func SealedRunKey(operationID string) string {
	return "sealed_run:v1:" + operationID
}

// Store implements the steerQueue Redis domain (apps/server/src/services/redis/steerQueue.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a steerQueue Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

func encodeEntry(entry Entry, operationID string) (string, error) {
	body := entry.Raw
	if len(body) == 0 {
		b, err := json.Marshal(entry)
		if err != nil {
			return "", err
		}
		body = b
	}
	prefix := ""
	if entry.JoinOnly {
		prefix = heldPrefix
	}
	return entry.ID + "\t" + prefix + operationID + "\n" + string(body), nil
}

func parseEntries(raw any) []Entry {
	items, ok := raw.([]any)
	if !ok {
		return []Entry{}
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		s, ok := it.(string)
		if !ok {
			continue
		}
		nl := strings.IndexByte(s, '\n')
		if nl < 0 {
			continue
		}
		body := s[nl+1:]
		var e Entry
		if err := json.Unmarshal([]byte(body), &e); err != nil {
			continue
		}
		e.Raw = json.RawMessage(body)
		out = append(out, e)
	}
	return out
}

func behindOf(item string) (string, bool) {
	nl := strings.IndexByte(item, '\n')
	if nl < 0 {
		nl = 0
	}
	head := item[:nl]
	tab := strings.IndexByte(head, '\t')
	if tab < 0 {
		return "", false
	}
	return head[tab+1:], true
}

// Append adds entry at the tail behind operationID. Idempotent by entry.ID.
// Mirrors steerQueue.append in steerQueue.ts:455-489.
func (s *Store) Append(ctx context.Context, scope Scope, entry Entry, operationID string) (AppendResult, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return AppendResult{Status: AppendUnavailable}, nil
	}

	encoded, err := encodeEntry(entry, operationID)
	if err != nil {
		return AppendResult{}, err
	}

	qKey := FollowUpsKey(scope)
	raw, err := client.EvalScript(
		ctx,
		appendScript,
		[]string{qKey, TakenFollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		entry.ID,
		encoded,
		QueueTTLSeconds,
		MaxEntries,
	)
	if err != nil {
		// Mirror TS take-back on command failure via the SAME client.
		remRaw, remErr := client.EvalScript(ctx, removeScript, []string{qKey}, entry.ID)
		if remErr != nil {
			return AppendResult{}, &WriteUnknownError{Cause: err}
		}
		if toInt(remRaw) == 0 {
			return AppendResult{}, &WriteUnknownError{Cause: err}
		}
		return AppendResult{Status: AppendNotStored}, nil
	}

	length := toInt(raw)
	if length == -2 {
		return AppendResult{Status: AppendTaken}, nil
	}
	if length < 0 {
		return AppendResult{Status: AppendFull}, nil
	}
	return AppendResult{Status: AppendQueued, Length: length}, nil
}

// Drain moves entries owned by operationID into a drained batch under drainID.
// Mirrors steerQueue.drain in steerQueue.ts:503-529.
func (s *Store) Drain(
	ctx context.Context,
	scope Scope,
	operationID string,
	endedOperationIDs []string,
	drainID string,
	opts ...DrainOptions,
) ([]Entry, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return nil, &UnavailableError{Action: "drain queued follow-ups"}
	}

	withHeld := "1"
	if len(opts) > 0 && opts[0].IncludeJoinOnly != nil && !*opts[0].IncludeJoinOnly {
		withHeld = "0"
	}

	args := make([]any, 0, 6+len(endedOperationIDs))
	args = append(args,
		operationID,
		drainID,
		s.mgr.Clock().Now().UnixMilli(),
		ProcessingLease.Milliseconds(),
		QueueTTLSeconds,
		withHeld,
	)
	for _, id := range endedOperationIDs {
		args = append(args, id)
	}

	raw, err := client.EvalScript(
		ctx,
		drainScript,
		[]string{FollowUpsKey(scope), TakenFollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		args...,
	)
	if err != nil {
		return nil, err
	}
	return parseEntries(raw), nil
}

// Settle acknowledges a drained batch, optionally returning returnIDs to the queue head.
// Mirrors steerQueue.settle in steerQueue.ts:539-552.
func (s *Store) Settle(ctx context.Context, scope Scope, drainID string, returnIDs ...string) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return &UnavailableError{Action: "settle queued follow-ups"}
	}

	args := make([]any, 0, 2+len(returnIDs))
	args = append(args, drainID, QueueTTLSeconds)
	for _, id := range returnIDs {
		args = append(args, id)
	}

	_, err := client.EvalScript(
		ctx,
		settleScript,
		[]string{FollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		args...,
	)
	return err
}

// Renew extends a drained batch's lease. Returns false when the batch no longer exists.
// Mirrors steerQueue.renew in steerQueue.ts:561-574.
func (s *Store) Renew(ctx context.Context, scope Scope, drainID string) (bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return false, &UnavailableError{Action: "renew queued follow-ups"}
	}

	raw, err := client.EvalScript(
		ctx,
		renewScript,
		[]string{DrainedFollowUpsKey(scope)},
		drainID,
		s.mgr.Clock().Now().UnixMilli()+ProcessingLease.Milliseconds(),
		QueueTTLSeconds,
	)
	if err != nil {
		return false, err
	}
	return toInt(raw) == 1, nil
}

// PutHeteroDelivery records a follow-up taken by a heterogeneous run.
func (s *Store) PutHeteroDelivery(ctx context.Context, operationID, messageID string, delivery any) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return &UnavailableError{Action: "record a delivered follow-up"}
	}

	encoded, err := json.Marshal(delivery)
	if err != nil {
		return err
	}
	key := HeteroDeliveriesKey(operationID)
	if _, err := client.HSet(ctx, key, messageID, string(encoded)); err != nil {
		return err
	}
	_, err = client.Expire(ctx, key, QueueTTL)
	return err
}

// ListHeteroDeliveries reads all unsettled hetero delivery records for operationID.
func (s *Store) ListHeteroDeliveries(ctx context.Context, operationID string) (map[string]json.RawMessage, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return nil, &UnavailableError{Action: "read delivered follow-ups"}
	}

	raw, err := client.HGetAll(ctx, HeteroDeliveriesKey(operationID))
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		if !json.Valid([]byte(v)) {
			return nil, fmt.Errorf("invalid hetero delivery JSON for %q", k)
		}
		out[k] = json.RawMessage(v)
	}
	return out, nil
}

// RemoveHeteroDelivery drops one delivery record once settled.
func (s *Store) RemoveHeteroDelivery(ctx context.Context, operationID, messageID string) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return &UnavailableError{Action: "settle a delivered follow-up"}
	}
	_, err := client.HDel(ctx, HeteroDeliveriesKey(operationID), messageID)
	return err
}

// BoundOperations returns distinct non-held bound operation IDs and total waiting+inFlight count.
func (s *Store) BoundOperations(ctx context.Context, scope Scope) (BoundOperationsResult, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return BoundOperationsResult{}, &UnavailableError{Action: "read queued follow-ups"}
	}

	raw, err := client.EvalScript(ctx, listScript, []string{FollowUpsKey(scope)})
	if err != nil {
		return BoundOperationsResult{}, err
	}

	var items []string
	if arr, ok := raw.([]any); ok {
		for _, el := range arr {
			if str, ok := el.(string); ok {
				items = append(items, str)
			}
		}
	}

	seen := make(map[string]struct{})
	opIDs := make([]string, 0)
	for _, item := range items {
		if behind, ok := behindOf(item); ok && behind != "" && behind != unboundMarker && !strings.HasPrefix(behind, heldPrefix) {
			if _, exists := seen[behind]; !exists {
				seen[behind] = struct{}{}
				opIDs = append(opIDs, behind)
			}
		}
	}

	drainedRaw, err := client.EvalScript(ctx, inFlightScript, []string{DrainedFollowUpsKey(scope)})
	if err != nil {
		return BoundOperationsResult{}, err
	}

	return BoundOperationsResult{
		OperationIDs: opIDs,
		Total:        len(items) + toInt(drainedRaw),
	}, nil
}

// Seal marks operationID as past its last queue read.
func (s *Store) Seal(ctx context.Context, operationID string) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return &UnavailableError{Action: "seal a run"}
	}
	return client.Set(ctx, SealedRunKey(operationID), "1", QueueTTL)
}

// Unseal removes the sealed marker for operationID.
func (s *Store) Unseal(ctx context.Context, operationID string) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return &UnavailableError{Action: "unseal a run"}
	}
	_, err := client.Del(ctx, SealedRunKey(operationID))
	return err
}

// IsSealed reports whether operationID is sealed.
// Returns (false, false, nil) when Redis is unavailable (matching TS `undefined`).
func (s *Store) IsSealed(ctx context.Context, operationID string) (sealed bool, known bool, err error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return false, false, nil
	}
	_, exists, err := client.Get(ctx, SealedRunKey(operationID))
	if err != nil {
		return false, false, err
	}
	return exists, true, nil
}

// Length returns the number of entries operationID would take (0 without Redis).
func (s *Store) Length(ctx context.Context, scope Scope, operationID string) (int, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return 0, nil
	}
	raw, err := client.EvalScript(
		ctx,
		lengthScript,
		[]string{FollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		operationID,
		s.mgr.Clock().Now().UnixMilli(),
	)
	if err != nil {
		return 0, err
	}
	return toInt(raw), nil
}

// Peek returns the entries operationID would take in drain order without taking them ([] without Redis).
func (s *Store) Peek(ctx context.Context, scope Scope, operationID string) ([]Entry, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return []Entry{}, nil
	}
	raw, err := client.EvalScript(
		ctx,
		peekScript,
		[]string{FollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		operationID,
		s.mgr.Clock().Now().UnixMilli(),
	)
	if err != nil {
		return nil, err
	}
	return parseEntries(raw), nil
}

// List returns all waiting entries on the surface, oldest first ([] without Redis).
func (s *Store) List(ctx context.Context, scope Scope) ([]Entry, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return []Entry{}, nil
	}
	raw, err := client.EvalScript(ctx, listScript, []string{FollowUpsKey(scope)})
	if err != nil {
		return nil, err
	}
	return parseEntries(raw), nil
}

// Snapshot atomically reads waiting and delivering entries, reclaiming lapsed batches first.
func (s *Store) Snapshot(ctx context.Context, scope Scope) (SnapshotResult, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return SnapshotResult{}, &UnavailableError{Action: "read queued follow-ups"}
	}
	raw, err := client.EvalScript(
		ctx,
		snapshotScript,
		[]string{FollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		s.mgr.Clock().Now().UnixMilli(),
	)
	if err != nil {
		return SnapshotResult{}, err
	}
	pair, ok := raw.([]any)
	if !ok || len(pair) < 2 {
		return SnapshotResult{Waiting: []Entry{}, Delivering: []Entry{}}, nil
	}
	return SnapshotResult{
		Waiting:    parseEntries(pair[0]),
		Delivering: parseEntries(pair[1]),
	}, nil
}

// EntryState inspects one entry's state and optionally removes it if still waiting.
// Returns ("", false, nil) when Redis is unavailable (matching TS `undefined`).
func (s *Store) EntryState(ctx context.Context, scope Scope, id string, remove bool) (EntryState, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return "", false, nil
	}
	mode := "peek"
	if remove {
		mode = "remove"
	}
	raw, err := client.EvalScript(
		ctx,
		entryStateScript,
		[]string{FollowUpsKey(scope), TakenFollowUpsKey(scope), DrainedFollowUpsKey(scope)},
		id,
		mode,
		s.mgr.Clock().Now().UnixMilli(),
	)
	if err != nil {
		return "", false, err
	}
	str, ok := raw.(string)
	if !ok {
		return "", false, errors.New("unexpected entryState reply")
	}
	return EntryState(str), true, nil
}

// Remove deletes one waiting entry by id. Returns false when missing, taken, or without Redis.
func (s *Store) Remove(ctx context.Context, scope Scope, id string) (bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return false, nil
	}
	raw, err := client.EvalScript(ctx, removeScript, []string{FollowUpsKey(scope)}, id)
	if err != nil {
		return false, err
	}
	return toInt(raw) > 0, nil
}

func toInt(v any) int {
	switch n := v.(type) {
	case int64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	default:
		return 0
	}
}
