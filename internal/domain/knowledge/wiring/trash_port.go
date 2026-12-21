package wiring

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// TrashPortOption customizes the knowledge trash adapter factory.
type TrashPortOption func(*TrashPortFactory)

// WithTrashObjectStorage wires object cleanup into document/file/knowledge
// base purges using the same adapter as the knowledge APIs.
func WithTrashObjectStorage(objectStorage ObjectStorage) TrashPortOption {
	return func(f *TrashPortFactory) {
		if objectStorage != nil {
			f.objectDeleter = NewFileObjectDeleter(objectStorage)
		}
	}
}

// WithTrashObjectDeleter injects a FileObjectDeleter directly (tests).
func WithTrashObjectDeleter(deleter store.FileObjectDeleter) TrashPortOption {
	return func(f *TrashPortFactory) {
		if deleter != nil {
			f.objectDeleter = deleter
		}
	}
}

// TrashPortFactory builds knowledge recycle-bin adapters for the unified
// TrashService.
type TrashPortFactory struct {
	db            *sql.DB
	objectDeleter store.FileObjectDeleter
}

// NewTrashPortFactory creates a factory bound to db.
func NewTrashPortFactory(db *sql.DB, opts ...TrashPortOption) *TrashPortFactory {
	factory := &TrashPortFactory{db: db}
	for _, opt := range opts {
		if opt != nil {
			opt(factory)
		}
	}
	return factory
}

// NewPort builds a caller-scoped adapter.
func (f *TrashPortFactory) NewPort(userID, workspaceID string) conversation.TrashDomainPort {
	var workspace *string
	if strings.TrimSpace(workspaceID) != "" {
		ws := strings.TrimSpace(workspaceID)
		workspace = &ws
	}
	return &trashPort{
		documents: store.NewDocumentStore(f.db, store.DocumentStoreOptions{
			UserID:      userID,
			WorkspaceID: workspace,
		}),
		files: store.NewFileWriteStore(f.db, store.FileWriteStoreOptions{
			UserID:      userID,
			WorkspaceID: workspace,
		}),
		knowledgeBases: store.NewKnowledgeBaseStore(f.db, store.KnowledgeBaseStoreOptions{
			UserID:      userID,
			WorkspaceID: workspace,
			DeleteOptions: store.KnowledgeBaseDeleteOptions{
				ObjectDeleter: f.objectDeleter,
			},
		}),
		objectDeleter: f.objectDeleter,
	}
}

type trashPort struct {
	documents      *store.DocumentStore
	files          *store.FileWriteStore
	knowledgeBases *store.KnowledgeBaseStore
	objectDeleter  store.FileObjectDeleter
}

var _ conversation.TrashDomainPort = (*trashPort)(nil)

func (p *trashPort) Supports(resourceType string) bool {
	switch resourceType {
	case "document", "file", "knowledgeBase":
		return true
	default:
		return false
	}
}

func (p *trashPort) TrashResources(
	ctx context.Context,
	resources []conversation.TrashResourceRef,
) error {
	documents := make([]string, 0)
	files := make([]string, 0)
	knowledgeBases := make([]string, 0)
	for _, resource := range resources {
		id := strings.TrimSpace(resource.ResourceID)
		switch resource.ResourceType {
		case "document":
			documents = append(documents, id)
		case "file":
			files = append(files, id)
		case "knowledgeBase":
			knowledgeBases = append(knowledgeBases, id)
		default:
			return conversation.ErrTrashResourceInvalid
		}
	}
	for _, id := range documents {
		if _, err := p.documents.TrashDocumentSubtree(ctx, id); err != nil {
			return mapKnowledgeTrashError(err)
		}
	}
	if len(files) > 0 {
		if err := p.files.TrashFiles(ctx, files); err != nil {
			return mapKnowledgeTrashError(err)
		}
	}
	if len(knowledgeBases) > 0 {
		if err := p.knowledgeBases.TrashKnowledgeBases(ctx, knowledgeBases); err != nil {
			return mapKnowledgeTrashError(err)
		}
	}
	return nil
}

func (p *trashPort) RestoreRoot(ctx context.Context, root conversation.TrashRoot) error {
	id := strings.TrimSpace(root.ResourceID)
	var err error
	switch root.ResourceType {
	case "document":
		err = p.documents.RestoreTrashedDocument(ctx, id)
	case "file":
		err = p.files.RestoreTrashedFile(ctx, id)
	case "knowledgeBase":
		err = p.knowledgeBases.RestoreTrashedKnowledgeBase(ctx, id)
	default:
		return conversation.ErrTrashResourceInvalid
	}
	return mapKnowledgeTrashError(err)
}

func (p *trashPort) PurgeRoot(
	ctx context.Context,
	root conversation.TrashRoot,
	_ []conversation.TrashChild,
) error {
	id := strings.TrimSpace(root.ResourceID)
	var err error
	switch root.ResourceType {
	case "document":
		err = p.documents.PurgeTrashedDocument(ctx, id, store.DocumentDeleteOptions{
			ObjectDeleter: p.objectDeleter,
		})
	case "file":
		err = p.files.PurgeTrashedFile(ctx, id, store.FileHardDeleteOptions{
			ObjectDeleter: p.objectDeleter,
		})
	case "knowledgeBase":
		err = p.knowledgeBases.PurgeTrashedKnowledgeBase(ctx, id)
	default:
		return conversation.ErrTrashResourceInvalid
	}
	return mapKnowledgeTrashError(err)
}

func mapKnowledgeTrashError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrTrashParentTrashed):
		return conversation.ErrTrashParentTrashed
	case errors.Is(err, store.ErrDocumentNotFound),
		errors.Is(err, store.ErrFileNotFound),
		errors.Is(err, store.ErrKnowledgeBaseNotFound),
		errors.Is(err, store.ErrTrashScopeConflict),
		errors.Is(err, store.ErrNotFound):
		return conversation.ErrTrashNotFound
	case errors.Is(err, store.ErrInvalidInput):
		return conversation.ErrTrashResourceInvalid
	case errors.Is(err, store.ErrNilDB):
		return err
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	default:
		var cleanupErr *store.ObjectCleanupError
		if errors.As(err, &cleanupErr) {
			return conversation.ErrTrashPurgeBlocked
		}
		return err
	}
}
