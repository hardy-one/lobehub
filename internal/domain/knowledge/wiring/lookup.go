package wiring

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.DocumentLookup = (*DocumentLookup)(nil)

// DocumentLookup adapts a request-scoped store.DocumentStore to
// app.DocumentLookup.
//
// The adapter is immutable after construction and safe for concurrent use.
// Build one per authenticated request so the caller and workspace scope are
// never shared across requests.
type DocumentLookup struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
}

// NewDocumentLookup builds a document lookup for actor's request scope.
//
// An optional callerAgentVisibility mirrors the public-agent read tightening
// used by the baseline DocumentModel. Only the first value is used.
func NewDocumentLookup(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility ...store.CallerAgentVisibility,
) *DocumentLookup {
	return &DocumentLookup{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: firstCallerAgentVisibility(callerAgentVisibility),
	}
}

// FindByID returns the visible document in the caller's scope, or nil when
// no row matches. SQL NULL relationship columns map to empty strings and
// soft-deleted rows are excluded.
func (l *DocumentLookup) FindByID(
	ctx context.Context,
	id string,
) (*app.DocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l == nil || l.db == nil {
		return nil, store.ErrNilDB
	}
	if id == "" {
		return nil, nil
	}

	rec, err := newDocumentStore(l.db, l.scope, l.callerAgentVisibility).FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return mapDocumentRecord(rec), nil
}

// FindBySlug returns the visible document with slug in the caller's scope, or
// nil when no row matches. The full record projection is mapped, including
// content and editorData.
func (l *DocumentLookup) FindBySlug(
	ctx context.Context,
	slug string,
) (*app.DocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l == nil || l.db == nil {
		return nil, store.ErrNilDB
	}
	if slug == "" {
		return nil, nil
	}

	rec, err := newDocumentStore(l.db, l.scope, l.callerAgentVisibility).FindBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	return mapDocumentRecord(rec), nil
}

// FindByIDs returns the visible documents for ids in the caller's scope.
// Missing, soft-deleted, out-of-scope or ordinary agent-share documents are
// omitted; the underlying store preserves the deduplicated input order.
func (l *DocumentLookup) FindByIDs(
	ctx context.Context,
	ids []string,
) ([]*app.DocumentRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l == nil || l.db == nil {
		return nil, store.ErrNilDB
	}
	if len(ids) == 0 {
		return []*app.DocumentRecord{}, nil
	}

	records, err := newDocumentStore(l.db, l.scope, l.callerAgentVisibility).FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	mapped := make([]*app.DocumentRecord, 0, len(records))
	for _, record := range records {
		if converted := mapDocumentRecord(record); converted != nil {
			mapped = append(mapped, converted)
		}
	}
	return mapped, nil
}

// IsAncestorOf reports whether ancestorID sits on nodeID's parent chain,
// including nodeID itself. The underlying store walk is the same depth-capped
// recursive CTE as the baseline DocumentModel.isAncestorOf.
func (l *DocumentLookup) IsAncestorOf(
	ctx context.Context,
	ancestorID string,
	nodeID string,
) (bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if l == nil || l.db == nil {
		return false, store.ErrNilDB
	}
	if ancestorID == "" || nodeID == "" {
		return false, nil
	}

	return newDocumentStore(l.db, l.scope, l.callerAgentVisibility).
		IsAncestorOf(ctx, ancestorID, nodeID)
}

func mapDocumentRecord(rec *store.DocumentRecord) *app.DocumentRecord {
	if rec == nil {
		return nil
	}
	return &app.DocumentRecord{
		ID:              rec.ID,
		ParentID:        rec.ParentID,
		FileID:          rec.FileID,
		KnowledgeBaseID: rec.KnowledgeBaseID,
		FileType:        rec.FileType,
		Title:           rec.Title,
		Visibility:      rec.Visibility,
		Content:         rec.Content,
		EditorData:      rec.EditorData,
	}
}
