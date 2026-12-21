package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// ErrDocumentVersionConflict reports that the row's updated_at no longer
// matches the caller's expectedUpdatedAt predicate inside the update
// transaction.
var ErrDocumentVersionConflict = errors.New("knowledge/store: document version conflict")

// DocumentHistoryAppend describes the history version appended by an atomic
// document update. SavedAt is the committed documents.updated_at.
type DocumentHistoryAppend struct {
	EditorData          any
	SaveSource          DocumentHistorySaveSource
	BreakAutosaveWindow bool
	EditorIDs           []string
	OperationID         *string
	AgentID             *string
}

// DocumentBackingFileSync mirrors DocumentService.updateDocument's post-write
// fileModel.update(currentDocument.fileId, { name, parentId }).
type DocumentBackingFileSync struct {
	FileID   string
	Name     *string
	ParentID Optional[*string]
}

// DocumentUpdatePlan is the fully resolved effect of one document update.
type DocumentUpdatePlan struct {
	Patch            DocumentUpdate
	AdvanceUpdatedAt bool
	History          *DocumentHistoryAppend
	FileSync         *DocumentBackingFileSync
}

// DocumentAtomicUpdateResult reports the committed version and side effects.
type DocumentAtomicUpdateResult struct {
	UpdatedAt time.Time
	Changed   bool
	HistoryID string
	SavedAt   *time.Time
}

// UpdateDocumentAtomic mirrors DocumentService.updateDocument's transaction:
// it locks the visible document row FOR UPDATE, verifies expectedUpdatedAt
// against the locked row, lets prepare build the update from the locked
// snapshot, then applies the document patch, history append, backing-file sync
// and FTS outbox enqueue in one transaction.
func (s *DocumentStore) UpdateDocumentAtomic(
	ctx context.Context,
	id string,
	expectedUpdatedAt *time.Time,
	prepare func(current *DocumentRecord) (DocumentUpdatePlan, error),
) (DocumentAtomicUpdateResult, error) {
	if s == nil || s.db == nil {
		return DocumentAtomicUpdateResult{}, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return DocumentAtomicUpdateResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return DocumentAtomicUpdateResult{}, err
	}
	if prepare == nil {
		return DocumentAtomicUpdateResult{}, fmt.Errorf("%w: update plan is required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DocumentAtomicUpdateResult{}, mapWriteError("begin atomic document update", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scopeAndAccessPredicate(2)
	trashPlaceholder := len(scopeArgs) + 2
	lockQuery := fmt.Sprintf(
		`SELECT %s
		 FROM documents
		 WHERE id = $1
			AND (%s)
			AND ($%d::boolean OR is_deleted IS NOT TRUE)
		 FOR UPDATE`,
		documentFullColumns, scopeSQL, trashPlaceholder,
	)
	lockArgs := make([]any, 0, len(scopeArgs)+2)
	lockArgs = append(lockArgs, id)
	lockArgs = append(lockArgs, scopeArgs...)
	lockArgs = append(lockArgs, false)

	current, err := scanDocumentFull(tx.QueryRowContext(ctx, lockQuery, lockArgs...))
	if err != nil {
		return DocumentAtomicUpdateResult{}, mapWriteError("lock document for update", ctx, err)
	}
	if current == nil {
		return DocumentAtomicUpdateResult{}, fmt.Errorf(
			"knowledge/store: update document %s: %w", id, ErrDocumentNotFound,
		)
	}
	if expectedUpdatedAt != nil && current.UpdatedAt.UnixMilli() != expectedUpdatedAt.UnixMilli() {
		return DocumentAtomicUpdateResult{}, fmt.Errorf(
			"knowledge/store: update document %s: %w", id, ErrDocumentVersionConflict,
		)
	}

	plan, err := prepare(current)
	if err != nil {
		return DocumentAtomicUpdateResult{}, err
	}
	sets, args, err := s.documentUpdateSets(plan.Patch, []any{id})
	if err != nil {
		return DocumentAtomicUpdateResult{}, err
	}

	changed := len(sets) > 0 || plan.AdvanceUpdatedAt || plan.History != nil
	updatedAt := current.UpdatedAt
	if changed {
		sets = append(sets, "updated_at = "+nextDocumentUpdatedAtExpr)
		updateScopeSQL, updateScopeArgs := s.scopeAndAccessPredicate(len(args) + 1)
		args = append(args, updateScopeArgs...)
		query := fmt.Sprintf(
			`UPDATE documents SET %s
			 WHERE id = $1 AND (%s) AND is_deleted IS NOT TRUE
			 RETURNING updated_at`,
			strings.Join(sets, ", "), updateScopeSQL,
		)
		err := tx.QueryRowContext(ctx, query, args...).Scan(&updatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return DocumentAtomicUpdateResult{}, fmt.Errorf(
				"knowledge/store: update document %s: %w", id, ErrDocumentNotFound,
			)
		}
		if err != nil {
			return DocumentAtomicUpdateResult{}, mapWriteError("update document", ctx, err)
		}
		if err := enqueueDocumentFtsOutboxTx(
			ctx, tx, []string{id}, queue.OutboxPriorityDefault,
		); err != nil {
			return DocumentAtomicUpdateResult{}, err
		}
	}

	var (
		historyID string
		savedAt   *time.Time
	)
	if plan.History != nil {
		saveSource := plan.History.SaveSource
		if saveSource == "" {
			saveSource = DocumentHistorySaveSourceAutosave
		}
		historyStore := &DocumentHistoryStore{scope: s.scope, now: time.Now}
		history, err := historyStore.createHistoryWith(ctx, tx, CreateDocumentHistoryInput{
			DocumentHistoryAttribution: DocumentHistoryAttribution{
				AgentID:     plan.History.AgentID,
				EditorIDs:   plan.History.EditorIDs,
				OperationID: plan.History.OperationID,
			},
			DocumentID:          id,
			EditorData:          plan.History.EditorData,
			SaveSource:          saveSource,
			SavedAt:             updatedAt,
			BreakAutosaveWindow: plan.History.BreakAutosaveWindow,
		}, false)
		if err != nil {
			return DocumentAtomicUpdateResult{}, fmt.Errorf(
				"knowledge/store: update document %s: append history: %w", id, err,
			)
		}
		historyID = history.ID
		saved := updatedAt
		savedAt = &saved
	}

	if plan.FileSync != nil && plan.FileSync.FileID != "" {
		if err := s.syncDocumentBackingFileTx(ctx, tx, *plan.FileSync); err != nil {
			return DocumentAtomicUpdateResult{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return DocumentAtomicUpdateResult{}, mapWriteError("commit atomic document update", ctx, err)
	}
	return DocumentAtomicUpdateResult{
		UpdatedAt: updatedAt,
		Changed:   changed,
		HistoryID: historyID,
		SavedAt:   savedAt,
	}, nil
}

// syncDocumentBackingFileTx mirrors FileModel.update(fileId, { name, parentId })
// inside the document update transaction. Missing or out-of-scope file rows
// are a no-op, matching the baseline update's unchecked affected-row count.
func (s *DocumentStore) syncDocumentBackingFileTx(
	ctx context.Context,
	tx *sql.Tx,
	sync DocumentBackingFileSync,
) error {
	sets := make([]string, 0, 3)
	args := []any{sync.FileID}
	if sync.Name != nil {
		args = append(args, *sync.Name)
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	if sync.ParentID.Set {
		args = append(args, nullableString(sync.ParentID.Value))
		sets = append(sets, fmt.Sprintf("parent_id = $%d", len(args)))
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = now()")

	fileScope := documentFileDeleteScope(s.scope)
	scopeSQL, scopeArgs := fileScope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE files SET %s
		 WHERE id = $1 AND (%s) AND is_deleted IS NOT TRUE`,
		strings.Join(sets, ", "), scopeSQL,
	)
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return mapWriteError("sync document backing file", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapWriteError("sync document backing file", ctx, err)
	}
	if affected > 0 {
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, FileFtsOutboxEntity, []string{sync.FileID}, queue.OutboxPriorityDefault,
		); err != nil {
			return err
		}
	}
	return nil
}
