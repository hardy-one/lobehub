package redis

import (
	"container/list"
	"context"
	"crypto/sha1" //nolint:gosec // Matches Redis redis.sha1hex() content hash in conditionalGet.ts.
	"encoding/hex"
	"fmt"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// HashRedisValue computes the lowercase SHA-1 hex digest of value's UTF-8 bytes,
// matching Redis's `redis.sha1hex` and hashRedisValue in conditionalGet.ts.
func HashRedisValue(value string) string {
	sum := sha1.Sum([]byte(value)) //nolint:gosec // Content hash matching Redis redis.sha1hex.
	return hex.EncodeToString(sum[:])
}

// ConditionalGetStatus classifies one key's conditional-get result.
type ConditionalGetStatus string

const (
	ConditionalGetMissing   ConditionalGetStatus = "missing"
	ConditionalGetUnchanged ConditionalGetStatus = "unchanged"
	ConditionalGetChanged   ConditionalGetStatus = "changed"
)

// ConditionalGetRequest requests a string key if its hash differs from KnownHash.
type ConditionalGetRequest struct {
	Key       string
	KnownHash string
}

// ConditionalGetResult is one key's outcome from GetManyIfChanged.
type ConditionalGetResult struct {
	Status ConditionalGetStatus
	Hash   string
	Value  string
}

// ConditionalGetResponse holds the ordered results and whether fallback MGET ran.
type ConditionalGetResponse struct {
	Degraded bool
	Results  []ConditionalGetResult
}

// ConditionalGetOptions configures GetManyIfChanged.
type ConditionalGetOptions struct {
	// ExpireSeconds renews every existing key to this TTL in the same atomic step when > 0.
	ExpireSeconds int
}

var getManyIfChangedScript = NewScript(`local result = {}
for i, key in ipairs(KEYS) do
  local value = redis.call('GET', key)
  if not value then
    result[i] = 0
  else
    if ARGV[1] ~= '' then redis.call('EXPIRE', key, ARGV[1]) end
    local known = ARGV[i + 1]
    if known ~= '' and redis.sha1hex(value) == known then
      result[i] = 1
    else
      result[i] = value
    end
  end
end
return result`)

// GetManyIfChanged reads string keys without re-downloading unchanged values.
// Mirrors getManyIfChanged in apps/server/src/modules/Redis/conditionalGet.ts.
func GetManyIfChanged(
	ctx context.Context,
	client *ScopedClient,
	requests []ConditionalGetRequest,
	opts ConditionalGetOptions,
) (ConditionalGetResponse, error) {
	if len(requests) == 0 {
		return ConditionalGetResponse{Degraded: false, Results: []ConditionalGetResult{}}, nil
	}

	keys := make([]string, len(requests))
	args := make([]any, 0, len(requests)+1)
	if opts.ExpireSeconds > 0 {
		args = append(args, opts.ExpireSeconds)
	} else {
		args = append(args, "")
	}
	for i, req := range requests {
		keys[i] = req.Key
		args = append(args, req.KnownHash)
	}

	raw, err := client.EvalScript(ctx, getManyIfChangedScript, keys, args...)
	if err != nil {
		if !IsReplyError(err) {
			return ConditionalGetResponse{}, err
		}
		vals, mErr := client.MGet(ctx, keys...)
		if mErr != nil {
			return ConditionalGetResponse{}, mErr
		}
		if opts.ExpireSeconds > 0 {
			pipe := client.Pipeline()
			ttl := time.Duration(opts.ExpireSeconds) * time.Second
			hasCmd := false
			for i, k := range keys {
				if vals[i] != nil {
					pipe.Expire(ctx, k, ttl)
					hasCmd = true
				}
			}
			if hasCmd {
				_, _ = pipe.Exec(ctx)
			}
		}
		results := make([]ConditionalGetResult, len(requests))
		for i := range requests {
			if vals[i] == nil {
				results[i] = ConditionalGetResult{Status: ConditionalGetMissing}
			} else {
				v := *vals[i]
				results[i] = ConditionalGetResult{
					Status: ConditionalGetChanged,
					Hash:   HashRedisValue(v),
					Value:  v,
				}
			}
		}
		return ConditionalGetResponse{Degraded: true, Results: results}, nil
	}

	replies, ok := raw.([]any)
	if !ok {
		return ConditionalGetResponse{}, fmt.Errorf("unexpected conditional get reply type %T", raw)
	}

	results := make([]ConditionalGetResult, len(requests))
	for i, req := range requests {
		var reply any
		if i < len(replies) {
			reply = replies[i]
		}
		results[i] = toConditionalGetResult(req, reply)
	}
	return ConditionalGetResponse{Degraded: false, Results: results}, nil
}

func toConditionalGetResult(req ConditionalGetRequest, reply any) ConditionalGetResult {
	switch v := reply.(type) {
	case nil:
		return ConditionalGetResult{Status: ConditionalGetMissing}
	case int64:
		if v == 1 {
			return ConditionalGetResult{Status: ConditionalGetUnchanged, Hash: req.KnownHash}
		}
		return ConditionalGetResult{Status: ConditionalGetMissing}
	case string:
		return ConditionalGetResult{
			Status: ConditionalGetChanged,
			Hash:   HashRedisValue(v),
			Value:  v,
		}
	default:
		s := fmt.Sprint(v)
		return ConditionalGetResult{
			Status: ConditionalGetChanged,
			Hash:   HashRedisValue(s),
			Value:  s,
		}
	}
}

type validatedEntry struct {
	key         string
	confirmedAt time.Time
	hash        string
	value       string
	utf16Len    int
}

// ValidatedCacheOptions configures a ValidatedCache.
type ValidatedCacheOptions struct {
	MaxChars          int
	RenewTTLSeconds   int
	RevalidateAfter   time.Duration
	Clock             kernel.Clock
}

// ValidatedCache keeps a bounded process-local LRU of large Redis strings validated
// against Redis by SHA-1 content hash. Mirrors createValidatedCache in validatedCache.ts.
type ValidatedCache struct {
	opts ValidatedCacheOptions

	mu                 sync.Mutex
	ll                 *list.List
	items              map[string]*list.Element
	chars              int
	changedDuringReads map[string]uint64
	sequence           uint64
	readsInFlight      int
}

// NewValidatedCache creates a new ValidatedCache.
func NewValidatedCache(opts ValidatedCacheOptions) *ValidatedCache {
	if opts.Clock == nil {
		opts.Clock = kernel.DefaultClock
	}
	return &ValidatedCache{
		opts:               opts,
		ll:                 list.New(),
		items:              make(map[string]*list.Element),
		changedDuringReads: make(map[string]uint64),
	}
}

func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// StringLRU is a thread-safe least-recently-used map bounded by the total UTF-16
// code-unit length of its values, mirroring StringLru in
// apps/server/src/services/redis/validatedCache.ts:15-43.
type StringLRU[E any] struct {
	maxChars int
	valueOf  func(E) string

	mu    sync.Mutex
	ll    *list.List
	items map[string]*list.Element
	chars int
}

type stringLRUItem[E any] struct {
	key      string
	entry    E
	utf16Len int
}

// NewStringLRU creates a StringLRU bounded by maxChars UTF-16 code units.
func NewStringLRU[E any](maxChars int, valueOf func(E) string) *StringLRU[E] {
	return &StringLRU[E]{
		maxChars: maxChars,
		valueOf:  valueOf,
		ll:       list.New(),
		items:    make(map[string]*list.Element),
	}
}

// Get fetches key and promotes it to most-recently-used.
func (l *StringLRU[E]) Get(key string) (E, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	elem, ok := l.items[key]
	if !ok {
		var zero E
		return zero, false
	}
	l.ll.MoveToBack(elem)
	return elem.Value.(*stringLRUItem[E]).entry, true
}

// Set inserts or replaces key and evicts oldest entries while total chars exceed maxChars
// and more than one entry remains (matching validatedCache.ts:33).
func (l *StringLRU[E]) Set(key string, entry E) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.deleteLocked(key)
	item := &stringLRUItem[E]{
		key:      key,
		entry:    entry,
		utf16Len: utf16Length(l.valueOf(entry)),
	}
	elem := l.ll.PushBack(item)
	l.items[key] = elem
	l.chars += item.utf16Len
	for l.chars > l.maxChars && l.ll.Len() > 1 {
		front := l.ll.Front()
		fe := front.Value.(*stringLRUItem[E])
		l.deleteLocked(fe.key)
	}
}

// Delete removes key from the LRU if present.
func (l *StringLRU[E]) Delete(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.deleteLocked(key)
}

// Len returns the number of cached entries.
func (l *StringLRU[E]) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ll.Len()
}

// Chars returns the tracked total UTF-16 code-unit length.
func (l *StringLRU[E]) Chars() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.chars
}

func (l *StringLRU[E]) deleteLocked(key string) {
	elem, ok := l.items[key]
	if !ok {
		return
	}
	fe := elem.Value.(*stringLRUItem[E])
	l.ll.Remove(elem)
	delete(l.items, key)
	l.chars -= fe.utf16Len
}

func (vc *ValidatedCache) getLocked(key string) (*validatedEntry, bool) {
	elem, ok := vc.items[key]
	if !ok {
		return nil, false
	}
	vc.ll.MoveToBack(elem)
	return elem.Value.(*validatedEntry), true
}

func (vc *ValidatedCache) setLocked(key, value string, confirmedAt time.Time, hash string) {
	vc.deleteLocked(key)
	e := &validatedEntry{
		key:         key,
		confirmedAt: confirmedAt,
		hash:        hash,
		value:       value,
		utf16Len:    utf16Length(value),
	}
	elem := vc.ll.PushBack(e)
	vc.items[key] = elem
	vc.chars += e.utf16Len
	for vc.chars > vc.opts.MaxChars && vc.ll.Len() > 1 {
		front := vc.ll.Front()
		fe := front.Value.(*validatedEntry)
		vc.deleteLocked(fe.key)
	}
}

func (vc *ValidatedCache) deleteLocked(key string) {
	elem, ok := vc.items[key]
	if !ok {
		return
	}
	fe := elem.Value.(*validatedEntry)
	vc.ll.Remove(elem)
	delete(vc.items, key)
	vc.chars -= fe.utf16Len
}

func (vc *ValidatedCache) noteChangeLocked(key string) {
	if vc.readsInFlight > 0 {
		vc.sequence++
		vc.changedDuringReads[key] = vc.sequence
	}
}

// Forget drops key from the local cache.
func (vc *ValidatedCache) Forget(key string) {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	vc.noteChangeLocked(key)
	vc.deleteLocked(key)
}

// Remember records a value this process just wrote to key.
func (vc *ValidatedCache) Remember(key, value string, confirmedAt time.Time) {
	if confirmedAt.IsZero() {
		confirmedAt = vc.opts.Clock.Now()
	}
	vc.mu.Lock()
	defer vc.mu.Unlock()
	vc.noteChangeLocked(key)
	vc.setLocked(key, value, confirmedAt, HashRedisValue(value))
}

// Peek returns the cached value if confirmed within maxAge without contacting Redis.
func (vc *ValidatedCache) Peek(key string, maxAge time.Duration) (string, bool) {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	e, ok := vc.getLocked(key)
	if !ok {
		return "", false
	}
	if vc.opts.Clock.Now().Sub(e.confirmedAt) < maxAge {
		return e.value, true
	}
	return "", false
}

// Read returns values for keys that exist, confirming stale entries against Redis in one round trip.
func (vc *ValidatedCache) Read(ctx context.Context, client *ScopedClient, keys []string) (map[string]string, error) {
	type staleItem struct {
		key   string
		entry *validatedEntry
	}

	values := make(map[string]string, len(keys))
	var stale []staleItem
	seen := make(map[string]struct{}, len(keys))

	vc.mu.Lock()
	now := vc.opts.Clock.Now()
	for _, key := range keys {
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if e, ok := vc.getLocked(key); ok && now.Sub(e.confirmedAt) < vc.opts.RevalidateAfter {
			values[key] = e.value
		} else if ok {
			copied := *e
			stale = append(stale, staleItem{key: key, entry: &copied})
		} else {
			stale = append(stale, staleItem{key: key})
		}
	}
	if len(stale) == 0 {
		vc.mu.Unlock()
		return values, nil
	}

	sentAt := vc.opts.Clock.Now()
	startedAt := vc.sequence
	vc.readsInFlight++
	vc.mu.Unlock()

	defer func() {
		vc.mu.Lock()
		vc.readsInFlight--
		if vc.readsInFlight == 0 {
			clear(vc.changedDuringReads)
		}
		vc.mu.Unlock()
	}()

	reqs := make([]ConditionalGetRequest, len(stale))
	for i, s := range stale {
		reqs[i].Key = s.key
		if s.entry != nil {
			reqs[i].KnownHash = s.entry.hash
		}
	}

	resp, err := GetManyIfChanged(ctx, client, reqs, ConditionalGetOptions{
		ExpireSeconds: vc.opts.RenewTTLSeconds,
	})
	if err != nil {
		return nil, err
	}

	vc.mu.Lock()
	defer vc.mu.Unlock()
	for i, res := range resp.Results {
		s := stale[i]
		if res.Status != ConditionalGetMissing {
			if res.Status == ConditionalGetUnchanged && s.entry != nil {
				values[s.key] = s.entry.value
			} else {
				values[s.key] = res.Value
			}
		}
		if vc.changedDuringReads[s.key] > startedAt {
			continue
		}
		if res.Status == ConditionalGetMissing || resp.Degraded {
			vc.deleteLocked(s.key)
		} else {
			vc.setLocked(s.key, values[s.key], sentAt, res.Hash)
		}
	}

	return values, nil
}
