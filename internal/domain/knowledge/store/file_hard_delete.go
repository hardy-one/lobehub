package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// FileObjectDeleter removes the stored object backing a released file row.
// Implementations receive the row's stored URL (files.url) and decide whether
// it maps to a managed object key. Returning an error aborts the hard-delete
// transaction so the caller can retry.
type FileObjectDeleter interface {
	DeleteFileObject(ctx context.Context, storedURL string) error
}

// ObjectCleanupError wraps a FileObjectDeleter failure raised while deleting
// released file rows. The hard-delete transaction is rolled back before this
// error is returned, so the rows and their objects remain retryable.
type ObjectCleanupError struct {
	Err error
}

// Error returns a fixed message without leaking storage details.
func (e *ObjectCleanupError) Error() string {
	return "knowledge/store: delete released file object"
}

// Unwrap exposes the underlying deleter error to errors.Is / errors.As.
func (e *ObjectCleanupError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// FileHardDeleteOptions controls baseline-compatible physical deletion of
// files rows. Soft deletion remains available through DeleteFile / DeleteFiles.
type FileHardDeleteOptions struct {
	// RestrictToCreator limits a workspace bulk delete to rows created by the
	// caller, matching FileDeletionRepository.deleteMany.
	RestrictToCreator bool
	// RemoveGlobalFile controls whether global_files rows that no remaining
	// file or custom emoji references are deleted. nil defaults to true,
	// matching serverDBEnv.REMOVE_GLOBAL_FILE.
	RemoveGlobalFile *bool
	// ObjectDeleter, when non-nil, removes the stored object for every released
	// file row inside the delete transaction, after the database cascades run
	// and before commit. A deleter error rolls the transaction back and is
	// returned wrapped in ObjectCleanupError, keeping the deletion retryable
	// instead of orphaning the object.
	ObjectDeleter FileObjectDeleter
	// IncludeTrashed is reserved for recycle-bin purge callers: it also
	// targets soft-deleted rows and their matching mirror documents. Ordinary
	// deletes keep it false and only touch live rows, matching the baseline
	// FileModel.delete / deleteMany ownership predicate.
	IncludeTrashed bool
}

// FileHardDeleteResult reports the database work performed by a physical file
// deletion. Released contains the deleted file rows whose backing global file
// became unreferenced so a caller can remove their stored objects later.
// Stored-object deletion itself stays outside this package.
type FileHardDeleteResult struct {
	Deleted            int64
	GlobalFilesDeleted int64
	Released           []*FileRecord
}

// HardDeleteFile physically deletes one visible live ordinary file using the
// baseline FileModel.delete cascade, returning the affected counts and any
// storage key whose global object became unreferenced.
func (s *FileWriteStore) HardDeleteFile(
	ctx context.Context,
	id string,
	options ...FileHardDeleteOptions,
) (FileHardDeleteResult, error) {
	if s == nil || s.db == nil {
		return FileHardDeleteResult{}, ErrNilDB
	}
	if id == "" {
		return emptyFileHardDeleteResult(), nil
	}
	return s.hardDeleteFiles(ctx, []string{id}, options...)
}

// HardDeleteFiles physically deletes the visible live ordinary files among
// ids using the baseline FileDeletionRepository.deleteMany cascade. Duplicate
// ids are collapsed; an empty input returns before touching the database.
func (s *FileWriteStore) HardDeleteFiles(
	ctx context.Context,
	ids []string,
	options ...FileHardDeleteOptions,
) (FileHardDeleteResult, error) {
	if s == nil || s.db == nil {
		return FileHardDeleteResult{}, ErrNilDB
	}
	unique := uniqueNonEmptyStrings(ids)
	if len(unique) == 0 {
		return emptyFileHardDeleteResult(), nil
	}
	return s.hardDeleteFiles(ctx, unique, options...)
}

func emptyFileHardDeleteResult() FileHardDeleteResult {
	return FileHardDeleteResult{Released: []*FileRecord{}}
}

func uniqueNonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func stringArgs(values []string) []any {
	args := make([]any, len(values))
	for i, value := range values {
		args[i] = value
	}
	return args
}

func (s *FileWriteStore) hardDeleteFiles(
	ctx context.Context,
	ids []string,
	options ...FileHardDeleteOptions,
) (FileHardDeleteResult, error) {
	opts := firstFileHardDeleteOptions(options)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := hardDeleteFilesTx(ctx, tx, s.scope, ids, opts)
	if err != nil {
		var cleanupErr *ObjectCleanupError
		if errors.As(err, &cleanupErr) {
			return FileHardDeleteResult{}, err
		}
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
	}
	if result.Deleted == 0 {
		return result, nil
	}
	if err := tx.Commit(); err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
	}
	return result, nil
}

func firstFileHardDeleteOptions(options []FileHardDeleteOptions) FileHardDeleteOptions {
	if len(options) > 0 {
		return options[0]
	}
	return FileHardDeleteOptions{}
}

// hardDeleteFilesTx performs the baseline physical file delete cascade inside
// an existing transaction. Callers own commit/rollback and error mapping; a
// FileObjectDeleter failure is returned wrapped in *ObjectCleanupError so the
// transaction rolls back with the rows and objects still retryable.
func hardDeleteFilesTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	ids []string,
	opts FileHardDeleteOptions,
) (FileHardDeleteResult, error) {
	removeGlobalFile := true
	if opts.RemoveGlobalFile != nil {
		removeGlobalFile = *opts.RemoveGlobalFile
	}

	targets, err := lockFilesForHardDelete(
		ctx, tx, scope, ids, opts.RestrictToCreator, opts.IncludeTrashed,
	)
	if err != nil {
		return FileHardDeleteResult{}, err
	}
	if len(targets) == 0 {
		return emptyFileHardDeleteResult(), nil
	}

	targetIDs := make([]string, 0, len(targets))
	for _, target := range targets {
		targetIDs = append(targetIDs, target.ID)
	}

	if err := deleteFileChunksTx(ctx, tx, targetIDs); err != nil {
		return FileHardDeleteResult{}, err
	}
	if err := deleteMirrorDocumentsTx(
		ctx, tx, scope, targetIDs, opts.IncludeTrashed,
	); err != nil {
		return FileHardDeleteResult{}, err
	}
	if err := deleteFileAsyncTasksTx(ctx, tx, targets); err != nil {
		return FileHardDeleteResult{}, err
	}

	deleted, err := deleteFileRowsTx(
		ctx, tx, scope, targetIDs, opts.IncludeTrashed,
	)
	if err != nil {
		return FileHardDeleteResult{}, err
	}
	if deleted == 0 {
		return emptyFileHardDeleteResult(), nil
	}

	globalDeleted, released, err := cleanupGlobalFilesTx(
		ctx, tx, targets, removeGlobalFile,
	)
	if err != nil {
		return FileHardDeleteResult{}, err
	}

	if opts.ObjectDeleter != nil && len(released) > 0 {
		if err := deleteReleasedFileObjects(ctx, opts.ObjectDeleter, released); err != nil {
			return FileHardDeleteResult{}, &ObjectCleanupError{Err: err}
		}
	}

	return FileHardDeleteResult{
		Deleted:            deleted,
		GlobalFilesDeleted: globalDeleted,
		Released:           released,
	}, nil
}

func deleteReleasedFileObjects(
	ctx context.Context,
	deleter FileObjectDeleter,
	released []*FileRecord,
) error {
	seen := make(map[string]struct{}, len(released))
	for _, row := range released {
		if row == nil {
			continue
		}
		storedURL := row.URL
		if storedURL == "" {
			continue
		}
		if _, ok := seen[storedURL]; ok {
			continue
		}
		seen[storedURL] = struct{}{}
		if err := deleter.DeleteFileObject(ctx, storedURL); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return fmt.Errorf("knowledge/store: delete released file object: %w", err)
		}
	}
	return nil
}

func lockFilesForHardDelete(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	ids []string,
	restrictToCreator bool,
	includeTrashed bool,
) ([]*FileRecord, error) {
	args := stringArgs(ids)
	scopeSQL, scopeArgs := scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)

	conditions := []string{
		fmt.Sprintf("id IN (%s)", placeholderList(1, len(ids))),
		"(" + scopeSQL + ")",
		ordinaryFileAccessPredicate,
	}
	if !includeTrashed {
		conditions = append(conditions, "is_deleted IS NOT TRUE")
	}
	if restrictToCreator {
		args = append(args, scope.userID)
		conditions = append(conditions, fmt.Sprintf("user_id = $%d", len(args)))
	}
	query := fmt.Sprintf(
		"SELECT %s FROM files WHERE %s ORDER BY id ASC FOR UPDATE",
		fileColumns, strings.Join(conditions, " AND "),
	)

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	targets := make([]*FileRecord, 0, len(ids))
	for rows.Next() {
		rec, scanErr := scanFile(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if rec != nil {
			targets = append(targets, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return targets, nil
}

func deleteFileChunksTx(
	ctx context.Context,
	tx *sql.Tx,
	fileIDs []string,
) error {
	args := stringArgs(fileIDs)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT chunk_id FROM file_chunks WHERE file_id IN (%s)`,
		placeholderList(1, len(fileIDs)),
	), args...)
	if err != nil {
		return err
	}

	chunks := make([]string, 0)
	seen := make(map[string]struct{})
	for rows.Next() {
		var chunkID string
		if scanErr := rows.Scan(&chunkID); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		if _, ok := seen[chunkID]; ok {
			continue
		}
		seen[chunkID] = struct{}{}
		chunks = append(chunks, chunkID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	if len(chunks) > 0 {
		chunkArgs := stringArgs(chunks)
		for _, query := range []string{
			`DELETE FROM embeddings WHERE chunk_id IN (` + placeholderList(1, len(chunks)) + `)`,
			`DELETE FROM document_chunks WHERE chunk_id IN (` + placeholderList(1, len(chunks)) + `)`,
			`DELETE FROM chunks WHERE id IN (` + placeholderList(1, len(chunks)) + `)`,
		} {
			if _, execErr := tx.ExecContext(ctx, query, chunkArgs...); execErr != nil {
				return execErr
			}
		}
	}

	_, err = tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM file_chunks WHERE file_id IN (%s)`,
		placeholderList(1, len(fileIDs)),
	), args...)
	return err
}

func deleteMirrorDocumentsTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	fileIDs []string,
	includeTrashed bool,
) error {
	args := stringArgs(fileIDs)
	scopeSQL, scopeArgs := scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM documents
		 WHERE file_id IN (%s)
			AND source_type = 'file'
			AND (%s)`,
		placeholderList(1, len(fileIDs)), scopeSQL,
	)
	if !includeTrashed {
		query += ` AND is_deleted IS NOT TRUE`
	}
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}

func deleteFileAsyncTasksTx(
	ctx context.Context,
	tx *sql.Tx,
	targets []*FileRecord,
) error {
	taskIDs := make([]string, 0, len(targets)*2)
	seen := make(map[string]struct{}, len(targets)*2)
	for _, target := range targets {
		for _, taskID := range []string{target.ChunkTaskID, target.EmbeddingTaskID} {
			if taskID == "" {
				continue
			}
			if _, ok := seen[taskID]; ok {
				continue
			}
			seen[taskID] = struct{}{}
			taskIDs = append(taskIDs, taskID)
		}
	}
	if len(taskIDs) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM async_tasks WHERE id IN (%s)`,
		placeholderList(1, len(taskIDs)),
	), stringArgs(taskIDs)...)
	return err
}

func deleteFileRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	fileIDs []string,
	includeTrashed bool,
) (int64, error) {
	args := stringArgs(fileIDs)
	scopeSQL, scopeArgs := scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM files
		 WHERE id IN (%s)
			AND (%s)`,
		placeholderList(1, len(fileIDs)), scopeSQL,
	)
	if !includeTrashed {
		query += ` AND is_deleted IS NOT TRUE`
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

func cleanupGlobalFilesTx(
	ctx context.Context,
	tx *sql.Tx,
	targets []*FileRecord,
	removeGlobalFile bool,
) (int64, []*FileRecord, error) {
	released := make([]*FileRecord, 0)
	if !removeGlobalFile {
		return 0, released, nil
	}

	hashes := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if target.FileHash == "" {
			continue
		}
		if _, ok := seen[target.FileHash]; ok {
			continue
		}
		seen[target.FileHash] = struct{}{}
		hashes = append(hashes, target.FileHash)
	}
	if len(hashes) == 0 {
		return 0, released, nil
	}

	used := make(map[string]struct{}, len(hashes))
	remaining, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT DISTINCT file_hash FROM files WHERE file_hash IN (%s)`,
		placeholderList(1, len(hashes)),
	), stringArgs(hashes)...)
	if err != nil {
		return 0, nil, err
	}
	for remaining.Next() {
		var hash sql.NullString
		if scanErr := remaining.Scan(&hash); scanErr != nil {
			_ = remaining.Close()
			return 0, nil, scanErr
		}
		if hash.Valid {
			used[hash.String] = struct{}{}
		}
	}
	if err := remaining.Err(); err != nil {
		_ = remaining.Close()
		return 0, nil, err
	}
	if err := remaining.Close(); err != nil {
		return 0, nil, err
	}

	emojis, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT DISTINCT file_hash FROM custom_emojis WHERE file_hash IN (%s)`,
		placeholderList(1, len(hashes)),
	), stringArgs(hashes)...)
	if err != nil {
		return 0, nil, err
	}
	for emojis.Next() {
		var hash string
		if scanErr := emojis.Scan(&hash); scanErr != nil {
			_ = emojis.Close()
			return 0, nil, scanErr
		}
		used[hash] = struct{}{}
	}
	if err := emojis.Err(); err != nil {
		_ = emojis.Close()
		return 0, nil, err
	}
	if err := emojis.Close(); err != nil {
		return 0, nil, err
	}

	hashesToDelete := make([]string, 0, len(hashes))
	reclaim := make(map[string]struct{}, len(hashes))
	for _, hash := range hashes {
		if _, ok := used[hash]; ok {
			continue
		}
		hashesToDelete = append(hashesToDelete, hash)
		reclaim[hash] = struct{}{}
	}
	if len(hashesToDelete) == 0 {
		return 0, released, nil
	}

	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM global_files WHERE hash_id IN (%s)`,
		placeholderList(1, len(hashesToDelete)),
	), stringArgs(hashesToDelete)...)
	if err != nil {
		return 0, nil, err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, nil, err
	}
	for _, target := range targets {
		if _, ok := reclaim[target.FileHash]; ok {
			released = append(released, target)
		}
	}
	return deleted, released, nil
}
