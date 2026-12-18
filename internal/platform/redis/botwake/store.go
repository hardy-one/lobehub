package botwake

import (
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	ChannelTTLSeconds         = 24 * 60 * 60
	SchedulerTTLSeconds       = 24 * 60 * 60
	ClassifierCallsTTLSeconds = 2 * 60 * 60
	InitiationTTLSeconds      = 30 * 60
	// EditWakeWindowSeconds matches EDIT_WAKE_WINDOW_SECONDS = 30min in botWake.ts.
	EditWakeWindowSeconds      = 30 * 60
	ConversationLogTTLSeconds  = 3 * 24 * 60 * 60
	ConversationLogMaxLines    = 200
	channelReadConcurrency     = 5
	rememberMessagesConcurrent = 4

	LockTTL      = 3000 * time.Millisecond
	LockAttempts = 25
	LockRetry    = 30 * time.Millisecond
)

// ChannelFields mirrors BotWakeChannelFields in apps/server/src/services/redis/botWake.ts.
type ChannelFields struct {
	BotLastSpokeAt   *int64
	FollowupAuthorID *string
	FollowupUntil    *int64
	OwnerLastSpokeAt *int64
	SilentWakes      int64
	StandDownUntil   *int64
}

// ConversationLine mirrors WakeConversationLine in conversationWake/types.ts.
// Field order matches serializeLine() in conversationWake/conversation.ts:54-62
// (`at`, `authorId`, `authorName`, `id`, `isBot`, `text`) so two bots seeing the
// same message serialize identically and collapse into one sorted-set member.
type ConversationLine struct {
	At         int64   `json:"at"`
	AuthorID   *string `json:"authorId,omitempty"`
	AuthorName *string `json:"authorName,omitempty"`
	ID         string  `json:"id"`
	IsBot      bool    `json:"isBot"`
	Text       string  `json:"text"`
}

// SerializeLine encodes line with fixed key order matching conversationWake/conversation.ts:54-62.
func SerializeLine(line ConversationLine) (string, error) {
	b, err := json.Marshal(line)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ParseLine validates and parses a stored conversation log line, mirroring parseLine() in
// conversationWake/conversation.ts:67-88.
func ParseLine(raw string) (ConversationLine, bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
		return ConversationLine{}, false
	}
	id, okID := m["id"].(string)
	atFloat, okAt := m["at"].(float64)
	text, okText := m["text"].(string)
	isBot, okBot := m["isBot"].(bool)
	if !okID || !okAt || math.IsNaN(atFloat) || math.IsInf(atFloat, 0) || !okText || !okBot {
		return ConversationLine{}, false
	}

	line := ConversationLine{
		At:    int64(atFloat),
		ID:    id,
		IsBot: isBot,
		Text:  text,
	}
	if rawAuthorID, exists := m["authorId"]; exists && rawAuthorID != nil {
		s, ok := rawAuthorID.(string)
		if !ok {
			return ConversationLine{}, false
		}
		line.AuthorID = &s
	}
	if rawAuthorName, exists := m["authorName"]; exists && rawAuthorName != nil {
		s, ok := rawAuthorName.(string)
		if !ok {
			return ConversationLine{}, false
		}
		line.AuthorName = &s
	}
	return line, true
}

// MergeChannelFields merges states across channel/thread keys, matching mergeBotWakeChannelFields.
func MergeChannelFields(fields []ChannelFields) ChannelFields {
	var out ChannelFields
	var maxFollowup *int64
	var windowOwner *ChannelFields

	for i := range fields {
		f := &fields[i]
		if f.BotLastSpokeAt != nil && (out.BotLastSpokeAt == nil || *f.BotLastSpokeAt > *out.BotLastSpokeAt) {
			v := *f.BotLastSpokeAt
			out.BotLastSpokeAt = &v
		}
		if f.OwnerLastSpokeAt != nil && (out.OwnerLastSpokeAt == nil || *f.OwnerLastSpokeAt > *out.OwnerLastSpokeAt) {
			v := *f.OwnerLastSpokeAt
			out.OwnerLastSpokeAt = &v
		}
		if f.StandDownUntil != nil && (out.StandDownUntil == nil || *f.StandDownUntil > *out.StandDownUntil) {
			v := *f.StandDownUntil
			out.StandDownUntil = &v
		}
		if f.SilentWakes > out.SilentWakes {
			out.SilentWakes = f.SilentWakes
		}
		if f.FollowupUntil != nil && (maxFollowup == nil || *f.FollowupUntil > *maxFollowup) {
			v := *f.FollowupUntil
			maxFollowup = &v
			windowOwner = f
		}
	}

	out.FollowupUntil = maxFollowup
	if windowOwner != nil && windowOwner.FollowupAuthorID != nil {
		v := *windowOwner.FollowupAuthorID
		out.FollowupAuthorID = &v
	}
	return out
}

var (
	botSpokeScript = platformredis.NewScript(`
for i = 1, #KEYS do
  redis.call('HSET', KEYS[i], 'silentWakes', '0')
  if i == #KEYS then
    redis.call('HSET', KEYS[i], 'botLastSpokeAt', ARGV[2], 'followupUntil', ARGV[3])
  end
  redis.call('EXPIRE', KEYS[i], ARGV[1])
end
return 1
`)

	silentWakeScript = platformredis.NewScript(`
local top = 0
for i = 1, #KEYS do
  local n = redis.call('HINCRBY', KEYS[i], 'silentWakes', 1)
  redis.call('EXPIRE', KEYS[i], ARGV[1])
  if n > top then top = n end
end
return top
`)

	releaseLockScript = platformredis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) end
return 0
`)

	rememberMessagesScript = platformredis.NewScript(`
for i = 3, #ARGV, 2 do
  redis.call('ZADD', KEYS[1], ARGV[i], ARGV[i + 1])
end
redis.call('ZREMRANGEBYRANK', KEYS[1], 0, -(tonumber(ARGV[1]) + 1))
redis.call('EXPIRE', KEYS[1], ARGV[2])
return 1
`)

	readMessagesScript = platformredis.NewScript(`
return redis.call('ZREVRANGE', KEYS[1], 0, tonumber(ARGV[1]) - 1)
`)
)

// Key builders under scope botWake (namespace bot-wake).
func ClassifierCallsKey(applicationID, utcHour string) string {
	return "classifier_calls:v1:" + applicationID + ":" + utcHour
}

func ChannelKey(key string) string {
	return "channel:v1:" + key
}

func InitiationKey(applicationID, messageID string) string {
	return "initiation:v1:" + applicationID + ":" + messageID
}

func EditWakeKey(applicationID, messageID string) string {
	return "edit_wake:v1:" + applicationID + ":" + messageID
}

func ConversationLogKey(key string) string {
	return "conversation_log:v1:" + key
}

func SchedulerKey(key string) string {
	return "scheduler:v1:" + key
}

func SchedulerLockKey(key string) string {
	return "scheduler_lock:v1:" + key
}

// Store implements the botWake Redis domain (apps/server/src/services/redis/botWake.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a botWake Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// RememberMessages adds lines into the sorted-set conversation log for each key (keeping newest 200).
func (s *Store) RememberMessages(ctx context.Context, keys []string, lines []ConversationLine) {
	if len(keys) == 0 || len(lines) == 0 {
		return
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}

	args := make([]any, 0, 2+len(lines)*2)
	args = append(args, ConversationLogMaxLines, ConversationLogTTLSeconds)
	for _, line := range lines {
		serialized, err := SerializeLine(line)
		if err != nil {
			continue
		}
		args = append(args, line.At, serialized)
	}
	if len(args) == 2 {
		return
	}

	sem := make(chan struct{}, rememberMessagesConcurrent)
	var wg sync.WaitGroup
	for _, k := range keys {
		wg.Add(1)
		sem <- struct{}{}
		go func(key string) {
			defer wg.Done()
			defer func() { <-sem }()
			_, _ = client.EvalScript(ctx, rememberMessagesScript, []string{ConversationLogKey(key)}, args...)
		}(k)
	}
	wg.Wait()
}

// ReadRecentMessages returns the newest limit messages oldest-first, excluding excludeID if non-empty.
// Returns (nil, false) when Redis is unavailable or command fails; ([]ConversationLine{}, true) for empty log.
func (s *Store) ReadRecentMessages(ctx context.Context, key string, limit int, excludeID string) ([]ConversationLine, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return nil, false
	}

	fetchCount := limit
	if excludeID != "" {
		fetchCount++
	}
	if fetchCount <= 0 {
		return []ConversationLine{}, true
	}

	raw, err := client.EvalScript(ctx, readMessagesScript, []string{ConversationLogKey(key)}, fetchCount)
	if err != nil {
		return nil, false
	}
	arr, ok := raw.([]any)
	if !ok {
		return []ConversationLine{}, true
	}

	filtered := make([]ConversationLine, 0, limit)
	for _, item := range arr {
		str, ok := item.(string)
		if !ok {
			continue
		}
		line, valid := ParseLine(str)
		if !valid || (excludeID != "" && line.ID == excludeID) {
			continue
		}
		filtered = append(filtered, line)
		if len(filtered) >= limit {
			break
		}
	}

	// Reverse newest-first -> oldest-first.
	for i, j := 0, len(filtered)-1; i < j; i, j = i+1, j-1 {
		filtered[i], filtered[j] = filtered[j], filtered[i]
	}
	return filtered, true
}

// RememberInitiation stores the wake decision for a parked message (30m TTL). Best effort.
func (s *Store) RememberInitiation(ctx context.Context, applicationID, messageID, value string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}
	_ = client.Set(ctx, InitiationKey(applicationID, messageID), value, time.Duration(InitiationTTLSeconds)*time.Second)
}

// ReadInitiation reads the stored wake decision. Returns ("", false) when missing or unavailable.
func (s *Store) ReadInitiation(ctx context.Context, applicationID, messageID string) (string, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return "", false
	}
	val, ok, err := client.Get(ctx, InitiationKey(applicationID, messageID))
	if err != nil || !ok {
		return "", false
	}
	return val, true
}

// MarkEditWakeEngaged marks distinct messageIDs as having engaged the bot (30m TTL). Best effort.
func (s *Store) MarkEditWakeEngaged(ctx context.Context, applicationID string, messageIDs []string) {
	if len(messageIDs) == 0 {
		return
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}
	seen := make(map[string]struct{}, len(messageIDs))
	pipe := client.Pipeline()
	ttl := time.Duration(EditWakeWindowSeconds) * time.Second
	for _, id := range messageIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		pipe.Set(ctx, EditWakeKey(applicationID, id), "1", ttl)
	}
	_, _ = pipe.Exec(ctx)
}

// ClaimEditWake claims the one edit-triggered wake for (applicationID, messageID) via SET NX EX 30m.
// Returns false on collision, Redis unavailable, or error.
func (s *Store) ClaimEditWake(ctx context.Context, applicationID, messageID string) bool {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return false
	}
	ok, err := client.SetNX(ctx, EditWakeKey(applicationID, messageID), "1", time.Duration(EditWakeWindowSeconds)*time.Second)
	return err == nil && ok
}

// CountClassifierCall increments the hourly classifier counter and refreshes its 2h TTL.
// Returns (0, false) when Redis is unavailable or on error.
func (s *Store) CountClassifierCall(ctx context.Context, applicationID, utcHour string) (int64, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return 0, false
	}
	key := ClassifierCallsKey(applicationID, utcHour)
	v, err := client.Incr(ctx, key)
	if err != nil {
		return 0, false
	}
	if _, err := client.Expire(ctx, key, time.Duration(ClassifierCallsTTLSeconds)*time.Second); err != nil {
		return 0, false
	}
	return v, true
}

// ReadChannel reads and merges channel state across keys.
// Returns (nil, false) when Redis is unavailable or any HGETALL fails.
func (s *Store) ReadChannel(ctx context.Context, keys []string) (*ChannelFields, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return nil, false
	}
	if len(keys) == 0 {
		merged := MergeChannelFields(nil)
		return &merged, true
	}

	results := make([]ChannelFields, len(keys))
	sem := make(chan struct{}, channelReadConcurrency)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for i, k := range keys {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, key string) {
			defer wg.Done()
			defer func() { <-sem }()
			hash, err := client.HGetAll(ctx, ChannelKey(key))
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			results[idx] = parseChannelFields(hash)
		}(i, k)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, false
	}

	merged := MergeChannelFields(results)
	return &merged, true
}

// RecordWakeAuthor records followupAuthorId on key and refreshes 24h TTL.
func (s *Store) RecordWakeAuthor(ctx context.Context, key, authorID string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}
	chKey := ChannelKey(key)
	pipe := client.Pipeline()
	pipe.HSet(ctx, chKey, "followupAuthorId", authorID)
	pipe.Expire(ctx, chKey, time.Duration(ChannelTTLSeconds)*time.Second)
	_, _ = pipe.Exec(ctx)
}

// RecordStandDown records standDownUntil on key and refreshes 24h TTL.
func (s *Store) RecordStandDown(ctx context.Context, key string, until int64) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}
	chKey := ChannelKey(key)
	pipe := client.Pipeline()
	pipe.HSet(ctx, chKey, "standDownUntil", strconv.FormatInt(until, 10))
	pipe.Expire(ctx, chKey, time.Duration(ChannelTTLSeconds)*time.Second)
	_, _ = pipe.Exec(ctx)
}

// RecordOwnerSpoke records ownerLastSpokeAt on every key in keys and refreshes 24h TTL.
func (s *Store) RecordOwnerSpoke(ctx context.Context, keys []string, at int64) {
	if len(keys) == 0 {
		return
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}
	pipe := client.Pipeline()
	atStr := strconv.FormatInt(at, 10)
	ttl := time.Duration(ChannelTTLSeconds) * time.Second
	for _, k := range keys {
		chKey := ChannelKey(k)
		pipe.HSet(ctx, chKey, "ownerLastSpokeAt", atStr)
		pipe.Expire(ctx, chKey, ttl)
	}
	_, _ = pipe.Exec(ctx)
}

// RecordBotSpoke resets silentWakes on all keys and sets botLastSpokeAt + followupUntil on the last key.
func (s *Store) RecordBotSpoke(ctx context.Context, keys []string, atMs, windowMs int64) {
	if len(keys) == 0 {
		return
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return
	}
	chKeys := make([]string, len(keys))
	for i, k := range keys {
		chKeys[i] = ChannelKey(k)
	}
	_, _ = client.EvalScript(
		ctx,
		botSpokeScript,
		chKeys,
		ChannelTTLSeconds,
		strconv.FormatInt(atMs, 10),
		strconv.FormatInt(atMs+windowMs, 10),
	)
}

// RecordSilentWake increments silentWakes on all keys and returns the highest count.
// Returns (0, false) when Redis is unavailable, keys is empty, or script fails.
func (s *Store) RecordSilentWake(ctx context.Context, keys []string) (int64, bool) {
	if len(keys) == 0 {
		return 0, false
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return 0, false
	}
	chKeys := make([]string, len(keys))
	for i, k := range keys {
		chKeys[i] = ChannelKey(k)
	}
	raw, err := client.EvalScript(ctx, silentWakeScript, chKeys, ChannelTTLSeconds)
	if err != nil {
		return 0, false
	}
	if n, ok := raw.(int64); ok {
		return n, true
	}
	return 0, false
}

// MutateScheduler runs mutate against one channel's scheduler JSON state under a distributed
// mutex (SET NX PX 3000, 25 attempts, 30ms+jitter retry, compare-and-delete release).
// Returns (zero, false) when Redis is unavailable, lock cannot be acquired, or Redis fails.
func MutateScheduler[TState any, TResult any](
	ctx context.Context,
	s *Store,
	key string,
	mutate func(state *TState) (nextState TState, result TResult),
) (TResult, bool) {
	var zero TResult
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
	if client == nil {
		return zero, false
	}

	lockKey := SchedulerLockKey(key)
	token := uuid.NewString()
	locked := false

	for attempt := 0; attempt < LockAttempts && !locked; attempt++ {
		ok, err := client.SetNX(ctx, lockKey, token, LockTTL)
		if err != nil {
			return zero, false
		}
		if ok {
			locked = true
			break
		}
		if attempt+1 < LockAttempts {
			delay := LockRetry + time.Duration(rand.Int64N(int64(LockRetry)))
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return zero, false
			case <-timer.C:
			}
		}
	}
	if !locked {
		return zero, false
	}

	defer func() {
		releaseClient := s.mgr.ServiceClient(ctx, platformredis.ScopeBotWake)
		if releaseClient != nil {
			_, _ = releaseClient.EvalScript(ctx, releaseLockScript, []string{lockKey}, token)
		}
	}()

	stateKey := SchedulerKey(key)
	stored, exists, err := client.Get(ctx, stateKey)
	if err != nil {
		return zero, false
	}

	var current *TState
	if exists && stored != "" {
		var parsed TState
		if err := json.Unmarshal([]byte(stored), &parsed); err != nil {
			return zero, false
		}
		current = &parsed
	}

	nextState, result := mutate(current)
	encoded, err := json.Marshal(nextState)
	if err != nil {
		return zero, false
	}
	if err := client.Set(ctx, stateKey, string(encoded), time.Duration(SchedulerTTLSeconds)*time.Second); err != nil {
		return zero, false
	}
	return result, true
}

func parseChannelFields(hash map[string]string) ChannelFields {
	out := ChannelFields{
		BotLastSpokeAt:   parseOptionalInt64(hash["botLastSpokeAt"]),
		FollowupUntil:    parseOptionalInt64(hash["followupUntil"]),
		OwnerLastSpokeAt: parseOptionalInt64(hash["ownerLastSpokeAt"]),
		StandDownUntil:   parseOptionalInt64(hash["standDownUntil"]),
	}
	if v := hash["followupAuthorId"]; v != "" {
		out.FollowupAuthorID = &v
	}
	if v := parseOptionalInt64(hash["silentWakes"]); v != nil {
		out.SilentWakes = *v
	}
	return out
}

func parseOptionalInt64(raw string) *int64 {
	if raw == "" {
		return nil
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return &n
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		n := int64(f)
		return &n
	}
	return nil
}
