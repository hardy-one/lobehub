package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validTopicRPCCalls(t *testing.T, ctx context.Context, client conversationv1connect.ConversationServiceClient) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"GetTopicDetail": func() error {
			_, err := client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: "tpc_x"}))
			return err
		},
		"GetTopics": func() error {
			_, err := client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
			return err
		},
		"QueryTopics": func() error {
			_, err := client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{}))
			return err
		},
		"GetTopicsByIds": func() error {
			_, err := client.GetTopicsByIds(ctx, connect.NewRequest(&conversationv1.GetTopicsByIdsRequest{Ids: []string{"tpc_x"}}))
			return err
		},
		"CreateTopic": func() error {
			_, err := client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
				Input: &conversationv1.TopicCreateInput{Title: "Title"},
			}))
			return err
		},
		"BatchCreateTopics": func() error {
			_, err := client.BatchCreateTopics(ctx, connect.NewRequest(&conversationv1.BatchCreateTopicsRequest{
				Inputs: []*conversationv1.TopicCreateInput{{Title: "Title"}},
			}))
			return err
		},
		"UpdateTopic": func() error {
			_, err := client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
				Id:    "tpc_x",
				Value: &conversationv1.TopicUpdateValue{},
			}))
			return err
		},
		"UpdateTopicMetadata": func() error {
			_, err := client.UpdateTopicMetadata(ctx, connect.NewRequest(&conversationv1.UpdateTopicMetadataRequest{
				Id:       "tpc_x",
				Metadata: mustStruct(t, map[string]any{"key": "value"}),
			}))
			return err
		},
		"MarkTopicRead": func() error {
			_, err := client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{Id: "tpc_x"}))
			return err
		},
		"DeleteTopic": func() error {
			_, err := client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: "tpc_x"}))
			return err
		},
		"BatchDeleteTopics": func() error {
			_, err := client.BatchDeleteTopics(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsRequest{Ids: []string{"tpc_x"}}))
			return err
		},
		"DeleteAllTopics": func() error {
			_, err := client.DeleteAllTopics(ctx, connect.NewRequest(&conversationv1.DeleteAllTopicsRequest{}))
			return err
		},
		"BatchDeleteTopicsBySessionId": func() error {
			_, err := client.BatchDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsBySessionIdRequest{
				SessionId: strPtr("ses_x"),
			}))
			return err
		},
		"BatchDeleteTopicsByGroupId": func() error {
			_, err := client.BatchDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByGroupIdRequest{
				GroupId: strPtr("grp_x"),
			}))
			return err
		},
		"BatchDeleteTopicsByAgentId": func() error {
			_, err := client.BatchDeleteTopicsByAgentId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByAgentIdRequest{
				AgentId: "agt_x",
			}))
			return err
		},
		"SoftDeleteTopics": func() error {
			_, err := client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{Ids: []string{"tpc_x"}}))
			return err
		},
		"SoftDeleteAllTopics": func() error {
			_, err := client.SoftDeleteAllTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteAllTopicsRequest{}))
			return err
		},
		"SoftDeleteTopicsBySessionId": func() error {
			_, err := client.SoftDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsBySessionIdRequest{
				SessionId: strPtr("ses_x"),
			}))
			return err
		},
		"SoftDeleteTopicsByGroupId": func() error {
			_, err := client.SoftDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsByGroupIdRequest{
				GroupId: strPtr("grp_x"),
			}))
			return err
		},
		"RestoreTopics": func() error {
			_, err := client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{Ids: []string{"tpc_x"}}))
			return err
		},
		"ListTrashedTopics": func() error {
			_, err := client.ListTrashedTopics(ctx, connect.NewRequest(&conversationv1.ListTrashedTopicsRequest{Ids: []string{"tpc_x"}}))
			return err
		},
		"PurgeTopics": func() error {
			_, err := client.PurgeTopics(ctx, connect.NewRequest(&conversationv1.PurgeTopicsRequest{Ids: []string{"tpc_x"}}))
			return err
		},
		"CountTopics": func() error {
			_, err := client.CountTopics(ctx, connect.NewRequest(&conversationv1.CountTopicsRequest{}))
			return err
		},
		"HasTopics": func() error {
			_, err := client.HasTopics(ctx, connect.NewRequest(&conversationv1.HasTopicsRequest{}))
			return err
		},
		"HasTopicFiles": func() error {
			_, err := client.HasTopicFiles(ctx, connect.NewRequest(&conversationv1.HasTopicFilesRequest{
				Ids: []string{"tpc_x"},
			}))
			return err
		},
		"GetMaxTaskDuration": func() error {
			_, err := client.GetMaxTaskDuration(ctx, connect.NewRequest(&conversationv1.GetMaxTaskDurationRequest{}))
			return err
		},
		"RankTopics": func() error {
			_, err := client.RankTopics(ctx, connect.NewRequest(&conversationv1.RankTopicsRequest{}))
			return err
		},
		"RecentTopics": func() error {
			_, err := client.RecentTopics(ctx, connect.NewRequest(&conversationv1.RecentTopicsRequest{}))
			return err
		},
		"SearchTopics": func() error {
			_, err := client.SearchTopics(ctx, connect.NewRequest(&conversationv1.SearchTopicsRequest{Keywords: "x"}))
			return err
		},
		"GetTopicTranscript": func() error {
			_, err := client.GetTopicTranscript(ctx, connect.NewRequest(&conversationv1.GetTopicTranscriptRequest{TopicId: "tpc_x"}))
			return err
		},
		"GetTopicContext": func() error {
			_, err := client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{TopicId: "tpc_x"}))
			return err
		},
		"CloneTopic": func() error {
			_, err := client.CloneTopic(ctx, connect.NewRequest(&conversationv1.CloneTopicRequest{Id: "tpc_x"}))
			return err
		},
		"ForkTopic": func() error {
			_, err := client.ForkTopic(ctx, connect.NewRequest(&conversationv1.ForkTopicRequest{
				Id: "tpc_x", MessageId: "msg_x",
			}))
			return err
		},
		"BranchTopicAtMessage": func() error {
			_, err := client.BranchTopicAtMessage(ctx, connect.NewRequest(&conversationv1.BranchTopicAtMessageRequest{
				TopicId: "tpc_x", MessageId: "msg_x", Content: "edited",
			}))
			return err
		},
		"ImportTopic": func() error {
			_, err := client.ImportTopic(ctx, connect.NewRequest(&conversationv1.ImportTopicRequest{
				AgentId: "agt_x", Data: `[{"role":"user","content":"x"}]`,
			}))
			return err
		},
		"UpdateTopicModel": func() error {
			_, err := client.UpdateTopicModel(ctx, connect.NewRequest(&conversationv1.UpdateTopicModelRequest{
				Id: "tpc_x", Model: "m", Provider: "p",
			}))
			return err
		},
		"BatchMoveTopics": func() error {
			_, err := client.BatchMoveTopics(ctx, connect.NewRequest(&conversationv1.BatchMoveTopicsRequest{
				TargetAgentId: "agt_x", TopicIds: []string{"tpc_x"},
			}))
			return err
		},
		"CancelRateLimitContinuation": func() error {
			_, err := client.CancelRateLimitContinuation(ctx, connect.NewRequest(
				&conversationv1.CancelRateLimitContinuationRequest{Id: "tpc_x"},
			))
			return err
		},
		"SettleRunningOperation": func() error {
			_, err := client.SettleRunningOperation(ctx, connect.NewRequest(
				&conversationv1.SettleRunningOperationRequest{Id: "tpc_x", OperationId: "op_x"},
			))
			return err
		},
		"IssueWorktreeReceipt": func() error {
			_, err := client.IssueWorktreeReceipt(ctx, connect.NewRequest(&conversationv1.IssueWorktreeReceiptRequest{}))
			return err
		},
		"DiscardOwnedWorktree": func() error {
			_, err := client.DiscardOwnedWorktree(ctx, connect.NewRequest(&conversationv1.DiscardOwnedWorktreeRequest{
				TopicId: "tpc_x", Path: "/work/x",
			}))
			return err
		},
		"KeepOwnedWorktree": func() error {
			_, err := client.KeepOwnedWorktree(ctx, connect.NewRequest(&conversationv1.KeepOwnedWorktreeRequest{
				TopicId: "tpc_x", Path: "/work/x",
			}))
			return err
		},
		"ClaimLocalWorktreeCleanups": func() error {
			_, err := client.ClaimLocalWorktreeCleanups(ctx, connect.NewRequest(&conversationv1.ClaimLocalWorktreeCleanupsRequest{}))
			return err
		},
		"ReportOwnedWorktreeCleanup": func() error {
			_, err := client.ReportOwnedWorktreeCleanup(ctx, connect.NewRequest(&conversationv1.ReportOwnedWorktreeCleanupRequest{
				TopicId: "tpc_x", Path: "/work/x", Trigger: "archived",
				Result: &conversationv1.OwnedWorktreeCleanupResult{Outcome: "removed"},
			}))
			return err
		},
		"RestoreOwnedWorktree": func() error {
			_, err := client.RestoreOwnedWorktree(ctx, connect.NewRequest(&conversationv1.RestoreOwnedWorktreeRequest{
				TopicId: "tpc_x", Path: "/work/x",
			}))
			return err
		},
	}
}

func TestTopicHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := topicTestContext(t)

	t.Run("missing actor context", func(t *testing.T) {
		server := startTopicServer(t, testDB, nil)
		for name, call := range validTopicRPCCalls(t, ctx, server.client) {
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
		for name, call := range validTopicRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestTopicHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := topicTestContext(t)
	server := startTopicServer(t, nil, testActor(t, "user_nil_db", ""))
	for name, call := range validTopicRPCCalls(t, ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestTopicHandlerInvalidArguments(t *testing.T) {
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
			name: "GetTopicDetail empty id",
			call: func() error {
				_, err := server.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{}))
				return err
			},
		},
		{
			name: "GetTopics negative current",
			call: func() error {
				_, err := server.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
					Current: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "GetTopics negative pageSize",
			call: func() error {
				_, err := server.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
					PageSize: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "GetTopics pageSize above cap",
			call: func() error {
				_, err := server.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
					PageSize: int32Ptr(101),
				}))
				return err
			},
		},
		{
			name: "GetTopics unspecified status filter",
			call: func() error {
				_, err := server.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
					Statuses: []conversationv1.TopicStatus{conversationv1.TopicStatus_TOPIC_STATUS_UNSPECIFIED},
				}))
				return err
			},
		},
		{
			name: "GetTopics invalid sortBy",
			call: func() error {
				_, err := server.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
					SortBy: topicSortByPtr(conversationv1.TopicQuerySortBy(99)),
				}))
				return err
			},
		},
		{
			name: "CreateTopic missing input",
			call: func() error {
				_, err := server.client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{}))
				return err
			},
		},
		{
			name: "CreateTopic empty title",
			call: func() error {
				_, err := server.client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
					Input: &conversationv1.TopicCreateInput{},
				}))
				return err
			},
		},
		{
			name: "CreateTopic unspecified status",
			call: func() error {
				_, err := server.client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
					Input: &conversationv1.TopicCreateInput{
						Title:  "Title",
						Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_UNSPECIFIED),
					},
				}))
				return err
			},
		},
		{
			name: "CreateTopic read-only legacy visibility",
			call: func() error {
				_, err := server.client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
					Input: &conversationv1.TopicCreateInput{
						Title:      "Title",
						Visibility: topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_OWNER),
					},
				}))
				return err
			},
		},
		{
			name: "CreateTopic invalid timestamp",
			call: func() error {
				_, err := server.client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
					Input: &conversationv1.TopicCreateInput{
						Title:       "Title",
						CompletedAt: invalidTimestamp,
					},
				}))
				return err
			},
		},
		{
			name: "BatchCreateTopics invalid second item",
			call: func() error {
				_, err := server.client.BatchCreateTopics(ctx, connect.NewRequest(&conversationv1.BatchCreateTopicsRequest{
					Inputs: []*conversationv1.TopicCreateInput{
						{Title: "First"},
						{},
					},
				}))
				return err
			},
		},
		{
			name: "UpdateTopic empty id",
			call: func() error {
				_, err := server.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
					Value: &conversationv1.TopicUpdateValue{},
				}))
				return err
			},
		},
		{
			name: "UpdateTopic unspecified status",
			call: func() error {
				_, err := server.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
					Id: "tpc_x",
					Value: &conversationv1.TopicUpdateValue{
						Status: &conversationv1.NullableTopicStatus{
							Value: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_UNSPECIFIED),
						},
					},
				}))
				return err
			},
		},
		{
			name: "UpdateTopic read-only legacy visibility",
			call: func() error {
				_, err := server.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
					Id: "tpc_x",
					Value: &conversationv1.TopicUpdateValue{
						Visibility: &conversationv1.NullableTopicVisibility{
							Value: topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_OWNER),
						},
					},
				}))
				return err
			},
		},
		{
			name: "UpdateTopic invalid timestamp",
			call: func() error {
				_, err := server.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
					Id: "tpc_x",
					Value: &conversationv1.TopicUpdateValue{
						CompletedAt: &conversationv1.NullableTimestamp{Value: invalidTimestamp},
					},
				}))
				return err
			},
		},
		{
			name: "UpdateTopicMetadata empty id",
			call: func() error {
				_, err := server.client.UpdateTopicMetadata(ctx, connect.NewRequest(&conversationv1.UpdateTopicMetadataRequest{
					Metadata: mustStruct(t, map[string]any{}),
				}))
				return err
			},
		},
		{
			name: "UpdateTopicMetadata missing metadata",
			call: func() error {
				_, err := server.client.UpdateTopicMetadata(ctx, connect.NewRequest(&conversationv1.UpdateTopicMetadataRequest{
					Id: "tpc_x",
				}))
				return err
			},
		},
		{
			name: "MarkTopicRead empty id",
			call: func() error {
				_, err := server.client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{}))
				return err
			},
		},
		{
			name: "DeleteTopic empty id",
			call: func() error {
				_, err := server.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{}))
				return err
			},
		},
		{
			name: "BatchDeleteTopicsByAgentId empty agentId",
			call: func() error {
				_, err := server.client.BatchDeleteTopicsByAgentId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByAgentIdRequest{}))
				return err
			},
		},
		{
			name: "BatchDeleteTopicsBySessionId invalid scope",
			call: func() error {
				_, err := server.client.BatchDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsBySessionIdRequest{
					Scope: conversationv1.TopicBulkScope(99),
				}))
				return err
			},
		},
		{
			name: "SoftDeleteTopics invalid scope",
			call: func() error {
				_, err := server.client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
					Scope: conversationv1.TopicBulkScope(99),
				}))
				return err
			},
		},
		{
			name: "SoftDeleteTopicsBySessionId invalid scope",
			call: func() error {
				_, err := server.client.SoftDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsBySessionIdRequest{
					Scope: conversationv1.TopicBulkScope(99),
				}))
				return err
			},
		},
		{
			name: "SoftDeleteTopicsByGroupId invalid scope",
			call: func() error {
				_, err := server.client.SoftDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsByGroupIdRequest{
					Scope: conversationv1.TopicBulkScope(99),
				}))
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connectErr := requireCode(t, tc.call(), connect.CodeInvalidArgument)
			if strings.Contains(strings.ToLower(connectErr.Message()), "sql") {
				t.Fatalf("message leaks SQL detail: %q", connectErr.Message())
			}
		})
	}
}
