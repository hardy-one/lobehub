package wiring

import (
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
	editLockChecker       app.DocumentEditLockChecker
	workRegistrar         app.DocumentWorkRegistrar
	resourceEvents        app.ResourceEventPublisher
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

// WithEditLockChecker injects the collaborative document edit-lock guard.
// A nil checker keeps the default Redis-backed checker.
func WithEditLockChecker(checker app.DocumentEditLockChecker) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if checker != nil {
			options.editLockChecker = checker
		}
	}
}

// WithDocumentWorkRegistrar injects the document Work registrar. A nil
// registrar keeps the default real-PG registrar.
func WithDocumentWorkRegistrar(
	registrar app.DocumentWorkRegistrar,
) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if registrar != nil {
			options.workRegistrar = registrar
		}
	}
}

// WithResourceEventPublisher injects the best-effort resource-event publisher.
// A nil publisher keeps the default no-op publisher.
func WithResourceEventPublisher(
	publisher app.ResourceEventPublisher,
) DocumentWriteContextOption {
	return func(options *documentWriteContextOptions) {
		if publisher != nil {
			options.resourceEvents = publisher
		}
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
// All scoped adapters are built from db and actor. RoomWriter performs the
// update-path visibility, write-limit, history, mention-diff, edit-lock, file
// sync and outbox work inside one PostgreSQL transaction. SnapshotBuilder,
// AfterResponse, CharLimitChecker and edit lock default to the baseline
// defaults; MentionNotifier stays nil unless injected; WorkRegistrar and
// ResourceEvents default to the real-PG registrar and a no-op publisher.
func NewDocumentWriteContext(
	db *sql.DB,
	actor app.Actor,
	opts ...DocumentWriteContextOption,
) *app.DocumentWriteContext {
	options := documentWriteContextOptions{
		snapshotBuilder:  NewMarkdownSnapshotBuilder(),
		afterResponse:    ImmediateAfterResponse{},
		charLimitChecker: core.UnlimitedDocumentCharLimitChecker{},
		editLockChecker:  defaultDocumentEditLock(),
		workRegistrar:    NewDocumentWorkRegistrar(db),
		resourceEvents:   NoopResourceEventPublisher{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	return &app.DocumentWriteContext{
		Actor:           actor,
		Documents:       NewDocumentLookup(db, actor, options.callerAgentVisibility),
		DocumentWriter:  NewDocumentWriter(db, actor, options.callerAgentVisibility),
		DocumentDeleter: NewDocumentDeleterWithObjectDeleter(db, actor, options.callerAgentVisibility, options.objectDeleter),
		RoomWriter: NewRoomWriterWithOptions(
			db,
			actor,
			WithRoomWriterCallerAgentVisibility(options.callerAgentVisibility),
			WithRoomWriterEditLockChecker(options.editLockChecker),
			WithRoomWriterCharLimitChecker(options.charLimitChecker),
		),
		KnowledgeBaseAccess:      NewKnowledgeBaseAccess(db),
		ResourceMeta:             NewResourceMetaReader(db, actor, options.callerAgentVisibility),
		ResourcePermissions:      NewResourcePermissionWriter(db, actor),
		ResourcePermissionRemove: NewResourcePermissionRemover(db, actor),
		WorkspacePermissions:     NewWorkspacePermissionsReader(db, actor),
		DocumentContentAccess:    NewDocumentContentAccessChecker(db),
		MentionNotifier:          options.mentionNotifier,
		WorkRegistrar:            options.workRegistrar,
		ResourceEvents:           options.resourceEvents,
		AfterResponse:            options.afterResponse,
		SnapshotBuilder:          options.snapshotBuilder,
		CharLimitChecker:         options.charLimitChecker,
	}
}
