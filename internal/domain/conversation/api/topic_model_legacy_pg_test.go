package api_test

import (
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestUpdateTopicModelMigratesLegacyReasoningKeysAPI(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	topic := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{Title: "Model topic"})

	update := func(model, provider string, reasoning map[string]any, extra map[string]any) map[string]*structpb.Value {
		t.Helper()
		metadata := map[string]any{}
		for key, value := range extra {
			metadata[key] = value
		}
		if reasoning != nil {
			metadata["reasoningConfig"] = reasoning
		}
		resp, err := server.client.UpdateTopicModel(ctx, connect.NewRequest(&conversationv1.UpdateTopicModelRequest{
			Id: topic.GetId(), Model: model, Provider: provider, Metadata: mustStruct(t, metadata),
		}))
		if err != nil {
			t.Fatalf("UpdateTopicModel(%s/%s): %v", provider, model, err)
		}
		return resp.Msg.GetTopic().GetMetadata().GetFields()
	}

	// The model's own legacy key wins over another legacy key and is moved to
	// reasoningEffort.
	meta := update("gpt-5.2", "openai", map[string]any{
		"gpt5_2ReasoningEffort": "xhigh",
		"thinkingLevel":         "low",
		"reasoningMode":         "pro",
	}, map[string]any{"heteroEffort": "high"})
	reasoning := meta["reasoningConfig"].GetStructValue().GetFields()
	if reasoning["reasoningEffort"].GetStringValue() != "xhigh" ||
		reasoning["reasoningMode"].GetStringValue() != "pro" ||
		reasoning["gpt5_2ReasoningEffort"] != nil || reasoning["thinkingLevel"] != nil ||
		meta["heteroEffort"].GetStringValue() != "high" {
		t.Fatalf("per-model migrated metadata = %v", meta)
	}
	// Repeating the same switch is idempotent.
	metaAgain := update("gpt-5.2", "openai", map[string]any{
		"gpt5_2ReasoningEffort": "xhigh",
		"thinkingLevel":         "low",
		"reasoningMode":         "pro",
	}, map[string]any{"heteroEffort": "high"})
	reasoningAgain := metaAgain["reasoningConfig"].GetStructValue().GetFields()
	if reasoningAgain["reasoningEffort"].GetStringValue() != "xhigh" ||
		reasoningAgain["reasoningMode"].GetStringValue() != "pro" ||
		reasoningAgain["gpt5_2ReasoningEffort"] != nil {
		t.Fatalf("idempotent migrated metadata = %v", metaAgain)
	}

	// Without a known model, disagreeing legacy keys are dropped.
	conflict := update("custom-model", "custom-provider", map[string]any{
		"gpt5_2ReasoningEffort": "xhigh",
		"thinkingLevel":         "low",
	}, nil)
	conflictFields := conflict["reasoningConfig"].GetStructValue().GetFields()
	if conflict["reasoningConfig"] == nil || len(conflictFields) != 0 {
		t.Fatalf("conflicting metadata = %v", conflict)
	}
	// A generic reasoningEffort survives a conflict with legacy keys.
	generic := update("custom-model", "custom-provider", map[string]any{
		"reasoningEffort": "medium",
		"thinkingLevel":   "minimal",
		"thinkingLevel3":  "high",
	}, nil)
	genericFields := generic["reasoningConfig"].GetStructValue().GetFields()
	if genericFields["reasoningEffort"].GetStringValue() != "medium" ||
		genericFields["thinkingLevel"] != nil || genericFields["thinkingLevel3"] != nil {
		t.Fatalf("generic metadata = %v", generic)
	}
	// Omitting reasoningConfig drops the stored pin.
	dropped := update("custom-model", "custom-provider", nil, map[string]any{"heteroEffort": "medium"})
	if dropped["reasoningConfig"] != nil || dropped["heteroEffort"].GetStringValue() != "medium" {
		t.Fatalf("dropped metadata = %v", dropped)
	}
}
