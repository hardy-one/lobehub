package heterocontrol

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// KeyTTLSeconds matches KEY_TTL_SECONDS = 60 * 60 in apps/server/src/services/redis/heteroControl.ts.
	KeyTTLSeconds = 60 * 60
	// MaxTTL matches HETERO_CONTROL_MAX_TTL_MS = 10min in heteroControl.ts.
	MaxTTL = 10 * time.Minute
)

var (
	// ErrUnavailableEnqueue is returned when Redis is unavailable during Enqueue.
	ErrUnavailableEnqueue = errors.New("redis is unavailable to queue a control message")
	// ErrUnavailableReport is returned when Redis is unavailable during Report.
	ErrUnavailableReport = errors.New("redis is unavailable to record a control result")
)

// Message mirrors HeteroControlMessage in heteroControl.ts.
type Message struct {
	Command   string          `json:"command"`
	CreatedAt int64           `json:"createdAt"`
	ID        string          `json:"id"`
	Params    json.RawMessage `json:"params"`
}

// Status mirrors HeteroControlStatus.
type Status string

const (
	StatusPending     Status = "pending"
	StatusClaimed     Status = "claimed"
	StatusExpired     Status = "expired"
	StatusOK          Status = "ok"
	StatusUnsupported Status = "unsupported"
	StatusError       Status = "error"
)

// Report mirrors HeteroControlReport (`ok` | `unsupported` | `error`).
type Report struct {
	Status Status          `json:"status"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// State mirrors HeteroControlState.
type State struct {
	Status Status          `json:"status"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// ReportOutcome mirrors HeteroControlReportOutcome.
type ReportOutcome string

const (
	ReportRecorded    ReportOutcome = "recorded"
	ReportAbsent      ReportOutcome = "absent"
	ReportPending     ReportOutcome = "pending"
	ReportExpired     ReportOutcome = "expired"
	ReportOK          ReportOutcome = "ok"
	ReportUnsupported ReportOutcome = "unsupported"
	ReportError       ReportOutcome = "error"
)

const luaHelpers = `
local function header(value)
  local nl = string.find(value, '\n', 1, true)
  if not nl then return nil, nil end
  local head = string.sub(value, 1, nl - 1)
  local tab = string.find(head, '\t', 1, true)
  if not tab then return nil, nil end
  return string.sub(head, 1, tab - 1), string.sub(head, tab + 1)
end
local function stateOf(status, expiry, payload)
  return status .. '\t' .. expiry .. '\n' .. (payload or '')
end
`

var (
	enqueueScript = platformredis.NewScript(luaHelpers + `
redis.call('HSET', KEYS[2], ARGV[1], stateOf('pending', ARGV[2]))
redis.call('RPUSH', KEYS[1], ARGV[3])
redis.call('EXPIRE', KEYS[1], ARGV[4])
redis.call('EXPIRE', KEYS[2], ARGV[4])
return 1
`)

	claimScript = platformredis.NewScript(luaHelpers + `
local now = tonumber(ARGV[1])
while true do
  local item = redis.call('LPOP', KEYS[1])
  if not item then return false end
  local id, expiry = header(item)
  local state = id and redis.call('HGET', KEYS[2], id)
  if state then
    local status = header(state)
    if status == 'pending' then
      if tonumber(expiry) <= now then
        redis.call('HSET', KEYS[2], id, stateOf('expired', expiry))
      else
        redis.call('HSET', KEYS[2], id, stateOf('claimed', expiry))
        redis.call('EXPIRE', KEYS[2], ARGV[2])
        return item
      end
    end
  end
end
`)

	readScript = platformredis.NewScript(luaHelpers + `
local state = redis.call('HGET', KEYS[1], ARGV[1])
if not state then return false end
local status, expiry = header(state)
if status == 'pending' and tonumber(expiry) <= tonumber(ARGV[2]) then
  state = stateOf('expired', expiry)
  redis.call('HSET', KEYS[1], ARGV[1], state)
end
return state
`)

	reportScript = platformredis.NewScript(luaHelpers + `
local state = redis.call('HGET', KEYS[1], ARGV[1])
if not state then return 'absent' end
local status, expiry = header(state)
if status ~= 'claimed' then return status end
redis.call('HSET', KEYS[1], ARGV[1], stateOf(ARGV[2], expiry, ARGV[3]))
redis.call('EXPIRE', KEYS[1], ARGV[4])
return 'recorded'
`)
)

// QueueKey builds `hetero_control:v1:{operationId}` under scope agentSteer.
func QueueKey(operationID string) string {
	return "hetero_control:v1:" + operationID
}

// StateKey builds `hetero_control_state:v1:{operationId}` under scope agentSteer.
func StateKey(operationID string) string {
	return "hetero_control_state:v1:" + operationID
}

// Store implements the heteroControl Redis domain (apps/server/src/services/redis/heteroControl.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a heteroControl Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Enqueue queues message for operationID with expiration timestamp expiresAtMs (epoch ms).
// Returns ErrUnavailableEnqueue when Redis is unavailable.
func (s *Store) Enqueue(ctx context.Context, operationID string, msg Message, expiresAtMs int64) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return ErrUnavailableEnqueue
	}

	encoded, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	item := msg.ID + "\t" + formatInt64(expiresAtMs) + "\n" + string(encoded)

	_, err = client.EvalScript(
		ctx,
		enqueueScript,
		[]string{QueueKey(operationID), StateKey(operationID)},
		msg.ID,
		expiresAtMs,
		item,
		KeyTTLSeconds,
	)
	return err
}

// Claim atomically pops the oldest pending, unexpired message and marks it claimed.
// Returns (nil, nil) when none is pending or Redis is unavailable.
func (s *Store) Claim(ctx context.Context, operationID string) (*Message, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return nil, nil
	}

	raw, err := client.EvalScript(
		ctx,
		claimScript,
		[]string{QueueKey(operationID), StateKey(operationID)},
		s.mgr.Clock().Now().UnixMilli(),
		KeyTTLSeconds,
	)
	if err != nil {
		return nil, err
	}
	str, ok := raw.(string)
	if !ok {
		return nil, nil
	}

	var msg Message
	if err := json.Unmarshal([]byte(bodyOf(str)), &msg); err != nil {
		return nil, nil
	}
	return &msg, nil
}

// Report stores the first result for a claimed control message.
// Returns ErrUnavailableReport when Redis is unavailable.
func (s *Store) Report(ctx context.Context, operationID, id string, report Report) (ReportOutcome, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return "", ErrUnavailableReport
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		return "", err
	}

	raw, err := client.EvalScript(
		ctx,
		reportScript,
		[]string{StateKey(operationID)},
		id,
		string(report.Status),
		string(encoded),
		KeyTTLSeconds,
	)
	if err != nil {
		return "", err
	}
	if str, ok := raw.(string); ok {
		return ReportOutcome(str), nil
	}
	return "", nil
}

// Read returns a message's current state (lazily expiring overdue pending messages).
// Returns (nil, nil) when unknown or Redis is unavailable.
func (s *Store) Read(ctx context.Context, operationID, id string) (*State, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return nil, nil
	}

	raw, err := client.EvalScript(
		ctx,
		readScript,
		[]string{StateKey(operationID)},
		id,
		s.mgr.Clock().Now().UnixMilli(),
	)
	if err != nil {
		return nil, err
	}
	return parseState(raw), nil
}

func bodyOf(value string) string {
	idx := strings.IndexByte(value, '\n')
	if idx < 0 {
		return ""
	}
	return value[idx+1:]
}

func parseState(raw any) *State {
	str, ok := raw.(string)
	if !ok {
		return nil
	}
	nl := strings.IndexByte(str, '\n')
	if nl < 0 {
		nl = 0
	}
	head := str[:nl]
	tab := strings.IndexByte(head, '\t')
	if tab < 0 {
		tab = 0
	}
	status := Status(head[:tab])
	switch status {
	case StatusPending, StatusClaimed, StatusExpired:
		return &State{Status: status}
	case StatusOK, StatusUnsupported, StatusError:
		var parsed State
		if err := json.Unmarshal([]byte(bodyOf(str)), &parsed); err != nil {
			if status == StatusError {
				return &State{Status: StatusError, Error: "Unreadable report"}
			}
			return &State{Status: status}
		}
		if parsed.Status == "" {
			parsed.Status = status
		}
		return &parsed
	default:
		return nil
	}
}

func formatInt64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
