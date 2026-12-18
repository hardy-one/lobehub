package redis_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestConfigFromLookup(t *testing.T) {
	env := map[string]string{
		"REDIS_URL":          "redis://127.0.0.1:6379",
		"REDIS_DATABASE":     "3",
		"REDIS_USERNAME":     "alice",
		"REDIS_PASSWORD":     "secret",
		"REDIS_TLS":          "true",
		"INTERNAL_REDIS_URL": "  redis://10.0.0.2:6379  ",
	}
	cfg := platformredis.ConfigFromLookup(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})

	if !cfg.Enabled() {
		t.Fatalf("expected Enabled()=true")
	}
	if cfg.Prefix != platformredis.DefaultPrefix {
		t.Fatalf("expected default prefix %q, got %q", platformredis.DefaultPrefix, cfg.Prefix)
	}
	if cfg.Database == nil || *cfg.Database != 3 {
		t.Fatalf("expected database 3, got %v", cfg.Database)
	}
	if cfg.Username != "alice" || cfg.Password != "secret" || !cfg.TLS {
		t.Fatalf("unexpected credentials/tls: %+v", cfg)
	}
	if cfg.InternalURL != "redis://10.0.0.2:6379" {
		t.Fatalf("expected trimmed InternalURL, got %q", cfg.InternalURL)
	}
	if cfg.AcquireTimeout != 1500*time.Millisecond || cfg.CommandTimeout != 1000*time.Millisecond || cfg.Cooldown != 30*time.Second {
		t.Fatalf("unexpected default timeouts: %+v", cfg)
	}

	env["DISABLE_REDIS"] = "1"
	env["REDIS_PREFIX"] = "staging"
	cfg2 := platformredis.ConfigFromLookup(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if cfg2.Enabled() {
		t.Fatalf("expected DISABLE_REDIS to disable Redis")
	}
	if cfg2.Prefix != "staging" {
		t.Fatalf("expected prefix staging, got %q", cfg2.Prefix)
	}
}

func TestScopesAndBaselineRegistry(t *testing.T) {
	scopes := platformredis.AllScopes()
	if len(scopes) != 19 {
		t.Fatalf("expected 19 scopes, got %d", len(scopes))
	}

	want := map[platformredis.Scope]platformredis.Namespace{
		platformredis.ScopeAgentAvailability: "agent-availability",
		platformredis.ScopeInboundWebhook:    "inbound-webhook",
		platformredis.ScopeAgentIdentity:     "agent-identity",
		platformredis.ScopeAgentRun:          "agentRun",
		platformredis.ScopeContextReplay:     "agentRun",
		platformredis.ScopeAgentSignal:       "agent-signal",
		platformredis.ScopeAgentStats:        "agentStats",
		platformredis.ScopeAgentSteer:        "agentSteer",
		platformredis.ScopeAgentTrace:        "agentTrace",
		platformredis.ScopeAIGeneration:      "aiGeneration",
		platformredis.ScopeBotDeferred:       "bot-deferred",
		platformredis.ScopeBotReply:          "bot-reply",
		platformredis.ScopeBotWake:           "bot-wake",
		platformredis.ScopeIntegrations:      "integrations",
		platformredis.ScopeOwnerBinding:      "bot",
		platformredis.ScopeLobeHub:           "lobechat",
		platformredis.ScopeOpenAPI:           "openapi",
		platformredis.ScopeQQPassive:         "qq-passive",
		platformredis.ScopeSendPathCache:     "sendPathCache",
	}
	for scope, ns := range want {
		got, ok := platformredis.ScopeNamespace(scope)
		if !ok || got != ns {
			t.Fatalf("scope %q: got (%q, %v), want (%q, true)", scope, got, ok, ns)
		}
		if pref := platformredis.ScopePrefix("prod", scope); pref != "prod:"+string(ns) {
			t.Fatalf("ScopePrefix(prod, %q) = %q", scope, pref)
		}
		if pref := platformredis.ScopePrefix("", scope); pref != string(ns) {
			t.Fatalf("ScopePrefix('', %q) = %q", scope, pref)
		}
	}

	domains := platformredis.BaselineDomains()
	if len(domains) != 38 {
		t.Fatalf("expected 38 baseline domains, got %d", len(domains))
	}
	wantNames := []string{
		"agentAvailability",
		"agentDocumentIndex",
		"agentIdentity",
		"agentRunContext",
		"agentRunSlots",
		"agentToolResults",
		"agentSignal",
		"agentStats",
		"botDeferred",
		"botReply",
		"botWake",
		"channelWatch",
		"connectorOAuth",
		"contextReplay",
		"deviceSystemInfo",
		"edgeConfig",
		"ephemeralSandbox",
		"gitHubRefs",
		"heteroCallerTools",
		"heteroControl",
		"heteroTraceLog",
		"inboundWebhook",
		"linear",
		"managedCredentialCommand",
		"managedCredentialRun",
		"mcpDeviceRelay",
		"openapi",
		"ownerBinding",
		"pageCollab",
		"qqPassive",
		"sandboxContext",
		"skillIndex",
		"skillTools",
		"steerQueue",
		"taskRunDelivery",
		"threadStartFence",
		"tweets",
		"workspaceRescan",
	}
	implemented := 0
	for i, d := range domains {
		if d.Name != wantNames[i] {
			t.Fatalf("domain[%d]: got %q, want %q", i, d.Name, wantNames[i])
		}
		if d.Package == "" {
			t.Fatalf("domain %q has empty Package", d.Name)
		}
		if !d.Implemented {
			t.Fatalf("domain %q has Implemented=false", d.Name)
		}
		implemented++
		t.Logf("[%02d] name=%s pkg=%s scope=%s ns=%s implemented=%v", i+1, d.Name, d.Package, d.Scope, d.Namespace, d.Implemented)
	}
	if implemented != 38 {
		t.Fatalf("expected 38 implemented baseline domains, got %d", implemented)
	}
}

func TestManagerPrefixCircuitBreakerAndPatientClient(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)

	// Verify prefix composition on real Redis.
	client := env.Manager.ServiceClient(ctx, platformredis.ScopeSendPathCache)
	if client == nil {
		t.Fatalf("expected non-nil service client")
	}
	if err := client.Set(ctx, "hello", "world", 30*time.Second); err != nil {
		t.Fatalf("set failed: %v", err)
	}
	rawVal, err := env.Raw.Get(ctx, env.FullKey(platformredis.ScopeSendPathCache, "hello")).Result()
	if err != nil || rawVal != "world" {
		t.Fatalf("expected raw key %q to hold 'world', got (%q, %v)", env.FullKey(platformredis.ScopeSendPathCache, "hello"), rawVal, err)
	}

	// Redis reply error (WRONGTYPE) MUST NOT trip the circuit breaker.
	if _, err := client.HSet(ctx, "hashkey", "f", "v"); err != nil {
		t.Fatalf("hset failed: %v", err)
	}
	_, _, err = client.Get(ctx, "hashkey")
	if err == nil || !platformredis.IsReplyError(err) {
		t.Fatalf("expected Redis reply error for GET on hash, got %v", err)
	}
	if env.Manager.IsCircuitOpen(platformredis.ScopeSendPathCache) {
		t.Fatalf("reply error must not open circuit")
	}

	// Opening circuit for one scope isolates it without affecting another scope or PatientClient.
	env.Manager.OpenCircuit(platformredis.ScopeAgentTrace)
	if env.Manager.ServiceClient(ctx, platformredis.ScopeAgentTrace) != nil {
		t.Fatalf("expected nil ServiceClient while circuit is open")
	}
	if env.Manager.ServiceClient(ctx, platformredis.ScopeSendPathCache) == nil {
		t.Fatalf("other scope must remain available")
	}
	patient := env.Manager.PatientClient(ctx, platformredis.ScopeAgentTrace)
	if patient == nil {
		t.Fatalf("PatientClient must ignore open circuit")
	}
	if err := patient.Set(ctx, "trace-key", "ok", 30*time.Second); err != nil {
		t.Fatalf("patient set failed: %v", err)
	}

	// Advancing clock past 30s cooldown closes circuit.
	env.Clock.Advance(platformredis.DefaultCooldown + time.Millisecond)
	if env.Manager.ServiceClient(ctx, platformredis.ScopeAgentTrace) == nil {
		t.Fatalf("expected circuit to close after cooldown")
	}
}

func TestManagerUnreachableTripsCircuit(t *testing.T) {
	// Bind an ephemeral port and close it immediately so dial fails fast.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	mgr := platformredis.NewManager(platformredis.Config{
		URL:            "redis://" + addr,
		Prefix:         "unreach-test",
		AcquireTimeout: 200 * time.Millisecond,
		ConnectTimeout: 150 * time.Millisecond,
		CommandTimeout: 150 * time.Millisecond,
		Cooldown:       30 * time.Second,
	})
	defer func() { _ = mgr.Close() }()

	if c := mgr.ServiceClient(context.Background(), platformredis.ScopeAgentRun); c != nil {
		t.Fatalf("expected nil client for unreachable redis")
	}
	if !mgr.IsCircuitOpen(platformredis.ScopeAgentRun) {
		t.Fatalf("expected failed acquisition to open circuit")
	}
}

func TestReadThroughAndClaims(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	client := env.Manager.ServiceClient(ctx, platformredis.ScopeSendPathCache)

	// ReadThrough hit/miss/TTL/shouldCache/error handling.
	calls := 0
	type payload struct {
		Arch string `json:"arch"`
	}
	read := func(context.Context) (payload, error) {
		calls++
		return payload{Arch: "amd64"}, nil
	}
	v1, err := platformredis.ReadThrough(ctx, client, "rt-1", read, platformredis.ReadThroughOptions[payload]{
		TTL: 5 * time.Second,
	})
	if err != nil || v1.Arch != "amd64" || calls != 1 {
		t.Fatalf("first readThrough: v=%+v err=%v calls=%d", v1, err, calls)
	}
	v2, err := platformredis.ReadThrough(ctx, client, "rt-1", read, platformredis.ReadThroughOptions[payload]{
		TTL: 5 * time.Second,
	})
	if err != nil || v2.Arch != "amd64" || calls != 1 {
		t.Fatalf("second readThrough should hit cache: v=%+v err=%v calls=%d", v2, err, calls)
	}
	pttl, err := client.PTTL(ctx, "rt-1")
	if err != nil || pttl <= 0 || pttl > 5*time.Second {
		t.Fatalf("unexpected pttl %v (err=%v)", pttl, err)
	}

	// ShouldCache=false does not write to Redis.
	_, err = platformredis.ReadThrough(ctx, client, "rt-skip", func(context.Context) (payload, error) {
		return payload{Arch: ""}, nil
	}, platformredis.ReadThroughOptions[payload]{
		ShouldCache: func(v payload) bool { return v.Arch != "" },
		TTL:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("readThrough skip: %v", err)
	}
	if _, ok, _ := client.Get(ctx, "rt-skip"); ok {
		t.Fatalf("expected ShouldCache=false not to write key")
	}

	// Read error is not cached.
	boom := errors.New("upstream boom")
	_, err = platformredis.ReadThrough(ctx, client, "rt-err", func(context.Context) (payload, error) {
		return payload{}, boom
	}, platformredis.ReadThroughOptions[payload]{TTL: 5 * time.Second})
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if _, ok, _ := client.Get(ctx, "rt-err"); ok {
		t.Fatalf("expected failed read not to write key")
	}

	// ClaimOnce & ReleaseClaim on real Redis.
	if !env.Manager.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "claim-1", 10*time.Second) {
		t.Fatalf("expected first claim to succeed")
	}
	if env.Manager.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "claim-1", 10*time.Second) {
		t.Fatalf("expected second claim to fail")
	}
	env.Manager.ReleaseClaim(ctx, platformredis.ScopeSendPathCache, "claim-1")
	if !env.Manager.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "claim-1", 10*time.Second) {
		t.Fatalf("expected claim after release to succeed")
	}

	// Process-local fallback when Redis is disabled.
	disabledMgr := platformredis.NewManager(platformredis.Config{
		Disabled: true,
		Clock:    env.Clock,
	})
	if !disabledMgr.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "local-1", 5*time.Second) {
		t.Fatalf("expected first local claim to succeed")
	}
	if disabledMgr.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "local-1", 5*time.Second) {
		t.Fatalf("expected duplicate local claim to fail")
	}
	env.Clock.Advance(6 * time.Second)
	if !disabledMgr.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "local-1", 5*time.Second) {
		t.Fatalf("expected local claim after expiry to succeed")
	}
	disabledMgr.ReleaseClaim(ctx, platformredis.ScopeSendPathCache, "local-1")
	if !disabledMgr.ClaimOnce(ctx, platformredis.ScopeSendPathCache, "local-1", 5*time.Second) {
		t.Fatalf("expected local claim after release to succeed")
	}
}

func TestValidatedCacheRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	client := env.Manager.ServiceClient(ctx, platformredis.ScopeContextReplay)

	if err := client.Set(ctx, "snap-1", `{"step":1}`, 60*time.Second); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := client.Set(ctx, "snap-2", `{"step":2}`, 60*time.Second); err != nil {
		t.Fatalf("set: %v", err)
	}

	vc := platformredis.NewValidatedCache(platformredis.ValidatedCacheOptions{
		MaxChars:        1024,
		RenewTTLSeconds: 120,
		RevalidateAfter: 10 * time.Second,
		Clock:           env.Clock,
	})

	got, err := vc.Read(ctx, client, []string{"snap-1", "snap-2", "snap-missing"})
	if err != nil {
		t.Fatalf("vc.Read: %v", err)
	}
	if got["snap-1"] != `{"step":1}` || got["snap-2"] != `{"step":2}` {
		t.Fatalf("unexpected initial read: %+v", got)
	}
	if _, exists := got["snap-missing"]; exists {
		t.Fatalf("missing key should not appear in map")
	}

	// Mutate snap-2 in Redis and advance clock past RevalidateAfter -> snap-1 unchanged, snap-2 updated.
	if err := client.Set(ctx, "snap-2", `{"step":22}`, 60*time.Second); err != nil {
		t.Fatalf("set: %v", err)
	}
	env.Clock.Advance(11 * time.Second)

	resp, err := platformredis.GetManyIfChanged(ctx, client, []platformredis.ConditionalGetRequest{
		{Key: "snap-1", KnownHash: platformredis.HashRedisValue(`{"step":1}`)},
		{Key: "snap-2", KnownHash: platformredis.HashRedisValue(`{"step":2}`)},
		{Key: "snap-missing"},
	}, platformredis.ConditionalGetOptions{ExpireSeconds: 120})
	if err != nil || resp.Degraded {
		t.Fatalf("GetManyIfChanged: resp=%+v err=%v", resp, err)
	}
	if resp.Results[0].Status != platformredis.ConditionalGetUnchanged {
		t.Fatalf("expected snap-1 unchanged, got %+v", resp.Results[0])
	}
	if resp.Results[1].Status != platformredis.ConditionalGetChanged || resp.Results[1].Value != `{"step":22}` {
		t.Fatalf("expected snap-2 changed, got %+v", resp.Results[1])
	}
	if resp.Results[2].Status != platformredis.ConditionalGetMissing {
		t.Fatalf("expected snap-missing missing, got %+v", resp.Results[2])
	}

	got2, err := vc.Read(ctx, client, []string{"snap-1", "snap-2"})
	if err != nil || got2["snap-2"] != `{"step":22}` {
		t.Fatalf("expected revalidated snap-2, got %+v err=%v", got2, err)
	}
	if val, ok := vc.Peek("snap-2", 5*time.Second); !ok || val != `{"step":22}` {
		t.Fatalf("expected Peek hit, got (%q, %v)", val, ok)
	}
	vc.Forget("snap-2")
	if _, ok := vc.Peek("snap-2", 5*time.Second); ok {
		t.Fatalf("expected Forget to evict snap-2")
	}
}
