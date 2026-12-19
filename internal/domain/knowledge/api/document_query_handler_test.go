package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestDocumentQueryHandlerRequiresActorOverConnect(t *testing.T) {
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
				"QueryDocuments": func() error {
					_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
					return err
				},
				"GetFolderBreadcrumb": func() error {
					_, err := server.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "root"}))
					return err
				},
				"SaveDocumentHistory": func() error {
					_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
						DocumentId: "doc_1", EditorData: "{}",
						SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
					}))
					return err
				},
				"SnapshotPageVersion": func() error {
					_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
						DocumentId: "doc_1",
						SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
					}))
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

func TestDocumentQueryHandlerValidationOverConnect(t *testing.T) {
	ctx := context.Background()
	server := startServer(t, api.NewKnowledgeBaseHandler(nil), browserActor(t, "user_1", ""))

	badCreator := knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_UNSPECIFIED
	badSort := knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_UNSPECIFIED
	tooBig := int32(101)
	cases := []struct {
		name string
		call func() error
	}{
		{"QueryDocuments unspecified creator", func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{Creator: &badCreator}))
			return err
		}},
		{"QueryDocuments unspecified sortBy", func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{SortBy: &badSort}))
			return err
		}},
		{"QueryDocuments pageSize > 100", func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{PageSize: &tooBig}))
			return err
		}},
		{"GetFolderBreadcrumb empty slug", func() error {
			_, err := server.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{}))
			return err
		}},
		{"SaveDocumentHistory missing documentId", func() error {
			_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				EditorData: "{}", SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			return err
		}},
		{"SaveDocumentHistory invalid json", func() error {
			_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: "doc_1", EditorData: "not-json",
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			return err
		}},
		{"SaveDocumentHistory unspecified saveSource", func() error {
			_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: "doc_1", EditorData: "{}",
			}))
			return err
		}},
		{"SnapshotPageVersion missing documentId", func() error {
			_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			return err
		}},
		{"SnapshotPageVersion non-manual saveSource", func() error {
			_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
				DocumentId: "doc_1",
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE,
			}))
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	t.Run("nil database surfaces generic internal errors", func(t *testing.T) {
		callErr := map[string]func() error{
			"QueryDocuments": func() error {
				_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
				return err
			},
			"GetFolderBreadcrumb": func() error {
				_, err := server.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "root"}))
				return err
			},
			"SaveDocumentHistory": func() error {
				_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
					DocumentId: "doc_1", EditorData: "{}",
					SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
				}))
				return err
			},
			"SnapshotPageVersion": func() error {
				_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
					DocumentId: "doc_1",
					SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
				}))
				return err
			},
		}
		for name, call := range callErr {
			t.Run(name, func(t *testing.T) {
				err := call()
				connectErr := requireCode(t, err, connect.CodeInternal)
				if connectErr.Message() != "internal error" {
					t.Fatalf("message = %q", connectErr.Message())
				}
				if strings.Contains(strings.ToLower(connectErr.Message()), "sql") {
					t.Fatalf("message leaked SQL details: %q", connectErr.Message())
				}
			})
		}
	})
}
