// Package agentlease implements the Redis fast-path operation lease lock that
// mirrors the PostgreSQL operation_leases fencing token. The PG lease remains
// authoritative; this lock prevents thundering-herd step attempts across
// workers while PG enforces fencing at commit time.
package agentlease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// DefaultTTL is the default Redis lease ttl.
	DefaultTTL = 30 * time.Second
	// KeyPrefix mirrors `operation_lease:<operationId>`.
	KeyPrefix = "operation_lease:"
)

// ErrUnavailable is returned when Redis is unavailable.
var ErrUnavailable = errors.New("redis unavailable for operation lease")

// Key builds the operation lease Redis key.
func Key(operationID string) string { return KeyPrefix + operationID }

var acquireScript = platformredis.NewScript(`
local ok = redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2], 'NX')
if ok then return 1 end
return 0
`)

var renewScript = platformredis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`)

var releaseScript = platformredis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
redis.call('DEL', KEYS[1])
return 1
`)

type leaseValue struct {
	OwnerID      string `json:"ownerId"`
	FencingToken int64  `json:"fencingToken"`
}

// Store is the Redis operation lease client.
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentlease Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

func (s *Store) client(ctx context.Context) *platformredis.ScopedClient {
	if s == nil || s.mgr == nil {
		return nil
	}
	return s.mgr.AgentRuntimeClient(ctx)
}

func encode(ownerID string, fencingToken int64) (string, error) {
	raw, err := json.Marshal(leaseValue{OwnerID: ownerID, FencingToken: fencingToken})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// Acquire tries to claim the Redis lock for (ownerID, fencingToken). It
// returns (true, nil) when the lock was newly acquired, (false, nil) when
// another owner holds an unexpired lock.
func (s *Store) Acquire(
	ctx context.Context,
	operationID, ownerID string,
	fencingToken int64,
	ttl time.Duration,
) (bool, error) {
	client := s.client(ctx)
	if client == nil {
		return false, ErrUnavailable
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	value, err := encode(ownerID, fencingToken)
	if err != nil {
		return false, err
	}
	raw, err := client.EvalScript(
		ctx,
		acquireScript,
		[]string{Key(operationID)},
		value,
		fmt.Sprintf("%d", ttl.Milliseconds()),
	)
	if err != nil {
		return false, err
	}
	return scriptResultBool(raw)
}

// Renew extends the lock only when the stored (owner, fencing token) matches.
func (s *Store) Renew(
	ctx context.Context,
	operationID, ownerID string,
	fencingToken int64,
	ttl time.Duration,
) (bool, error) {
	client := s.client(ctx)
	if client == nil {
		return false, ErrUnavailable
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	value, err := encode(ownerID, fencingToken)
	if err != nil {
		return false, err
	}
	raw, err := client.EvalScript(
		ctx,
		renewScript,
		[]string{Key(operationID)},
		value,
		fmt.Sprintf("%d", ttl.Milliseconds()),
	)
	if err != nil {
		return false, err
	}
	return scriptResultBool(raw)
}

// Release deletes the lock only when the stored (owner, fencing token) matches.
func (s *Store) Release(
	ctx context.Context,
	operationID, ownerID string,
	fencingToken int64,
) (bool, error) {
	client := s.client(ctx)
	if client == nil {
		return false, ErrUnavailable
	}
	value, err := encode(ownerID, fencingToken)
	if err != nil {
		return false, err
	}
	raw, err := client.EvalScript(ctx, releaseScript, []string{Key(operationID)}, value)
	if err != nil {
		return false, err
	}
	return scriptResultBool(raw)
}

func scriptResultBool(raw any) (bool, error) {
	switch value := raw.(type) {
	case int64:
		return value == 1, nil
	case string:
		if value == "1" {
			return true, nil
		}
		return false, nil
	case []byte:
		return len(value) == 1 && value[0] == '1', nil
	default:
		return false, nil
	}
}
