package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func buildChannelFavoriteSnapshot(channel *ChannelRecord, message *ChannelMessageRecord) map[string]any {
	snapshot := map[string]any{
		"channelId":    channel.ID,
		"channelTitle": channel.Title,
		"messageId":    message.ID,
		"content":      message.Content,
		"kind":         message.Kind,
		"sequence":     message.Sequence,
		"createdAt":    message.CreatedAt.UTC().Format(time.RFC3339Nano),
		"metadata":     message.Metadata,
	}
	if message.UserID != nil {
		snapshot["userId"] = *message.UserID
	}
	if message.AgentID != nil {
		snapshot["agentId"] = *message.AgentID
	}
	if message.ThreadID != nil {
		snapshot["threadId"] = *message.ThreadID
	}
	return snapshot
}

// FavoriteChannelMessage saves a snapshot of a message in a visible channel
// to the caller's personal favorites. A user may favorite each message once.
func (s *ChannelStore) FavoriteChannelMessage(ctx context.Context, channelID, messageID string) (*ChannelFavoriteRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("favorite channel message", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "favorite channel message"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	messageID = strings.TrimSpace(messageID)
	if channelID == "" || messageID == "" {
		return nil, invalidInputError("favorite channel message", "channel id and message id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin favorite channel message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	channel, _, err := s.requireChannelAccess(ctx, tx, "favorite channel message", channelID)
	if err != nil {
		return nil, err
	}
	target, err := s.channelMessageByID(ctx, tx, "favorite channel message", channelID, messageID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, channelNotFoundError("favorite channel message", ErrChannelMessageNotFound, "channel message is missing")
	}
	snapshotArg, err := encodeJSONObjectArg(buildChannelFavoriteSnapshot(channel, target))
	if err != nil {
		return nil, invalidInputError("favorite channel message", err.Error())
	}
	now := s.now()
	rec, err := scanChannelFavorite(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_message_favorites (
			user_id, message_id, channel_id, snapshot, created_at
		) VALUES ($1, $2::uuid, $3, $4::jsonb, $5) RETURNING %s`, channelFavoriteColumns),
		s.userID, target.ID, channel.ID, snapshotArg, now,
	))
	if err != nil {
		return nil, mapDBError("favorite channel message", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit favorite channel message", ctx, err)
	}
	return rec, nil
}

// DeleteFavorite removes one favorite owned by the caller, returning affected
// rows. Favorites of other users are invisible and report 0.
func (s *ChannelStore) DeleteFavorite(ctx context.Context, favoriteID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete channel message favorite", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "delete channel message favorite"); err != nil {
		return 0, err
	}
	favoriteID = strings.TrimSpace(favoriteID)
	if favoriteID == "" {
		return 0, invalidInputError("delete channel message favorite", "favorite id is required")
	}
	if strings.TrimSpace(s.userID) == "" {
		return 0, invalidInputError("delete channel message favorite", "user id is required")
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM channel_message_favorites WHERE id::text = $1 AND user_id = $2`,
		favoriteID, s.userID,
	)
	if err != nil {
		return 0, mapDBError("delete channel message favorite", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete channel message favorite rows affected", ctx, err)
	}
	return affected, nil
}

// QueryFavorites lists the caller's favorites newest-first, optionally
// filtered by channel id, with pagination. Favorites survive leaving or
// purging a channel because the snapshot is self-contained.
func (s *ChannelStore) QueryFavorites(
	ctx context.Context,
	params QueryChannelFavoritesParams,
) (QueryChannelFavoritesResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelFavoritesResult{}, ErrNilDB
	}
	if err := contextError("query channel message favorites", ctx); err != nil {
		return QueryChannelFavoritesResult{}, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return QueryChannelFavoritesResult{}, invalidInputError("query channel message favorites", "user id is required")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultFavoriteQueryPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelFavoritesResult{}, invalidInputError("query channel message favorites", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelFavoritesResult{}, invalidInputError("query channel message favorites", "pagination offset overflow")
	}
	b := &queryBuilder{}
	conditions := []string{"user_id = " + b.add(s.userID)}
	if params.ChannelID != nil {
		if *params.ChannelID == "" {
			conditions = append(conditions, "channel_id IS NULL")
		} else {
			conditions = append(conditions, "channel_id = "+b.add(*params.ChannelID))
		}
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_message_favorites WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelFavoritesResult{}, mapDBError("count channel message favorites", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_message_favorites WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelFavoriteColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelFavoritesResult{}, mapDBError("query channel message favorites", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelFavoriteRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelFavorite(rows)
		if scanErr != nil {
			return QueryChannelFavoritesResult{}, mapDBError("scan channel message favorite row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelFavoritesResult{}, mapDBError("iterate channel message favorite rows", ctx, err)
	}
	return QueryChannelFavoritesResult{Items: items, Total: total}, nil
}
