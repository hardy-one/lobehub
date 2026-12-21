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

// CreateThread creates one live thread rooted at an existing channel message.
func (s *ChannelStore) CreateThread(
	ctx context.Context,
	channelID string,
	input CreateChannelThreadInput,
) (*ChannelThreadRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel thread", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel thread"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, invalidInputError("create channel thread", "channel id is required")
	}
	rootMessageID := strings.TrimSpace(input.RootMessageID)
	if rootMessageID == "" {
		return nil, invalidInputError("create channel thread", "root message id is required")
	}
	status, ok := core.DefaultChannelThreadStatus(input.Status)
	if !ok {
		return nil, invalidInputError("create channel thread", "thread status is not known")
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceChannelThreads)
		if err != nil {
			return nil, fmt.Errorf("conversation/store: create channel thread: generate id: %w", err)
		}
		id = generated.String()
	}
	followers := normalizeChannelList(input.FollowerMemberIDs)
	followersArg, err := encodeJSONStringSliceArg(followers)
	if err != nil {
		return nil, invalidInputError("create channel thread", err.Error())
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create channel thread", err.Error())
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel thread transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, _, err := s.requireChannelAccess(ctx, tx, "create channel thread", channelID); err != nil {
		return nil, err
	}
	root, err := s.channelMessageByID(ctx, tx, "create channel thread", channelID, rootMessageID)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, referenceError("create channel thread", "root message is missing or outside channel")
	}
	if err := s.validateChannelMemberIDs(ctx, tx, "create channel thread", channelID, followers); err != nil {
		return nil, err
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "create channel thread", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_threads (
			id, channel_id, root_message_id, root_sequence, follower_member_ids,
			metadata, created_at, status, version, created_by_user_id
		) VALUES (
			$1, $2, $3::uuid, $4, $5::jsonb,
			$6::jsonb, $7, $8, $9, $10
		) RETURNING %s`, channelThreadColumns),
		id, channelID, root.ID, root.Sequence, followersArg,
		metadataArg, now, status, version, s.userID,
	)
	rec, err := scanChannelThread(row)
	if err != nil {
		return nil, mapDBError("create channel thread", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel thread", ctx, err)
	}
	return rec, nil
}

// FindThread returns one live thread of a visible channel, or (nil, nil).
func (s *ChannelStore) FindThread(ctx context.Context, channelID, threadID string) (*ChannelThreadRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel thread", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	threadID = strings.TrimSpace(threadID)
	if channelID == "" || threadID == "" {
		return nil, nil
	}
	_, _, err := s.loadChannelAccess(ctx, s.db, "find channel thread", channelID, false)
	if err != nil {
		return nil, err
	}
	return s.channelThreadByID(ctx, s.db, "find channel thread", channelID, threadID, false)
}

// QueryThreads lists live threads of a visible channel newest-created first.
func (s *ChannelStore) QueryThreads(
	ctx context.Context,
	params QueryChannelThreadsParams,
) (QueryChannelThreadsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelThreadsResult{}, ErrNilDB
	}
	if err := contextError("query channel threads", ctx); err != nil {
		return QueryChannelThreadsResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelThreadsResult{}, invalidInputError("query channel threads", "channel id is required")
	}
	if params.Status != nil && !core.IsValidChannelThreadStatus(*params.Status) {
		return QueryChannelThreadsResult{}, invalidInputError("query channel threads", "thread status is not known")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelThreadPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelThreadsResult{}, invalidInputError("query channel threads", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelThreadsResult{}, invalidInputError("query channel threads", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel threads", channelID); err != nil {
		return QueryChannelThreadsResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID), "is_deleted IS NOT TRUE"}
	if params.Status != nil {
		conditions = append(conditions, "status = "+b.add(*params.Status))
	}
	if params.CreatedByUserID != nil {
		if *params.CreatedByUserID == "" {
			conditions = append(conditions, "created_by_user_id IS NULL")
		} else {
			conditions = append(conditions, "created_by_user_id = "+b.add(*params.CreatedByUserID))
		}
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_threads WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelThreadsResult{}, mapDBError("count channel threads", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_threads WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelThreadColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelThreadsResult{}, mapDBError("query channel threads", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelThreadRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelThread(rows)
		if scanErr != nil {
			return QueryChannelThreadsResult{}, mapDBError("scan channel thread row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelThreadsResult{}, mapDBError("iterate channel thread rows", ctx, err)
	}
	return QueryChannelThreadsResult{Items: items, Total: total}, nil
}

// UpdateThread updates status/followers/metadata of a live thread. Requires
// channel owner/admin or the thread creator.
func (s *ChannelStore) UpdateThread(
	ctx context.Context,
	channelID, threadID string,
	patch ChannelThreadUpdate,
) (*ChannelThreadRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update channel thread", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "update channel thread"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	threadID = strings.TrimSpace(threadID)
	if channelID == "" || threadID == "" {
		return nil, invalidInputError("update channel thread", "channel id and thread id are required")
	}
	if patch.Status.Set && !core.IsValidChannelThreadStatus(patch.Status.Value) {
		return nil, invalidInputError("update channel thread", "thread status is not known")
	}
	var followers []string
	if patch.FollowerMemberIDs.Set {
		followers = normalizeChannelList(patch.FollowerMemberIDs.Value)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update channel thread transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "update channel thread", channelID, false)
	if err != nil {
		return nil, err
	}
	if callerMember == nil {
		return nil, nil
	}
	target, err := s.channelThreadByID(ctx, tx, "update channel thread", channelID, threadID, false)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	creator := target.CreatedByUserID != nil && *target.CreatedByUserID == s.userID
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	if !creator && !core.CanManageChannel(callerRole) {
		return nil, channelForbiddenError("update channel thread", "only the creator or a channel owner/admin may update")
	}
	if patch.FollowerMemberIDs.Set {
		if err := s.validateChannelMemberIDs(ctx, tx, "update channel thread", channelID, followers); err != nil {
			return nil, err
		}
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "update channel thread", channelID, false)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 4)
	if patch.Status.Set {
		sets = append(sets, "status = "+b.add(patch.Status.Value))
	}
	if patch.FollowerMemberIDs.Set {
		encoded, encodeErr := encodeJSONStringSliceArg(followers)
		if encodeErr != nil {
			return nil, invalidInputError("update channel thread", encodeErr.Error())
		}
		sets = append(sets, "follower_member_ids = "+b.add(encoded)+"::jsonb")
	}
	if patch.Metadata.Set {
		encoded, encodeErr := encodeJSONObjectArg(patch.Metadata.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update channel thread", encodeErr.Error())
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	sets = append(sets, "version = "+b.add(version))
	args := append([]any(nil), b.args...)
	channelExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, channelID)
	threadExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, threadID)
	query := fmt.Sprintf(
		`UPDATE channel_threads SET %s WHERE channel_id = %s AND id = %s AND is_deleted IS NOT TRUE RETURNING %s`,
		strings.Join(sets, ", "), channelExpr, threadExpr, channelThreadColumns,
	)
	updated, err := scanChannelThread(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update channel thread", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update channel thread", ctx, err)
	}
	return updated, nil
}

// SoftDeleteThread marks a live thread deleted (deleted_at + is_deleted=true).
func (s *ChannelStore) SoftDeleteThread(ctx context.Context, channelID, threadID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete channel thread", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "delete channel thread"); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	threadID = strings.TrimSpace(threadID)
	if channelID == "" || threadID == "" {
		return 0, invalidInputError("delete channel thread", "channel id and thread id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete channel thread transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "delete channel thread", channelID, false)
	if err != nil {
		return 0, err
	}
	if callerMember == nil {
		return 0, nil
	}
	target, err := s.channelThreadByID(ctx, tx, "delete channel thread", channelID, threadID, false)
	if err != nil {
		return 0, err
	}
	if target == nil {
		return 0, nil
	}
	creator := target.CreatedByUserID != nil && *target.CreatedByUserID == s.userID
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	if !creator && !core.CanManageChannel(callerRole) {
		return 0, channelForbiddenError("delete channel thread", "only the creator or a channel owner/admin may delete")
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "delete channel thread", channelID, false)
	if err != nil {
		return 0, err
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `
		UPDATE channel_threads SET is_deleted = true, deleted_at = $3, version = $4
		WHERE channel_id = $1 AND id = $2 AND is_deleted IS NOT TRUE`,
		channelID, threadID, now, version,
	)
	if err != nil {
		return 0, mapDBError("delete channel thread", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete channel thread rows affected", ctx, err)
	}
	if affected > 0 {
		if err := s.registerChannelThreadTrashRootTx(
			ctx, tx, "delete channel thread", channelID, threadID, target.RootMessageID, now,
		); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete channel thread", ctx, err)
	}
	return affected, nil
}

// AddReaction adds the caller's active member emoji reaction to a message.
func (s *ChannelStore) AddReaction(ctx context.Context, channelID, messageID, emoji string) (*ChannelReactionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add channel message reaction", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "add channel message reaction"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	emoji = strings.TrimSpace(emoji)
	if channelID == "" || messageID == "" || emoji == "" {
		return nil, invalidInputError("add channel message reaction", "channel id, message id and emoji are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add channel message reaction transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "add channel message reaction", channelID, false)
	if err != nil {
		return nil, err
	}
	if callerMember == nil {
		return nil, channelNotFoundError("add channel message reaction", ErrChannelNotFound, "channel is missing, deleted or outside caller scope")
	}
	target, err := s.channelMessageByID(ctx, tx, "add channel message reaction", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, channelNotFoundError("add channel message reaction", ErrChannelMessageNotFound, "channel message is missing")
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "add channel message reaction", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	rec, err := scanChannelReaction(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_message_reactions (
			channel_id, message_id, member_id, emoji, created_at
		) VALUES ($1, $2::uuid, $3::uuid, $4, $5) RETURNING %s`, channelReactionColumns),
		channelID, messageID, callerMember.ID, emoji, now,
	))
	if err != nil {
		return nil, mapDBError("add channel message reaction", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE channel_messages SET version = $3 WHERE channel_id = $1 AND id::text = $2`,
		channelID, messageID, version,
	); err != nil {
		return nil, mapDBError("update channel message version for reaction", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add channel message reaction", ctx, err)
	}
	return rec, nil
}

// RemoveReaction removes the caller's reaction for emoji from a message.
func (s *ChannelStore) RemoveReaction(ctx context.Context, channelID, messageID, emoji string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("remove channel message reaction", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "remove channel message reaction"); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	emoji = strings.TrimSpace(emoji)
	if channelID == "" || messageID == "" || emoji == "" {
		return 0, invalidInputError("remove channel message reaction", "channel id, message id and emoji are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin remove channel message reaction transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "remove channel message reaction", channelID, false)
	if err != nil {
		return 0, err
	}
	if callerMember == nil {
		return 0, nil
	}
	target, err := s.channelMessageByID(ctx, tx, "remove channel message reaction", channelID, messageID)
	if err != nil {
		return 0, err
	}
	if target == nil {
		return 0, nil
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "remove channel message reaction", channelID, false)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM channel_message_reactions
		WHERE channel_id = $1 AND message_id::text = $2 AND member_id::text = $3 AND emoji = $4`,
		channelID, messageID, callerMember.ID, emoji,
	)
	if err != nil {
		return 0, mapDBError("remove channel message reaction", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("remove channel message reaction rows affected", ctx, err)
	}
	if affected > 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE channel_messages SET version = $3 WHERE channel_id = $1 AND id::text = $2`,
			channelID, messageID, version,
		); err != nil {
			return 0, mapDBError("update channel message version for reaction removal", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit remove channel message reaction", ctx, err)
	}
	return affected, nil
}

// QueryReactions lists reactions on one message oldest first.
func (s *ChannelStore) QueryReactions(ctx context.Context, channelID, messageID string) ([]*ChannelReactionRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list channel message reactions", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return nil, invalidInputError("list channel message reactions", "channel id and message id are required")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "list channel message reactions", channelID); err != nil {
		return nil, err
	}
	target, err := s.channelMessageByID(ctx, s.db, "list channel message reactions", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, channelNotFoundError("list channel message reactions", ErrChannelMessageNotFound, "channel message is missing")
	}
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	messageExpr := b.add(messageID)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM channel_message_reactions WHERE channel_id = %s AND message_id::text = %s ORDER BY created_at ASC, id::text ASC`,
		channelReactionColumns, channelExpr, messageExpr,
	), b.args...)
	if err != nil {
		return nil, mapDBError("list channel message reactions", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelReactionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelReaction(rows)
		if scanErr != nil {
			return nil, mapDBError("scan channel message reaction row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate channel message reaction rows", ctx, err)
	}
	return items, nil
}

// PinMessage pins one main-timeline message of a channel, enforcing the
// baseline CHANNEL_PIN_LIMIT of five pins per channel.
func (s *ChannelStore) PinMessage(ctx context.Context, channelID, messageID string) (*ChannelPinRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("pin channel message", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "pin channel message"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return nil, invalidInputError("pin channel message", "channel id and message id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin pin channel message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "pin channel message", channelID, false)
	if err != nil {
		return nil, err
	}
	if callerMember == nil {
		return nil, channelNotFoundError("pin channel message", ErrChannelNotFound, "channel is missing, deleted or outside caller scope")
	}
	target, err := s.channelMessageByID(ctx, tx, "pin channel message", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, channelNotFoundError("pin channel message", ErrChannelMessageNotFound, "channel message is missing")
	}
	if target.ThreadID != nil {
		return nil, invalidInputError("pin channel message", "only main timeline messages can be pinned")
	}
	var existingPin int
	err = tx.QueryRowContext(ctx,
		`SELECT 1 FROM channel_message_pins WHERE channel_id = $1 AND message_id::text = $2 LIMIT 1`,
		channelID, messageID,
	).Scan(&existingPin)
	if err == nil {
		return nil, channelConflictError("pin channel message", []error{ErrChannelPinConflict}, "message is already pinned")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("lookup channel message pin", ctx, err)
	}
	var pinCount int
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM channel_message_pins WHERE channel_id = $1`, channelID,
	).Scan(&pinCount); err != nil {
		return nil, mapDBError("count channel message pins", ctx, err)
	}
	if pinCount >= core.ChannelPinLimit {
		return nil, channelStateError("pin channel message", ErrChannelPinLimitReached, "channel pin limit reached")
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "pin channel message", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	rec, err := scanChannelPin(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_message_pins (
			channel_id, message_id, pinned_by_member_id, pinned_at
		) VALUES ($1, $2::uuid, $3::uuid, $4) RETURNING %s`, channelPinColumns),
		channelID, messageID, callerMember.ID, now,
	))
	if err != nil {
		return nil, mapDBError("pin channel message", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE channel_messages SET version = $3 WHERE channel_id = $1 AND id::text = $2`,
		channelID, messageID, version,
	); err != nil {
		return nil, mapDBError("update channel message version for pin", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit pin channel message", ctx, err)
	}
	return rec, nil
}

// UnpinMessage removes the pin of a channel message, returning affected rows.
func (s *ChannelStore) UnpinMessage(ctx context.Context, channelID, messageID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("unpin channel message", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "unpin channel message"); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return 0, invalidInputError("unpin channel message", "channel id and message id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin unpin channel message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "unpin channel message", channelID, false)
	if err != nil {
		return 0, err
	}
	if callerMember == nil {
		return 0, nil
	}
	target, err := s.channelMessageByID(ctx, tx, "unpin channel message", channelID, messageID)
	if err != nil {
		return 0, err
	}
	if target == nil {
		return 0, nil
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "unpin channel message", channelID, false)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx,
		`DELETE FROM channel_message_pins WHERE channel_id = $1 AND message_id::text = $2`,
		channelID, messageID,
	)
	if err != nil {
		return 0, mapDBError("unpin channel message", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("unpin channel message rows affected", ctx, err)
	}
	if affected > 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE channel_messages SET version = $3 WHERE channel_id = $1 AND id::text = $2`,
			channelID, messageID, version,
		); err != nil {
			return 0, mapDBError("update channel message version for unpin", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit unpin channel message", ctx, err)
	}
	return affected, nil
}

// QueryPins lists pins on a visible channel oldest pinned first.
func (s *ChannelStore) QueryPins(ctx context.Context, channelID string) ([]*ChannelPinRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list channel message pins", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, invalidInputError("list channel message pins", "channel id is required")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "list channel message pins", channelID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM channel_message_pins WHERE channel_id = $1 ORDER BY pinned_at ASC, id::text ASC`,
		channelPinColumns,
	), channelID)
	if err != nil {
		return nil, mapDBError("list channel message pins", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelPinRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelPin(rows)
		if scanErr != nil {
			return nil, mapDBError("scan channel message pin row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate channel message pin rows", ctx, err)
	}
	return items, nil
}
