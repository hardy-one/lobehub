package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const agentMailColumns = `id::text, agent_id, user_id, workspace_id, account_id::text,
	signal_id::text, direction, provider, provider_message_id, message_id, in_reply_to,
	"references", thread_key, from_address, from_name, "to", cc, reply_to, subject,
	text, attachments, codes, delivered_at, accessed_at, created_at, updated_at`

// AgentMailStore is the per-request PostgreSQL store for public.agent_mails.
// Reads and writes are constrained to the caller's personal/workspace scope
// plus the owning agent's visibility.
type AgentMailStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentMailStore creates a per-request agent mail store.
func NewAgentMailStore(db *sql.DB, opts AgentMailStoreOptions) *AgentMailStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentMailStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func agentMailConflictError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{ErrConflict, ErrAgentMailConflict},
		cause:     fmt.Errorf("%s", detail),
	}
}

func normalizeAgentMailAddress(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

func validateAgentMailDirection(direction string) error {
	switch direction {
	case "inbound", "outbound":
		return nil
	default:
		return invalidInputError("validate agent mail direction", "direction must be inbound or outbound")
	}
}

func encodeAgentMailAddressesArg(values []AgentMailAddress) (string, error) {
	if values == nil {
		values = []AgentMailAddress{}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("encode agent mail addresses: %w", err)
	}
	return string(raw), nil
}

func encodeAgentMailAttachmentsArg(values []AgentMailAttachment) (string, error) {
	if values == nil {
		values = []AgentMailAttachment{}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("encode agent mail attachments: %w", err)
	}
	return string(raw), nil
}

func encodeAgentMailStringsArg(values []string) (string, error) {
	if values == nil {
		values = []string{}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("encode agent mail string list: %w", err)
	}
	return string(raw), nil
}

func decodeAgentMailAddresses(raw []byte) ([]AgentMailAddress, error) {
	if len(raw) == 0 {
		return []AgentMailAddress{}, nil
	}
	var values []AgentMailAddress
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode agent mail addresses: %w", err)
	}
	if values == nil {
		values = []AgentMailAddress{}
	}
	return values, nil
}

func decodeAgentMailAttachments(raw []byte) ([]AgentMailAttachment, error) {
	if len(raw) == 0 {
		return []AgentMailAttachment{}, nil
	}
	var values []AgentMailAttachment
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode agent mail attachments: %w", err)
	}
	if values == nil {
		values = []AgentMailAttachment{}
	}
	return values, nil
}

func decodeAgentMailStrings(raw []byte) ([]string, error) {
	values, err := decodeStringList(raw)
	if err != nil {
		return nil, err
	}
	if values == nil {
		values = []string{}
	}
	return values, nil
}

func scanAgentMail(row rowScanner) (*AgentMailRecord, error) {
	var (
		rec            AgentMailRecord
		workspaceID    sql.NullString
		signalID       sql.NullString
		messageID      sql.NullString
		inReplyTo      sql.NullString
		threadKey      sql.NullString
		fromName       sql.NullString
		subject        sql.NullString
		referencesRaw  []byte
		toRaw          []byte
		ccRaw          []byte
		replyToRaw     []byte
		attachmentsRaw []byte
		codesRaw       []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.AgentID,
		&rec.UserID,
		&workspaceID,
		&rec.AccountID,
		&signalID,
		&rec.Direction,
		&rec.Provider,
		&rec.ProviderMessageID,
		&messageID,
		&inReplyTo,
		&referencesRaw,
		&threadKey,
		&rec.FromAddress,
		&fromName,
		&toRaw,
		&ccRaw,
		&replyToRaw,
		&subject,
		&rec.Text,
		&attachmentsRaw,
		&codesRaw,
		&rec.DeliveredAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.SignalID = nullableString(signalID)
	rec.MessageID = nullableString(messageID)
	rec.InReplyTo = nullableString(inReplyTo)
	rec.ThreadKey = nullableString(threadKey)
	rec.FromName = nullableString(fromName)
	rec.Subject = nullableString(subject)

	var err error
	if rec.References, err = decodeAgentMailStrings(referencesRaw); err != nil {
		return nil, err
	}
	if rec.To, err = decodeAgentMailAddresses(toRaw); err != nil {
		return nil, err
	}
	if rec.Cc, err = decodeAgentMailAddresses(ccRaw); err != nil {
		return nil, err
	}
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

func (s *AgentMailStore) scopeConditions(b *queryBuilder) []string {
	var conditions []string
	if s.workspaceID == "" {
		conditions = append(conditions,
			"agent_mails.user_id = "+b.add(s.userID),
			"agent_mails.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"agent_mails.workspace_id = "+b.add(s.workspaceID))
	}
	conditions = append(conditions,
		agentUsableExistsSQL(b, "agent_mails.agent_id", s.userID, s.workspaceID))
	return conditions
}

func validateAgentMailSignalUsable(
	ctx context.Context,
	q dbTX,
	op, userID, workspaceID, agentID, accountID, signalID string,
) error {
	b := &queryBuilder{}
	conditions := []string{"id = " + b.add(signalID) + "::uuid"}
	if workspaceID == "" {
		conditions = append(conditions,
			"user_id = "+b.add(userID),
			"workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(workspaceID))
	}
	conditions = append(conditions,
		"(agent_id IS NULL OR agent_id = "+b.add(agentID)+")",
		"(account_id IS NULL OR account_id = "+b.add(accountID)+"::uuid)",
	)
	var found int
	err := q.QueryRowContext(ctx,
		"SELECT 1 FROM signals WHERE "+strings.Join(conditions, " AND "),
		b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "signal is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate signal reference", ctx, err)
	}
	return nil
}

// Record inserts one provider message idempotently on
// (account_id, provider_message_id). When the message already exists in the
// caller's scope, the stored row is returned with created=false. A message
// owned by another scope returns ErrAgentMailConflict without leaking its row.
func (s *AgentMailStore) Record(
	ctx context.Context,
	input RecordAgentMailInput,
) (*AgentMailRecord, bool, error) {
	const op = "record agent mail"
	if s == nil || s.db == nil {
		return nil, false, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, false, err
	}
	if s.userID == "" {
		return nil, false, invalidInputError(op, "user id is required")
	}
	if strings.TrimSpace(input.AgentID) == "" || strings.TrimSpace(input.Provider) == "" ||
		strings.TrimSpace(input.ProviderMessageID) == "" ||
		strings.TrimSpace(input.FromAddress) == "" || input.DeliveredAt.IsZero() {
		return nil, false, invalidInputError(
			op, "agent, provider, provider message id, from address and delivered at are required",
		)
	}
	if err := validateAgentMailDirection(input.Direction); err != nil {
		return nil, false, err
	}
	accountID, err := normalizeID(input.AccountID)
	if err != nil {
		return nil, false, invalidInputError(op, "account id must be a valid uuid")
	}
	var signalID *string
	if input.SignalID != nil && strings.TrimSpace(*input.SignalID) != "" {
		normalized, err := normalizeID(*input.SignalID)
		if err != nil {
			return nil, false, invalidInputError(op, "signal id must be a valid uuid")
		}
		signalID = &normalized
	}

	if err := validateAgentUsable(ctx, s.db, op, s.userID, s.workspaceID, input.AgentID); err != nil {
		return nil, false, err
	}
	if err := validateAccountUsable(
		ctx, s.db, op, s.workspaceID, input.AgentID, accountID,
	); err != nil {
		return nil, false, err
	}
	if signalID != nil {
		if err := validateAgentMailSignalUsable(
			ctx, s.db, op, s.userID, s.workspaceID, input.AgentID, accountID, *signalID,
		); err != nil {
			return nil, false, err
		}
	}

	references, err := encodeAgentMailStringsArg(input.References)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	to, err := encodeAgentMailAddressesArg(input.To)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	cc, err := encodeAgentMailAddressesArg(input.Cc)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	replyTo, err := encodeAgentMailAddressesArg(input.ReplyTo)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	attachments, err := encodeAgentMailAttachmentsArg(input.Attachments)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	codes, err := encodeAgentMailStringsArg(input.Codes)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}

	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	rec, err := scanAgentMail(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_mails (
			agent_id, user_id, workspace_id, account_id, signal_id, direction,
			provider, provider_message_id, message_id, in_reply_to, "references",
			thread_key, from_address, from_name, "to", cc, reply_to, subject, text,
			attachments, codes, delivered_at, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4::uuid, $5::uuid, $6, $7, $8, $9, $10, $11::jsonb, $12,
			$13, $14, $15::jsonb, $16::jsonb, $17::jsonb, $18, $19, $20::jsonb,
			$21::jsonb, $22, $23, $23, $23
		)
		ON CONFLICT (account_id, provider_message_id) DO NOTHING
		RETURNING %s`, agentMailColumns),
		input.AgentID,
		s.userID,
		workspaceArg,
		accountID,
		nullableStringArg(signalID),
		input.Direction,
		input.Provider,
		input.ProviderMessageID,
		nullableStringArg(input.MessageID),
		nullableStringArg(input.InReplyTo),
		references,
		nullableStringArg(input.ThreadKey),
		normalizeAgentMailAddress(input.FromAddress),
		nullableStringArg(input.FromName),
		to,
		cc,
		replyTo,
		nullableStringArg(input.Subject),
		input.Text,
		attachments,
		codes,
		input.DeliveredAt,
		now,
	))
	if err == nil {
		return rec, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, mapDBError(op, ctx, err)
	}
	existing, findErr := s.FindByProviderMessage(ctx, accountID, input.ProviderMessageID)
	if findErr == nil {
		return existing, false, nil
	}
	if errors.Is(findErr, ErrNotFound) {
		return nil, false, agentMailConflictError(op, "provider message already recorded outside scope")
	}
	return nil, false, findErr
}

// FindByProviderMessage resolves one visible mail row by its idempotent
// (account_id, provider_message_id) key, or ErrNotFound.
func (s *AgentMailStore) FindByProviderMessage(
	ctx context.Context,
	accountID, providerMessageID string,
) (*AgentMailRecord, error) {
	const op = "find agent mail by provider message"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	normalizedAccount, err := normalizeID(accountID)
	if err != nil {
		return nil, invalidInputError(op, "account id must be a valid uuid")
	}
	if strings.TrimSpace(providerMessageID) == "" {
		return nil, invalidInputError(op, "provider message id is required")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_mails.account_id = "+b.add(normalizedAccount)+"::uuid",
		"agent_mails.provider_message_id = "+b.add(providerMessageID),
	)
	rec, err := scanAgentMail(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_mails WHERE %s LIMIT 1`,
		agentMailColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetByID returns one visible mail row or ErrNotFound.
func (s *AgentMailStore) GetByID(ctx context.Context, id string) (*AgentMailRecord, error) {
	const op = "get agent mail"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_mails.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentMail(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_mails WHERE %s LIMIT 1`,
		agentMailColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// List returns visible mail rows newest-first, optionally filtered and
// paginated by the (delivered_at, id) keyset cursor.
func (s *AgentMailStore) List(
	ctx context.Context,
	params ListAgentMailsParams,
) ([]*AgentMailRecord, error) {
	const op = "list agent mail"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 20
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		if err := validateAgentUsable(
			ctx, s.db, op, s.userID, s.workspaceID, *params.AgentID,
		); err != nil {
			return nil, err
		}
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions,
			"agent_mails.agent_id = "+b.add(*params.AgentID))
	}
	if params.AccountID != nil && strings.TrimSpace(*params.AccountID) != "" {
		normalized, err := normalizeID(*params.AccountID)
		if err != nil {
			return nil, invalidInputError(op, "account id must be a valid uuid")
		}
		conditions = append(conditions,
			"agent_mails.account_id = "+b.add(normalized)+"::uuid")
	}
	if params.Direction != nil && strings.TrimSpace(*params.Direction) != "" {
		if err := validateAgentMailDirection(*params.Direction); err != nil {
			return nil, err
		}
		conditions = append(conditions,
			"agent_mails.direction = "+b.add(*params.Direction))
	}
	if params.Provider != nil && strings.TrimSpace(*params.Provider) != "" {
		conditions = append(conditions,
			"agent_mails.provider = "+b.add(*params.Provider))
	}
	if params.ThreadKey != nil && *params.ThreadKey != "" {
		conditions = append(conditions,
			"agent_mails.thread_key = "+b.add(*params.ThreadKey))
	}
	if params.Before != nil {
		normalized, err := normalizeID(params.Before.ID)
		if err != nil {
			return nil, invalidInputError(op, "cursor id must be a valid uuid")
		}
		if params.Before.DeliveredAt.IsZero() {
			return nil, invalidInputError(op, "cursor delivered_at is required")
		}
		deliveredArg := b.add(params.Before.DeliveredAt)
		idArg := b.add(normalized)
		conditions = append(conditions, fmt.Sprintf(
			`(agent_mails.delivered_at < %s
				OR (agent_mails.delivered_at = %s
					AND agent_mails.id < %s::uuid))`,
			deliveredArg, deliveredArg, idArg))
	}
	if params.DeliveredAfter != nil {
		conditions = append(conditions,
			"agent_mails.delivered_at >= "+b.add(*params.DeliveredAfter))
	}
	if params.DeliveredBefore != nil {
		conditions = append(conditions,
			"agent_mails.delivered_at < "+b.add(*params.DeliveredBefore))
	}
	if params.FromContains != nil && *params.FromContains != "" {
		pattern := b.add("%" + *params.FromContains + "%")
		conditions = append(conditions, fmt.Sprintf(
			`(agent_mails.from_address ILIKE %s
				OR coalesce(agent_mails.from_name, '') ILIKE %s)`,
			pattern, pattern))
	}
	if params.SubjectContains != nil && *params.SubjectContains != "" {
		conditions = append(conditions,
			"coalesce(agent_mails.subject, '') ILIKE "+b.add("%"+*params.SubjectContains+"%"))
	}
	if params.QueryContains != nil && *params.QueryContains != "" {
		pattern := b.add("%" + *params.QueryContains + "%")
		conditions = append(conditions, fmt.Sprintf(
			`(coalesce(agent_mails.subject, '') ILIKE %s
				OR agent_mails.text ILIKE %s
				OR agent_mails.from_address ILIKE %s
				OR coalesce(agent_mails.from_name, '') ILIKE %s)`,
			pattern, pattern, pattern, pattern))
	}
	limitArg := b.add(limit)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_mails
		WHERE %s
		ORDER BY agent_mails.delivered_at DESC, agent_mails.id DESC
		LIMIT %s`,
		agentMailColumns, strings.Join(conditions, " AND "), limitArg),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentMailRecord, 0)
	for rows.Next() {
		rec, err := scanAgentMail(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// ListThread returns one visible account's thread oldest-first, matching
// baseline AgentMailModel.listThread.
func (s *AgentMailStore) ListThread(
	ctx context.Context,
	accountID, threadKey string,
) ([]*AgentMailRecord, error) {
	const op = "list agent mail thread"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(accountID)
	if err != nil {
		return nil, invalidInputError(op, "account id must be a valid uuid")
	}
	if strings.TrimSpace(threadKey) == "" {
		return nil, invalidInputError(op, "thread key is required")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_mails.account_id = "+b.add(normalized)+"::uuid",
		"agent_mails.thread_key = "+b.add(threadKey),
	)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_mails
		WHERE %s
		ORDER BY agent_mails.delivered_at ASC, agent_mails.id ASC`,
		agentMailColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentMailRecord, 0)
	for rows.Next() {
		rec, err := scanAgentMail(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// ListMailboxes returns visible mail-capable agent_accounts rows with message
// and thread counts derived from agent_mails.
func (s *AgentMailStore) ListMailboxes(
	ctx context.Context,
	params ListAgentMailboxesParams,
) ([]*AgentMailboxRecord, error) {
	const op = "list agent mailboxes"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		if err := validateAgentUsable(
			ctx, s.db, op, s.userID, s.workspaceID, *params.AgentID,
		); err != nil {
			return nil, err
		}
	}
	b := &queryBuilder{}
	conditions := []string{"acct.kind = 'mail'"}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"acct.user_id = "+b.add(s.userID),
			"acct.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"acct.workspace_id = "+b.add(s.workspaceID))
	}
	conditions = append(conditions,
		agentUsableExistsSQL(b, "acct.agent_id", s.userID, s.workspaceID))
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, "acct.agent_id = "+b.add(*params.AgentID))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT acct.id::text, acct.agent_id, acct.provider, acct.identifier, acct.display_name,
			acct.status, count(m.id), count(DISTINCT m.thread_key), max(m.delivered_at)
		FROM agent_accounts acct
		LEFT JOIN agent_mails m ON m.account_id = acct.id
		WHERE %s
		GROUP BY acct.id, acct.agent_id, acct.provider, acct.identifier, acct.display_name,
			acct.status, acct.created_at
		ORDER BY acct.created_at DESC, acct.id DESC`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentMailboxRecord, 0)
	for rows.Next() {
		var (
			rec             AgentMailboxRecord
			displayName     sql.NullString
			lastDeliveredAt sql.NullTime
		)
		if err := rows.Scan(
			&rec.ID,
			&rec.AgentID,
			&rec.Provider,
			&rec.Identifier,
			&displayName,
			&rec.Status,
			&rec.MessageCount,
			&rec.ThreadCount,
			&lastDeliveredAt,
		); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		rec.DisplayName = nullableString(displayName)
		rec.LastDeliveredAt = nullableTime(lastDeliveredAt)
		items = append(items, &rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// MarkRead touches accessed_at (and updated_at) for one visible mail row as
// its read receipt.
func (s *AgentMailStore) MarkRead(ctx context.Context, id string) (*AgentMailRecord, error) {
	const op = "mark agent mail read"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	now := s.now()
	nowArg := b.add(now)
	updatedArg := b.add(now)
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_mails.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentMail(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_mails
		SET accessed_at = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		nowArg, updatedArg, strings.Join(conditions, " AND "), agentMailColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one visible mail row.
func (s *AgentMailStore) Delete(ctx context.Context, id string) error {
	const op = "delete agent mail"
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_mails.id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_mails WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func normalizeAgentMailCandidate(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// HasSentInThreadTo reports whether the agent sent mail in threadKey to
// address (To or Cc). It is unscoped because the inbound edge asks before any
// user/workspace is known.
func (s *AgentMailStore) HasSentInThreadTo(
	ctx context.Context,
	accountID, address, threadKey string,
) (bool, error) {
	const op = "has sent in thread to"
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return false, err
	}
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(address) == "" ||
		strings.TrimSpace(threadKey) == "" {
		return false, nil
	}
	var found int
	err := s.db.QueryRowContext(ctx, `
		SELECT 1 FROM agent_mails
		WHERE account_id = $1::uuid
		  AND thread_key = $2
		  AND direction = 'outbound'
		  AND EXISTS (
			SELECT 1 FROM jsonb_array_elements("to" || cc) AS recipient
			WHERE lower(recipient->>'address') = $3
		  )
		LIMIT 1`, accountID, threadKey, normalizeAgentMailAddress(address)).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return true, nil
}

// FindTextFromOtherSender returns the sender of the newest inbound mail from
// someone other than recipient at/after since whose compacted subject+body
// contains any already-normalized candidate.
func (s *AgentMailStore) FindTextFromOtherSender(
	ctx context.Context,
	agentID string,
	candidates []string,
	recipient string,
	since time.Time,
) (string, bool, error) {
	const op = "find text from other sender"
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return "", false, err
	}
	if s.userID == "" {
		return "", false, invalidInputError(op, "user id is required")
	}
	normalized := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		value := normalizeAgentMailCandidate(candidate)
		if value != "" {
			normalized = append(normalized, value)
		}
	}
	if len(normalized) == 0 || strings.TrimSpace(agentID) == "" {
		return "", false, nil
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", false, invalidInputError(op, "invalid candidates")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_mails.agent_id = "+b.add(agentID),
		"agent_mails.direction = 'inbound'",
		"agent_mails.delivered_at >= "+b.add(since),
		"agent_mails.from_address <> "+b.add(normalizeAgentMailAddress(recipient)),
		fmt.Sprintf(`EXISTS (
			SELECT 1 FROM jsonb_array_elements_text(%s::jsonb) AS candidate
			WHERE strpos(lower(regexp_replace(
				coalesce(agent_mails.subject, '') || ' ' || agent_mails.text,
				'[^0-9A-Za-z]', '', 'g')), candidate) > 0
		)`, b.add(string(encoded))),
	)
	var from string
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT agent_mails.from_address FROM agent_mails
		WHERE %s
		ORDER BY agent_mails.delivered_at DESC, agent_mails.id DESC
		LIMIT 1`, strings.Join(conditions, " AND ")), b.args...).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapDBError(op, ctx, err)
	}
	return from, true, nil
}

// ListCodesFromOtherSenders returns every distinct code extracted from inbound
// mail sent by someone other than recipient at/after since.
func (s *AgentMailStore) ListCodesFromOtherSenders(
	ctx context.Context,
	agentID, recipient string,
	since time.Time,
) ([]AgentMailCodeSender, error) {
	const op = "list codes from other senders"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, invalidInputError(op, "user id is required")
	}
	if strings.TrimSpace(agentID) == "" {
		return []AgentMailCodeSender{}, nil
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_mails.agent_id = "+b.add(agentID),
		"agent_mails.direction = 'inbound'",
		"agent_mails.delivered_at >= "+b.add(since),
		"agent_mails.from_address <> "+b.add(normalizeAgentMailAddress(recipient)),
	)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT DISTINCT code, agent_mails.from_address
		FROM agent_mails
		CROSS JOIN LATERAL jsonb_array_elements_text(agent_mails.codes) AS code
		WHERE %s
		ORDER BY 1, 2`, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]AgentMailCodeSender, 0)
	for rows.Next() {
		var item AgentMailCodeSender
		if scanErr := rows.Scan(&item.Code, &item.From); scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// FindSecretRepeatedFromOtherSender returns the sender of the newest inbound
// mail from someone other than recipient at/after since carrying a secret
// (link, long token, or mixed alnum run) that appears inside compactText after
// stripping non-alphanumerics.
func (s *AgentMailStore) FindSecretRepeatedFromOtherSender(
	ctx context.Context,
	agentID, compactText, recipient string,
	since time.Time,
) (string, bool, error) {
	const op = "find secret repeated from other sender"
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return "", false, err
	}
	if s.userID == "" {
		return "", false, invalidInputError(op, "user id is required")
	}
	compact := normalizeAgentMailCandidate(compactText)
	if compact == "" || strings.TrimSpace(agentID) == "" {
		return "", false, nil
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"agent_mails.agent_id = "+b.add(agentID),
		"agent_mails.direction = 'inbound'",
		"agent_mails.delivered_at >= "+b.add(since),
		"agent_mails.from_address <> "+b.add(normalizeAgentMailAddress(recipient)),
	)
	source := "coalesce(agent_mails.subject, '') || ' ' || agent_mails.text"
	urlPattern := b.add(`(https?://[^]<>"')[:space:]]+)`)
	longPattern := b.add(`([0-9A-Za-z_+./=-]{20,})`)
	alnumPattern := b.add(`([0-9A-Za-z]{6,})`)
	compactArg := b.add(compact)
	secrets := fmt.Sprintf(`(
		SELECT lower(regexp_replace(m[1], '[^0-9A-Za-z]', '', 'g')) AS secret
		FROM regexp_matches(%s, %s, 'g') AS m
		UNION ALL
		SELECT lower(regexp_replace(m[1], '[^0-9A-Za-z]', '', 'g'))
		FROM regexp_matches(%s, %s, 'g') AS m
		UNION ALL
		SELECT lower(m[1])
		FROM regexp_matches(%s, %s, 'g') AS m
		WHERE m[1] ~ '[0-9]' AND m[1] ~ '[A-Za-z]'
	)`, source, urlPattern, source, longPattern, source, alnumPattern)
	conditions = append(conditions, fmt.Sprintf(`EXISTS (
		SELECT 1 FROM %s AS s
		WHERE length(s.secret) >= 6 AND strpos(%s, s.secret) > 0
	)`, secrets, compactArg))
	var from string
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT agent_mails.from_address FROM agent_mails
		WHERE %s
		ORDER BY agent_mails.delivered_at DESC, agent_mails.id DESC
		LIMIT 1`, strings.Join(conditions, " AND ")), b.args...).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapDBError(op, ctx, err)
	}
	return from, true, nil
}
