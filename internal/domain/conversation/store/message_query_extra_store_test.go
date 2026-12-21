package store_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func seedExtraMessages(t *testing.T, alice, bob *store.MessageStore) time.Time {
	t.Helper()
	ctx := testContext(t)
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	seeds := []struct {
		id, role, content, model, topic string
		offset                          time.Duration
		usage                           map[string]any
		metadata                        map[string]any
		reasoning                       any
	}{
		{id: "m1", role: "user", content: "alpha needle", model: "gpt", topic: "tpc_a"},
		{id: "m2", role: "assistant", content: "Beta NEEDLE", model: "gpt", topic: "tpc_a", offset: time.Minute, usage: map[string]any{"totalTokens": 10}, reasoning: map[string]any{"content": "think"}},
		{id: "m3", role: "user", content: "gamma", model: "claude", topic: "tpc_a", offset: 2 * time.Minute},
		{id: "m4", role: "assistant", content: "delta needle", model: "claude", topic: "tpc_a", offset: 3 * time.Minute, usage: map[string]any{"totalTokens": 100}, metadata: map[string]any{"copied": true}},
	}
	for _, item := range seeds {
		at := base.Add(item.offset)
		if _, err := alice.Create(ctx, store.CreateMessageInput{
			ID: item.id, Role: item.role, Content: ptr(item.content), Model: ptr(item.model),
			TopicID: ptr(item.topic), Usage: item.usage, Metadata: item.metadata,
			Reasoning: item.reasoning, CreatedAt: &at, UpdatedAt: &at,
		}); err != nil {
			t.Fatalf("create %s: %v", item.id, err)
		}
	}
	at := base.Add(time.Minute)
	for _, item := range []struct{ id, role, content string }{
		{"m6", "user", "bob only"}, {"m7", "assistant", "bob answer"},
	} {
		if _, err := bob.Create(ctx, store.CreateMessageInput{
			ID: item.id, Role: item.role, Content: ptr(item.content), TopicID: ptr("tpc_b"), CreatedAt: &at, UpdatedAt: &at,
		}); err != nil {
			t.Fatalf("create bob %s: %v", item.id, err)
		}
	}
	back, err := alice.GetMessagesByCursor(ctx, store.MessageCursorPageParams{TopicID: "tpc_a", RoundLimit: 1})
	if err != nil || len(back.Messages) != 2 || back.Messages[0].ID != "m3" || back.Messages[1].ID != "m4" || !back.HasMore || back.NextCursor == nil || back.NextCursor.ID != "m3" || back.Direction != "backward" {
		t.Fatalf("backward page 1 = %#v, %v", back, err)
	}
	back2, err := alice.GetMessagesByCursor(ctx, store.MessageCursorPageParams{TopicID: "tpc_a", RoundLimit: 1, Cursor: back.NextCursor})
	if err != nil || len(back2.Messages) != 2 || back2.Messages[0].ID != "m1" || back2.HasMore || back2.NextCursor != nil {
		t.Fatalf("backward page 2 = %#v, %v", back2, err)
	}
	forward, err := alice.GetMessagesByCursor(ctx, store.MessageCursorPageParams{TopicID: "tpc_a", Direction: "forward", RoundLimit: 1})
	if err != nil || len(forward.Messages) != 2 || forward.Messages[0].ID != "m1" || !forward.HasMore || forward.NextCursor == nil || forward.NextCursor.ID != "m2" || forward.Direction != "forward" {
		t.Fatalf("forward page = %#v, %v", forward, err)
	}
	return base
}
