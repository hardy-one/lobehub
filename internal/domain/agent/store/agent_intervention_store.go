package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const interventionJoin = `agent_interventions i
	JOIN agent_operations o
		ON o.id = i.operation_id
		AND o.user_id = i.user_id
		AND o.workspace_id IS NOT DISTINCT FROM i.workspace_id`

type interventionOperationScope struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Status      string
}

func (s *AgentInterventionStore) lockVisibleOperation(
	ctx context.Context,
	db dbTX,
	op, id string,
) (*interventionOperationScope, error) {
	b := &queryBuilder{}
	query := `SELECT o.id, o.user_id, o.workspace_id, o.status
		FROM agent_operations o
		WHERE o.id = ` + b.add(strings.TrimSpace(id)) + ` AND ` +
		operationScopeCondition(b, "o", s.userID, s.workspaceID) +
		` FOR UPDATE`
	var result interventionOperationScope
	var workspaceID sql.NullString
	err := db.QueryRowContext(ctx, query, b.args...).Scan(
		&result.ID, &result.UserID, &workspaceID, &result.Status,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "operation not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	result.WorkspaceID = nullableString(workspaceID)
	return &result, nil
}

func (s *AgentInterventionStore) loadBatchForOperation(
	ctx context.Context,
	db dbTX,
	op string,
	operation *interventionOperationScope,
	batchID string,
	forUpdate bool,
) ([]*AgentInterventionRecord, error) {
	b := &queryBuilder{}
	conditions := []string{
		"i.operation_id = " + b.add(operation.ID),
		"i.batch_id = " + b.add(strings.TrimSpace(batchID)),
		"i.user_id = " + b.add(operation.UserID),
	}
	if operation.WorkspaceID == nil {
		conditions = append(conditions, "i.workspace_id IS NULL")
	} else {
		conditions = append(conditions, "i.workspace_id = "+b.add(*operation.WorkspaceID))
	}
	query := `SELECT ` + agentInterventionColumns + `
		FROM agent_interventions i
		WHERE ` + strings.Join(conditions, " AND ") +
		` ORDER BY i.item_index ASC, i.id ASC`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	rows, err := db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentInterventionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentIntervention(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// CreateBatch inserts and seals one complete intervention batch.
func (s *AgentInterventionStore) CreateBatch(
	ctx context.Context,
	rawInput CreateAgentInterventionBatchInput,
) ([]*AgentInterventionRecord, bool, error) {
	const op = "create agent intervention batch"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	input, err := normalizeCreateInterventionBatchInput(op, rawInput)
	if err != nil {
		return nil, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	operation, err := s.lockVisibleOperation(ctx, tx, op, input.OperationID)
	if err != nil {
		return nil, false, err
	}
	existing, err := s.loadBatchForOperation(ctx, tx, op, operation, input.BatchID, true)
	if err != nil {
		return nil, false, err
	}
	if len(existing) > 0 {
		if !sameCreateInterventionBatch(
			existing, input, operation.UserID, operation.WorkspaceID,
		) {
			return nil, false, conflictError(op, ErrInterventionIdentityConflict)
		}
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return existing, false, nil
	}
	if input.Source == core.InterventionSourceRuntime &&
		operation.Status != core.OperationStatusWaitingForHuman {
		return nil, false, conflictError(op, ErrInterventionIdentityConflict)
	}
	now := s.now().UTC()
	for index, item := range input.Items {
		if err := insertInterventionItem(
			ctx, tx, op, operation, input, item, index, now,
		); err != nil {
			return nil, false, err
		}
	}
	created, err := s.loadBatchForOperation(ctx, tx, op, operation, input.BatchID, false)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return created, true, nil
}

func insertInterventionItem(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	operation *interventionOperationScope,
	input CreateAgentInterventionBatchInput,
	item CreateAgentInterventionItemInput,
	itemIndex int,
	now time.Time,
) error {
	allowedActions, err := encodeJSONValueArg(item.AllowedActions)
	if err != nil {
		return invalidInputError(op, "allowedActions must be valid JSON")
	}
	reviewContext, err := encodeJSONObjectArg(item.ReviewContext)
	if err != nil {
		return invalidInputError(op, "reviewContext must be valid JSON")
	}
	sanitizedRequest, err := encodeJSONObjectArg(item.SanitizedRequest)
	if err != nil {
		return invalidInputError(op, "sanitizedRequest must be valid JSON")
	}
	risk, err := encodeJSONObjectArg(item.Risk)
	if err != nil {
		return invalidInputError(op, "risk must be valid JSON")
	}
	provider := item.Provider
	if provider == nil {
		provider = input.Provider
	}
	b := &queryBuilder{}
	query := `INSERT INTO agent_interventions (
		operation_id, tool_call_id, tool_message_id, user_id, workspace_id,
		source, provider, interaction_kind, surface, system_action_eligibility,
		approval_mode, batch_id, activity_key, step_index, item_index, item_count,
		sealed, canonical_tool_key, request_revision_hash, allowed_actions, risk,
		review_token_hash, review_context, sanitized_request, deadline, status,
		version, created_at, updated_at
	) VALUES (
		` + b.add(operation.ID) + `, ` + b.add(item.ToolCallID) + `,
		` + b.add(nullableStringArg(item.ToolMessageID)) + `,
		` + b.add(operation.UserID) + `,
		` + b.add(nullableStringArg(operation.WorkspaceID)) + `,
		` + b.add(input.Source) + `, ` + b.add(nullableStringArg(provider)) + `,
		` + b.add(item.InteractionKind) + `, ` + b.add(item.Surface) + `,
		` + b.add(input.SystemActionEligibility) + `,
		` + b.add(nullableStringArg(input.ApprovalMode)) + `,
		` + b.add(input.BatchID) + `, ` + b.add(input.ActivityKey) + `,
		` + b.add(input.StepIndex) + `, ` + b.add(itemIndex) + `,
		` + b.add(len(input.Items)) + `, true,
		` + b.add(nullableStringArg(item.CanonicalToolKey)) + `,
		` + b.add(item.RequestRevisionHash) + `, ` + b.add(allowedActions) + `::jsonb,
		` + b.add(risk) + `::jsonb, ` + b.add(item.ReviewTokenHash) + `,
		` + b.add(reviewContext) + `::jsonb, ` + b.add(sanitizedRequest) + `::jsonb,
		` + b.add(input.Deadline) + `, 'pending', 1, ` + b.add(now) + `,
		` + b.add(now) + `
	) RETURNING id::text`
	var id string
	if err := tx.QueryRowContext(ctx, query, b.args...).Scan(&id); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentInterventionStore) getIntervention(
	ctx context.Context,
	db dbTX,
	op, id string,
	forUpdate bool,
) (*AgentInterventionRecord, error) {
	normalizedID, err := normalizeUUID(id)
	if err != nil {
		return nil, invalidInputError(op, "intervention id must be a valid uuid")
	}
	b := &queryBuilder{}
	where := "i.id = " + b.add(normalizedID) + "::uuid AND " +
		operationScopeCondition(b, "o", s.userID, s.workspaceID)
	query := `SELECT ` + agentInterventionColumns + `
		FROM ` + interventionJoin + `
		WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE OF i`
	}
	rec, err := scanAgentIntervention(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "intervention not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Get returns one intervention visible through its owning operation.
func (s *AgentInterventionStore) Get(
	ctx context.Context,
	id string,
) (*AgentInterventionRecord, error) {
	const op = "get agent intervention"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getIntervention(ctx, s.db, op, id, false)
}

// List returns scoped interventions with filters and pagination.
func (s *AgentInterventionStore) List(
	ctx context.Context,
	params ListAgentInterventionsParams,
) ([]*AgentInterventionRecord, int, error) {
	const op = "list agent interventions"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{operationScopeCondition(b, "o", s.userID, s.workspaceID)}
	if params.OperationID != nil && strings.TrimSpace(*params.OperationID) != "" {
		conditions = append(conditions, "i.operation_id = "+b.add(strings.TrimSpace(*params.OperationID)))
	}
	if params.BatchID != nil && strings.TrimSpace(*params.BatchID) != "" {
		conditions = append(conditions, "i.batch_id = "+b.add(strings.TrimSpace(*params.BatchID)))
	}
	if params.Status != nil && strings.TrimSpace(*params.Status) != "" {
		status := strings.TrimSpace(*params.Status)
		if !core.IsInterventionStatus(status) {
			return nil, 0, invalidInputError(op, "status is not supported")
		}
		conditions = append(conditions, "i.status = "+b.add(status))
	}
	if params.Source != nil && strings.TrimSpace(*params.Source) != "" {
		source := strings.TrimSpace(*params.Source)
		if !core.IsInterventionSource(source) {
			return nil, 0, invalidInputError(op, "source is not supported")
		}
		conditions = append(conditions, "i.source = "+b.add(source))
	}
	if params.InteractionKind != nil && strings.TrimSpace(*params.InteractionKind) != "" {
		kind := strings.TrimSpace(*params.InteractionKind)
		if !core.IsInterventionKind(kind) {
			return nil, 0, invalidInputError(op, "interaction kind is not supported")
		}
		conditions = append(conditions, "i.interaction_kind = "+b.add(kind))
	}
	if params.ToolCallID != nil && strings.TrimSpace(*params.ToolCallID) != "" {
		conditions = append(conditions, "i.tool_call_id = "+b.add(strings.TrimSpace(*params.ToolCallID)))
	}
	if params.ResolutionID != nil && strings.TrimSpace(*params.ResolutionID) != "" {
		resolutionID, normalizeErr := normalizeUUID(*params.ResolutionID)
		if normalizeErr != nil {
			return nil, 0, invalidInputError(op, "resolution id must be a valid uuid")
		}
		conditions = append(conditions, "i.resolution_id = "+b.add(resolutionID)+"::uuid")
	}
	for _, filter := range []struct {
		column string
		from   *time.Time
		to     *time.Time
	}{
		{"i.created_at", params.CreatedFrom, params.CreatedTo},
		{"i.deadline", params.DeadlineFrom, params.DeadlineTo},
	} {
		if filter.from != nil && filter.to != nil && filter.from.After(*filter.to) {
			return nil, 0, invalidInputError(op, "time range start must not follow its end")
		}
		if filter.from != nil {
			conditions = append(conditions, filter.column+" >= "+b.add(filter.from.UTC()))
		}
		if filter.to != nil {
			conditions = append(conditions, filter.column+" <= "+b.add(filter.to.UTC()))
		}
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM `+interventionJoin+` WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, invalidInputError(op, err.Error())
	}
	query := `SELECT ` + agentInterventionColumns + `
		FROM ` + interventionJoin + ` WHERE ` + where +
		` ORDER BY i.created_at DESC, i.operation_id ASC, i.batch_id ASC,
			i.item_index ASC, i.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentInterventionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentIntervention(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

// Cancel marks one pending intervention cancelled.
func (s *AgentInterventionStore) Cancel(
	ctx context.Context,
	id string,
	expectedVersion *int,
) (*AgentInterventionRecord, bool, error) {
	const op = "cancel agent intervention"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	if expectedVersion != nil && *expectedVersion <= 0 {
		return nil, false, invalidInputError(op, "expectedVersion must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	row, err := s.getIntervention(ctx, tx, op, id, true)
	if err != nil {
		return nil, false, err
	}
	if expectedVersion != nil && row.Version != *expectedVersion {
		return nil, false, stateError(op, ErrInterventionInvalidState)
	}
	if row.Status == core.InterventionStatusCancelled {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return row, true, nil
	}
	if row.Status != core.InterventionStatusPending {
		return nil, false, stateError(op, ErrInterventionInvalidState)
	}
	now := s.now().UTC()
	var updatedID string
	err = tx.QueryRowContext(ctx, `UPDATE agent_interventions
		SET status = 'cancelled', resolved_at = $1, updated_at = $1,
			version = version + 1
		WHERE id = $2::uuid AND status = 'pending'
		RETURNING id::text`, now, row.ID).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, stateError(op, ErrInterventionInvalidState)
	}
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	updated, err := s.getIntervention(ctx, tx, op, updatedID, false)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return updated, false, nil
}
