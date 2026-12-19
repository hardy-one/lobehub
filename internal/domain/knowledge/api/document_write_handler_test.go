package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestDocumentWriteHandlerRequiresActorOverConnect(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		actor func(*testing.T) *kernel.ActorContext
	}{
		{name: "missing actor", actor: func(*testing.T) *kernel.ActorContext { return nil }},
		{name: "anonymous actor", actor: func(t *testing.T) *kernel.ActorContext { return anonymousActor(t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startServer(t, api.NewKnowledgeBaseHandler(nil), tc.actor(t))

			calls := map[string]func() error{
				"CreateDocument": func() error {
					_, err := server.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{Title: "Doc"}))
					return err
				},
				"CreateDocuments": func() error {
					_, err := server.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{}))
					return err
				},
				"UpdateDocument": func() error {
					_, err := server.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{Id: "docs_1"}))
					return err
				},
				"DeleteDocument": func() error {
					_, err := server.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_1"}))
					return err
				},
				"DeleteDocuments": func() error {
					_, err := server.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{Ids: []string{"docs_1"}}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					requireCode(t, call(), connect.CodeUnauthenticated)
				})
			}
		})
	}
}

func TestDocumentWriteHandlerValidationOverConnect(t *testing.T) {
	ctx := context.Background()
	server := startServer(t, api.NewKnowledgeBaseHandler(nil), browserActor(t, "user_1", ""))

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "CreateDocument invalid visibility",
			call: func() error {
				visibility := knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED
				_, err := server.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
					Title:      "Doc",
					Visibility: &visibility,
				}))
				return err
			},
		},
		{
			name: "UpdateDocument missing id",
			call: func() error {
				_, err := server.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{}))
				return err
			},
		},
		{
			name: "UpdateDocument invalid timestamp",
			call: func() error {
				_, err := server.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
					Id:                "docs_1",
					ExpectedUpdatedAt: &timestamppb.Timestamp{Seconds: 253402300800},
				}))
				return err
			},
		},
		{
			name: "DeleteDocument missing id",
			call: func() error {
				_, err := server.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{}))
				return err
			},
		},
		{
			name: "DeleteDocuments empty element",
			call: func() error {
				_, err := server.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
					Ids: []string{"docs_1", ""},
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

	t.Run("nil database surfaces generic internal error", func(t *testing.T) {
		_, err := server.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
			Title: "Doc",
		}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if strings.Contains(strings.ToLower(connectErr.Message()), "sql") {
			t.Fatalf("message leaked SQL details: %q", connectErr.Message())
		}
	})
}
