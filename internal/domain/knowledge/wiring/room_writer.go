package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.RoomWriter = (*RoomWriter)(nil)

// RoomWriter is a direct PostgreSQL document update adapter for
// app.RoomWriter.
//
// Despite the interface name, this implementation does not open or project a
// collaborative room. It updates the documents row through
// store.DocumentStore.Update and returns HistoryAppended=false with no
// AddedMentionUserIDs. Edit locks, document history, mention diffing, file-row
// synchronization, resource events and live-room behavior are intentionally
// not implemented.
//
// The adapter is immutable after construction and safe for concurrent use.
type RoomWriter struct {
	db                    *sql.DB
	scope                 app.Actor
	callerAgentVisibility store.CallerAgentVisibility
}

// NewRoomWriter builds a direct-PG room-writer adapter. The actor passed to
// UpdateDocumentThroughRoom takes precedence when non-zero; the constructor
// actor is the fallback request scope.
func NewRoomWriter(
	db *sql.DB,
	actor app.Actor,
	callerAgentVisibility ...store.CallerAgentVisibility,
) *RoomWriter {
	return &RoomWriter{
		db:                    db,
		scope:                 actor,
		callerAgentVisibility: firstCallerAgentVisibility(callerAgentVisibility),
	}
}

// UpdateDocumentThroughRoom applies content, editorData, title, fileType,
// parentId and metadata updates directly to the scoped documents row.
//
// UpdatedAt is the committed database timestamp and SavedAt mirrors it. The
// result always reports HistoryAppended=false and an empty mention set.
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

	current, err := documentStore.FindByID(ctx, documentID)
	if err != nil {
		return app.UpdateDocumentResult{}, err
	}
	if current == nil {
		return app.UpdateDocumentResult{}, fmt.Errorf(
			"knowledge/wiring: document not found: %s",
			documentID,
		)
	}

	if params.ExpectedUpdatedAt != nil &&
		!updatedAtMatches(current.UpdatedAt, *params.ExpectedUpdatedAt) {
		return app.UpdateDocumentResult{}, app.NewConflictError(
			"Document has been updated by another session",
		)
	}

	patch, hasPatch := buildDocumentUpdatePatch(current, params)
	if !hasPatch {
		savedAt := current.UpdatedAt
		return app.UpdateDocumentResult{
			ID:              documentID,
			SavedAt:         &savedAt,
			UpdatedAt:       current.UpdatedAt,
			HistoryAppended: false,
		}, nil
	}

	if err := ctx.Err(); err != nil {
		return app.UpdateDocumentResult{}, err
	}

	updatedAt, err := documentStore.Update(ctx, documentID, patch)
	if err != nil {
		return app.UpdateDocumentResult{}, err
	}
	if updatedAt == nil {
		return app.UpdateDocumentResult{}, fmt.Errorf(
			"knowledge/wiring: document not found during update: %s",
			documentID,
		)
	}

	savedAt := *updatedAt
	return app.UpdateDocumentResult{
		ID:              documentID,
		SavedAt:         &savedAt,
		UpdatedAt:       *updatedAt,
		HistoryAppended: false,
	}, nil
}

func buildDocumentUpdatePatch(
	current *store.DocumentRecord,
	params app.UpdateDocumentParams,
) (store.DocumentUpdate, bool) {
	var patch store.DocumentUpdate
	hasPatch := false

	if params.Content != nil {
		charCount, lineCount := documentContentCounts(params.Content)
		patch.Content = store.SetOptional(copyStringPtr(params.Content))
		patch.TotalCharCount = store.SetOptional(charCount)
		patch.TotalLineCount = store.SetOptional(lineCount)
		hasPatch = true
	}

	if params.FileType != nil {
		patch.FileType = store.SetOptional(*params.FileType)
		hasPatch = true
	}

	if params.Title != nil {
		patch.Title = store.SetOptional(stringPtr(*params.Title))
		patch.Filename = store.SetOptional(stringPtr(*params.Title))
		hasPatch = true
	}

	if params.Metadata != nil {
		patch.Metadata = store.SetOptional(params.Metadata)
		hasPatch = true
	}

	if params.ParentID.Set {
		if params.ParentID.Value == nil {
			patch.ParentID = store.ClearOptional[*string]()
		} else {
			patch.ParentID = store.SetOptional(copyStringPtr(params.ParentID.Value))
		}
		hasPatch = true
	}

	effectiveFileType := current.FileType
	if params.FileType != nil {
		effectiveFileType = *params.FileType
	}
	if effectiveFileType == core.HTMLDocumentFileType {
		if hasPatch || params.EditorData != nil {
			patch.EditorData = store.ClearOptionalAny()
			hasPatch = true
		}
	} else if params.EditorData != nil {
		patch.EditorData = store.SetOptionalAny(params.EditorData)
		hasPatch = true
	}

	return patch, hasPatch
}

func updatedAtMatches(current, expected time.Time) bool {
	return current.UnixMilli() == expected.UnixMilli()
}
