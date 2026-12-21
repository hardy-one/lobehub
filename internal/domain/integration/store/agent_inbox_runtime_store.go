package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AgentInboxWakeLease matches WAKE_CLAIM_LEASE_SECONDS = 10 minutes.
const AgentInboxWakeLease = 10 * time.Minute

const agentInboxEntryColumns = `agent_inbox_messages.id::text,
	agent_inbox_messages.agent_id,
	agent_inbox_messages.user_id,
	agent_inbox_messages.workspace_id,
	agent_inbox_messages.account_id::text,
	agent_inbox_messages.source_type,
	agent_inbox_messages.source_id::text,
	agent_inbox_messages.sender,
	agent_inbox_messages.title,
	agent_inbox_messages.preview,
	agent_inbox_messages.thread_key,
	agent_inbox_messages.received_at,
	agent_inbox_messages.read_at,
	agent_inbox_messages.topic_id,
	agent_inbox_messages.created_at,
	agent_inbox_messages.updated_at,
	m.message_id,
	m.provider_message_id,
	COALESCE(m."to"->0->>'address', ''),
	COALESCE(m.reply_to, '[]'::jsonb),
	COALESCE(m.attachments, '[]'::jsonb),
	COALESCE(m.codes, '[]'::jsonb),
	COALESCE(m.text, '')`

const agentInboxEntryFrom = `FROM agent_inbox_messages
	LEFT JOIN agent_mails m
		ON agent_inbox_messages.source_type = 'mail'
		AND m.id = agent_inbox_messages.source_id`

// AgentInboxEntryRecord is one inbox item joined with its mail content when
// the source is mail. Non-mail sources keep empty mail fields.
type AgentInboxEntryRecord struct {
	ID                string
	AgentID           string
	UserID            string
	WorkspaceID       *string
	AccountID         *string
	SourceType        string
	SourceID          string
	From              string
	Subject           *string
	Preview           *string
	ThreadKey         *string
	ReceivedAt        time.Time
	ReadAt            *time.Time
	TopicID           *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	MessageID         *string
	ProviderMessageID *string
	To                string
	ReplyTo           []AgentMailAddress
	Attachments       []AgentMailAttachment
	Codes             []string
	Text              string
}

func scanAgentInboxEntry(row rowScanner) (*AgentInboxEntryRecord, error) {
	var (
		rec             AgentInboxEntryRecord
		workspaceID     sql.NullString
		accountID       sql.NullString
		title           sql.NullString
		preview         sql.NullString
		threadKey       sql.NullString
		readAt          sql.NullTime
		topicID         sql.NullString
		messageID       sql.NullString
		providerMsgID   sql.NullString
		replyToRaw      []byte
		attachmentsRaw  []byte
		codesRaw        []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.AgentID,
		&rec.UserID,
		&workspaceID,
		&accountID,
		&rec.SourceType,
		&rec.SourceID,
		&rec.From,
		&title,
		&preview,
		&threadKey,
		&rec.ReceivedAt,
		&readAt,
		&topicID,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&messageID,
		&providerMsgID,
		&rec.To,
		&replyToRaw,
		&attachmentsRaw,
		&codesRaw,
		&rec.Text,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AccountID = nullableString(accountID)
	rec.Subject = nullableString(title)
	rec.Preview = nullableString(preview)
	rec.ThreadKey = nullableString(threadKey)
	rec.ReadAt = nullableTime(readAt)
	rec.TopicID = nullableString(topicID)
	rec.MessageID = nullableString(messageID)
	rec.ProviderMessageID = nullableString(providerMsgID)
	var err error
	if rec.ReplyTo, err = decodeAgentMailAddresses(replyToRaw); err != nil {
		return nil, err
	}
	if rec.Attachments, err = decodeAgentMailAttachments(attachmentsRaw); err != nil {
		return nil, err
	}
	if rec.Codes, err = decodeAgentMailStrings(codesRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetEntry returns one visible inbox entry with joined mail content.
func (s *AgentInboxStore) GetEntry(ctx context.Context, id string) (*AgentInboxEntryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get agent inbox entry", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_inbox_messages.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentInboxEntry(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s %s WHERE %s LIMIT 1`,
		agentInboxEntryColumns, agentInboxEntryFrom, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get agent inbox entry", ctx, err)
	}
	return rec, nil
}

// ListEntries lists visible inbox entries with joined mail content,
// newest-first with the same keyset/filter semantics as List.
func (s *AgentInboxStore) ListEntries(
	ctx context.Context,
	params ListAgentInboxMessagesParams,
) ([]*AgentInboxEntryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list agent inbox entries", ctx); err != nil {
		return nil, err
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 20
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		if err := validateAgentUsable(
			ctx, s.db, "list agent inbox entries", s.userID, s.workspaceID, *params.AgentID,
		); err != nil {
			return nil, err
		}
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, "agent_inbox_messages.agent_id = "+b.add(*params.AgentID))
	}
	if params.AccountID != nil && strings.TrimSpace(*params.AccountID) != "" {
		normalized, err := normalizeID(*params.AccountID)
		if err != nil {
			return nil, invalidInputError("list agent inbox entries", "account id must be a valid uuid")
		}
		conditions = append(conditions, "agent_inbox_messages.account_id = "+b.add(normalized)+"::uuid")
	}
	if params.ThreadKey != nil && *params.ThreadKey != "" {
		conditions = append(conditions, "agent_inbox_messages.thread_key = "+b.add(*params.ThreadKey))
	}
	if params.Before != nil {
		normalized, err := normalizeID(params.Before.ID)
		if err != nil {
			return nil, invalidInputError("list agent inbox entries", "cursor id must be a valid uuid")
		}
		if params.Before.ReceivedAt.IsZero() {
			return nil, invalidInputError("list agent inbox entries", "cursor received_at is required")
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
		conditions = append(conditions, "agent_inbox_messages.received_at >= "+b.add(*params.ReceivedAfter))
	}
	if params.ReceivedBefore != nil {
		conditions = append(conditions, "agent_inbox_messages.received_at < "+b.add(*params.ReceivedBefore))
	}
	if params.FromContains != nil && *params.FromContains != "" {
		conditions = append(conditions, "agent_inbox_messages.sender ILIKE "+b.add("%"+*params.FromContains+"%"))
	}
	if params.SubjectContains != nil && *params.SubjectContains != "" {
		conditions = append(conditions, "agent_inbox_messages.title ILIKE "+b.add("%"+*params.SubjectContains+"%"))
	}
	if params.QueryContains != nil && *params.QueryContains != "" {
		pattern := b.add("%" + *params.QueryContains + "%")
		conditions = append(conditions, fmt.Sprintf(
			`(agent_inbox_messages.title ILIKE %s
				OR agent_inbox_messages.sender ILIKE %s
				OR agent_inbox_messages.preview ILIKE %s)`,
			pattern, pattern, pattern))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s %s
		WHERE %s
		ORDER BY agent_inbox_messages.received_at DESC, agent_inbox_messages.id DESC
		LIMIT %s`,
		agentInboxEntryColumns, agentInboxEntryFrom,
		strings.Join(conditions, " AND "), b.add(limit)),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list agent inbox entries", ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentInboxEntryRecord, 0)
	for rows.Next() {
		rec, err := scanAgentInboxEntry(rows)
		if err != nil {
			return nil, mapDBError("list agent inbox entries", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate agent inbox entries", ctx, err)
	}
	return items, nil
}

// ListEntriesByIDs loads visible inbox entries by id oldest-first.
func (s *AgentInboxStore) ListEntriesByIDs(
	ctx context.Context,
	ids []string,
) ([]*AgentInboxEntryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list agent inbox entries by ids", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*AgentInboxEntryRecord{}, nil
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	placeholders := make([]string, 0, len(ids))
	for _, id := range ids {
		normalized, err := normalizeID(id)
		if err != nil {
			return nil, invalidInputError("list agent inbox entries by ids", "every id must be a valid uuid")
		}
		placeholders = append(placeholders, b.add(normalized)+"::uuid")
	}
	conditions = append(conditions,
		"agent_inbox_messages.id IN ("+strings.Join(placeholders, ", ")+")")
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s %s WHERE %s
		ORDER BY agent_inbox_messages.received_at ASC, agent_inbox_messages.id ASC`,
		agentInboxEntryColumns, agentInboxEntryFrom, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list agent inbox entries by ids", ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentInboxEntryRecord, 0, len(ids))
	for rows.Next() {
		rec, err := scanAgentInboxEntry(rows)
		if err != nil {
			return nil, mapDBError("list agent inbox entries by ids", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate agent inbox entries by ids", ctx, err)
	}
	return items, nil
}

// ClaimWake atomically claims one unread unclaimed (or lease-expired) inbox
// item for a wake run. It returns false when the item is already read, claimed
// by a live lease or outside scope.
func (s *AgentInboxStore) ClaimWake(ctx context.Context, id string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("claim agent inbox wake", ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return false, err
	}
	now := s.now()
	cutoff := now.Add(-AgentInboxWakeLease)
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_inbox_messages.id = "+b.add(normalized)+"::uuid",
		"agent_inbox_messages.read_at IS NULL",
		"(agent_inbox_messages.wake_claimed_at IS NULL OR agent_inbox_messages.wake_claimed_at < "+b.add(cutoff)+")",
	)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages
		SET wake_claimed_at = %s
		WHERE %s`,
		b.add(now), strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return false, mapDBError("claim agent inbox wake", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("claim agent inbox wake", ctx, err)
	}
	return affected > 0, nil
}

// ReleaseWake clears a wake claim lease on one visible item.
func (s *AgentInboxStore) ReleaseWake(ctx context.Context, id string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("release agent inbox wake", ctx); err != nil {
		return false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return false, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_inbox_messages.id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages SET wake_claimed_at = NULL
		WHERE %s`, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return false, mapDBError("release agent inbox wake", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("release agent inbox wake", ctx, err)
	}
	return affected > 0, nil
}

// MarkWoken marks one visible inbox item read (without overwriting an
// existing read_at) and optionally records its topic.
func (s *AgentInboxStore) MarkWoken(
	ctx context.Context,
	id string,
	topicID *string,
) (*AgentInboxMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("mark agent inbox woken", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := []string{
		"read_at = COALESCE(read_at, " + b.add(s.now()) + ")",
	}
	if topicID != nil && strings.TrimSpace(*topicID) != "" {
		sets = append(sets, "topic_id = "+b.add(strings.TrimSpace(*topicID)))
	}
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
		return nil, mapDBError("mark agent inbox woken", ctx, err)
	}
	return rec, nil
}

// MarkManyWoken marks several visible inbox items read and optionally records
// their topic, returning the affected count.
func (s *AgentInboxStore) MarkManyWoken(
	ctx context.Context,
	ids []string,
	topicID *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("mark many agent inbox woken", ctx); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	b := &queryBuilder{}
	sets := []string{
		"read_at = COALESCE(read_at, " + b.add(s.now()) + ")",
	}
	if topicID != nil && strings.TrimSpace(*topicID) != "" {
		sets = append(sets, "topic_id = "+b.add(strings.TrimSpace(*topicID)))
	}
	conditions := s.scopeConditions(b)
	placeholders := make([]string, 0, len(ids))
	for _, id := range ids {
		normalized, err := normalizeID(id)
		if err != nil {
			return 0, invalidInputError("mark many agent inbox woken", "every id must be a valid uuid")
		}
		placeholders = append(placeholders, b.add(normalized)+"::uuid")
	}
	conditions = append(conditions,
		"agent_inbox_messages.id IN ("+strings.Join(placeholders, ", ")+")")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages SET %s WHERE %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("mark many agent inbox woken", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("mark many agent inbox woken", ctx, err)
	}
	return affected, nil
}

// ClaimDigest claims up to limit deferred-for-digest mail items of one
// account received at or after since, oldest first, using FOR UPDATE SKIP
// LOCKED and the same 10-minute wake lease. It returns the claimed ids in
// candidate order.
func (s *AgentInboxStore) ClaimDigest(
	ctx context.Context,
	accountID string,
	limit int,
	since time.Time,
) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("claim agent inbox digest", ctx); err != nil {
		return nil, err
	}
	normalizedAccount, err := normalizeID(accountID)
	if err != nil {
		return nil, invalidInputError("claim agent inbox digest", "account id must be a valid uuid")
	}
	if limit <= 0 {
		return nil, invalidInputError("claim agent inbox digest", "limit must be positive")
	}
	now := s.now()
	cutoff := now.Add(-AgentInboxWakeLease)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("claim agent inbox digest", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_inbox_messages.account_id = "+b.add(normalizedAccount)+"::uuid",
		"agent_inbox_messages.read_at IS NULL",
		"agent_inbox_messages.received_at >= "+b.add(since),
		"(agent_inbox_messages.wake_claimed_at IS NULL OR agent_inbox_messages.wake_claimed_at < "+b.add(cutoff)+")",
		`EXISTS (
			SELECT 1 FROM agent_mails
			JOIN signal_decisions ON signal_decisions.signal_id = agent_mails.signal_id
			WHERE agent_mails.id = agent_inbox_messages.source_id
				AND agent_inbox_messages.source_type = 'mail'
				AND signal_decisions.outcome = 'defer'
		)`,
	)
	limitArg := b.add(limit)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT agent_inbox_messages.id::text
		FROM agent_inbox_messages
		WHERE %s
		ORDER BY agent_inbox_messages.received_at ASC, agent_inbox_messages.id ASC
		LIMIT %s
		FOR UPDATE SKIP LOCKED`,
		strings.Join(conditions, " AND "), limitArg),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("select agent inbox digest candidates", ctx, err)
	}
	candidates := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, mapDBError("scan agent inbox digest candidate", ctx, err)
		}
		candidates = append(candidates, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate agent inbox digest candidates", ctx, err)
	}
	_ = rows.Close()
	if len(candidates) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("claim agent inbox digest", ctx, err)
		}
		return []string{}, nil
	}

	updateBuilder := &queryBuilder{}
	updateConditions := s.scopeConditions(updateBuilder)
	idPlaceholders := make([]string, 0, len(candidates))
	for _, id := range candidates {
		idPlaceholders = append(idPlaceholders, updateBuilder.add(id)+"::uuid")
	}
	updateConditions = append(updateConditions,
		"agent_inbox_messages.id IN ("+strings.Join(idPlaceholders, ", ")+")",
		"agent_inbox_messages.read_at IS NULL",
		"(agent_inbox_messages.wake_claimed_at IS NULL OR agent_inbox_messages.wake_claimed_at < "+updateBuilder.add(cutoff)+")",
	)
	claimedRows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages
		SET wake_claimed_at = %s
		WHERE %s
		RETURNING id::text`,
		updateBuilder.add(now), strings.Join(updateConditions, " AND ")),
		updateBuilder.args...,
	)
	if err != nil {
		return nil, mapDBError("claim agent inbox digest items", ctx, err)
	}
	claimed := make(map[string]struct{}, len(candidates))
	for claimedRows.Next() {
		var id string
		if err := claimedRows.Scan(&id); err != nil {
			_ = claimedRows.Close()
			return nil, mapDBError("scan claimed agent inbox digest", ctx, err)
		}
		claimed[id] = struct{}{}
	}
	if err := claimedRows.Err(); err != nil {
		_ = claimedRows.Close()
		return nil, mapDBError("iterate claimed agent inbox digest", ctx, err)
	}
	_ = claimedRows.Close()
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("claim agent inbox digest", ctx, err)
	}
	result := make([]string, 0, len(claimed))
	for _, id := range candidates {
		if _, ok := claimed[id]; ok {
			result = append(result, id)
		}
	}
	return result, nil
}

// CountRecent counts visible inbox items for one account received at or after
// since, optionally from one exact sender.
func (s *AgentInboxStore) CountRecent(
	ctx context.Context,
	accountID string,
	from *string,
	since time.Time,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count recent agent inbox messages", ctx); err != nil {
		return 0, err
	}
	normalizedAccount, err := normalizeID(accountID)
	if err != nil {
		return 0, invalidInputError("count recent agent inbox messages", "account id must be a valid uuid")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_inbox_messages.account_id = "+b.add(normalizedAccount)+"::uuid",
		"agent_inbox_messages.created_at >= "+b.add(since),
	)
	if from != nil && strings.TrimSpace(*from) != "" {
		conditions = append(conditions, "agent_inbox_messages.sender = "+b.add(strings.TrimSpace(*from)))
	}
	var count int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM agent_inbox_messages
		WHERE %s`, strings.Join(conditions, " AND ")), b.args...).Scan(&count); err != nil {
		return 0, mapDBError("count recent agent inbox messages", ctx, err)
	}
	return count, nil
}

// MarkWaitConsumed records that a wait in operationID handed one visible inbox
// item to the model.
func (s *AgentInboxStore) MarkWaitConsumed(
	ctx context.Context,
	id, operationID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("mark agent inbox wait consumed", ctx); err != nil {
		return false, err
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		return false, invalidInputError("mark agent inbox wait consumed", "operation id is required")
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return false, err
	}
	b := &queryBuilder{}
	sets := []string{
		"wait_consumed_by = wait_consumed_by || to_jsonb(" + b.add(operationID) + "::text)",
	}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_inbox_messages.id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE agent_inbox_messages SET %s WHERE %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return false, mapDBError("mark agent inbox wait consumed", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("mark agent inbox wait consumed", ctx, err)
	}
	return affected > 0, nil
}
