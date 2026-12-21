package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// DocumentDeleteOptions controls the baseline-compatible document delete
// cascade. DeleteSubtree deletes the visible document subtree and, like
// DocumentService.deleteDocument, hard-deletes the file rows backing the
// documents (documents.file_id) and the visible files anchored under deleted
// folders (files.parent_id). When ObjectDeleter is set, the released stored
// objects are removed inside the same transaction before commit; a deleter
// failure rolls the transaction back and returns *ObjectCleanupError so the
// operation can be retried without silently orphaning objects.
type DocumentDeleteOptions struct {
	// RestrictToCreator limits file deletion to rows created by the caller,
	// matching the baseline deleteDocument({ restrictToCreator: true }) option.
	RestrictToCreator bool
	// RemoveGlobalFile controls whether unreferenced global_files rows (and
	// therefore their stored objects) are released. nil defaults to true.
	RemoveGlobalFile *bool
	// ObjectDeleter removes stored objects for released file rows.
	ObjectDeleter FileObjectDeleter
	// IncludeTrashed is used by recycle-bin purge callers to include trashed
	// documents and files. Ordinary DeleteSubtree keeps it false and mirrors
	// DocumentModel.findById / FileModel.delete, which skip trashed rows.
	IncludeTrashed bool
}

func firstDocumentDeleteOptions(options []DocumentDeleteOptions) DocumentDeleteOptions {
	if len(options) > 0 {
		return options[0]
	}
	return DocumentDeleteOptions{}
}

// documentFileDeleteScope mirrors FileModel construction inside
// DocumentService.deleteDocument: file deletion uses the caller's standard
// workspace scope, not the public-agent read tightening.
func documentFileDeleteScope(scope readScope) readScope {
	if scope.kind == scopeWorkspacePublic {
		scope.kind = scopeWorkspace
	}
	return scope
}

// DeleteSubtree hard-deletes the visible document with id together with its
// visible folder descendants, the file rows backing those documents, and the
// visible files anchored under deleted folders, returning the number of
// document rows removed.
//
// It mirrors the baseline DocumentService.deleteDocument cascade: the root
// must be visible in the caller's ordinary readScope (ownership, visibility,
// is_deleted and agent-share provenance, exactly like Delete); when the node
// is a `custom/folder`, its direct children matching the caller's
// workspace/owner visibility and not trashed are deleted, and each deleted
// child that is itself a folder recurses the same way. Children of a
// non-folder document are not deleted (the baseline only recurses folders);
// the parent_id foreign key detaches them. Files owned by someone else,
// private files outside the caller's scope, already-trashed rows and external
// URLs are not touched.
//
// Rows outside scope, another workspace member's private rows and rows that
// are already trashed are left untouched. Cycles are tolerated because UNION
// deduplicates visited ids. An empty id deletes nothing.
func (s *DocumentStore) DeleteSubtree(
	ctx context.Context,
	id string,
	options ...DocumentDeleteOptions,
) (int64, error) {
	return s.deleteSubtree(ctx, id, firstDocumentDeleteOptions(options))
}

// PurgeSubtree is the recycle-bin purge counterpart of DeleteSubtree: it
// includes soft-deleted documents and files in the caller's scope and removes
// their stored objects. It is scoped exactly like DeleteSubtree (never
// crossing user/workspace ownership).
func (s *DocumentStore) PurgeSubtree(
	ctx context.Context,
	id string,
	options ...DocumentDeleteOptions,
) (int64, error) {
	opts := firstDocumentDeleteOptions(options)
	opts.IncludeTrashed = true
	return s.deleteSubtree(ctx, id, opts)
}

func (s *DocumentStore) deleteSubtree(
	ctx context.Context,
	id string,
	opts DocumentDeleteOptions,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}

	firstScope, firstArgs := s.scopeAndAccessPredicate(2)
	if !opts.IncludeTrashed {
		firstScope += " AND is_deleted IS NOT TRUE"
	}
	childScopeStart := 2 + len(firstArgs)
	var childScope string
	var childArgs []any
	if opts.IncludeTrashed {
		childScope, childArgs = s.scope.predicate(childScopeStart)
	} else {
		childScope, childArgs = s.ownershipPredicate(childScopeStart)
	}
	// scopeAndAccessPredicate wraps scope+access in parentheses, so the root
	// predicate remains one conjunction when appending the trash filter.
	firstScope = "(" + firstScope + ")"
	args := make([]any, 0, 1+len(firstArgs)+len(childArgs))
	args = append(args, id)
	args = append(args, firstArgs...)
	args = append(args, childArgs...)

	query := fmt.Sprintf(`WITH RECURSIVE subtree AS (
		SELECT documents.id, documents.file_id, documents.file_type
		FROM documents
		WHERE documents.id = $1
			AND %s
		UNION
		SELECT documents.id, documents.file_id, documents.file_type
		FROM documents
		JOIN subtree ON documents.parent_id = subtree.id
		WHERE subtree.file_type = '%s'
			AND (%s)
	)
	SELECT id, COALESCE(file_id, ''), file_type FROM subtree ORDER BY id`,
		firstScope, DocumentFolderFileType, childScope,
	)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("begin delete document subtree", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("delete document subtree", ctx, err)
	}
	documentIDs := make([]string, 0)
	folderIDs := make([]string, 0)
	fileIDSet := make(map[string]struct{})
	fileIDs := make([]string, 0)
	for rows.Next() {
		var (
			documentID string
			fileID     string
			fileType   string
		)
		if scanErr := rows.Scan(&documentID, &fileID, &fileType); scanErr != nil {
			_ = rows.Close()
			return 0, mapWriteError("scan delete document subtree", ctx, scanErr)
		}
		documentIDs = append(documentIDs, documentID)
		if fileType == DocumentFolderFileType {
			folderIDs = append(folderIDs, documentID)
		}
		if fileID != "" {
			if _, seen := fileIDSet[fileID]; !seen {
				fileIDSet[fileID] = struct{}{}
				fileIDs = append(fileIDs, fileID)
			}
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return 0, mapWriteError("iterate delete document subtree", ctx, iterErr)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return 0, mapWriteError("close delete document subtree", ctx, closeErr)
	}
	if len(documentIDs) == 0 {
		return 0, nil
	}

	if len(folderIDs) > 0 {
		fileScope := documentFileDeleteScope(s.scope)
		fileScopeSQL, fileScopeArgs := fileScope.predicate(2)
		childArgs := make([]any, 0, len(fileScopeArgs)+1)
		childArgs = append(childArgs, folderIDs)
		childArgs = append(childArgs, fileScopeArgs...)
		childQuery := fmt.Sprintf(
			`SELECT id FROM files
			 WHERE parent_id = ANY($1)
				AND (%s)`,
			fileScopeSQL,
		)
		if !opts.IncludeTrashed {
			childQuery += " AND is_deleted IS NOT TRUE"
		}
		childQuery += " ORDER BY id"
		childRows, childQueryErr := tx.QueryContext(ctx, childQuery, childArgs...)
		if childQueryErr != nil {
			return 0, mapWriteError("collect folder files for delete", ctx, childQueryErr)
		}
		childFileIDs, scanErr := scanStringColumn(childRows)
		if scanErr != nil {
			return 0, mapWriteError("scan folder files for delete", ctx, scanErr)
		}
		for _, fileID := range childFileIDs {
			if _, seen := fileIDSet[fileID]; !seen {
				fileIDSet[fileID] = struct{}{}
				fileIDs = append(fileIDs, fileID)
			}
		}
	}

	if len(fileIDs) > 0 {
		fileScope := documentFileDeleteScope(s.scope)
		fileResult, fileErr := hardDeleteFilesTx(ctx, tx, fileScope, fileIDs, FileHardDeleteOptions{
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
			return 0, mapWriteError("delete document files", ctx, fileErr)
		}
		_ = fileResult
	}

	existingIDs, err := deleteDocumentsByIDsTx(ctx, tx, documentIDs)
	if err != nil {
		return 0, mapWriteError("delete document subtree", ctx, err)
	}
	_ = existingIDs

	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, documentIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("commit delete document subtree", ctx, err)
	}
	return int64(len(documentIDs)), nil
}

func deleteDocumentsByIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	documentIDs []string,
) ([]string, error) {
	if len(documentIDs) == 0 {
		return nil, nil
	}
	args := make([]any, len(documentIDs))
	for i, id := range documentIDs {
		args[i] = id
	}
	query := fmt.Sprintf(
		`DELETE FROM documents WHERE id IN (%s) RETURNING id`,
		placeholderList(1, len(documentIDs)),
	)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanStringColumn(rows)
}
