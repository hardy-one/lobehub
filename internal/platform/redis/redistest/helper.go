package redistest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/hardy-one/lobehub-native/internal/kernel"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const DefaultRedisURL = "redis://127.0.0.1:6379"

// Env provides an isolated real-Redis test environment backed by a unique key prefix.
// It NEVER runs FLUSHDB or FLUSHALL and cleans up only keys under Prefix on t.Cleanup.
type Env struct {
	URL     string
	Prefix  string
	Clock   *kernel.FixedClock
	Manager *platformredis.Manager
	Raw     *goredis.Client
}

// RedisURL returns REDIS_TEST_URL or defaults to local Docker lobe-redis (127.0.0.1:6379).
func RedisURL() string {
	if u := strings.TrimSpace(os.Getenv("REDIS_TEST_URL")); u != "" {
		return u
	}
	return DefaultRedisURL
}

// NewEnv initializes an isolated real-Redis test environment. It fails the test
// immediately if Redis is unreachable (never skips).
func NewEnv(t testing.TB, mutateCfg ...func(*platformredis.Config)) *Env {
	t.Helper()

	rawURL := RedisURL()
	opts, err := goredis.ParseURL(rawURL)
	if err != nil {
		t.Fatalf("redistest: invalid redis url %q: %v", rawURL, err)
	}
	raw := goredis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := raw.Ping(ctx).Err(); err != nil {
		_ = raw.Close()
		t.Fatalf("redistest: real redis at %q unreachable (must not skip): %v", rawURL, err)
	}

	prefix := uniquePrefix(t.Name())
	clock := kernel.NewFixedClock(time.Now().UTC().Truncate(time.Millisecond))

	cfg := platformredis.Config{
		URL:                   rawURL,
		Prefix:                prefix,
		AgentRuntimePrefix:    prefix,
		AcquireTimeout:        platformredis.DefaultAcquireTimeout,
		ConnectTimeout:        platformredis.DefaultConnectTimeout,
		CommandTimeout:        platformredis.DefaultCommandTimeout,
		Cooldown:              platformredis.DefaultCooldown,
		PatientConnectTimeout: platformredis.DefaultPatientConnectTimeout,
		PatientCommandTimeout: platformredis.DefaultPatientCommandTimeout,
		Clock:                 clock,
	}
	for _, fn := range mutateCfg {
		if fn != nil {
			fn(&cfg)
		}
	}

	mgr := platformredis.NewManager(cfg)

	env := &Env{
		URL:     rawURL,
		Prefix:  prefix,
		Clock:   clock,
		Manager: mgr,
		Raw:     raw,
	}

	t.Cleanup(func() {
		env.CleanupPrefix(t)
		_ = mgr.Close()
		_ = raw.Close()
	})

	return env
}

// FullKey builds the physical Redis key under this test env's unique prefix and scope.
func (e *Env) FullKey(scope platformredis.Scope, relKey string) string {
	return platformredis.ScopePrefix(e.Prefix, scope) + ":" + relKey
}

// RuntimeFullKey builds the physical Redis key for AgentRuntimeClient under this test env's prefix.
func (e *Env) RuntimeFullKey(relKey string) string {
	return e.Prefix + ":" + relKey
}

// CleanupPrefix deletes only keys matching "<Prefix>:*" using SCAN + DEL.
func (e *Env) CleanupPrefix(t testing.TB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var cursor uint64
	pattern := e.Prefix + ":*"
	for {
		keys, next, err := e.Raw.Scan(ctx, cursor, pattern, 200).Result()
		if err != nil {
			t.Errorf("redistest: scan cleanup %q failed: %v", pattern, err)
			return
		}
		if len(keys) > 0 {
			if err := e.Raw.Del(ctx, keys...).Err(); err != nil {
				t.Errorf("redistest: del cleanup %q failed: %v", pattern, err)
				return
			}
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
}

func uniquePrefix(name string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	safe := strings.NewReplacer("/", "-", " ", "_", ":", "_").Replace(name)
	if len(safe) > 40 {
		safe = safe[:40]
	}
	return fmt.Sprintf("lobe-go-test-%s-%d-%s", safe, time.Now().UnixNano(), hex.EncodeToString(b[:]))
}
