package store_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func decodeReasoningConfig(t *testing.T, metadata map[string]any) any {
	t.Helper()
	raw, err := json.Marshal(metadata["reasoningConfig"])
	if err != nil {
		t.Fatalf("marshal reasoningConfig: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal reasoningConfig: %v", err)
	}
	return decoded
}

func TestUpdateModelPinMigratesLegacyReasoningKeys(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertTopicRow(t, topicFixture{
		ID: "tpc_model", UserID: "alice", Favorite: boolPtr(false),
		Model: ptr("old-model"), Provider: ptr("old-provider"),
		Metadata: map[string]any{
			"reasoningConfig": map[string]any{"gpt5ReasoningEffort": "low"},
			"heteroEffort":    "low",
			"unrelated":       "keep",
		},
	})

	clock := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	ctx := testContext(t)

	// The model card's legacy key wins over a conflicting legacy key.
	updated, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "gpt-5.2", Provider: "openai", HasReasoning: true,
		ReasoningRaw: map[string]any{
			"gpt5_2ReasoningEffort": "xhigh",
			"thinkingLevel":         "low",
			"reasoningMode":         "pro",
		},
	})
	if err != nil {
		t.Fatalf("UpdateModelPin per-model: %v", err)
	}
	want := map[string]any{"reasoningEffort": "xhigh", "reasoningMode": "pro"}
	if got := decodeReasoningConfig(t, updated.Metadata); !reflect.DeepEqual(got, want) {
		t.Fatalf("per-model migration = %#v, want %#v", got, want)
	}
	if updated.Metadata["unrelated"] != "keep" {
		t.Fatalf("unrelated metadata lost: %#v", updated.Metadata)
	}

	// Repeating the same switch is idempotent.
	clock = clock.Add(time.Minute)
	again, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "gpt-5.2", Provider: "openai", HasReasoning: true,
		ReasoningRaw: map[string]any{
			"gpt5_2ReasoningEffort": "xhigh",
			"thinkingLevel":         "low",
			"reasoningMode":         "pro",
		},
	})
	if err != nil {
		t.Fatalf("UpdateModelPin idempotent: %v", err)
	}
	if got := decodeReasoningConfig(t, again.Metadata); !reflect.DeepEqual(got, want) {
		t.Fatalf("idempotent migration = %#v, want %#v", got, want)
	}

	// Unknown model with a single legacy key moves the pick unchanged.
	single, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "custom-model", Provider: "custom", HasReasoning: true,
		ReasoningRaw: map[string]any{"gpt5_6ReasoningEffort": "max"},
	})
	if err != nil {
		t.Fatalf("UpdateModelPin single key: %v", err)
	}
	if got := decodeReasoningConfig(t, single.Metadata); !reflect.DeepEqual(got, map[string]any{"reasoningEffort": "max"}) {
		t.Fatalf("single legacy key = %#v", got)
	}

	// Unknown model with disagreeing legacy keys drops them (conflict).
	conflict, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "custom-model", Provider: "custom", HasReasoning: true,
		ReasoningRaw: map[string]any{
			"gpt5_2ReasoningEffort": "xhigh",
			"thinkingLevel":         "low",
		},
	})
	if err != nil {
		t.Fatalf("UpdateModelPin conflict: %v", err)
	}
	if got := decodeReasoningConfig(t, conflict.Metadata); !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("conflicting legacy keys = %#v, want empty object", got)
	}

	// Generic reasoningEffort survives a conflict with legacy keys.
	generic, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "custom-model", Provider: "custom", HasReasoning: true,
		ReasoningRaw: map[string]any{
			"reasoningEffort": "medium",
			"thinkingLevel":   "minimal",
			"thinkingLevel3":  "high",
		},
	})
	if err != nil {
		t.Fatalf("UpdateModelPin generic conflict: %v", err)
	}
	if got := decodeReasoningConfig(t, generic.Metadata); !reflect.DeepEqual(got, map[string]any{"reasoningEffort": "medium"}) {
		t.Fatalf("generic conflict = %#v", got)
	}

	// Configs without legacy keys are stored unchanged.
	plain, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "custom-model", Provider: "custom", HasReasoning: true,
		ReasoningRaw: map[string]any{"reasoningEffort": "high", "reasoningMode": "pro"},
	})
	if err != nil {
		t.Fatalf("UpdateModelPin plain: %v", err)
	}
	if got := decodeReasoningConfig(t, plain.Metadata); !reflect.DeepEqual(got, map[string]any{"reasoningEffort": "high", "reasoningMode": "pro"}) {
		t.Fatalf("plain config = %#v", got)
	}

	// Omitting reasoningConfig drops the previously stored pin; unrelated keys stay.
	dropped, err := alice.UpdateModelPin(ctx, "tpc_model", store.UpdateModelPinInput{
		Model: "custom-model", Provider: "custom",
	})
	if err != nil {
		t.Fatalf("UpdateModelPin drop: %v", err)
	}
	if _, exists := dropped.Metadata["reasoningConfig"]; exists {
		t.Fatalf("reasoningConfig not dropped: %#v", dropped.Metadata)
	}
	if dropped.Metadata["unrelated"] != "keep" {
		t.Fatalf("unrelated metadata lost after drop: %#v", dropped.Metadata)
	}
}
