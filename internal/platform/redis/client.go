package redis

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ErrInternalUnavailable is returned when INTERNAL_REDIS_URL is configured but unreachable.
var ErrInternalUnavailable = errors.New("internal redis connection is unavailable")

// IsReplyError reports whether err is a Redis server protocol error reply
// (e.g. WRONGTYPE, NOSCRIPT, ERR ...), as opposed to a transport, timeout, or
// connection error. Matches isRedisReplyError in conditionalGet.ts.
func IsReplyError(err error) bool {
	if err == nil || errors.Is(err, goredis.Nil) {
		return false
	}
	var redisErr interface{ RedisError() }
	return errors.As(err, &redisErr)
}

// Manager owns Redis connections, per-scope circuit breakers, and process-local
// claim fallback state for all Redis platform domains.
type Manager struct {
	cfg    Config
	claims *ClaimStore

	mu            sync.Mutex
	cooldownUntil map[Scope]time.Time
	servicePool   *goredis.Client
	patientPool   *goredis.Client
	runtimePool   *goredis.Client
	internalPool  *goredis.Client
	closed        bool
}

// NewManager creates a Redis Manager. Connections are established lazily on first use.
func NewManager(cfg Config) *Manager {
	cfg = cfg.withDefaults()
	return &Manager{
		cfg:           cfg,
		claims:        NewClaimStore(cfg.Clock),
		cooldownUntil: make(map[Scope]time.Time),
	}
}

// Clock returns the manager's clock.
func (m *Manager) Clock() kernel.Clock {
	return m.cfg.Clock
}

// Config returns a copy of the resolved configuration.
func (m *Manager) Config() Config {
	return m.cfg
}

// Claims returns the manager's process-local fallback claim store.
func (m *Manager) Claims() *ClaimStore {
	return m.claims
}

// IsCircuitOpen reports whether scope's circuit breaker is currently open.
func (m *Manager) IsCircuitOpen(scope Scope) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	until, ok := m.cooldownUntil[scope]
	return ok && m.cfg.Clock.Now().Before(until)
}

// OpenCircuit opens scope's circuit breaker for the configured cooldown duration.
func (m *Manager) OpenCircuit(scope Scope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cooldownUntil[scope] = m.cfg.Clock.Now().Add(m.cfg.Cooldown)
}

// ResetCircuit clears scope's circuit breaker cooldown.
func (m *Manager) ResetCircuit(scope Scope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.cooldownUntil, scope)
}

// ServiceClient returns a scope-prefixed client with bounded timeouts and circuit-breaker
// protection, or nil when Redis is disabled, cooling down, or acquisition fails/times out.
// Mirrors getRedisServiceClient(scope) in apps/server/src/services/redis/client.ts.
func (m *Manager) ServiceClient(ctx context.Context, scope Scope) *ScopedClient {
	if !m.cfg.Enabled() || m.IsCircuitOpen(scope) {
		return nil
	}

	raw := m.acquireServicePool(ctx)
	if raw == nil {
		m.OpenCircuit(scope)
		return nil
	}

	prefix := ScopePrefix(m.cfg.Prefix, scope)
	return &ScopedClient{
		raw:        raw,
		prefix:     prefix + ":",
		cmdTimeout: m.cfg.CommandTimeout,
		onFailure: func(err error) {
			if err != nil && !errors.Is(err, goredis.Nil) && !IsReplyError(err) {
				m.OpenCircuit(scope)
			}
		},
	}
}

// PatientClient returns a scope-prefixed client with longer timeouts (default 4s command,
// 2s connect) that neither obeys nor trips the scope's circuit breaker.
// Mirrors getPatientRedisServiceClient(scope) in client.ts.
func (m *Manager) PatientClient(ctx context.Context, scope Scope) *ScopedClient {
	if !m.cfg.Enabled() {
		return nil
	}

	raw := m.acquirePatientPool(ctx)
	if raw == nil {
		return nil
	}

	prefix := ScopePrefix(m.cfg.Prefix, scope)
	return &ScopedClient{
		raw:        raw,
		prefix:     prefix + ":",
		cmdTimeout: m.cfg.PatientCommandTimeout,
	}
}

// AgentRuntimeClient returns the legacy AgentRuntime Redis client without scope prefix
// or circuit breaker, mirroring getAgentRuntimeRedisClient() in modules/AgentRuntime/redis.ts.
// In tests, Config.AgentRuntimePrefix isolates keys under a test prefix.
func (m *Manager) AgentRuntimeClient(ctx context.Context) *ScopedClient {
	if !m.cfg.Enabled() {
		return nil
	}

	raw := m.acquireRuntimePool(ctx)
	if raw == nil {
		return nil
	}

	prefix := ""
	if m.cfg.AgentRuntimePrefix != "" {
		prefix = m.cfg.AgentRuntimePrefix + ":"
	}
	return &ScopedClient{
		raw:        raw,
		prefix:     prefix,
		cmdTimeout: 0,
	}
}

// InternalClient returns the unprefixed private-network Redis client at INTERNAL_REDIS_URL.
// Returns (nil, nil) when INTERNAL_REDIS_URL is unset, and an error when unreachable.
// Mirrors getInternalRedisClient() in modules/Redis/internal.ts.
func (m *Manager) InternalClient(ctx context.Context) (*ScopedClient, error) {
	if m.cfg.InternalURL == "" {
		return nil, nil
	}

	raw, err := m.acquireInternalPool(ctx)
	if err != nil {
		return nil, err
	}

	return &ScopedClient{
		raw:        raw,
		prefix:     "",
		cmdTimeout: DefaultInternalTimeout,
	}, nil
}

// Close shuts down all open Redis connection pools.
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true

	var errs []error
	for _, pool := range []*goredis.Client{m.servicePool, m.patientPool, m.runtimePool, m.internalPool} {
		if pool != nil {
			if err := pool.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	m.servicePool = nil
	m.patientPool = nil
	m.runtimePool = nil
	m.internalPool = nil
	return errors.Join(errs...)
}

func (m *Manager) acquireServicePool(ctx context.Context) *goredis.Client {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	if m.servicePool != nil {
		pool := m.servicePool
		m.mu.Unlock()
		return pool
	}
	m.mu.Unlock()

	opts, err := parseRedisOptions(m.cfg.URL, m.cfg, true, m.cfg.ConnectTimeout, m.cfg.CommandTimeout, 2)
	if err != nil {
		return nil
	}
	pool := goredis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, m.cfg.AcquireTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx).Err(); err != nil {
		_ = pool.Close()
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		_ = pool.Close()
		return nil
	}
	if m.servicePool != nil {
		_ = pool.Close()
		return m.servicePool
	}
	m.servicePool = pool
	return pool
}

func (m *Manager) acquirePatientPool(ctx context.Context) *goredis.Client {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	if m.patientPool != nil {
		pool := m.patientPool
		m.mu.Unlock()
		return pool
	}
	m.mu.Unlock()

	opts, err := parseRedisOptions(m.cfg.URL, m.cfg, true, m.cfg.PatientConnectTimeout, m.cfg.PatientCommandTimeout, 2)
	if err != nil {
		return nil
	}
	pool := goredis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, m.cfg.PatientConnectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx).Err(); err != nil {
		_ = pool.Close()
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		_ = pool.Close()
		return nil
	}
	if m.patientPool != nil {
		_ = pool.Close()
		return m.patientPool
	}
	m.patientPool = pool
	return pool
}

func (m *Manager) acquireRuntimePool(ctx context.Context) *goredis.Client {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	if m.runtimePool != nil {
		pool := m.runtimePool
		m.mu.Unlock()
		return pool
	}
	m.mu.Unlock()

	opts, err := parseRedisOptions(m.cfg.URL, m.cfg, true, m.cfg.ConnectTimeout, 0, 3)
	if err != nil {
		return nil
	}
	pool := goredis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, m.cfg.AcquireTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx).Err(); err != nil {
		_ = pool.Close()
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		_ = pool.Close()
		return nil
	}
	if m.runtimePool != nil {
		_ = pool.Close()
		return m.runtimePool
	}
	m.runtimePool = pool
	return pool
}

func (m *Manager) acquireInternalPool(ctx context.Context) (*goredis.Client, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrInternalUnavailable
	}
	if m.internalPool != nil {
		pool := m.internalPool
		m.mu.Unlock()
		return pool, nil
	}
	m.mu.Unlock()

	opts, err := parseRedisOptions(m.cfg.InternalURL, m.cfg, false, DefaultInternalTimeout, DefaultInternalTimeout, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInternalUnavailable, err)
	}
	pool := goredis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, DefaultInternalTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx).Err(); err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("%w: %w", ErrInternalUnavailable, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		_ = pool.Close()
		return nil, ErrInternalUnavailable
	}
	if m.internalPool != nil {
		_ = pool.Close()
		return m.internalPool, nil
	}
	m.internalPool = pool
	return pool, nil
}

// ScopedClient executes Redis commands under a fixed key prefix with per-command
// timeout enforcement and circuit-breaker failure observation.
type ScopedClient struct {
	raw        *goredis.Client
	prefix     string
	cmdTimeout time.Duration
	onFailure  func(error)
}

// NewScopedClient wraps an existing go-redis client with a key prefix and optional
// command timeout and failure observer.
func NewScopedClient(raw *goredis.Client, prefix string, cmdTimeout time.Duration, onFailure func(error)) *ScopedClient {
	if prefix != "" && prefix[len(prefix)-1] != ':' {
		prefix += ":"
	}
	return &ScopedClient{
		raw:        raw,
		prefix:     prefix,
		cmdTimeout: cmdTimeout,
		onFailure:  onFailure,
	}
}

// Prefix returns the key prefix including trailing ":" (empty when unprefixed).
func (c *ScopedClient) Prefix() string {
	return c.prefix
}

// FullKey returns the physical Redis key with prefix applied.
func (c *ScopedClient) FullKey(key string) string {
	return c.prefix + key
}

func (c *ScopedClient) fullKeys(keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = c.prefix + k
	}
	return out
}

func (c *ScopedClient) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.cmdTimeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.cmdTimeout)
}

func (c *ScopedClient) observe(err error) error {
	if err != nil && c.onFailure != nil {
		c.onFailure(err)
	}
	return err
}

// Get returns (value, true, nil) on hit, ("", false, nil) on miss, or ("", false, err).
func (c *ScopedClient) Get(ctx context.Context, key string) (string, bool, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	val, err := c.raw.Get(ctx, c.FullKey(key)).Result()
	if errors.Is(err, goredis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, c.observe(err)
	}
	return val, true, nil
}

// GetDel atomically gets and deletes key (Redis 6.2+).
func (c *ScopedClient) GetDel(ctx context.Context, key string) (string, bool, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	val, err := c.raw.GetDel(ctx, c.FullKey(key)).Result()
	if errors.Is(err, goredis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, c.observe(err)
	}
	return val, true, nil
}

// Set writes key with optional TTL (0 means no expiry).
func (c *ScopedClient) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	return c.observe(c.raw.Set(ctx, c.FullKey(key), value, ttl).Err())
}

// SetNX writes key only if it does not exist, returning true when set.
func (c *ScopedClient) SetNX(ctx context.Context, key string, value any, ttl time.Duration) (bool, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	ok, err := c.raw.SetNX(ctx, c.FullKey(key), value, ttl).Result()
	if err != nil {
		return false, c.observe(err)
	}
	return ok, nil
}

// Del deletes one or more keys.
func (c *ScopedClient) Del(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	n, err := c.raw.Del(ctx, c.fullKeys(keys)...).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return n, nil
}

// Exists counts existing keys.
func (c *ScopedClient) Exists(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	n, err := c.raw.Exists(ctx, c.fullKeys(keys)...).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return n, nil
}

// Expire sets a key's TTL.
func (c *ScopedClient) Expire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	ok, err := c.raw.Expire(ctx, c.FullKey(key), ttl).Result()
	if err != nil {
		return false, c.observe(err)
	}
	return ok, nil
}

// PExpireAt sets a key's expiry timestamp with millisecond precision.
func (c *ScopedClient) PExpireAt(ctx context.Context, key string, tm time.Time) (bool, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	ok, err := c.raw.PExpireAt(ctx, c.FullKey(key), tm).Result()
	if err != nil {
		return false, c.observe(err)
	}
	return ok, nil
}

// TTL returns the remaining time to live of key.
func (c *ScopedClient) TTL(ctx context.Context, key string) (time.Duration, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	d, err := c.raw.TTL(ctx, c.FullKey(key)).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return d, nil
}

// PTTL returns the remaining time to live of key in milliseconds.
func (c *ScopedClient) PTTL(ctx context.Context, key string) (time.Duration, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	d, err := c.raw.PTTL(ctx, c.FullKey(key)).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return d, nil
}

// Ping verifies the underlying connection without touching a business key.
func (c *ScopedClient) Ping(ctx context.Context) error {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	if err := c.raw.Ping(ctx).Err(); err != nil {
		return c.observe(err)
	}
	return nil
}

// StreamEntry is one decoded Redis Stream entry.
type StreamEntry struct {
	ID     string
	Values map[string]string
}

func decodeStreamEntry(entry goredis.XMessage) StreamEntry {
	values := make(map[string]string, len(entry.Values))
	for key, raw := range entry.Values {
		if str, ok := raw.(string); ok {
			values[key] = str
			continue
		}
		values[key] = fmt.Sprint(raw)
	}
	return StreamEntry{ID: entry.ID, Values: values}
}

func decodeStreamEntries(entries []goredis.XMessage) []StreamEntry {
	out := make([]StreamEntry, len(entries))
	for i, entry := range entries {
		out[i] = decodeStreamEntry(entry)
	}
	return out
}

// XAdd appends one entry. An empty entryID asks Redis to allocate one; a
// non-zero maxLen applies approximate trimming so a stream cannot grow without
// bound.
func (c *ScopedClient) XAdd(
	ctx context.Context,
	key, entryID string,
	values map[string]any,
	maxLen int64,
) (string, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	id, err := c.raw.XAdd(ctx, &goredis.XAddArgs{
		Stream: c.FullKey(key),
		ID:     entryID,
		MaxLen: maxLen,
		Approx: maxLen > 0,
		Values: values,
	}).Result()
	if err != nil {
		return "", c.observe(err)
	}
	return id, nil
}

// XRange reads a bounded, inclusive range from a stream.
func (c *ScopedClient) XRange(ctx context.Context, key, start, stop string, count int64) ([]StreamEntry, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	entries, err := c.raw.XRangeN(ctx, c.FullKey(key), start, stop, count).Result()
	if err != nil {
		return nil, c.observe(err)
	}
	return decodeStreamEntries(entries), nil
}

// XRevRange reads a bounded range newest-first from a stream.
func (c *ScopedClient) XRevRange(ctx context.Context, key, start, stop string, count int64) ([]StreamEntry, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	entries, err := c.raw.XRevRangeN(ctx, c.FullKey(key), start, stop, count).Result()
	if err != nil {
		return nil, c.observe(err)
	}
	return decodeStreamEntries(entries), nil
}

// XReadBlock waits until entries after afterID are available or block elapses.
// A timeout is a normal empty result.
func (c *ScopedClient) XReadBlock(
	ctx context.Context,
	key, afterID string,
	block time.Duration,
	count int64,
) ([]StreamEntry, error) {
	readCtx := ctx
	cancel := func() {}
	if c.cmdTimeout > 0 {
		readCtx, cancel = context.WithTimeout(ctx, c.cmdTimeout)
	}
	defer cancel()
	streams, err := c.raw.XRead(readCtx, &goredis.XReadArgs{
		Streams: []string{c.FullKey(key), afterID},
		Count:   count,
		Block:   block,
	}).Result()
	if errors.Is(err, goredis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, c.observe(err)
	}
	if len(streams) == 0 {
		return nil, nil
	}
	return decodeStreamEntries(streams[0].Messages), nil
}

// Incr atomically increments key by 1.
func (c *ScopedClient) Incr(ctx context.Context, key string) (int64, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	v, err := c.raw.Incr(ctx, c.FullKey(key)).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return v, nil
}

// Decr atomically decrements key by 1.
func (c *ScopedClient) Decr(ctx context.Context, key string) (int64, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	v, err := c.raw.Decr(ctx, c.FullKey(key)).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return v, nil
}

// MGet fetches multiple string keys, returning nil entries for missing keys.
func (c *ScopedClient) MGet(ctx context.Context, keys ...string) ([]*string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	rawVals, err := c.raw.MGet(ctx, c.fullKeys(keys)...).Result()
	if err != nil {
		return nil, c.observe(err)
	}
	out := make([]*string, len(rawVals))
	for i, item := range rawVals {
		if item == nil {
			continue
		}
		if s, ok := item.(string); ok {
			out[i] = &s
		} else {
			s := fmt.Sprint(item)
			out[i] = &s
		}
	}
	return out, nil
}

// HGet reads one hash field.
func (c *ScopedClient) HGet(ctx context.Context, key, field string) (string, bool, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	val, err := c.raw.HGet(ctx, c.FullKey(key), field).Result()
	if errors.Is(err, goredis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, c.observe(err)
	}
	return val, true, nil
}

// HSet writes one or more hash field/value pairs.
func (c *ScopedClient) HSet(ctx context.Context, key string, values ...any) (int64, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	n, err := c.raw.HSet(ctx, c.FullKey(key), values...).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return n, nil
}

// HDel deletes hash fields.
func (c *ScopedClient) HDel(ctx context.Context, key string, fields ...string) (int64, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	n, err := c.raw.HDel(ctx, c.FullKey(key), fields...).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return n, nil
}

// HGetAll reads all hash fields.
func (c *ScopedClient) HGetAll(ctx context.Context, key string) (map[string]string, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	m, err := c.raw.HGetAll(ctx, c.FullKey(key)).Result()
	if err != nil {
		return nil, c.observe(err)
	}
	return m, nil
}

// Eval runs a Lua script with all keys automatically prefixed.
func (c *ScopedClient) Eval(ctx context.Context, script string, keys []string, args ...any) (any, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	res, err := c.raw.Eval(ctx, script, c.fullKeys(keys), args...).Result()
	if errors.Is(err, goredis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, c.observe(err)
	}
	return res, nil
}

// EvalScript runs a pre-hashed *goredis.Script (EVALSHA with EVAL fallback) with all keys prefixed.
func (c *ScopedClient) EvalScript(ctx context.Context, script *goredis.Script, keys []string, args ...any) (any, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	res, err := script.Run(ctx, c.raw, c.fullKeys(keys), args...).Result()
	if errors.Is(err, goredis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, c.observe(err)
	}
	return res, nil
}

// NewScript constructs a reusable Lua script handle for EvalScript.
func NewScript(src string) *goredis.Script {
	return goredis.NewScript(src)
}

// Pipeline starts a prefixed Redis pipeline.
func (c *ScopedClient) Pipeline() *ScopedPipeline {
	return &ScopedPipeline{
		client: c,
		pipe:   c.raw.Pipeline(),
	}
}

// ScopedPipeline batches commands under a ScopedClient's prefix and failure observer.
type ScopedPipeline struct {
	client *ScopedClient
	pipe   goredis.Pipeliner
}

func (p *ScopedPipeline) Set(ctx context.Context, key string, value any, ttl time.Duration) *goredis.StatusCmd {
	return p.pipe.Set(ctx, p.client.FullKey(key), value, ttl)
}

func (p *ScopedPipeline) Del(ctx context.Context, keys ...string) *goredis.IntCmd {
	return p.pipe.Del(ctx, p.client.fullKeys(keys)...)
}

func (p *ScopedPipeline) Expire(ctx context.Context, key string, ttl time.Duration) *goredis.BoolCmd {
	return p.pipe.Expire(ctx, p.client.FullKey(key), ttl)
}

func (p *ScopedPipeline) Incr(ctx context.Context, key string) *goredis.IntCmd {
	return p.pipe.Incr(ctx, p.client.FullKey(key))
}

func (p *ScopedPipeline) Decr(ctx context.Context, key string) *goredis.IntCmd {
	return p.pipe.Decr(ctx, p.client.FullKey(key))
}

func (p *ScopedPipeline) HSet(ctx context.Context, key string, values ...any) *goredis.IntCmd {
	return p.pipe.HSet(ctx, p.client.FullKey(key), values...)
}

func (p *ScopedPipeline) HDel(ctx context.Context, key string, fields ...string) *goredis.IntCmd {
	return p.pipe.HDel(ctx, p.client.FullKey(key), fields...)
}

// Exec executes all queued pipeline commands.
func (p *ScopedPipeline) Exec(ctx context.Context) ([]goredis.Cmder, error) {
	ctx, cancel := p.client.withTimeout(ctx)
	defer cancel()
	cmds, err := p.pipe.Exec(ctx)
	if err != nil && !errors.Is(err, goredis.Nil) {
		return cmds, p.client.observe(err)
	}
	return cmds, nil
}

// StreamEntry is one Redis Streams entry.
type StreamEntry struct {
	ID     string
	Values map[string]any
}

// XAdd appends one entry to a Redis stream and returns its generated id.
func (c *ScopedClient) XAdd(ctx context.Context, key string, values map[string]any) (string, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	id, err := c.raw.XAdd(ctx, &goredis.XAddArgs{
		Stream: c.FullKey(key),
		Values: values,
	}).Result()
	if err != nil {
		return "", c.observe(err)
	}
	return id, nil
}

// XRange reads entries in [start, stop] order.
func (c *ScopedClient) XRange(ctx context.Context, key, start, stop string) ([]StreamEntry, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	rows, err := c.raw.XRange(ctx, c.FullKey(key), start, stop).Result()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, nil
		}
		return nil, c.observe(err)
	}
	entries := make([]StreamEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, StreamEntry{ID: row.ID, Values: row.Values})
	}
	return entries, nil
}

// XLen returns the current length of a Redis stream.
func (c *ScopedClient) XLen(ctx context.Context, key string) (int64, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	n, err := c.raw.XLen(ctx, c.FullKey(key)).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return n, nil
}

// Publish broadcasts a Pub/Sub message. Channels are used verbatim so callers
// can apply their own namespace/prefix policy.
func (c *ScopedClient) Publish(ctx context.Context, channel string, payload any) (int64, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	n, err := c.raw.Publish(ctx, channel, payload).Result()
	if err != nil {
		return 0, c.observe(err)
	}
	return n, nil
}

// PubSubMessage is one received Pub/Sub message.
type PubSubMessage struct {
	Channel string
	Payload []byte
}

// PubSub wraps a go-redis PubSub subscription so domain packages do not need
// to import the raw Redis client.
type PubSub struct {
	raw *goredis.PubSub
}

// Subscribe subscribes to channels without command timeouts (receive blocks).
func (c *ScopedClient) Subscribe(ctx context.Context, channels ...string) (*PubSub, error) {
	sub := c.raw.Subscribe(ctx, channels...)
	if _, err := sub.Receive(ctx); err != nil {
		_ = sub.Close()
		return nil, c.observe(err)
	}
	return &PubSub{raw: sub}, nil
}

// Receive blocks until the next message or ctx cancellation.
func (p *PubSub) Receive(ctx context.Context) (*PubSubMessage, error) {
	if p == nil || p.raw == nil {
		return nil, errors.New("redis: nil pubsub")
	}
	msg, err := p.raw.ReceiveMessage(ctx)
	if err != nil {
		return nil, err
	}
	return &PubSubMessage{Channel: msg.Channel, Payload: []byte(msg.Payload)}, nil
}

// Close releases the subscription connection.
func (p *PubSub) Close() error {
	if p == nil || p.raw == nil {
		return nil
	}
	return p.raw.Close()
}
