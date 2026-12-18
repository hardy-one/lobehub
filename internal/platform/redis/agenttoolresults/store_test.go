package agenttoolresults_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agenttoolresults"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func strPtr(s string) *string { return &s }

func TestAgentToolResultsKeysAndRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agenttoolresults.New(env.Manager)

	base := agenttoolresults.InvocationIdentity{
		UserID:             "alice",
		OperationID:        "same-op",
		AssistantMessageID: "assistant-one",
		ToolCallID:         "call_1",
	}

	// Verify byte-for-byte alignment with packages/mcp-elicitation/src/transport.ts.
	invKey, err := agenttoolresults.InvocationKey(base)
	if err != nil {
		t.Fatalf("InvocationKey: %v", err)
	}
	wantInvKey := `["alice",null,"same-op","assistant-one","call_1"]`
	if invKey != wantInvKey {
		t.Fatalf("InvocationKey = %q, want %q", invKey, wantInvKey)
	}
	tCallID, err := agenttoolresults.TransportCallID(base)
	if err != nil {
		t.Fatalf("TransportCallID: %v", err)
	}
	wantTCallID := `mcp-invocation:v2:%5B%22alice%22%2Cnull%2C%22same-op%22%2C%22assistant-one%22%2C%22call_1%22%5D`
	if tCallID != wantTCallID {
		t.Fatalf("TransportCallID = %q, want %q", tCallID, wantTCallID)
	}

	// First delivery succeeds, duplicate delivery is ignored, independent scopes do not collide.
	scopes := []agenttoolresults.InvocationIdentity{
		base,
		{UserID: "alice", OperationID: "same-op", AssistantMessageID: "assistant-two", ToolCallID: "call_1"},
		{UserID: "bob", OperationID: "same-op", AssistantMessageID: "assistant-one", ToolCallID: "call_1"},
		{UserID: "alice", WorkspaceID: strPtr("ws-1"), OperationID: "same-op", AssistantMessageID: "assistant-one", ToolCallID: "call_1"},
	}

	for _, sc := range scopes {
		content, _ := agenttoolresults.InvocationKey(sc)
		published, err := store.PublishMCPResult(ctx, sc, agenttoolresults.ToolResultPayload{
			ToolCallID: "call_1",
			Content:    strPtr(content),
			Success:    true,
		})
		if err != nil || !published {
			t.Fatalf("first publish failed: published=%v err=%v", published, err)
		}

		// Duplicate publish must be a no-op (returns false, does not push again).
		dup, err := store.PublishMCPResult(ctx, sc, agenttoolresults.ToolResultPayload{
			ToolCallID: "call_1",
			Content:    strPtr("duplicate must not replace"),
			Success:    true,
		})
		if err != nil || dup {
			t.Fatalf("duplicate publish should return false: dup=%v err=%v", dup, err)
		}

		qKey, _ := agenttoolresults.QueueKey(sc)
		dKey, _ := agenttoolresults.DeliveredKey(sc)
		items, err := env.Raw.LRange(ctx, env.RuntimeFullKey(qKey), 0, -1).Result()
		if err != nil || len(items) != 1 {
			t.Fatalf("expected 1 queued item for %s, got %v (err=%v)", qKey, items, err)
		}
		var payload agenttoolresults.ToolResultPayload
		if err := json.Unmarshal([]byte(items[0]), &payload); err != nil {
			t.Fatalf("unmarshal queued payload: %v", err)
		}
		if payload.Content == nil || *payload.Content != content {
			t.Fatalf("unexpected queued content: %+v", payload)
		}
		ttlQ, _ := env.Raw.TTL(ctx, env.RuntimeFullKey(qKey)).Result()
		ttlD, _ := env.Raw.TTL(ctx, env.RuntimeFullKey(dKey)).Result()
		if ttlQ <= 250*time.Second || ttlD <= 250*time.Second {
			t.Fatalf("expected ~300s TTLs, got q=%v d=%v", ttlQ, ttlD)
		}
	}

	// Mismatched toolCallId must error.
	_, err = store.PublishMCPResult(ctx, base, agenttoolresults.ToolResultPayload{
		ToolCallID: "other_call",
		Success:    true,
	})
	if !errors.Is(err, agenttoolresults.ErrInvocationMismatch) {
		t.Fatalf("expected ErrInvocationMismatch, got %v", err)
	}

	// Disabled Redis must error with ErrUnavailable.
	disabled := agenttoolresults.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	_, err = disabled.PublishMCPResult(ctx, base, agenttoolresults.ToolResultPayload{
		ToolCallID: "call_1",
		Success:    true,
	})
	if !errors.Is(err, agenttoolresults.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}
