package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// CreateMemory inserts one parent user_memories row in the caller scope.
func (s *UserMemoryStore) CreateMemory(
	ctx context.Context,
	input CreateUserMemoryInput,
) (*UserMemoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	var record *UserMemoryRecord
	err := s.withUserMemoryTx(ctx, "create user memory", func(tx *sql.Tx) error {
		var insertErr error
		record, insertErr = s.insertMemory(ctx, tx, input, "create user memory")
		return insertErr
	})
	if err != nil {
		return nil, err
	}
	return record, nil
}

func (s *UserMemoryStore) insertMemory(
	ctx context.Context,
	tx *sql.Tx,
	input CreateUserMemoryInput,
	op string,
) (*UserMemoryRecord, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceMemory)
		if err != nil {
			return nil, mapWriteError(op, ctx, err)
		}
		id = generated.String()
	}

	now := s.clock().UTC()
	lastAccessedAt := timeValueOr(input.LastAccessedAt, now)
	capturedAt := timeValueOr(input.CapturedAt, now)
	accessedAt := timeValueOr(input.AccessedAt, now)
	createdAt := timeValueOr(input.CreatedAt, now)
	updatedAt := timeValueOr(input.UpdatedAt, now)
	accessedCount := int64(0)
	if input.AccessedCount != nil {
		accessedCount = *input.AccessedCount
	}
	userLocked := false
	if input.UserLocked != nil {
		userLocked = *input.UserLocked
	}
	metadataArg, err := encodeJSONArg("metadata", input.Metadata)
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}

	query := fmt.Sprintf(
		`INSERT INTO user_memories (
			id, user_id, memory_category, memory_layer, memory_type, title, summary,
			details, status, state, user_locked, accessed_count, last_accessed_at,
			captured_at, metadata, tags, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12, $13,
			$14, $15::jsonb, $16::text[], $17, $18, $19
		)
		RETURNING %s`,
		userMemoryColumns(""),
	)
	rec, err := scanUserMemory(tx.QueryRowContext(
		ctx,
		query,
		id,
		nullableText(s.userID),
		nullableString(input.MemoryCategory),
		nullableString(input.MemoryLayer),
		nullableString(input.MemoryType),
		nullableString(input.Title),
		nullableString(input.Summary),
		nullableString(input.Details),
		nullableString(input.Status),
		nullableString(input.State),
		userLocked,
		accessedCount,
		lastAccessedAt,
		capturedAt,
		metadataArg,
		userMemoryTextArrayArg(input.Tags),
		accessedAt,
		createdAt,
		updatedAt,
	))
	if err != nil {
		return nil, mapWriteError(op, ctx, err)
	}
	if rec == nil {
		return nil, mapWriteError(op, ctx, sql.ErrNoRows)
	}
	if err := enqueueUserMemoryWriteTx(
		ctx, tx, rec.ID, queue.OutboxPriorityDefault, true,
	); err != nil {
		return nil, err
	}
	return rec, nil
}

// FindMemoryByID returns one visible live memory in caller scope.
func (s *UserMemoryStore) FindMemoryByID(
	ctx context.Context,
	id string,
) (*UserMemoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	b := &userMemoryArgBuilder{}
	idArg := b.add(id)
	visibility := s.userMemoryVisibilitySQL(b, "m", "", true)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM user_memories m
		 WHERE m.id = %s AND %s
		 LIMIT 1`,
		userMemoryColumns("m"),
		idArg,
		visibility,
	)
	rec, err := scanUserMemory(s.db.QueryRowContext(ctx, query, b.argsSlice()...))
	if err != nil {
		return nil, mapWriteError("find user memory", ctx, err)
	}
	return rec, nil
}

// UpdateMemory patches one non-trashed owned memory. Unlike visible reads it
// intentionally matches superseded/rejected rows so state transitions can
// reactivate them.
func (s *UserMemoryStore) UpdateMemory(
	ctx context.Context,
	id string,
	patch UserMemoryUpdate,
) (*UserMemoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	b := &userMemoryArgBuilder{}
	sets := make([]string, 0, 16)
	add := func(column string, value any, cast string) {
		placeholder := b.add(value)
		if cast != "" {
			placeholder += "::" + cast
		}
		sets = append(sets, column+" = "+placeholder)
	}

	if patch.MemoryCategory.Set {
		add("memory_category", nullableString(patch.MemoryCategory.Value), "")
	}
	if patch.MemoryLayer.Set {
		add("memory_layer", nullableString(patch.MemoryLayer.Value), "")
	}
	if patch.MemoryType.Set {
		add("memory_type", nullableString(patch.MemoryType.Value), "")
	}
	if patch.Title.Set {
		add("title", nullableString(patch.Title.Value), "")
	}
	if patch.Summary.Set {
		add("summary", nullableString(patch.Summary.Value), "")
	}
	if patch.Details.Set {
		add("details", nullableString(patch.Details.Value), "")
	}
	if patch.Status.Set {
		add("status", nullableString(patch.Status.Value), "")
	}
	if patch.State.Set {
		add("state", nullableString(patch.State.Value), "")
	}
	if patch.UserLocked.Set {
		add("user_locked", nullableBool(patch.UserLocked.Value), "")
	}
	if patch.AccessedCount.Set {
		add("accessed_count", nullableInt64(patch.AccessedCount.Value), "")
	}
	if patch.LastAccessedAt.Set {
		add("last_accessed_at", nullableTime(patch.LastAccessedAt.Value), "")
	}
	if patch.CapturedAt.Set {
		add("captured_at", nullableTime(patch.CapturedAt.Value), "")
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONArg("metadata", patch.Metadata.Value)
		if err != nil {
			return nil, mapWriteError("update user memory", ctx, err)
		}
		add("metadata", encoded, "jsonb")
	}
	if patch.Tags.Set {
		add("tags", userMemoryTextArrayArg(patch.Tags.Value), "text[]")
	}
	add("updated_at", s.clock().UTC(), "")

	idArg := b.add(id)
	userArg := b.add(s.userID)
	query := fmt.Sprintf(
		`UPDATE user_memories
		 SET %s
		 WHERE id = %s AND user_id = %s AND is_deleted IS NOT TRUE
		 RETURNING %s`,
		strings.Join(sets, ", "),
		idArg,
		userArg,
		userMemoryColumns(""),
	)
	fanout := patch.MemoryCategory.Set || patch.MemoryLayer.Set || patch.Title.Set ||
		patch.Summary.Set || patch.Details.Set || patch.Status.Set ||
		patch.CapturedAt.Set || patch.Tags.Set
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin update user memory transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, err := scanUserMemory(tx.QueryRowContext(ctx, query, b.argsSlice()...))
	if errors.Is(err, sql.ErrNoRows) || rec == nil {
		return nil, ErrUserMemoryNotFound
	}
	if err != nil {
		return nil, mapWriteError("update user memory", ctx, err)
	}
	if err := enqueueUserMemoryWriteTx(
		ctx, tx, rec.ID, queue.OutboxPriorityDefault, fanout,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit update user memory", ctx, err)
	}
	return rec, nil
}

// DeleteMemory hard-deletes one owned parent memory and cascaded children.
func (s *UserMemoryStore) DeleteMemory(ctx context.Context, id string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWriteError("begin delete user memory transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var lockedID string
	err = tx.QueryRowContext(
		ctx,
		`SELECT id FROM user_memories WHERE id = $1 AND user_id = $2 FOR UPDATE`,
		id,
		s.userID,
	).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError("lock user memory for delete", ctx, err)
	}
	fanoutItems, err := memoryFanoutItemsTx(
		ctx, tx, []string{id}, queue.OutboxPriorityDestructive,
	)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(
		ctx,
		`DELETE FROM user_memories WHERE id = $1 AND user_id = $2`,
		id,
		s.userID,
	)
	if err != nil {
		return false, mapWriteError("delete user memory", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapWriteError("delete user memory", ctx, err)
	}
	if affected > 0 {
		if err := enqueueUserMemoryDeleteItemsTx(
			ctx, tx, []string{id}, fanoutItems,
		); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, mapWriteError("commit delete user memory", ctx, err)
	}
	return affected > 0, nil
}

// TrashMemory soft-deletes one non-trashed owned memory.
func (s *UserMemoryStore) TrashMemory(
	ctx context.Context,
	id string,
) (*UserMemoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	now := s.clock().UTC()
	query := fmt.Sprintf(
		`UPDATE user_memories
		 SET is_deleted = true, deleted_at = $1, updated_at = $1
		 WHERE id = $2 AND user_id = $3 AND is_deleted IS NOT TRUE
		 RETURNING %s`,
		userMemoryColumns(""),
	)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin trash user memory transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, err := scanUserMemory(tx.QueryRowContext(ctx, query, now, id, s.userID))
	if errors.Is(err, sql.ErrNoRows) || rec == nil {
		return nil, ErrUserMemoryNotFound
	}
	if err != nil {
		return nil, mapWriteError("trash user memory", ctx, err)
	}
	if err := enqueueUserMemoryWriteTx(
		ctx, tx, rec.ID, queue.OutboxPriorityDefault, false,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit trash user memory", ctx, err)
	}
	return rec, nil
}

// RestoreMemory clears the soft-delete stamp of one owned memory.
func (s *UserMemoryStore) RestoreMemory(
	ctx context.Context,
	id string,
) (*UserMemoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	now := s.clock().UTC()
	query := fmt.Sprintf(
		`UPDATE user_memories
		 SET is_deleted = NULL, deleted_at = NULL, updated_at = $1
		 WHERE id = $2 AND user_id = $3 AND is_deleted IS TRUE
		 RETURNING %s`,
		userMemoryColumns(""),
	)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWriteError("begin restore user memory transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, err := scanUserMemory(tx.QueryRowContext(ctx, query, now, id, s.userID))
	if errors.Is(err, sql.ErrNoRows) || rec == nil {
		return nil, ErrUserMemoryNotFound
	}
	if err != nil {
		return nil, mapWriteError("restore user memory", ctx, err)
	}
	if err := enqueueUserMemoryWriteTx(
		ctx, tx, rec.ID, queue.OutboxPriorityDefault, false,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWriteError("commit restore user memory", ctx, err)
	}
	return rec, nil
}

// DeleteAllMemories mirrors the baseline deleteAll database side effects:
// hard-deletes every parent memory (children cascade), deletes persona data and
// resets topic extraction status to pending.
func (s *UserMemoryStore) DeleteAllMemories(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapWriteError("delete all user memories", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	memoryIDs, err := queryFtsOutboxIDsTx(
		ctx,
		tx,
		`SELECT id FROM user_memories WHERE user_id = $1 ORDER BY id FOR UPDATE`,
		s.userID,
	)
	if err != nil {
		return 0, mapWriteError("list user memories for delete", ctx, err)
	}
	fanoutItems, err := memoryFanoutItemsTx(
		ctx, tx, memoryIDs, queue.OutboxPriorityDestructive,
	)
	if err != nil {
		return 0, err
	}
	personaIDs, err := queryFtsOutboxIDsTx(
		ctx,
		tx,
		`SELECT id FROM user_memory_persona_documents WHERE user_id = $1 ORDER BY id FOR UPDATE`,
		s.userID,
	)
	if err != nil {
		return 0, mapWriteError("list persona documents for delete", ctx, err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM user_memories WHERE user_id = $1`, s.userID)
	if err != nil {
		return 0, mapWriteError("delete all user memories", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapWriteError("delete all user memories", ctx, err)
	}
	if err := enqueueUserMemoryDeleteItemsTx(
		ctx, tx, memoryIDs, fanoutItems,
	); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM user_memory_persona_documents WHERE user_id = $1`,
		s.userID,
	); err != nil {
		return 0, mapWriteError("delete all user memories: persona", ctx, err)
	}
	if err := enqueueMemoryEntityIDsTx(
		ctx, tx, PersonaDocumentFtsOutboxEntity, personaIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE topics
		 SET metadata = jsonb_set(
			jsonb_set(metadata, '{userMemoryExtractStatus}', to_jsonb('pending'::text), true),
			'{userMemoryExtractRunState}', '{}'::jsonb, true
		 )
		 WHERE user_id = $1`,
		s.userID,
	); err != nil {
		return 0, mapWriteError("delete all user memories: topics", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapWriteError("delete all user memories", ctx, err)
	}
	return deleted, nil
}

// FindMemoryExtractionTask returns the requested task or the caller's newest
// active chat-topic extraction task. A missing task returns (nil, nil).
func (s *UserMemoryStore) FindMemoryExtractionTask(
	ctx context.Context,
	taskID string,
) (*AsyncTaskRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	tasks := s.asyncTaskStore()
	if strings.TrimSpace(taskID) != "" {
		return tasks.FindTaskByID(ctx, strings.TrimSpace(taskID))
	}
	return tasks.FindActiveTaskByType(ctx, AsyncTaskTypeUserMemoryExtractionChat)
}

// UpdateMemoryExtractionTask marks one extraction task with status/error.
func (s *UserMemoryStore) UpdateMemoryExtractionTask(
	ctx context.Context,
	taskID string,
	status AsyncTaskStatus,
	errValue any,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	patch := AsyncTaskUpdate{
		Status: Optional[AsyncTaskStatus]{Set: true, Value: status},
	}
	if errValue != nil {
		patch.Error = Optional[any]{Set: true, Value: errValue}
	}
	return s.asyncTaskStore().UpdateTask(ctx, taskID, patch)
}

func (s *UserMemoryStore) asyncTaskStore() *AsyncTaskStore {
	opts := AsyncTaskStoreOptions{UserID: s.userID, Clock: s.clock}
	if s.workspaceID != "" {
		workspaceID := s.workspaceID
		opts.WorkspaceID = &workspaceID
	}
	return NewAsyncTaskStore(s.db, opts)
}

// userMemoryVisibilitySQL renders the caller ownership and live-memory
// predicate for an alias. When visibleOnly is false, only user_id and
// non-trashed checks apply (used by UpdateMemory state transitions).
func (s *UserMemoryStore) userMemoryVisibilitySQL(
	b *userMemoryArgBuilder,
	alias string,
	stateColumn string,
	visibleOnly bool,
) string {
	userArg := b.add(s.userID)
	conditions := []string{
		fmt.Sprintf("%s.user_id = %s", alias, userArg),
		fmt.Sprintf("%s.is_deleted IS NOT TRUE", alias),
	}
	if visibleOnly {
		state := alias + ".state"
		if stateColumn != "" {
			state = stateColumn
		}
		conditions = append(conditions,
			fmt.Sprintf("(%s IS NULL OR %s NOT IN ('superseded', 'rejected'))", state, state))
	}
	return strings.Join(conditions, " AND ")
}

// userMemoryChildParentSQL renders the child.user_id + live-parent predicate
// mirrored from buildUserMemoryWhere in the baseline repository.
func (s *UserMemoryStore) userMemoryChildParentSQL(
	b *userMemoryArgBuilder,
	childAlias string,
	contextLegacy bool,
) string {
	userArg := b.add(s.userID)
	parentConditions := s.userMemoryVisibilitySQL(b, "pm", "", true)
	parentExists := fmt.Sprintf(
		`EXISTS (
			SELECT 1 FROM user_memories pm
			WHERE pm.id = %[1]s.user_memory_id AND %[2]s
		)`,
		childAlias,
		parentConditions,
	)
	if !contextLegacy {
		return fmt.Sprintf(
			"%s.user_id = %s AND (%s.user_memory_id IS NULL OR %s)",
			childAlias,
			userArg,
			childAlias,
			parentExists,
		)
	}
	legacyExists := fmt.Sprintf(
		`EXISTS (
			SELECT 1
			FROM jsonb_array_elements_text(
				CASE
					WHEN jsonb_typeof(%[1]s.user_memory_ids) = 'array' THEN %[1]s.user_memory_ids
					ELSE '[]'::jsonb
				END
			) AS legacy(id)
			JOIN user_memories pm ON pm.id = legacy.id
			WHERE %[2]s
		)`,
		childAlias,
		parentConditions,
	)
	return fmt.Sprintf(
		`%[1]s.user_id = %[2]s AND (
			(%[1]s.user_memory_id IS NOT NULL AND %[3]s)
			OR (
				%[1]s.user_memory_id IS NULL AND (
					%[1]s.user_memory_ids IS NULL
					OR jsonb_typeof(%[1]s.user_memory_ids) <> 'array'
					OR jsonb_array_length(%[1]s.user_memory_ids) = 0
					OR %[4]s
				)
			)
		)`,
		childAlias,
		userArg,
		parentExists,
		legacyExists,
	)
}

func timeValueOr(value *time.Time, fallback time.Time) time.Time {
	if value == nil {
		return fallback.UTC()
	}
	return value.UTC()
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func normalizeStatePtr(value *string) *string {
	if value == nil {
		return nil
	}
	normalized := strings.ToLower(strings.TrimSpace(*value))
	if normalized == "" {
		return nil
	}
	return &normalized
}

func normalizeLayerPtr(value *string) *string {
	if value == nil {
		return nil
	}
	normalized := strings.ToLower(strings.TrimSpace(*value))
	if normalized == "" {
		return nil
	}
	return &normalized
}

func normalizeMemoryStatePtr(value *string) *string {
	if value == nil {
		return nil
	}
	normalized, ok := core.NormalizeUserMemoryState(*value)
	if !ok || normalized == "" {
		return nil
	}
	return &normalized
}
