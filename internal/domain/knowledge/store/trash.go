package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	knowledgeTrashRetention = 30 * 24 * time.Hour
	knowledgeTrashKindDoc   = "document"
	knowledgeTrashKindFile  = "file"
	knowledgeTrashKindKB    = "knowledgeBase"
)

var (
	// ErrKnowledgeBaseNotFound reports a missing, trashed or out-of-scope
	// knowledge base.
	ErrKnowledgeBaseNotFound = fmt.Errorf("%w: knowledge base", ErrNotFound)
	// ErrTrashParentTrashed reports that restoring a resource would place it
	// under a parent that is still in the recycle bin.
	ErrTrashParentTrashed = errors.New("knowledge/store: trash parent is in the trash")
	// ErrTrashScopeConflict reports that a registry resource belongs to a
	// different user/workspace scope.
	ErrTrashScopeConflict = errors.New("knowledge/store: trash resource belongs to another scope")
)

func knowledgeWorkspaceArg(scope readScope) any {
	if scope.workspaceID == "" {
		return nil
	}
	return scope.workspaceID
}

func knowledgePrivate(visibility string) bool {
	switch strings.ToLower(strings.TrimSpace(visibility)) {
	case "private", "owner":
		return true
	default:
		return false
	}
}

func registerKnowledgeRootTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	resourceType string,
	resourceID string,
	title string,
	meta map[string]any,
	deletedAt time.Time,
) (string, error) {
	metaArg, err := encodeJSONArg("trash.meta", meta)
	if err != nil {
		return "", err
	}
	var itemID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO trash_items (
			resource_type, resource_id, title, meta, root_id, user_id,
			workspace_id, deleted_by_user_id, deleted_at, expires_at, project_id
		) VALUES ($1, $2, $3, $4::jsonb, NULL, $5, $6, $5, $7, $8, NULL)
		ON CONFLICT (resource_type, resource_id) DO UPDATE SET
			deleted_at = EXCLUDED.deleted_at,
			deleted_by_user_id = EXCLUDED.deleted_by_user_id,
			expires_at = EXCLUDED.expires_at,
			meta = EXCLUDED.meta,
			root_id = NULL,
			title = EXCLUDED.title
		WHERE trash_items.user_id = EXCLUDED.user_id
			AND trash_items.workspace_id IS NOT DISTINCT FROM EXCLUDED.workspace_id
		RETURNING id::text`,
		resourceType, resourceID, nullableString(&title), metaArg,
		scope.userID, knowledgeWorkspaceArg(scope), deletedAt,
		deletedAt.Add(knowledgeTrashRetention),
	).Scan(&itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTrashScopeConflict
	}
	if err != nil {
		return "", mapWriteError("register trash root", ctx, err)
	}
	return itemID, nil
}

func registerKnowledgeChildTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	rootItemID string,
	resourceType string,
	resourceID string,
	title string,
	meta map[string]any,
	deletedAt time.Time,
) error {
	metaArg, err := encodeJSONArg("trash.meta", meta)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO trash_items (
			resource_type, resource_id, title, meta, root_id, user_id,
			workspace_id, deleted_by_user_id, deleted_at, expires_at, project_id
		) VALUES ($1, $2, $3, $4::jsonb, $5::uuid, $6, $7, $6, $8, $9, NULL)
		ON CONFLICT (resource_type, resource_id) DO NOTHING`,
		resourceType, resourceID, nullableString(&title), metaArg, rootItemID,
		scope.userID, knowledgeWorkspaceArg(scope), deletedAt,
		deletedAt.Add(knowledgeTrashRetention),
	)
	if err != nil {
		return mapWriteError("register trash child", ctx, err)
	}
	return nil
}

func deleteKnowledgeTrashRootTx(
	ctx context.Context,
	tx *sql.Tx,
	resourceType string,
	resourceID string,
) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items
		WHERE resource_type = $1 AND resource_id = $2 AND root_id IS NULL`,
		resourceType, resourceID,
	); err != nil {
		return mapWriteError("delete trash root", ctx, err)
	}
	return nil
}

func knowledgeTrashRootExists(
	ctx context.Context,
	tx *sql.Tx,
	resourceType string,
	resourceID string,
) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM trash_items
			WHERE resource_type = $1 AND resource_id = $2 AND root_id IS NULL
		)`, resourceType, resourceID).Scan(&exists); err != nil {
		return false, mapWriteError("check trash root", ctx, err)
	}
	return exists, nil
}

func knowledgeRegistryRootID(
	ctx context.Context,
	tx *sql.Tx,
	resourceType string,
	resourceID string,
) (string, []string, error) {
	var rootID string
	err := tx.QueryRowContext(ctx, `
		SELECT id::text FROM trash_items
		WHERE resource_type = $1 AND resource_id = $2 AND root_id IS NULL
		LIMIT 1`, resourceType, resourceID).Scan(&rootID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, mapWriteError("load trash root", ctx, err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT resource_id FROM trash_items
		WHERE root_id = $1::uuid AND resource_type = $2`, rootID, resourceType)
	if err != nil {
		return "", nil, mapWriteError("load trash children", ctx, err)
	}
	children, err := scanStringColumn(rows)
	if err != nil {
		return "", nil, mapWriteError("scan trash children", ctx, err)
	}
	return rootID, children, nil
}

type documentTrashRow struct {
	ID              string
	Title           string
	FileType        string
	Visibility      string
	KnowledgeBaseID string
	ParentID        string
	FileID          string
}

// documentScopedPredicate renders the document read scope for queries that
// alias public.documents as d, rewriting the baseline predicate's
// `documents.file_id` reference to the alias.
func (s *DocumentStore) documentScopedPredicate(start int) (string, []any) {
	scopeSQL, args := s.scopeAndAccessPredicate(start)
	return strings.ReplaceAll(scopeSQL, "documents.", "d."), args
}

// documentTrashSubtreeRows selects the visible live root document and its
// visible folder descendants. When includeTrashed is true the is_deleted
// predicate is omitted (used by purge to also collect stored objects).
func (s *DocumentStore) documentTrashSubtreeRows(
	ctx context.Context,
	queryer interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	},
	id string,
	includeTrashed bool,
) ([]documentTrashRow, error) {
	rootScope, rootArgs := s.documentScopedPredicate(2)
	childStart := 2 + len(rootArgs)
	childScope, childArgs := s.scope.predicate(childStart)
	if !includeTrashed {
		rootScope += " AND d.is_deleted IS NOT TRUE"
		childScope += " AND d.is_deleted IS NOT TRUE"
	}
	childScope = childScope + fmt.Sprintf(" AND st.file_type = '%s'", DocumentFolderFileType)
	args := make([]any, 0, 1+len(rootArgs)+len(childArgs))
	args = append(args, id)
	args = append(args, rootArgs...)
	args = append(args, childArgs...)
	query := fmt.Sprintf(`
		WITH RECURSIVE subtree AS (
			SELECT d.id, COALESCE(d.title, '') AS title, d.file_type,
				COALESCE(d.visibility, 'public') AS doc_visibility,
				COALESCE(d.knowledge_base_id, '') AS knowledge_base_id,
				COALESCE(d.parent_id, '') AS parent_id,
				COALESCE(d.file_id, '') AS file_id
			FROM documents d
			WHERE d.id = $1 AND (%s)
			UNION
			SELECT d.id, COALESCE(d.title, '') AS title, d.file_type,
				COALESCE(d.visibility, 'public') AS doc_visibility,
				COALESCE(d.knowledge_base_id, '') AS knowledge_base_id,
				COALESCE(d.parent_id, '') AS parent_id,
				COALESCE(d.file_id, '') AS file_id
			FROM documents d
			JOIN subtree st ON d.parent_id = st.id
			WHERE (%s)
		)
		SELECT id, title, file_type, doc_visibility, knowledge_base_id, parent_id, file_id
		FROM subtree ORDER BY id`, rootScope, childScope)
	rows, err := queryer.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("load document trash subtree", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]documentTrashRow, 0)
	for rows.Next() {
		var row documentTrashRow
		if scanErr := rows.Scan(
			&row.ID, &row.Title, &row.FileType, &row.Visibility,
			&row.KnowledgeBaseID, &row.ParentID, &row.FileID,
		); scanErr != nil {
			return nil, mapWriteError("scan document trash subtree", ctx, scanErr)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate document trash subtree", ctx, err)
	}
	return result, nil
}

func (s *DocumentStore) documentBasePrivate(
	ctx context.Context,
	tx *sql.Tx,
	row documentTrashRow,
) (bool, error) {
	if knowledgePrivate(row.Visibility) {
		return true, nil
	}
	if row.KnowledgeBaseID == "" {
		return false, nil
	}
	var visibility string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(visibility, 'public') FROM knowledge_bases WHERE id = $1`,
		row.KnowledgeBaseID).Scan(&visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, mapWriteError("load document knowledge base visibility", ctx, err)
	}
	return knowledgePrivate(visibility), nil
}

// TrashDocumentSubtree stamps a visible live document and its visible folder
// descendants and registers the root plus descendants as trash_items rows in
// one transaction. A document already in the caller's bin is an idempotent
// no-op. A missing or out-of-scope document returns ErrDocumentNotFound.
func (s *DocumentStore) TrashDocumentSubtree(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return 0, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return 0, ErrDocumentNotFound
	}
	if strings.TrimSpace(s.scope.userID) == "" {
		return 0, ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("begin trash document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := s.documentTrashSubtreeRows(ctx, tx, id, false)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		// Already trashed by this scope: converge on the existing root.
		rootScope, rootArgs := s.documentScopedPredicate(2)
		args := append([]any{id}, rootArgs...)
		var row documentTrashRow
		err := tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT d.id, COALESCE(d.title, ''), d.file_type,
				COALESCE(d.visibility, 'public'), COALESCE(d.knowledge_base_id, ''),
				COALESCE(d.parent_id, ''), COALESCE(d.file_id, ''), d.is_deleted
			FROM documents d WHERE d.id = $1 AND (%s)`, rootScope), args...).
			Scan(&row.ID, &row.Title, &row.FileType, &row.Visibility,
				&row.KnowledgeBaseID, &row.ParentID, &row.FileID, new(sql.NullBool))
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrDocumentNotFound
		}
		if err != nil {
			return 0, mapWriteError("load trashed document", ctx, err)
		}
		private, privErr := s.documentBasePrivate(ctx, tx, row)
		if privErr != nil {
			return 0, privErr
		}
		if _, regErr := registerKnowledgeRootTx(
			ctx, tx, s.scope, knowledgeTrashKindDoc, id, row.Title,
			map[string]any{"kind": row.FileType, "private": private},
			time.Now().UTC(),
		); regErr != nil {
			return 0, regErr
		}
		if err := tx.Commit(); err != nil {
			return 0, mapWriteError("commit trash document", ctx, err)
		}
		return 0, nil
	}
	root := rows[0]
	for _, row := range rows {
		if row.ID == id {
			root = row
			break
		}
	}
	stamp := time.Now().UTC()
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET is_deleted = true, deleted_at = $2
		WHERE id = ANY($1::text[])`,
		ids, stamp,
	); err != nil {
		return 0, mapWriteError("stamp documents for trash", ctx, err)
	}
	private, err := s.documentBasePrivate(ctx, tx, root)
	if err != nil {
		return 0, err
	}
	rootItemID, err := registerKnowledgeRootTx(
		ctx, tx, s.scope, knowledgeTrashKindDoc, root.ID, root.Title,
		map[string]any{
			"childCount": len(rows) - 1,
			"kind":       root.FileType,
			"private":    private,
		},
		stamp,
	)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		if row.ID == root.ID {
			continue
		}
		childPrivate, privErr := s.documentBasePrivate(ctx, tx, row)
		if privErr != nil {
			return 0, privErr
		}
		if err := registerKnowledgeChildTx(
			ctx, tx, s.scope, rootItemID, knowledgeTrashKindDoc, row.ID, row.Title,
			map[string]any{"kind": row.FileType, "private": childPrivate}, stamp,
		); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("commit trash document", ctx, err)
	}
	return int64(len(rows)), nil
}

// RestoreTrashedDocument clears the recycle-bin stamps on one document root
// and the folder descendants recorded as its children.
func (s *DocumentStore) RestoreTrashedDocument(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin restore document", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rootScope, rootArgs := s.documentScopedPredicate(2)
	args := append([]any{id}, rootArgs...)
	var (
		isDeleted sql.NullBool
		parentID  string
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT d.is_deleted, COALESCE(d.parent_id, '')
		FROM documents d WHERE d.id = $1 AND (%s)`, rootScope), args...).
		Scan(&isDeleted, &parentID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDocumentNotFound
	}
	if err != nil {
		return mapWriteError("load document for restore", ctx, err)
	}
	if !isDeleted.Valid || !isDeleted.Bool {
		return ErrDocumentNotFound
	}
	if parentID != "" {
		var parentDeleted sql.NullBool
		err := tx.QueryRowContext(ctx,
			`SELECT is_deleted FROM documents WHERE id = $1`, parentID,
		).Scan(&parentDeleted)
		if err == nil && parentDeleted.Valid && parentDeleted.Bool {
			return ErrTrashParentTrashed
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return mapWriteError("check trashed document parent", ctx, err)
		}
	}
	rootItemID, children, err := knowledgeRegistryRootID(
		ctx, tx, knowledgeTrashKindDoc, id,
	)
	if err != nil {
		return err
	}
	restoreIDs := append([]string{id}, children...)
	scopeSQL, scopeArgs := s.scope.predicate(2)
	updateArgs := make([]any, 0, 1+len(scopeArgs))
	updateArgs = append(updateArgs, restoreIDs)
	updateArgs = append(updateArgs, scopeArgs...)
	updated, err := queryStringColumnTx(ctx, tx, "restore documents",
		fmt.Sprintf(`
			UPDATE documents SET is_deleted = NULL, deleted_at = NULL
			WHERE id = ANY($1::text[]) AND (%s)
			RETURNING id`, scopeSQL), updateArgs...)
	if err != nil {
		return mapWriteError("restore documents", ctx, err)
	}
	foundRoot := false
	for _, updatedID := range updated {
		if updatedID == id {
			foundRoot = true
			break
		}
	}
	if !foundRoot {
		return ErrDocumentNotFound
	}
	if rootItemID != "" {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM trash_items WHERE id = $1::uuid`, rootItemID,
		); err != nil {
			return mapWriteError("delete document trash root", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit restore document", ctx, err)
	}
	return nil
}

// PurgeTrashedDocument permanently deletes a trashed document subtree, its
// backing files/chunks/mirror documents/global_files/objects via the existing
// DocumentStore purge cascade, and cleans the matching registry rows.
func (s *DocumentStore) PurgeTrashedDocument(
	ctx context.Context,
	id string,
	options ...DocumentDeleteOptions,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return err
	}
	rootScope, rootArgs := s.documentScopedPredicate(2)
	args := append([]any{id}, rootArgs...)
	var trashed bool
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(d.is_deleted, false)
		FROM documents d WHERE d.id = $1 AND (%s)`, rootScope), args...).Scan(&trashed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDocumentNotFound
	}
	if err != nil {
		return mapWriteError("load trashed document for purge", ctx, err)
	}
	if !trashed {
		return ErrDocumentNotFound
	}
	rows, err := s.documentTrashSubtreeRows(ctx, s.db, id, true)
	if err != nil {
		return err
	}
	docIDs := make([]string, 0, len(rows))
	folderIDs := make([]string, 0)
	fileIDs := make([]string, 0)
	fileSeen := make(map[string]struct{})
	for _, row := range rows {
		docIDs = append(docIDs, row.ID)
		if row.FileType == DocumentFolderFileType {
			folderIDs = append(folderIDs, row.ID)
		}
		if row.FileID != "" {
			if _, ok := fileSeen[row.FileID]; !ok {
				fileSeen[row.FileID] = struct{}{}
				fileIDs = append(fileIDs, row.FileID)
			}
		}
	}
	if len(folderIDs) > 0 {
		fileScope, fileScopeArgs := documentFileDeleteScope(s.scope).predicate(2)
		fileArgs := append([]any{folderIDs}, fileScopeArgs...)
		anchored, queryErr := queryStringColumnDB(ctx, s.db, fmt.Sprintf(`
			SELECT id FROM files WHERE parent_id = ANY($1::text[]) AND (%s)`,
			fileScope), fileArgs...)
		if queryErr != nil {
			return mapWriteError("collect document folder files for purge", ctx, queryErr)
		}
		for _, fileID := range anchored {
			if _, ok := fileSeen[fileID]; !ok {
				fileSeen[fileID] = struct{}{}
				fileIDs = append(fileIDs, fileID)
			}
		}
	}
	if _, err := s.PurgeSubtree(ctx, id, options...); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin clean document trash rows", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if len(docIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM trash_items
			WHERE resource_type = $1 AND resource_id = ANY($2::text[])
				AND NOT EXISTS (
					SELECT 1 FROM documents d WHERE d.id = trash_items.resource_id
				)`,
			knowledgeTrashKindDoc, docIDs,
		); err != nil {
			return mapWriteError("delete document trash rows", ctx, err)
		}
	}
	if len(fileIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM trash_items
			WHERE resource_type = $1 AND resource_id = ANY($2::text[])
				AND NOT EXISTS (
					SELECT 1 FROM files f WHERE f.id = trash_items.resource_id
				)`,
			knowledgeTrashKindFile, fileIDs,
		); err != nil {
			return mapWriteError("delete document file trash rows", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit clean document trash rows", ctx, err)
	}
	return nil
}

func queryStringColumnDB(
	ctx context.Context,
	db *sql.DB,
	query string,
	args ...any,
) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanStringColumn(rows)
}

// TrashFiles soft-deletes visible live ordinary files and registers each root
// in trash_items in one transaction. Already-trashed files keep their existing
// root; missing or out-of-scope files return ErrFileNotFound.
func (s *FileWriteStore) TrashFiles(ctx context.Context, ids []string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return err
	}
	if strings.TrimSpace(s.scope.userID) == "" {
		return ErrInvalidInput
	}
	unique := uniqueNonEmptyStrings(ids)
	if len(unique) == 0 {
		return ErrFileNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin trash files", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scope.predicate(2)
	accessSQL, accessArgs := fileAccessPredicate(2+len(scopeArgs), s.accessScope)
	args := make([]any, 0, 1+len(scopeArgs)+len(accessArgs))
	args = append(args, unique)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, name, file_type, size, COALESCE(visibility, 'public')
		FROM files
		WHERE id = ANY($1::text[]) AND (%s) AND (%s) AND is_deleted IS NOT TRUE
		ORDER BY id
		FOR UPDATE`, scopeSQL, accessSQL), args...)
	if err != nil {
		return mapWriteError("load files for trash", ctx, err)
	}
	type fileTrashRow struct {
		ID         string
		Name       string
		FileType   string
		Size       int64
		Visibility string
	}
	found := make([]fileTrashRow, 0)
	foundSet := make(map[string]struct{})
	for rows.Next() {
		var row fileTrashRow
		if scanErr := rows.Scan(&row.ID, &row.Name, &row.FileType, &row.Size, &row.Visibility); scanErr != nil {
			_ = rows.Close()
			return mapWriteError("scan files for trash", ctx, scanErr)
		}
		found = append(found, row)
		foundSet[row.ID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapWriteError("iterate files for trash", ctx, err)
	}
	_ = rows.Close()

	for _, id := range unique {
		if _, ok := foundSet[id]; ok {
			continue
		}
		exists, existsErr := knowledgeTrashRootExists(ctx, tx, knowledgeTrashKindFile, id)
		if existsErr != nil {
			return existsErr
		}
		if !exists {
			return ErrFileNotFound
		}
	}
	if len(found) == 0 {
		return tx.Commit()
	}
	stamp := s.clock().UTC()
	foundIDs := make([]string, 0, len(found))
	for _, row := range found {
		foundIDs = append(foundIDs, row.ID)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE files SET is_deleted = true, deleted_at = $2
		WHERE id = ANY($1::text[])`, foundIDs, stamp,
	); err != nil {
		return mapWriteError("stamp files for trash", ctx, err)
	}
	for _, row := range found {
		if _, err := registerKnowledgeRootTx(
			ctx, tx, s.scope, knowledgeTrashKindFile, row.ID, row.Name,
			map[string]any{
				"kind":    row.FileType,
				"private": knowledgePrivate(row.Visibility),
				"size":    row.Size,
			},
			stamp,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit trash files", ctx, err)
	}
	return nil
}

// RestoreTrashedFile clears the recycle-bin stamps on one trashed file and
// removes its registry root.
func (s *FileWriteStore) RestoreTrashedFile(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin restore file", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.scope.predicate(2)
	accessSQL, accessArgs := fileAccessPredicate(2+len(scopeArgs), s.accessScope)
	args := make([]any, 0, 1+len(scopeArgs)+len(accessArgs))
	args = append(args, id)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	var (
		isDeleted sql.NullBool
		parentID  string
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT is_deleted, COALESCE(parent_id, '')
		FROM files WHERE id = $1 AND (%s) AND (%s)`, scopeSQL, accessSQL), args...).
		Scan(&isDeleted, &parentID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFileNotFound
	}
	if err != nil {
		return mapWriteError("load file for restore", ctx, err)
	}
	if !isDeleted.Valid || !isDeleted.Bool {
		return ErrFileNotFound
	}
	if parentID != "" {
		var parentDeleted sql.NullBool
		err := tx.QueryRowContext(ctx,
			`SELECT is_deleted FROM files WHERE id = $1`, parentID,
		).Scan(&parentDeleted)
		if err == nil && parentDeleted.Valid && parentDeleted.Bool {
			return ErrTrashParentTrashed
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return mapWriteError("check trashed file parent", ctx, err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		UPDATE files SET is_deleted = NULL, deleted_at = NULL
		WHERE id = $1 AND (%s) AND (%s)`, scopeSQL, accessSQL), args...); err != nil {
		return mapWriteError("restore file", ctx, err)
	}
	if err := deleteKnowledgeTrashRootTx(ctx, tx, knowledgeTrashKindFile, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit restore file", ctx, err)
	}
	return nil
}

// PurgeTrashedFile hard-deletes one trashed file using the existing
// FileWriteStore cascade (chunks, mirror documents, async tasks, global_files
// and stored objects) and removes its registry root.
func (s *FileWriteStore) PurgeTrashedFile(
	ctx context.Context,
	id string,
	options ...FileHardDeleteOptions,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := s.validateAccessScope(); err != nil {
		return err
	}
	scopeSQL, scopeArgs := s.scope.predicate(2)
	accessSQL, accessArgs := fileAccessPredicate(2+len(scopeArgs), s.accessScope)
	args := make([]any, 0, 1+len(scopeArgs)+len(accessArgs))
	args = append(args, id)
	args = append(args, scopeArgs...)
	args = append(args, accessArgs...)
	var trashed bool
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(is_deleted, false)
		FROM files WHERE id = $1 AND (%s) AND (%s)`, scopeSQL, accessSQL), args...).Scan(&trashed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFileNotFound
	}
	if err != nil {
		return mapWriteError("load trashed file for purge", ctx, err)
	}
	if !trashed {
		return ErrFileNotFound
	}
	opts := firstFileHardDeleteOptions(options)
	opts.IncludeTrashed = true
	if _, err := s.HardDeleteFiles(ctx, []string{id}, opts); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin clean file trash rows", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteKnowledgeTrashRootTx(ctx, tx, knowledgeTrashKindFile, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit clean file trash rows", ctx, err)
	}
	return nil
}

// TrashKnowledgeBases soft-deletes visible live knowledge bases and registers
// each root in trash_items in one transaction.
func (s *KnowledgeBaseStore) TrashKnowledgeBases(ctx context.Context, ids []string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	unique := uniqueNonEmptyStrings(ids)
	if len(unique) == 0 {
		return ErrKnowledgeBaseNotFound
	}
	scope := s.writeScope()
	if strings.TrimSpace(scope.userID) == "" {
		return ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin trash knowledge bases", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	scopeSQL, scopeArgs := scope.predicate(2)
	args := append([]any{unique}, scopeArgs...)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, name, COALESCE(visibility, 'public')
		FROM knowledge_bases
		WHERE id = ANY($1::text[]) AND (%s) AND is_deleted IS NOT TRUE
		ORDER BY id
		FOR UPDATE`, scopeSQL), args...)
	if err != nil {
		return mapWriteError("load knowledge bases for trash", ctx, err)
	}
	type kbTrashRow struct {
		ID         string
		Name       string
		Visibility string
	}
	found := make([]kbTrashRow, 0)
	foundSet := make(map[string]struct{})
	for rows.Next() {
		var row kbTrashRow
		if scanErr := rows.Scan(&row.ID, &row.Name, &row.Visibility); scanErr != nil {
			_ = rows.Close()
			return mapWriteError("scan knowledge bases for trash", ctx, scanErr)
		}
		found = append(found, row)
		foundSet[row.ID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapWriteError("iterate knowledge bases for trash", ctx, err)
	}
	_ = rows.Close()
	for _, id := range unique {
		if _, ok := foundSet[id]; ok {
			continue
		}
		exists, existsErr := knowledgeTrashRootExists(ctx, tx, knowledgeTrashKindKB, id)
		if existsErr != nil {
			return existsErr
		}
		if !exists {
			return ErrKnowledgeBaseNotFound
		}
	}
	if len(found) == 0 {
		return tx.Commit()
	}
	stamp := time.Now().UTC()
	foundIDs := make([]string, 0, len(found))
	for _, row := range found {
		foundIDs = append(foundIDs, row.ID)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE knowledge_bases SET is_deleted = true, deleted_at = $2
		WHERE id = ANY($1::text[])`, foundIDs, stamp,
	); err != nil {
		return mapWriteError("stamp knowledge bases for trash", ctx, err)
	}
	for _, row := range found {
		if _, err := registerKnowledgeRootTx(
			ctx, tx, scope, knowledgeTrashKindKB, row.ID, row.Name,
			map[string]any{"private": knowledgePrivate(row.Visibility)}, stamp,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit trash knowledge bases", ctx, err)
	}
	return nil
}

// RestoreTrashedKnowledgeBase clears the recycle-bin stamps on one knowledge
// base and removes its registry root.
func (s *KnowledgeBaseStore) RestoreTrashedKnowledgeBase(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin restore knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	scopeSQL, scopeArgs := scope.predicate(2)
	args := append([]any{id}, scopeArgs...)
	var isDeleted sql.NullBool
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT is_deleted FROM knowledge_bases WHERE id = $1 AND (%s)`, scopeSQL), args...).
		Scan(&isDeleted)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrKnowledgeBaseNotFound
	}
	if err != nil {
		return mapWriteError("load knowledge base for restore", ctx, err)
	}
	if !isDeleted.Valid || !isDeleted.Bool {
		return ErrKnowledgeBaseNotFound
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		UPDATE knowledge_bases SET is_deleted = NULL, deleted_at = NULL
		WHERE id = $1 AND (%s)`, scopeSQL), args...); err != nil {
		return mapWriteError("restore knowledge base", ctx, err)
	}
	if err := deleteKnowledgeTrashRootTx(ctx, tx, knowledgeTrashKindKB, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit restore knowledge base", ctx, err)
	}
	return nil
}

// PurgeTrashedKnowledgeBase hard-deletes one trashed knowledge base, its
// exclusive linked files (with chunks/mirror documents/global_files/objects)
// via KnowledgeBaseStore.Purge, then prunes matching registry rows.
func (s *KnowledgeBaseStore) PurgeTrashedKnowledgeBase(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	scope := s.writeScope()
	scopeSQL, scopeArgs := scope.predicate(2)
	args := append([]any{id}, scopeArgs...)
	var trashed bool
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(is_deleted, false)
		FROM knowledge_bases WHERE id = $1 AND (%s)`, scopeSQL), args...).Scan(&trashed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrKnowledgeBaseNotFound
	}
	if err != nil {
		return mapWriteError("load trashed knowledge base for purge", ctx, err)
	}
	if !trashed {
		return ErrKnowledgeBaseNotFound
	}
	if _, err := s.Purge(ctx, id); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError("begin clean knowledge base trash rows", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteKnowledgeTrashRootTx(ctx, tx, knowledgeTrashKindKB, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items
		WHERE resource_type = 'file' AND root_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM files f WHERE f.id = trash_items.resource_id)`,
	); err != nil {
		return mapWriteError("prune orphan file trash rows", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError("commit clean knowledge base trash rows", ctx, err)
	}
	return nil
}
