package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// TrashStore is the PostgreSQL store for the conversation recycle bin over
// public.trash_items and the conversation resource tables. It is immutable
// after construction and safe for concurrent use; construct one per request so
// UserID and WorkspaceID never leak across requests.
type TrashStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTrashStore creates a per-request trash store. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewTrashStore(db *sql.DB, opts TrashStoreOptions) *TrashStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TrashStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *TrashStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.userID) == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *TrashStore) workspaceArg() any {
	if s.workspaceID == "" {
		return nil
	}
	return s.workspaceID
}

func (s *TrashStore) topicStore() *TopicStore {
	return &TopicStore{
		db:          s.db,
		userID:      s.userID,
		workspaceID: s.workspaceID,
		now:         s.now,
	}
}

func (s *TrashStore) messageStore() *MessageStore {
	return &MessageStore{
		db:          s.db,
		userID:      s.userID,
		workspaceID: s.workspaceID,
		now:         s.now,
	}
}

func (s *TrashStore) threadStore() *ThreadStore {
	return &ThreadStore{
		db:          s.db,
		userID:      s.userID,
		workspaceID: s.workspaceID,
		now:         s.now,
	}
}

func (s *TrashStore) topicCommentStore() *TopicCommentStore {
	return &TopicCommentStore{
		db:          s.db,
		userID:      s.userID,
		workspaceID: s.workspaceID,
		now:         s.now,
	}
}

func (s *TrashStore) topicDocumentStore() *TopicDocumentStore {
	return &TopicDocumentStore{
		db:          s.db,
		userID:      s.userID,
		workspaceID: s.workspaceID,
		now:         s.now,
	}
}

func normalizeTrashItemIDs(ids []string, op string) ([]string, error) {
	seen := make(map[string]struct{}, len(ids))
	result := make([]string, 0, len(ids))
	for _, raw := range ids {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, invalidInputError(op, "trash item ids must not contain a blank value")
		}
		parsed, err := uuid.Parse(trimmed)
		if err != nil {
			return nil, invalidInputError(op, "trash item ids must be UUIDs")
		}
		normalized := parsed.String()
		if _, duplicate := seen[normalized]; duplicate {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result, nil
}

func addUUIDInClause(b *queryBuilder, column string, ids []string) string {
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id) + "::uuid"
	}
	return fmt.Sprintf("%s IN (%s)", column, strings.Join(placeholders, ", "))
}

func addTextInClause(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, len(values))
	for i, value := range values {
		placeholders[i] = b.add(value)
	}
	return fmt.Sprintf("%s IN (%s)", column, strings.Join(placeholders, ", "))
}

func registerTrashRootTx(
	ctx context.Context,
	tx dbTX,
	op string,
	userID string,
	workspaceID string,
	entry trashEntry,
	deletedAt time.Time,
) (*TrashItemRecord, error) {
	if err := validateTrashEntry(entry); err != nil {
		return nil, err
	}
	metaArg, err := encodeJSONObjectArg(entry.Meta)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	expiresAt := core.TrashExpiresAt(deletedAt)
	rec, err := scanTrashItem(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO trash_items (
			resource_type, resource_id, title, meta, root_id, user_id,
			workspace_id, deleted_by_user_id, deleted_at, expires_at, project_id
		) VALUES (
			$1, $2, $3, $4::jsonb, NULL, $5,
			$6, $5, $7, $8, $9
		)
		ON CONFLICT (resource_type, resource_id) DO UPDATE SET
			deleted_at = EXCLUDED.deleted_at,
			deleted_by_user_id = EXCLUDED.deleted_by_user_id,
			expires_at = EXCLUDED.expires_at,
			meta = EXCLUDED.meta,
			root_id = NULL,
			title = EXCLUDED.title
		WHERE trash_items.user_id = EXCLUDED.user_id
			AND trash_items.workspace_id IS NOT DISTINCT FROM EXCLUDED.workspace_id
		RETURNING %s`, trashItemColumns),
		entry.ResourceType,
		entry.ResourceID,
		nullableStringArg(entry.Title),
		metaArg,
		userID,
		workspaceArg,
		deletedAt,
		expiresAt,
		nullableStringArg(entry.ProjectID),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, trashItemNotFoundStoreError(op, "resource is registered under another scope")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func registerTrashChildTx(
	ctx context.Context,
	tx dbTX,
	op string,
	userID string,
	workspaceID string,
	rootID string,
	entry trashEntry,
	deletedAt time.Time,
) error {
	if err := validateTrashEntry(entry); err != nil {
		return err
	}
	metaArg, err := encodeJSONObjectArg(entry.Meta)
	if err != nil {
		return invalidInputError(op, err.Error())
	}
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO trash_items (
			resource_type, resource_id, title, meta, root_id, user_id,
			workspace_id, deleted_by_user_id, deleted_at, expires_at, project_id
		) VALUES (
			$1, $2, $3, $4::jsonb, $5::uuid, $6,
			$7, $6, $8, $9, $10
		)
		ON CONFLICT (resource_type, resource_id) DO NOTHING`,
		entry.ResourceType,
		entry.ResourceID,
		nullableStringArg(entry.Title),
		metaArg,
		rootID,
		userID,
		workspaceArg,
		deletedAt,
		core.TrashExpiresAt(deletedAt),
		nullableStringArg(entry.ProjectID),
	); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// removeTrashRowsForResourcesTx drops registry rows for the given resources
// in the caller's user/workspace row scope. Any root being removed first
// promotes children that are not also in the removed set, so unrelated trashed
// resources stay listed instead of being cascaded away.
func removeTrashRowsForResourcesTx(
	ctx context.Context,
	tx dbTX,
	op string,
	userID string,
	workspaceID string,
	resourceType string,
	resourceIDs []string,
) error {
	if len(resourceIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	conditions := []string{
		"resource_type = " + b.add(resourceType),
		"resource_id = ANY(" + b.add(resourceIDs) + "::text[])",
		trashRowUserWorkspaceScopeSQL(b, userID, workspaceID),
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, root_id IS NULL FROM trash_items
		WHERE `+strings.Join(conditions, " AND ")+`
		FOR UPDATE`, b.args...)
	if err != nil {
		return mapDBError(op+" lock trash rows", ctx, err)
	}
	matching := make([]string, 0)
	rootIDs := make([]string, 0)
	for rows.Next() {
		var (
			id     string
			isRoot bool
		)
		if scanErr := rows.Scan(&id, &isRoot); scanErr != nil {
			_ = rows.Close()
			return mapDBError(op+" scan trash row", ctx, scanErr)
		}
		matching = append(matching, id)
		if isRoot {
			rootIDs = append(rootIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op+" iterate trash rows", ctx, err)
	}
	_ = rows.Close()
	if len(matching) == 0 {
		return nil
	}
	if len(rootIDs) > 0 {
		pb := &queryBuilder{}
		rootCond := addUUIDInClause(pb, "root_id", rootIDs)
		notMatch := fmt.Sprintf(
			"NOT (resource_type = %s AND resource_id = ANY(%s::text[]))",
			pb.add(resourceType), pb.add(resourceIDs),
		)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE trash_items SET root_id = NULL
			WHERE %s AND %s`, rootCond, notMatch), pb.args...); err != nil {
			return mapDBError(op+" promote trash children", ctx, err)
		}
	}
	db := &queryBuilder{}
	deleteCond := addUUIDInClause(db, "id", matching)
	if _, err := tx.ExecContext(ctx, `DELETE FROM trash_items WHERE `+deleteCond, db.args...); err != nil {
		return mapDBError(op+" delete trash rows", ctx, err)
	}
	return nil
}

func queryStringIDsTx(ctx context.Context, tx dbTX, op, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError(op+" scan id", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate ids", ctx, err)
	}
	return ids, nil
}

// cleanupTrashUnderTopicsTx removes registry rows for every resource that a
// topic hard delete or purge cascades through (messages, threads, comments,
// topic-document stash entries) plus the topic roots themselves. It must run
// before the topics are deleted so the child ids can still be selected.
func cleanupTrashUnderTopicsTx(
	ctx context.Context,
	tx dbTX,
	op string,
	userID string,
	workspaceID string,
	topicIDs []string,
) error {
	if len(topicIDs) == 0 {
		return nil
	}
	selectChildren := func(table string) ([]string, error) {
		b := &queryBuilder{}
		return queryStringIDsTx(ctx, tx, op,
			fmt.Sprintf(`SELECT id FROM %s WHERE topic_id = ANY(%s::text[])`, table, b.add(topicIDs)),
			b.args...)
	}
	messageIDs, err := selectChildren("messages")
	if err != nil {
		return err
	}
	if err := removeTrashRowsForResourcesTx(ctx, tx, op, userID, workspaceID, core.TrashResourceTypeMessage, messageIDs); err != nil {
		return err
	}
	threadIDs, err := selectChildren("threads")
	if err != nil {
		return err
	}
	if err := removeTrashRowsForResourcesTx(ctx, tx, op, userID, workspaceID, core.TrashResourceTypeThread, threadIDs); err != nil {
		return err
	}
	commentIDs, err := selectChildren("topic_comments")
	if err != nil {
		return err
	}
	if err := removeTrashRowsForResourcesTx(ctx, tx, op, userID, workspaceID, core.TrashResourceTypeTopicComment, commentIDs); err != nil {
		return err
	}
	db := &queryBuilder{}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items
		WHERE resource_type = `+db.add(core.TrashResourceTypeTopicDocument)+`
			AND meta->>'topicId' = ANY(`+db.add(topicIDs)+`::text[])
			AND `+trashRowUserWorkspaceScopeSQL(db, userID, workspaceID), db.args...); err != nil {
		return mapDBError(op+" delete topic-document trash rows", ctx, err)
	}
	return removeTrashRowsForResourcesTx(
		ctx, tx, op, userID, workspaceID, core.TrashResourceTypeTopic, topicIDs,
	)
}

// List returns recycle-bin root items owned by the caller, newest first with
// (deleted_at, id) keyset pagination. Cascaded children are never listed.
func (s *TrashStore) List(ctx context.Context, params TrashListParams) (TrashListResult, error) {
	const op = "list trash items"
	if err := s.ready(op); err != nil {
		return TrashListResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return TrashListResult{}, err
	}
	resourceTypes, err := conversationTrashResourceTypes(params.ResourceTypes)
	if err != nil {
		return TrashListResult{}, err
	}
	limit := params.Limit
	if limit == 0 {
		limit = DefaultTrashListLimit
	}
	if limit < 0 || limit > MaxTrashListLimit {
		return TrashListResult{}, invalidInputError(op, "limit must be between 1 and 200")
	}

	baseBuilder := &queryBuilder{}
	baseConditions := []string{
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + baseBuilder.add(resourceTypes) + "::text[])",
		trashItemScopeSQL(baseBuilder, s.userID, s.workspaceID),
	}
	baseWhere := strings.Join(baseConditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM trash_items WHERE `+baseWhere, baseBuilder.args...,
	).Scan(&total); err != nil {
		return TrashListResult{}, mapDBError(op+" count", ctx, err)
	}

	listBuilder := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + listBuilder.add(resourceTypes) + "::text[])",
		trashItemScopeSQL(listBuilder, s.userID, s.workspaceID),
	}
	if params.Cursor != nil {
		parsed, parseErr := uuid.Parse(strings.TrimSpace(params.Cursor.ID))
		if parseErr != nil {
			return TrashListResult{}, invalidInputError(op, "cursor id must be a UUID")
		}
		if params.Cursor.DeletedAt.IsZero() {
			return TrashListResult{}, invalidInputError(op, "cursor deletedAt is required")
		}
		deletedExpr := listBuilder.add(params.Cursor.DeletedAt)
		idExpr := listBuilder.add(parsed.String())
		conditions = append(conditions, fmt.Sprintf(
			"(trash_items.deleted_at < %s OR (trash_items.deleted_at = %s AND trash_items.id < %s::uuid))",
			deletedExpr, deletedExpr, idExpr,
		))
	}
	limitExpr := listBuilder.add(limit + 1)
	query := fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE %s
		ORDER BY trash_items.deleted_at DESC, trash_items.id DESC
		LIMIT %s`, trashItemColumns, strings.Join(conditions, " AND "), limitExpr)
	rows, err := s.db.QueryContext(ctx, query, listBuilder.args...)
	if err != nil {
		return TrashListResult{}, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items, err := scanTrashItemRows(rows)
	if err != nil {
		return TrashListResult{}, mapDBError(op+" scan", ctx, err)
	}
	var nextCursor *TrashCursor
	if len(items) > limit {
		last := items[limit-1]
		nextCursor = &TrashCursor{DeletedAt: last.DeletedAt, ID: last.ID}
		items = items[:limit]
	}
	return TrashListResult{Items: items, Total: total, NextCursor: nextCursor}, nil
}

// CountByType counts recycle-bin roots per conversation resource type for the
// caller's manageable scope.
func (s *TrashStore) CountByType(ctx context.Context, resourceTypes []string) (map[string]int64, error) {
	const op = "count trash by type"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	types, err := conversationTrashResourceTypes(resourceTypes)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(types) + "::text[])",
		trashItemScopeSQL(b, s.userID, s.workspaceID),
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT trash_items.resource_type, count(*)
		FROM trash_items
		WHERE `+strings.Join(conditions, " AND ")+`
		GROUP BY trash_items.resource_type
		ORDER BY trash_items.resource_type`, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	counts := make(map[string]int64)
	for rows.Next() {
		var (
			resourceType string
			count        int64
		)
		if scanErr := rows.Scan(&resourceType, &count); scanErr != nil {
			return nil, mapDBError(op+" scan", ctx, scanErr)
		}
		counts[resourceType] = count
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate", ctx, err)
	}
	return counts, nil
}

// FindRootsByIDs returns manageable root items among ids, preserving input
// order and suppressing duplicates. Missing or out-of-scope ids are omitted.
func (s *TrashStore) FindRootsByIDs(ctx context.Context, ids []string) ([]*TrashItemRecord, error) {
	const op = "find trash roots by ids"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TrashItemRecord{}, nil
	}
	normalized, err := normalizeTrashItemIDs(ids, op)
	if err != nil {
		return nil, err
	}
	types := core.ConversationTrashResourceTypes()
	b := &queryBuilder{}
	conditions := []string{
		addUUIDInClause(b, "trash_items.id", normalized),
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(types) + "::text[])",
		trashItemScopeSQL(b, s.userID, s.workspaceID),
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items WHERE %s`, trashItemColumns, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTrashItemRows(rows)
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	byID := make(map[string]*TrashItemRecord, len(records))
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	ordered := make([]*TrashItemRecord, 0, len(byID))
	for _, id := range normalized {
		if rec, ok := byID[id]; ok {
			ordered = append(ordered, rec)
		}
	}
	return ordered, nil
}

// FindRootByResource returns the manageable root registry row for one trashed
// resource, or (nil, nil) when it is not in the caller's bin.
func (s *TrashStore) FindRootByResource(
	ctx context.Context,
	resourceType string,
	resourceID string,
) (*TrashItemRecord, error) {
	const op = "find trash root by resource"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	normalizedType, ok := core.NormalizeTrashResourceType(resourceType)
	if !ok {
		return nil, invalidInputError(op, "resource type is not a known conversation trash type")
	}
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return nil, invalidInputError(op, "resource id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.resource_type = " + b.add(normalizedType),
		"trash_items.resource_id = " + b.add(resourceID),
		"trash_items.root_id IS NULL",
		trashItemScopeSQL(b, s.userID, s.workspaceID),
	}
	rec, err := scanTrashItem(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items WHERE %s LIMIT 1`,
		trashItemColumns, strings.Join(conditions, " AND ")), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}
