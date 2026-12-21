package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func (s *ChannelStore) channelMessageByID(
	ctx context.Context,
	q dbTX,
	op, channelID, messageID string,
) (*ChannelMessageRecord, error) {
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	messageExpr := b.add(messageID)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_messages WHERE channel_id = %s AND id::text = %s LIMIT 1`,
		channelMessageColumns, channelExpr, messageExpr,
	)
	rec, err := scanChannelMessage(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) channelThreadByID(
	ctx context.Context,
	q dbTX,
	op, channelID, threadID string,
	includeDeleted bool,
) (*ChannelThreadRecord, error) {
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	threadExpr := b.add(threadID)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_threads WHERE channel_id = %s AND id = %s`,
		channelThreadColumns, channelExpr, threadExpr,
	)
	if !includeDeleted {
		query += ` AND is_deleted IS NOT TRUE`
	}
	query += ` LIMIT 1`
	rec, err := scanChannelThread(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) generateRequestKey() (string, error) {
	body, err := kernel.NewNanoID(24)
	if err != nil {
		return "", err
	}
	return "req_" + body, nil
}

// CreateMessage sends one user message into a channel or one of its active
// threads. The store assigns user_id=caller, allocates the next channel
// sequence under the channel row lock, bumps channel version and validates
// thread/reply/member references inside the channel.
func (s *ChannelStore) CreateMessage(
	ctx context.Context,
	channelID string,
	input CreateChannelMessageInput,
) (*ChannelMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel message", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel message"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, invalidInputError("create channel message", "channel id is required")
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, invalidInputError("create channel message", "content is required")
	}
	kind, ok := core.DefaultChannelMessageKind(input.Kind)
	if !ok {
		return nil, invalidInputError("create channel message", "message kind is not known")
	}
	routingStatus := string(core.ChannelMessageRoutingStatusPending)
	if input.RoutingStatus != nil && strings.TrimSpace(*input.RoutingStatus) != "" {
		trimmed := strings.TrimSpace(*input.RoutingStatus)
		if !core.IsValidChannelMessageRoutingStatus(trimmed) {
			return nil, invalidInputError("create channel message", "routing status is not known")
		}
		routingStatus = trimmed
	}
	if routingStatus == string(core.ChannelMessageRoutingStatusReply) {
		return nil, invalidInputError("create channel message", "user messages cannot use reply routing status")
	}
	var routingSource *string
	if input.RoutingSource != nil && strings.TrimSpace(*input.RoutingSource) != "" {
		trimmed := strings.TrimSpace(*input.RoutingSource)
		if !core.IsValidChannelMessageRoutingSource(trimmed) {
			return nil, invalidInputError("create channel message", "routing source is not known")
		}
		routingSource = &trimmed
	}
	routingReason := normalizeChannelRef(input.RoutingReason)
	routingAttempt := 0
	if input.RoutingAttempt != nil {
		if *input.RoutingAttempt < 0 {
			return nil, invalidInputError("create channel message", "routing attempt must be non-negative")
		}
		routingAttempt = *input.RoutingAttempt
	}
	threadID := normalizeChannelRef(input.ThreadID)
	replyToID := normalizeChannelRef(input.ReplyToID)
	mentions := normalizeChannelList(input.Mentions)
	recipients := normalizeChannelList(input.RecipientMemberIDs)
	requestKey := strings.TrimSpace(input.RequestKey)
	if requestKey == "" {
		generated, err := s.generateRequestKey()
		if err != nil {
			return nil, fmt.Errorf("conversation/store: create channel message: generate request key: %w", err)
		}
		requestKey = generated
	}
	mentionsArg, err := encodeJSONStringSliceArg(mentions)
	if err != nil {
		return nil, invalidInputError("create channel message", err.Error())
	}
	recipientsArg, err := encodeJSONStringSliceArg(recipients)
	if err != nil {
		return nil, invalidInputError("create channel message", err.Error())
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create channel message", err.Error())
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	channel, _, err := s.requireChannelAccess(ctx, tx, "create channel message", channelID)
	if err != nil {
		return nil, err
	}
	if channel.Status != string(core.ChannelStatusActive) {
		return nil, channelStateError("create channel message", ErrChannelArchived, "channel is archived")
	}
	if err := s.validateChannelMemberIDs(ctx, tx, "create channel message", channelID, mentions); err != nil {
		return nil, err
	}
	if err := s.validateChannelMemberIDs(ctx, tx, "create channel message", channelID, recipients); err != nil {
		return nil, err
	}
	if threadID != nil {
		thread, threadErr := s.channelThreadByID(ctx, tx, "create channel message", channelID, *threadID, false)
		if threadErr != nil {
			return nil, threadErr
		}
		if thread == nil {
			return nil, referenceError("create channel message", "thread reference is missing or outside channel")
		}
		if thread.Status != string(core.ChannelThreadStatusActive) {
			return nil, channelStateError("create channel message", ErrChannelThreadArchived, "channel thread is archived")
		}
	}
	if replyToID != nil {
		reply, replyErr := s.channelMessageByID(ctx, tx, "create channel message", channelID, *replyToID)
		if replyErr != nil {
			return nil, replyErr
		}
		if reply == nil {
			return nil, referenceError("create channel message", "replyTo reference is missing or outside channel")
		}
	}
	sequence, version, err := s.bumpChannelVersion(ctx, tx, "create channel message", channelID, true)
	if err != nil {
		return nil, err
	}
	now := s.now()
	idValue := strings.TrimSpace(input.ID)
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_messages (
			id, channel_id, thread_id, sequence, kind, content, user_id,
			agent_id, mentions, request_key, reply_to_id, routing_status,
			routing_source, routing_reason, routing_attempt,
			recipient_member_ids, metadata, created_at, version
		) VALUES (
			COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()),
			$2, $3, $4, $5, $6, $7, NULL, $8::jsonb, $9, $10::uuid, $11,
			$12, $13, $14, $15::jsonb, $16::jsonb, $17, $18
		) RETURNING %s`, channelMessageColumns),
		idValue, channelID, nullableStringArg(threadID), sequence, kind,
		input.Content, s.userID, mentionsArg, requestKey,
		nullableStringArg(replyToID), routingStatus, nullableStringArg(routingSource),
		nullableStringArg(routingReason), routingAttempt, recipientsArg,
		metadataArg, now, version,
	)
	rec, err := scanChannelMessage(row)
	if err != nil {
		return nil, mapDBError("create channel message", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel message", ctx, err)
	}
	return rec, nil
}

// FindMessage returns one message of a channel visible to the caller's active
// membership, or (nil, nil) when missing/invisible.
func (s *ChannelStore) FindMessage(ctx context.Context, channelID, messageID string) (*ChannelMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel message", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return nil, nil
	}
	_, _, err := s.loadChannelAccess(ctx, s.db, "find channel message", channelID, false)
	if err != nil {
		return nil, err
	}
	return s.channelMessageByID(ctx, s.db, "find channel message", channelID, messageID)
}

// QueryMessages lists messages of a visible channel newest-sequence first with
// optional filters and a before-sequence cursor.
func (s *ChannelStore) QueryMessages(
	ctx context.Context,
	params QueryChannelMessagesParams,
) (QueryChannelMessagesResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelMessagesResult{}, ErrNilDB
	}
	if err := contextError("query channel messages", ctx); err != nil {
		return QueryChannelMessagesResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelMessagesResult{}, invalidInputError("query channel messages", "channel id is required")
	}
	if params.Kind != nil && !core.IsValidChannelMessageKind(*params.Kind) {
		return QueryChannelMessagesResult{}, invalidInputError("query channel messages", "message kind is not known")
	}
	if params.RoutingStatus != nil && !core.IsValidChannelMessageRoutingStatus(*params.RoutingStatus) {
		return QueryChannelMessagesResult{}, invalidInputError("query channel messages", "routing status is not known")
	}
	if params.BeforeSequence != nil && *params.BeforeSequence < 0 {
		return QueryChannelMessagesResult{}, invalidInputError("query channel messages", "before sequence must be non-negative")
	}
	limit := params.Limit
	if limit == 0 {
		limit = DefaultMessageQueryLimit
	}
	if limit < 0 {
		return QueryChannelMessagesResult{}, invalidInputError("query channel messages", "limit must be non-negative")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel messages", channelID); err != nil {
		return QueryChannelMessagesResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID)}
	if params.ThreadID != nil {
		if *params.ThreadID == "" {
			conditions = append(conditions, "thread_id IS NULL")
		} else {
			conditions = append(conditions, "thread_id = "+b.add(*params.ThreadID))
		}
	}
	if params.Kind != nil {
		conditions = append(conditions, "kind = "+b.add(*params.Kind))
	}
	if params.UserID != nil {
		conditions = append(conditions, "user_id = "+b.add(*params.UserID))
	}
	if params.AgentID != nil {
		conditions = append(conditions, "agent_id = "+b.add(*params.AgentID))
	}
	if params.RoutingStatus != nil {
		conditions = append(conditions, "routing_status = "+b.add(*params.RoutingStatus))
	}
	if params.BeforeSequence != nil {
		conditions = append(conditions, "sequence < "+b.add(*params.BeforeSequence))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_messages WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelMessagesResult{}, mapDBError("count channel messages", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, limit)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_messages WHERE %s ORDER BY sequence DESC, id ASC LIMIT %s`,
		channelMessageColumns, where, limitExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelMessagesResult{}, mapDBError("query channel messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelMessageRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelMessage(rows)
		if scanErr != nil {
			return QueryChannelMessagesResult{}, mapDBError("scan channel message row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelMessagesResult{}, mapDBError("iterate channel message rows", ctx, err)
	}
	return QueryChannelMessagesResult{Items: items, Total: total}, nil
}

// UpdateMessage edits one channel message. Only its human author or a channel
// owner/admin may edit.
func (s *ChannelStore) UpdateMessage(
	ctx context.Context,
	channelID, messageID string,
	patch ChannelMessageUpdate,
) (*ChannelMessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update channel message", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "update channel message"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return nil, invalidInputError("update channel message", "channel id and message id are required")
	}
	if patch.Content.Set && (patch.Content.Value == nil || strings.TrimSpace(*patch.Content.Value) == "") {
		return nil, invalidInputError("update channel message", "content cannot be empty")
	}
	if patch.Kind.Set && !core.IsValidChannelMessageKind(patch.Kind.Value) {
		return nil, invalidInputError("update channel message", "message kind is not known")
	}
	var mentions, recipients []string
	if patch.Mentions.Set {
		mentions = normalizeChannelList(patch.Mentions.Value)
	}
	if patch.RecipientMemberIDs.Set {
		recipients = normalizeChannelList(patch.RecipientMemberIDs.Value)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update channel message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "update channel message", channelID, false)
	if err != nil {
		return nil, err
	}
	if callerMember == nil {
		return nil, nil
	}
	target, err := s.channelMessageByID(ctx, tx, "update channel message", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	author := target.UserID != nil && *target.UserID == s.userID
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	if !author && !core.CanManageChannel(callerRole) {
		return nil, channelForbiddenError("update channel message", "only the author or a channel owner/admin may edit")
	}
	if patch.Mentions.Set {
		if err := s.validateChannelMemberIDs(ctx, tx, "update channel message", channelID, mentions); err != nil {
			return nil, err
		}
	}
	if patch.RecipientMemberIDs.Set {
		if err := s.validateChannelMemberIDs(ctx, tx, "update channel message", channelID, recipients); err != nil {
			return nil, err
		}
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "update channel message", channelID, false)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 6)
	if patch.Content.Set {
		sets = append(sets, "content = "+b.add(*patch.Content.Value))
	}
	if patch.Kind.Set {
		sets = append(sets, "kind = "+b.add(patch.Kind.Value))
	}
	if patch.Mentions.Set {
		encoded, encodeErr := encodeJSONStringSliceArg(mentions)
		if encodeErr != nil {
			return nil, invalidInputError("update channel message", encodeErr.Error())
		}
		sets = append(sets, "mentions = "+b.add(encoded)+"::jsonb")
	}
	if patch.RecipientMemberIDs.Set {
		encoded, encodeErr := encodeJSONStringSliceArg(recipients)
		if encodeErr != nil {
			return nil, invalidInputError("update channel message", encodeErr.Error())
		}
		sets = append(sets, "recipient_member_ids = "+b.add(encoded)+"::jsonb")
	}
	if patch.Metadata.Set {
		encoded, encodeErr := encodeJSONObjectArg(patch.Metadata.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update channel message", encodeErr.Error())
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	sets = append(sets, "version = "+b.add(version))
	args := append([]any(nil), b.args...)
	channelExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, channelID)
	messageExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, messageID)
	query := fmt.Sprintf(
		`UPDATE channel_messages SET %s WHERE channel_id = %s AND id::text = %s RETURNING %s`,
		strings.Join(sets, ", "), channelExpr, messageExpr, channelMessageColumns,
	)
	updated, err := scanChannelMessage(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update channel message", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update channel message", ctx, err)
	}
	return updated, nil
}

// DeleteMessage hard-deletes one channel message. Reactions and pins cascade,
// favorites keep their snapshot with message_id set NULL, and live threads
// rooted at the message are removed with their thread messages.
func (s *ChannelStore) DeleteMessage(ctx context.Context, channelID, messageID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete channel message", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "delete channel message"); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return 0, invalidInputError("delete channel message", "channel id and message id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete channel message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "delete channel message", channelID, false)
	if err != nil {
		return 0, err
	}
	if callerMember == nil {
		return 0, nil
	}
	target, err := s.channelMessageByID(ctx, tx, "delete channel message", channelID, messageID)
	if err != nil {
		return 0, err
	}
	if target == nil {
		return 0, nil
	}
	author := target.UserID != nil && *target.UserID == s.userID
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	if !author && !core.CanManageChannel(callerRole) {
		return 0, channelForbiddenError("delete channel message", "only the author or a channel owner/admin may delete")
	}
	if _, _, err := s.bumpChannelVersion(ctx, tx, "delete channel message", channelID, false); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM channel_messages
		WHERE channel_id = $1 AND thread_id IN (
			SELECT id FROM channel_threads WHERE channel_id = $1 AND root_message_id::text = $2
		)`, channelID, messageID); err != nil {
		return 0, mapDBError("delete channel message thread messages", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM channel_threads WHERE channel_id = $1 AND root_message_id::text = $2`,
		channelID, messageID,
	); err != nil {
		return 0, mapDBError("delete channel message rooted threads", ctx, err)
	}
	result, err := tx.ExecContext(ctx,
		`DELETE FROM channel_messages WHERE channel_id = $1 AND id::text = $2`,
		channelID, messageID,
	)
	if err != nil {
		return 0, mapDBError("delete channel message", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete channel message rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete channel message", ctx, err)
	}
	return affected, nil
}
