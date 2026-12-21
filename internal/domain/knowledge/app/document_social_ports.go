package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// DocumentCommentRepository is the persistence port consumed by
// DocumentCommentService. *store.DocumentCommentStore implements it.
type DocumentCommentRepository interface {
	Create(ctx context.Context, input store.CreateDocumentCommentInput) (*store.CreateDocumentCommentResult, error)
	Update(ctx context.Context, id string, patch store.DocumentCommentUpdate) (*store.UpdateDocumentCommentResult, error)
	Delete(ctx context.Context, id string, options ...store.DocumentCommentDeleteOptions) (string, error)
	FindByID(ctx context.Context, id string) (*store.DocumentCommentRecord, error)
	ListThreads(ctx context.Context, params store.DocumentCommentThreadsParams) (*store.DocumentCommentThreadsPage, error)
	ListReplies(ctx context.Context, params store.DocumentCommentRepliesParams) (*store.DocumentCommentRepliesPage, error)
	ListAnchors(ctx context.Context, documentID string) ([]store.DocumentCommentAnchorRecord, error)
	Summary(ctx context.Context, documentID string) (int64, error)
	FilterActiveWorkspaceMemberIDs(ctx context.Context, candidateIDs []string) ([]string, error)
}

// DocumentLikeRepository is the persistence port consumed by
// DocumentLikeService. *store.DocumentLikeStore implements it.
type DocumentLikeRepository interface {
	Like(ctx context.Context, documentID string) (*store.DocumentLikeResult, error)
	Unlike(ctx context.Context, documentID string) (*store.DocumentUnlikeResult, error)
	Summary(ctx context.Context, documentID string) (*store.DocumentLikeSummary, error)
}

// DocumentShareRepository is the persistence port consumed by
// DocumentShareService. *store.DocumentShareStore implements it.
type DocumentShareRepository interface {
	CreateShare(ctx context.Context, documentID, visibility, permission string) (*store.DocumentShareCreateResult, error)
	GetByDocumentID(ctx context.Context, documentID string) (*store.DocumentShareRecord, error)
	UpdateShare(ctx context.Context, documentID string, patch store.DocumentShareUpdate) (*store.DocumentShareRecord, error)
	DeleteShare(ctx context.Context, documentID string) (int64, error)
	GetSharedDocument(ctx context.Context, documentID, accessUserID string) (*store.DocumentShareAccessRecord, error)
}

// FileShareRepository is the persistence port consumed by FileShareService.
// *store.FileShareStore implements it.
type FileShareRepository interface {
	CreateShare(ctx context.Context, fileID, visibility string, config, metadata map[string]any) (*store.FileShareCreateResult, error)
	GetByFileID(ctx context.Context, fileID string) (*store.FileShareRecord, error)
	UpdateShare(ctx context.Context, fileID string, patch store.FileShareUpdate) (*store.FileShareRecord, error)
	DeleteShare(ctx context.Context, fileID string) (int64, error)
	GetSharedFile(ctx context.Context, shareID, accessUserID string) (*store.SharedFileRecord, error)
}
