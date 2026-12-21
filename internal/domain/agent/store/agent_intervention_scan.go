package store

import (
	"database/sql"
	"encoding/json"
)

const agentInterventionColumns = `i.id::text, i.operation_id, i.tool_call_id,
	i.tool_message_id, i.user_id, i.workspace_id, i.source, i.provider,
	i.interaction_kind, i.surface, i.system_action_eligibility, i.approval_mode,
	i.batch_id, i.activity_key, i.step_index, i.item_index, i.item_count,
	i.sealed, i.canonical_tool_key, i.request_revision_hash, i.allowed_actions,
	i.risk, i.review_token_hash, i.review_context, i.sanitized_request,
	i.deadline, i.status, i.resolution_id::text, i.resolving_at, i.published_at,
	i.resolved_at, i.producer_ack_at, i.version, i.created_at, i.updated_at`

func scanAgentIntervention(row rowScanner) (*AgentInterventionRecord, error) {
	var (
		rec                 AgentInterventionRecord
		toolMessageID       sql.NullString
		workspaceID         sql.NullString
		provider            sql.NullString
		approvalMode        sql.NullString
		canonicalToolKey    sql.NullString
		allowedActionsRaw   []byte
		riskRaw             []byte
		reviewContextRaw    []byte
		sanitizedRequestRaw []byte
		resolutionID        sql.NullString
		resolvingAt         sql.NullTime
		publishedAt         sql.NullTime
		resolvedAt          sql.NullTime
		producerAckAt       sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.OperationID, &rec.ToolCallID, &toolMessageID, &rec.UserID,
		&workspaceID, &rec.Source, &provider, &rec.InteractionKind, &rec.Surface,
		&rec.SystemActionEligibility, &approvalMode, &rec.BatchID, &rec.ActivityKey,
		&rec.StepIndex, &rec.ItemIndex, &rec.ItemCount, &rec.Sealed,
		&canonicalToolKey, &rec.RequestRevisionHash, &allowedActionsRaw,
		&riskRaw, &rec.ReviewTokenHash, &reviewContextRaw, &sanitizedRequestRaw,
		&rec.Deadline, &rec.Status, &resolutionID, &resolvingAt, &publishedAt,
		&resolvedAt, &producerAckAt, &rec.Version, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.ToolMessageID = nullableString(toolMessageID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Provider = nullableString(provider)
	rec.ApprovalMode = nullableString(approvalMode)
	rec.CanonicalToolKey = nullableString(canonicalToolKey)
	rec.ResolutionID = nullableString(resolutionID)
	rec.ResolvingAt = nullableTime(resolvingAt)
	rec.PublishedAt = nullableTime(publishedAt)
	rec.ResolvedAt = nullableTime(resolvedAt)
	rec.ProducerAckAt = nullableTime(producerAckAt)
	actions, err := decodeStringList(allowedActionsRaw)
	if err != nil {
		return nil, err
	}
	rec.AllowedActions = actions
	if rec.Risk, err = decodeJSONObject(riskRaw); err != nil {
		return nil, err
	}
	if rec.ReviewContext, err = decodeJSONObject(reviewContextRaw); err != nil {
		return nil, err
	}
	if rec.SanitizedRequest, err = decodeJSONObject(sanitizedRequestRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

const agentInterventionResolutionColumns = `r.id::text,
	r.resolution_request_id::text, r.operation_id, r.batch_id, r.source,
	r.user_id, r.workspace_id, r.actor_id, r.scope, r.selected_intervention_ids,
	r.expected_versions, r.expected_request_revision_hashes, r.expected_item_count,
	r.action, r.custom_execution_input_hash, r.custom_execution_state,
	r.custom_execution_attempt, r.custom_execution_lease_token::text,
	r.custom_execution_lease_expires_at, r.custom_execution_result,
	r.remember_tool_key, r.remember_effect_status, r.original_arguments,
	r.edited_arguments, r.original_request_revision_hash,
	r.edited_request_revision_hash, r.argument_effect_status, r.status,
	r.resolving_at, r.published_at, r.continuation_started_at, r.producer_ack_at,
	r.terminal_at, r.rolled_back_at, r.version, r.created_at, r.updated_at`

func scanAgentInterventionResolution(
	row rowScanner,
) (*AgentInterventionResolutionRecord, error) {
	var (
		rec                   AgentInterventionResolutionRecord
		workspaceID           sql.NullString
		selectedRaw           []byte
		expectedVersionsRaw   []byte
		expectedHashesRaw     []byte
		actionRaw             []byte
		inputHash             sql.NullString
		customState           sql.NullString
		customAttempt         sql.NullInt64
		leaseToken            sql.NullString
		leaseExpiresAt        sql.NullTime
		customResultRaw       []byte
		rememberToolKey       sql.NullString
		rememberEffectStatus  sql.NullString
		originalArguments     sql.NullString
		editedArguments       sql.NullString
		originalRevisionHash  sql.NullString
		editedRevisionHash    sql.NullString
		argumentEffectStatus  sql.NullString
		publishedAt           sql.NullTime
		continuationStartedAt sql.NullTime
		producerAckAt         sql.NullTime
		terminalAt            sql.NullTime
		rolledBackAt          sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.ResolutionRequestID, &rec.OperationID, &rec.BatchID,
		&rec.Source, &rec.UserID, &workspaceID, &rec.ActorID, &rec.Scope,
		&selectedRaw, &expectedVersionsRaw, &expectedHashesRaw,
		&rec.ExpectedItemCount, &actionRaw, &inputHash, &customState,
		&customAttempt, &leaseToken, &leaseExpiresAt, &customResultRaw,
		&rememberToolKey, &rememberEffectStatus, &originalArguments,
		&editedArguments, &originalRevisionHash, &editedRevisionHash,
		&argumentEffectStatus, &rec.Status, &rec.ResolvingAt, &publishedAt,
		&continuationStartedAt, &producerAckAt, &terminalAt, &rolledBackAt,
		&rec.Version, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	var err error
	rec.WorkspaceID = nullableString(workspaceID)
	rec.CustomExecutionInputHash = nullableString(inputHash)
	rec.CustomExecutionState = nullableString(customState)
	rec.CustomExecutionAttempt = nullableInt(customAttempt)
	rec.CustomExecutionLeaseToken = nullableString(leaseToken)
	rec.CustomExecutionLeaseExpiresAt = nullableTime(leaseExpiresAt)
	rec.RememberToolKey = nullableString(rememberToolKey)
	rec.RememberEffectStatus = nullableString(rememberEffectStatus)
	rec.OriginalArguments = nullableString(originalArguments)
	rec.EditedArguments = nullableString(editedArguments)
	rec.OriginalRequestRevisionHash = nullableString(originalRevisionHash)
	rec.EditedRequestRevisionHash = nullableString(editedRevisionHash)
	rec.ArgumentEffectStatus = nullableString(argumentEffectStatus)
	rec.PublishedAt = nullableTime(publishedAt)
	rec.ContinuationStartedAt = nullableTime(continuationStartedAt)
	rec.ProducerAckAt = nullableTime(producerAckAt)
	rec.TerminalAt = nullableTime(terminalAt)
	rec.RolledBackAt = nullableTime(rolledBackAt)
	if rec.SelectedInterventionIDs, err = decodeStringList(selectedRaw); err != nil {
		return nil, err
	}
	rec.ExpectedVersions = map[string]int{}
	if len(expectedVersionsRaw) > 0 {
		if err := json.Unmarshal(expectedVersionsRaw, &rec.ExpectedVersions); err != nil {
			return nil, err
		}
	}
	rec.ExpectedRequestRevisionHashes = map[string]string{}
	if len(expectedHashesRaw) > 0 {
		if err := json.Unmarshal(expectedHashesRaw, &rec.ExpectedRequestRevisionHashes); err != nil {
			return nil, err
		}
	}
	if rec.Action, err = decodeJSONObject(actionRaw); err != nil {
		return nil, err
	}
	if rec.CustomExecutionResult, err = decodeJSONObject(customResultRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}
