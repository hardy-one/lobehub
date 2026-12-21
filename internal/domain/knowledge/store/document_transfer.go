package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// ErrDocumentTransferForeignRows reports that a transfer was asked to forbid
// subtree rows created by another user (comments with deleted authors count as
// foreign), matching DOCUMENT_TRANSFER_FOREIGN_ROWS in DocumentModel.transferTo.
var ErrDocumentTransferForeignRows = errors.New(
	"knowledge/store: document subtree contains rows owned by another user",
)

type transferDocumentNode struct {
	id       string
	parentID string
	slug     string
	userID   string
}

// TransferTo rehomes a document subtree to another workspace or personal
// scope, mirroring DocumentModel.transferTo: descendants, anchored files,
// comments/likes and history move together, target-scope slug conflicts are
// resolved, and comments/likes are deleted when landing in personal scope
// (they are workspace-only assets).
//
// When forbidForeignRows is true the transaction asserts that the subtree,
// its comments (including deleted authors), likes and anchored files contain no
// rows owned by another user; a violation rolls back and returns
// ErrDocumentTransferForeignRows.
func (s *DocumentStore) TransferTo(
	ctx context.Context,
	documentID string,
	targetWorkspaceID *string,
	targetUserID string,
	targetVisibility *string,
	forbidForeignRows bool,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}
	if targetVisibility != nil && *targetVisibility != "private" && *targetVisibility != "public" {
		return nil, &WriteError{Op: "transfer document", Kind: WriteErrorInvalidInput}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin transfer document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	subtree, err := s.collectSubtreeTx(ctx, tx, documentID)
	if err != nil {
		return nil, err
	}
	if len(subtree) == 0 {
		return nil, ErrDocumentNotFound
	}
	ids := make([]string, 0, len(subtree))
	for _, node := range subtree {
		ids = append(ids, node.id)
	}

	lockRows, err := tx.QueryContext(
		ctx,
		`SELECT id FROM documents WHERE id = ANY($1) ORDER BY id FOR UPDATE`,
		ids,
	)
	if err != nil {
		return nil, mapWriteError("lock transferred document rows", ctx, err)
	}
	for lockRows.Next() {
		var lockedID string
		if scanErr := lockRows.Scan(&lockedID); scanErr != nil {
			_ = lockRows.Close()
			return nil, mapWriteError("scan locked document row", ctx, scanErr)
		}
	}
	if iterErr := lockRows.Err(); iterErr != nil {
		_ = lockRows.Close()
		return nil, mapWriteError("iterate locked document rows", ctx, iterErr)
	}
	if closeErr := lockRows.Close(); closeErr != nil {
		return nil, mapWriteError("close locked document rows", ctx, closeErr)
	}

	if forbidForeignRows {
		foreign, err := s.subtreeHasForeignRowsTx(ctx, tx, subtree, ids)
		if err != nil {
			return nil, err
		}
		if foreign {
			return nil, ErrDocumentTransferForeignRows
		}
	}

	for _, node := range subtree {
		if node.slug == "" {
			continue
		}
		slug, err := findAvailableDocumentSlugTx(
			ctx, tx, node.slug, targetWorkspaceID, targetUserID, node.id,
		)
		if err != nil {
			return nil, err
		}
		if slug != node.slug {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE documents SET slug = $1 WHERE id = $2`,
				slug, node.id,
			); err != nil {
				return nil, mapWriteError("resolve transferred document slug", ctx, err)
			}
		}
	}

	ownershipSets := "user_id = $2, workspace_id = $3, updated_at = " + nextDocumentUpdatedAtExpr
	ownershipArgs := []any{ids, targetUserID, nullableString(targetWorkspaceID)}
	if targetWorkspaceID != nil && targetVisibility != nil {
		ownershipArgs = append(ownershipArgs, *targetVisibility)
		ownershipSets += fmt.Sprintf(", visibility = $%d", len(ownershipArgs))
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE documents SET %s WHERE id = ANY($1)`, ownershipSets,
	), ownershipArgs...); err != nil {
		return nil, mapWriteError("transfer documents", ctx, err)
	}

	if targetWorkspaceID != nil {
		if _, err := tx.ExecContext(ctx,
			`UPDATE document_comments
			 SET workspace_id = $1, updated_at = updated_at
			 WHERE document_id = ANY($2)`,
			*targetWorkspaceID, ids,
		); err != nil {
			return nil, mapWriteError("transfer document comments", ctx, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE document_comment_mentions
			 SET workspace_id = $1
			 WHERE comment_id IN (
			 	SELECT id FROM document_comments WHERE document_id = ANY($2)
			 )`,
			*targetWorkspaceID, ids,
		); err != nil {
			return nil, mapWriteError("transfer document comment mentions", ctx, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE document_likes SET workspace_id = $1 WHERE document_id = ANY($2)`,
			*targetWorkspaceID, ids,
		); err != nil {
			return nil, mapWriteError("transfer document likes", ctx, err)
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM document_comments WHERE document_id = ANY($1)`, ids,
		); err != nil {
			return nil, mapWriteError("delete transferred personal comments", ctx, err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM document_likes WHERE document_id = ANY($1)`, ids,
		); err != nil {
			return nil, mapWriteError("delete transferred personal likes", ctx, err)
		}
	}

	fileSets := "user_id = $2, workspace_id = $3, updated_at = now()"
	fileArgs := []any{ids, targetUserID, nullableString(targetWorkspaceID)}
	if targetWorkspaceID != nil && targetVisibility != nil {
		fileArgs = append(fileArgs, *targetVisibility)
		fileSets += fmt.Sprintf(", visibility = $%d", len(fileArgs))
	}
	fileRows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`UPDATE files SET %s WHERE parent_id = ANY($1) RETURNING id`, fileSets,
	), fileArgs...)
	if err != nil {
		return nil, mapWriteError("transfer anchored files", ctx, err)
	}
	var transferredFileIDs []string
	for fileRows.Next() {
		var fileID string
		if scanErr := fileRows.Scan(&fileID); scanErr != nil {
			_ = fileRows.Close()
			return nil, mapWriteError("scan transferred file id", ctx, scanErr)
		}
		transferredFileIDs = append(transferredFileIDs, fileID)
	}
	if iterErr := fileRows.Err(); iterErr != nil {
		_ = fileRows.Close()
		return nil, mapWriteError("iterate transferred file ids", ctx, iterErr)
	}
	if closeErr := fileRows.Close(); closeErr != nil {
		return nil, mapWriteError("close transferred file rows", ctx, closeErr)
	}

	if targetWorkspaceID != nil {
		if _, err := tx.ExecContext(ctx,
			`UPDATE document_histories SET workspace_id = $1 WHERE document_id = ANY($2)`,
			*targetWorkspaceID, ids,
		); err != nil {
			return nil, mapWriteError("transfer document histories", ctx, err)
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`UPDATE document_histories
			 SET user_id = $1, workspace_id = NULL
			 WHERE document_id = ANY($2)`,
			targetUserID, ids,
		); err != nil {
			return nil, mapWriteError("transfer personal document histories", ctx, err)
		}
	}

	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, ids, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, FileFtsOutboxEntity, transferredFileIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit transfer document", ctx, err)
	}
	return ids, nil
}

func (s *DocumentStore) collectSubtreeTx(
	ctx context.Context,
	tx *sql.Tx,
	rootID string,
) ([]transferDocumentNode, error) {
	args := []any{rootID}
	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	rootQuery := fmt.Sprintf(
		`SELECT id, COALESCE(parent_id, ''), COALESCE(slug, ''), user_id
		 FROM documents WHERE id = $1 AND (%s) AND is_deleted IS NOT TRUE`,
		scopeSQL,
	)
	var root transferDocumentNode
	err := tx.QueryRowContext(ctx, rootQuery, args...).Scan(
		&root.id, &root.parentID, &root.slug, &root.userID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("load transfer subtree root", ctx, err)
	}
	subtree := []transferDocumentNode{root}
	frontier := []string{root.id}
	childQuery := `SELECT id, COALESCE(parent_id, ''), COALESCE(slug, ''), user_id
		FROM documents WHERE parent_id = ANY($1) AND (%s) AND is_deleted IS NOT TRUE`
	for len(frontier) > 0 {
		childArgs := []any{frontier}
		childScopeSQL, childScopeArgs := s.scope.predicate(len(childArgs) + 1)
		childArgs = append(childArgs, childScopeArgs...)
		rows, err := tx.QueryContext(
			ctx, fmt.Sprintf(childQuery, childScopeSQL), childArgs...,
		)
		if err != nil {
			return nil, mapWriteError("load transfer subtree children", ctx, err)
		}
		var children []transferDocumentNode
		for rows.Next() {
			var node transferDocumentNode
			if scanErr := rows.Scan(
				&node.id, &node.parentID, &node.slug, &node.userID,
			); scanErr != nil {
				_ = rows.Close()
				return nil, mapWriteError("scan transfer subtree child", ctx, scanErr)
			}
			children = append(children, node)
		}
		if iterErr := rows.Err(); iterErr != nil {
			_ = rows.Close()
			return nil, mapWriteError("iterate transfer subtree children", ctx, iterErr)
		}
		if closeErr := rows.Close(); closeErr != nil {
			return nil, mapWriteError("close transfer subtree children", ctx, closeErr)
		}
		if len(children) == 0 {
			break
		}
		subtree = append(subtree, children...)
		frontier = frontier[:0]
		for _, child := range children {
			frontier = append(frontier, child.id)
		}
	}
	return subtree, nil
}

func (s *DocumentStore) subtreeHasForeignRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	subtree []transferDocumentNode,
	ids []string,
) (bool, error) {
	callerID := s.scope.userID
	for _, node := range subtree {
		if node.userID != callerID {
			return true, nil
		}
	}
	var exists bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM document_comments
			WHERE document_id = ANY($1)
				AND (author_user_id IS NULL OR author_user_id <> $2)
		)`,
		ids, callerID,
	).Scan(&exists); err != nil {
		return false, mapWriteError("check foreign document comments", ctx, err)
	}
	if exists {
		return true, nil
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM document_likes WHERE document_id = ANY($1) AND user_id <> $2
		)`,
		ids, callerID,
	).Scan(&exists); err != nil {
		return false, mapWriteError("check foreign document likes", ctx, err)
	}
	if exists {
		return true, nil
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM files WHERE parent_id = ANY($1) AND user_id <> $2
		)`,
		ids, callerID,
	).Scan(&exists); err != nil {
		return false, mapWriteError("check foreign anchored files", ctx, err)
	}
	return exists, nil
}

func findAvailableDocumentSlugTx(
	ctx context.Context,
	tx *sql.Tx,
	baseSlug string,
	targetWorkspaceID *string,
	targetUserID string,
	ignoreDocumentID string,
) (string, error) {
	isFree := func(candidate string) (bool, error) {
		var existingID string
		var err error
		if targetWorkspaceID != nil {
			err = tx.QueryRowContext(ctx,
				`SELECT id FROM documents
				 WHERE slug = $1 AND workspace_id = $2 AND id <> $3 LIMIT 1`,
				candidate, *targetWorkspaceID, ignoreDocumentID,
			).Scan(&existingID)
		} else {
			err = tx.QueryRowContext(ctx,
				`SELECT id FROM documents
				 WHERE slug = $1 AND user_id = $2 AND workspace_id IS NULL AND id <> $3 LIMIT 1`,
				candidate, targetUserID, ignoreDocumentID,
			).Scan(&existingID)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		if err != nil {
			return false, mapWriteError("check transferred document slug", ctx, err)
		}
		return false, nil
	}

	free, err := isFree(baseSlug)
	if err != nil {
		return "", err
	}
	if free {
		return baseSlug, nil
	}
	for suffix := 1; suffix < 100; suffix++ {
		candidate := fmt.Sprintf("%s-%d", baseSlug, suffix)
		free, err := isFree(candidate)
		if err != nil {
			return "", err
		}
		if free {
			return candidate, nil
		}
	}
	return fmt.Sprintf("%s-%d", baseSlug, time.Now().UnixMilli()), nil
}
