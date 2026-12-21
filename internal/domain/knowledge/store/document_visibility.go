package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// SetVisibility flips one document's visibility within the caller's ownership
// scope and mirrors it onto the caller-owned paired files row and existing
// Work projections, matching DocumentModel.setVisibility.
//
// Documents update requires user_id = caller in addition to the workspace /
// personal scope, so a workspace member cannot publish or unpublish another
// member's page. The paired file update additionally drops the visibility
// filter so a promotion reaches rows that are still private. Returns the
// affected document id (always the root id, matching { documentIds: [rootId] }).
func (s *DocumentStore) SetVisibility(
	ctx context.Context,
	id string,
	visibility string,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, err
	}
	if visibility != "private" && visibility != "public" {
		return nil, &WriteError{Op: "set document visibility", Kind: WriteErrorInvalidInput}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin set document visibility", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	args := []any{id, visibility, s.scope.userID}
	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE documents
		 SET visibility = $2, updated_at = %s
		 WHERE id = $1
			AND user_id = $3
			AND (%s)
			AND is_deleted IS NOT TRUE
		 RETURNING id, COALESCE(file_id, '')`,
		nextDocumentUpdatedAtExpr, scopeSQL,
	)

	var (
		updatedID string
		fileID    string
	)
	err = tx.QueryRowContext(ctx, query, args...).Scan(&updatedID, &fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, mapWriteError("set document visibility", ctx, err)
	}

	if fileID != "" {
		fileArgs := []any{fileID, visibility, s.scope.userID}
		fileScopeSQL, fileScopeArgs := s.scope.buildPredicate(
			len(fileArgs)+1, "user_id", "workspace_id", "",
		)
		fileArgs = append(fileArgs, fileScopeArgs...)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(
			`UPDATE files
			 SET visibility = $2, updated_at = now()
			 WHERE id = $1
				AND user_id = $3
				AND (%s)`,
			fileScopeSQL,
		), fileArgs...); err != nil {
			return nil, mapWriteError("mirror document visibility onto file", ctx, err)
		}
	}

	workArgs := []any{updatedID, visibility}
	workScopeSQL, workScopeArgs := s.scope.buildPredicate(
		len(workArgs)+1, "user_id", "workspace_id", "",
	)
	workArgs = append(workArgs, workScopeArgs...)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE works
		 SET visibility = $2, updated_at = now()
		 WHERE resource_type = 'document'
			AND resource_id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE`,
		workScopeSQL,
	), workArgs...); err != nil {
		return nil, mapWriteError("mirror document visibility onto works", ctx, err)
	}

	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, []string{updatedID}, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	if fileID != "" {
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, FileFtsOutboxEntity, []string{fileID}, queue.OutboxPriorityDestructive,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit set document visibility", ctx, err)
	}
	return []string{updatedID}, nil
}
