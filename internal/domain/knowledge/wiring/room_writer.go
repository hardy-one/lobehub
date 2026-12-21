package wiring

import (
	"context"
	"database/sql"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.RoomWriter = (*RoomWriter)(nil)

type roomWriterOptions struct {
	callerAgentVisibility store.CallerAgentVisibility
	editLockChecker       app.DocumentEditLockChecker
	charLimitChecker      core.DocumentCharLimitChecker
}

// RoomWriterOption customizes NewRoomWriterWithOptions.
type RoomWriterOption func(*roomWriterOptions)

// WithRoomWriterCallerAgentVisibility tightens the scoped document read for
// workspace-shared agents, mirroring buildWorkspaceWhere.
func WithRoomWriterCallerAgentVisibility(
	visibility store.CallerAgentVisibility,
) RoomWriterOption {
	return func(options *roomWriterOptions) {
		options.callerAgentVisibility = visibility
	}
}

// WithRoomWriterEditLockChecker injects the collaborative edit-lock guard.
func WithRoomWriterEditLockChecker(
	checker app.DocumentEditLockChecker,
) RoomWriterOption {
	return func(options *roomWriterOptions) {
		if checker != nil {
			options.editLockChecker = checker
		}
	}
}

// WithRoomWriterCharLimitChecker injects the per-document character limit
// checker used by the update path.
func WithRoomWriterCharLimitChecker(
	checker core.DocumentCharLimitChecker,
) RoomWriterOption {
	return func(options *roomWriterOptions) {
		if checker != nil {
			options.charLimitChecker = checker
		}
	}
}

// RoomWriter is the direct-PostgreSQL document update adapter for
// app.RoomWriter.
//
// It mirrors DocumentService.updateDocument's transactional behavior for a
// document that has no live collaboration room:
//   - locks the visible row FOR UPDATE and enforces expectedUpdatedAt against
//     the locked version;
//   - drops/clears editorData for HTML documents;
//   - appends/coalesces document_histories with autosave window, save_source
//     and attribution semantics;
//   - computes accepted-view mention diffs for notification fan-out;
//   - enforces the collaborative edit-lock guard and per-document write limit;
//   - syncs title/parentId onto the backing files row;
//   - writes document/file FTS outbox rows in the same transaction.
//
// Live collaboration room projection/retry (origin="room-projection") stays a
// documented gap: there is no room writer in the native backend yet.
//
// The adapter is immutable after construction and safe for concurrent use.
type RoomWriter struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
	editLockChecker       app.DocumentEditLockChecker
	charLimitChecker      core.DocumentCharLimitChecker
}

// NewRoomWriter builds a RoomWriter for actor's scope. The actor passed to
// UpdateDocumentThroughRoom takes precedence when non-zero; the constructor
// actor is the fallback request scope.
func NewRoomWriter(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility ...store.CallerAgentVisibility,
) *RoomWriter {
	return NewRoomWriterWithOptions(
		db,
		actor,
		WithRoomWriterCallerAgentVisibility(firstCallerAgentVisibility(callerAgentVisibility)),
	)
}

// NewRoomWriterWithOptions builds a RoomWriter with explicit dependencies.
func NewRoomWriterWithOptions(
	db *sql.DB,
	actor app.Actor,
	options ...RoomWriterOption,
) *RoomWriter {
	opts := roomWriterOptions{
		editLockChecker:  defaultDocumentEditLock(),
		charLimitChecker: core.UnlimitedDocumentCharLimitChecker{},
	}
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	if opts.editLockChecker == nil {
		opts.editLockChecker = AllowAllDocumentEditLock{}
	}
	if opts.charLimitChecker == nil {
		opts.charLimitChecker = core.UnlimitedDocumentCharLimitChecker{}
	}
	return &RoomWriter{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: opts.callerAgentVisibility,
		editLockChecker:       opts.editLockChecker,
		charLimitChecker:      opts.charLimitChecker,
	}
}

// UpdateDocumentThroughRoom applies one document update and its transactional
// side effects (history, file sync, FTS outbox).
//
// HistoryAppended is true only when the accepted editorData changed; SavedAt
// mirrors the committed updated_at only in that case, matching the baseline
// `savedAt = historyAppended ? updatedAt : undefined`. AddedMentionUserIDs is
// the accepted-view mention diff of that same save.
func (w *RoomWriter) UpdateDocumentThroughRoom(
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
	documentStore := newDocumentStore(w.db, scope, w.callerAgentVisibility)

	var addedMentions []string
	outcome, err := documentStore.UpdateDocumentAtomic(
		ctx,
		documentID,
		params.ExpectedUpdatedAt,
		func(current *store.DocumentRecord) (store.DocumentUpdatePlan, error) {
			plan, mentions, planErr := w.buildUpdatePlan(ctx, scope, current, params)
			if planErr != nil {
				return store.DocumentUpdatePlan{}, planErr
			}
			addedMentions = mentions
			return plan, nil
		},
	)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrDocumentNotFound):
			return app.UpdateDocumentResult{}, app.NewNotFoundError("Document not found")
		case errors.Is(err, store.ErrDocumentVersionConflict):
			return app.UpdateDocumentResult{}, app.NewConflictError(
				"Document has been updated by another session",
			)
		default:
			return app.UpdateDocumentResult{}, err
		}
	}

	result := app.UpdateDocumentResult{
		ID:              documentID,
		SavedAt:         outcome.SavedAt,
		UpdatedAt:       outcome.UpdatedAt,
		HistoryAppended: outcome.HistoryID != "",
		HistoryID:       outcome.HistoryID,
		Changed:         outcome.Changed,
	}
	if outcome.HistoryID != "" && len(addedMentions) > 0 {
		result.AddedMentionUserIDs = addedMentions
	}
	return result, nil
}

func (w *RoomWriter) buildUpdatePlan(
	ctx context.Context,
	scope app.Actor,
	current *store.DocumentRecord,
	params app.UpdateDocumentParams,
) (store.DocumentUpdatePlan, []string, error) {
	isHTML := effectiveDocumentFileType(current, params.FileType) == core.HTMLDocumentFileType
	var editorDataParam any
	if !isHTML {
		editorDataParam = params.EditorData
	}

	currentAccepted := core.NormalizeEditorDataDiffNodes(current.EditorData)
	historyAppended := false
	var (
		addedMentions []string
		nextAccepted  map[string]any
	)
	if editorDataParam != nil {
		nextAccepted = core.NormalizeEditorDataDiffNodes(editorDataParam)
		historyAppended = !core.EditorDataEqual(currentAccepted, nextAccepted)
		if historyAppended {
			addedMentions = core.DiffAddedMentionUserIDs(currentAccepted, nextAccepted)
		}
	}

	htmlTypeChanged := isHTML != (current.FileType == core.HTMLDocumentFileType)
	contentChanged := historyAppended ||
		htmlTypeChanged ||
		(params.Content != nil && !stringPointersEqual(params.Content, current.Content))
	collaborative := scope.WorkspaceID != "" &&
		current.WorkspaceID != "" &&
		current.Visibility != "private"
	if contentChanged && params.Origin != "room-projection" && collaborative {
		checker := w.editLockChecker
		if checker == nil {
			checker = AllowAllDocumentEditLock{}
		}
		canWrite, err := checker.CanWriteDocument(ctx, scope, current.ID, params.LockOwnerID)
		if err != nil {
			return store.DocumentUpdatePlan{}, nil, err
		}
		if !canWrite {
			return store.DocumentUpdatePlan{}, nil, app.NewConflictError(
				"Document is being edited by another user",
			)
		}
	}

	if params.Content != nil || editorDataParam != nil {
		nextCount := core.MeasureDocumentCharCount(params.Content, editorDataParam)
		previousCount := core.MeasureDocumentCharCount(current.Content, current.EditorData)
		if err := core.AssertDocumentWriteWithinLimit(
			ctx,
			w.charLimitChecker,
			core.AssertDocumentWriteWithinLimitParams{
				CharCount:         nextCount,
				PreviousCharCount: previousCount,
				Source:            params.WriteSource,
				UserID:            scope.UserID,
				WorkspaceID:       workspaceIDPtr(scope.WorkspaceID),
			},
		); err != nil {
			return store.DocumentUpdatePlan{}, nil, err
		}
	}

	plan := store.DocumentUpdatePlan{
		Patch:            buildDocumentUpdatePatch(current, params, isHTML, editorDataParam),
		AdvanceUpdatedAt: historyAppended,
	}
	if historyAppended {
		saveSource := store.DocumentHistorySaveSource(params.SaveSource)
		if saveSource == "" {
			saveSource = store.DocumentHistorySaveSourceAutosave
		}
		history := &store.DocumentHistoryAppend{
			EditorData:          currentAccepted,
			SaveSource:          saveSource,
			BreakAutosaveWindow: params.BreakAutosaveWindow != nil && *params.BreakAutosaveWindow,
		}
		if params.History != nil {
			history.EditorIDs = append([]string(nil), params.History.EditorIDs...)
			if params.History.OperationID != "" {
				history.OperationID = stringPtr(params.History.OperationID)
			}
			if params.History.AgentID != "" {
				history.AgentID = stringPtr(params.History.AgentID)
			}
		}
		plan.History = history
	}
	if (params.Title != nil || params.ParentID.Set) && current.FileID != "" {
		fileSync := &store.DocumentBackingFileSync{FileID: current.FileID}
		if params.Title != nil {
			fileSync.Name = copyStringPtr(params.Title)
		}
		if params.ParentID.Set {
			fileSync.ParentID = copyOptionalString(params.ParentID)
		}
		plan.FileSync = fileSync
	}
	return plan, addedMentions, nil
}

func buildDocumentUpdatePatch(
	current *store.DocumentRecord,
	params app.UpdateDocumentParams,
	isHTML bool,
	editorDataParam any,
) store.DocumentUpdate {
	var patch store.DocumentUpdate

	if params.Content != nil {
		charCount, lineCount := documentContentCounts(params.Content)
		patch.Content = store.SetOptional(copyStringPtr(params.Content))
		patch.TotalCharCount = store.SetOptional(charCount)
		patch.TotalLineCount = store.SetOptional(lineCount)
	}
	if params.FileType != nil {
		patch.FileType = store.SetOptional(*params.FileType)
	}
	if params.Title != nil {
		patch.Title = store.SetOptional(stringPtr(*params.Title))
		patch.Filename = store.SetOptional(stringPtr(*params.Title))
	}
	if params.Metadata != nil {
		patch.Metadata = store.SetOptional(params.Metadata)
	}
	if params.ParentID.Set {
		if params.ParentID.Value == nil {
			patch.ParentID = store.ClearOptional[*string]()
		} else {
			patch.ParentID = store.SetOptional(copyStringPtr(params.ParentID.Value))
		}
	}
	if isHTML {
		if current.EditorData != nil {
			patch.EditorData = store.ClearOptionalAny()
		}
	} else if editorDataParam != nil {
		patch.EditorData = store.SetOptionalAny(editorDataParam)
	}
	return patch
}

func effectiveDocumentFileType(current *store.DocumentRecord, fileType *string) string {
	if fileType != nil {
		return *fileType
	}
	return current.FileType
}

func stringPointersEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func copyOptionalString(value app.OptionalString) store.Optional[*string] {
	if !value.Set {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	return store.SetOptional(copyStringPtr(value.Value))
}
