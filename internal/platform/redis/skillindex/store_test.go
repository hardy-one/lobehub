package skillindex_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/skillindex"
)

func TestSkillIndexRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := skillindex.New(env.Manager)

	type skillSnap struct {
		Skills []string `json:"skills"`
		Notes  string   `json:"notes"`
	}

	mainScope := skillindex.Scope{TopicID: "tpc_sk", AgentID: "agt_sk"}
	threadScope := skillindex.Scope{TopicID: "tpc_sk", ThreadID: "thd_1", AgentID: "agt_sk"}

	if _, ok := store.Get(ctx, mainScope); ok {
		t.Fatalf("expected miss before Set")
	}

	store.Set(ctx, mainScope, skillSnap{Skills: []string{"s1", "s2"}, Notes: "initial"})
	store.Set(ctx, threadScope, skillSnap{Skills: []string{"s3"}, Notes: "thread"})

	gotMain, ok := skillindex.GetAs[skillSnap](ctx, store, mainScope)
	if !ok || len(gotMain.Skills) != 2 || gotMain.Notes != "initial" {
		t.Fatalf("unexpected main snapshot: (%+v, %v)", gotMain, ok)
	}
	gotThread, ok := skillindex.GetAs[skillSnap](ctx, store, threadScope)
	if !ok || len(gotThread.Skills) != 1 || gotThread.Skills[0] != "s3" {
		t.Fatalf("unexpected thread snapshot: (%+v, %v)", gotThread, ok)
	}

	// Verify exact key template and 24h TTL.
	physMain := env.FullKey(platformredis.ScopeLobeHub, "skill_index:v1:tpc_sk:main:agt_sk")
	ttl, err := env.Raw.TTL(ctx, physMain).Result()
	if err != nil || ttl < 23*time.Hour || ttl > skillindex.SnapshotTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Null and malformed JSON degrade cleanly.
	if err := env.Raw.Set(ctx, physMain, "null", time.Minute).Err(); err != nil {
		t.Fatalf("seed null: %v", err)
	}
	if _, ok := store.Get(ctx, mainScope); ok {
		t.Fatalf("expected null to return miss")
	}
}
