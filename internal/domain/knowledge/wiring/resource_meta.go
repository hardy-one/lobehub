package wiring

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.ResourceMetaReader = (*ResourceMetaReader)(nil)

// ResourceMetaReader reads the creator, visibility and workspace of a
// document through the request-scoped DocumentStore.
//
// The adapter is immutable after construction and safe for concurrent use.
type ResourceMetaReader struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
}

// NewResourceMetaReader builds a resource-meta reader for actor's request
// scope. Only document resources are supported by this adapter.
func NewResourceMetaReader(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility ...store.CallerAgentVisibility,
) *ResourceMetaReader {
	return &ResourceMetaReader{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: firstCallerAgentVisibility(callerAgentVisibility),
	}
}

// GetResourceMeta returns the document's creator, visibility and workspace,
// or (nil, nil) when the row is missing, soft-deleted or outside the caller's
// read scope. Other resource types are not implemented and return (nil, nil).
func (r *ResourceMetaReader) GetResourceMeta(
	ctx context.Context,
	resourceType app.ResourceType,
	resourceID string,
) (*app.ResourceMeta, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil || r.db == nil {
		return nil, store.ErrNilDB
	}
	if resourceType != app.ResourceTypeDocument || resourceID == "" {
		return nil, nil
	}

	rec, err := newDocumentStore(r.db, r.scope, r.callerAgentVisibility).
		FindByID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	return &app.ResourceMeta{
		UserID:      rec.UserID,
		Visibility:  rec.Visibility,
		WorkspaceID: rec.WorkspaceID,
	}, nil
}
