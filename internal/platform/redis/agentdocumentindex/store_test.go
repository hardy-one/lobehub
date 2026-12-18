package agentdocumentindex_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentdocumentindex"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentDocumentIndexRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentdocumentindex.New(env.Manager)

	type docSnapshot struct {
		Version int      `json:"version"`
		Docs    []string `json:"docs"`
	}

	mainScope := agentdocumentindex.Scope{TopicID: "tpc_1", AgentID: "agt_1"}
	threadScope := agentdocumentindex.Scope{TopicID: "tpc_1", ThreadID: "thd_2", AgentID: "agt_1"}

	if _, ok := store.Get(ctx, mainScope); ok {
		t.Fatalf("expected miss before Set")
	}

	store.Set(ctx, mainScope, docSnapshot{Version: 1, Docs: []string{"doc_a", "doc_b"}})
	store.Set(ctx, threadScope, docSnapshot{Version: 2, Docs: []string{"doc_c"}})

	gotMain, ok := agentdocumentindex.GetAs[docSnapshot](ctx, store, mainScope)
	if !ok || gotMain.Version != 1 || len(gotMain.Docs) != 2 {
		t.Fatalf("unexpected main snapshot: (%+v, %v)", gotMain, ok)
	}
	gotThread, ok := agentdocumentindex.GetAs[docSnapshot](ctx, store, threadScope)
	if !ok || gotThread.Version != 2 || gotThread.Docs[0] != "doc_c" {
		t.Fatalf("unexpected thread snapshot: (%+v, %v)", gotThread, ok)
	}

	// Verify physical keys and 24h TTL.
	physMain := env.FullKey(platformredis.ScopeLobeHub, "agent_document_index:v1:tpc_1:main:agt_1")
	ttl, err := env.Raw.TTL(ctx, physMain).Result()
	if err != nil || ttl < 23*time.Hour || ttl > agentdocumentindex.SnapshotTTL {
		t.Fatalf("unexpected TTL %v (err=%v)", ttl, err)
	}

	// Malformed JSON and JSON null both degrade to (nil, false).
	if err := env.Raw.Set(ctx, physMain, "null", time.Minute).Err(); err != nil {
		t.Fatalf("set null: %v", err)
	}
	if _, ok := store.Get(ctx, mainScope); ok {
		t.Fatalf("expected JSON null to return ok=false")
	}
	if err := env.Raw.Set(ctx, physMain, "{not-json", time.Minute).Err(); err != nil {
		t.Fatalf("set corrupt: %v", err)
	}
	if _, ok := store.Get(ctx, mainScope); ok {
		t.Fatalf("expected malformed JSON to return ok=false")
	}

	// Disabled Redis degrades cleanly.
	disabled := agentdocumentindex.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	disabled.Set(ctx, mainScope, docSnapshot{Version: 3})
	if _, ok := disabled.Get(ctx, mainScope); ok {
		t.Fatalf("expected miss when disabled")
	}
}
