package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// KnowledgeBaseDeleteOptions controls baseline-compatible
// KnowledgeBaseModel.deleteWithFiles / deleteAllWithFiles deletion.
//
// Delete / DeleteAll find the caller-scoped files linked exclusively to the
// target knowledge bases, hard-delete those file rows (with the same chunk /
// mirror-document / async-task / global-files cascade as FileService), and
// remove the knowledge base rows in one transaction. ObjectDeleter removes
// the released stored objects before commit; any deleter failure rolls the
// whole transaction back and returns *ObjectCleanupError so a retry can
// complete the deletion without orphaning objects.
type KnowledgeBaseDeleteOptions struct {
	// RestrictToCreator limits file deletion to rows created by the caller,
	// matching the baseline deleteWithFiles(restrictToCreator) option.
	RestrictToCreator bool
	// RemoveGlobalFile controls whether unreferenced global_files rows (and
	// therefore their objects) are released. nil defaults to true.
	RemoveGlobalFile *bool
	// ObjectDeleter removes stored objects for released file rows.
	ObjectDeleter FileObjectDeleter
	// IncludeTrashed is used by recycle-bin purge callers to include trashed
	// knowledge base and file rows. Ordinary Delete / DeleteAll keep it false.
	IncludeTrashed bool
}

// Delete hard-deletes the knowledge base when it is inside the caller's
// ownership scope and returns the number of affected rows. Exclusive linked
// files and their stored objects are removed in the same transaction,
// matching KnowledgeBaseModel.deleteWithFiles; foreign-key cascades
// (knowledge_base_files delete, documents.knowledge_base_id set to NULL) are
// left to PostgreSQL.
func (s *KnowledgeBaseStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	return s.deleteKnowledgeBases(ctx, &id, s.deleteOptions)
}

// DeleteAll hard-deletes every live knowledge base in the caller's ownership
// scope and returns the number of affected rows. Exclusive linked files and
// their stored objects are removed in the same transaction, matching
// KnowledgeBaseModel.deleteAllWithFiles. Trashed rows and rows outside scope
// are left untouched, mirroring KnowledgeBaseModel.deleteAll.
func (s *KnowledgeBaseStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	return s.deleteKnowledgeBases(ctx, nil, s.deleteOptions)
}

// Purge is the recycle-bin purge counterpart of Delete: it also deletes a
// soft-deleted knowledge base in the caller's scope and its exclusive linked
// files (including soft-deleted files), removing their stored objects.
func (s *KnowledgeBaseStore) Purge(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	opts := s.deleteOptions
	opts.IncludeTrashed = true
	return s.deleteKnowledgeBases(ctx, &id, opts)
}

func (s *KnowledgeBaseStore) deleteKnowledgeBases(
	ctx context.Context,
	onlyID *string,
	opts KnowledgeBaseDeleteOptions,
) (int64, error) {
	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("delete knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		selectQuery string
		selectArgs  []any
	)
	if onlyID != nil {
		scopeSQL, scopeArgs := scope.predicate(2)
		selectQuery = fmt.Sprintf(
			`SELECT id FROM knowledge_bases
			 WHERE id = $1
				AND (%s)
				%s
			 FOR UPDATE`,
			scopeSQL, knowledgeBaseTrashFilter(opts.IncludeTrashed),
		)
		selectArgs = make([]any, 0, len(scopeArgs)+1)
		selectArgs = append(selectArgs, *onlyID)
		selectArgs = append(selectArgs, scopeArgs...)
	} else {
		scopeSQL, scopeArgs := scope.predicate(1)
		selectQuery = fmt.Sprintf(
			`SELECT id FROM knowledge_bases
			 WHERE (%s)
				%s
			 FOR UPDATE`,
			scopeSQL, knowledgeBaseTrashFilter(opts.IncludeTrashed),
		)
		selectArgs = scopeArgs
	}
	kbIDs, err := queryStringColumnTx(
		ctx, tx, "lock knowledge bases for delete", selectQuery, selectArgs...,
	)
	if err != nil {
		return 0, err
	}
	if len(kbIDs) == 0 {
		return 0, nil
	}

	linkFileIDs, err := queryStringColumnTx(
		ctx, tx, "collect knowledge base links for delete",
		`SELECT file_id FROM knowledge_base_files
		 WHERE knowledge_base_id = ANY($1)
		 ORDER BY file_id`,
		kbIDs,
	)
	if err != nil {
		return 0, err
	}

	exclusiveFileIDs, err := collectExclusiveKnowledgeBaseFileIDsTx(ctx, tx, scope, kbIDs)
	if err != nil {
		return 0, mapWriteError("collect exclusive knowledge base files", ctx, err)
	}
	if len(exclusiveFileIDs) > 0 {
		_, fileErr := hardDeleteFilesTx(ctx, tx, scope, exclusiveFileIDs, FileHardDeleteOptions{
			RestrictToCreator: opts.RestrictToCreator,
			RemoveGlobalFile:  opts.RemoveGlobalFile,
			ObjectDeleter:     opts.ObjectDeleter,
			IncludeTrashed:    opts.IncludeTrashed,
		})
		if fileErr != nil {
			var cleanupErr *ObjectCleanupError
			if errors.As(fileErr, &cleanupErr) {
				return 0, fileErr
			}
			return 0, mapWriteError("delete knowledge base files", ctx, fileErr)
		}
	}

	detachedDocumentIDs, err := queryStringColumnTx(
		ctx, tx, "collect detached documents for delete",
		`SELECT id FROM documents
		 WHERE knowledge_base_id = ANY($1)
		 ORDER BY id`,
		kbIDs,
	)
	if err != nil {
		return 0, err
	}

	var result sql.Result
	if onlyID != nil {
		scopeSQL, scopeArgs := scope.predicate(2)
		deleteArgs := make([]any, 0, len(scopeArgs)+1)
		deleteArgs = append(deleteArgs, *onlyID)
		deleteArgs = append(deleteArgs, scopeArgs...)
		result, err = tx.ExecContext(ctx, fmt.Sprintf(
			`DELETE FROM knowledge_bases
			 WHERE id = $1
				AND (%s)
				%s`,
			scopeSQL, knowledgeBaseTrashFilter(opts.IncludeTrashed),
		), deleteArgs...)
	} else {
		scopeSQL, scopeArgs := scope.predicate(1)
		result, err = tx.ExecContext(ctx, fmt.Sprintf(
			`DELETE FROM knowledge_bases
			 WHERE (%s)
				%s`,
			scopeSQL, knowledgeBaseTrashFilter(opts.IncludeTrashed),
		), scopeArgs...)
	}
	if err != nil {
		return 0, mapWriteError("delete knowledge base", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError("delete knowledge base", ctx, err)
	}
	if affected == 0 {
		return 0, nil
	}

	// Baseline triggers: knowledgeBases DELETE → priority 0; cascaded
	// knowledge_base_files DELETE → files + matching documents priority 0;
	// FK ON DELETE SET NULL on documents.knowledge_base_id → priority 10.
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, KnowledgeBaseFtsOutboxEntity, kbIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := enqueueKnowledgeBaseFilesFanoutTx(ctx, tx, linkFileIDs); err != nil {
		return 0, err
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, DocumentFtsOutboxEntity, detachedDocumentIDs, queue.OutboxPriorityDefault,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("delete knowledge base", ctx, err)
	}
	return affected, nil
}

func knowledgeBaseTrashFilter(includeTrashed bool) string {
	if includeTrashed {
		return ""
	}
	return "AND is_deleted IS NOT TRUE"
}

// collectExclusiveKnowledgeBaseFileIDsTx mirrors
// KnowledgeBaseModel.findExclusiveFileIds for the locked target knowledge
// bases: a file is exclusive when every link visible in the caller's scope
// points at one of the target knowledge bases. Files shared with a surviving
// knowledge base (or linked outside scope) are left alone.
func collectExclusiveKnowledgeBaseFileIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	targetKbIDs []string,
) ([]string, error) {
	if len(targetKbIDs) == 0 {
		return nil, nil
	}
	scopeSQL, scopeArgs := scope.buildPredicate(1, "kbf.user_id", "kbf.workspace_id", "")
	args := append([]any{}, scopeArgs...)
	args = append(args, targetKbIDs)
	targetPlaceholder := len(args)
	query := fmt.Sprintf(
		`SELECT kbf.file_id
		 FROM knowledge_base_files kbf
		 WHERE (%s)
		 GROUP BY kbf.file_id
		 HAVING bool_and(kbf.knowledge_base_id = ANY($%d))
		 ORDER BY kbf.file_id`,
		scopeSQL, targetPlaceholder,
	)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanStringColumn(rows)
}
