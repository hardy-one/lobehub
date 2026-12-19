package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validMessageRPCCalls(t *testing.T, ctx context.Context, client conversationv1connect.ConversationServiceClient) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"GetMessageDetail": func() error {
			_, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "msg_x"}))
			return err
		},
		"GetMessagesByIds": func() error {
			_, err := client.GetMessagesByIds(ctx, connect.NewRequest(&conversationv1.GetMessagesByIdsRequest{Ids: []string{"msg_x"}}))
			return err
		},
		"GetMessages": func() error {
			_, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{}))
			return err
		},
		"GetMessagesBySessionId": func() error {
			_, err := client.GetMessagesBySessionId(ctx, connect.NewRequest(&conversationv1.GetMessagesBySessionIdRequest{}))
			return err
		},
		"GetMessageByClientId": func() error {
			_, err := client.GetMessageByClientId(ctx, connect.NewRequest(&conversationv1.GetMessageByClientIdRequest{ClientId: "client-1"}))
			return err
		},
		"GetTopicMessageTree": func() error {
			_, err := client.GetTopicMessageTree(ctx, connect.NewRequest(&conversationv1.GetTopicMessageTreeRequest{TopicId: "tpc_x"}))
			return err
		},
		"GetMessageChildren": func() error {
			_, err := client.GetMessageChildren(ctx, connect.NewRequest(&conversationv1.GetMessageChildrenRequest{ParentId: "msg_x"}))
			return err
		},
		"CheckMessageDescendant": func() error {
			_, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
				TopicId: "tpc_x", AncestorId: "msg_a", DescendantId: "msg_b",
			}))
			return err
		},
		"CreateMessage": func() error {
			_, err := client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
				Input: &conversationv1.MessageCreateInput{Role: "user", Content: strPtr("hi")},
			}))
			return err
		},
		"BatchCreateMessages": func() error {
			_, err := client.BatchCreateMessages(ctx, connect.NewRequest(&conversationv1.BatchCreateMessagesRequest{
				Inputs: []*conversationv1.MessageCreateInput{{Role: "user"}},
			}))
			return err
		},
		"UpdateMessage": func() error {
			_, err := client.UpdateMessage(ctx, connect.NewRequest(&conversationv1.UpdateMessageRequest{
				Id: "msg_x", Value: &conversationv1.MessageUpdateValue{},
			}))
			return err
		},
		"UpdateMessageMetadata": func() error {
			_, err := client.UpdateMessageMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageMetadataRequest{
				Id: "msg_x", Metadata: mustStruct(t, map[string]any{"k": "v"}),
			}))
			return err
		},
		"DeleteMessage": func() error {
			_, err := client.DeleteMessage(ctx, connect.NewRequest(&conversationv1.DeleteMessageRequest{Id: "msg_x"}))
			return err
		},
		"DeleteMessages": func() error {
			_, err := client.DeleteMessages(ctx, connect.NewRequest(&conversationv1.DeleteMessagesRequest{Ids: []string{"msg_x"}}))
			return err
		},
		"DeleteAllMessages": func() error {
			_, err := client.DeleteAllMessages(ctx, connect.NewRequest(&conversationv1.DeleteAllMessagesRequest{}))
			return err
		},
		"SoftDeleteMessages": func() error {
			_, err := client.SoftDeleteMessages(ctx, connect.NewRequest(&conversationv1.SoftDeleteMessagesRequest{Ids: []string{"msg_x"}}))
			return err
		},
		"RestoreMessages": func() error {
			_, err := client.RestoreMessages(ctx, connect.NewRequest(&conversationv1.RestoreMessagesRequest{
				Entries: []*conversationv1.RestoreMessageEntry{{Id: "msg_x"}},
			}))
			return err
		},
		"ListTrashedMessages": func() error {
			_, err := client.ListTrashedMessages(ctx, connect.NewRequest(&conversationv1.ListTrashedMessagesRequest{Ids: []string{"msg_x"}}))
			return err
		},
		"PurgeMessages": func() error {
			_, err := client.PurgeMessages(ctx, connect.NewRequest(&conversationv1.PurgeMessagesRequest{Ids: []string{"msg_x"}}))
			return err
		},
	}
}

func TestMessageHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := topicTestContext(t)
	t.Run("missing actor context", func(t *testing.T) {
		server := startTopicServer(t, testDB, nil)
		for name, call := range validMessageRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startTopicServer(t, testDB, anonymous)
		for name, call := range validMessageRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestMessageHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := topicTestContext(t)
	server := startTopicServer(t, nil, testActor(t, "user_nil_db", ""))
	for name, call := range validMessageRPCCalls(t, ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestMessageHandlerInvalidArguments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	invalidTimestamp := &timestamppb.Timestamp{Seconds: 253402300800}

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "GetMessageDetail empty id",
			call: func() error {
				_, err := server.client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{}))
				return err
			},
		},
		{
			name: "GetMessages negative current",
			call: func() error {
				_, err := server.client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
					Current: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "GetMessages before without timestamp",
			call: func() error {
				_, err := server.client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
					Before: &conversationv1.MessageCursor{Id: "msg_1"},
				}))
				return err
			},
		},
		{
			name: "GetMessages before without id",
			call: func() error {
				_, err := server.client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
					Before: &conversationv1.MessageCursor{CreatedAt: protoTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))},
				}))
				return err
			},
		},
		{
			name: "GetMessageByClientId empty clientId",
			call: func() error {
				_, err := server.client.GetMessageByClientId(ctx, connect.NewRequest(&conversationv1.GetMessageByClientIdRequest{}))
				return err
			},
		},
		{
			name: "GetTopicMessageTree empty topicId",
			call: func() error {
				_, err := server.client.GetTopicMessageTree(ctx, connect.NewRequest(&conversationv1.GetTopicMessageTreeRequest{}))
				return err
			},
		},
		{
			name: "GetMessageChildren empty parentId",
			call: func() error {
				_, err := server.client.GetMessageChildren(ctx, connect.NewRequest(&conversationv1.GetMessageChildrenRequest{}))
				return err
			},
		},
		{
			name: "CheckMessageDescendant empty topicId",
			call: func() error {
				_, err := server.client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
					AncestorId: "a", DescendantId: "d",
				}))
				return err
			},
		},
		{
			name: "CheckMessageDescendant empty ancestorId",
			call: func() error {
				_, err := server.client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
					TopicId: "t", DescendantId: "d",
				}))
				return err
			},
		},
		{
			name: "CheckMessageDescendant empty descendantId",
			call: func() error {
				_, err := server.client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
					TopicId: "t", AncestorId: "a",
				}))
				return err
			},
		},
		{
			name: "CreateMessage missing input",
			call: func() error {
				_, err := server.client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{}))
				return err
			},
		},
		{
			name: "CreateMessage invalid role",
			call: func() error {
				_, err := server.client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
					Input: &conversationv1.MessageCreateInput{Role: "bogus"},
				}))
				return err
			},
		},
		{
			name: "CreateMessage invalid timestamp",
			call: func() error {
				_, err := server.client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
					Input: &conversationv1.MessageCreateInput{Role: "user", CreatedAt: invalidTimestamp},
				}))
				return err
			},
		},
		{
			name: "BatchCreateMessages nil second input",
			call: func() error {
				_, err := server.client.BatchCreateMessages(ctx, connect.NewRequest(&conversationv1.BatchCreateMessagesRequest{
					Inputs: []*conversationv1.MessageCreateInput{{Role: "user"}, nil},
				}))
				return err
			},
		},
		{
			name: "UpdateMessage empty id",
			call: func() error {
				_, err := server.client.UpdateMessage(ctx, connect.NewRequest(&conversationv1.UpdateMessageRequest{
					Value: &conversationv1.MessageUpdateValue{},
				}))
				return err
			},
		},
		{
			name: "UpdateMessageMetadata empty id",
			call: func() error {
				_, err := server.client.UpdateMessageMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageMetadataRequest{
					Metadata: mustStruct(t, map[string]any{"k": "v"}),
				}))
				return err
			},
		},
		{
			name: "UpdateMessageMetadata missing metadata",
			call: func() error {
				_, err := server.client.UpdateMessageMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageMetadataRequest{
					Id: "msg_1",
				}))
				return err
			},
		},
		{
			name: "DeleteMessage empty id",
			call: func() error {
				_, err := server.client.DeleteMessage(ctx, connect.NewRequest(&conversationv1.DeleteMessageRequest{}))
				return err
			},
		},
		{
			name: "RestoreMessages nil entry",
			call: func() error {
				_, err := server.client.RestoreMessages(ctx, connect.NewRequest(&conversationv1.RestoreMessagesRequest{
					Entries: []*conversationv1.RestoreMessageEntry{nil},
				}))
				return err
			},
		},
		{
			name: "RestoreMessages empty entry id",
			call: func() error {
				_, err := server.client.RestoreMessages(ctx, connect.NewRequest(&conversationv1.RestoreMessagesRequest{
					Entries: []*conversationv1.RestoreMessageEntry{{}},
				}))
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}
}
