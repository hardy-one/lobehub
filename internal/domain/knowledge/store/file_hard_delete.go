package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	var opts FileHardDeleteOptions
	if len(options) > 0 {
		opts = options[0]
	}
	removeGlobalFile := true
	if opts.RemoveGlobalFile != nil {
		removeGlobalFile = *opts.RemoveGlobalFile
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	targets, err := s.lockFilesForHardDelete(ctx, tx, ids, opts.RestrictToCreator)
	if err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
	}
	if len(targets) == 0 {
		return emptyFileHardDeleteResult(), nil
	}

	targetIDs := make([]string, 0, len(targets))
	for _, target := range targets {
		targetIDs = append(targetIDs, target.ID)
	}

	if err := s.deleteFileChunksTx(ctx, tx, targetIDs); err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete file chunks", ctx, err)
	}
	if err := s.deleteMirrorDocumentsTx(ctx, tx, targetIDs); err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete mirror documents", ctx, err)
	}
	if err := deleteFileAsyncTasksTx(ctx, tx, targets); err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete file tasks", ctx, err)
	}

	deleted, err := s.deleteFileRowsTx(ctx, tx, targetIDs)
	if err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
	}
	if deleted == 0 {
		return emptyFileHardDeleteResult(), nil
	}

	globalDeleted, released, err := cleanupGlobalFilesTx(
		ctx, tx, targets, removeGlobalFile,
	)
	if err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete global files", ctx, err)
	}

	if opts.ObjectDeleter != nil && len(released) > 0 {
		if err := deleteReleasedFileObjects(ctx, opts.ObjectDeleter, released); err != nil {
			return FileHardDeleteResult{}, &ObjectCleanupError{Err: err}
		}
	}

	if err := tx.Commit(); err != nil {
		return FileHardDeleteResult{}, mapWriteError("hard delete files", ctx, err)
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

func (s *FileWriteStore) lockFilesForHardDelete(
	ctx context.Context,
	tx *sql.Tx,
	ids []string,
	restrictToCreator bool,
) ([]*FileRecord, error) {
	args := stringArgs(ids)
	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)

	query := fmt.Sprintf(
		`SELECT %s
		 FROM files
		 WHERE id IN (%s)
			AND (%s)
			AND is_deleted IS NOT TRUE
			AND %s`,
		fileColumns, placeholderList(1, len(ids)), scopeSQL, ordinaryFileAccessPredicate,
	)
	if restrictToCreator {
		args = append(args, s.scope.userID)
		query += fmt.Sprintf(" AND user_id = $%d", len(args))
	}
	query += " ORDER BY id ASC FOR UPDATE"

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

func (s *FileWriteStore) deleteFileChunksTx(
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

func (s *FileWriteStore) deleteMirrorDocumentsTx(
	ctx context.Context,
	tx *sql.Tx,
	fileIDs []string,
) error {
	args := stringArgs(fileIDs)
	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	_, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM documents
		 WHERE file_id IN (%s)
			AND source_type = 'file'
			AND (%s)
			AND is_deleted IS NOT TRUE`,
		placeholderList(1, len(fileIDs)), scopeSQL,
	), args...)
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

func (s *FileWriteStore) deleteFileRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	fileIDs []string,
) (int64, error) {
	args := stringArgs(fileIDs)
	scopeSQL, scopeArgs := s.scope.predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM files
		 WHERE id IN (%s)
			AND (%s)
			AND is_deleted IS NOT TRUE`,
		placeholderList(1, len(fileIDs)), scopeSQL,
	), args...)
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
