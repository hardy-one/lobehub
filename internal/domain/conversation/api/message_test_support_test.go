package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
)

func createMessageForTest(
	t *testing.T,
	client conversationv1connect.ConversationServiceClient,
	input *conversationv1.MessageCreateInput,
) *conversationv1.Message {
	t.Helper()
	resp, err := client.CreateMessage(context.Background(), connect.NewRequest(&conversationv1.CreateMessageRequest{Input: input}))
	if err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	if resp.Msg.Message == nil {
		t.Fatal("CreateMessage returned nil message")
	}
	return resp.Msg.Message
}

func nullableStringValue(value *string) *conversationv1.NullableString {
	return &conversationv1.NullableString{Value: value}
}

func nullableStructValue(t *testing.T, value map[string]any) *conversationv1.NullableStruct {
	t.Helper()
	return &conversationv1.NullableStruct{Value: mustStruct(t, value)}
}

func nullableValueValue(t *testing.T, value any) *conversationv1.NullableValue {
	t.Helper()
	return &conversationv1.NullableValue{Value: mustValue(t, value)}
}
