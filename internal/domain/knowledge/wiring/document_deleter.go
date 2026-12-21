package wiring

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.DocumentDeleter = (*DocumentDeleter)(nil)

// DocumentDeleter adapts the scoped DocumentStore subtree delete to
// app.DocumentDeleter, including the baseline file-row/object cascade.
//
// Like the other wiring adapters it is immutable after construction and safe
// for concurrent use. Build one per authenticated request.
type DocumentDeleter struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
	objectDeleter         store.FileObjectDeleter
}

// NewDocumentDeleter builds a document deleter for actor's request scope.
func NewDocumentDeleter(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility ...store.CallerAgentVisibility,
) *DocumentDeleter {
	return NewDocumentDeleterWithObjectDeleter(
		db, actor, firstCallerAgentVisibility(callerAgentVisibility), nil,
	)
}

// NewDocumentDeleterWithObjectDeleter builds a document deleter that removes
// released file objects through objectDeleter inside the delete transaction.
func NewDocumentDeleterWithObjectDeleter(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility store.CallerAgentVisibility,
	objectDeleter store.FileObjectDeleter,
) *DocumentDeleter {
	return &DocumentDeleter{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: callerAgentVisibility,
		objectDeleter:         objectDeleter,
	}
}

// DeleteDocument hard-deletes the visible document, its visible folder
// descendants, the backing file rows and their released stored objects in the
// caller's scope.
func (d *DocumentDeleter) DeleteDocument(ctx context.Context, id string) (int64, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if d == nil || d.db == nil {
		return 0, store.ErrNilDB
	}
	opts := store.DocumentDeleteOptions{}
	if d.objectDeleter != nil {
		opts.ObjectDeleter = d.objectDeleter
	}
	return newDocumentStore(d.db, d.scope, d.callerAgentVisibility).
		DeleteSubtree(ctx, id, opts)
}
