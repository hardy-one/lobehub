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

// Create inserts one channel in caller scope and adds the caller as its active
// owner member atomically. A generated chn_<12> id is used when input.ID is
// empty. Project/agent/peer/origin references must exist in caller scope and a
// direct channel (agent_id set) must be private, matching the schema checks.
func (s *ChannelStore) Create(ctx context.Context, input CreateChannelInput) (*ChannelRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("create channel", "user id is required")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, invalidInputError("create channel", "title is required")
	}
	status, ok := core.DefaultChannelStatus(input.Status)
	if !ok {
		return nil, invalidInputError("create channel", "channel status is not known")
	}
	visibility, ok := core.DefaultChannelVisibility(input.Visibility)
	if !ok {
		return nil, invalidInputError("create channel", "channel visibility must be private or public")
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceChannels)
		if err != nil {
			return nil, fmt.Errorf("conversation/store: create channel: generate id: %w", err)
		}
		id = generated.String()
	}
	projectID := normalizeChannelRef(input.ProjectID)
	agentID := normalizeChannelRef(input.AgentID)
	peerUserID := normalizeChannelRef(input.PeerUserID)
	agentPairKey := normalizeChannelRef(input.AgentPairKey)
	originID := normalizeChannelRef(input.AgentPairOriginID)
	avatar := normalizeChannelRef(input.Avatar)
	if agentID != nil && visibility != string(core.ChannelVisibilityPrivate) {
		return nil, invalidInputError("create channel", "direct channel with agent must be private")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if projectID != nil {
		if err := s.validateProjectReference(ctx, tx, "create channel", *projectID); err != nil {
			return nil, err
		}
	}
	if agentID != nil {
		if err := s.validateAgentReference(ctx, tx, "create channel", *agentID); err != nil {
			return nil, err
		}
	}
	if peerUserID != nil {
		if err := s.validateUserReference(ctx, tx, "create channel", *peerUserID); err != nil {
			return nil, err
		}
	}
	if originID != nil {
		if err := s.validateChannelReference(ctx, tx, "create channel", *originID); err != nil {
			return nil, err
		}
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create channel", err.Error())
	}
	configArg, err := encodeJSONObjectArg(input.Config)
	if err != nil {
		return nil, invalidInputError("create channel", err.Error())
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channels (
			id, user_id, workspace_id, project_id, agent_id, title, sequence,
			visibility, metadata, created_at, updated_at, status, config,
			peer_user_id, agent_pair_key, agent_pair_origin_id, avatar, version
		) VALUES (
			$1, $2, $3, $4, $5, $6, 0, $7, $8::jsonb, $9, $9, $10, $11::jsonb,
			$12, $13, $14, $15, 0
		) RETURNING %s`, channelColumns),
		id, s.userID, workspaceArg, nullableStringArg(projectID), nullableStringArg(agentID),
		title, visibility, metadataArg, now, status, configArg,
		nullableStringArg(peerUserID), nullableStringArg(agentPairKey),
		nullableStringArg(originID), nullableStringArg(avatar),
	)
	rec, err := scanChannel(row)
	if err != nil {
		return nil, mapDBError("create channel", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO channel_members (
			channel_id, actor_type, user_id, role, description, metadata,
			created_at, updated_at, status, pinned, hidden, version
		) VALUES ($1, 'user', $2, 'owner', '', '{}'::jsonb, $3, $3, 'active', false, false, 0)`,
		id, s.userID, now,
	); err != nil {
		return nil, mapDBError("create channel owner member", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel", ctx, err)
	}
	return rec, nil
}

// FindByID returns the live channel visible to the caller's active membership,
// or (nil, nil) when missing/soft-deleted/out of scope/non-member.
func (s *ChannelStore) FindByID(ctx context.Context, channelID string) (*ChannelRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel by id", ctx); err != nil {
		return nil, err
	}
	rec, _, err := s.loadChannelAccess(ctx, s.db, "find channel by id", channelID, false)
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// Query lists live channels where the caller is an active member inside caller
// scope, newest updated first with pagination and optional filters.
func (s *ChannelStore) Query(ctx context.Context, params QueryChannelsParams) (QueryChannelsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelsResult{}, ErrNilDB
	}
	if err := contextError("query channels", ctx); err != nil {
		return QueryChannelsResult{}, err
	}
	if params.Visibility != nil && !core.IsValidChannelVisibility(*params.Visibility) {
		return QueryChannelsResult{}, invalidInputError("query channels", "channel visibility must be private or public")
	}
	if params.Status != nil && !core.IsValidChannelStatus(*params.Status) {
		return QueryChannelsResult{}, invalidInputError("query channels", "channel status is not known")
	}
	if params.MemberRole != nil && !core.IsValidChannelMemberRole(*params.MemberRole) {
		return QueryChannelsResult{}, invalidInputError("query channels", "member role is not known")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelQueryPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelsResult{}, invalidInputError("query channels", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelsResult{}, invalidInputError("query channels", "pagination offset overflow")
	}

	b := &queryBuilder{}
	conditions := []string{s.channelAccessSQL(b, "channels", false)}
	if params.Visibility != nil {
		conditions = append(conditions, "channels.visibility = "+b.add(*params.Visibility))
	}
	if params.Status != nil {
		conditions = append(conditions, "channels.status = "+b.add(*params.Status))
	}
	if params.ProjectID != nil {
		if *params.ProjectID == "" {
			conditions = append(conditions, "channels.project_id IS NULL")
		} else {
			conditions = append(conditions, "channels.project_id = "+b.add(*params.ProjectID))
		}
	}
	if params.AgentID != nil {
		if *params.AgentID == "" {
			conditions = append(conditions, "channels.agent_id IS NULL")
		} else {
			conditions = append(conditions, "channels.agent_id = "+b.add(*params.AgentID))
		}
	}
	if params.MemberRole != nil {
		userExpr := b.add(s.userID)
		roleExpr := b.add(*params.MemberRole)
		conditions = append(conditions, fmt.Sprintf(
			`EXISTS (SELECT 1 FROM channel_members cf WHERE cf.channel_id = channels.id AND cf.actor_type = 'user' AND cf.user_id = %s AND cf.status = 'active' AND cf.role = %s)`,
			userExpr, roleExpr,
		))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channels WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelsResult{}, mapDBError("count channels", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channels WHERE %s ORDER BY channels.updated_at DESC, channels.id ASC LIMIT %s OFFSET %s`,
		channelColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelsResult{}, mapDBError("query channels", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannel(rows)
		if scanErr != nil {
			return QueryChannelsResult{}, mapDBError("scan channel row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelsResult{}, mapDBError("iterate channel rows", ctx, err)
	}
	return QueryChannelsResult{Items: items, Total: total}, nil
}

// Update applies a partial update to a live channel visible to an active
// owner/admin member. It returns (nil, nil) when the channel is missing or
// invisible; a member with insufficient role gets ErrChannelForbidden.
func (s *ChannelStore) Update(ctx context.Context, channelID string, patch ChannelUpdate) (*ChannelRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update channel", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "update channel"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, invalidInputError("update channel", "channel id is required")
	}
	if patch.Title.Set {
		if strings.TrimSpace(patch.Title.Value) == "" {
			return nil, invalidInputError("update channel", "title cannot be empty")
		}
		patch.Title.Value = strings.TrimSpace(patch.Title.Value)
	}
	if patch.Visibility.Set && !core.IsValidChannelVisibility(patch.Visibility.Value) {
		return nil, invalidInputError("update channel", "channel visibility must be private or public")
	}
	if patch.Status.Set && !core.IsValidChannelStatus(patch.Status.Value) {
		return nil, invalidInputError("update channel", "channel status is not known")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update channel transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, member, err := s.loadChannelAccess(ctx, tx, "update channel", channelID, false)
	if err != nil {
		return nil, err
	}
	if rec == nil || member == nil {
		return nil, nil
	}
	if member.Role == nil || !core.CanManageChannel(*member.Role) {
		return nil, channelForbiddenError("update channel", "channel owner or admin role required")
	}
	if patch.ProjectID.Set && patch.ProjectID.Value != nil {
		normalized := normalizeChannelRef(patch.ProjectID.Value)
		patch.ProjectID = SetOptional(normalized)
		if normalized != nil {
			if err := s.validateProjectReference(ctx, tx, "update channel", *normalized); err != nil {
				return nil, err
			}
		}
	}
	if patch.AgentID.Set && patch.AgentID.Value != nil {
		normalized := normalizeChannelRef(patch.AgentID.Value)
		patch.AgentID = SetOptional(normalized)
		if normalized != nil {
			if err := s.validateAgentReference(ctx, tx, "update channel", *normalized); err != nil {
				return nil, err
			}
		}
	}
	if patch.PeerUserID.Set && patch.PeerUserID.Value != nil {
		normalized := normalizeChannelRef(patch.PeerUserID.Value)
		patch.PeerUserID = SetOptional(normalized)
		if normalized != nil {
			if err := s.validateUserReference(ctx, tx, "update channel", *normalized); err != nil {
				return nil, err
			}
		}
	}
	if patch.AgentPairOriginID.Set && patch.AgentPairOriginID.Value != nil {
		normalized := normalizeChannelRef(patch.AgentPairOriginID.Value)
		patch.AgentPairOriginID = SetOptional(normalized)
		if normalized != nil {
			if err := s.validateChannelReference(ctx, tx, "update channel", *normalized); err != nil {
				return nil, err
			}
		}
	}
	if patch.Avatar.Set && patch.Avatar.Value != nil {
		patch.Avatar = SetOptional(normalizeChannelRef(patch.Avatar.Value))
	}
	if patch.AgentPairKey.Set && patch.AgentPairKey.Value != nil {
		patch.AgentPairKey = SetOptional(normalizeChannelRef(patch.AgentPairKey.Value))
	}

	finalAgentID := rec.AgentID
	if patch.AgentID.Set {
		finalAgentID = patch.AgentID.Value
	}
	finalVisibility := rec.Visibility
	if patch.Visibility.Set {
		finalVisibility = patch.Visibility.Value
	}
	if finalAgentID != nil && finalVisibility != string(core.ChannelVisibilityPrivate) {
		return nil, invalidInputError("update channel", "direct channel with agent must be private")
	}

	b := &queryBuilder{}
	sets := make([]string, 0, 14)
	if patch.Title.Set {
		sets = append(sets, "title = "+b.add(patch.Title.Value))
	}
	if patch.Visibility.Set {
		sets = append(sets, "visibility = "+b.add(patch.Visibility.Value))
	}
	if patch.Status.Set {
		sets = append(sets, "status = "+b.add(patch.Status.Value))
	}
	if patch.ProjectID.Set {
		sets = append(sets, "project_id = "+b.add(nullableStringArg(patch.ProjectID.Value)))
	}
	if patch.AgentID.Set {
		sets = append(sets, "agent_id = "+b.add(nullableStringArg(patch.AgentID.Value)))
	}
	if patch.PeerUserID.Set {
		sets = append(sets, "peer_user_id = "+b.add(nullableStringArg(patch.PeerUserID.Value)))
	}
	if patch.AgentPairKey.Set {
		sets = append(sets, "agent_pair_key = "+b.add(nullableStringArg(patch.AgentPairKey.Value)))
	}
	if patch.AgentPairOriginID.Set {
		sets = append(sets, "agent_pair_origin_id = "+b.add(nullableStringArg(patch.AgentPairOriginID.Value)))
	}
	if patch.Avatar.Set {
		sets = append(sets, "avatar = "+b.add(nullableStringArg(patch.Avatar.Value)))
	}
	if patch.Metadata.Set {
		encoded, encodeErr := encodeJSONObjectArg(patch.Metadata.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update channel", encodeErr.Error())
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	if patch.Config.Set {
		encoded, encodeErr := encodeJSONObjectArg(patch.Config.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update channel", encodeErr.Error())
		}
		sets = append(sets, "config = "+b.add(encoded)+"::jsonb")
	}
	now := s.now()
	sets = append(sets, "updated_at = "+b.add(now), "version = version + 1")
	args := append([]any(nil), b.args...)
	idExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, channelID)
	query := fmt.Sprintf(
		`UPDATE channels SET %s WHERE id = %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, channelColumns,
	)
	updated, err := scanChannel(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update channel", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update channel", ctx, err)
	}
	return updated, nil
}

// SoftDelete marks one live channel deleted (deleted_at + is_deleted=true).
// Requires an active owner member. Returns the affected count (0 when hidden
// or already deleted; ErrChannelForbidden for a non-owner member).
func (s *ChannelStore) SoftDelete(ctx context.Context, channelID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete channel", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "delete channel"); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete channel transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, member, err := s.loadChannelAccess(ctx, tx, "delete channel", channelID, false)
	if err != nil {
		return 0, err
	}
	if member == nil {
		return 0, nil
	}
	if member.Role == nil || !core.IsChannelOwner(*member.Role) {
		return 0, channelForbiddenError("delete channel", "channel owner role required")
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `
		UPDATE channels SET is_deleted = true, deleted_at = $2, updated_at = $2,
			version = version + 1
		WHERE id = $1 AND is_deleted IS NOT TRUE`, strings.TrimSpace(channelID), now)
	if err != nil {
		return 0, mapDBError("delete channel", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete channel rows affected", ctx, err)
	}
	if affected > 0 {
		if err := s.registerChannelTrashRootTx(ctx, tx, "delete channel", rec, now); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete channel", ctx, err)
	}
	return affected, nil
}

// Restore clears the soft-delete pair on a deleted channel when the caller is
// an active owner member. A live channel is returned unchanged.
func (s *ChannelStore) Restore(ctx context.Context, channelID string) (*ChannelRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("restore channel", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "restore channel"); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin restore channel transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, member, err := s.loadChannelAccess(ctx, tx, "restore channel", channelID, true)
	if err != nil {
		return nil, err
	}
	if rec == nil || member == nil {
		return nil, nil
	}
	if member.Role == nil || !core.IsChannelOwner(*member.Role) {
		return nil, channelForbiddenError("restore channel", "channel owner role required")
	}
	if !rec.SoftDeleted() {
		return rec, nil
	}
	now := s.now()
	updated, err := scanChannel(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channels SET is_deleted = NULL, deleted_at = NULL, updated_at = $2,
			version = version + 1
		WHERE id = $1 RETURNING %s`, channelColumns), rec.ID, now))
	if err != nil {
		return nil, mapDBError("restore channel", ctx, err)
	}
	childIDs, err := s.channelThreadRestoreChildIDsTx(ctx, tx, rec.ID)
	if err != nil {
		return nil, err
	}
	if len(childIDs) > 0 {
		qb := &queryBuilder{}
		channelExpr := qb.add(rec.ID)
		idsExpr := qb.add(childIDs)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE channel_threads SET is_deleted = NULL, deleted_at = NULL, version = version + 1
			WHERE channel_id = %s AND id = ANY(%s::text[])`, channelExpr, idsExpr), qb.args...); err != nil {
			return nil, mapDBError("restore channel child threads", ctx, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items WHERE resource_type = $1 AND resource_id = $2`,
		core.TrashResourceTypeChannel, rec.ID); err != nil {
		return nil, mapDBError("remove channel trash root", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit restore channel", ctx, err)
	}
	return updated, nil
}

// Purge permanently deletes a channel and its dependants when the caller is
// an active owner member. Messages, threads, members, reactions and pins
// cascade; favorites survive with NULL channel/message references.
func (s *ChannelStore) Purge(ctx context.Context, channelID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("purge channel", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "purge channel"); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin purge channel transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, member, err := s.loadChannelAccess(ctx, tx, "purge channel", channelID, true)
	if err != nil {
		return 0, err
	}
	if rec == nil || member == nil {
		return 0, nil
	}
	if member.Role == nil || !core.IsChannelOwner(*member.Role) {
		return 0, channelForbiddenError("purge channel", "channel owner role required")
	}
	threadIDs, err := s.channelThreadIDsTx(ctx, tx, rec.ID)
	if err != nil {
		return 0, err
	}
	// Jobs and grants reference threads, messages and members without
	// cascading deletes on those paths, so remove them first. Then thread
	// messages, then threads (which hold root message references), then
	// remaining messages (cascading reactions/pins/attachments and nulling
	// favorites), then the channel (which cascades members and audit rows).
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_jobs WHERE channel_id = $1`, rec.ID); err != nil {
		return 0, mapDBError("purge channel jobs", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_member_grants WHERE channel_id = $1`, rec.ID); err != nil {
		return 0, mapDBError("purge channel member grants", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_agent_grants WHERE channel_id = $1`, rec.ID); err != nil {
		return 0, mapDBError("purge channel agent grants", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_credential_grants WHERE channel_id = $1`, rec.ID); err != nil {
		return 0, mapDBError("purge channel credential grants", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_messages WHERE channel_id = $1 AND thread_id IS NOT NULL`, rec.ID); err != nil {
		return 0, mapDBError("purge channel thread messages", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_threads WHERE channel_id = $1`, rec.ID); err != nil {
		return 0, mapDBError("purge channel threads", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM channel_messages WHERE channel_id = $1`, rec.ID); err != nil {
		return 0, mapDBError("purge channel messages", ctx, err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM channels WHERE id = $1`, rec.ID)
	if err != nil {
		return 0, mapDBError("purge channel", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("purge channel rows affected", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM trash_items WHERE resource_type = $1 AND resource_id = $2`,
		core.TrashResourceTypeChannel, rec.ID); err != nil {
		return 0, mapDBError("remove channel trash root", ctx, err)
	}
	if len(threadIDs) > 0 {
		qb := &queryBuilder{}
		typeExpr := qb.add(core.TrashResourceTypeChannelThread)
		idsExpr := qb.add(threadIDs)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			DELETE FROM trash_items WHERE resource_type = %s AND resource_id = ANY(%s::text[])`,
			typeExpr, idsExpr), qb.args...); err != nil {
			return 0, mapDBError("remove channel thread trash roots", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit purge channel", ctx, err)
	}
	return affected, nil
}

func channelConflictError(op string, sentinels []error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: append([]error{ErrConflict}, sentinels...),
		cause:     errorString(detail),
	}
}

// AddMember adds a user or Agent member to a channel. Requires owner/admin;
// only an owner may grant owner. An existing non-active member row for the
// same user/agent is reactivated in place.
func (s *ChannelStore) AddMember(ctx context.Context, input AddChannelMemberInput) (*ChannelMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add channel member", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "add channel member"); err != nil {
		return nil, err
	}
	channelID := strings.TrimSpace(input.ChannelID)
	if channelID == "" {
		return nil, invalidInputError("add channel member", "channel id is required")
	}
	actorType := input.ActorType
	if !core.IsValidChannelMemberActorType(actorType) {
		return nil, invalidInputError("add channel member", "actor type must be user or agent")
	}
	memberStatus := string(core.ChannelMemberStatusActive)
	if input.Status != nil && strings.TrimSpace(*input.Status) != "" {
		if !core.IsValidChannelMemberStatus(*input.Status) {
			return nil, invalidInputError("add channel member", "member status is not known")
		}
		memberStatus = *input.Status
	}
	userID := normalizeChannelRef(input.UserID)
	role := normalizeChannelRef(input.Role)
	agentID := normalizeChannelRef(input.AgentID)
	name := normalizeChannelRef(input.Name)
	if actorType == string(core.ChannelMemberActorUser) {
		if userID == nil {
			return nil, invalidInputError("add channel member", "user id is required for user members")
		}
		if role == nil || !core.IsValidChannelMemberRole(*role) {
			return nil, invalidInputError("add channel member", "valid role is required for user members")
		}
		if agentID != nil || input.Config != nil {
			return nil, invalidInputError("add channel member", "user members cannot carry agent id or config")
		}
	} else {
		if agentID == nil {
			return nil, invalidInputError("add channel member", "agent id is required for agent members")
		}
		if name == nil {
			return nil, invalidInputError("add channel member", "name is required for agent members")
		}
		if input.Config == nil {
			return nil, invalidInputError("add channel member", "config is required for agent members")
		}
		if userID != nil || role != nil {
			return nil, invalidInputError("add channel member", "agent members cannot carry user id or role")
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add channel member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "add channel member", channelID)
	if err != nil {
		return nil, err
	}
	if callerMember.Role == nil || !core.CanManageChannel(*callerMember.Role) {
		return nil, channelForbiddenError("add channel member", "channel owner or admin role required")
	}
	if role != nil && core.IsChannelOwner(*role) && !core.IsChannelOwner(*callerMember.Role) {
		return nil, channelForbiddenError("add channel member", "only an owner may grant owner role")
	}
	if actorType == string(core.ChannelMemberActorUser) {
		if err := s.validateUserReference(ctx, tx, "add channel member", *userID); err != nil {
			return nil, err
		}
		if err := s.validateWorkspaceMemberReference(ctx, tx, "add channel member", *userID); err != nil {
			return nil, err
		}
	} else {
		if err := s.validateAgentReference(ctx, tx, "add channel member", *agentID); err != nil {
			return nil, err
		}
	}

	// Locate an existing membership row to reactivate.
	var existing *ChannelMemberRecord
	var lookupQuery string
	var lookupArgs []any
	if actorType == string(core.ChannelMemberActorUser) {
		lookupQuery = fmt.Sprintf(`SELECT %s FROM channel_members WHERE channel_id = $1 AND actor_type = 'user' AND user_id = $2 LIMIT 1`, channelMemberColumns)
		lookupArgs = []any{channelID, *userID}
	} else {
		lookupQuery = fmt.Sprintf(`SELECT %s FROM channel_members WHERE channel_id = $1 AND actor_type = 'agent' AND agent_id = $2 ORDER BY created_at ASC LIMIT 1`, channelMemberColumns)
		lookupArgs = []any{channelID, *agentID}
	}
	existing, err = scanChannelMember(tx.QueryRowContext(ctx, lookupQuery, lookupArgs...))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("lookup channel member", ctx, err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		existing = nil
	}
	if existing != nil && existing.Status == string(core.ChannelMemberStatusActive) {
		return nil, channelConflictError("add channel member", []error{ErrChannelMemberUserConflict}, "member is already active in this channel")
	}

	_, version, err := s.bumpChannelVersion(ctx, tx, "add channel member", channelID, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("add channel member", err.Error())
	}
	configArg, err := encodeJSONObjectArg(input.Config)
	if err != nil {
		return nil, invalidInputError("add channel member", err.Error())
	}
	description := strings.TrimSpace(input.Description)
	if existing != nil {
		updated, updateErr := scanChannelMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE channel_members SET
				role = $2, name = $3, description = $4, config = $5::jsonb,
				status = $6, metadata = COALESCE($7::jsonb, metadata),
				updated_at = $8, version = $9
			WHERE channel_id = $1 AND id = $10::uuid
			RETURNING %s`, channelMemberColumns),
			channelID, nullableStringArg(role), nullableStringArg(name), description,
			configArg, memberStatus, metadataArg, now, version, existing.ID,
		))
		if updateErr != nil {
			return nil, mapDBError("reactivate channel member", ctx, updateErr)
		}
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit add channel member", ctx, err)
		}
		return updated, nil
	}

	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_members (
			channel_id, actor_type, user_id, role, agent_id, name, description,
			config, metadata, created_at, updated_at, status, pinned, hidden, version
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10, $10, $11, false, false, $12
		) RETURNING %s`, channelMemberColumns),
		channelID, actorType, nullableStringArg(userID), nullableStringArg(role),
		nullableStringArg(agentID), nullableStringArg(name), description,
		configArg, metadataArg, now, memberStatus, version,
	)
	created, err := scanChannelMember(row)
	if err != nil {
		return nil, mapDBError("add channel member", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add channel member", ctx, err)
	}
	return created, nil
}

// FindMember returns one member row of a channel visible to the caller's
// active membership, or (nil, nil) when missing/invisible.
func (s *ChannelStore) FindMember(ctx context.Context, channelID, memberID string) (*ChannelMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel member", ctx); err != nil {
		return nil, err
	}
	_, _, err := s.loadChannelAccess(ctx, s.db, "find channel member", channelID, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(channelID) == "" || strings.TrimSpace(memberID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	memberExpr := b.add(strings.TrimSpace(memberID))
	query := fmt.Sprintf(
		`SELECT %s FROM channel_members WHERE channel_id = %s AND id::text = %s LIMIT 1`,
		channelMemberColumns, channelExpr, memberExpr,
	)
	rec, err := scanChannelMember(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find channel member", ctx, err)
	}
	return rec, nil
}

// QueryMembers lists members of a visible channel with optional filters and
// pagination, oldest first.
func (s *ChannelStore) QueryMembers(ctx context.Context, params QueryChannelMembersParams) (QueryChannelMembersResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelMembersResult{}, ErrNilDB
	}
	if err := contextError("query channel members", ctx); err != nil {
		return QueryChannelMembersResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelMembersResult{}, invalidInputError("query channel members", "channel id is required")
	}
	if params.ActorType != nil && !core.IsValidChannelMemberActorType(*params.ActorType) {
		return QueryChannelMembersResult{}, invalidInputError("query channel members", "actor type must be user or agent")
	}
	if params.Role != nil && !core.IsValidChannelMemberRole(*params.Role) {
		return QueryChannelMembersResult{}, invalidInputError("query channel members", "role is not known")
	}
	if params.Status != nil && !core.IsValidChannelMemberStatus(*params.Status) {
		return QueryChannelMembersResult{}, invalidInputError("query channel members", "status is not known")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultMemberQueryPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelMembersResult{}, invalidInputError("query channel members", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelMembersResult{}, invalidInputError("query channel members", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel members", channelID); err != nil {
		return QueryChannelMembersResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID)}
	if params.ActorType != nil {
		conditions = append(conditions, "actor_type = "+b.add(*params.ActorType))
	}
	if params.Role != nil {
		conditions = append(conditions, "role = "+b.add(*params.Role))
	}
	if params.Status != nil {
		conditions = append(conditions, "status = "+b.add(*params.Status))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_members WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelMembersResult{}, mapDBError("count channel members", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_members WHERE %s ORDER BY created_at ASC, id ASC LIMIT %s OFFSET %s`,
		channelMemberColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelMembersResult{}, mapDBError("query channel members", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelMemberRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelMember(rows)
		if scanErr != nil {
			return QueryChannelMembersResult{}, mapDBError("scan channel member row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelMembersResult{}, mapDBError("iterate channel member rows", ctx, err)
	}
	return QueryChannelMembersResult{Items: items, Total: total}, nil
}

func hasPatchForMember(patch ChannelMemberUpdate, fields ...string) bool {
	for _, field := range fields {
		switch field {
		case "role":
			if patch.Role.Set {
				return true
			}
		case "status":
			if patch.Status.Set {
				return true
			}
		case "name":
			if patch.Name.Set {
				return true
			}
		case "description":
			if patch.Description.Set {
				return true
			}
		case "config":
			if patch.Config.Set {
				return true
			}
		}
	}
	return false
}

// UpdateMember applies a partial update to one member row. Personal fields
// are self-service; role/status/name/description/config require owner/admin,
// and only an owner may grant/change owner or touch an owner row.
func (s *ChannelStore) UpdateMember(
	ctx context.Context,
	channelID, memberID string,
	patch ChannelMemberUpdate,
) (*ChannelMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update channel member", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "update channel member"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	memberID = strings.TrimSpace(memberID)
	if channelID == "" {
		return nil, invalidInputError("update channel member", "channel id is required")
	}
	if memberID == "" {
		return nil, invalidInputError("update channel member", "member id is required")
	}
	if patch.Role.Set && patch.Role.Value != nil && !core.IsValidChannelMemberRole(*patch.Role.Value) {
		return nil, invalidInputError("update channel member", "role is not known")
	}
	if patch.Status.Set && !core.IsValidChannelMemberStatus(patch.Status.Value) {
		return nil, invalidInputError("update channel member", "status is not known")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update channel member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "update channel member", channelID, false)
	if err != nil {
		return nil, err
	}
	if callerMember == nil {
		return nil, nil
	}
	target, err := scanChannelMember(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM channel_members WHERE channel_id = $1 AND id::text = $2 LIMIT 1`,
		channelMemberColumns), channelID, memberID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lookup channel member", ctx, err)
	}
	targetUserID := ""
	if target.UserID != nil {
		targetUserID = *target.UserID
	}
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	targetRole := ""
	if target.Role != nil {
		targetRole = *target.Role
	}
	self := target.ActorType == string(core.ChannelMemberActorUser) && targetUserID == s.userID
	adminFields := hasPatchForMember(patch, "role", "status", "name", "description", "config")
	if adminFields && !core.CanManageChannel(callerRole) {
		return nil, channelForbiddenError("update channel member", "channel owner or admin role required")
	}
	if targetRole == string(core.ChannelMemberRoleOwner) && !core.IsChannelOwner(callerRole) {
		return nil, channelForbiddenError("update channel member", "only an owner may modify an owner member")
	}
	if !self && !core.CanManageChannel(callerRole) {
		return nil, channelForbiddenError("update channel member", "cannot modify another member")
	}
	if patch.Role.Set {
		if !core.IsChannelOwner(callerRole) {
			return nil, channelForbiddenError("update channel member", "only an owner may change roles")
		}
		if patch.Role.Value != nil && core.IsChannelOwner(*patch.Role.Value) && targetRole != string(core.ChannelMemberRoleOwner) && !core.IsChannelOwner(callerRole) {
			return nil, channelForbiddenError("update channel member", "only an owner may grant owner")
		}
	}
	if patch.Description.Set && strings.TrimSpace(patch.Description.Value) == "" {
		// description is NOT NULL with an empty-string default; keep it non-null.
		patch.Description.Value = ""
	}
	finalRole := target.Role
	if patch.Role.Set {
		finalRole = patch.Role.Value
	}
	finalName := target.Name
	if patch.Name.Set {
		finalName = patch.Name.Value
	}
	finalConfig := target.Config
	if patch.Config.Set {
		finalConfig = patch.Config.Value
	}
	if target.ActorType == string(core.ChannelMemberActorUser) {
		if finalRole == nil || !core.IsValidChannelMemberRole(*finalRole) {
			return nil, invalidInputError("update channel member", "user members require a valid role")
		}
		if finalConfig != nil {
			return nil, invalidInputError("update channel member", "user members cannot carry config")
		}
	} else {
		if finalRole != nil {
			return nil, invalidInputError("update channel member", "agent members cannot carry role")
		}
		if finalName == nil || strings.TrimSpace(*finalName) == "" {
			return nil, invalidInputError("update channel member", "agent members require a name")
		}
		if finalConfig == nil {
			return nil, invalidInputError("update channel member", "agent members require config")
		}
	}
	if patch.Status.Set && !core.IsValidChannelMemberStatus(patch.Status.Value) {
		return nil, invalidInputError("update channel member", "status is not known")
	}
	if (patch.Status.Set && finalRole != nil && *finalRole == string(core.ChannelMemberRoleOwner) &&
		patch.Status.Value != string(core.ChannelMemberStatusActive)) ||
		(patch.Role.Set && targetRole == string(core.ChannelMemberRoleOwner) &&
			(finalRole == nil || *finalRole != string(core.ChannelMemberRoleOwner))) {
		if err := s.ensureOtherActiveOwner(ctx, tx, channelID, memberID); err != nil {
			return nil, err
		}
	}

	_, version, err := s.bumpChannelVersion(ctx, tx, "update channel member", channelID, false)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 16)
	if patch.Role.Set {
		sets = append(sets, "role = "+b.add(nullableStringArg(patch.Role.Value)))
	}
	if patch.Status.Set {
		sets = append(sets, "status = "+b.add(patch.Status.Value))
	}
	if patch.Name.Set {
		normalized := normalizeChannelRef(patch.Name.Value)
		sets = append(sets, "name = "+b.add(nullableStringArg(normalized)))
	}
	if patch.Description.Set {
		sets = append(sets, "description = "+b.add(patch.Description.Value))
	}
	if patch.Config.Set {
		encoded, encodeErr := encodeJSONObjectArg(patch.Config.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update channel member", encodeErr.Error())
		}
		sets = append(sets, "config = "+b.add(encoded)+"::jsonb")
	}
	if patch.Metadata.Set {
		encoded, encodeErr := encodeJSONObjectArg(patch.Metadata.Value)
		if encodeErr != nil {
			return nil, invalidInputError("update channel member", encodeErr.Error())
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	if patch.LastReadSequence.Set {
		sets = append(sets, "last_read_sequence = "+b.add(nullableIntArgPtr(patch.LastReadSequence.Value)))
	}
	if patch.PinnedAt.Set {
		sets = append(sets, "pinned_at = "+b.add(nullableTimeArg(patch.PinnedAt.Value)))
	}
	if patch.SectionID.Set {
		normalized := normalizeChannelRef(patch.SectionID.Value)
		sets = append(sets, "section_id = "+b.add(nullableStringArg(normalized))+"::uuid")
	}
	if patch.Pinned.Set {
		sets = append(sets, "pinned = "+b.add(patch.Pinned.Value))
	}
	if patch.Hidden.Set {
		sets = append(sets, "hidden = "+b.add(patch.Hidden.Value))
	}
	if patch.SectionSort.Set {
		sets = append(sets, "section_sort = "+b.add(nullableIntArgPtr(patch.SectionSort.Value)))
	}
	if patch.Remark.Set {
		normalized := normalizeChannelRef(patch.Remark.Value)
		sets = append(sets, "remark = "+b.add(nullableStringArg(normalized)))
	}
	if patch.Nickname.Set {
		normalized := normalizeChannelRef(patch.Nickname.Value)
		sets = append(sets, "nickname = "+b.add(nullableStringArg(normalized)))
	}
	now := s.now()
	sets = append(sets, "updated_at = "+b.add(now), "version = "+b.add(version))
	args := append([]any(nil), b.args...)
	channelExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, channelID)
	memberExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, memberID)
	query := fmt.Sprintf(
		`UPDATE channel_members SET %s WHERE channel_id = %s AND id::text = %s RETURNING %s`,
		strings.Join(sets, ", "), channelExpr, memberExpr, channelMemberColumns,
	)
	updated, err := scanChannelMember(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapDBError("update channel member", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update channel member", ctx, err)
	}
	return updated, nil
}

func (s *ChannelStore) ensureOtherActiveOwner(ctx context.Context, q dbTX, channelID, excludedMemberID string) error {
	var count int
	err := q.QueryRowContext(ctx, `
		SELECT count(*) FROM channel_members
		WHERE channel_id = $1 AND actor_type = 'user' AND role = 'owner'
			AND status = 'active' AND id::text <> $2`,
		channelID, excludedMemberID,
	).Scan(&count)
	if err != nil {
		return mapDBError("count active channel owners", ctx, err)
	}
	if count == 0 {
		return channelStateError("channel owner guard", ErrChannelForbidden, "channel must keep at least one active owner")
	}
	return nil
}

// RemoveMember sets a member's status to left (self) or removed (another
// member). Owner/admin may remove members; only an owner may remove an admin,
// and an owner cannot be removed. The last active owner cannot leave.
func (s *ChannelStore) RemoveMember(ctx context.Context, channelID, memberID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("remove channel member", ctx); err != nil {
		return 0, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "remove channel member"); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	memberID = strings.TrimSpace(memberID)
	if channelID == "" || memberID == "" {
		return 0, invalidInputError("remove channel member", "channel id and member id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin remove channel member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.loadChannelAccess(ctx, tx, "remove channel member", channelID, false)
	if err != nil {
		return 0, err
	}
	if callerMember == nil {
		return 0, nil
	}
	target, err := scanChannelMember(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM channel_members WHERE channel_id = $1 AND id::text = $2 LIMIT 1`,
		channelMemberColumns), channelID, memberID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, mapDBError("lookup channel member", ctx, err)
	}
	if target.Status != string(core.ChannelMemberStatusActive) {
		return 0, nil
	}
	targetUserID := ""
	if target.UserID != nil {
		targetUserID = *target.UserID
	}
	callerRole := ""
	if callerMember.Role != nil {
		callerRole = *callerMember.Role
	}
	targetRole := ""
	if target.Role != nil {
		targetRole = *target.Role
	}
	self := target.ActorType == string(core.ChannelMemberActorUser) && targetUserID == s.userID
	if targetRole == string(core.ChannelMemberRoleOwner) {
		if !self || target.Status == string(core.ChannelMemberStatusActive) {
			if self {
				if err := s.ensureOtherActiveOwner(ctx, tx, channelID, memberID); err != nil {
					return 0, err
				}
			} else {
				return 0, channelForbiddenError("remove channel member", "channel owner cannot be removed")
			}
		}
	} else if !self {
		if !core.CanManageChannel(callerRole) {
			return 0, channelForbiddenError("remove channel member", "channel owner or admin role required")
		}
		if !core.IsChannelOwner(callerRole) && targetRole == string(core.ChannelMemberRoleAdmin) {
			return 0, channelForbiddenError("remove channel member", "only an owner may remove an admin")
		}
	}
	newStatus := string(core.ChannelMemberStatusRemoved)
	if self {
		newStatus = string(core.ChannelMemberStatusLeft)
	}
	_, version, err := s.bumpChannelVersion(ctx, tx, "remove channel member", channelID, false)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE channel_members SET status = $3, updated_at = $4, version = $5
		WHERE channel_id = $1 AND id::text = $2`,
		channelID, memberID, newStatus, s.now(), version,
	)
	if err != nil {
		return 0, mapDBError("remove channel member", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("remove channel member rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit remove channel member", ctx, err)
	}
	return affected, nil
}
