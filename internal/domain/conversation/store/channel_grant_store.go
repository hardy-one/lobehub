package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func (s *ChannelStore) channelMemberByID(
	ctx context.Context,
	q dbTX,
	op, channelID, memberID string,
) (*ChannelMemberRecord, error) {
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	memberExpr := b.add(strings.TrimSpace(memberID))
	query := fmt.Sprintf(
		`SELECT %s FROM channel_members WHERE channel_id = %s AND id::text = %s LIMIT 1`,
		channelMemberColumns, channelExpr, memberExpr,
	)
	rec, err := scanChannelMember(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func normalizeWorkingDirectory(value string) string {
	trimmed := strings.TrimSpace(value)
	for len(trimmed) > 1 && strings.HasSuffix(trimmed, "/") {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	return trimmed
}

func validatePagination(op string, current, pageSize *int) (int, int, error) {
	c, size := 0, DefaultChannelOpsPageSize
	if current != nil {
		c = *current
	}
	if pageSize != nil {
		size = *pageSize
	}
	if c < 0 || size < 0 {
		return 0, 0, invalidInputError(op, "negative pagination values")
	}
	if c*size < 0 {
		return 0, 0, invalidInputError(op, "pagination offset overflow")
	}
	return c, size, nil
}

func (s *ChannelStore) memberGrantByID(
	ctx context.Context,
	q dbTX,
	op, channelID, grantID string,
) (*ChannelMemberGrantRecord, error) {
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	idExpr := b.add(grantID)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_member_grants WHERE channel_id = %s AND id::text = %s LIMIT 1`,
		channelMemberGrantColumns, channelExpr, idExpr,
	)
	rec, err := scanChannelMemberGrant(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateMemberGrant inserts a pending device execution approval for a member
// of a visible channel. The caller must be an active member; its member row is
// recorded as requested_by_member_id. The device owner must be an active user
// member of the same channel.
func (s *ChannelStore) CreateMemberGrant(
	ctx context.Context,
	input CreateChannelMemberGrantInput,
) (*ChannelMemberGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel member grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel member grant"); err != nil {
		return nil, err
	}
	channelID := strings.TrimSpace(input.ChannelID)
	memberID := strings.TrimSpace(input.MemberID)
	deviceOwnerID := strings.TrimSpace(input.DeviceOwnerID)
	deviceID := strings.TrimSpace(input.DeviceID)
	workingDirectory := normalizeWorkingDirectory(input.WorkingDirectory)
	if channelID == "" || memberID == "" || deviceOwnerID == "" ||
		deviceID == "" || workingDirectory == "" {
		return nil, invalidInputError("create channel member grant", "channel id, member id, device owner, device id and working directory are required")
	}
	if len(deviceID) > 64 {
		return nil, invalidInputError("create channel member grant", "device id exceeds 64 characters")
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create channel member grant", err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel member grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "create channel member grant", channelID)
	if err != nil {
		return nil, err
	}
	target, err := s.channelMemberByID(ctx, tx, "create channel member grant", channelID, memberID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, referenceError("create channel member grant", "member reference is missing or belongs to another channel")
	}
	var ownerActive int
	if err := tx.QueryRowContext(ctx, `
		SELECT 1 FROM channel_members
		WHERE channel_id = $1 AND actor_type = 'user' AND user_id = $2
			AND status = 'active' LIMIT 1`, channelID, deviceOwnerID,
	).Scan(&ownerActive); errors.Is(err, sql.ErrNoRows) {
		return nil, referenceError("create channel member grant", "device owner is not an active member of this channel")
	} else if err != nil {
		return nil, mapDBError("validate channel member grant device owner", ctx, err)
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_member_grants (
			channel_id, member_id, device_owner_id, device_id, working_directory,
			requested_by_member_id, status, metadata, created_at, updated_at
		) VALUES (
			$1, $2::uuid, $3, $4, $5, $6::uuid, 'pending', $7::jsonb, $8, $8
		) RETURNING %s`, channelMemberGrantColumns),
		channelID, target.ID, deviceOwnerID, deviceID, workingDirectory,
		callerMember.ID, metadataArg, now,
	)
	rec, err := scanChannelMemberGrant(row)
	if err != nil {
		return nil, mapDBError("create channel member grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel member grant", ctx, err)
	}
	return rec, nil
}

// FindMemberGrant returns one member grant of a visible channel or (nil, nil).
func (s *ChannelStore) FindMemberGrant(
	ctx context.Context,
	channelID, grantID string,
) (*ChannelMemberGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel member grant", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	grantID = strings.TrimSpace(grantID)
	if channelID == "" || grantID == "" {
		return nil, nil
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "find channel member grant", channelID); err != nil {
		return nil, err
	}
	return s.memberGrantByID(ctx, s.db, "find channel member grant", channelID, grantID)
}

// QueryMemberGrants lists member grants of a visible channel newest-first
// with optional status filter and pagination.
func (s *ChannelStore) QueryMemberGrants(
	ctx context.Context,
	params QueryChannelMemberGrantsParams,
) (QueryChannelMemberGrantsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelMemberGrantsResult{}, ErrNilDB
	}
	if err := contextError("query channel member grants", ctx); err != nil {
		return QueryChannelMemberGrantsResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelMemberGrantsResult{}, invalidInputError("query channel member grants", "channel id is required")
	}
	if params.Status != nil && !isValidGrantStatusValue(*params.Status) {
		return QueryChannelMemberGrantsResult{}, invalidInputError("query channel member grants", "grant status is not known")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelMemberGrantsResult{}, invalidInputError("query channel member grants", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelMemberGrantsResult{}, invalidInputError("query channel member grants", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel member grants", channelID); err != nil {
		return QueryChannelMemberGrantsResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID)}
	if params.Status != nil {
		conditions = append(conditions, "status = "+b.add(*params.Status))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_member_grants WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelMemberGrantsResult{}, mapDBError("count channel member grants", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_member_grants WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelMemberGrantColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelMemberGrantsResult{}, mapDBError("query channel member grants", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelMemberGrantRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelMemberGrant(rows)
		if scanErr != nil {
			return QueryChannelMemberGrantsResult{}, mapDBError("scan channel member grant row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelMemberGrantsResult{}, mapDBError("iterate channel member grant rows", ctx, err)
	}
	return QueryChannelMemberGrantsResult{Items: items, Total: total}, nil
}

func isValidGrantStatusValue(value string) bool {
	return value == "pending" || value == "approved" || value == "rejected" || value == "revoked"
}

// DecideMemberGrant approves or rejects a pending member grant. Only the
// recorded device owner (an active channel member) may decide.
func (s *ChannelStore) DecideMemberGrant(
	ctx context.Context,
	channelID, grantID string,
	approved bool,
) (*ChannelMemberGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("decide channel member grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "decide channel member grant"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	grantID = strings.TrimSpace(grantID)
	if channelID == "" || grantID == "" {
		return nil, invalidInputError("decide channel member grant", "channel id and grant id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin decide channel member grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, _, err := s.requireChannelAccess(ctx, tx, "decide channel member grant", channelID); err != nil {
		return nil, err
	}
	target, err := s.memberGrantByID(ctx, tx, "decide channel member grant", channelID, grantID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if target.DeviceOwnerID != s.userID {
		return nil, channelForbiddenError("decide channel member grant", "only the device owner may decide this grant")
	}
	if target.Status != "pending" {
		return nil, channelStateError("decide channel member grant", ErrChannelGrantNotDecidable, "member grant is no longer pending")
	}
	nextStatus := "rejected"
	if approved {
		nextStatus = "approved"
	}
	now := s.now()
	updated, err := scanChannelMemberGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_member_grants
		SET status = $3, decided_at = $4, updated_at = $4
		WHERE channel_id = $1 AND id::text = $2
		RETURNING %s`, channelMemberGrantColumns),
		channelID, grantID, nextStatus, now,
	))
	if err != nil {
		return nil, mapDBError("decide channel member grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit decide channel member grant", ctx, err)
	}
	return updated, nil
}

// RevokeMemberGrant revokes a pending or approved member grant. Only the
// device owner may revoke; an already revoked grant is returned unchanged.
func (s *ChannelStore) RevokeMemberGrant(
	ctx context.Context,
	channelID, grantID string,
	reason *string,
) (*ChannelMemberGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("revoke channel member grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "revoke channel member grant"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	grantID = strings.TrimSpace(grantID)
	if channelID == "" || grantID == "" {
		return nil, invalidInputError("revoke channel member grant", "channel id and grant id are required")
	}
	revokeReason := "revoked_by_owner"
	if reason != nil && strings.TrimSpace(*reason) != "" {
		revokeReason = strings.TrimSpace(*reason)
	}
	if revokeReason != "revoked_by_owner" && revokeReason != "device_owner_left" {
		return nil, invalidInputError("revoke channel member grant", "revoke reason is not known")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin revoke channel member grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, _, err := s.requireChannelAccess(ctx, tx, "revoke channel member grant", channelID); err != nil {
		return nil, err
	}
	target, err := s.memberGrantByID(ctx, tx, "revoke channel member grant", channelID, grantID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if target.DeviceOwnerID != s.userID {
		return nil, channelForbiddenError("revoke channel member grant", "only the device owner may revoke this grant")
	}
	if target.Status == "revoked" {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit revoke channel member grant", ctx, err)
		}
		return target, nil
	}
	if target.Status != "pending" && target.Status != "approved" {
		return nil, channelStateError("revoke channel member grant", ErrChannelGrantNotDecidable, "member grant is not revocable")
	}
	now := s.now()
	updated, err := scanChannelMemberGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_member_grants
		SET status = 'revoked', revoked_at = $3, revoke_reason = $4, updated_at = $3
		WHERE channel_id = $1 AND id::text = $2
		RETURNING %s`, channelMemberGrantColumns),
		channelID, grantID, now, revokeReason,
	))
	if err != nil {
		return nil, mapDBError("revoke channel member grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit revoke channel member grant", ctx, err)
	}
	return updated, nil
}

func (s *ChannelStore) agentGrantByID(
	ctx context.Context,
	q dbTX,
	op, channelID, grantID string,
) (*ChannelAgentGrantRecord, error) {
	b := &queryBuilder{}
	channelExpr := b.add(channelID)
	idExpr := b.add(grantID)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_agent_grants WHERE channel_id = %s AND id::text = %s LIMIT 1`,
		channelAgentGrantColumns, channelExpr, idExpr,
	)
	rec, err := scanChannelAgentGrant(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateAgentGrant inserts a pending owner-consent grant for an Agent member.
// The target member must be an agent member whose agent still has an owner
// (derived from agents.user_id); optional grantee/thread references must
// belong to the same channel.
func (s *ChannelStore) CreateAgentGrant(
	ctx context.Context,
	input CreateChannelAgentGrantInput,
) (*ChannelAgentGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel agent grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel agent grant"); err != nil {
		return nil, err
	}
	channelID := strings.TrimSpace(input.ChannelID)
	memberID := strings.TrimSpace(input.MemberID)
	granteeID := normalizeChannelRef(input.GranteeMemberID)
	threadID := normalizeChannelRef(input.ThreadID)
	if channelID == "" || memberID == "" {
		return nil, invalidInputError("create channel agent grant", "channel id and member id are required")
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create channel agent grant", err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel agent grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "create channel agent grant", channelID)
	if err != nil {
		return nil, err
	}
	target, err := s.channelMemberByID(ctx, tx, "create channel agent grant", channelID, memberID)
	if err != nil {
		return nil, err
	}
	if target == nil || target.ActorType != "agent" || target.AgentID == nil {
		return nil, referenceError("create channel agent grant", "agent member reference is missing or belongs to another channel")
	}
	var ownerID string
	if err := tx.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = $1`, *target.AgentID).Scan(&ownerID); errors.Is(err, sql.ErrNoRows) {
		return nil, referenceError("create channel agent grant", "agent owner is missing")
	} else if err != nil {
		return nil, mapDBError("resolve channel agent grant owner", ctx, err)
	}
	if ownerID == "" {
		return nil, referenceError("create channel agent grant", "agent owner is missing")
	}
	if granteeID != nil {
		grantee, granteeErr := s.channelMemberByID(ctx, tx, "create channel agent grant", channelID, *granteeID)
		if granteeErr != nil {
			return nil, granteeErr
		}
		if grantee == nil {
			return nil, referenceError("create channel agent grant", "grantee member reference is missing or belongs to another channel")
		}
	}
	if threadID != nil {
		thread, threadErr := s.channelThreadByID(ctx, tx, "create channel agent grant", channelID, *threadID, false)
		if threadErr != nil {
			return nil, threadErr
		}
		if thread == nil {
			return nil, referenceError("create channel agent grant", "thread reference is missing or belongs to another channel")
		}
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_agent_grants (
			channel_id, member_id, owner_id, grantee_member_id, thread_id,
			requested_by_member_id, status, metadata, created_at, updated_at
		) VALUES (
			$1, $2::uuid, $3, $4::uuid, $5, $6::uuid, 'pending', $7::jsonb, $8, $8
		) RETURNING %s`, channelAgentGrantColumns),
		channelID, target.ID, ownerID, nullableStringArg(granteeID),
		nullableStringArg(threadID), callerMember.ID, metadataArg, now,
	)
	rec, err := scanChannelAgentGrant(row)
	if err != nil {
		return nil, mapDBError("create channel agent grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel agent grant", ctx, err)
	}
	return rec, nil
}

// FindAgentGrant returns one agent grant of a visible channel or (nil, nil).
func (s *ChannelStore) FindAgentGrant(
	ctx context.Context,
	channelID, grantID string,
) (*ChannelAgentGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel agent grant", ctx); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	grantID = strings.TrimSpace(grantID)
	if channelID == "" || grantID == "" {
		return nil, nil
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "find channel agent grant", channelID); err != nil {
		return nil, err
	}
	return s.agentGrantByID(ctx, s.db, "find channel agent grant", channelID, grantID)
}

// QueryAgentGrants lists agent grants of a visible channel newest-first with
// optional status filter and pagination.
func (s *ChannelStore) QueryAgentGrants(
	ctx context.Context,
	params QueryChannelAgentGrantsParams,
) (QueryChannelAgentGrantsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelAgentGrantsResult{}, ErrNilDB
	}
	if err := contextError("query channel agent grants", ctx); err != nil {
		return QueryChannelAgentGrantsResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelAgentGrantsResult{}, invalidInputError("query channel agent grants", "channel id is required")
	}
	if params.Status != nil && !isValidGrantStatusValue(*params.Status) {
		return QueryChannelAgentGrantsResult{}, invalidInputError("query channel agent grants", "grant status is not known")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelAgentGrantsResult{}, invalidInputError("query channel agent grants", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelAgentGrantsResult{}, invalidInputError("query channel agent grants", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel agent grants", channelID); err != nil {
		return QueryChannelAgentGrantsResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID)}
	if params.Status != nil {
		conditions = append(conditions, "status = "+b.add(*params.Status))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_agent_grants WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelAgentGrantsResult{}, mapDBError("count channel agent grants", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_agent_grants WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelAgentGrantColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelAgentGrantsResult{}, mapDBError("query channel agent grants", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelAgentGrantRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelAgentGrant(rows)
		if scanErr != nil {
			return QueryChannelAgentGrantsResult{}, mapDBError("scan channel agent grant row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelAgentGrantsResult{}, mapDBError("iterate channel agent grant rows", ctx, err)
	}
	return QueryChannelAgentGrantsResult{Items: items, Total: total}, nil
}

// DecideAgentGrant approves or rejects a pending agent grant. Only the
// recorded agent owner (an active channel member) may decide.
func (s *ChannelStore) DecideAgentGrant(
	ctx context.Context,
	channelID, grantID string,
	approved bool,
) (*ChannelAgentGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("decide channel agent grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "decide channel agent grant"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	grantID = strings.TrimSpace(grantID)
	if channelID == "" || grantID == "" {
		return nil, invalidInputError("decide channel agent grant", "channel id and grant id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin decide channel agent grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, _, err := s.requireChannelAccess(ctx, tx, "decide channel agent grant", channelID); err != nil {
		return nil, err
	}
	target, err := s.agentGrantByID(ctx, tx, "decide channel agent grant", channelID, grantID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if target.OwnerID != s.userID {
		return nil, channelForbiddenError("decide channel agent grant", "only the agent owner may decide this grant")
	}
	if target.Status != "pending" {
		return nil, channelStateError("decide channel agent grant", ErrChannelGrantNotDecidable, "agent grant is no longer pending")
	}
	nextStatus := "rejected"
	if approved {
		nextStatus = "approved"
	}
	now := s.now()
	updated, err := scanChannelAgentGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_agent_grants
		SET status = $3, decided_at = $4, updated_at = $4
		WHERE channel_id = $1 AND id::text = $2
		RETURNING %s`, channelAgentGrantColumns),
		channelID, grantID, nextStatus, now,
	))
	if err != nil {
		return nil, mapDBError("decide channel agent grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit decide channel agent grant", ctx, err)
	}
	return updated, nil
}

// RevokeAgentGrant revokes a pending or approved agent grant. Only the agent
// owner may revoke; an already revoked grant is returned unchanged.
func (s *ChannelStore) RevokeAgentGrant(
	ctx context.Context,
	channelID, grantID string,
	reason *string,
) (*ChannelAgentGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("revoke channel agent grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "revoke channel agent grant"); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	grantID = strings.TrimSpace(grantID)
	if channelID == "" || grantID == "" {
		return nil, invalidInputError("revoke channel agent grant", "channel id and grant id are required")
	}
	revokeReason := "revoked_by_owner"
	if reason != nil && strings.TrimSpace(*reason) != "" {
		revokeReason = strings.TrimSpace(*reason)
	}
	valid := false
	for _, candidate := range []string{"agent_removed", "grantee_left", "owner_left", "revoked_by_owner"} {
		if revokeReason == candidate {
			valid = true
			break
		}
	}
	if !valid {
		return nil, invalidInputError("revoke channel agent grant", "revoke reason is not known")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin revoke channel agent grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, _, err := s.requireChannelAccess(ctx, tx, "revoke channel agent grant", channelID); err != nil {
		return nil, err
	}
	target, err := s.agentGrantByID(ctx, tx, "revoke channel agent grant", channelID, grantID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if target.OwnerID != s.userID {
		return nil, channelForbiddenError("revoke channel agent grant", "only the agent owner may revoke this grant")
	}
	if target.Status == "revoked" {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit revoke channel agent grant", ctx, err)
		}
		return target, nil
	}
	if target.Status != "pending" && target.Status != "approved" {
		return nil, channelStateError("revoke channel agent grant", ErrChannelGrantNotDecidable, "agent grant is not revocable")
	}
	now := s.now()
	updated, err := scanChannelAgentGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_agent_grants
		SET status = 'revoked', revoked_at = $3, revoke_reason = $4, updated_at = $3
		WHERE channel_id = $1 AND id::text = $2
		RETURNING %s`, channelAgentGrantColumns),
		channelID, grantID, now, revokeReason,
	))
	if err != nil {
		return nil, mapDBError("revoke channel agent grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit revoke channel agent grant", ctx, err)
	}
	return updated, nil
}
