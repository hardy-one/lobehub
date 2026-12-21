package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const interventionResolutionJoin = `agent_intervention_resolutions r
	JOIN agent_operations o
		ON o.id = r.operation_id
		AND o.user_id = r.user_id
		AND o.workspace_id IS NOT DISTINCT FROM r.workspace_id`

func (s *AgentInterventionStore) getResolutionByRequestIDForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	op, requestID string,
) (*AgentInterventionResolutionRecord, error) {
	b := &queryBuilder{}
	query := `SELECT ` + agentInterventionResolutionColumns + `
		FROM agent_intervention_resolutions r
		WHERE r.resolution_request_id = ` + b.add(requestID) + `::uuid
		FOR UPDATE`
	rec, err := scanAgentInterventionResolution(
		tx.QueryRowContext(ctx, query, b.args...),
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentInterventionStore) getResolutionScoped(
	ctx context.Context,
	db dbTX,
	op, idOrRequest string,
) (*AgentInterventionResolutionRecord, error) {
	normalized, err := normalizeUUID(idOrRequest)
	if err != nil {
		return nil, invalidInputError(op, "resolution id or request id must be a valid uuid")
	}
	b := &queryBuilder{}
	idPlaceholder := b.add(normalized) + "::uuid"
	where := `(r.id = ` + idPlaceholder + ` OR r.resolution_request_id = ` +
		idPlaceholder + `) AND ` +
		operationScopeCondition(b, "o", s.userID, s.workspaceID)
	query := `SELECT ` + agentInterventionResolutionColumns + `
		FROM ` + interventionResolutionJoin + ` WHERE ` + where
	rec, err := scanAgentInterventionResolution(
		db.QueryRowContext(ctx, query, b.args...),
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "intervention resolution not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetResolution returns one resolution by id or resolution_request_id.
func (s *AgentInterventionStore) GetResolution(
	ctx context.Context,
	idOrRequest string,
) (*AgentInterventionResolutionRecord, error) {
	const op = "get agent intervention resolution"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getResolutionScoped(ctx, s.db, op, idOrRequest)
}

// ListResolutions returns scoped resolutions with filters and pagination.
func (s *AgentInterventionStore) ListResolutions(
	ctx context.Context,
	params ListAgentInterventionResolutionsParams,
) ([]*AgentInterventionResolutionRecord, int, error) {
	const op = "list agent intervention resolutions"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{operationScopeCondition(b, "o", s.userID, s.workspaceID)}
	if params.OperationID != nil && strings.TrimSpace(*params.OperationID) != "" {
		conditions = append(conditions, "r.operation_id = "+b.add(strings.TrimSpace(*params.OperationID)))
	}
	if params.BatchID != nil && strings.TrimSpace(*params.BatchID) != "" {
		conditions = append(conditions, "r.batch_id = "+b.add(strings.TrimSpace(*params.BatchID)))
	}
	if params.Status != nil && strings.TrimSpace(*params.Status) != "" {
		status := strings.TrimSpace(*params.Status)
		if !core.IsResolutionStatus(status) {
			return nil, 0, invalidInputError(op, "status is not supported")
		}
		conditions = append(conditions, "r.status = "+b.add(status))
	}
	if params.Source != nil && strings.TrimSpace(*params.Source) != "" {
		source := strings.TrimSpace(*params.Source)
		if !core.IsInterventionSource(source) {
			return nil, 0, invalidInputError(op, "source is not supported")
		}
		conditions = append(conditions, "r.source = "+b.add(source))
	}
	if params.ActorID != nil && strings.TrimSpace(*params.ActorID) != "" {
		conditions = append(conditions, "r.actor_id = "+b.add(strings.TrimSpace(*params.ActorID)))
	}
	if params.ResolutionRequestID != nil &&
		strings.TrimSpace(*params.ResolutionRequestID) != "" {
		requestID, err := normalizeUUID(*params.ResolutionRequestID)
		if err != nil {
			return nil, 0, invalidInputError(op, "resolution request id must be a valid uuid")
		}
		conditions = append(conditions, "r.resolution_request_id = "+b.add(requestID)+"::uuid")
	}
	if params.CreatedFrom != nil && params.CreatedTo != nil &&
		params.CreatedFrom.After(*params.CreatedTo) {
		return nil, 0, invalidInputError(op, "createdFrom must not follow createdTo")
	}
	if params.CreatedFrom != nil {
		conditions = append(conditions, "r.created_at >= "+b.add(params.CreatedFrom.UTC()))
	}
	if params.CreatedTo != nil {
		conditions = append(conditions, "r.created_at <= "+b.add(params.CreatedTo.UTC()))
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM `+interventionResolutionJoin+` WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, invalidInputError(op, err.Error())
	}
	query := `SELECT ` + agentInterventionResolutionColumns + `
		FROM ` + interventionResolutionJoin + ` WHERE ` + where +
		` ORDER BY r.created_at DESC, r.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentInterventionResolutionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentInterventionResolution(rows)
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

func (s *AgentInterventionStore) validateResolutionSnapshot(
	op string,
	rows []*AgentInterventionRecord,
	input ResolveAgentInterventionBatchInput,
	selectedIDs []string,
	now time.Time,
) (string, []core.InterventionValidationItem, error) {
	count := len(rows)
	if input.ExpectedItemCount != count {
		return "", nil, stateError(op, ErrInterventionInvalidState)
	}
	if len(input.ExpectedVersions) != count {
		return "", nil, invalidInputError(op, "expectedVersions must cover every intervention in the batch")
	}
	if len(input.ExpectedRequestRevisionHashes) != count {
		return "", nil, invalidInputError(op, "expectedRequestRevisionHashes must cover every intervention in the batch")
	}
	source := rows[0].Source
	if !core.IsInterventionSource(source) {
		return "", nil, invalidInputError(op, "batch source is not supported")
	}
	rowsByID := make(map[string]*AgentInterventionRecord, count)
	allIDs := make([]string, 0, count)
	for index, row := range rows {
		if !row.Sealed || row.ItemCount != count || row.ItemIndex != index ||
			row.Source != source {
			return "", nil, stateError(op, ErrInterventionInvalidState)
		}
		expectedVersion, ok := input.ExpectedVersions[row.ID]
		if !ok || expectedVersion != row.Version {
			return "", nil, stateError(op, ErrInterventionInvalidState)
		}
		expectedHash, ok := input.ExpectedRequestRevisionHashes[row.ID]
		if !ok || expectedHash != row.RequestRevisionHash {
			return "", nil, stateError(op, ErrInterventionInvalidState)
		}
		rowsByID[row.ID] = row
		allIDs = append(allIDs, row.ID)
	}
	switch input.Scope {
	case core.ResolutionScopeSingle:
		if len(selectedIDs) != 1 {
			return "", nil, invalidInputError(op, "single scope requires exactly one selected intervention")
		}
	case core.ResolutionScopeSelected:
		if len(selectedIDs) == 0 {
			return "", nil, invalidInputError(op, "selected scope requires at least one selected intervention")
		}
	case core.ResolutionScopeAll:
		if !sameStringSet(selectedIDs, allIDs) {
			return "", nil, invalidInputError(op, "all scope must select every intervention in the batch")
		}
	default:
		return "", nil, invalidInputError(op, "scope must be single, selected or all")
	}
	targets := make([]core.InterventionValidationItem, 0, len(selectedIDs))
	for _, id := range selectedIDs {
		row, ok := rowsByID[id]
		if !ok {
			return "", nil, invalidInputError(op, "selected intervention is not part of the batch")
		}
		if row.Status != core.InterventionStatusPending {
			return "", nil, stateError(op, ErrInterventionInvalidState)
		}
		if !row.Deadline.After(now) {
			return "", nil, stateError(op, ErrInterventionInvalidState)
		}
		targets = append(targets, core.InterventionValidationItem{
			AllowedActions:   row.AllowedActions,
			CanonicalToolKey: valueOrEmpty(row.CanonicalToolKey),
		})
	}
	if _, err := core.ValidateResolutionAction(input.Action, targets); err != nil {
		return "", nil, invalidInputError(op, err.Error())
	}
	return source, targets, nil
}

func sameResolutionRequest(
	existing *AgentInterventionResolutionRecord,
	input ResolveAgentInterventionBatchInput,
	operation *interventionOperationScope,
	actorID string,
	selectedIDs []string,
) bool {
	return existing.ResolutionRequestID == input.ResolutionRequestID &&
		existing.OperationID == input.OperationID &&
		existing.BatchID == input.BatchID &&
		existing.UserID == operation.UserID &&
		workspaceMatches(existing.WorkspaceID, operation.WorkspaceID) &&
		existing.ActorID == actorID &&
		existing.Scope == input.Scope &&
		sameStringSlice(existing.SelectedInterventionIDs, selectedIDs) &&
		sameIntMap(existing.ExpectedVersions, input.ExpectedVersions) &&
		sameStringMap(
			existing.ExpectedRequestRevisionHashes,
			input.ExpectedRequestRevisionHashes,
		) &&
		existing.ExpectedItemCount == input.ExpectedItemCount &&
		jsonValuesEqual(existing.Action, input.Action)
}

// ResolveBatch atomically records a resolution decision and settles selected
// pending intervention items.
func (s *AgentInterventionStore) ResolveBatch(
	ctx context.Context,
	rawInput ResolveAgentInterventionBatchInput,
) ([]*AgentInterventionRecord, *AgentInterventionResolutionRecord, bool, error) {
	const op = "resolve agent intervention batch"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, nil, false, err
	}
	input := rawInput
	input.OperationID = strings.TrimSpace(input.OperationID)
	input.BatchID = strings.TrimSpace(input.BatchID)
	input.Scope = strings.TrimSpace(input.Scope)
	if input.OperationID == "" || input.BatchID == "" {
		return nil, nil, false, invalidInputError(op, "operationId and batchId are required")
	}
	requestID, err := normalizeUUID(input.ResolutionRequestID)
	if err != nil {
		return nil, nil, false, invalidInputError(op, "resolutionRequestId must be a valid uuid")
	}
	input.ResolutionRequestID = requestID
	if !core.IsResolutionScope(input.Scope) {
		return nil, nil, false, invalidInputError(op, "scope must be single, selected or all")
	}
	selectedIDs, ok := uniqueSortedStrings(input.SelectedInterventionIDs)
	if !ok || len(selectedIDs) == 0 {
		return nil, nil, false, invalidInputError(op, "selectedInterventionIds must contain unique non-empty ids")
	}
	if input.ExpectedItemCount <= 0 {
		return nil, nil, false, invalidInputError(op, "expectedItemCount must be positive")
	}
	actionType, err := core.ResolutionActionType(input.Action)
	if err != nil {
		return nil, nil, false, invalidInputError(op, err.Error())
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	operation, err := s.lockVisibleOperation(ctx, tx, op, input.OperationID)
	if err != nil {
		return nil, nil, false, err
	}
	existing, err := s.getResolutionByRequestIDForUpdate(
		ctx, tx, op, input.ResolutionRequestID,
	)
	if err != nil {
		return nil, nil, false, err
	}
	if existing != nil {
		if !sameResolutionRequest(existing, input, operation, s.userID, selectedIDs) {
			return nil, nil, false, conflictError(op, ErrInterventionResolutionConflict)
		}
		rows, loadErr := s.loadBatchForOperation(ctx, tx, op, operation, input.BatchID, false)
		if loadErr != nil {
			return nil, nil, false, loadErr
		}
		if len(rows) == 0 {
			return nil, nil, false, notFoundError(op, "intervention batch not found")
		}
		if existing.Source != rows[0].Source {
			return nil, nil, false, conflictError(op, ErrInterventionResolutionConflict)
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, false, mapDBError(op, ctx, err)
		}
		return rows, existing, true, nil
	}
	rows, err := s.loadBatchForOperation(ctx, tx, op, operation, input.BatchID, true)
	if err != nil {
		return nil, nil, false, err
	}
	if len(rows) == 0 {
		return nil, nil, false, notFoundError(op, "intervention batch not found")
	}
	source, _, err := s.validateResolutionSnapshot(op, rows, input, selectedIDs, now)
	if err != nil {
		return nil, nil, false, err
	}
	resolution, err := s.insertInterventionResolution(
		ctx, tx, op, operation, input, source, selectedIDs, actionType, now,
	)
	if err != nil {
		return nil, nil, false, err
	}
	terminalStatus := core.TerminalInterventionStatusForAction(actionType)
	b := &queryBuilder{}
	idConditions := make([]string, 0, len(selectedIDs))
	for _, id := range selectedIDs {
		idConditions = append(idConditions, "id = "+b.add(id)+"::uuid")
	}
	conditions := []string{
		"(" + strings.Join(idConditions, " OR ") + ")",
		"operation_id = " + b.add(operation.ID),
		"batch_id = " + b.add(input.BatchID),
		"user_id = " + b.add(operation.UserID),
		"status = 'pending'",
	}
	if operation.WorkspaceID == nil {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(*operation.WorkspaceID))
	}
	query := `UPDATE agent_interventions
		SET status = ` + b.add(terminalStatus) + `,
			resolution_id = ` + b.add(resolution.ID) + `::uuid,
			resolving_at = ` + b.add(now) + `,
			resolved_at = ` + b.add(now) + `,
			updated_at = ` + b.add(now) + `,
			version = version + 1
		WHERE ` + strings.Join(conditions, " AND ") + ` RETURNING id::text`
	updatedRows, err := tx.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, nil, false, mapDBError(op, ctx, err)
	}
	updatedCount := 0
	for updatedRows.Next() {
		updatedCount++
		var updatedID string
		if scanErr := updatedRows.Scan(&updatedID); scanErr != nil {
			updatedRows.Close()
			return nil, nil, false, mapDBError(op, ctx, scanErr)
		}
	}
	if rowsErr := updatedRows.Err(); rowsErr != nil {
		updatedRows.Close()
		return nil, nil, false, mapDBError(op, ctx, rowsErr)
	}
	updatedRows.Close()
	if updatedCount != len(selectedIDs) {
		return nil, nil, false, stateError(op, ErrInterventionInvalidState)
	}
	updatedBatch, err := s.loadBatchForOperation(ctx, tx, op, operation, input.BatchID, false)
	if err != nil {
		return nil, nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, false, mapDBError(op, ctx, err)
	}
	return updatedBatch, resolution, false, nil
}

func (s *AgentInterventionStore) insertInterventionResolution(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	operation *interventionOperationScope,
	input ResolveAgentInterventionBatchInput,
	source string,
	selectedIDs []string,
	actionType string,
	now time.Time,
) (*AgentInterventionResolutionRecord, error) {
	selectedJSON, err := encodeJSONValueArg(selectedIDs)
	if err != nil {
		return nil, invalidInputError(op, "selectedInterventionIds must be valid JSON")
	}
	versionsJSON, err := encodeJSONValueArg(input.ExpectedVersions)
	if err != nil {
		return nil, invalidInputError(op, "expectedVersions must be valid JSON")
	}
	hashesJSON, err := encodeJSONValueArg(input.ExpectedRequestRevisionHashes)
	if err != nil {
		return nil, invalidInputError(op, "expectedRequestRevisionHashes must be valid JSON")
	}
	actionJSON, err := encodeJSONObjectArg(input.Action)
	if err != nil {
		return nil, invalidInputError(op, "action must be a JSON object")
	}
	var (
		customState   any
		customAttempt any
	)
	if actionType == core.AllowedActionSubmitCustom {
		customState = "pending"
		customAttempt = 0
	}
	var resolutionID string
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_intervention_resolutions (
		resolution_request_id, operation_id, batch_id, source, user_id,
		workspace_id, actor_id, scope, selected_intervention_ids,
		expected_versions, expected_request_revision_hashes, expected_item_count,
		action, custom_execution_state, custom_execution_attempt, status,
		resolving_at, terminal_at, version, created_at, updated_at
	) VALUES (
		$1::uuid, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb,
		$11::jsonb, $12, $13::jsonb, $14, $15, 'completed', $16, $16, 1,
		$16, $16
	) RETURNING id::text`,
		input.ResolutionRequestID,
		operation.ID,
		input.BatchID,
		source,
		operation.UserID,
		nullableStringArg(operation.WorkspaceID),
		s.userID,
		input.Scope,
		selectedJSON,
		versionsJSON,
		hashesJSON,
		input.ExpectedItemCount,
		actionJSON,
		customState,
		customAttempt,
		now,
	).Scan(&resolutionID)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return s.getResolutionScoped(ctx, tx, op, resolutionID)
}
