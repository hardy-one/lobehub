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

// CreateKnowledgeBaseInput is the write payload for KnowledgeBaseStore.Create.
//
// UserID and WorkspaceID are always taken from the store scope, mirroring
// buildWorkspacePayload in packages/database/src/utils/workspace.ts. A nil
// Visibility stores the schema default 'public'; a nil IsPublic stores the
// schema default false. An empty ID generates kb_<12> like
// idGenerator('knowledgeBases') in the baseline.
type CreateKnowledgeBaseInput struct {
	ID          string
	Name        string
	Description *string
	Avatar      *string
	Type        *string
	ClientID    *string
	IsPublic    *bool
	Settings    map[string]any
	Visibility  *string
	AccessedAt  *time.Time
	CreatedAt   *time.Time
	UpdatedAt   *time.Time
	IsDeleted   *bool
	DeletedAt   *time.Time
}

// KnowledgeBaseUpdate is the patch accepted by KnowledgeBaseStore.Update.
//
// The allowed columns mirror KnowledgeBaseModel.update after destructuring:
// name, description, avatar, clientId, isPublic, settings, isDeleted,
// deletedAt, accessedAt and createdAt. ID, Type, UserID, Visibility,
// WorkspaceID and UpdatedAt are accepted for parity with
// Partial<KnowledgeBaseItem> but are always ignored; updated_at is always
// overwritten with the current time.
type KnowledgeBaseUpdate struct {
	Name        Optional[string]
	Description Optional[*string]
	Avatar      Optional[*string]
	ClientID    Optional[*string]
	IsPublic    Optional[*bool]
	Settings    Optional[map[string]any]
	IsDeleted   Optional[*bool]
	DeletedAt   Optional[*time.Time]
	AccessedAt  Optional[*time.Time]
	CreatedAt   Optional[*time.Time]

	// Stripped by the baseline update destructuring.
	ID          Optional[string]
	Type        Optional[*string]
	UserID      Optional[string]
	Visibility  Optional[string]
	WorkspaceID Optional[*string]
	UpdatedAt   Optional[time.Time]
}

// KnowledgeBaseFileRecord mirrors a full knowledge_base_files row returned by
// KnowledgeBaseModel.addFilesToKnowledgeBase.
type KnowledgeBaseFileRecord struct {
	KnowledgeBaseID string
	FileID          string
	UserID          string
	WorkspaceID     string
	CreatedAt       time.Time
}

// writeScope returns the standard ownership scope used by the baseline
// KnowledgeBaseModel writes. Those calls invoke ownership() or
// buildWorkspaceWhere without callerAgentVisibility, so the store's read-only
// CallerAgentVisibility default does not tighten writes.
func (s *KnowledgeBaseStore) writeScope() readScope {
	scope := s.scope
	if scope.kind == scopeWorkspacePublic {
		scope.kind = scopeWorkspace
	}
	return scope
}

// Create inserts a knowledge base in the store's caller/workspace scope and
// returns the complete row, mirroring KnowledgeBaseModel.create:
//   - user_id and workspace_id come from the store (buildWorkspacePayload),
//     with a blank workspace already normalized to personal (NULL);
//   - visibility defaults to 'public' unless explicitly supplied;
//   - is_public defaults to the schema default false unless supplied;
//   - id is generated as kb_<12> when omitted;
//   - settings is stored as jsonb or SQL NULL.
func (s *KnowledgeBaseStore) Create(
	ctx context.Context,
	input CreateKnowledgeBaseInput,
) (*KnowledgeBaseRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	id := input.ID
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceKnowledgeBases)
		if err != nil {
			return nil, fmt.Errorf("knowledge/store: generate knowledge base id: %w", err)
		}
		id = generated.String()
	}

	visibility := "public"
	if input.Visibility != nil {
		visibility = *input.Visibility
	}
	isPublic := false
	if input.IsPublic != nil {
		isPublic = *input.IsPublic
	}
	settingsArg, err := encodeJSONArg("settings", input.Settings)
	if err != nil {
		return nil, err
	}

	var workspaceArg any
	if s.scope.kind != scopePersonal {
		workspaceArg = s.scope.workspaceID
	}

	query := fmt.Sprintf(`INSERT INTO knowledge_bases (
		id, name, description, avatar, type, user_id, client_id, is_public, settings,
		workspace_id, visibility, is_deleted, deleted_at, accessed_at, created_at, updated_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
		COALESCE($14::timestamptz, now()),
		COALESCE($15::timestamptz, now()),
		COALESCE($16::timestamptz, now())
	) RETURNING %s`, knowledgeBaseColumns)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("create knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := scanKnowledgeBase(tx.QueryRowContext(ctx, query,
		id,
		input.Name,
		nullableString(input.Description),
		nullableString(input.Avatar),
		nullableString(input.Type),
		s.scope.userID,
		nullableString(input.ClientID),
		isPublic,
		settingsArg,
		workspaceArg,
		visibility,
		nullableBool(input.IsDeleted),
		nullableTime(input.DeletedAt),
		nullableTime(input.AccessedAt),
		nullableTime(input.CreatedAt),
		nullableTime(input.UpdatedAt),
	))
	if err != nil {
		return nil, mapWriteError("create knowledge base", ctx, err)
	}
	if rec == nil {
		return nil, &WriteError{Op: "create knowledge base", Kind: WriteErrorDatabase}
	}
	if err := enqueueFtsOutboxIDsTx(
		ctx, tx, KnowledgeBaseFtsOutboxEntity, []string{rec.ID}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("create knowledge base", ctx, err)
	}
	return rec, nil
}

// Update applies patch within the caller's ownership scope and returns the
// number of affected rows.
//
// Identity, scope and timestamp inputs (ID, Type, UserID, Visibility,
// WorkspaceID, UpdatedAt) are ignored, mirroring KnowledgeBaseModel.update.
// updated_at is always refreshed, so an empty patch still touches a visible
// row. Rows outside scope, private rows owned by another member, trashed rows
// and missing ids match nothing and return 0.
func (s *KnowledgeBaseStore) Update(
	ctx context.Context,
	id string,
	patch KnowledgeBaseUpdate,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}

	sets := make([]string, 0, 12)
	args := []any{id}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}

	if patch.Name.Set {
		add("name", patch.Name.Value)
	}
	if patch.Description.Set {
		add("description", nullableString(patch.Description.Value))
	}
	if patch.Avatar.Set {
		add("avatar", nullableString(patch.Avatar.Value))
	}
	if patch.ClientID.Set {
		add("client_id", nullableString(patch.ClientID.Value))
	}
	if patch.IsPublic.Set {
		add("is_public", nullableBool(patch.IsPublic.Value))
	}
	if patch.Settings.Set {
		encoded, err := encodeJSONArg("settings", patch.Settings.Value)
		if err != nil {
			return 0, err
		}
		add("settings", encoded)
	}
	if patch.IsDeleted.Set {
		add("is_deleted", nullableBool(patch.IsDeleted.Value))
	}
	if patch.DeletedAt.Set {
		add("deleted_at", nullableTime(patch.DeletedAt.Value))
	}
	if patch.AccessedAt.Set {
		add("accessed_at", nullableTime(patch.AccessedAt.Value))
	}
	if patch.CreatedAt.Set {
		add("created_at", nullableTime(patch.CreatedAt.Value))
	}

	// ID, Type, UserID, Visibility, WorkspaceID and UpdatedAt are stripped.
	add("updated_at", time.Now().UTC())

	scopeSQL, scopeArgs := s.writeScope().predicate(len(args) + 1)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE knowledge_bases SET %s
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE`,
		strings.Join(sets, ", "), scopeSQL,
	)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("update knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockScopeSQL, lockScopeArgs := s.writeScope().predicate(2)
	lockArgs := make([]any, 0, len(lockScopeArgs)+1)
	lockArgs = append(lockArgs, id)
	lockArgs = append(lockArgs, lockScopeArgs...)
	var oldIsPublic sql.NullBool
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT is_public FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
		 FOR UPDATE`, lockScopeSQL,
	), lockArgs...).Scan(&oldIsPublic)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, mapWriteError("update knowledge base", ctx, err)
	}

	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapWriteError("update knowledge base", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError("update knowledge base", ctx, err)
	}
	if affected > 0 {
		priority := queue.OutboxPriorityDefault
		if patch.IsPublic.Set && nullableBoolChanged(oldIsPublic, patch.IsPublic.Value) {
			priority = queue.OutboxPriorityDestructive
		}
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, KnowledgeBaseFtsOutboxEntity, []string{id}, priority,
		); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("update knowledge base", ctx, err)
	}
	return affected, nil
}

func nullableBoolChanged(previous sql.NullBool, next *bool) bool {
	if next == nil {
		return previous.Valid
	}
	return !previous.Valid || previous.Bool != *next
}

// Delete hard-deletes the knowledge base when it is inside the caller's
// ownership scope and returns the number of affected rows. Foreign-key
// cascades (knowledge_base_files delete, documents.knowledge_base_id set to
// NULL) are left to PostgreSQL, matching KnowledgeBaseModel.delete.
func (s *KnowledgeBaseStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	return s.deleteKnowledgeBases(ctx, &id)
}

// DeleteAll hard-deletes every live knowledge base in the caller's ownership
// scope and returns the number of affected rows. Trashed rows and rows outside
// scope are left untouched, mirroring KnowledgeBaseModel.deleteAll.
func (s *KnowledgeBaseStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	return s.deleteKnowledgeBases(ctx, nil)
}

func (s *KnowledgeBaseStore) deleteKnowledgeBases(ctx context.Context, onlyID *string) (int64, error) {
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
				AND is_deleted IS NOT TRUE
			 FOR UPDATE`, scopeSQL,
		)
		selectArgs = make([]any, 0, len(scopeArgs)+1)
		selectArgs = append(selectArgs, *onlyID)
		selectArgs = append(selectArgs, scopeArgs...)
	} else {
		scopeSQL, scopeArgs := scope.predicate(1)
		selectQuery = fmt.Sprintf(
			`SELECT id FROM knowledge_bases
			 WHERE (%s)
				AND is_deleted IS NOT TRUE
			 FOR UPDATE`, scopeSQL,
		)
		selectArgs = scopeArgs
	}
	kbIDs, err := queryStringColumnTx(ctx, tx, "lock knowledge bases for delete", selectQuery, selectArgs...)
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
				AND is_deleted IS NOT TRUE`,
			scopeSQL,
		), deleteArgs...)
	} else {
		scopeSQL, scopeArgs := scope.predicate(1)
		result, err = tx.ExecContext(ctx, fmt.Sprintf(
			`DELETE FROM knowledge_bases
			 WHERE (%s)
				AND is_deleted IS NOT TRUE`,
			scopeSQL,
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

func queryStringColumnTx(
	ctx context.Context,
	tx *sql.Tx,
	operation string,
	query string,
	args ...any,
) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError(operation, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	var values []string
	for rows.Next() {
		var value string
		if scanErr := rows.Scan(&value); scanErr != nil {
			return nil, mapWriteError(operation, ctx, scanErr)
		}
		values = append(values, value)
	}
	if iterErr := rows.Err(); iterErr != nil {
		return nil, mapWriteError(operation, ctx, iterErr)
	}
	return values, nil
}

// AddFilesToKnowledgeBase links files and documents to a knowledge base in the
// caller's ownership scope, mirroring KnowledgeBaseModel.addFilesToKnowledgeBase:
//   - an unknown, trashed or out-of-scope knowledge base returns an empty
//     slice without error;
//   - ids prefixed with "docs_" resolve to documents.file_id within the
//     caller's document scope and set documents.knowledge_base_id first, even
//     when no mirror file id resolves;
//   - direct file ids and resolved mirror file ids are inserted as
//     knowledge_base_files rows with the caller's user_id and the store's
//     workspace_id;
//   - in workspace mode, creator-owned files and matching documents are
//     synchronized to the knowledge base visibility, while rows owned by other
//     members are left untouched;
//   - empty file ids return an empty slice; duplicate ids and already-linked
//     files are not deduplicated or skipped and surface the primary-key
//     conflict as a WriteErrorConflict, matching the baseline INSERT.
func (s *KnowledgeBaseStore) AddFilesToKnowledgeBase(
	ctx context.Context,
	knowledgeBaseID string,
	fileIDs []string,
) ([]KnowledgeBaseFileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("add files to knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	visibility, found, err := s.knowledgeBaseVisibility(ctx, tx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	if !found {
		return []KnowledgeBaseFileRecord{}, nil
	}

	documentIDs := make([]string, 0, len(fileIDs))
	directFileIDs := make([]string, 0, len(fileIDs))
	for _, id := range fileIDs {
		if strings.HasPrefix(id, "docs_") {
			documentIDs = append(documentIDs, id)
		} else {
			directFileIDs = append(directFileIDs, id)
		}
	}
	resolvedFileIDs := append([]string{}, directFileIDs...)

	if len(documentIDs) > 0 {
		mirrorFileIDs, resolveErr := s.resolveKnowledgeBaseDocumentFileIDs(
			ctx, tx, scope, documentIDs,
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		resolvedFileIDs = append(resolvedFileIDs, mirrorFileIDs...)

		list := placeholderList(2, len(documentIDs))
		scopeSQL, scopeArgs := scope.predicate(2 + len(documentIDs))
		updateArgs := make([]any, 0, len(documentIDs)+len(scopeArgs)+1)
		updateArgs = append(updateArgs, knowledgeBaseID)
		for _, id := range documentIDs {
			updateArgs = append(updateArgs, id)
		}
		updateArgs = append(updateArgs, scopeArgs...)
		updateQuery := fmt.Sprintf(
			`UPDATE documents SET knowledge_base_id = $1
			 WHERE id IN (%s)
				AND (%s)
				AND is_deleted IS NOT TRUE
			 RETURNING id`,
			list, scopeSQL,
		)
		updatedDocumentIDs, updateErr := queryStringColumnTx(
			ctx, tx, "attach documents to knowledge base", updateQuery, updateArgs...,
		)
		if updateErr != nil {
			return nil, updateErr
		}
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, DocumentFtsOutboxEntity, updatedDocumentIDs, queue.OutboxPriorityDefault,
		); err != nil {
			return nil, err
		}
	}

	if len(resolvedFileIDs) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, mapWriteError("attach documents to knowledge base", ctx, err)
		}
		return []KnowledgeBaseFileRecord{}, nil
	}

	if scope.kind != scopePersonal {
		if syncErr := s.syncKnowledgeBaseContentVisibility(
			ctx, tx, scope, visibility, documentIDs, resolvedFileIDs,
		); syncErr != nil {
			return nil, syncErr
		}
	}

	var workspaceArg any
	if scope.kind != scopePersonal {
		workspaceArg = scope.workspaceID
	}

	values := make([]string, len(resolvedFileIDs))
	args := make([]any, 0, len(resolvedFileIDs)*4)
	for i, fileID := range resolvedFileIDs {
		base := len(args)
		values[i] = fmt.Sprintf("($%d, $%d, $%d, $%d)", base+1, base+2, base+3, base+4)
		args = append(args, knowledgeBaseID, fileID, scope.userID, workspaceArg)
	}
	query := fmt.Sprintf(
		`INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		 VALUES %s
		 RETURNING knowledge_base_id, file_id, user_id, workspace_id, created_at`,
		strings.Join(values, ", "),
	)

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("add files to knowledge base", ctx, err)
	}

	result := make([]KnowledgeBaseFileRecord, 0, len(resolvedFileIDs))
	insertedFileIDs := make([]string, 0, len(resolvedFileIDs))
	for rows.Next() {
		var (
			rec         KnowledgeBaseFileRecord
			workspaceID sql.NullString
		)
		if scanErr := rows.Scan(
			&rec.KnowledgeBaseID,
			&rec.FileID,
			&rec.UserID,
			&workspaceID,
			&rec.CreatedAt,
		); scanErr != nil {
			_ = rows.Close()
			return nil, mapWriteError("scan added knowledge base file", ctx, scanErr)
		}
		rec.WorkspaceID = workspaceID.String
		result = append(result, rec)
		insertedFileIDs = append(insertedFileIDs, rec.FileID)
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return nil, mapWriteError("add files to knowledge base", ctx, iterErr)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return nil, mapWriteError("add files to knowledge base", ctx, closeErr)
	}

	if err := enqueueKnowledgeBaseFilesFanoutTx(ctx, tx, insertedFileIDs); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("add files to knowledge base", ctx, err)
	}
	return result, nil
}

// RemoveFilesFromKnowledgeBase unlinks files and documents from a knowledge
// base within the caller's scope, mirroring
// KnowledgeBaseModel.removeFilesFromKnowledgeBase.
//
// Unlike AddFilesToKnowledgeBase, the baseline does not look up the knowledge
// base first: deletion is guarded by the knowledge_base_files scope predicate
// (personal: user_id and workspace_id IS NULL; workspace: workspace_id), and
// document.knowledge_base_id is cleared only for visible documents matching
// the given knowledge base. Empty ids return 0 without querying.
func (s *KnowledgeBaseStore) RemoveFilesFromKnowledgeBase(
	ctx context.Context,
	knowledgeBaseID string,
	ids []string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if len(ids) == 0 {
		return 0, nil
	}

	scope := s.writeScope()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("remove files from knowledge base", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	documentIDs := make([]string, 0, len(ids))
	directFileIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.HasPrefix(id, "docs_") {
			documentIDs = append(documentIDs, id)
		} else {
			directFileIDs = append(directFileIDs, id)
		}
	}
	resolvedFileIDs := append([]string{}, directFileIDs...)

	if len(documentIDs) > 0 {
		mirrorFileIDs, resolveErr := s.resolveKnowledgeBaseDocumentFileIDs(
			ctx, tx, scope, documentIDs,
		)
		if resolveErr != nil {
			return 0, resolveErr
		}
		resolvedFileIDs = append(resolvedFileIDs, mirrorFileIDs...)

		list := placeholderList(2, len(documentIDs))
		scopeStart := 2 + len(documentIDs)
		scopeSQL, scopeArgs := scope.predicate(scopeStart)
		kbPlaceholder := scopeStart + len(scopeArgs)
		updateArgs := make([]any, 0, 1+len(documentIDs)+len(scopeArgs)+1)
		updateArgs = append(updateArgs, nil)
		for _, id := range documentIDs {
			updateArgs = append(updateArgs, id)
		}
		updateArgs = append(updateArgs, scopeArgs...)
		updateArgs = append(updateArgs, knowledgeBaseID)
		updateQuery := fmt.Sprintf(
			`UPDATE documents SET knowledge_base_id = $1
			 WHERE id IN (%s)
				AND (%s)
				AND is_deleted IS NOT TRUE
				AND knowledge_base_id = $%d
			 RETURNING id`,
			list, scopeSQL, kbPlaceholder,
		)
		detachedDocumentIDs, updateErr := queryStringColumnTx(
			ctx, tx, "detach documents from knowledge base", updateQuery, updateArgs...,
		)
		if updateErr != nil {
			return 0, updateErr
		}
		if err := enqueueFtsOutboxIDsTx(
			ctx, tx, DocumentFtsOutboxEntity, detachedDocumentIDs, queue.OutboxPriorityDefault,
		); err != nil {
			return 0, err
		}
	}

	if len(resolvedFileIDs) == 0 {
		if err := tx.Commit(); err != nil {
			return 0, mapWriteError("detach documents from knowledge base", ctx, err)
		}
		return 0, nil
	}

	fileList := placeholderList(2, len(resolvedFileIDs))
	scopeSQL, scopeArgs := scope.buildPredicate(
		2+len(resolvedFileIDs),
		"user_id",
		"workspace_id",
		"",
	)
	args := make([]any, 0, 1+len(resolvedFileIDs)+len(scopeArgs))
	args = append(args, knowledgeBaseID)
	for _, id := range resolvedFileIDs {
		args = append(args, id)
	}
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`DELETE FROM knowledge_base_files
		 WHERE knowledge_base_id = $1
			AND file_id IN (%s)
			AND (%s)
		 RETURNING file_id`,
		fileList, scopeSQL,
	)

	deletedFileIDs, err := queryStringColumnTx(
		ctx, tx, "remove files from knowledge base", query, args...,
	)
	if err != nil {
		return 0, err
	}
	if len(deletedFileIDs) > 0 {
		if err := enqueueKnowledgeBaseFilesFanoutTx(ctx, tx, deletedFileIDs); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("remove files from knowledge base", ctx, err)
	}
	return int64(len(deletedFileIDs)), nil
}

func (s *KnowledgeBaseStore) knowledgeBaseVisibility(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	id string,
) (sql.NullString, bool, error) {
	scopeSQL, scopeArgs := scope.predicate(2)
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, id)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT visibility
		 FROM knowledge_bases
		 WHERE id = $1
			AND (%s)
			AND is_deleted IS NOT TRUE
		 LIMIT 1`,
		scopeSQL,
	)

	var visibility sql.NullString
	err := tx.QueryRowContext(ctx, query, args...).Scan(&visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.NullString{}, false, nil
	}
	if err != nil {
		return sql.NullString{}, false, mapWriteError(
			"find knowledge base for file links", ctx, err,
		)
	}
	return visibility, true, nil
}

func (s *KnowledgeBaseStore) resolveKnowledgeBaseDocumentFileIDs(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	documentIDs []string,
) ([]string, error) {
	list := placeholderList(1, len(documentIDs))
	scopeSQL, scopeArgs := scope.predicate(1 + len(documentIDs))
	args := make([]any, 0, len(documentIDs)+len(scopeArgs))
	for _, id := range documentIDs {
		args = append(args, id)
	}
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT file_id
		 FROM documents
		 WHERE id IN (%s)
			AND (%s)
			AND is_deleted IS NOT TRUE`,
		list, scopeSQL,
	)

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("resolve knowledge base documents", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]string, 0, len(documentIDs))
	for rows.Next() {
		var fileID sql.NullString
		if scanErr := rows.Scan(&fileID); scanErr != nil {
			return nil, mapWriteError("scan knowledge base document file id", ctx, scanErr)
		}
		if fileID.Valid {
			result = append(result, fileID.String)
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		return nil, mapWriteError("resolve knowledge base documents", ctx, iterErr)
	}
	return result, nil
}

func (s *KnowledgeBaseStore) syncKnowledgeBaseContentVisibility(
	ctx context.Context,
	tx *sql.Tx,
	scope readScope,
	visibility sql.NullString,
	documentIDs []string,
	resolvedFileIDs []string,
) error {
	var visibilityArg any
	if visibility.Valid {
		visibilityArg = visibility.String
	}
	now := time.Now().UTC()

	fileList := placeholderList(3, len(resolvedFileIDs))
	fileScopeStart := 3 + len(resolvedFileIDs)
	fileScopeSQL, fileScopeArgs := scope.predicate(fileScopeStart)
	callerPlaceholder := fileScopeStart + len(fileScopeArgs)
	fileArgs := make([]any, 0, 2+len(resolvedFileIDs)+len(fileScopeArgs)+1)
	fileArgs = append(fileArgs, now, visibilityArg)
	for _, id := range resolvedFileIDs {
		fileArgs = append(fileArgs, id)
	}
	fileArgs = append(fileArgs, fileScopeArgs...)
	fileArgs = append(fileArgs, scope.userID)
	fileQuery := fmt.Sprintf(
		`WITH target AS (
			SELECT id, visibility AS old_visibility
			FROM files
			WHERE id IN (%s)
				AND user_id = $%d
				AND (%s)
				AND is_deleted IS NOT TRUE
			FOR UPDATE
		)
		UPDATE files
		SET updated_at = $1, visibility = $2
		FROM target
		WHERE files.id = target.id
		RETURNING files.id,
			(target.old_visibility IS DISTINCT FROM files.visibility) AS visibility_changed`,
		fileList, callerPlaceholder, fileScopeSQL,
	)
	fileRows, err := tx.QueryContext(ctx, fileQuery, fileArgs...)
	if err != nil {
		return mapWriteError("sync knowledge base file visibility", ctx, err)
	}
	var fileItems []ftsOutboxItem
	for fileRows.Next() {
		var (
			fileID  string
			changed bool
		)
		if scanErr := fileRows.Scan(&fileID, &changed); scanErr != nil {
			_ = fileRows.Close()
			return mapWriteError("sync knowledge base file visibility", ctx, scanErr)
		}
		priority := queue.OutboxPriorityDefault
		if changed {
			priority = queue.OutboxPriorityDestructive
		}
		fileItems = append(fileItems, ftsOutboxItem{
			entity: FileFtsOutboxEntity, id: fileID, priority: priority,
		})
	}
	if iterErr := fileRows.Err(); iterErr != nil {
		_ = fileRows.Close()
		return mapWriteError("sync knowledge base file visibility", ctx, iterErr)
	}
	if closeErr := fileRows.Close(); closeErr != nil {
		return mapWriteError("sync knowledge base file visibility", ctx, closeErr)
	}
	if err := enqueueFtsOutboxItemsTx(ctx, tx, fileItems); err != nil {
		return err
	}

	documentArgs := make([]any, 0, 1+len(documentIDs)+len(resolvedFileIDs)+4)
	documentArgs = append(documentArgs, visibilityArg)
	linkClauses := make([]string, 0, 2)
	if len(documentIDs) > 0 {
		list := placeholderList(2, len(documentIDs))
		linkClauses = append(linkClauses, fmt.Sprintf("id IN (%s)", list))
		for _, id := range documentIDs {
			documentArgs = append(documentArgs, id)
		}
	}
	fileList = placeholderList(len(documentArgs)+1, len(resolvedFileIDs))
	linkClauses = append(linkClauses, fmt.Sprintf("file_id IN (%s)", fileList))
	for _, id := range resolvedFileIDs {
		documentArgs = append(documentArgs, id)
	}
	docScopeStart := len(documentArgs) + 1
	docScopeSQL, docScopeArgs := scope.predicate(docScopeStart)
	documentArgs = append(documentArgs, docScopeArgs...)
	docCallerPlaceholder := len(documentArgs) + 1
	documentArgs = append(documentArgs, scope.userID)
	documentQuery := fmt.Sprintf(
		`WITH target AS (
			SELECT id, visibility AS old_visibility
			FROM documents
			WHERE (%s)
				AND user_id = $%d
				AND (%s)
				AND is_deleted IS NOT TRUE
			FOR UPDATE
		)
		UPDATE documents
		SET visibility = $1
		FROM target
		WHERE documents.id = target.id
		RETURNING documents.id,
			(target.old_visibility IS DISTINCT FROM documents.visibility) AS visibility_changed`,
		strings.Join(linkClauses, " OR "), docCallerPlaceholder, docScopeSQL,
	)
	documentRows, err := tx.QueryContext(ctx, documentQuery, documentArgs...)
	if err != nil {
		return mapWriteError("sync knowledge base document visibility", ctx, err)
	}
	var documentItems []ftsOutboxItem
	for documentRows.Next() {
		var (
			documentID string
			changed    bool
		)
		if scanErr := documentRows.Scan(&documentID, &changed); scanErr != nil {
			_ = documentRows.Close()
			return mapWriteError("sync knowledge base document visibility", ctx, scanErr)
		}
		priority := queue.OutboxPriorityDefault
		if changed {
			priority = queue.OutboxPriorityDestructive
		}
		documentItems = append(documentItems, ftsOutboxItem{
			entity: DocumentFtsOutboxEntity, id: documentID, priority: priority,
		})
	}
	if iterErr := documentRows.Err(); iterErr != nil {
		_ = documentRows.Close()
		return mapWriteError("sync knowledge base document visibility", ctx, iterErr)
	}
	if closeErr := documentRows.Close(); closeErr != nil {
		return mapWriteError("sync knowledge base document visibility", ctx, closeErr)
	}
	return enqueueFtsOutboxItemsTx(ctx, tx, documentItems)
}

func placeholderList(start, count int) string {
	parts := make([]string, count)
	for i := range parts {
		parts[i] = fmt.Sprintf("$%d", start+i)
	}
	return strings.Join(parts, ", ")
}
