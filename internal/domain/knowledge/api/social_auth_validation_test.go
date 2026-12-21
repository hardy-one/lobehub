package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func socialDocShareVisibility(value knowledgev1.DocumentShareVisibility) *knowledgev1.DocumentShareVisibility {
	return &value
}

func socialDocSharePermission(value knowledgev1.DocumentSharePermission) *knowledgev1.DocumentSharePermission {
	return &value
}

func socialFileShareVisibility(value knowledgev1.FileShareVisibility) *knowledgev1.FileShareVisibility {
	return &value
}

func TestSocialServicesRequireAuthentication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, tc := range []struct {
		name  string
		actor func(*testing.T) *kernel.ActorContext
	}{
		{"missing actor", func(*testing.T) *kernel.ActorContext { return nil }},
		{"anonymous actor", func(t *testing.T) *kernel.ActorContext { return anonymousActor(t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startSocialServer(t, nil, tc.actor(t))
			calls := map[string]func() error{
				"DocumentComment.Create": func() error {
					_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
						DocumentId: "doc_1", ClientId: "c1", Content: "hi",
					}))
					return err
				},
				"DocumentComment.Get": func() error {
					_, err := server.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: "id"}))
					return err
				},
				"DocumentComment.Update": func() error {
					_, err := server.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
						Id: "id", Content: stringPointer("hi"),
					}))
					return err
				},
				"DocumentComment.Delete": func() error {
					_, err := server.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: "id"}))
					return err
				},
				"DocumentComment.ListAnchors": func() error {
					_, err := server.comments.ListAnchors(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListAnchorsRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentComment.ListReplies": func() error {
					_, err := server.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{RootCommentId: "root"}))
					return err
				},
				"DocumentComment.ListThreads": func() error {
					_, err := server.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentComment.Summary": func() error {
					_, err := server.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentLike.Like": func() error {
					_, err := server.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentLike.Unlike": func() error {
					_, err := server.likes.Unlike(ctx, connect.NewRequest(&knowledgev1.UnlikeRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentLike.Summary": func() error {
					_, err := server.likes.Summary(ctx, connect.NewRequest(&knowledgev1.SummaryRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentShare.Create": func() error {
					_, err := server.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentShare.Get": func() error {
					_, err := server.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "doc"}))
					return err
				},
				"DocumentShare.Update": func() error {
					_, err := server.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
						DocumentId: "doc", Visibility: socialDocShareVisibility(knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_LINK),
					}))
					return err
				},
				"DocumentShare.Delete": func() error {
					_, err := server.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc"}))
					return err
				},
				"FileShare.Create": func() error {
					_, err := server.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: "file_1"}))
					return err
				},
				"FileShare.GetShareSettings": func() error {
					_, err := server.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_1"}))
					return err
				},
				"FileShare.UpdateShareSettings": func() error {
					_, err := server.fileShares.UpdateShareSettings(ctx, connect.NewRequest(&knowledgev1.UpdateShareSettingsRequest{
						FileId: "file_1", Visibility: socialFileShareVisibility(knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_LINK),
					}))
					return err
				},
				"FileShare.Delete": func() error {
					_, err := server.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_1"}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					requireCode(t, call(), connect.CodeUnauthenticated)
				})
			}
			// Public share resolution never requires authentication; with a nil
			// database it collapses to the generic internal error.
			_, err := server.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc"}))
			requireCode(t, err, connect.CodeInternal)
			_, err = server.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: "share"}))
			requireCode(t, err, connect.CodeInternal)
		})
	}
}

func TestSocialServicesValidationRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := startSocialServer(t, nil, browserActor(t, "alice", "ws1"))
	personal := startSocialServer(t, nil, browserActor(t, "alice", ""))
	publicServer := startSocialServer(t, nil, nil)

	incompleteAttachment := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "file", "status": "uploading", "fileUrl": "files/x"},
			},
		},
	}
	badAnchor := &knowledgev1.DocumentCommentSelectionAnchor{Quote: "hello", Start: 0, End: 3}
	validAnchor := &knowledgev1.DocumentCommentSelectionAnchor{Quote: "hello", Start: 0, End: 5}
	parentID := "parent-id"

	tests := []struct {
		name string
		call func() error
	}{
		{
			"comment create missing document",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					ClientId: "c1", Content: "hi",
				}))
				return err
			},
		},
		{
			"comment create missing client",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					DocumentId: "doc", Content: "hi",
				}))
				return err
			},
		},
		{
			"comment create blank content",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					DocumentId: "doc", ClientId: "c1", Content: "   ",
				}))
				return err
			},
		},
		{
			"comment create overlong content",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					DocumentId: "doc", ClientId: "c1", Content: strings.Repeat("a", 10001),
				}))
				return err
			},
		},
		{
			"comment create incomplete attachment",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					DocumentId: "doc", ClientId: "c1", Content: "hi",
					EditorData: socialValue(t, incompleteAttachment),
				}))
				return err
			},
		},
		{
			"comment create bad anchor",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					DocumentId: "doc", ClientId: "c1", Content: "hi", SelectionAnchor: badAnchor,
				}))
				return err
			},
		},
		{
			"comment create reply with anchor",
			func() error {
				_, err := server.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
					DocumentId: "doc", ClientId: "c1", Content: "hi",
					ParentCommentId: &parentID, SelectionAnchor: validAnchor,
				}))
				return err
			},
		},
		{
			"comment get missing id",
			func() error {
				_, err := server.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{}))
				return err
			},
		},
		{
			"comment update no fields",
			func() error {
				_, err := server.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{Id: "id"}))
				return err
			},
		},
		{
			"comment update empty content",
			func() error {
				_, err := server.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
					Id: "id", Content: stringPointer("  "),
				}))
				return err
			},
		},
		{
			"comment update incomplete attachment",
			func() error {
				_, err := server.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
					Id: "id", EditorData: socialValue(t, incompleteAttachment),
				}))
				return err
			},
		},
		{
			"comment delete missing id",
			func() error {
				_, err := server.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{}))
				return err
			},
		},
		{
			"comment anchors missing doc",
			func() error {
				_, err := server.comments.ListAnchors(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListAnchorsRequest{}))
				return err
			},
		},
		{
			"comment replies missing root",
			func() error {
				_, err := server.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{}))
				return err
			},
		},
		{
			"comment replies zero limit",
			func() error {
				_, err := server.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{
					RootCommentId: "root", Limit: int32Pointer(0),
				}))
				return err
			},
		},
		{
			"comment replies limit over max",
			func() error {
				_, err := server.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{
					RootCommentId: "root", Limit: int32Pointer(51),
				}))
				return err
			},
		},
		{
			"comment replies blank cursor",
			func() error {
				_, err := server.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{
					RootCommentId: "root", Cursor: stringPointer(" "),
				}))
				return err
			},
		},
		{
			"comment threads missing doc",
			func() error {
				_, err := server.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{}))
				return err
			},
		},
		{
			"comment threads zero limit",
			func() error {
				_, err := server.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
					DocumentId: "doc", Limit: int32Pointer(0),
				}))
				return err
			},
		},
		{
			"comment summary missing doc",
			func() error {
				_, err := server.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{}))
				return err
			},
		},
		{
			"comment summary personal scope",
			func() error {
				_, err := personal.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{DocumentId: "doc"}))
				return err
			},
		},
		{
			"like missing document",
			func() error {
				_, err := server.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{}))
				return err
			},
		},
		{
			"unlike missing document",
			func() error {
				_, err := server.likes.Unlike(ctx, connect.NewRequest(&knowledgev1.UnlikeRequest{}))
				return err
			},
		},
		{
			"like summary missing document",
			func() error {
				_, err := server.likes.Summary(ctx, connect.NewRequest(&knowledgev1.SummaryRequest{}))
				return err
			},
		},
		{
			"like personal scope",
			func() error {
				_, err := personal.likes.Like(ctx, connect.NewRequest(&knowledgev1.LikeRequest{DocumentId: "doc"}))
				return err
			},
		},
		{
			"document share create missing doc",
			func() error {
				_, err := server.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{}))
				return err
			},
		},
		{
			"document share create invalid visibility",
			func() error {
				_, err := server.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{
					DocumentId: "doc",
					Visibility: socialDocShareVisibility(knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_UNSPECIFIED),
				}))
				return err
			},
		},
		{
			"document share create invalid permission",
			func() error {
				_, err := server.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{
					DocumentId: "doc",
					Permission: socialDocSharePermission(knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_UNSPECIFIED),
				}))
				return err
			},
		},
		{
			"document share get missing doc",
			func() error {
				_, err := server.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{}))
				return err
			},
		},
		{
			"document share update no fields",
			func() error {
				_, err := server.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{DocumentId: "doc"}))
				return err
			},
		},
		{
			"document share update invalid visibility",
			func() error {
				_, err := server.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
					DocumentId: "doc", Visibility: socialDocShareVisibility(knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_UNSPECIFIED),
				}))
				return err
			},
		},
		{
			"document share delete missing doc",
			func() error {
				_, err := server.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{}))
				return err
			},
		},
		{
			"file share create missing file",
			func() error {
				_, err := server.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{}))
				return err
			},
		},
		{
			"file share create invalid visibility",
			func() error {
				_, err := server.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{
					FileId:     "file_1",
					Visibility: socialFileShareVisibility(knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_UNSPECIFIED),
				}))
				return err
			},
		},
		{
			"file share get missing file",
			func() error {
				_, err := server.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{}))
				return err
			},
		},
		{
			"file share update no fields",
			func() error {
				_, err := server.fileShares.UpdateShareSettings(ctx, connect.NewRequest(&knowledgev1.UpdateShareSettingsRequest{FileId: "file_1"}))
				return err
			},
		},
		{
			"file share update invalid visibility",
			func() error {
				_, err := server.fileShares.UpdateShareSettings(ctx, connect.NewRequest(&knowledgev1.UpdateShareSettingsRequest{
					FileId:     "file_1",
					Visibility: socialFileShareVisibility(knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_UNSPECIFIED),
				}))
				return err
			},
		},
		{
			"file share delete missing file",
			func() error {
				_, err := server.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{}))
				return err
			},
		},
		{
			"public shared document missing id",
			func() error {
				_, err := publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{}))
				return err
			},
		},
		{
			"public shared file missing share id",
			func() error {
				_, err := publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{}))
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}
}
