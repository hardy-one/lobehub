package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// Approve transitions a live pending request to accepted for its recipient,
// rewrites the underlying resource ownership (agents or chat_groups) and
// settles the linked notifications in one transaction. Membership, resource
// ownership and reassignment authority are re-validated on the same
// transaction that performs the handover (baseline
// executeAcceptedTransfer), so a stale or blocked accept rolls back every
// write.
func (s *TransferRequestStore) Approve(
	ctx context.Context,
	id, recipientID string,
) (*TransferRequestRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("approve transfer request", ctx); err != nil {
		return nil, err
	}
	id, err := requireTransferRequestUUID(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(recipientID) == "" {
		return nil, fmt.Errorf("%w: recipient id is required", ErrDataInvalidArgument)
	}
	now := s.utcNow()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin approve transfer request", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	selectQuery := fmt.Sprintf(`SELECT %s FROM resource_transfer_requests
		WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, transferRequestSelectColumns)
	rec, err := scanTransferRequest(tx.QueryRowContext(ctx, selectQuery, id, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotFound
	}
	if err != nil {
		return nil, mapStoreDataError("lock transfer request", ctx, err)
	}
	if rec.RecipientID == nil || *rec.RecipientID != recipientID {
		return nil, ErrTransferRequestNotFound
	}
	if rec.Status == "pending" && !rec.ExpiresAt.After(now) {
		if err := s.stampExpiredTx(ctx, tx, rec.ID, now); err != nil {
			return nil, err
		}
		if err := settleTransferNotificationsTx(ctx, tx, []string{rec.ID}, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, mapStoreDataError("commit expired transfer request", ctx, err)
		}
		return nil, ErrTransferRequestExpired
	}
	if rec.Status == "expired" {
		return nil, ErrTransferRequestExpired
	}
	if rec.Status != "pending" {
		return nil, ErrTransferRequestNotPending
	}
	if !isMemberTransferSupportedType(rec.ResourceType) {
		return nil, ErrTransferUnsupported
	}

	// Re-validate the recipient's active membership with the row locked for
	// the whole transaction. Viewer / removed recipients fail without changing
	// the pending request.
	var role string
	err = tx.QueryRowContext(ctx, `SELECT wm.role
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		FOR UPDATE OF wm`, s.workspaceID, recipientID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRecipientIneligible
	}
	if err != nil {
		return nil, mapStoreDataError("lock transfer recipient membership", ctx, err)
	}
	if strings.EqualFold(strings.TrimSpace(role), "viewer") {
		return nil, ErrTransferRecipientViewer
	}

	previousOwnerID := ""
	if rec.PreviousOwnerID != nil {
		previousOwnerID = *rec.PreviousOwnerID
	}
	if strings.TrimSpace(previousOwnerID) == "" {
		if err := s.cancelStaleRequestTx(ctx, tx, rec.ID, now); err != nil {
			return nil, err
		}
		return nil, ErrTransferRequestStale
	}

	// Re-check the reassignment authority of the initiator inside the same
	// transaction (only when the resource owner differs from the initiator).
	if rec.InitiatorID != nil && *rec.InitiatorID != previousOwnerID {
		initiatorReq, loadErr := LoadPermissionContextTx(ctx, tx, LoadRequest{
			ActorUserID:  *rec.InitiatorID,
			WorkspaceID:  s.workspaceID,
			ResourceType: identity.ResourceType(rec.ResourceType),
			ResourceID:   rec.ResourceID,
			Action:       identity.ActionTransfer,
		}, now)
		if loadErr != nil {
			if errors.Is(loadErr, ErrResourceNotFound) {
				if err := s.cancelStaleRequestTx(ctx, tx, rec.ID, now); err != nil {
					return nil, err
				}
				return nil, ErrTransferInitiatorStale
			}
			return nil, fmt.Errorf("identity/store: recheck initiator transfer authority: %w", loadErr)
		}
		if decision := identity.EvaluatePermission(initiatorReq); !decision.Allowed {
			if err := s.cancelStaleRequestTx(ctx, tx, rec.ID, now); err != nil {
				return nil, err
			}
			return nil, ErrTransferInitiatorStale
		}
	}

	switch rec.ResourceType {
	case "agent":
		agent, lockErr := lockTransferAgentTx(ctx, tx, rec.ResourceID, s.workspaceID)
		if lockErr != nil {
			return nil, lockErr
		}
		if agent == nil || agent.trashed || agent.userID != previousOwnerID {
			if err := s.cancelStaleRequestTx(ctx, tx, rec.ID, now); err != nil {
				return nil, err
			}
			return nil, ErrTransferRequestStale
		}
		if err := transferAgentOwnershipTx(ctx, tx, agent, previousOwnerID, recipientID, now); err != nil {
			return nil, err
		}
	case "agentGroup":
		group, lockErr := lockTransferGroupTx(ctx, tx, rec.ResourceID, s.workspaceID)
		if lockErr != nil {
			return nil, lockErr
		}
		if group == nil || group.trashed || group.userID != previousOwnerID {
			if err := s.cancelStaleRequestTx(ctx, tx, rec.ID, now); err != nil {
				return nil, err
			}
			return nil, ErrTransferRequestStale
		}
		if err := transferGroupOwnershipTx(ctx, tx, group, previousOwnerID, recipientID, now); err != nil {
			return nil, err
		}
	default:
		return nil, ErrTransferUnsupported
	}

	updateQuery := fmt.Sprintf(`UPDATE resource_transfer_requests
		SET status = 'accepted', resolved_at = $1, updated_at = $1
		WHERE id = $2 AND workspace_id = $3 AND status = 'pending'
		RETURNING %s`, transferRequestSelectColumns)
	accepted, err := scanTransferRequest(tx.QueryRowContext(ctx, updateQuery, now, rec.ID, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotPending
	}
	if err != nil {
		return nil, mapStoreDataError("update accepted transfer request", ctx, err)
	}
	if err := settleTransferNotificationsTx(ctx, tx, []string{accepted.ID}, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit accept transfer request", ctx, err)
	}
	return accepted, nil
}

func isMemberTransferSupportedType(resourceType string) bool {
	return resourceType == "agent" || resourceType == "agentGroup"
}

func (s *TransferRequestStore) cancelStaleRequestTx(
	ctx context.Context,
	tx *sql.Tx,
	requestID string,
	now time.Time,
) error {
	var cancelledID string
	err := tx.QueryRowContext(ctx, `UPDATE resource_transfer_requests
		SET status = 'cancelled', resolved_at = $1, updated_at = $1
		WHERE id = $2 AND workspace_id = $3 AND status = 'pending'
		RETURNING id`, now, requestID, s.workspaceID).Scan(&cancelledID)
	if errors.Is(err, sql.ErrNoRows) {
		// A racing transition already resolved it; nothing more to persist.
		return nil
	}
	if err != nil {
		return mapStoreDataError("cancel stale transfer request", ctx, err)
	}
	if err := settleTransferNotificationsTx(ctx, tx, []string{cancelledID}, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapStoreDataError("commit stale transfer request", ctx, err)
	}
	return nil
}

type transferAgentRow struct {
	id         string
	userID     string
	visibility string
	virtual    bool
	slug       string
	trashed    bool
}

type transferGroupRow struct {
	id         string
	userID     string
	visibility string
	trashed    bool
}

func lockTransferAgentTx(
	ctx context.Context,
	tx *sql.Tx,
	agentID, workspaceID string,
) (*transferAgentRow, error) {
	var (
		row       transferAgentRow
		slug      sql.NullString
		virtual   sql.NullBool
		isDeleted sql.NullBool
		deletedAt sql.NullTime
	)
	err := tx.QueryRowContext(ctx, `SELECT id, user_id, COALESCE(visibility, ''),
		slug, virtual, is_deleted, deleted_at
		FROM agents WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, agentID, workspaceID).Scan(
		&row.id, &row.userID, &row.visibility, &slug, &virtual, &isDeleted, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreDataError("lock transfer agent", ctx, err)
	}
	row.slug = slug.String
	row.virtual = virtual.Valid && virtual.Bool
	row.trashed = (isDeleted.Valid && isDeleted.Bool) || deletedAt.Valid
	return &row, nil
}

func lockTransferGroupTx(
	ctx context.Context,
	tx *sql.Tx,
	groupID, workspaceID string,
) (*transferGroupRow, error) {
	var (
		row       transferGroupRow
		isDeleted sql.NullBool
		deletedAt sql.NullTime
	)
	err := tx.QueryRowContext(ctx, `SELECT id, user_id, COALESCE(visibility, ''),
		is_deleted, deleted_at
		FROM chat_groups WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, groupID, workspaceID).Scan(
		&row.id, &row.userID, &row.visibility, &isDeleted, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreDataError("lock transfer group", ctx, err)
	}
	row.trashed = (isDeleted.Valid && isDeleted.Bool) || deletedAt.Valid
	return &row, nil
}

func transferAgentOwnershipTx(
	ctx context.Context,
	tx *sql.Tx,
	agent *transferAgentRow,
	fromUserID, toUserID string,
	now time.Time,
) error {
	agentIDs := []string{agent.id}
	if err := guardTransferJobsTx(ctx, tx, agentIDs, nil); err != nil {
		return err
	}
	if err := guardAgentOwnedByGroupTx(ctx, tx, agent); err != nil {
		return err
	}
	if err := guardTransferSharesTx(ctx, tx, agentIDs); err != nil {
		return err
	}

	if agent.visibility == "private" || agent.visibility == "owner" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM chat_groups_agents
			WHERE agent_id = $1 AND chat_group_id IN (
				SELECT id FROM chat_groups WHERE user_id <> $2
			)`, agent.id, toUserID); err != nil {
			return mapStoreDataError("detach private agent from groups", ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_agents
			WHERE agent_id = $1 AND project_id IN (
				SELECT id FROM projects WHERE user_id <> $2
			)`, agent.id, toUserID); err != nil {
			return mapStoreDataError("detach private agent from projects", ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tasks
			SET assignee_agent_id = NULL, updated_at = $1
			WHERE assignee_agent_id = $2 AND created_by_user_id <> $3`,
			now, agent.id, toUserID); err != nil {
			return mapStoreDataError("detach private agent tasks", ctx, err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE agents
		SET user_id = $1, client_id = NULL
		WHERE id = $2 AND user_id = $3`, toUserID, agent.id, fromUserID); err != nil {
		return mapStoreDataError("transfer agent ownership", ctx, err)
	}
	return rehomeAgentOwnedRowsTx(ctx, tx, agentIDs, fromUserID, toUserID, now)
}

func guardAgentOwnedByGroupTx(ctx context.Context, tx *sql.Tx, agent *transferAgentRow) error {
	if isBuiltinAgentSlug(agent.slug) {
		return nil
	}
	var role sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT role FROM chat_groups_agents
		WHERE agent_id = $1 LIMIT 1`, agent.id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return mapStoreDataError("check agent group ownership", ctx, err)
	}
	if (role.Valid && strings.EqualFold(strings.TrimSpace(role.String), "supervisor")) || agent.virtual {
		return ErrTransferAgentOwnedByGroup
	}
	return nil
}

func isBuiltinAgentSlug(slug string) bool {
	switch slug {
	case "agent-builder", "group-agent-builder", "group-supervisor", "inbox",
		"nightly-review", "onboarding-understanding", "onboarding-task-recommender",
		"page-agent", "self-feedback-intent", "self-reflection", "skill-management",
		"task-agent", "verify-agent", "web-onboarding":
		return true
	default:
		return false
	}
}

func guardTransferSharesTx(ctx context.Context, tx *sql.Tx, agentIDs []string) error {
	if len(agentIDs) == 0 {
		return nil
	}
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM agent_shares WHERE agent_id = ANY($1::text[])
	)`, agentIDs).Scan(&exists)
	if err != nil {
		return mapStoreDataError("check agent shares", ctx, err)
	}
	if exists {
		return ErrTransferSharedBlocked
	}
	return nil
}

func guardTransferJobsTx(ctx context.Context, tx *sql.Tx, agentIDs, groupIDs []string) error {
	if len(agentIDs) > 0 {
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM agent_history_job_agents a
			JOIN agent_history_jobs j ON j.id = a.job_id
			WHERE a.agent_id = ANY($1::text[]) AND j.status = 'pending'
		)`, agentIDs).Scan(&pending); err != nil {
			return mapStoreDataError("check agent transfer jobs", ctx, err)
		}
		if pending {
			return ErrTransferInProgress
		}
		var pendingCopy bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM agent_history_jobs j
			WHERE j.status = 'pending' AND j.type = 'copy'
			  AND EXISTS (
				SELECT 1 FROM jsonb_array_elements(COALESCE(j.payload -> 'agents', '[]'::jsonb)) item
				WHERE item ->> 'sourceAgentId' = ANY($1::text[])
			  )
		)`, agentIDs).Scan(&pendingCopy); err != nil {
			return mapStoreDataError("check agent copy jobs", ctx, err)
		}
		if pendingCopy {
			return ErrTransferCopyInProgress
		}
	}
	if len(groupIDs) > 0 {
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM agent_history_job_groups g
			JOIN agent_history_jobs j ON j.id = g.job_id
			WHERE g.group_id = ANY($1::text[]) AND j.status = 'pending'
		)`, groupIDs).Scan(&pending); err != nil {
			return mapStoreDataError("check group transfer jobs", ctx, err)
		}
		if pending {
			return ErrTransferInProgress
		}
	}
	return nil
}

func rehomeAgentOwnedRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	agentIDs []string,
	fromUserID, toUserID string,
	now time.Time,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	statements := []struct {
		op    string
		query string
	}{
		{"rehome agent cron jobs", `UPDATE agent_cron_jobs
			SET enabled = false, user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent bot providers", `UPDATE agent_bot_providers
			SET enabled = false, user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent account bindings", `UPDATE agent_account_bindings
			SET user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent label assignments", `UPDATE agent_label_assignments
			SET user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent knowledge mounts", `UPDATE agents_knowledge_bases
			SET user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent file mounts", `UPDATE agents_files
			SET user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent document bindings", `UPDATE agent_documents
			SET user_id = $1, updated_at = $2
			WHERE agent_id = ANY($3::text[]) AND user_id = $4`},
		{"rehome agent spaces", `UPDATE knowledge_bases
			SET user_id = $1, client_id = NULL, updated_at = $2
			WHERE type = 'agent'
			  AND settings -> 'owner' ->> 'id' = ANY($3::text[])
			  AND user_id = $4`},
	}
	for _, item := range statements {
		if _, err := tx.ExecContext(ctx, item.query,
			toUserID, now, agentIDs, fromUserID); err != nil {
			return mapStoreDataError(item.op, ctx, err)
		}
	}
	// Exclusive quota accounts and labels follow their sole owning agents.
	if _, err := tx.ExecContext(ctx, `UPDATE agent_provider_accounts a
		SET user_id = $1, updated_at = $2
		WHERE a.user_id = $4
		  AND a.id IN (
			SELECT account_id FROM agent_account_bindings WHERE agent_id = ANY($3::text[])
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM agent_account_bindings b
			WHERE b.account_id = a.id AND b.agent_id <> ALL($3::text[])
		  )`, toUserID, now, agentIDs, fromUserID); err != nil {
		return mapStoreDataError("rehome exclusive provider accounts", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_labels l
		SET user_id = $1, updated_at = $2
		WHERE l.user_id = $4
		  AND l.id IN (
			SELECT label_id FROM agent_label_assignments WHERE agent_id = ANY($3::text[])
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM agent_label_assignments a
			WHERE a.label_id = l.id AND a.agent_id <> ALL($3::text[])
		  )`, toUserID, now, agentIDs, fromUserID); err != nil {
		return mapStoreDataError("rehome exclusive agent labels", ctx, err)
	}
	return nil
}

type transferGroupMember struct {
	agentID    string
	role       string
	slug       string
	virtual    bool
	userID     string
	visibility string
}

func transferGroupOwnershipTx(
	ctx context.Context,
	tx *sql.Tx,
	group *transferGroupRow,
	fromUserID, toUserID string,
	now time.Time,
) error {
	rows, err := tx.QueryContext(ctx, `SELECT cga.agent_id, COALESCE(cga.role, ''),
		a.slug, a.virtual, a.user_id, COALESCE(a.visibility, '')
		FROM chat_groups_agents cga
		JOIN agents a ON a.id = cga.agent_id
		WHERE cga.chat_group_id = $1
		ORDER BY cga.agent_id`, group.id)
	if err != nil {
		return mapStoreDataError("load group members", ctx, err)
	}
	members := make([]transferGroupMember, 0)
	agentIDs := make([]string, 0)
	for rows.Next() {
		var (
			member  transferGroupMember
			slug    sql.NullString
			virtual sql.NullBool
		)
		if scanErr := rows.Scan(&member.agentID, &member.role, &slug,
			&virtual, &member.userID, &member.visibility); scanErr != nil {
			rows.Close()
			return mapStoreDataError("scan group member", ctx, scanErr)
		}
		member.slug = slug.String
		member.virtual = virtual.Valid && virtual.Bool
		members = append(members, member)
		agentIDs = append(agentIDs, member.agentID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return mapStoreDataError("iterate group members", ctx, err)
	}
	rows.Close()

	if len(agentIDs) > 0 {
		// Serialize with concurrent transfers of any member agent before
		// consulting the pending job tables.
		lockRows, lockErr := tx.QueryContext(ctx, `SELECT id FROM agents
			WHERE id = ANY($1::text[]) ORDER BY id FOR UPDATE`, agentIDs)
		if lockErr != nil {
			return mapStoreDataError("lock group member agents", ctx, lockErr)
		}
		for lockRows.Next() {
		}
		if err := lockRows.Err(); err != nil {
			lockRows.Close()
			return mapStoreDataError("lock group member agents", ctx, err)
		}
		lockRows.Close()
	}
	ownedIDs := make([]string, 0)
	for _, member := range members {
		owned := !isBuiltinAgentSlug(member.slug) &&
			(member.role == "supervisor" || member.virtual)
		if owned {
			ownedIDs = append(ownedIDs, member.agentID)
		}
	}
	if err := guardTransferSharesTx(ctx, tx, ownedIDs); err != nil {
		return err
	}
	for _, member := range members {
		owned := !isBuiltinAgentSlug(member.slug) &&
			(member.role == "supervisor" || member.virtual)
		if !owned && (member.visibility == "private" || member.visibility == "owner") &&
			member.userID != toUserID {
			return ErrTransferGroupHiddenMember
		}
	}
	if err := guardTransferJobsTx(ctx, tx, agentIDs, []string{group.id}); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE chat_groups
		SET user_id = $1, client_id = NULL
		WHERE id = $2 AND user_id = $3`, toUserID, group.id, fromUserID); err != nil {
		return mapStoreDataError("transfer group ownership", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE chat_groups_agents
		SET user_id = $1 WHERE chat_group_id = $2`, toUserID, group.id); err != nil {
		return mapStoreDataError("rehome group membership rows", ctx, err)
	}
	if len(ownedIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE agents
			SET user_id = $1, client_id = NULL
			WHERE id = ANY($2::text[])`, toUserID, ownedIDs); err != nil {
			return mapStoreDataError("rehome owned group agents", ctx, err)
		}
		// Private owned agents leave other members' projects and task
		// assignments, matching the single-agent handover policy.
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_agents
			WHERE agent_id = ANY($1::text[])
			  AND agent_id IN (SELECT id FROM agents WHERE visibility IN ('private','owner'))
			  AND project_id IN (SELECT id FROM projects WHERE user_id <> $2)`,
			ownedIDs, toUserID); err != nil {
			return mapStoreDataError("detach private group agents from projects", ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tasks
			SET assignee_agent_id = NULL, updated_at = $1
			WHERE assignee_agent_id = ANY($2::text[]) AND created_by_user_id <> $3`,
			now, ownedIDs, toUserID); err != nil {
			return mapStoreDataError("detach private group agent tasks", ctx, err)
		}
		if err := rehomeAgentOwnedRowsTx(ctx, tx, ownedIDs, fromUserID, toUserID, now); err != nil {
			return err
		}
	}
	return nil
}
