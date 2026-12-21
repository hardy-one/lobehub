package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func newSessionActor(t *testing.T, userID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, "")
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func newAPIKeyActor(t *testing.T, userID string, scopes []string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAPIKeyPrincipal(userID, "", scopes)
	if err != nil {
		t.Fatalf("NewAPIKeyPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func TestRateLimiterTokenBucketWithInjectedClock(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	limiter, err := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Enabled:       true,
		RatePerSecond: 2,
		Burst:         3,
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewRateLimiter: %v", err)
	}

	for i := 0; i < 3; i++ {
		allowed, wait := limiter.Allow("api_key:key_1")
		if !allowed || wait != 0 {
			t.Fatalf("burst call %d = (%v, %s), want (true, 0)", i, allowed, wait)
		}
	}
	allowed, wait := limiter.Allow("api_key:key_1")
	if allowed {
		t.Fatal("call over burst allowed")
	}
	if wait != 500*time.Millisecond {
		t.Fatalf("wait = %s, want 500ms", wait)
	}
	if got := middleware.RetryAfterSeconds(wait); got != 1 {
		t.Fatalf("RetryAfterSeconds(500ms) = %d, want 1", got)
	}

	if allowed, _ := limiter.Allow("api_key:key_2"); !allowed {
		t.Fatal("other key must have an independent bucket")
	}

	now = now.Add(250 * time.Millisecond)
	allowed, wait = limiter.Allow("api_key:key_1")
	if allowed || wait != 250*time.Millisecond {
		t.Fatalf("after 250ms = (%v, %s), want (false, 250ms)", allowed, wait)
	}

	now = now.Add(250 * time.Millisecond)
	allowed, wait = limiter.Allow("api_key:key_1")
	if !allowed || wait != 0 {
		t.Fatalf("after full refill = (%v, %s), want (true, 0)", allowed, wait)
	}
	allowed, wait = limiter.Allow("api_key:key_1")
	if allowed || wait != 500*time.Millisecond {
		t.Fatalf("token consumed = (%v, %s), want (false, 500ms)", allowed, wait)
	}

	now = now.Add(10 * time.Second)
	for i := 0; i < 3; i++ {
		if allowed, _ := limiter.Allow("api_key:key_1"); !allowed {
			t.Fatalf("refill capped at burst: call %d denied", i)
		}
	}
	if allowed, _ := limiter.Allow("api_key:key_1"); allowed {
		t.Fatal("bucket must cap at burst, not accumulate more tokens")
	}
}

func TestRateLimiterDisabledNilAndDefaults(t *testing.T) {
	disabled, err := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Enabled:       false,
		RatePerSecond: 1,
		Burst:         1,
	})
	if err != nil {
		t.Fatalf("NewRateLimiter disabled: %v", err)
	}
	for i := 0; i < 10; i++ {
		if allowed, wait := disabled.Allow("any"); !allowed || wait != 0 {
			t.Fatalf("disabled call %d = (%v, %s), want (true, 0)", i, allowed, wait)
		}
	}

	var nilLimiter *middleware.RateLimiter
	if allowed, wait := nilLimiter.Allow("any"); !allowed || wait != 0 {
		t.Fatalf("nil limiter = (%v, %s), want (true, 0)", allowed, wait)
	}

	defaults := middleware.DefaultRateLimitConfig()
	if !defaults.Enabled ||
		defaults.RatePerSecond != middleware.DefaultRateLimitPerSecond ||
		defaults.Burst != middleware.DefaultRateLimitBurst {
		t.Fatalf("default rate limit config = %+v", defaults)
	}

	zero, err := middleware.NewRateLimiter(middleware.RateLimitConfig{Enabled: true})
	if err != nil {
		t.Fatalf("NewRateLimiter zero: %v", err)
	}
	for i := 0; i < middleware.DefaultRateLimitBurst; i++ {
		if allowed, _ := zero.Allow("burst"); !allowed {
			t.Fatalf("default burst denied at call %d", i)
		}
	}
	allowed, wait := zero.Allow("burst")
	if allowed {
		t.Fatal("default burst did not enforce limit")
	}
	wantWait := time.Duration(float64(time.Second) / middleware.DefaultRateLimitPerSecond)
	if wait != wantWait {
		t.Fatalf("default wait = %s, want %s", wait, wantWait)
	}
}

func TestNewRateLimiterRejectsNegativeConfig(t *testing.T) {
	if _, err := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Enabled:       true,
		RatePerSecond: -1,
	}); err == nil {
		t.Fatal("negative rate accepted")
	}
	if _, err := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Enabled: true,
		Burst:   -1,
	}); err == nil {
		t.Fatal("negative burst accepted")
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	cases := []struct {
		wait time.Duration
		want int
	}{
		{wait: 0, want: 1},
		{wait: -5 * time.Second, want: 1},
		{wait: time.Millisecond, want: 1},
		{wait: time.Second, want: 1},
		{wait: 1001 * time.Millisecond, want: 2},
		{wait: 2500 * time.Millisecond, want: 3},
	}
	for _, tc := range cases {
		if got := middleware.RetryAfterSeconds(tc.wait); got != tc.want {
			t.Fatalf("RetryAfterSeconds(%s) = %d, want %d", tc.wait, got, tc.want)
		}
	}
}

func TestDefaultRateLimitKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.RemoteAddr = "198.51.100.7:4321"

	sessionActor := newSessionActor(t, "user_1")
	sessionOutcome := &authn.AuthOutcome{
		Actor:         sessionActor,
		PrincipalType: kernel.PrincipalBrowserSession,
	}

	apiKeyActor := newAPIKeyActor(t, "user_1", []string{"file:read"})
	apiKeyOutcome := &authn.AuthOutcome{
		Actor:         apiKeyActor,
		PrincipalType: kernel.PrincipalAPIKey,
		APIKey: &authn.APIKeyResult{
			Actor:    apiKeyActor,
			APIKeyID: "key_1",
			UserID:   "user_1",
			Scopes:   []string{"file:read"},
		},
	}
	emptyKeyOutcome := &authn.AuthOutcome{
		Actor:         sessionActor,
		PrincipalType: kernel.PrincipalAPIKey,
		APIKey:        &authn.APIKeyResult{Actor: apiKeyActor, UserID: "user_1"},
	}

	cases := []struct {
		name    string
		req     *http.Request
		outcome *authn.AuthOutcome
		edge    authn.EdgeInfo
		want    string
	}{
		{
			name:    "api key id wins",
			req:     req,
			outcome: apiKeyOutcome,
			edge:    authn.EdgeInfo{ClientIP: "203.0.113.9"},
			want:    "api_key:key_1",
		},
		{
			name:    "missing api key id falls back to user",
			req:     req,
			outcome: emptyKeyOutcome,
			want:    "user:user_1",
		},
		{
			name:    "session user",
			req:     req,
			outcome: sessionOutcome,
			want:    "user:user_1",
		},
		{
			name: "trusted edge client ip",
			req:  req,
			edge: authn.EdgeInfo{ClientIP: "203.0.113.9"},
			want: "client:203.0.113.9",
		},
		{
			name: "remote addr host",
			req:  req,
			want: "client:198.51.100.7",
		},
		{
			name: "remote addr without port",
			req: &http.Request{
				RemoteAddr: "198.51.100.8",
			},
			want: "client:198.51.100.8",
		},
		{
			name: "unknown",
			want: "client:unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := middleware.DefaultRateLimitKey(tc.req, tc.outcome, tc.edge); got != tc.want {
				t.Fatalf("key = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRateLimiterPrunesBoundedMap(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	limiter, err := middleware.NewRateLimiter(middleware.RateLimitConfig{
		Enabled:       true,
		RatePerSecond: 1,
		Burst:         1,
		Clock:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewRateLimiter: %v", err)
	}
	for i := 0; i < 10_000; i++ {
		if allowed, _ := limiter.Allow("client:" + strconv.Itoa(i)); !allowed {
			t.Fatalf("new key %d was denied", i)
		}
	}
	// The limiter must keep accepting new buckets after pruning.
	if allowed, _ := limiter.Allow("client:after-prune"); !allowed {
		t.Fatal("new key denied after pruning")
	}
}
