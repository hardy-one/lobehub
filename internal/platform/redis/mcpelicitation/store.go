// Package mcpelicitation provides a Redis-backed storage adapter for MCP
// elicitation state through the platform Redis manager. Payloads remain opaque
// to this package; callers own their serialization and privacy.
package mcpelicitation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// DefaultTTL bounds abandoned elicitation records in Redis.
	DefaultTTL = 24 * time.Hour

	keyPrefix = "mcp:elicitation:v1:"
)

var (
	// ErrUnavailable is returned when Redis is disabled or unreachable.
	ErrUnavailable = errors.New("mcp elicitation redis is unavailable")
	// ErrNotFound is returned when no record exists for an id.
	ErrNotFound = errors.New("mcp elicitation record not found")
	// ErrConflict is returned when create collides or update sees a stale version.
	ErrConflict = errors.New("mcp elicitation record version conflict")
	// ErrInvalid is returned when a stored envelope cannot be decoded.
	ErrInvalid = errors.New("mcp elicitation record is invalid")
)

type envelope struct {
	Version uint64 `json:"version"`
	Payload string `json:"payload"`
}

var (
	createScript = platformredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then return 0 end
redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2])
return 1
`)

	// Returns 1 on success, 0 on version conflict, -1 when missing, -2 on corrupt data.
	updateScript = platformredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return -1 end
local ok, state = pcall(cjson.decode, raw)
if not ok or type(state) ~= 'table' then return -2 end
if tonumber(state.version) ~= tonumber(ARGV[1]) then return 0 end
redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3])
return 1
`)
)

// Store implements the opaque MCP elicitation store over Redis.
type Store struct {
	mgr *platformredis.Manager
	ttl time.Duration
}

// Option customizes a Store.
type Option func(*Store)

// WithTTL overrides the record expiry. Non-positive values keep DefaultTTL.
func WithTTL(ttl time.Duration) Option {
	return func(s *Store) {
		if ttl > 0 {
			s.ttl = ttl
		}
	}
}

// New creates a Redis-backed elicitation store. A nil manager yields an
// unavailable store whose operations fail closed.
func New(mgr *platformredis.Manager, opts ...Option) *Store {
	s := &Store{mgr: mgr, ttl: DefaultTTL}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Key builds the Redis key for one elicitation id under the integrations scope.
func Key(id string) string {
	return keyPrefix + strings.TrimSpace(id)
}

func (s *Store) client(ctx context.Context) *platformredis.ScopedClient {
	if s == nil || s.mgr == nil {
		return nil
	}
	return s.mgr.ServiceClient(ctx, platformredis.ScopeIntegrations)
}

func (s *Store) ttlMillis() int64 {
	ttl := s.ttl
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return ttl.Milliseconds()
}

func encodeEnvelope(version uint64, payload []byte) ([]byte, error) {
	return json.Marshal(envelope{
		Version: version,
		Payload: base64.StdEncoding.EncodeToString(payload),
	})
}

func decodeEnvelope(raw string) ([]byte, uint64, error) {
	var state envelope
	if err := json.Unmarshal([]byte(raw), &state); err != nil || state.Version == 0 {
		return nil, 0, ErrInvalid
	}
	payload, err := base64.StdEncoding.DecodeString(state.Payload)
	if err != nil {
		return nil, 0, ErrInvalid
	}
	return payload, state.Version, nil
}

// Create stores a new version-1 record.
func (s *Store) Create(ctx context.Context, id string, payload []byte) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrInvalid
	}
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	encoded, err := encodeEnvelope(1, payload)
	if err != nil {
		return ErrInvalid
	}
	result, err := client.EvalScript(
		ctx,
		createScript,
		[]string{Key(id)},
		string(encoded),
		s.ttlMillis(),
	)
	if err != nil {
		return err
	}
	if value, ok := result.(int64); ok && value == 1 {
		return nil
	}
	return ErrConflict
}

// Get loads the payload and current version.
func (s *Store) Get(ctx context.Context, id string) ([]byte, uint64, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, 0, ErrNotFound
	}
	client := s.client(ctx)
	if client == nil {
		return nil, 0, ErrUnavailable
	}
	raw, ok, err := client.Get(ctx, Key(id))
	if err != nil {
		return nil, 0, err
	}
	if !ok {
		return nil, 0, ErrNotFound
	}
	return decodeEnvelope(raw)
}

// Update replaces a payload when expectedVersion matches and increments the version.
func (s *Store) Update(
	ctx context.Context,
	id string,
	expectedVersion uint64,
	payload []byte,
) (uint64, error) {
	id = strings.TrimSpace(id)
	if id == "" || expectedVersion == 0 {
		return 0, ErrNotFound
	}
	client := s.client(ctx)
	if client == nil {
		return 0, ErrUnavailable
	}
	nextVersion := expectedVersion + 1
	encoded, err := encodeEnvelope(nextVersion, payload)
	if err != nil {
		return 0, ErrInvalid
	}
	result, err := client.EvalScript(
		ctx,
		updateScript,
		[]string{Key(id)},
		expectedVersion,
		string(encoded),
		s.ttlMillis(),
	)
	if err != nil {
		return 0, err
	}
	value, _ := result.(int64)
	switch value {
	case 1:
		return nextVersion, nil
	case 0:
		return 0, ErrConflict
	case -1:
		return 0, ErrNotFound
	default:
		return 0, ErrInvalid
	}
}

// Delete removes a record.
func (s *Store) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrNotFound
	}
	client := s.client(ctx)
	if client == nil {
		return ErrUnavailable
	}
	removed, err := client.Del(ctx, Key(id))
	if err != nil {
		return err
	}
	if removed == 0 {
		return ErrNotFound
	}
	return nil
}
