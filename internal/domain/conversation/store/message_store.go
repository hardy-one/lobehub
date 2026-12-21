package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// MessageStore is the PostgreSQL store for public.messages. It is immutable
// after construction and safe for concurrent use; construct one per request so
// UserID, WorkspaceID and IncludeShareVisitor never leak across requests.
type MessageStore struct {
	db                  *sql.DB
	userID              string
	workspaceID         string
	includeShareVisitor bool
	now                 func() time.Time
}

// NewMessageStore creates a per-request message store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewMessageStore(db *sql.DB, opts MessageStoreOptions) *MessageStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &MessageStore{
		db:                  db,
		userID:              opts.UserID,
		workspaceID:         normalizeWorkspaceID(opts.WorkspaceID),
		includeShareVisitor: opts.IncludeShareVisitor,
		now:                 now,
	}
}

func normalizeCreateMessage(input CreateMessageInput, op string) (CreateMessageInput, error) {
	if !core.IsValidMessageRole(input.Role) {
		return CreateMessageInput{}, invalidInputError(op, "message role is not a known role")
	}
	refs := normalizeMessageRefs(messageReferences{
		TopicID:        input.TopicID,
		SessionID:      input.SessionID,
		AgentID:        input.AgentID,
		GroupID:        input.GroupID,
		ThreadID:       input.ThreadID,
		ParentID:       input.ParentID,
		QuotaID:        input.QuotaID,
		MessageGroupID: input.MessageGroupID,
	})
	// Baseline buildMessageInsertValue: a group message never populates
	// sessionId.
	if refs.GroupID != nil {
		refs.SessionID = nil
	}
	input.TopicID = refs.TopicID
	input.SessionID = refs.SessionID
	input.AgentID = refs.AgentID
	input.GroupID = refs.GroupID
	input.ThreadID = refs.ThreadID
	input.ParentID = refs.ParentID
	input.QuotaID = refs.QuotaID
	input.MessageGroupID = refs.MessageGroupID

	if input.Content != nil {
		sanitized := core.SanitizeNullBytes(*input.Content)
		input.Content = &sanitized
	}
	input.Metadata, input.Usage = core.PrepareCreateMessageUsage(input.Usage, input.Metadata)
	return input, nil
}

func (s *MessageStore) insertMessage(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	input CreateMessageInput,
	now time.Time,
) (*MessageRecord, error) {
	input, err := normalizeCreateMessage(input, op)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, idErr := kernel.NewPrefixedIDSize(kernel.NamespaceMessages, 18)
		if idErr != nil {
			return nil, fmt.Errorf("conversation/store: %s: generate message id: %w", op, idErr)
		}
		id = generated.String()
	}
	if err := s.validateMessageReferences(ctx, tx, op, messageReferences{
		TopicID:        input.TopicID,
		SessionID:      input.SessionID,
		AgentID:        input.AgentID,
		GroupID:        input.GroupID,
		ThreadID:       input.ThreadID,
		ParentID:       input.ParentID,
		QuotaID:        input.QuotaID,
		MessageGroupID: input.MessageGroupID,
	}); err != nil {
		return nil, err
	}

	favorite := false
	if input.Favorite != nil {
		favorite = *input.Favorite
	}
	editorDataArg, err := encodeJSONValueArg(input.EditorData)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	reasoningArg, err := encodeJSONValueArg(input.Reasoning)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	searchArg, err := encodeJSONValueArg(input.Search)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	usageArg, err := encodeJSONObjectArg(input.Usage)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	errorArg, err := encodeJSONValueArg(input.Error)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	toolsArg, err := encodeJSONValueArg(input.Tools)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}

	workspaceID := any(nil)
	if s.workspaceID != "" {
		workspaceID = s.workspaceID
	}
	createdAt := now
	if input.CreatedAt != nil {
		createdAt = *input.CreatedAt
	}
	updatedAt := now
	if input.UpdatedAt != nil {
		updatedAt = *input.UpdatedAt
	}

	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO messages (
			id, role, content, editor_data, summary, reasoning, search,
			metadata, usage, model, provider, favorite, error, tools, trace_id,
			observation_id, client_id, user_id, session_id, topic_id, thread_id,
			parent_id, quota_id, agent_id, group_id, target_id, message_group_id,
			workspace_id, created_at, updated_at, accessed_at
		) VALUES (
			$1, $2, $3, $4::jsonb, $5, $6::jsonb, $7::jsonb,
			$8::jsonb, $9::jsonb, $10, $11, $12, $13::jsonb, $14::jsonb, $15,
			$16, $17, $18, $19, $20, $21,
			$22, $23, $24, $25, $26, $27,
			$28, $29, $30, $31
		) RETURNING %s`, messageColumns),
		id,
		input.Role,
		nullableStringArg(input.Content),
		editorDataArg,
		nullableStringArg(input.Summary),
		reasoningArg,
		searchArg,
		metadataArg,
		usageArg,
		nullableStringArg(input.Model),
		nullableStringArg(input.Provider),
		favorite,
		errorArg,
		toolsArg,
		nullableStringArg(input.TraceID),
		nullableStringArg(input.ObservationID),
		nullableStringArg(input.ClientID),
		s.userID,
		nullableStringArg(input.SessionID),
		nullableStringArg(input.TopicID),
		nullableStringArg(input.ThreadID),
		nullableStringArg(input.ParentID),
		nullableStringArg(input.QuotaID),
		nullableStringArg(input.AgentID),
		nullableStringArg(input.GroupID),
		nullableStringArg(input.TargetID),
		nullableStringArg(input.MessageGroupID),
		workspaceID,
		createdAt,
		updatedAt,
		now,
	)
	rec, err := scanMessage(row)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := enqueueMessageInsertTx(ctx, tx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// Create inserts one message row with the store's user/workspace payload, a
// generated msg_<18> id when input.ID is empty, NUL-sanitized content,
// metadata.usage promotion and groupId-clears-sessionId normalization matching
// MessageModel.create. References must exist inside caller scope.
func (s *MessageStore) Create(
	ctx context.Context,
	input CreateMessageInput,
) (*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create message", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("create message", "user id is required")
	}
	normalized, err := normalizeCreateMessage(input, "create message")
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.insertMessage(ctx, tx, "create message", normalized, s.now())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create message", ctx, err)
	}
	return rec, nil
}

// BatchCreate inserts every input in one transaction, preserving input order.
// Any validation or database failure rolls the whole batch back.
func (s *MessageStore) BatchCreate(
	ctx context.Context,
	inputs []CreateMessageInput,
) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("batch create messages", ctx); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return []*MessageRecord{}, nil
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("batch create messages", "user id is required")
	}
	normalized := make([]CreateMessageInput, len(inputs))
	for i, input := range inputs {
		item, err := normalizeCreateMessage(input, "batch create messages")
		if err != nil {
			return nil, err
		}
		normalized[i] = item
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin batch create messages transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	records := make([]*MessageRecord, 0, len(normalized))
	now := s.now()
	for _, input := range normalized {
		rec, insertErr := s.insertMessage(ctx, tx, "batch create messages", input, now)
		if insertErr != nil {
			return nil, insertErr
		}
		records = append(records, rec)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit batch create messages", ctx, err)
	}
	return records, nil
}

func scanMessageRows(rows *sql.Rows) ([]*MessageRecord, error) {
	records := make([]*MessageRecord, 0)
	for rows.Next() {
		rec, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// FindByID returns the visible live message in caller scope, or (nil, nil)
// when the id does not exist, belongs to another user/workspace, points at an
// invisible/trashed topic, is soft-deleted, or is excluded as an agent-share
// visitor message.
func (s *MessageStore) FindByID(ctx context.Context, id string) (*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find message by id", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(`SELECT %s FROM messages WHERE messages.id = %s AND %s LIMIT 1`,
		messageColumns, idExpr, scope)
	rec, err := scanMessage(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find message by id", ctx, err)
	}
	return rec, nil
}

// FindByIDs returns the visible live messages for ids, preserving input order
// and returning each row at most once. Empty input returns an empty slice
// without touching the database.
func (s *MessageStore) FindByIDs(ctx context.Context, ids []string) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find messages by ids", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*MessageRecord{}, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(unique))
	for i, id := range unique {
		placeholders[i] = b.add(id)
	}
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(`SELECT %s FROM messages WHERE messages.id IN (%s) AND %s`,
		messageColumns, strings.Join(placeholders, ", "), scope)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("find messages by ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records, err := scanMessageRows(rows)
	if err != nil {
		return nil, mapDBError("scan message row", ctx, err)
	}
	found := make(map[string]*MessageRecord, len(records))
	for _, rec := range records {
		found[rec.ID] = rec
	}
	result := make([]*MessageRecord, 0, len(found))
	for _, id := range unique {
		if rec, ok := found[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}

// FindByClientID returns the visible live message carrying clientID for the
// caller's user id (baseline MessageModel.findByClientId), or (nil, nil).
func (s *MessageStore) FindByClientID(
	ctx context.Context,
	clientID string,
) (*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find message by client id", ctx); err != nil {
		return nil, err
	}
	if clientID == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	clientExpr := b.add(clientID)
	userExpr := b.add(s.userID)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(
		`SELECT %s FROM messages WHERE messages.client_id = %s AND messages.user_id = %s AND %s LIMIT 1`,
		messageColumns, clientExpr, userExpr, scope,
	)
	rec, err := scanMessage(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find message by client id", ctx, err)
	}
	return rec, nil
}
