package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func threadStatusPtr(value conversationv1.ThreadStatus) *conversationv1.ThreadStatus {
	return &value
}

func threadTypePtr(value conversationv1.ThreadType) *conversationv1.ThreadType {
	return &value
}

func topicShareVisibilityPtr(value conversationv1.TopicShareVisibility) *conversationv1.TopicShareVisibility {
	return &value
}

func validThreadRPCCalls(
	t *testing.T,
	ctx context.Context,
	client conversationv1connect.ConversationServiceClient,
) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"GetThread": func() error {
			_, err := client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: "thd_x"}))
			return err
		},
		"ListThreads": func() error {
			_, err := client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{}))
			return err
		},
		"CreateThread": func() error {
			_, err := client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
				Input: &conversationv1.ThreadCreateInput{
					Type:    conversationv1.ThreadType_THREAD_TYPE_CONTINUATION,
					TopicId: "tpc_x",
				},
			}))
			return err
		},
		"UpdateThread": func() error {
			_, err := client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
				Id: "thd_x", Value: &conversationv1.ThreadUpdateValue{},
			}))
			return err
		},
		"DeleteThread": func() error {
			_, err := client.DeleteThread(ctx, connect.NewRequest(&conversationv1.DeleteThreadRequest{Id: "thd_x"}))
			return err
		},
		"DeleteAllThreads": func() error {
			_, err := client.DeleteAllThreads(ctx, connect.NewRequest(&conversationv1.DeleteAllThreadsRequest{}))
			return err
		},
	}
}

func validTopicShareRPCCalls(
	t *testing.T,
	ctx context.Context,
	client conversationv1connect.ConversationServiceClient,
) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"EnableTopicShare": func() error {
			_, err := client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
				TopicId: "tpc_x",
			}))
			return err
		},
		"DisableTopicShare": func() error {
			_, err := client.DisableTopicShare(ctx, connect.NewRequest(&conversationv1.DisableTopicShareRequest{
				TopicId: "tpc_x",
			}))
			return err
		},
		"GetTopicShare": func() error {
			_, err := client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{
				TopicId: "tpc_x",
			}))
			return err
		},
		"UpdateTopicShareVisibility": func() error {
			_, err := client.UpdateTopicShareVisibility(ctx, connect.NewRequest(
				&conversationv1.UpdateTopicShareVisibilityRequest{
					TopicId:    "tpc_x",
					Visibility: conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK,
				},
			))
			return err
		},
		"GetTopicShareAccess": func() error {
			_, err := client.GetTopicShareAccess(ctx, connect.NewRequest(&conversationv1.GetTopicShareAccessRequest{
				ShareId: "share_x",
			}))
			return err
		},
		"RecordTopicShareView": func() error {
			_, err := client.RecordTopicShareView(ctx, connect.NewRequest(
				&conversationv1.RecordTopicShareViewRequest{ShareId: "share_x"},
			))
			return err
		},
	}
}

func TestThreadAndTopicShareHandlersUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := topicTestContext(t)
	anonymousPrincipal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	anonymous, err := kernel.NewActorContext(anonymousPrincipal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	for _, tc := range []struct {
		name   string
		server func() topicTestServer
	}{
		{"missing actor", func() topicTestServer { return startTopicServer(t, testDB, nil) }},
		{"anonymous actor", func() topicTestServer { return startTopicServer(t, testDB, anonymous) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := tc.server()
			calls := validThreadRPCCalls(t, ctx, server.client)
			for name, call := range validTopicShareRPCCalls(t, ctx, server.client) {
				calls[name] = call
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
					if connectErr.Message() != "authentication required" {
						t.Fatalf("message = %q", connectErr.Message())
					}
				})
			}
		})
	}
}

func TestThreadAndTopicShareHandlersNilDBReturnsGenericInternal(t *testing.T) {
	ctx := topicTestContext(t)
	server := startTopicServer(t, nil, testActor(t, "user_nil_db", ""))
	calls := validThreadRPCCalls(t, ctx, server.client)
	for name, call := range validTopicShareRPCCalls(t, ctx, server.client) {
		calls[name] = call
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestThreadAndTopicShareHandlersInvalidArguments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "GetThread empty id",
			call: func() error {
				_, err := server.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{}))
				return err
			},
		},
		{
			name: "ListThreads negative current",
			call: func() error {
				_, err := server.client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{
					Current: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "ListThreads negative pageSize",
			call: func() error {
				_, err := server.client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{
					PageSize: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "ListThreads pageSize above 100",
			call: func() error {
				_, err := server.client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{
					PageSize: int32Ptr(101),
				}))
				return err
			},
		},
		{
			name: "ListThreads unspecified type",
			call: func() error {
				_, err := server.client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{
					Types: []conversationv1.ThreadType{conversationv1.ThreadType_THREAD_TYPE_UNSPECIFIED},
				}))
				return err
			},
		},
		{
			name: "ListThreads unspecified status",
			call: func() error {
				_, err := server.client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{
					Statuses: []conversationv1.ThreadStatus{conversationv1.ThreadStatus_THREAD_STATUS_UNSPECIFIED},
				}))
				return err
			},
		},
		{
			name: "CreateThread nil input",
			call: func() error {
				_, err := server.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{}))
				return err
			},
		},
		{
			name: "CreateThread missing type",
			call: func() error {
				_, err := server.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
					Input: &conversationv1.ThreadCreateInput{TopicId: "tpc_x"},
				}))
				return err
			},
		},
		{
			name: "CreateThread missing topicId",
			call: func() error {
				_, err := server.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
					Input: &conversationv1.ThreadCreateInput{
						Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION,
					},
				}))
				return err
			},
		},
		{
			name: "CreateThread unspecified status",
			call: func() error {
				_, err := server.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
					Input: &conversationv1.ThreadCreateInput{
						Type:    conversationv1.ThreadType_THREAD_TYPE_CONTINUATION,
						TopicId: "tpc_x",
						Status:  threadStatusPtr(conversationv1.ThreadStatus_THREAD_STATUS_UNSPECIFIED),
					},
				}))
				return err
			},
		},
		{
			name: "UpdateThread empty id",
			call: func() error {
				_, err := server.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
					Value: &conversationv1.ThreadUpdateValue{},
				}))
				return err
			},
		},
		{
			name: "UpdateThread clear type",
			call: func() error {
				_, err := server.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
					Id: "thd_x", Value: &conversationv1.ThreadUpdateValue{
						Type: &conversationv1.NullableThreadType{},
					},
				}))
				return err
			},
		},
		{
			name: "UpdateThread unspecified type",
			call: func() error {
				_, err := server.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
					Id: "thd_x", Value: &conversationv1.ThreadUpdateValue{
						Type: &conversationv1.NullableThreadType{
							Value: threadTypePtr(conversationv1.ThreadType_THREAD_TYPE_UNSPECIFIED),
						},
					},
				}))
				return err
			},
		},
		{
			name: "UpdateThread unspecified status",
			call: func() error {
				_, err := server.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
					Id: "thd_x", Value: &conversationv1.ThreadUpdateValue{
						Status: &conversationv1.NullableThreadStatus{
							Value: threadStatusPtr(conversationv1.ThreadStatus_THREAD_STATUS_UNSPECIFIED),
						},
					},
				}))
				return err
			},
		},
		{
			name: "DeleteThread empty id",
			call: func() error {
				_, err := server.client.DeleteThread(ctx, connect.NewRequest(&conversationv1.DeleteThreadRequest{}))
				return err
			},
		},
		{
			name: "EnableTopicShare empty topicId",
			call: func() error {
				_, err := server.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{}))
				return err
			},
		},
		{
			name: "EnableTopicShare unspecified visibility",
			call: func() error {
				_, err := server.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
					TopicId:    "tpc_x",
					Visibility: topicShareVisibilityPtr(conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_UNSPECIFIED),
				}))
				return err
			},
		},
		{
			name: "DisableTopicShare empty topicId",
			call: func() error {
				_, err := server.client.DisableTopicShare(ctx, connect.NewRequest(&conversationv1.DisableTopicShareRequest{}))
				return err
			},
		},
		{
			name: "GetTopicShare empty topicId",
			call: func() error {
				_, err := server.client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{}))
				return err
			},
		},
		{
			name: "UpdateTopicShareVisibility empty topicId",
			call: func() error {
				_, err := server.client.UpdateTopicShareVisibility(ctx, connect.NewRequest(
					&conversationv1.UpdateTopicShareVisibilityRequest{
						Visibility: conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK,
					},
				))
				return err
			},
		},
		{
			name: "UpdateTopicShareVisibility unspecified visibility",
			call: func() error {
				_, err := server.client.UpdateTopicShareVisibility(ctx, connect.NewRequest(
					&conversationv1.UpdateTopicShareVisibilityRequest{
						TopicId:    "tpc_x",
						Visibility: conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_UNSPECIFIED,
					},
				))
				return err
			},
		},
		{
			name: "GetTopicShareAccess empty shareId",
			call: func() error {
				_, err := server.client.GetTopicShareAccess(ctx, connect.NewRequest(&conversationv1.GetTopicShareAccessRequest{}))
				return err
			},
		},
		{
			name: "RecordTopicShareView empty shareId",
			call: func() error {
				_, err := server.client.RecordTopicShareView(ctx, connect.NewRequest(&conversationv1.RecordTopicShareViewRequest{}))
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connectErr := requireCode(t, tc.call(), connect.CodeInvalidArgument)
			if strings.Contains(connectErr.Message(), "SELECT") || strings.Contains(connectErr.Message(), "INSERT") {
				t.Fatalf("invalid argument message leaked SQL: %q", connectErr.Message())
			}
		})
	}
}
