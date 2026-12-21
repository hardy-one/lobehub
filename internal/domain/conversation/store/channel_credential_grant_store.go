package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func (s *ChannelStore) credentialGrantScopeSQL(b *queryBuilder, table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	grantorExpr := b.add(s.userID)
	if s.workspaceID == "" {
		return fmt.Sprintf("(%sgrantor_id = %s AND %sworkspace_id IS NULL)", prefix, grantorExpr, prefix)
	}
	wsExpr := b.add(s.workspaceID)
	return fmt.Sprintf("(%sgrantor_id = %s AND %sworkspace_id = %s AND %s)",
		prefix, grantorExpr, prefix, wsExpr, s.workspaceMembershipSQL(b))
}

func (s *ChannelStore) credentialGrantByID(
	ctx context.Context,
	q dbTX,
	op, grantID string,
) (*ChannelCredentialGrantRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(grantID)
	scope := s.credentialGrantScopeSQL(b, "")
	query := fmt.Sprintf(
		`SELECT %s FROM channel_credential_grants WHERE id::text = %s AND %s LIMIT 1`,
		channelCredentialGrantColumns, idExpr, scope,
	)
	rec, err := scanChannelCredentialGrant(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ChannelStore) credentialGrantByIDForResolve(
	ctx context.Context,
	q dbTX,
	op, grantID string,
) (*ChannelCredentialGrantRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(grantID)
	var scope string
	if s.workspaceID == "" {
		scope = "(workspace_id IS NULL)"
	} else {
		scope = "(workspace_id = " + b.add(s.workspaceID) + " AND " + s.workspaceMembershipSQL(b) + ")"
	}
	query := fmt.Sprintf(
		`SELECT %s FROM channel_credential_grants WHERE id::text = %s AND %s LIMIT 1`,
		channelCredentialGrantColumns, idExpr, scope,
	)
	rec, err := scanChannelCredentialGrant(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateCredentialGrant inserts one credential grant owned by the caller in caller
// workspace scope. Scope columns follow the frozen schema checks and are
// validated against live channel/thread/agent references before insert.
func (s *ChannelStore) CreateCredentialGrant(
	ctx context.Context,
	input CreateChannelCredentialGrantInput,
) (*ChannelCredentialGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create channel credential grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "create channel credential grant"); err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	key := strings.TrimSpace(input.Key)
	scope := strings.TrimSpace(input.Scope)
	channelID := normalizeChannelRef(input.ChannelID)
	threadID := normalizeChannelRef(input.ThreadID)
	sourceMessageID := normalizeChannelRef(input.SourceMessageID)
	requesterID := normalizeChannelRef(input.RequesterID)
	continueMessageID := normalizeChannelRef(input.ContinueMessageID)
	if agentID == "" || key == "" {
		return nil, invalidInputError("create channel credential grant", "agent id and key are required")
	}
	if input.CredentialID <= 0 {
		return nil, invalidInputError("create channel credential grant", "credential id must be positive")
	}
	now := s.now()
	switch scope {
	case "once":
		if input.ExpiresAt != nil {
			return nil, invalidInputError("create channel credential grant", "once grants cannot carry expires_at")
		}
	case "thread":
		if channelID == nil || threadID == nil {
			return nil, invalidInputError("create channel credential grant", "thread scope requires channel_id and thread_id")
		}
	case "channel":
		if channelID == nil {
			return nil, invalidInputError("create channel credential grant", "channel scope requires channel_id")
		}
		if threadID != nil {
			return nil, invalidInputError("create channel credential grant", "channel scope cannot carry thread_id")
		}
	case "agent":
		if channelID != nil || threadID != nil {
			return nil, invalidInputError("create channel credential grant", "agent scope cannot carry channel_id or thread_id")
		}
	default:
		return nil, invalidInputError("create channel credential grant", "credential grant scope is not known")
	}
	if threadID != nil && channelID == nil {
		return nil, invalidInputError("create channel credential grant", "thread_id requires channel_id")
	}
	if scope != "once" && input.ExpiresAt != nil && !input.ExpiresAt.After(now) {
		return nil, invalidInputError("create channel credential grant", "expires_at must be in the future")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create channel credential grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.validateAgentReference(ctx, tx, "create channel credential grant", agentID); err != nil {
		return nil, err
	}
	if requesterID != nil {
		if err := s.validateUserReference(ctx, tx, "create channel credential grant", *requesterID); err != nil {
			return nil, err
		}
	}
	if channelID != nil {
		if _, _, err := s.requireChannelAccess(ctx, tx, "create channel credential grant", *channelID); err != nil {
			return nil, err
		}
	}
	if threadID != nil {
		thread, threadErr := s.channelThreadByID(ctx, tx, "create channel credential grant", *channelID, *threadID, false)
		if threadErr != nil {
			return nil, threadErr
		}
		if thread == nil {
			return nil, referenceError("create channel credential grant", "thread reference is missing or belongs to another channel")
		}
	}
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_credential_grants (
			grantor_id, workspace_id, agent_id, key, credential_id, scope,
			channel_id, thread_id, source_message_id, requester_id,
			continue_message_id, expires_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9::uuid, $10, $11::uuid, $12, $13, $13
		) RETURNING %s`, channelCredentialGrantColumns),
		s.userID, nullableStringArg(s.workspaceIDOrNil()), agentID, key,
		input.CredentialID, scope, nullableStringArg(channelID),
		nullableStringArg(threadID), nullableStringArg(sourceMessageID),
		nullableStringArg(requesterID), nullableStringArg(continueMessageID),
		nullableTimeArg(input.ExpiresAt), now,
	)
	rec, err := scanChannelCredentialGrant(row)
	if err != nil {
		return nil, mapDBError("create channel credential grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create channel credential grant", ctx, err)
	}
	return rec, nil
}

// FindCredentialGrant returns one caller-owned credential grant or (nil, nil).
func (s *ChannelStore) FindCredentialGrant(
	ctx context.Context,
	grantID string,
) (*ChannelCredentialGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find channel credential grant", ctx); err != nil {
		return nil, err
	}
	grantID = strings.TrimSpace(grantID)
	if grantID == "" {
		return nil, nil
	}
	return s.credentialGrantByID(ctx, s.db, "find channel credential grant", grantID)
}

// QueryCredentialGrants lists the caller's credential grants in caller workspace
// scope newest-first. Revoked and expired grants are excluded unless opted in.
func (s *ChannelStore) QueryCredentialGrants(
	ctx context.Context,
	params QueryChannelCredentialGrantsParams,
) (QueryChannelCredentialGrantsResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelCredentialGrantsResult{}, ErrNilDB
	}
	if err := contextError("query channel credential grants", ctx); err != nil {
		return QueryChannelCredentialGrantsResult{}, err
	}
	if params.Scope != nil && strings.TrimSpace(*params.Scope) != "" {
		scopeValue := strings.TrimSpace(*params.Scope)
		if scopeValue != "once" && scopeValue != "thread" && scopeValue != "channel" && scopeValue != "agent" {
			return QueryChannelCredentialGrantsResult{}, invalidInputError("query channel credential grants", "credential grant scope is not known")
		}
		params.Scope = &scopeValue
	} else {
		params.Scope = nil
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelCredentialGrantsResult{}, invalidInputError("query channel credential grants", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelCredentialGrantsResult{}, invalidInputError("query channel credential grants", "pagination offset overflow")
	}
	b := &queryBuilder{}
	conditions := []string{s.credentialGrantScopeSQL(b, "")}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, "agent_id = "+b.add(strings.TrimSpace(*params.AgentID)))
	}
	if params.Key != nil && strings.TrimSpace(*params.Key) != "" {
		conditions = append(conditions, "key = "+b.add(strings.TrimSpace(*params.Key)))
	}
	if params.Scope != nil {
		conditions = append(conditions, "scope = "+b.add(*params.Scope))
	}
	if params.ChannelID != nil {
		normalized := strings.TrimSpace(*params.ChannelID)
		if normalized == "" {
			conditions = append(conditions, "channel_id IS NULL")
		} else {
			conditions = append(conditions, "channel_id = "+b.add(normalized))
		}
	}
	if !params.IncludeRevoked {
		conditions = append(conditions, "revoked_at IS NULL")
	}
	if !params.IncludeExpired {
		conditions = append(conditions, "(expires_at IS NULL OR expires_at > "+b.add(s.now())+")")
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_credential_grants WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelCredentialGrantsResult{}, mapDBError("count channel credential grants", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_credential_grants WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelCredentialGrantColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelCredentialGrantsResult{}, mapDBError("query channel credential grants", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelCredentialGrantRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelCredentialGrant(rows)
		if scanErr != nil {
			return QueryChannelCredentialGrantsResult{}, mapDBError("scan channel credential grant row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelCredentialGrantsResult{}, mapDBError("iterate channel credential grant rows", ctx, err)
	}
	return QueryChannelCredentialGrantsResult{Items: items, Total: total}, nil
}

// RevokeCredentialGrant revokes one caller-owned credential grant. Already
// revoked grants are returned unchanged.
func (s *ChannelStore) RevokeCredentialGrant(
	ctx context.Context,
	grantID string,
	reason *string,
) (*ChannelCredentialGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("revoke channel credential grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "revoke channel credential grant"); err != nil {
		return nil, err
	}
	grantID = strings.TrimSpace(grantID)
	if grantID == "" {
		return nil, invalidInputError("revoke channel credential grant", "grant id is required")
	}
	revokeReason := "grantor"
	if reason != nil && strings.TrimSpace(*reason) != "" {
		revokeReason = strings.TrimSpace(*reason)
	}
	valid := false
	for _, candidate := range []string{
		"agent_deleted", "agent_removed", "credential_deleted",
		"credential_rotated", "grantor",
	} {
		if revokeReason == candidate {
			valid = true
			break
		}
	}
	if !valid {
		return nil, invalidInputError("revoke channel credential grant", "revoke reason is not known")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin revoke channel credential grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	target, err := s.credentialGrantByID(ctx, tx, "revoke channel credential grant", grantID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if target.RevokedAt != nil {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit revoke channel credential grant", ctx, err)
		}
		return target, nil
	}
	now := s.now()
	updated, err := scanChannelCredentialGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_credential_grants
		SET revoked_at = $2, revoke_reason = $3, updated_at = $2
		WHERE id::text = $1
		RETURNING %s`, channelCredentialGrantColumns),
		grantID, now, revokeReason,
	))
	if err != nil {
		return nil, mapDBError("revoke channel credential grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit revoke channel credential grant", ctx, err)
	}
	return updated, nil
}

// ResolveCredentialGrant validates a grant for use: it rejects revoked and
// expired grants and increments use_count plus last-used metadata on success.
// The grantor may always resolve in caller workspace scope; other callers may
// resolve only a grant bound to a channel where they are an active member, or
// a once-grant reachable through such a channel.
func (s *ChannelStore) ResolveCredentialGrant(
	ctx context.Context,
	grantID string,
	operationID *string,
) (*ChannelCredentialGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("resolve channel credential grant", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "resolve channel credential grant"); err != nil {
		return nil, err
	}
	grantID = strings.TrimSpace(grantID)
	if grantID == "" {
		return nil, invalidInputError("resolve channel credential grant", "grant id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin resolve channel credential grant transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	target, err := s.credentialGrantByIDForResolve(ctx, tx, "resolve channel credential grant", grantID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, nil
	}
	if target.GrantorID != s.userID {
		if target.ChannelID == nil {
			return nil, nil
		}
		channel, member, accessErr := s.loadChannelAccess(ctx, tx, "resolve channel credential grant", *target.ChannelID, false)
		if accessErr != nil {
			return nil, accessErr
		}
		if channel == nil || member == nil {
			return nil, nil
		}
	}
	now := s.now()
	if target.RevokedAt != nil {
		return nil, channelStateError("resolve channel credential grant", ErrChannelCredentialGrantRevoked, "credential grant is revoked")
	}
	if target.Expired(now) {
		return nil, channelStateError("resolve channel credential grant", ErrChannelCredentialGrantExpired, "credential grant is expired")
	}
	var opArg any
	if operationID != nil && strings.TrimSpace(*operationID) != "" {
		opArg = strings.TrimSpace(*operationID)
	}
	updated, err := scanChannelCredentialGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE channel_credential_grants
		SET use_count = use_count + 1, last_used_at = $2, last_used_by = $3,
			last_operation_id = COALESCE($4, last_operation_id), updated_at = $2
		WHERE id::text = $1
		RETURNING %s`, channelCredentialGrantColumns),
		grantID, now, s.userID, opArg,
	))
	if err != nil {
		return nil, mapDBError("resolve channel credential grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit resolve channel credential grant", ctx, err)
	}
	return updated, nil
}
