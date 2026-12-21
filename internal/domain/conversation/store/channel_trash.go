package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *ChannelStore) channelTrashRootExistsTx(ctx context.Context, tx dbTX, op, channelID string) (bool, error) {
	b := &queryBuilder{}
	query := fmt.Sprintf(
		`SELECT 1 FROM trash_items WHERE resource_type = %s AND resource_id = %s LIMIT 1`,
		b.add(core.TrashResourceTypeChannel), b.add(channelID),
	)
	var found int
	err := tx.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check channel trash root", ctx, err)
	}
	return true, nil
}

func (s *ChannelStore) threadTrashRootExistsTx(ctx context.Context, tx dbTX, op, threadID string) (bool, error) {
	b := &queryBuilder{}
	query := fmt.Sprintf(
		`SELECT 1 FROM trash_items WHERE resource_type = %s AND resource_id = %s LIMIT 1`,
		b.add(core.TrashResourceTypeChannelThread), b.add(threadID),
	)
	var found int
	err := tx.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check channel thread trash root", ctx, err)
	}
	return true, nil
}

// registerChannelTrashRootTx registers the channel root in trash_items and
// registers every channel thread as a child (stamping live threads first).
func (s *ChannelStore) registerChannelTrashRootTx(
	ctx context.Context,
	tx dbTX,
	op string,
	channel *ChannelRecord,
	deletedAt time.Time,
) error {
	title := channel.Title
	meta := map[string]any{"kind": "channel"}
	if channel.Avatar != nil && *channel.Avatar != "" {
		meta["avatar"] = *channel.Avatar
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE channel_threads SET is_deleted = true, deleted_at = $2, version = version + 1
		WHERE channel_id = $1 AND is_deleted IS NOT TRUE`, channel.ID, deletedAt); err != nil {
		return mapDBError(op+" stamp channel threads", ctx, err)
	}
	root, err := registerTrashRootTx(ctx, tx, op, s.userID, s.workspaceID, trashEntry{
		ResourceType: core.TrashResourceTypeChannel,
		ResourceID:   channel.ID,
		Title:        &title,
		Meta:         meta,
		ProjectID:    channel.ProjectID,
	}, deletedAt)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM channel_threads WHERE channel_id = $1 ORDER BY created_at ASC, id ASC`, channel.ID)
	if err != nil {
		return mapDBError(op+" list channel threads for trash", ctx, err)
	}
	threadIDs := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return mapDBError(op+" scan channel thread id", ctx, scanErr)
		}
		threadIDs = append(threadIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op+" iterate channel thread ids", ctx, err)
	}
	_ = rows.Close()
	for _, threadID := range threadIDs {
		childTitle := threadID
		if err := registerTrashChildTx(ctx, tx, op, s.userID, s.workspaceID, root.ID, trashEntry{
			ResourceType: core.TrashResourceTypeChannelThread,
			ResourceID:   threadID,
			Title:        &childTitle,
			Meta:         map[string]any{"channelId": channel.ID},
		}, deletedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *ChannelStore) registerChannelThreadTrashRootTx(
	ctx context.Context,
	tx dbTX,
	op, channelID, threadID, rootMessageID string,
	deletedAt time.Time,
) error {
	title := threadID
	var content sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT content FROM channel_messages WHERE channel_id = $1 AND id::text = $2 LIMIT 1`,
		channelID, rootMessageID,
	).Scan(&content); err == nil && content.Valid {
		text := content.String
		if trimmed := core.TrashMessageTitle(&text); trimmed != nil {
			title = *trimmed
		}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mapDBError(op+" load thread root message", ctx, err)
	}
	_, err := registerTrashRootTx(ctx, tx, op, s.userID, s.workspaceID, trashEntry{
		ResourceType: core.TrashResourceTypeChannelThread,
		ResourceID:   threadID,
		Title:        &title,
		Meta:         map[string]any{"channelId": channelID},
	}, deletedAt)
	return err
}

// TrashChannel moves one live channel (and its threads) into trash_items. It
// requires an active owner channel membership and is idempotent for an already
// trashed channel with a registry root.
func (s *ChannelStore) TrashChannel(ctx context.Context, channelID string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("trash channel", ctx); err != nil {
		return err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return invalidInputError("trash channel", "channel id is required")
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "trash channel"); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin trash channel transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, member, err := s.loadChannelAccess(ctx, tx, "trash channel", channelID, true)
	if err != nil {
		return err
	}
	if rec == nil || member == nil {
		return channelNotFoundError("trash channel", ErrChannelNotFound, "channel is missing or outside caller scope")
	}
	if member.Role == nil || !core.IsChannelOwner(*member.Role) {
		return channelForbiddenError("trash channel", "channel owner role required")
	}
	exists, err := s.channelTrashRootExistsTx(ctx, tx, "trash channel", rec.ID)
	if err != nil {
		return err
	}
	if exists && rec.SoftDeleted() {
		if err := tx.Commit(); err != nil {
			return mapDBError("commit trash channel", ctx, err)
		}
		return nil
	}
	now := s.now()
	deletedAt := now
	if !rec.SoftDeleted() {
		if _, err := tx.ExecContext(ctx, `
			UPDATE channels SET is_deleted = true, deleted_at = $2, updated_at = $2,
				version = version + 1
			WHERE id = $1 AND is_deleted IS NOT TRUE`, rec.ID, now); err != nil {
			return mapDBError("trash channel", ctx, err)
		}
	} else if rec.DeletedAt != nil {
		deletedAt = *rec.DeletedAt
	}
	if err := s.registerChannelTrashRootTx(ctx, tx, "trash channel", rec, deletedAt); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit trash channel", ctx, err)
	}
	return nil
}

// TrashChannelThread moves one channel thread into trash_items. The channel
// must be visible (including soft-deleted) to an active workspace/channel
// member; only the creator or a channel owner/admin may trash it.
func (s *ChannelStore) TrashChannelThread(ctx context.Context, threadID string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("trash channel thread", ctx); err != nil {
		return err
	}
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return invalidInputError("trash channel thread", "thread id is required")
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "trash channel thread"); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin trash channel thread transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var channelID string
	if err := tx.QueryRowContext(ctx,
		`SELECT channel_id FROM channel_threads WHERE id = $1 LIMIT 1`, threadID,
	).Scan(&channelID); errors.Is(err, sql.ErrNoRows) {
		return channelNotFoundError("trash channel thread", ErrChannelThreadNotFound, "channel thread not found")
	} else if err != nil {
		return mapDBError("trash channel thread lookup", ctx, err)
	}
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "trash channel thread", channelID, true)
	if err != nil {
		return err
	}
	if callerMember == nil {
		return channelNotFoundError("trash channel thread", ErrChannelNotFound, "channel is missing or outside caller scope")
	}
	target, err := s.channelThreadByID(ctx, tx, "trash channel thread", channelID, threadID, true)
	if err != nil {
		return err
	}
	if target == nil {
		return channelNotFoundError("trash channel thread", ErrChannelThreadNotFound, "channel thread not found")
	}
	creator := target.CreatedByUserID != nil && *target.CreatedByUserID == s.userID
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	if !creator && !core.CanManageChannel(callerRole) {
		return channelForbiddenError("trash channel thread", "only the creator or a channel owner/admin may delete")
	}
	exists, err := s.threadTrashRootExistsTx(ctx, tx, "trash channel thread", target.ID)
	if err != nil {
		return err
	}
	if exists && target.SoftDeleted() {
		if err := tx.Commit(); err != nil {
			return mapDBError("commit trash channel thread", ctx, err)
		}
		return nil
	}
	now := s.now()
	deletedAt := now
	if !target.SoftDeleted() {
		if _, _, err := s.bumpChannelVersion(ctx, tx, "trash channel thread", channelID, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE channel_threads SET is_deleted = true, deleted_at = $3
			WHERE channel_id = $1 AND id = $2 AND is_deleted IS NOT TRUE`,
			channelID, threadID, now); err != nil {
			return mapDBError("trash channel thread", ctx, err)
		}
	} else if target.DeletedAt != nil {
		deletedAt = *target.DeletedAt
	}
	if err := s.registerChannelThreadTrashRootTx(
		ctx, tx, "trash channel thread", channelID, threadID, target.RootMessageID, deletedAt,
	); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit trash channel thread", ctx, err)
	}
	return nil
}

// RestoreChannelFromTrash restores a channel root for the unified TrashService.
func (s *ChannelStore) RestoreChannelFromTrash(ctx context.Context, channelID string) error {
	rec, err := s.Restore(ctx, channelID)
	if err != nil {
		return err
	}
	if rec == nil {
		return channelNotFoundError("restore channel from trash", ErrChannelNotFound, "channel not found")
	}
	return nil
}

// PurgeChannelFromTrash permanently deletes a channel root for the unified
// TrashService.
func (s *ChannelStore) PurgeChannelFromTrash(ctx context.Context, channelID string) error {
	affected, err := s.Purge(ctx, channelID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return channelNotFoundError("purge channel from trash", ErrChannelNotFound, "channel not found")
	}
	return nil
}

// RestoreChannelThreadFromTrash restores one trashed channel thread. A parent
// channel still in the recycle bin returns ErrChannelParentTrashed.
func (s *ChannelStore) RestoreChannelThreadFromTrash(ctx context.Context, threadID string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("restore channel thread from trash", ctx); err != nil {
		return err
	}
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return invalidInputError("restore channel thread from trash", "thread id is required")
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "restore channel thread from trash"); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin restore channel thread from trash transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	idExpr := b.add(threadID)
	scope := s.channelBoundarySQL(b, "channels", true)
	var (
		channelID      string
		isDeleted      sql.NullBool
		createdBy      sql.NullString
		channelDeleted sql.NullBool
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT t.channel_id, t.is_deleted, t.created_by_user_id, channels.is_deleted
		FROM channel_threads t
		JOIN channels ON channels.id = t.channel_id
		WHERE t.id = %s AND %s LIMIT 1`, idExpr, scope), b.args...).
		Scan(&channelID, &isDeleted, &createdBy, &channelDeleted)
	if errors.Is(err, sql.ErrNoRows) {
		return channelNotFoundError("restore channel thread from trash", ErrChannelThreadNotFound, "channel thread not found")
	}
	if err != nil {
		return mapDBError("restore channel thread lookup", ctx, err)
	}
	var role sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT role FROM channel_members
		WHERE channel_id = $1 AND actor_type = 'user' AND user_id = $2 AND status = 'active' LIMIT 1`,
		channelID, s.userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return channelNotFoundError("restore channel thread from trash", ErrChannelNotFound, "channel is missing or outside caller scope")
	}
	if err != nil {
		return mapDBError("restore channel thread membership", ctx, err)
	}
	creator := createdBy.Valid && createdBy.String == s.userID
	if !creator && !core.CanManageChannel(role.String) {
		return channelForbiddenError("restore channel thread from trash", "only the creator or a channel owner/admin may restore")
	}
	if channelDeleted.Valid && channelDeleted.Bool {
		return channelStateError("restore channel thread from trash", ErrChannelParentTrashed, "parent channel is in the recycle bin")
	}
	if !isDeleted.Valid || !isDeleted.Bool {
		if err := tx.Commit(); err != nil {
			return mapDBError("commit restore channel thread from trash", ctx, err)
		}
		return nil
	}
	now := s.now()
	if _, err := tx.ExecContext(ctx, `
		UPDATE channel_threads SET is_deleted = NULL, deleted_at = NULL,
			version = version + 1
		WHERE channel_id = $1 AND id = $2`, channelID, threadID); err != nil {
		return mapDBError("restore channel thread", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE channels SET version = version + 1, updated_at = $2 WHERE id = $1`, channelID, now); err != nil {
		return mapDBError("bump channel version on thread restore", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit restore channel thread from trash", ctx, err)
	}
	return nil
}

// PurgeChannelThreadFromTrash permanently removes one trashed channel thread
// and its thread messages/jobs registry rows.
func (s *ChannelStore) PurgeChannelThreadFromTrash(ctx context.Context, threadID string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("purge channel thread from trash", ctx); err != nil {
		return err
	}
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return invalidInputError("purge channel thread from trash", "thread id is required")
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "purge channel thread from trash"); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin purge channel thread from trash transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	idExpr := b.add(threadID)
	scope := s.channelBoundarySQL(b, "channels", true)
	var (
		channelID string
		createdBy sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT t.channel_id, t.created_by_user_id
		FROM channel_threads t
		JOIN channels ON channels.id = t.channel_id
		WHERE t.id = %s AND %s LIMIT 1`, idExpr, scope), b.args...).
		Scan(&channelID, &createdBy)
	if errors.Is(err, sql.ErrNoRows) {
		return channelNotFoundError("purge channel thread from trash", ErrChannelThreadNotFound, "channel thread not found")
	}
	if err != nil {
		return mapDBError("purge channel thread lookup", ctx, err)
	}
	var role sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT role FROM channel_members
		WHERE channel_id = $1 AND actor_type = 'user' AND user_id = $2 AND status = 'active' LIMIT 1`,
		channelID, s.userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return channelNotFoundError("purge channel thread from trash", ErrChannelNotFound, "channel is missing or outside caller scope")
	}
	if err != nil {
		return mapDBError("purge channel thread membership", ctx, err)
	}
	creator := createdBy.Valid && createdBy.String == s.userID
	if !creator && !core.CanManageChannel(role.String) {
		return channelForbiddenError("purge channel thread from trash", "only the creator or a channel owner/admin may purge")
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM channel_jobs WHERE channel_id = $1 AND thread_id = $2`, channelID, threadID); err != nil {
		return mapDBError("purge channel thread jobs", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM channel_messages WHERE channel_id = $1 AND thread_id = $2`, channelID, threadID); err != nil {
		return mapDBError("purge channel thread messages", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM channel_threads WHERE channel_id = $1 AND id = $2`, channelID, threadID); err != nil {
		return mapDBError("purge channel thread", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items WHERE resource_type = $1 AND resource_id = $2`,
		core.TrashResourceTypeChannelThread, threadID); err != nil {
		return mapDBError("purge channel thread trash root", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit purge channel thread from trash", ctx, err)
	}
	return nil
}

func (s *ChannelStore) channelThreadRestoreChildIDsTx(ctx context.Context, tx dbTX, channelID string) ([]string, error) {
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		SELECT child.resource_id
		FROM trash_items root
		JOIN trash_items child ON child.root_id = root.id
		WHERE root.resource_type = %s AND root.resource_id = %s
			AND child.resource_type = %s
		ORDER BY child.created_at ASC, child.id ASC`,
		b.add(core.TrashResourceTypeChannel), b.add(channelID), b.add(core.TrashResourceTypeChannelThread),
	)
	rows, err := tx.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("list channel thread trash children", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError("scan channel thread trash child", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate channel thread trash children", ctx, err)
	}
	return ids, nil
}

func (s *ChannelStore) channelThreadIDsTx(ctx context.Context, tx dbTX, channelID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM channel_threads WHERE channel_id = $1 ORDER BY created_at ASC, id ASC`, channelID)
	if err != nil {
		return nil, mapDBError("list channel thread ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError("scan channel thread id", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate channel thread ids", ctx, err)
	}
	return ids, nil
}
