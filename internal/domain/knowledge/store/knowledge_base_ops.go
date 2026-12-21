package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// SetVisibility flips a knowledge base's visibility inside the caller's
// ownership scope and reconciles the creator-owned files and documents linked
// to it, mirroring KnowledgeBaseModel.setVisibility:
//   - the knowledge base row is only looked up/updated when the caller is its
//     creator and the row is live in the caller's read scope;
//   - when the stored visibility already matches, the row is left untouched
//     (updated_at is not bumped) but the content reconciliation still runs;
//   - linked files and matching documents owned by the caller move with the
//     library; foreign-owned rows are left untouched.
//
// The boolean result is true when the knowledge base row itself changed
// (matching the baseline `returning({ id })` row set).
func (s *KnowledgeBaseStore) SetVisibility(
	ctx context.Context,
	id string,
	visibility string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if visibility != "private" && visibility != "public" {
		return false, fmt.Errorf("%w: visibility must be private or public", ErrInvalidInput)
	}

	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWriteError("set knowledge base visibility", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := scope.predicate(2)
	callerPlaceholder := 2 + len(scopeArgs)
	findArgs := make([]any, 0, len(scopeArgs)+2)
	findArgs = append(findArgs, id)
	findArgs = append(findArgs, scopeArgs...)
	findArgs = append(findArgs, scope.userID)
	findQuery := fmt.Sprintf(
		`SELECT visibility
		 FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND user_id = $%d
			AND is_deleted IS NOT TRUE
		 LIMIT 1
		 FOR UPDATE`,
		scopeSQL, callerPlaceholder,
	)
	var previousVisibility sql.NullString
	err = tx.QueryRowContext(ctx, findQuery, findArgs...).Scan(&previousVisibility)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError("find knowledge base for visibility", ctx, err)
	}

	now := time.Now().UTC()
	changed := !previousVisibility.Valid || previousVisibility.String != visibility
	if changed {
		updateQuery := `UPDATE knowledge_bases
			SET updated_at = $2, visibility = $3
			WHERE id = $1
				AND user_id = $4
				AND visibility IS NOT DISTINCT FROM $5
				AND is_deleted IS NOT TRUE`
		var previousArg any
		if previousVisibility.Valid {
			previousArg = previousVisibility.String
		}
		if _, updateErr := tx.ExecContext(
			ctx, updateQuery, id, now, visibility, scope.userID, previousArg,
		); updateErr != nil {
			return false, mapWriteError("set knowledge base visibility", ctx, updateErr)
		}
		if outboxErr := enqueueFtsOutboxIDsTx(
			ctx, tx, KnowledgeBaseFtsOutboxEntity, []string{id}, queue.OutboxPriorityDestructive,
		); outboxErr != nil {
			return false, outboxErr
		}
	}

	linkedFileIDs, err := queryStringColumnTx(
		ctx, tx, "list knowledge base linked files",
		`SELECT file_id FROM knowledge_base_files
		 WHERE knowledge_base_id = $1
		 ORDER BY file_id`,
		id,
	)
	if err != nil {
		return false, err
	}

	if err := s.syncKnowledgeBaseVisibilityTx(
		ctx, tx, scope, id, visibility, now, linkedFileIDs,
	); err != nil {
		return false, err
	}

	if err := tx.Commit(); err != nil {
		return false, mapWriteError("set knowledge base visibility", ctx, err)
	}
	return changed, nil
}

// syncKnowledgeBaseVisibilityTx moves creator-owned linked files and matching
// documents to a knowledge base's visibility. It mirrors the two UPDATE
// statements in KnowledgeBaseModel.setVisibility: files also get updated_at,
// documents only change visibility.
func (s *KnowledgeBaseStore) syncKnowledgeBaseVisibilityTx(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	knowledgeBaseID string,
	visibility string,
	now time.Time,
	linkedFileIDs []string,
) error {
	var changedFileIDs []string
	if len(linkedFileIDs) > 0 {
		filePlaceholders := placeholderList(3, len(linkedFileIDs))
		callerPlaceholder := 3 + len(linkedFileIDs)
		fileScopeSQL, fileScopeArgs := scope.buildPredicate(
			callerPlaceholder+1, "files.user_id", "files.workspace_id", "",
		)
		fileArgs := make([]any, 0, 3+len(linkedFileIDs)+len(fileScopeArgs))
		fileArgs = append(fileArgs, visibility, now)
		for _, fileID := range linkedFileIDs {
			fileArgs = append(fileArgs, fileID)
		}
		fileArgs = append(fileArgs, scope.userID)
		fileArgs = append(fileArgs, fileScopeArgs...)
		fileQuery := fmt.Sprintf(
			`UPDATE files
			 SET visibility = $1, updated_at = $2
			 WHERE id IN (%s)
				AND user_id = $%d
				AND (%s)
				AND is_deleted IS NOT TRUE
			 RETURNING id`,
			filePlaceholders, callerPlaceholder, fileScopeSQL,
		)
		rows, err := tx.QueryContext(ctx, fileQuery, fileArgs...)
		if err != nil {
			return mapWriteError("sync knowledge base file visibility", ctx, err)
		}
		for rows.Next() {
			var fileID string
			if scanErr := rows.Scan(&fileID); scanErr != nil {
				_ = rows.Close()
				return mapWriteError("sync knowledge base file visibility", ctx, scanErr)
			}
			changedFileIDs = append(changedFileIDs, fileID)
		}
		if iterErr := rows.Err(); iterErr != nil {
			_ = rows.Close()
			return mapWriteError("sync knowledge base file visibility", ctx, iterErr)
		}
		if closeErr := rows.Close(); closeErr != nil {
			return mapWriteError("sync knowledge base file visibility", ctx, closeErr)
		}
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, FileFtsOutboxEntity, changedFileIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return err
	}

	callerPlaceholder := 2 + len(linkedFileIDs)
	kbPlaceholder := callerPlaceholder + 1
	documentScopeSQL, documentScopeArgs := scope.buildPredicate(
		kbPlaceholder+1, "documents.user_id", "documents.workspace_id", "",
	)
	documentArgs := make([]any, 0, 3+len(linkedFileIDs)+len(documentScopeArgs))
	documentArgs = append(documentArgs, visibility)
	for _, fileID := range linkedFileIDs {
		documentArgs = append(documentArgs, fileID)
	}
	documentArgs = append(documentArgs, scope.userID, knowledgeBaseID)
	documentArgs = append(documentArgs, documentScopeArgs...)
	var linkClause string
	if len(linkedFileIDs) > 0 {
		linkClause = fmt.Sprintf(
			"knowledge_base_id = $%d OR file_id IN (%s)",
			kbPlaceholder, placeholderList(2, len(linkedFileIDs)),
		)
	} else {
		linkClause = fmt.Sprintf("knowledge_base_id = $%d", kbPlaceholder)
	}
	documentQuery := fmt.Sprintf(
		`UPDATE documents
		 SET visibility = $1
		 WHERE (%s)
			AND user_id = $%d
			AND (%s)
			AND is_deleted IS NOT TRUE
		 RETURNING id`,
		linkClause, callerPlaceholder, documentScopeSQL,
	)

	var changedDocumentIDs []string
	rows, err := tx.QueryContext(ctx, documentQuery, documentArgs...)
	if err != nil {
		return mapWriteError("sync knowledge base document visibility", ctx, err)
	}
	for rows.Next() {
		var documentID string
		if scanErr := rows.Scan(&documentID); scanErr != nil {
			_ = rows.Close()
			return mapWriteError("sync knowledge base document visibility", ctx, scanErr)
		}
		changedDocumentIDs = append(changedDocumentIDs, documentID)
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return mapWriteError("sync knowledge base document visibility", ctx, iterErr)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return mapWriteError("sync knowledge base document visibility", ctx, closeErr)
	}
	return enqueueFtsOutboxIDsTx(
		ctx, tx, DocumentFtsOutboxEntity, changedDocumentIDs, queue.OutboxPriorityDestructive,
	)
}

// TransferTo rehomes a knowledge base, its file links and every cascaded file
// and document row to targetWorkspaceID/targetUserId, mirroring
// KnowledgeBaseModel.transferTo:
//   - targetWorkspaceID nil (or blank) selects personal scope; a workspace
//     destination applies targetVisibility when supplied;
//   - the name is made unique inside the destination scope by appending
//     " (n)" when needed;
//   - linked knowledge_base_files, files and documents (by knowledge_base_id
//     or linked file_id) all move with the library;
//   - a non-nil targetWorkspaceID must exist (ErrTargetWorkspaceNotFound maps
//     to Connect NotFound instead of the old generic Internal).
//
// The caller is responsible for authorization and resource_permissions
// reconciliation; this method only performs the scoped data move in one
// transaction.
func (s *KnowledgeBaseStore) TransferTo(
	ctx context.Context,
	id string,
	targetWorkspaceID *string,
	targetUserID string,
	targetVisibility *string,
) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return "", fmt.Errorf("%w: target user is required", ErrInvalidInput)
	}
	targetWorkspaceID = normalizeOptionalWorkspaceID(targetWorkspaceID)
	if targetVisibility != nil && *targetVisibility != "private" && *targetVisibility != "public" {
		return "", fmt.Errorf("%w: target visibility must be private or public", ErrInvalidInput)
	}

	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", mapWriteError("transfer knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	scopeSQL, scopeArgs := scope.predicate(2)
	findArgs := make([]any, 0, len(scopeArgs)+1)
	findArgs = append(findArgs, id)
	findArgs = append(findArgs, scopeArgs...)
	var (
		name       string
		visibility sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT name, visibility
		 FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
		 LIMIT 1`,
		scopeSQL,
	), findArgs...).Scan(&name, &visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: knowledge base not found", ErrNotFound)
	}
	if err != nil {
		return "", mapWriteError("find knowledge base for transfer", ctx, err)
	}
	if err := ensureTargetWorkspaceExistsTx(ctx, tx, targetWorkspaceID); err != nil {
		return "", err
	}

	fileIDs, err := queryStringColumnTx(
		ctx, tx, "list transferred knowledge base files",
		`SELECT file_id FROM knowledge_base_files
		 WHERE knowledge_base_id = $1
		 ORDER BY file_id`,
		id,
	)
	if err != nil {
		return "", err
	}

	targetName, err := resolveAvailableKnowledgeBaseNameTx(
		ctx, tx, name, targetWorkspaceID, targetUserID, id,
	)
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	setClauses := []string{
		"user_id = $2",
		"workspace_id = $3",
		"name = $4",
		"updated_at = $5",
	}
	args := []any{id, targetUserID, nullableString(targetWorkspaceID), targetName, now}
	visibilityOverride := targetWorkspaceID != nil && targetVisibility != nil
	if visibilityOverride {
		setClauses = append(setClauses, "visibility = $6")
		args = append(args, *targetVisibility)
	}
	if _, execErr := tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE knowledge_bases SET %s WHERE id = $1`, strings.Join(setClauses, ", "),
	), args...); execErr != nil {
		return "", mapWriteError("transfer knowledge base", ctx, execErr)
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, KnowledgeBaseFtsOutboxEntity, []string{id}, queue.OutboxPriorityDestructive,
	); err != nil {
		return "", err
	}

	if _, execErr := tx.ExecContext(ctx,
		`UPDATE knowledge_base_files SET user_id = $2, workspace_id = $3
		 WHERE knowledge_base_id = $1`,
		id, targetUserID, nullableString(targetWorkspaceID),
	); execErr != nil {
		return "", mapWriteError("transfer knowledge base files", ctx, execErr)
	}
	if len(fileIDs) > 0 {
		if err := enqueueKnowledgeBaseFilesFanoutTx(ctx, tx, fileIDs); err != nil {
			return "", err
		}
		fileVisibility := targetVisibility
		if !visibilityOverride {
			fileVisibility = nil
		}
		if err := updateKnowledgeBaseContentOwnershipTx(
			ctx, tx, "files", fileIDs, targetUserID, targetWorkspaceID, fileVisibility, true, now,
		); err != nil {
			return "", err
		}
	}
	// Documents are matched by knowledge_base_id or any linked file id and
	// never get a new updated_at in the baseline transfer.
	if err := updateTransferredDocumentsTx(
		ctx, tx, id, fileIDs, targetUserID, targetWorkspaceID, targetVisibility, visibilityOverride,
	); err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", mapWriteError("transfer knowledge base", ctx, err)
	}
	return id, nil
}

func updateKnowledgeBaseContentOwnershipTx(
	ctx context.Context,
	tx *sql.Tx,
	table string,
	ids []string,
	targetUserID string,
	targetWorkspaceID *string,
	targetVisibility *string,
	touchUpdatedAt bool,
	now time.Time,
) error {
	if len(ids) == 0 {
		return nil
	}
	sets := []string{"user_id = $1", "workspace_id = $2"}
	args := []any{targetUserID, nullableString(targetWorkspaceID)}
	if targetVisibility != nil {
		args = append(args, *targetVisibility)
		sets = append(sets, fmt.Sprintf("visibility = $%d", len(args)))
	}
	if touchUpdatedAt {
		args = append(args, now)
		sets = append(sets, fmt.Sprintf("updated_at = $%d", len(args)))
	}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		args = append(args, id)
		placeholders[i] = fmt.Sprintf("$%d", len(args))
	}
	query := fmt.Sprintf(
		`UPDATE %s SET %s WHERE id IN (%s) RETURNING id`,
		table, strings.Join(sets, ", "), strings.Join(placeholders, ", "),
	)
	updated, err := queryStringColumnTx(ctx, tx, "transfer knowledge base "+table, query, args...)
	if err != nil {
		return err
	}
	entity := FileFtsOutboxEntity
	if table == "documents" {
		entity = DocumentFtsOutboxEntity
	}
	return enqueueFtsOutboxIDsTx(
		ctx, tx, entity, updated, queue.OutboxPriorityDestructive,
	)
}

func updateTransferredDocumentsTx(
	ctx context.Context,
	tx *sql.Tx,
	knowledgeBaseID string,
	fileIDs []string,
	targetUserID string,
	targetWorkspaceID *string,
	targetVisibility *string,
	visibilityOverride bool,
) error {
	sets := []string{"user_id = $2", "workspace_id = $3"}
	args := []any{knowledgeBaseID, targetUserID, nullableString(targetWorkspaceID)}
	if visibilityOverride && targetVisibility != nil {
		args = append(args, *targetVisibility)
		sets = append(sets, fmt.Sprintf("visibility = $%d", len(args)))
	}
	conditions := []string{fmt.Sprintf("knowledge_base_id = $1")}
	if len(fileIDs) > 0 {
		placeholders := make([]string, len(fileIDs))
		for i, fileID := range fileIDs {
			args = append(args, fileID)
			placeholders[i] = fmt.Sprintf("$%d", len(args))
		}
		conditions = append(conditions, fmt.Sprintf("file_id IN (%s)", strings.Join(placeholders, ", ")))
	}
	query := fmt.Sprintf(
		`UPDATE documents SET %s WHERE %s RETURNING id`,
		strings.Join(sets, ", "), strings.Join(conditions, " OR "),
	)
	updated, err := queryStringColumnTx(
		ctx, tx, "transfer knowledge base documents", query, args...,
	)
	if err != nil {
		return err
	}
	return enqueueFtsOutboxIDsTx(
		ctx, tx, DocumentFtsOutboxEntity, updated, queue.OutboxPriorityDestructive,
	)
}

// ensureTargetWorkspaceExistsTx mirrors the baseline FK check on
// knowledge_bases.workspace_id, returning a typed NotFound-mapped error before
// any write when the destination workspace does not exist. Personal destinations
// (nil targetWorkspaceID) are always valid.
func ensureTargetWorkspaceExistsTx(
	ctx context.Context,
	tx *sql.Tx,
	targetWorkspaceID *string,
) error {
	if targetWorkspaceID == nil {
		return nil
	}
	var exists bool
	if err := tx.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM workspaces WHERE id = $1)`,
		*targetWorkspaceID,
	).Scan(&exists); err != nil {
		return mapWriteError("check target workspace", ctx, err)
	}
	if !exists {
		return ErrTargetWorkspaceNotFound
	}
	return nil
}

// CopyToWorkspace duplicates a knowledge base, its linked files and its
// documents into targetWorkspaceID/targetUserId, mirroring
// KnowledgeBaseModel.copyToWorkspace. The new knowledge base, files and
// documents are created in one transaction; document parents are remapped to
// the copied ids, file-backed documents point at the copied files, and copied
// metadata records `duplicatedFrom` with the source id.
//
// Document selection intentionally mirrors copyToWorkspace: every row matching
// knowledge_base_id or a linked file_id is copied, including soft-deleted
// documents (no is_deleted filter), and the copied rows are created live
// because the insert omits the soft-delete columns. A non-nil targetWorkspaceID
// must exist; missing targets return ErrTargetWorkspaceNotFound.
func (s *KnowledgeBaseStore) CopyToWorkspace(
	ctx context.Context,
	id string,
	targetWorkspaceID *string,
	targetUserID string,
	targetVisibility *string,
) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return "", fmt.Errorf("%w: target user is required", ErrInvalidInput)
	}
	targetWorkspaceID = normalizeOptionalWorkspaceID(targetWorkspaceID)
	if targetVisibility != nil && *targetVisibility != "private" && *targetVisibility != "public" {
		return "", fmt.Errorf("%w: target visibility must be private or public", ErrInvalidInput)
	}

	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", mapWriteError("copy knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := scope.predicate(2)
	findArgs := make([]any, 0, len(scopeArgs)+1)
	findArgs = append(findArgs, id)
	findArgs = append(findArgs, scopeArgs...)
	var (
		name        string
		description sql.NullString
		avatar      sql.NullString
		kbType      sql.NullString
		isPublic    sql.NullBool
		settingsRaw []byte
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT name, description, avatar, type, is_public, settings
		 FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
		 LIMIT 1`,
		scopeSQL,
	), findArgs...).Scan(&name, &description, &avatar, &kbType, &isPublic, &settingsRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: knowledge base not found", ErrNotFound)
	}
	if err != nil {
		return "", mapWriteError("find knowledge base for copy", ctx, err)
	}
	if err := ensureTargetWorkspaceExistsTx(ctx, tx, targetWorkspaceID); err != nil {
		return "", err
	}

	targetName, err := resolveAvailableKnowledgeBaseNameTx(
		ctx, tx, name, targetWorkspaceID, targetUserID, "",
	)
	if err != nil {
		return "", err
	}

	newKBID, err := kernel.NewPrefixedID(kernel.NamespaceKnowledgeBases)
	if err != nil {
		return "", mapWriteError("generate copied knowledge base id", ctx, err)
	}
	newKBIDValue := newKBID.String()

	visibilityOverride := targetWorkspaceID != nil && targetVisibility != nil
	visibility := "public"
	if visibilityOverride {
		visibility = *targetVisibility
	}
	var (
		descriptionArg any
		avatarArg      any
		typeArg        any
		isPublicArg    any
		settingsArg    any
	)
	if description.Valid {
		descriptionArg = description.String
	}
	if avatar.Valid {
		avatarArg = avatar.String
	}
	if kbType.Valid {
		typeArg = kbType.String
	}
	if isPublic.Valid {
		isPublicArg = isPublic.Bool
	}
	if len(settingsRaw) > 0 {
		settingsArg = string(settingsRaw)
	}
	if _, insertErr := tx.ExecContext(ctx,
		`INSERT INTO knowledge_bases
			(id, name, description, avatar, type, user_id, is_public, settings,
			 workspace_id, visibility)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		newKBIDValue, targetName, descriptionArg, avatarArg, typeArg,
		targetUserID, isPublicArg, settingsArg,
		nullableString(targetWorkspaceID), visibility,
	); insertErr != nil {
		return "", mapWriteError("insert copied knowledge base", ctx, insertErr)
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, KnowledgeBaseFtsOutboxEntity, []string{newKBIDValue}, queue.OutboxPriorityDefault,
	); err != nil {
		return "", err
	}

	fileIDs, err := queryStringColumnTx(
		ctx, tx, "list copied knowledge base files",
		`SELECT file_id FROM knowledge_base_files
		 WHERE knowledge_base_id = $1
		 ORDER BY file_id`,
		id,
	)
	if err != nil {
		return "", err
	}

	sourceDocuments, err := listKnowledgeBaseDocumentsForCopyTx(ctx, tx, id, fileIDs)
	if err != nil {
		return "", err
	}
	documentIDMap, err := copyKnowledgeBaseDocumentsTx(
		ctx, tx, sourceDocuments, id, newKBIDValue,
		targetUserID, targetWorkspaceID, visibility,
	)
	if err != nil {
		return "", err
	}

	fileIDMap, _, err := copyKnowledgeBaseFilesTx(
		ctx, tx, fileIDs, documentIDMap,
		targetUserID, targetWorkspaceID, visibility,
	)
	if err != nil {
		return "", err
	}
	copiedDocumentIDs := make([]string, 0, len(documentIDMap))
	for _, copiedID := range documentIDMap {
		copiedDocumentIDs = append(copiedDocumentIDs, copiedID)
	}

	if len(fileIDs) > 0 {
		links := make([]string, 0, len(fileIDs))
		linkArgs := make([]any, 0, len(fileIDs)*4)
		for _, fileID := range fileIDs {
			copiedFileID, ok := fileIDMap[fileID]
			if !ok {
				continue
			}
			base := len(linkArgs)
			links = append(links, fmt.Sprintf("($%d, $%d, $%d, $%d)",
				base+1, base+2, base+3, base+4))
			linkArgs = append(linkArgs, newKBIDValue, copiedFileID, targetUserID, nullableString(targetWorkspaceID))
		}
		if len(links) > 0 {
			if _, insertErr := tx.ExecContext(ctx, fmt.Sprintf(
				`INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
				 VALUES %s`,
				strings.Join(links, ", "),
			), linkArgs...); insertErr != nil {
				return "", mapWriteError("copy knowledge base file links", ctx, insertErr)
			}
		}
	}

	for _, document := range sourceDocuments {
		if document.FileID == "" {
			continue
		}
		copiedDocumentID, ok := documentIDMap[document.ID]
		if !ok {
			continue
		}
		copiedFileID, ok := fileIDMap[document.FileID]
		if !ok {
			continue
		}
		if _, execErr := tx.ExecContext(ctx,
			`UPDATE documents SET file_id = $1 WHERE id = $2`,
			copiedFileID, copiedDocumentID,
		); execErr != nil {
			return "", mapWriteError("relink copied knowledge base documents", ctx, execErr)
		}
	}
	if len(copiedDocumentIDs) > 0 {
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, DocumentFtsOutboxEntity, copiedDocumentIDs, queue.OutboxPriorityDefault,
		); err != nil {
			return "", err
		}
	}

	if err := tx.Commit(); err != nil {
		return "", mapWriteError("copy knowledge base", ctx, err)
	}
	return newKBIDValue, nil
}

func listKnowledgeBaseDocumentsForCopyTx(
	ctx context.Context,
	tx *sql.Tx,
	knowledgeBaseID string,
	fileIDs []string,
) ([]*DocumentRecord, error) {
	// The baseline copyToWorkspace predicate selects by knowledge_base_id or
	// linked file_id and deliberately has no is_deleted filter; soft-deleted
	// documents are copied and the inserted copies are live.
	args := []any{knowledgeBaseID}
	condition := "knowledge_base_id = $1"
	if len(fileIDs) > 0 {
		placeholders := make([]string, len(fileIDs))
		for i, fileID := range fileIDs {
			args = append(args, fileID)
			placeholders[i] = fmt.Sprintf("$%d", len(args))
		}
		condition += fmt.Sprintf(" OR file_id IN (%s)", strings.Join(placeholders, ", "))
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM documents WHERE %s ORDER BY id`,
		documentFullColumns, condition,
	), args...)
	if err != nil {
		return nil, mapWriteError("list knowledge base documents for copy", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	var documents []*DocumentRecord
	for rows.Next() {
		rec, scanErr := scanDocumentFull(rows)
		if scanErr != nil {
			return nil, mapWriteError("scan knowledge base document for copy", ctx, scanErr)
		}
		if rec != nil {
			documents = append(documents, rec)
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		return nil, mapWriteError("iterate knowledge base documents for copy", ctx, iterErr)
	}
	return documents, nil
}

func copyKnowledgeBaseDocumentsTx(
	ctx context.Context,
	tx *sql.Tx,
	sourceDocuments []*DocumentRecord,
	sourceKnowledgeBaseID string,
	copiedKnowledgeBaseID string,
	targetUserID string,
	targetWorkspaceID *string,
	visibility string,
) (map[string]string, error) {
	documentIDMap := make(map[string]string, len(sourceDocuments))
	sourceIDs := make(map[string]struct{}, len(sourceDocuments))
	for _, document := range sourceDocuments {
		sourceIDs[document.ID] = struct{}{}
	}
	pending := append([]*DocumentRecord(nil), sourceDocuments...)

	for len(pending) > 0 {
		ready := make([]*DocumentRecord, 0, len(pending))
		for _, document := range pending {
			if document.ParentID == "" {
				ready = append(ready, document)
				continue
			}
			if _, inSource := sourceIDs[document.ParentID]; !inSource {
				ready = append(ready, document)
				continue
			}
			if _, copied := documentIDMap[document.ParentID]; copied {
				ready = append(ready, document)
			}
		}
		documentsToCopy := ready
		if len(documentsToCopy) == 0 {
			documentsToCopy = pending
		}

		for _, document := range documentsToCopy {
			newID, err := kernel.NewPrefixedIDSize(kernel.NamespaceDocuments, 16)
			if err != nil {
				return nil, mapWriteError("generate copied document id", ctx, err)
			}
			copiedID := newID.String()

			var parentArg any
			if mapped, ok := documentIDMap[document.ParentID]; ok && document.ParentID != "" {
				parentArg = mapped
			}
			var kbArg any
			switch {
			case document.KnowledgeBaseID == sourceKnowledgeBaseID:
				kbArg = copiedKnowledgeBaseID
			case document.KnowledgeBaseID != "":
				kbArg = document.KnowledgeBaseID
			}
			metadata := copyMetadataWithDuplicatedFrom(document.Metadata, document.ID)
			metadataArg, err := encodeJSONArg("metadata", metadata)
			if err != nil {
				return nil, err
			}
			editorDataArg, err := encodeJSONArg("editor_data", document.EditorData)
			if err != nil {
				return nil, err
			}
			pagesArg, err := encodeJSONArg("pages", document.Pages)
			if err != nil {
				return nil, err
			}

			if _, insertErr := tx.ExecContext(ctx,
				`INSERT INTO documents
					(id, knowledge_base_id, parent_id, file_id, file_type, user_id,
					 workspace_id, visibility, title, description, content, filename,
					 metadata, editor_data, pages, total_char_count, total_line_count,
					 source, source_type, client_id)
				 VALUES ($1, $2, $3, NULL, $4, $5, $6, $7, $8, $9, $10, $11,
					 $12, $13, $14, $15, $16, $17, $18, NULL)`,
				copiedID, kbArg, parentArg, document.FileType, targetUserID,
				nullableString(targetWorkspaceID), visibility,
				optionalTextArg(document.Title), optionalTextArg(document.Description),
				nullableString(document.Content), optionalTextArg(document.Filename),
				metadataArg, editorDataArg, pagesArg,
				document.TotalCharCount, document.TotalLineCount,
				document.Source, document.SourceType,
			); insertErr != nil {
				return nil, mapWriteError("insert copied document", ctx, insertErr)
			}
			documentIDMap[document.ID] = copiedID
		}

		copiedSourceIDs := make(map[string]struct{}, len(documentsToCopy))
		for _, document := range documentsToCopy {
			copiedSourceIDs[document.ID] = struct{}{}
		}
		remaining := make([]*DocumentRecord, 0, len(pending)-len(documentsToCopy))
		for _, document := range pending {
			if _, copied := copiedSourceIDs[document.ID]; copied {
				continue
			}
			remaining = append(remaining, document)
		}
		pending = remaining
	}
	return documentIDMap, nil
}

func copyKnowledgeBaseFilesTx(
	ctx context.Context,
	tx *sql.Tx,
	fileIDs []string,
	documentIDMap map[string]string,
	targetUserID string,
	targetWorkspaceID *string,
	visibility string,
) (map[string]string, []string, error) {
	fileIDMap := make(map[string]string, len(fileIDs))
	if len(fileIDs) == 0 {
		return fileIDMap, nil, nil
	}

	args := make([]any, 0, len(fileIDs))
	placeholders := make([]string, len(fileIDs))
	for i, fileID := range fileIDs {
		args = append(args, fileID)
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM files WHERE id IN (%s) ORDER BY id`,
		fileColumns, strings.Join(placeholders, ", "),
	), args...)
	if err != nil {
		return nil, nil, mapWriteError("list knowledge base files for copy", ctx, err)
	}
	var sourceFiles []*FileRecord
	for rows.Next() {
		rec, scanErr := scanFile(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, nil, mapWriteError("scan knowledge base file for copy", ctx, scanErr)
		}
		if rec != nil {
			sourceFiles = append(sourceFiles, rec)
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return nil, nil, mapWriteError("iterate knowledge base files for copy", ctx, iterErr)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return nil, nil, mapWriteError("iterate knowledge base files for copy", ctx, closeErr)
	}

	copiedFileIDs := make([]string, 0, len(sourceFiles))
	for _, file := range sourceFiles {
		newID, err := kernel.NewPrefixedID(kernel.NamespaceFiles)
		if err != nil {
			return nil, nil, mapWriteError("generate copied file id", ctx, err)
		}
		copiedID := newID.String()
		var parentArg any
		if mapped, ok := documentIDMap[file.ParentID]; ok && file.ParentID != "" {
			parentArg = mapped
		}
		metadata := copyMetadataWithDuplicatedFrom(file.Metadata, file.ID)
		metadataArg, err := encodeJSONArg("metadata", metadata)
		if err != nil {
			return nil, nil, err
		}
		if _, insertErr := tx.ExecContext(ctx,
			`INSERT INTO files
				(id, user_id, file_type, name, size, url, metadata,
				 file_hash, chunk_task_id, embedding_task_id, client_id,
				 source, parent_id, workspace_id, visibility)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULL, NULL, NULL,
				 $9, $10, $11, $12)`,
			copiedID, targetUserID, file.FileType, file.Name, file.Size, file.URL,
			metadataArg, optionalTextArg(file.FileHash), optionalTextArg(file.Source),
			parentArg, nullableString(targetWorkspaceID), visibility,
		); insertErr != nil {
			return nil, nil, mapWriteError("insert copied file", ctx, insertErr)
		}
		fileIDMap[file.ID] = copiedID
		copiedFileIDs = append(copiedFileIDs, copiedID)
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, FileFtsOutboxEntity, copiedFileIDs, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, nil, err
	}
	return fileIDMap, copiedFileIDs, nil
}

func copyMetadataWithDuplicatedFrom(
	metadata map[string]any,
	sourceID string,
) map[string]any {
	copied := make(map[string]any, len(metadata)+1)
	for key, value := range metadata {
		copied[key] = value
	}
	copied["duplicatedFrom"] = sourceID
	return copied
}

func resolveAvailableKnowledgeBaseNameTx(
	ctx context.Context,
	tx *sql.Tx,
	name string,
	targetWorkspaceID *string,
	targetUserID string,
	excludeID string,
) (string, error) {
	targetScope := makeReadScope(targetUserID, targetWorkspaceID, CallerAgentVisibilityPrivate)
	scopeSQL, scopeArgs := targetScope.buildPredicate(
		1, "user_id", "workspace_id", "visibility",
	)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT id, name FROM knowledge_bases
		 WHERE (%s)
			AND is_deleted IS NOT TRUE`,
		scopeSQL,
	), scopeArgs...)
	if err != nil {
		return "", mapWriteError("resolve available knowledge base name", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	existingNames := make(map[string]struct{})
	for rows.Next() {
		var existingID, existingName string
		if scanErr := rows.Scan(&existingID, &existingName); scanErr != nil {
			return "", mapWriteError("resolve available knowledge base name", ctx, scanErr)
		}
		if excludeID != "" && existingID == excludeID {
			continue
		}
		existingNames[existingName] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return "", mapWriteError("resolve available knowledge base name", ctx, err)
	}

	if _, exists := existingNames[name]; !exists {
		return name, nil
	}
	for index := 1; ; index++ {
		candidate := fmt.Sprintf("%s (%d)", name, index)
		if _, exists := existingNames[candidate]; !exists {
			return candidate, nil
		}
	}
}

func normalizeOptionalWorkspaceID(workspaceID *string) *string {
	if workspaceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*workspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func optionalTextArg(value string) any {
	if value == "" {
		return nil
	}
	return value
}
