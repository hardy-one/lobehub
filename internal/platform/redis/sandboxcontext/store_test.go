package sandboxcontext_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/sandboxcontext"
)

func TestSandboxContextRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := sandboxcontext.New(env.Manager)

	type sandboxSnap struct {
		Placement string   `json:"placement"`
		Files     []string `json:"files"`
	}

	scope := sandboxcontext.Scope{TopicID: "tpc_sb", AgentID: "agt_sb"}
	threadScope := sandboxcontext.Scope{TopicID: "tpc_sb", ThreadID: "thd_9", AgentID: "agt_sb"}

	if _, ok := store.Get(ctx, scope); ok {
		t.Fatalf("expected miss before Set")
	}

	store.Set(ctx, scope, sandboxSnap{Placement: "cloud-us", Files: []string{"/workspace/a.txt"}})
	store.Set(ctx, threadScope, sandboxSnap{Placement: "cloud-eu", Files: []string{"/workspace/b.txt"}})

	got, ok := sandboxcontext.GetAs[sandboxSnap](ctx, store, scope)
	if !ok || got.Placement != "cloud-us" || len(got.Files) != 1 {
		t.Fatalf("unexpected main snapshot: (%+v, %v)", got, ok)
	}
	gotThread, ok := sandboxcontext.GetAs[sandboxSnap](ctx, store, threadScope)
	if !ok || gotThread.Placement != "cloud-eu" {
		t.Fatalf("unexpected thread snapshot: (%+v, %v)", gotThread, ok)
	}

	physKey := env.FullKey(platformredis.ScopeLobeHub, "sandbox_context:v1:tpc_sb:main:agt_sb")
	ttl, err := env.Raw.TTL(ctx, physKey).Result()
	if err != nil || ttl < 23*time.Hour || ttl > sandboxcontext.SnapshotTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Corrupt JSON degrades to miss.
	if err := env.Raw.Set(ctx, physKey, "not-json", time.Minute).Err(); err != nil {
		t.Fatalf("seed corrupt: %v", err)
	}
	if _, ok := store.Get(ctx, scope); ok {
		t.Fatalf("expected corrupt JSON to return miss")
	}
}
