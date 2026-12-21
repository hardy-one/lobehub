package middleware

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

const (
	// DefaultRateLimitPerSecond is the conservative per-actor default refill
	// rate used by the edge server when no explicit rate is configured.
	DefaultRateLimitPerSecond = 50.0
	// DefaultRateLimitBurst is the conservative per-actor default bucket size.
	DefaultRateLimitBurst = 100

	maxTrackedBuckets = 4096
)

// RateLimitConfig configures an in-memory per-key token bucket.
type RateLimitConfig struct {
	// Enabled toggles enforcement. A disabled limiter allows every request.
	Enabled bool
	// RatePerSecond is the sustained token refill rate per key. Zero uses
	// DefaultRateLimitPerSecond; negative is invalid.
	RatePerSecond float64
	// Burst is the bucket capacity per key. Zero uses DefaultRateLimitBurst;
	// negative is invalid.
	Burst int
	// Clock optionally injects time for deterministic tests.
	Clock func() time.Time
}

// DefaultRateLimitConfig returns the conservative default enabled config.
func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		Enabled:       true,
		RatePerSecond: DefaultRateLimitPerSecond,
		Burst:         DefaultRateLimitBurst,
	}
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

// RateLimiter is a concurrency-safe in-memory token bucket keyed by actor or
// client identifier. Buckets live only in this process.
type RateLimiter struct {
	enabled bool
	rate    float64
	burst   float64
	clock   func() time.Time

	mu      sync.Mutex
	buckets map[string]*tokenBucket
}

// NewRateLimiter validates cfg and returns a limiter.
func NewRateLimiter(cfg RateLimitConfig) (*RateLimiter, error) {
	if cfg.RatePerSecond < 0 {
		return nil, fmt.Errorf("middleware: rate limit per second must not be negative: %v", cfg.RatePerSecond)
	}
	if cfg.Burst < 0 {
		return nil, fmt.Errorf("middleware: rate limit burst must not be negative: %d", cfg.Burst)
	}
	rate := cfg.RatePerSecond
	if rate == 0 {
		rate = DefaultRateLimitPerSecond
	}
	burst := cfg.Burst
	if burst == 0 {
		burst = DefaultRateLimitBurst
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return &RateLimiter{
		enabled: cfg.Enabled,
		rate:    rate,
		burst:   float64(burst),
		clock:   clock,
		buckets: make(map[string]*tokenBucket),
	}, nil
}

// Allow consumes one token for key. When the bucket is empty it returns false
// and the duration until one token is available. A nil or disabled limiter
// always allows.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	if l == nil || !l.enabled {
		return true, 0
	}
	key = strings.TrimSpace(key)
	if key == "" {
		key = "unknown"
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock()
	bucket, exists := l.buckets[key]
	if !exists {
		bucket = &tokenBucket{tokens: l.burst, last: now}
		l.buckets[key] = bucket
		if len(l.buckets) > maxTrackedBuckets {
			l.pruneLocked(now)
		}
	}
	if now.Before(bucket.last) {
		// A clock moved backwards; do not add tokens, just resynchronize.
		bucket.last = now
	} else {
		elapsed := now.Sub(bucket.last).Seconds()
		if elapsed > 0 {
			bucket.tokens = math.Min(l.burst, bucket.tokens+elapsed*l.rate)
			bucket.last = now
		}
	}

	if bucket.tokens >= 1 {
		bucket.tokens -= 1
		return true, 0
	}

	deficit := 1 - bucket.tokens
	// Round up to milliseconds so advancing the clock by the returned duration
	// deterministically yields a full token.
	waitMillis := math.Ceil(deficit / l.rate * 1000)
	if waitMillis < 1 {
		waitMillis = 1
	}
	return false, time.Duration(waitMillis) * time.Millisecond
}

func (l *RateLimiter) pruneLocked(now time.Time) {
	if len(l.buckets) <= maxTrackedBuckets {
		return
	}
	idle := time.Duration(l.burst / l.rate * float64(time.Second))
	if idle < time.Minute {
		idle = time.Minute
	}
	for key, bucket := range l.buckets {
		if bucket.tokens >= l.burst && now.Sub(bucket.last) >= idle {
			delete(l.buckets, key)
		}
	}
	if len(l.buckets) <= maxTrackedBuckets {
		return
	}
	// Hard cap: drop the least recently used half if every bucket is still
	// active. The map stays bounded regardless of the key cardinality.
	type bucketAge struct {
		key  string
		last time.Time
	}
	ages := make([]bucketAge, 0, len(l.buckets))
	for key, bucket := range l.buckets {
		ages = append(ages, bucketAge{key: key, last: bucket.last})
	}
	sort.Slice(ages, func(i, j int) bool { return ages[i].last.Before(ages[j].last) })
	for _, age := range ages[:maxTrackedBuckets/2] {
		delete(l.buckets, age.key)
	}
	if len(l.buckets) <= maxTrackedBuckets {
		return
	}
	// Defensive fallback if the cap is ever lowered below the tracked size.
	for key := range l.buckets {
		delete(l.buckets, key)
		if len(l.buckets) <= maxTrackedBuckets {
			break
		}
	}
}

// RetryAfterSeconds converts a retry duration into a positive integer
// Retry-After header value.
func RetryAfterSeconds(wait time.Duration) int {
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}

// RateLimitKeyFunc selects the limiter bucket key for an authenticated request.
type RateLimitKeyFunc func(r *http.Request, outcome *authn.AuthOutcome, edge authn.EdgeInfo) string

// DefaultRateLimitKey prefers the verified API key id, then the authenticated
// user id, then the trusted client IP or TCP peer address. It never reads a
// client-supplied forwarding header directly.
func DefaultRateLimitKey(r *http.Request, outcome *authn.AuthOutcome, edge authn.EdgeInfo) string {
	if outcome != nil && outcome.APIKey != nil {
		if id := strings.TrimSpace(outcome.APIKey.APIKeyID); id != "" {
			return "api_key:" + id
		}
	}
	if outcome != nil && outcome.Actor != nil {
		if userID := strings.TrimSpace(outcome.Actor.UserID()); userID != "" {
			return "user:" + userID
		}
		if clientIP := strings.TrimSpace(outcome.Actor.ClientIP()); clientIP != "" {
			return "client:" + clientIP
		}
	}
	if clientIP := strings.TrimSpace(edge.ClientIP); clientIP != "" {
		return "client:" + clientIP
	}
	if r != nil {
		host := strings.TrimSpace(r.RemoteAddr)
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			host = parsedHost
		}
		if host != "" {
			return "client:" + host
		}
	}
	return "client:unknown"
}
