package agentstats_test

import (
	"context"
	"errors"
	"testing"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstats"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentStatsRememberProfile(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentstats.New(env.Manager)

	avg := 1250.5
	median := 4200.0
	calls := 0
	read := func(context.Context) (agentstats.AgentProfileStats, error) {
		calls++
		return agentstats.AgentProfileStats{
			AvgTokens:        &avg,
			Daily:            []agentstats.AgentProfileStatsDay{{Date: "2026-12-19", Tokens: 2501}},
			DeliveredTasks:   2,
			MedianDurationMs: &median,
			TotalTokens:      2501,
		}, nil
	}

	personalScope := agentstats.ProfileScope{UserID: "u1", AgentID: "agt_1"}
	v1, err := store.RememberProfile(ctx, personalScope, read)
	if err != nil || calls != 1 || v1.TotalTokens != 2501 {
		t.Fatalf("first read: v=%+v err=%v calls=%d", v1, err, calls)
	}
	v2, err := store.RememberProfile(ctx, personalScope, read)
	if err != nil || calls != 1 || v2.DeliveredTasks != 2 || v2.AvgTokens == nil || *v2.AvgTokens != avg {
		t.Fatalf("cached read: v=%+v err=%v calls=%d", v2, err, calls)
	}

	physKey := env.FullKey(platformredis.ScopeAgentStats, "profile:v1:u1:personal:agt_1")
	ttl, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || ttl <= 0 || ttl > agentstats.ProfileTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Workspace scope isolates key and errors are never cached.
	wsScope := agentstats.ProfileScope{UserID: "u1", WorkspaceID: "ws_9", AgentID: "agt_1"}
	boom := errors.New("aggregate failed")
	if _, err := store.RememberProfile(ctx, wsScope, func(context.Context) (agentstats.AgentProfileStats, error) {
		return agentstats.AgentProfileStats{}, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if exists, err := env.Raw.Exists(ctx, env.FullKey(platformredis.ScopeAgentStats, "profile:v1:u1:ws_9:agt_1")).Result(); err != nil || exists != 0 {
		t.Fatalf("failed read must not be cached: exists=%d err=%v", exists, err)
	}
}
