package wiring

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

type documentWriteContextOptions struct {
	snapshotBuilder       core.MarkdownSnapshotBuilder
	afterResponse         app.AfterResponseScheduler
	charLimitChecker      core.DocumentCharLimitChecker
	mentionNotifier       app.DocumentMentionNotifier
	callerAgentVisibility store.CallerAgentVisibility
	objectDeleter         store.FileObjectDeleter
}

// DocumentWriteContextOption customizes NewDocumentWriteContext.
type DocumentWriteContextOption func(*documentWriteContextOptions)

// WithSnapshotBuilder overrides the Markdown -> Lexical snapshot builder.
// A nil builder keeps the default MarkdownSnapshotBuilder.
func WithSnapshotBuilder(builder core.MarkdownSnapshotBuilder) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if builder != nil {
			options.snapshotBuilder = builder
		}
	}
}

// WithAfterResponse overrides the after-response scheduler used for mention
// notifications. A nil scheduler keeps the immediate default.
func WithAfterResponse(scheduler app.AfterResponseScheduler) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if scheduler != nil {
			options.afterResponse = scheduler
		}
	}
}

// WithCharLimitChecker overrides the per-document character limit checker.
// A nil checker keeps the unlimited baseline default.
func WithCharLimitChecker(checker core.DocumentCharLimitChecker) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if checker != nil {
			options.charLimitChecker = checker
		}
	}
}

// WithMentionNotifier injects the optional document-mention notifier. Without
// it mention fan-out stays a no-op (recorded as a known gap).
func WithMentionNotifier(notifier app.DocumentMentionNotifier) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		options.mentionNotifier = notifier
	}
}

// WithCallerAgentVisibility mirrors the public-agent read tightening used by
// the baseline DocumentModel. Empty keeps the standard member visibility.
func WithCallerAgentVisibility(visibility store.CallerAgentVisibility) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		options.callerAgentVisibility = visibility
	}
}

// WithDocumentObjectStorage wires object storage into DocumentDeleter so the
// file rows released by a document delete have their stored objects removed in
// the delete transaction.
func WithDocumentObjectStorage(objectStorage ObjectStorage) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if objectStorage != nil {
			options.objectDeleter = NewFileObjectDeleter(objectStorage)
		}
	}
}

// WithDocumentObjectDeleter injects a store.FileObjectDeleter directly, for
// callers that already own the object deletion adapter.
func WithDocumentObjectDeleter(deleter store.FileObjectDeleter) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if deleter != nil {
			options.objectDeleter = deleter
		}
	}
}

// ImmediateAfterResponse runs scheduled work synchronously, matching the
// baseline fallback when no request-scoped after() host is available.
type ImmediateAfterResponse struct{}

// ScheduleAfterResponse invokes work immediately.
func (ImmediateAfterResponse) ScheduleAfterResponse(work func()) {
	if work != nil {
		work()
	}
}

// NewDocumentWriteContext assembles the production DocumentWriteContext for
// one authenticated request.
//
// All scoped adapters are built from db and actor; the room writer is wrapped
// with the pre-write character limit and missing-document check because the
// underlying direct PostgreSQL RoomWriter deliberately keeps its original
// behavior. SnapshotBuilder, AfterResponse and CharLimitChecker default to the
// baseline defaults (MarkdownSnapshotBuilder, immediate execution, unlimited
// quota); MentionNotifier stays nil unless injected.
func NewDocumentWriteContext(
	db *sql.DB,
	actor app.Actor,
	opts ...DocumentWriteContextOption,
) *app.DocumentWriteContext {
	options := documentWriteContextOptions{
		snapshotBuilder:  NewMarkdownSnapshotBuilder(),
		afterResponse:    ImmediateAfterResponse{},
		charLimitChecker: core.UnlimitedDocumentCharLimitChecker{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	return &app.DocumentWriteContext{
		Actor:                    actor,
		Documents:                NewDocumentLookup(db, actor, options.callerAgentVisibility),
		DocumentWriter:           NewDocumentWriter(db, actor, options.callerAgentVisibility),
		RoomWriter:               newCharLimitRoomWriter(db, actor, options.callerAgentVisibility, options.charLimitChecker),
		DocumentDeleter:          NewDocumentDeleterWithObjectDeleter(db, actor, options.callerAgentVisibility, options.objectDeleter),
		KnowledgeBaseAccess:      NewKnowledgeBaseAccess(db),
		ResourceMeta:             NewResourceMetaReader(db, actor, options.callerAgentVisibility),
		ResourcePermissions:      NewResourcePermissionWriter(db, actor),
		ResourcePermissionRemove: NewResourcePermissionRemover(db, actor),
		WorkspacePermissions:     NewWorkspacePermissionsReader(db, actor),
		DocumentContentAccess:    NewDocumentContentAccessChecker(db),
		MentionNotifier:          options.mentionNotifier,
		AfterResponse:            options.afterResponse,
		SnapshotBuilder:          options.snapshotBuilder,
		CharLimitChecker:         options.charLimitChecker,
	}
}

// charLimitRoomWriter wraps the direct-PG RoomWriter with the update-path
// checks DocumentService.updateDocument performs before touching the row:
// the document must exist in the caller's scope, and a body write must pass
// the per-document character limit. The existing RoomWriter itself is left
// unchanged.
type charLimitRoomWriter struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
	checker               core.DocumentCharLimitChecker
	inner                 app.RoomWriter
}

func newCharLimitRoomWriter(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility store.CallerAgentVisibility,
	checker core.DocumentCharLimitChecker,
) *charLimitRoomWriter {
	return &charLimitRoomWriter{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: callerAgentVisibility,
		checker:               checker,
		inner:                 NewRoomWriter(db, actor, callerAgentVisibility),
	}
}

func (w *charLimitRoomWriter) UpdateDocumentThroughRoom(
	ctx context.Context,
	documentID string,
	params app.UpdateDocumentParams,
	actor app.Actor,
) (app.UpdateDocumentResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return app.UpdateDocumentResult{}, err
	}
	if w == nil || w.db == nil {
		return app.UpdateDocumentResult{}, store.ErrNilDB
	}

	scope := actor
	if scope.UserID == "" && scope.WorkspaceID == "" {
		scope = w.scope
	}

	current, err := newDocumentStore(w.db, scope, w.callerAgentVisibility).
		FindByIDFull(ctx, documentID)
	if err != nil {
		return app.UpdateDocumentResult{}, err
	}
	if current == nil {
		return app.UpdateDocumentResult{}, app.NewNotFoundError("Document not found")
	}

	if params.Content != nil || params.EditorData != nil {
		previousCharCount := core.MeasureDocumentCharCount(current.Content, current.EditorData)
		nextCharCount := core.MeasureDocumentCharCount(params.Content, params.EditorData)
		if err := core.AssertDocumentWriteWithinLimit(
			ctx,
			w.checker,
			core.AssertDocumentWriteWithinLimitParams{
				CharCount:         nextCharCount,
				PreviousCharCount: previousCharCount,
				Source:            params.WriteSource,
				UserID:            scope.UserID,
				WorkspaceID:       workspaceIDPtr(scope.WorkspaceID),
			},
		); err != nil {
			return app.UpdateDocumentResult{}, err
		}
	}

	if err := ctx.Err(); err != nil {
		return app.UpdateDocumentResult{}, err
	}
	if w.inner == nil {
		return app.UpdateDocumentResult{}, app.NewInternalError(app.ErrRoomWriterRequired)
	}
	return w.inner.UpdateDocumentThroughRoom(ctx, documentID, params, actor)
}
