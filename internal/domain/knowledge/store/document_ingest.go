package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// FindOrCreateByFileID mirrors DocumentService.parseFile's idempotent cache
// lookup plus create path: it returns the caller-visible document backed by
// input.FileID, inserting one inside a transaction when no visible row exists.
//
// The transaction holds pg_advisory_xact_lock(hashtext('parseFile:' || fileId))
// and re-runs the findByFileId query after acquiring the lock, matching the
// baseline serialization that prevents two concurrent parses of one file from
// inserting duplicate documents. The bool result reports whether this call
// inserted the row.
//
// The lookup uses the same ownership/visibility, soft-delete,
// notFileBackedPlaceholder and ordinary file-reference provenance predicates
// as FindByFileID. A missing or blank input.FileID returns a WriteError with
// ErrInvalidInput. Database errors are wrapped with %w, never converted
// to not-found.
func (s *DocumentStore) FindOrCreateByFileID(
	ctx context.Context,
	input CreateDocumentRecord,
) (*DocumentRecord, bool, error) {
	if s == nil || s.db == nil {
		return nil, false, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return nil, false, err
	}
	if input.FileID == nil || strings.TrimSpace(*input.FileID) == "" {
		return nil, false, &WriteError{
			Op:   "find or create document by file id",
			Kind: WriteErrorInvalidInput,
		}
	}
	fileID := strings.TrimSpace(*input.FileID)
	input.FileID = &fileID

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapWriteError(
			"begin find or create document by file id", ctx, err,
		)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`,
		"parseFile:"+fileID,
	); err != nil {
		return nil, false, mapWriteError(
			"lock find or create document by file id", ctx, err,
		)
	}

	scopeSQL, scopeArgs := s.ownershipPredicate(2)
	args := make([]any, 0, 1+len(scopeArgs)+2)
	args = append(args, fileID)
	args = append(args, scopeArgs...)
	fileSQL, fileArgs := fileReferencePredicate(
		len(args)+1, core.OrdinaryFileAccessScope(),
	)
	args = append(args, fileArgs...)
	query := fmt.Sprintf(
		`SELECT %s FROM documents
		 WHERE file_id = $1
			AND (%s)
			AND %s
			AND %s
		 ORDER BY created_at ASC, id ASC
		 LIMIT 1`,
		documentFullColumns, scopeSQL, notFileBackedPlaceholderPredicate, fileSQL,
	)
	existing, err := scanDocumentFull(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, false, mapWriteError("find document by file id", ctx, err)
	}
	if existing != nil {
		if err := tx.Commit(); err != nil {
			return nil, false, mapWriteError(
				"commit find document by file id", ctx, err,
			)
		}
		return existing, false, nil
	}

	created, err := s.createDocumentTx(ctx, tx, input)
	if err != nil {
		return nil, false, err
	}
	if err := enqueueDocumentFtsOutboxTx(
		ctx, tx, []string{created.ID}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapWriteError(
			"commit find or create document by file id", ctx, err,
		)
	}
	backfillCreatedDocumentBodies(created, input)
	return created, true, nil
}
