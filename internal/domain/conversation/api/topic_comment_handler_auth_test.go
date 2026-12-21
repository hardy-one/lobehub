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

func validTopicCommentRPCCalls(
	t *testing.T,
	ctx context.Context,
	client conversationv1connect.ConversationServiceClient,
) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"GetTopicComment": func() error {
			_, err := client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "tcm_x"}))
			return err
		},
		"ListTopicCommentThreads": func() error {
			_, err := client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
				TopicId: "tpc_x",
			}))
			return err
		},
		"ListTopicCommentReplies": func() error {
			_, err := client.ListTopicCommentReplies(ctx, connect.NewRequest(&conversationv1.ListTopicCommentRepliesRequest{
				RootCommentId: "tcm_x",
			}))
			return err
		},
		"CreateTopicComment": func() error {
			_, err := client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: "client_x", Content: "hello",
			}))
			return err
		},
		"UpdateTopicComment": func() error {
			_, err := client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{
				Id: "tcm_x", Content: strPtr("updated"),
			}))
			return err
		},
		"DeleteTopicComment": func() error {
			_, err := client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: "tcm_x"}))
			return err
		},
		"ModerateRemoveTopicComment": func() error {
			_, err := client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{Id: "tcm_x"}))
			return err
		},
		"RestoreTopicComment": func() error {
			_, err := client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{Id: "tcm_x"}))
			return err
		},
		"GetTopicCommentSummary": func() error {
			_, err := client.GetTopicCommentSummary(ctx, connect.NewRequest(&conversationv1.GetTopicCommentSummaryRequest{
				TopicId: "tpc_x",
			}))
			return err
		},
	}
}

func validTopicDocumentRPCCalls(
	t *testing.T,
	ctx context.Context,
	client conversationv1connect.ConversationServiceClient,
) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"AssociateTopicDocument": func() error {
			_, err := client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
				TopicId: "tpc_x", DocumentId: "doc_x",
			}))
			return err
		},
		"CreateTopicDocument": func() error {
			_, err := client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
				TopicId: "tpc_x", Title: "title", Content: "body",
			}))
			return err
		},
		"DisassociateTopicDocument": func() error {
			_, err := client.DisassociateTopicDocument(ctx, connect.NewRequest(&conversationv1.DisassociateTopicDocumentRequest{
				TopicId: "tpc_x", DocumentId: "doc_x",
			}))
			return err
		},
		"GetTopicDocument": func() error {
			_, err := client.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
				TopicId: "tpc_x", DocumentId: "doc_x",
			}))
			return err
		},
		"ListTopicDocuments": func() error {
			_, err := client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
				TopicId: "tpc_x",
			}))
			return err
		},
		"ListDocumentTopics": func() error {
			_, err := client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
				DocumentId: "doc_x",
			}))
			return err
		},
	}
}

func TestTopicCommentAndDocumentHandlersUnauthenticatedAndAnonymous(t *testing.T) {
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
			calls := validTopicCommentRPCCalls(t, ctx, server.client)
			for name, call := range validTopicDocumentRPCCalls(t, ctx, server.client) {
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

func TestTopicCommentAndDocumentHandlersInvalidArguments(t *testing.T) {
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	emptyCursor := ""
	emptyMessage := "  "
	emptyDocument := "  "
	zeroLimit := int32(0)
	tooLargeLimit := int32(51)
	tooLargeDocumentLimit := int32(201)
	emptyContent := ""
	emptyType := "  "

	cases := []struct {
		name string
		call func() error
	}{
		{"GetTopicComment blank id", func() error {
			_, err := server.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "  "}))
			return err
		}},
		{"ListTopicCommentThreads blank topic", func() error {
			_, err := server.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{TopicId: " "}))
			return err
		}},
		{"ListTopicCommentThreads empty cursor", func() error {
			_, err := server.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
				TopicId: "tpc_x", Cursor: &emptyCursor,
			}))
			return err
		}},
		{"ListTopicCommentThreads zero limit", func() error {
			_, err := server.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
				TopicId: "tpc_x", Limit: &zeroLimit,
			}))
			return err
		}},
		{"ListTopicCommentThreads large limit", func() error {
			_, err := server.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
				TopicId: "tpc_x", Limit: &tooLargeLimit,
			}))
			return err
		}},
		{"ListTopicCommentThreads blank message", func() error {
			_, err := server.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
				TopicId: "tpc_x", MessageId: &emptyMessage,
			}))
			return err
		}},
		{"ListTopicCommentReplies blank root", func() error {
			_, err := server.client.ListTopicCommentReplies(ctx, connect.NewRequest(&conversationv1.ListTopicCommentRepliesRequest{RootCommentId: " "}))
			return err
		}},
		{"ListTopicCommentReplies zero limit", func() error {
			_, err := server.client.ListTopicCommentReplies(ctx, connect.NewRequest(&conversationv1.ListTopicCommentRepliesRequest{
				RootCommentId: "tcm_x", Limit: &zeroLimit,
			}))
			return err
		}},
		{"CreateTopicComment blank fields", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: " ", ClientId: "c", Content: "x",
			}))
			return err
		}},
		{"CreateTopicComment blank client", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: " ", Content: "x",
			}))
			return err
		}},
		{"CreateTopicComment blank content", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: "c", Content: " ",
			}))
			return err
		}},
		{"CreateTopicComment oversized content", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: "c", Content: strings.Repeat("a", 10001),
			}))
			return err
		}},
		{"CreateTopicComment oversized editorData", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: "c", Content: "x",
				EditorData: mustValue(t, map[string]any{"big": strings.Repeat("x", 129*1024)}),
			}))
			return err
		}},
		{"CreateTopicComment blank parent", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: "c", Content: "x", ParentCommentId: &emptyMessage,
			}))
			return err
		}},
		{"CreateTopicComment reply with anchor", func() error {
			_, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
				TopicId: "tpc_x", ClientId: "c", Content: "x",
				ParentCommentId: strPtr("tcm_parent"), MessageId: strPtr("msg_x"),
			}))
			return err
		}},
		{"UpdateTopicComment blank id", func() error {
			_, err := server.client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{
				Id: " ", Content: strPtr("x"),
			}))
			return err
		}},
		{"UpdateTopicComment no fields", func() error {
			_, err := server.client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{Id: "tcm_x"}))
			return err
		}},
		{"UpdateTopicComment blank content", func() error {
			_, err := server.client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{
				Id: "tcm_x", Content: &emptyContent,
			}))
			return err
		}},
		{"DeleteTopicComment blank id", func() error {
			_, err := server.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: " "}))
			return err
		}},
		{"ModerateRemoveTopicComment blank id", func() error {
			_, err := server.client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{Id: " "}))
			return err
		}},
		{"RestoreTopicComment blank id", func() error {
			_, err := server.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{Id: " "}))
			return err
		}},
		{"GetTopicCommentSummary blank topic", func() error {
			_, err := server.client.GetTopicCommentSummary(ctx, connect.NewRequest(&conversationv1.GetTopicCommentSummaryRequest{TopicId: " "}))
			return err
		}},
		{"AssociateTopicDocument blank topic", func() error {
			_, err := server.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
				TopicId: " ", DocumentId: "doc_x",
			}))
			return err
		}},
		{"AssociateTopicDocument blank document", func() error {
			_, err := server.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
				TopicId: "tpc_x", DocumentId: emptyDocument,
			}))
			return err
		}},
		{"CreateTopicDocument blank topic", func() error {
			_, err := server.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
				TopicId: " ", Title: "title", Content: "body",
			}))
			return err
		}},
		{"CreateTopicDocument blank type", func() error {
			_, err := server.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
				TopicId: "tpc_x", Title: "title", Content: "body", Type: &emptyType,
			}))
			return err
		}},
		{"DisassociateTopicDocument blank topic", func() error {
			_, err := server.client.DisassociateTopicDocument(ctx, connect.NewRequest(&conversationv1.DisassociateTopicDocumentRequest{
				TopicId: " ", DocumentId: "doc_x",
			}))
			return err
		}},
		{"GetTopicDocument blank document", func() error {
			_, err := server.client.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
				TopicId: "tpc_x", DocumentId: " ",
			}))
			return err
		}},
		{"ListTopicDocuments blank topic", func() error {
			_, err := server.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{TopicId: " "}))
			return err
		}},
		{"ListTopicDocuments blank type", func() error {
			_, err := server.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
				TopicId: "tpc_x", Type: &emptyType,
			}))
			return err
		}},
		{"ListTopicDocuments empty cursor", func() error {
			_, err := server.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
				TopicId: "tpc_x", Cursor: &emptyCursor,
			}))
			return err
		}},
		{"ListTopicDocuments zero limit", func() error {
			_, err := server.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
				TopicId: "tpc_x", Limit: &zeroLimit,
			}))
			return err
		}},
		{"ListTopicDocuments oversized limit", func() error {
			_, err := server.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
				TopicId: "tpc_x", Limit: &tooLargeDocumentLimit,
			}))
			return err
		}},
		{"ListDocumentTopics blank document", func() error {
			_, err := server.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{DocumentId: " "}))
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	// A personal actor (no workspace) cannot use the workspace-only comment API.
	personal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	_, err := personal.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_x", ClientId: "c", Content: "x",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = personal.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
		TopicId: "tpc_x",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = personal.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "tcm_x"}))
	requireCode(t, err, connect.CodeInvalidArgument)
}
