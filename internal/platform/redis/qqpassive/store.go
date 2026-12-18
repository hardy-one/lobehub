package qqpassive

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL constants aligned with apps/server/src/services/redis/qqPassive.ts:16-18.
const (
	// WindowTTL matches WINDOW_TTL_SECONDS = 65 * 60 (qqPassive.ts:16).
	WindowTTL        = 65 * time.Minute
	windowTTLSeconds = 65 * 60
	// PendingTTL matches PENDING_TTL_SECONDS = 24 * 60 * 60 (qqPassive.ts:18).
	PendingTTL = 24 * time.Hour
)

// Lua scripts mirrored verbatim from apps/server/src/services/redis/qqPassive.ts:29-70.
var (
	// KEYS[1] = window hash; ARGV = msgId, now (ms), eventId, ttl (s).
	openScript = platformredis.NewScript(`
local current = redis.call('HGET', KEYS[1], 'msgId')
if current and ARGV[1] ~= '' and current == ARGV[1] then return 0 end
redis.call('DEL', KEYS[1])
redis.call('HSET', KEYS[1], 'at', ARGV[2], 'eventId', ARGV[3], 'msgId', ARGV[1], 'seq', '0')
redis.call('EXPIRE', KEYS[1], ARGV[4])
return 1
`)

	// KEYS[1] = pending key. Returns the text, or nil.
	pendingTakeScript = platformredis.NewScript(`
local text = redis.call('GET', KEYS[1])
if not text then return nil end
redis.call('DEL', KEYS[1])
return text
`)

	// KEYS[1] = window hash; ARGV = now (ms), windowMs, maxReplies.
	// Returns {eventId, msgId, seq} or nil when closed or out of replies.
	reserveScript = platformredis.NewScript(`
local at = redis.call('HGET', KEYS[1], 'at')
if not at then return nil end
if tonumber(ARGV[1]) - tonumber(at) > tonumber(ARGV[2]) then
  redis.call('DEL', KEYS[1])
  return nil
end
local seq = redis.call('HINCRBY', KEYS[1], 'seq', 1)
if seq > tonumber(ARGV[3]) then return nil end
return {
  redis.call('HGET', KEYS[1], 'eventId') or '',
  redis.call('HGET', KEYS[1], 'msgId') or '',
  tostring(seq)
}
`)
)

// Limits mirrors QQPassiveLimits in packages/chat-adapter-qq/src/passive.ts:15-20.
type Limits struct {
	MaxReplies int64
	WindowMs   int64
}

// Token mirrors QQPassiveToken in packages/chat-adapter-qq/src/passive.ts:34-39.
type Token struct {
	At      int64
	EventID string
	MsgID   string
}

// Slot mirrors QQPassiveSlot in packages/chat-adapter-qq/src/passive.ts:42-45.
type Slot struct {
	At      int64
	EventID string
	MsgID   string
	Seq     int64
}

// WindowKey builds `window:v1:{key}` under scope qqPassive (`{key}` is `{applicationId}:{threadId}`;
// apps/server/src/modules/Redis/keys.ts:526).
func WindowKey(key string) string {
	return "window:v1:" + key
}

// PendingKey builds `pending:v1:{key}` under scope qqPassive
// (apps/server/src/modules/Redis/keys.ts:531).
func PendingKey(key string) string {
	return "pending:v1:" + key
}

type localWindow struct {
	at      int64
	eventID string
	msgID   string
	seq     int64
}

// localStore mirrors createLocalStore() in apps/server/src/services/redis/qqPassive.ts:95-138.
type localStore struct {
	mu      sync.Mutex
	windows map[string]*localWindow
	pending map[string]string
}

func newLocalStore() *localStore {
	return &localStore{
		windows: make(map[string]*localWindow),
		pending: make(map[string]string),
	}
}

func (l *localStore) open(key string, token Token) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.windows[key] = &localWindow{
		at:      token.At,
		eventID: token.EventID,
		msgID:   token.MsgID,
		seq:     0,
	}
}

func (l *localStore) reserve(key string, limits Limits, nowMs int64) *Slot {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.windows[key]
	if !ok {
		return nil
	}
	if nowMs-w.at > limits.WindowMs {
		delete(l.windows, key)
		return nil
	}
	if w.seq >= limits.MaxReplies {
		return nil
	}
	w.seq++
	return &Slot{
		At:      w.at,
		EventID: w.eventID,
		MsgID:   w.msgID,
		Seq:     w.seq,
	}
}

func (l *localStore) savePending(key, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending[key] = text
}

func (l *localStore) takePending(key string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	text, ok := l.pending[key]
	delete(l.pending, key)
	return text, ok
}

func (l *localStore) restorePending(key, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.pending[key]; exists {
		return
	}
	l.pending[key] = text
}

func (l *localStore) dropPending(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.pending, key)
}

// Store implements the qqPassive Redis domain
// (apps/server/src/services/redis/qqPassive.ts:158-271).
// Methods never return errors; when Redis is unavailable or fails they degrade to an
// in-process fallback store.
type Store struct {
	mgr   *platformredis.Manager
	local *localStore
}

// New creates a qqPassive Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{
		mgr:   mgr,
		local: newLocalStore(),
	}
}

// Open starts a passive-reply window for key, preserving an existing window if token.MsgID
// matches the current msgId (redelivered webhook)
// (apps/server/src/services/redis/qqPassive.ts:29-36,159-180).
func (s *Store) Open(ctx context.Context, key string, token Token) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeQQPassive)
	if client == nil {
		s.local.open(key, token)
		return
	}
	_, err := client.EvalScript(
		ctx,
		openScript,
		[]string{WindowKey(key)},
		token.MsgID,
		strconv.FormatInt(token.At, 10),
		token.EventID,
		strconv.Itoa(windowTTLSeconds),
	)
	if err != nil {
		s.local.open(key, token)
	}
}

// Reserve atomically claims the next reply slot (1..limits.MaxReplies) within limits.WindowMs,
// or returns nil when closed/exhausted
// (apps/server/src/services/redis/qqPassive.ts:56-70,182-200).
func (s *Store) Reserve(ctx context.Context, key string, limits Limits, now ...time.Time) *Slot {
	nowMs := s.mgr.Clock().Now().UnixMilli()
	if len(now) > 0 && !now[0].IsZero() {
		nowMs = now[0].UnixMilli()
	}

	client := s.mgr.ServiceClient(ctx, platformredis.ScopeQQPassive)
	if client == nil {
		return s.local.reserve(key, limits, nowMs)
	}

	raw, err := client.EvalScript(
		ctx,
		reserveScript,
		[]string{WindowKey(key)},
		strconv.FormatInt(nowMs, 10),
		strconv.FormatInt(limits.WindowMs, 10),
		strconv.FormatInt(limits.MaxReplies, 10),
	)
	if err != nil {
		return s.local.reserve(key, limits, nowMs)
	}
	return parseSlot(raw, nowMs)
}

// SavePending parks text for 24h so the next inbound message can carry it, dropping any
// stale local fallback copy once Redis accepts the write
// (apps/server/src/services/redis/qqPassive.ts:202-216).
func (s *Store) SavePending(ctx context.Context, key, text string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeQQPassive)
	if client == nil {
		s.local.savePending(key, text)
		return
	}
	if err := client.Set(ctx, PendingKey(key), text, PendingTTL); err != nil {
		s.local.savePending(key, text)
		return
	}
	s.local.dropPending(key)
}

// TakePending atomically claims and deletes a parked reply. If a newer reply was parked in
// the local fallback during an outage, returns the local reply and restores the older Redis
// reply via SET NX EX 24h so neither answer is lost
// (apps/server/src/services/redis/qqPassive.ts:218-250).
func (s *Store) TakePending(ctx context.Context, key string) (string, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeQQPassive)
	if client == nil {
		return s.local.takePending(key)
	}

	raw, err := client.EvalScript(ctx, pendingTakeScript, []string{PendingKey(key)})
	if err != nil {
		return s.local.takePending(key)
	}

	localText, hasLocal := s.local.takePending(key)
	var redisText string
	var hasRedis bool
	if str, ok := raw.(string); ok && str != "" {
		redisText = str
		hasRedis = true
	}

	if !hasLocal {
		return redisText, hasRedis
	}
	if !hasRedis || redisText == localText {
		return localText, true
	}

	// Put back the older Redis reply so the next flush can deliver it (qqPassive.ts:235-246).
	if _, err := client.SetNX(ctx, PendingKey(key), redisText, PendingTTL); err != nil {
		s.local.restorePending(key, redisText)
	}
	return localText, true
}

// RestorePending puts a claimed reply back via SET NX EX 24h (so a newer reply wins),
// leaving any local fallback slot untouched
// (apps/server/src/services/redis/qqPassive.ts:252-270).
func (s *Store) RestorePending(ctx context.Context, key, text string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeQQPassive)
	if client == nil {
		s.local.restorePending(key, text)
		return
	}
	if _, err := client.SetNX(ctx, PendingKey(key), text, PendingTTL); err != nil {
		s.local.restorePending(key, text)
	}
}

func parseSlot(raw any, nowMs int64) *Slot {
	items, ok := raw.([]any)
	if !ok || len(items) < 3 {
		return nil
	}
	eventID := toString(items[0])
	msgID := toString(items[1])
	seqStr := toString(items[2])
	seq, err := strconv.ParseInt(seqStr, 10, 64)
	if err != nil || seq < 1 {
		return nil
	}
	return &Slot{
		At:      nowMs,
		EventID: eventID,
		MsgID:   msgID,
		Seq:     seq,
	}
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
