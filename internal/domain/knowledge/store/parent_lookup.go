package store

import (
	"context"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// ErrNilDocumentStore is returned when a DocumentParentLookup is built without
// a DocumentStore.
var ErrNilDocumentStore = errors.New("knowledge/store: nil document store")

var (
	_ core.DocumentLookup   = (*DocumentParentLookup)(nil)
	_ core.FileParentLookup = (*DocumentStore)(nil)
)

// DocumentParentLookup adapts DocumentStore to core.DocumentLookup. The core
// port returns the minimal parent projection and always excludes trashed rows,
// matching the baseline DocumentModel used by the parent guard, while
// DocumentStore.FindByID returns the full DocumentRecord and honours the
// store's IncludeTrashed option.
type DocumentParentLookup struct {
	store *DocumentStore
}

// NewDocumentParentLookup wraps store for core.AssertValidDocumentParent.
func NewDocumentParentLookup(store *DocumentStore) *DocumentParentLookup {
	return &DocumentParentLookup{store: store}
}

// FindByID returns the parent projection in the caller's scope, or nil when
// the row does not exist or is not visible. Trashed rows are always excluded.
func (l *DocumentParentLookup) FindByID(ctx context.Context, id string) (*core.DocumentParentRecord, error) {
	if l == nil || l.store == nil {
		return nil, ErrNilDocumentStore
	}
	rec, err := l.store.findByID(ctx, id, false)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	return &core.DocumentParentRecord{
		ID:              rec.ID,
		FileType:        rec.FileType,
		KnowledgeBaseID: rec.KnowledgeBaseID,
	}, nil
}

// IsAncestorOf delegates to the underlying store's parent walk.
func (l *DocumentParentLookup) IsAncestorOf(
	ctx context.Context,
	ancestorID string,
	nodeID string,
) (bool, error) {
	if l == nil || l.store == nil {
		return false, ErrNilDocumentStore
	}
	return l.store.IsAncestorOf(ctx, ancestorID, nodeID)
}
