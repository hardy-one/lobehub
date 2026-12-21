package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const ownershipRequestTTL = 7 * 24 * time.Hour

const ownershipRequestColumns = `id, resource_id, workspace_id, initiator_id,
	recipient_id, previous_owner_id, status, expires_at, created_at`

// OwnershipTransferInput describes the creation of a pending
// same-workspace agent handover request.
type OwnershipTransferInput struct {
	AgentID         string
	InitiatorID     string
	RecipientID     string
	PreviousOwnerID string
}

// OwnershipTransferAcceptInput describes accepting a pending handover request.
type OwnershipTransferAcceptInput struct {
	RequestID   string
	RecipientID string
}

// OwnershipTransferResult carries the moved agent and the accepted request.
type OwnershipTransferResult struct {
	Agent   *AgentRecord
	Request *OwnershipTransferRequestRecord
}

func scanOwnershipTransferRequest(scanner rowScanner) (*OwnershipTransferRequestRecord, error) {
	var (
		rec       OwnershipTransferRequestRecord
		initiator sql.NullString
		recipient sql.NullString
		previous  sql.NullString
	)
	if err := scanner.Scan(
		&rec.ID, &rec.ResourceID, &rec.WorkspaceID, &initiator, &recipient,
		&previous, &rec.Status, &rec.ExpiresAt, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.InitiatorID = nullableString(initiator)
	rec.RecipientID = nullableString(recipient)
	rec.PreviousOwnerID = nullableString(previous)
	return &rec, nil
}

// GetOwnershipTransferRequest returns one agent handover request in the
// store's workspace.
func (s *AgentStore) GetOwnershipTransferRequest(
	ctx context.Context,
	requestID string,
) (*OwnershipTransferRequestRecord, error) {
	const op = "get ownership transfer request"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, invalidInputError(op, "request id is required")
	}
	rec, err := scanOwnershipTransferRequest(s.db.QueryRowContext(ctx, `
		SELECT `+ownershipRequestColumns+`
		FROM resource_transfer_requests
		WHERE id = $1 AND workspace_id = $2 AND resource_type = 'agent'
		LIMIT 1`, requestID, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentStore) expireOverdueOwnershipRequests(
	ctx context.Context,
	tx dbTX,
	op, agentID string,
	now time.Time,
) error {
	if agentID == "" {
		return execMapped(ctx, tx, op, `
			UPDATE resource_transfer_requests
			SET status = 'expired', resolved_at = $1, updated_at = $1
			WHERE workspace_id = $2 AND resource_type = 'agent'
				AND status = 'pending' AND recipient_id IS NOT NULL
				AND expires_at <= $1`, now, s.workspaceID)
	}
	return execMapped(ctx, tx, op, `
		UPDATE resource_transfer_requests
		SET status = 'expired', resolved_at = $1, updated_at = $1
		WHERE workspace_id = $2 AND resource_type = 'agent' AND resource_id = $3
			AND status = 'pending' AND recipient_id IS NOT NULL
			AND expires_at <= $1`, now, s.workspaceID, agentID)
}

// CreateOwnershipTransferRequest expires any overdue request for the agent and
// inserts a new pending seven-day handover request.
func (s *AgentStore) CreateOwnershipTransferRequest(
	ctx context.Context,
	input OwnershipTransferInput,
) (*OwnershipTransferRequestRecord, error) {
	const op = "create ownership transfer request"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	agentID := strings.TrimSpace(input.AgentID)
	initiatorID := strings.TrimSpace(input.InitiatorID)
	recipientID := strings.TrimSpace(input.RecipientID)
	previousOwnerID := strings.TrimSpace(input.PreviousOwnerID)
	if agentID == "" || initiatorID == "" || recipientID == "" {
		return nil, invalidInputError(op, "agent id, initiator id and recipient id are required")
	}
	if previousOwnerID == "" {
		previousOwnerID = initiatorID
	}

	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	now := s.now()
	if err := s.expireOverdueOwnershipRequests(ctx, tx, op, agentID, now); err != nil {
		return nil, err
	}
	rec, err := scanOwnershipTransferRequest(tx.QueryRowContext(ctx, `
		INSERT INTO resource_transfer_requests (
			id, resource_type, resource_id, workspace_id, initiator_id,
			recipient_id, previous_owner_id, status, expires_at,
			accessed_at, created_at, updated_at
		) VALUES (
			gen_random_uuid(), 'agent', $1, $2, $3, $4, $5, 'pending', $6, $7, $7, $7
		)
		RETURNING `+ownershipRequestColumns,
		agentID, s.workspaceID, initiatorID, recipientID, previousOwnerID,
		now.Add(ownershipRequestTTL), now))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// InvalidatePendingOwnershipRequests cancels every live handover request for
// the given agents in the actor's workspace.
func (s *AgentStore) invalidatePendingOwnershipRequests(
	ctx context.Context,
	tx dbTX,
	op string,
	agentIDs []string,
) error {
	if s.workspaceID == "" || len(agentIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	now := s.now()
	return execMapped(ctx, tx, op, `
		UPDATE resource_transfer_requests
		SET status = 'cancelled', resolved_at = `+b.add(now)+`, updated_at = `+b.add(now)+`
		WHERE workspace_id = `+b.add(s.workspaceID)+`
			AND resource_type = 'agent'
			AND `+addInClause(b, "resource_id", agentIDs)+`
			AND status = 'pending'`, b.args...)
}

// AcceptOwnershipTransfer flips one pending request to accepted and performs
// the same-workspace ownership handover atomically.
func (s *AgentStore) AcceptOwnershipTransfer(
	ctx context.Context,
	input OwnershipTransferAcceptInput,
) (*OwnershipTransferResult, error) {
	const op = "accept ownership transfer"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	requestID := strings.TrimSpace(input.RequestID)
	recipientID := strings.TrimSpace(input.RecipientID)
	if requestID == "" || recipientID == "" {
		return nil, invalidInputError(op, "request id and recipient id are required")
	}

	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	now := s.now()
	req, err := scanOwnershipTransferRequest(tx.QueryRowContext(ctx, `
		SELECT `+ownershipRequestColumns+`
		FROM resource_transfer_requests
		WHERE id = $1 AND workspace_id = $2 AND resource_type = 'agent'
		FOR UPDATE`, requestID, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if req.RecipientID == nil || *req.RecipientID != recipientID {
		return nil, ErrTransferRequestNotFound
	}
	switch req.Status {
	case "expired":
		return nil, ErrTransferRequestExpired
	case "pending":
	default:
		return nil, ErrTransferRequestNotPending
	}
	if !req.ExpiresAt.After(now) {
		if _, execErr := tx.ExecContext(ctx, `
			UPDATE resource_transfer_requests
			SET status = 'expired', resolved_at = $1, updated_at = $1
			WHERE id = $2`, now, req.ID); execErr != nil {
			return nil, mapDBError(op, ctx, execErr)
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return nil, mapDBError(op, ctx, commitErr)
		}
		return nil, ErrTransferRequestExpired
	}

	var role string
	err = tx.QueryRowContext(ctx, `
		SELECT wm.role::text
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		FOR UPDATE OF wm`, s.workspaceID, recipientID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRecipientIneligible
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if strings.EqualFold(strings.TrimSpace(role), "viewer") {
		return nil, ErrTransferRecipientViewer
	}

	agent, err := scanAgent(tx.QueryRowContext(ctx, `
		SELECT `+agentColumns+`
		FROM agents
		WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
		FOR UPDATE`, req.ResourceID, s.workspaceID))
	previousOwnerID := ""
	if req.PreviousOwnerID != nil {
		previousOwnerID = *req.PreviousOwnerID
	}
	if errors.Is(err, sql.ErrNoRows) || (err == nil && agent.UserID != previousOwnerID) {
		if _, cancelErr := tx.ExecContext(ctx, `
			UPDATE resource_transfer_requests
			SET status = 'cancelled', resolved_at = $1, updated_at = $1
			WHERE id = $2 AND status = 'pending'`, now, req.ID); cancelErr != nil {
			return nil, mapDBError(op, ctx, cancelErr)
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return nil, mapDBError(op, ctx, commitErr)
		}
		return nil, ErrTransferRequestStale
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}

	if err := s.guardTransferJobs(ctx, tx, op, []string{agent.ID}); err != nil {
		return nil, err
	}
	if err := s.guardTransferGroups(ctx, tx, op, []*AgentRecord{agent}); err != nil {
		return nil, err
	}
	if err := s.guardTransferShares(ctx, tx, op, []string{agent.ID}); err != nil {
		return nil, err
	}

	if agent.Visibility == "private" || agent.Visibility == "owner" {
		gb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM chat_groups_agents
			WHERE agent_id = `+gb.add(agent.ID)+`
				AND chat_group_id IN (
					SELECT id FROM chat_groups WHERE user_id <> `+gb.add(recipientID)+`
				)`, gb.args...); err != nil {
			return nil, err
		}
		pb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM project_agents
			WHERE agent_id = `+pb.add(agent.ID)+`
				AND project_id IN (
					SELECT id FROM projects WHERE user_id <> `+pb.add(recipientID)+`
				)`, pb.args...); err != nil {
			return nil, err
		}
		tb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE tasks SET assignee_agent_id = NULL, updated_at = `+tb.add(now)+`
			WHERE assignee_agent_id = `+tb.add(agent.ID)+`
				AND created_by_user_id <> `+tb.add(recipientID), tb.args...); err != nil {
			return nil, err
		}
	}

	cleanedConfigs, err := sanitizeAgencyConfigsForWorkspace(
		ctx, tx, s.workspaceID, []any{agent.AgencyConfig}, recipientID,
	)
	if err != nil {
		return nil, err
	}
	configArg, err := encodeJSONValueArg(cleanedConfigs[0])
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	ub := &queryBuilder{}
	updatedAgent, err := scanAgent(tx.QueryRowContext(ctx, `
		UPDATE agents
		SET user_id = `+ub.add(recipientID)+`, client_id = NULL, agency_config = `+ub.add(configArg)+`::jsonb
		WHERE id = `+ub.add(agent.ID)+`
		RETURNING `+agentColumns, ub.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}

	cb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE agent_cron_jobs
		SET enabled = false, user_id = `+cb.add(recipientID)+`, updated_at = `+cb.add(now)+`
		WHERE agent_id = `+cb.add(agent.ID)+` AND user_id = `+cb.add(agent.UserID), cb.args...); err != nil {
		return nil, err
	}
	bb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE agent_bot_providers
		SET enabled = false, user_id = `+bb.add(recipientID)+`, updated_at = `+bb.add(now)+`
		WHERE agent_id = `+bb.add(agent.ID)+` AND user_id = `+bb.add(agent.UserID), bb.args...); err != nil {
		return nil, err
	}
	if err := s.rehomeAgentHandoverTx(ctx, tx, op, agent.ID, agent.UserID, recipientID); err != nil {
		return nil, err
	}

	accepted, err := scanOwnershipTransferRequest(tx.QueryRowContext(ctx, `
		UPDATE resource_transfer_requests
		SET status = 'accepted', resolved_at = $1, updated_at = $1
		WHERE id = $2 AND status = 'pending'
		RETURNING `+ownershipRequestColumns, now, req.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotPending
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return &OwnershipTransferResult{Agent: updatedAgent, Request: accepted}, nil
}
