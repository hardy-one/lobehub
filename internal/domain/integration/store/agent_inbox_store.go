package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const agentInboxColumns = `id::text, agent_id, user_id, workspace_id,
	account_id::text, source_type, source_id::text, sender, title, preview,
	thread_key, received_at, read_at, topic_id, wake_claimed_at,
	wait_consumed_by, accessed_at, created_at, updated_at`

// AgentInboxStore is the per-request PostgreSQL store for
// public.agent_inbox_messages. Reads and writes are constrained to the
// caller's personal/workspace scope plus the owning agent's visibility.
type AgentInboxStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentInboxStore creates a per-request agent inbox store.
func NewAgentInboxStore(db *sql.DB, opts AgentInboxStoreOptions) *AgentInboxStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentInboxStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanAgentInboxMessage(row rowScanner) (*AgentInboxMessageRecord, error) {
	var (
		rec          AgentInboxMessageRecord
		workspaceID  sql.NullString
		accountID    sql.NullString
		title        sql.NullString
		preview      sql.NullString
		threadKey    sql.NullString
		readAt       sql.NullTime
		topicID      sql.NullString
		wakeClaimed  sql.NullTime
		waitConsumed []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.AgentID,
		&rec.UserID,
		&workspaceID,
		&accountID,
		&rec.SourceType,
		&rec.SourceID,
		&rec.Sender,
		&title,
		&preview,
		&threadKey,
		&rec.ReceivedAt,
		&readAt,
		&topicID,
		&wakeClaimed,
		&waitConsumed,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AccountID = nullableString(accountID)
	rec.Title = nullableString(title)
	rec.Preview = nullableString(preview)
	rec.ThreadKey = nullableString(threadKey)
	rec.ReadAt = nullableTime(readAt)
	rec.TopicID = nullableString(topicID)
	rec.WakeClaimedAt = nullableTime(wakeClaimed)
	consumed, err := decodeStringList(waitConsumed)
	if err != nil {
		return nil, err
	}
	if consumed == nil {
		consumed = []string{}
	}
	rec.WaitConsumedBy = consumed
	return &rec, nil
}

func (s *AgentInboxStore) scopeConditions(b *queryBuilder) []string {
	var conditions []string
	if s.workspaceID == "" {
		conditions = append(conditions,
			"agent_inbox_messages.user_id = "+b.add(s.userID),
			"agent_inbox_messages.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"agent_inbox_messages.workspace_id = "+b.add(s.workspaceID))
	}
	conditions = append(conditions,
		agentUsableExistsSQL(b, "agent_inbox_messages.agent_id", s.userID, s.workspaceID))
	return conditions
}

func normalizedOptionalID(value *string) (*string, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	normalized, err := normalizeID(*value)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

func normalizedOptionalText(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	copied := *value
	return &copied
}

// Create inserts one inbox row after validating the agent, optional account
// and optional topic references in scope. Duplicate (source_type, source_id)
// returns ErrInboxSourceConflict.
func (s *AgentInboxStore) Create(
	ctx context.Context,
	input CreateAgentInboxMessageInput,
) (*AgentInboxMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create agent inbox message", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, invalidInputError("create agent inbox message", "user id is required")
	}
	if strings.TrimSpace(input.AgentID) == "" || strings.TrimSpace(input.SourceType) == "" ||
		strings.TrimSpace(input.SourceID) == "" || strings.TrimSpace(input.Sender) == "" {
		return nil, invalidInputError(
			"create agent inbox message",
			"agent, source type, source id and sender are required",
		)
	}
	if input.ReceivedAt.IsZero() {
		return nil, invalidInputError("create agent inbox message", "received at is required")
	}
	sourceID, err := normalizeID(input.SourceID)
	if err != nil {
		return nil, invalidInputError("create agent inbox message", "source id must be a valid uuid")
	}
	accountID, err := normalizedOptionalID(input.AccountID)
	if err != nil {
		return nil, invalidInputError("create agent inbox message", "account id must be a valid uuid")
	}
	topicID := normalizedOptionalText(input.TopicID)

	if err := validateAgentUsable(
		ctx, s.db, "create agent inbox message", s.userID, s.workspaceID, input.AgentID,
	); err != nil {
		return nil, err
	}
	if accountID != nil {
		if err := validateAccountUsable(
			ctx, s.db, "create agent inbox message", s.workspaceID, input.AgentID, *accountID,
		); err != nil {
			return nil, err
		}
	}
	if topicID != nil {
		if err := validateTopicUsable(
			ctx, s.db, "create agent inbox message", s.workspaceID,
			input.AgentID, s.userID, *topicID,
		); err != nil {
			return nil, err
		}
	}

	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	rec, err := scanAgentInboxMessage(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_inbox_messages (
			agent_id, user_id, workspace_id, account_id, source_type, source_id,
			sender, title, preview, thread_key, received_at, read_at, topic_id,
			wake_claimed_at, wait_consumed_by, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4::uuid, $5, $6::uuid, $7, $8, $9, $10, $11, NULL,
			$12, NULL, '[]'::jsonb, $13, $13, $13
		)
		RETURNING %s`, agentInboxColumns),
		input.AgentID,
		s.userID,
		workspaceArg,
		nullableStringArg(accountID),
		input.SourceType,
		sourceID,
		input.Sender,
		nullableStringArg(input.Title),
		nullableStringArg(input.Preview),
		nullableStringArg(input.ThreadKey),
		input.ReceivedAt,
		nullableStringArg(topicID),
		now,
	))
	if err != nil {
		return nil, mapDBError("create agent inbox message", ctx, err)
	}
	return rec, nil
}

// FindBySource resolves one visible inbox row by its idempotent source key, or
// ErrNotFound.
func (s *AgentInboxStore) FindBySource(
	ctx context.Context,
	sourceType, sourceID string,
) (*AgentInboxMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find agent inbox message by source", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(sourceID)
	if err != nil {
		return nil, invalidInputError("find agent inbox message by source", "source id must be a valid uuid")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_inbox_messages.source_type = "+b.add(sourceType),
		"agent_inbox_messages.source_id = "+b.add(normalized)+"::uuid",
	)
	rec, err := scanAgentInboxMessage(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_inbox_messages WHERE %s LIMIT 1`,
		agentInboxColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find agent inbox message by source", ctx, err)
	}
	return rec, nil
}

// GetByID returns one visible inbox message or ErrNotFound.
func (s *AgentInboxStore) GetByID(
	ctx context.Context,
	id string,
) (*AgentInboxMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get agent inbox message", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_inbox_messages.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentInboxMessage(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_inbox_messages WHERE %s LIMIT 1`,
		agentInboxColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get agent inbox message", ctx, err)
	}
	return rec, nil
}

// List returns visible inbox messages newest-first, optionally filtered and
// paginated by the (received_at, id) keyset cursor.
func (s *AgentInboxStore) List(
	ctx context.Context,
	params ListAgentInboxMessagesParams,
) ([]*AgentInboxMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list agent inbox messages", ctx); err != nil {
		return nil, err
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 20
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		if err := validateAgentUsable(
			ctx, s.db, "list agent inbox messages", s.userID, s.workspaceID, *params.AgentID,
		); err != nil {
			return nil, err
		}
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions,
			"agent_inbox_messages.agent_id = "+b.add(*params.AgentID))
	}
	if params.AccountID != nil && strings.TrimSpace(*params.AccountID) != "" {
		normalized, err := normalizeID(*params.AccountID)
		if err != nil {
			return nil, invalidInputError("list agent inbox messages", "account id must be a valid uuid")
		}
		conditions = append(conditions,
			"agent_inbox_messages.account_id = "+b.add(normalized)+"::uuid")
	}
	if params.ThreadKey != nil && *params.ThreadKey != "" {
		conditions = append(conditions,
			"agent_inbox_messages.thread_key = "+b.add(*params.ThreadKey))
	}
	if params.Before != nil {
		normalized, err := normalizeID(params.Before.ID)
		if err != nil {
			return nil, invalidInputError("list agent inbox messages", "cursor id must be a valid uuid")
		}
		if params.Before.ReceivedAt.IsZero() {
			return nil, invalidInputError("list agent inbox messages", "cursor received_at is required")
		}
		receivedArg := b.add(params.Before.ReceivedAt)
		idArg := b.add(normalized)
		conditions = append(conditions, fmt.Sprintf(
			`(agent_inbox_messages.received_at < %s
				OR (agent_inbox_messages.received_at = %s
					AND agent_inbox_messages.id < %s::uuid))`,
			receivedArg, receivedArg, idArg))
	}
	if params.UnreadOnly {
		conditions = append(conditions, "agent_inbox_messages.read_at IS NULL")
	}
	if params.ReceivedAfter != nil {
		conditions = append(conditions,
			"agent_inbox_messages.received_at >= "+b.add(*params.ReceivedAfter))
	}
	if params.ReceivedBefore != nil {
		conditions = append(conditions,
			"agent_inbox_messages.received_at < "+b.add(*params.ReceivedBefore))
	}
	if params.FromContains != nil && *params.FromContains != "" {
		conditions = append(conditions,
			"agent_inbox_messages.sender ILIKE "+b.add("%"+*params.FromContains+"%"))
	}
	if params.SubjectContains != nil && *params.SubjectContains != "" {
		conditions = append(conditions,
			"agent_inbox_messages.title ILIKE "+b.add("%"+*params.SubjectContains+"%"))
	}
	if params.QueryContains != nil && *params.QueryContains != "" {
		pattern := b.add("%" + *params.QueryContains + "%")
		conditions = append(conditions, fmt.Sprintf(
			`(agent_inbox_messages.title ILIKE %s
				OR agent_inbox_messages.sender ILIKE %s
				OR agent_inbox_messages.preview ILIKE %s)`,
			pattern, pattern, pattern))
	}
	limitArg := b.add(limit)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_inbox_messages
		WHERE %s
		ORDER BY agent_inbox_messages.received_at DESC, agent_inbox_messages.id DESC
		LIMIT %s`,
		agentInboxColumns, strings.Join(conditions, " AND "), limitArg),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list agent inbox messages", ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentInboxMessageRecord, 0)
	for rows.Next() {
		rec, err := scanAgentInboxMessage(rows)
		if err != nil {
			return nil, mapDBError("list agent inbox messages", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list agent inbox messages", ctx, err)
	}
	return items, nil
}

// Update applies a partial patch to one visible inbox message.
func (s *AgentInboxStore) Update(
	ctx context.Context,
	id string,
	update AgentInboxMessageUpdate,
) (*AgentInboxMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update agent inbox message", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}

	if update.TopicID.Set && update.TopicID.Value != nil {
		topic := normalizedOptionalText(update.TopicID.Value)
		update.TopicID.Value = topic
		if topic != nil {
			lookup := &queryBuilder{}
			conditions := s.scopeConditions(lookup)
			conditions = append(conditions, "agent_inbox_messages.id = "+lookup.add(normalized)+"::uuid")
			var agentID, ownerUserID string
			err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT agent_id, user_id FROM agent_inbox_messages
				WHERE %s LIMIT 1`, strings.Join(conditions, " AND ")),
				lookup.args...,
			).Scan(&agentID, &ownerUserID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			if err != nil {
				return nil, mapDBError("update agent inbox message validate topic", ctx, err)
			}
			if err := validateTopicUsable(
				ctx, s.db, "update agent inbox message", s.workspaceID,
				agentID, ownerUserID, *topic,
			); err != nil {
				return nil, err
			}
		}
	}

	b := &queryBuilder{}
	sets := make([]string, 0, 6)
	if update.Title.Set {
		sets = append(sets, "title = "+b.add(nullableStringArg(update.Title.Value)))
	}
	if update.Preview.Set {
		sets = append(sets, "preview = "+b.add(nullableStringArg(update.Preview.Value)))
	}
	if update.ThreadKey.Set {
		sets = append(sets, "thread_key = "+b.add(nullableStringArg(update.ThreadKey.Value)))
	}
	if update.TopicID.Set {
		sets = append(sets, "topic_id = "+b.add(nullableStringArg(update.TopicID.Value)))
	}
	if update.ReadAt.Set {
		sets = append(sets, "read_at = "+b.add(nullableTimeArg(update.ReadAt.Value)))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_inbox_messages.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentInboxMessage(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), agentInboxColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update agent inbox message", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one visible inbox message.
func (s *AgentInboxStore) Delete(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete agent inbox message", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_inbox_messages.id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_inbox_messages WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return mapDBError("delete agent inbox message", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete agent inbox message", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkRead marks up to 200 visible messages read and returns the number of
// rows updated. Out-of-scope ids are silently skipped.
func (s *AgentInboxStore) MarkRead(ctx context.Context, ids []string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("mark agent inbox messages read", ctx); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if len(ids) > 200 {
		return 0, invalidInputError("mark agent inbox messages read", "at most 200 ids are allowed")
	}
	normalized := make([]string, 0, len(ids))
	for _, id := range ids {
		value, err := normalizeID(id)
		if err != nil {
			return 0, invalidInputError(
				"mark agent inbox messages read",
				"every id must be a valid uuid",
			)
		}
		normalized = append(normalized, value)
	}
	b := &queryBuilder{}
	now := s.now()
	readArg := b.add(now)
	updatedArg := b.add(now)
	conditions := s.scopeConditions(b)
	idPlaceholders := make([]string, 0, len(normalized))
	for _, id := range normalized {
		idPlaceholders = append(idPlaceholders, b.add(id)+"::uuid")
	}
	conditions = append(conditions,
		"agent_inbox_messages.id IN ("+strings.Join(idPlaceholders, ", ")+")")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages
		SET read_at = %s, updated_at = %s
		WHERE %s`,
		readArg, updatedArg, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("mark agent inbox messages read", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("mark agent inbox messages read", ctx, err)
	}
	return affected, nil
}

// MarkAllRead marks every unread visible message for an agent (optionally
// scoped to one account) read and returns the affected count.
func (s *AgentInboxStore) MarkAllRead(
	ctx context.Context,
	agentID string,
	accountID *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("mark agent inbox read", ctx); err != nil {
		return 0, err
	}
	if err := validateAgentUsable(
		ctx, s.db, "mark agent inbox read", s.userID, s.workspaceID, agentID,
	); err != nil {
		return 0, err
	}
	normalizedAccount, err := normalizedOptionalID(accountID)
	if err != nil {
		return 0, invalidInputError("mark agent inbox read", "account id must be a valid uuid")
	}
	b := &queryBuilder{}
	now := s.now()
	readArg := b.add(now)
	updatedArg := b.add(now)
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_inbox_messages.agent_id = "+b.add(agentID),
		"agent_inbox_messages.read_at IS NULL",
	)
	if normalizedAccount != nil {
		conditions = append(conditions,
			"agent_inbox_messages.account_id = "+b.add(*normalizedAccount)+"::uuid")
	}
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages
		SET read_at = %s, updated_at = %s
		WHERE %s`,
		readArg, updatedArg, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("mark agent inbox read", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("mark agent inbox read", ctx, err)
	}
	return affected, nil
}

// CountUnread counts unread visible messages for an agent (optionally scoped
// to one account).
func (s *AgentInboxStore) CountUnread(
	ctx context.Context,
	agentID string,
	accountID *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count unread agent inbox messages", ctx); err != nil {
		return 0, err
	}
	if err := validateAgentUsable(
		ctx, s.db, "count unread agent inbox messages", s.userID, s.workspaceID, agentID,
	); err != nil {
		return 0, err
	}
	normalizedAccount, err := normalizedOptionalID(accountID)
	if err != nil {
		return 0, invalidInputError(
			"count unread agent inbox messages",
			"account id must be a valid uuid",
		)
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_inbox_messages.agent_id = "+b.add(agentID),
		"agent_inbox_messages.read_at IS NULL",
	)
	if normalizedAccount != nil {
		conditions = append(conditions,
			"agent_inbox_messages.account_id = "+b.add(*normalizedAccount)+"::uuid")
	}
	var count int64
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM agent_inbox_messages WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&count)
	if err != nil {
		return 0, mapDBError("count unread agent inbox messages", ctx, err)
	}
	return count, nil
}
