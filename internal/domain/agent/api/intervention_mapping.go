package api

import (
	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func interventionSourceFromProto(value agentv1.AgentInterventionSource) (string, error) {
	switch value {
	case agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME:
		return core.InterventionSourceRuntime, nil
	case agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_HETEROGENEOUS:
		return core.InterventionSourceHeterogeneous, nil
	case agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_MCP:
		return core.InterventionSourceMCP, nil
	default:
		return "", invalidArgument("source is not supported")
	}
}

func interventionSourceToProto(value string) agentv1.AgentInterventionSource {
	switch value {
	case core.InterventionSourceRuntime:
		return agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_RUNTIME
	case core.InterventionSourceHeterogeneous:
		return agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_HETEROGENEOUS
	case core.InterventionSourceMCP:
		return agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_MCP
	default:
		return agentv1.AgentInterventionSource_AGENT_INTERVENTION_SOURCE_UNSPECIFIED
	}
}

func interventionKindFromProto(value agentv1.AgentInterventionKind) (string, error) {
	switch value {
	case agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_TOOL_APPROVAL:
		return core.InterventionKindToolApproval, nil
	case agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_CUSTOM:
		return core.InterventionKindCustom, nil
	case agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_QUESTION:
		return core.InterventionKindQuestion, nil
	case agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_PERMISSION:
		return core.InterventionKindPermission, nil
	case agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_PLAN:
		return core.InterventionKindPlan, nil
	default:
		return "", invalidArgument("interaction kind is not supported")
	}
}

func interventionKindToProto(value string) agentv1.AgentInterventionKind {
	switch value {
	case core.InterventionKindToolApproval:
		return agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_TOOL_APPROVAL
	case core.InterventionKindCustom:
		return agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_CUSTOM
	case core.InterventionKindQuestion:
		return agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_QUESTION
	case core.InterventionKindPermission:
		return agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_PERMISSION
	case core.InterventionKindPlan:
		return agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_PLAN
	default:
		return agentv1.AgentInterventionKind_AGENT_INTERVENTION_KIND_UNSPECIFIED
	}
}

func interventionSurfaceFromProto(
	value agentv1.AgentInterventionSurface,
) (string, error) {
	switch value {
	case agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_BINARY:
		return core.InterventionSurfaceBinary, nil
	case agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_FORM:
		return core.InterventionSurfaceForm, nil
	default:
		return "", invalidArgument("surface is not supported")
	}
}

func interventionSurfaceToProto(value string) agentv1.AgentInterventionSurface {
	switch value {
	case core.InterventionSurfaceBinary:
		return agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_BINARY
	case core.InterventionSurfaceForm:
		return agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_FORM
	default:
		return agentv1.AgentInterventionSurface_AGENT_INTERVENTION_SURFACE_UNSPECIFIED
	}
}

func interventionEligibilityFromProto(
	value agentv1.AgentInterventionSystemActionEligibility,
) (string, error) {
	switch value {
	case agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_REVIEW_ONLY:
		return core.InterventionEligibilityReviewOnly, nil
	case agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_SAFE_SINGLE_BINARY:
		return core.InterventionEligibilitySafeSingle, nil
	default:
		return "", invalidArgument("system action eligibility is not supported")
	}
}

func interventionEligibilityToProto(
	value string,
) agentv1.AgentInterventionSystemActionEligibility {
	switch value {
	case core.InterventionEligibilityReviewOnly:
		return agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_REVIEW_ONLY
	case core.InterventionEligibilitySafeSingle:
		return agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_SAFE_SINGLE_BINARY
	default:
		return agentv1.AgentInterventionSystemActionEligibility_AGENT_INTERVENTION_SYSTEM_ACTION_ELIGIBILITY_UNSPECIFIED
	}
}

func interventionApprovalModeFromProto(
	value agentv1.AgentInterventionApprovalMode,
) (string, error) {
	switch value {
	case agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_AUTO_RUN:
		return core.InterventionApprovalAutoRun, nil
	case agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_ALLOW_LIST:
		return core.InterventionApprovalAllowList, nil
	case agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_MANUAL:
		return core.InterventionApprovalManual, nil
	case agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_HEADLESS:
		return core.InterventionApprovalHeadless, nil
	default:
		return "", invalidArgument("approval mode is not supported")
	}
}

func interventionApprovalModeToProto(
	value string,
) agentv1.AgentInterventionApprovalMode {
	switch value {
	case core.InterventionApprovalAutoRun:
		return agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_AUTO_RUN
	case core.InterventionApprovalAllowList:
		return agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_ALLOW_LIST
	case core.InterventionApprovalManual:
		return agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_MANUAL
	case core.InterventionApprovalHeadless:
		return agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_HEADLESS
	default:
		return agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_UNSPECIFIED
	}
}

func interventionStatusFromProto(value agentv1.AgentInterventionStatus) (string, error) {
	switch value {
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PENDING:
		return core.InterventionStatusPending, nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVING:
		return core.InterventionStatusResolving, nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PUBLISHED:
		return core.InterventionStatusPublished, nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVED:
		return core.InterventionStatusResolved, nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_CANCELLED:
		return core.InterventionStatusCancelled, nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_TIMED_OUT:
		return core.InterventionStatusTimedOut, nil
	case agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_SESSION_ENDED:
		return core.InterventionStatusSessionEnded, nil
	default:
		return "", invalidArgument("status is not supported")
	}
}

func interventionStatusToProto(value string) agentv1.AgentInterventionStatus {
	switch value {
	case core.InterventionStatusPending:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PENDING
	case core.InterventionStatusResolving:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVING
	case core.InterventionStatusPublished:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_PUBLISHED
	case core.InterventionStatusResolved:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_RESOLVED
	case core.InterventionStatusCancelled:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_CANCELLED
	case core.InterventionStatusTimedOut:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_TIMED_OUT
	case core.InterventionStatusSessionEnded:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_SESSION_ENDED
	default:
		return agentv1.AgentInterventionStatus_AGENT_INTERVENTION_STATUS_UNSPECIFIED
	}
}

func resolutionScopeFromProto(
	value agentv1.AgentInterventionResolutionScope,
) (string, error) {
	switch value {
	case agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SINGLE:
		return core.ResolutionScopeSingle, nil
	case agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SELECTED:
		return core.ResolutionScopeSelected, nil
	case agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_ALL:
		return core.ResolutionScopeAll, nil
	default:
		return "", invalidArgument("resolution scope is not supported")
	}
}

func resolutionScopeToProto(value string) agentv1.AgentInterventionResolutionScope {
	switch value {
	case core.ResolutionScopeSingle:
		return agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SINGLE
	case core.ResolutionScopeSelected:
		return agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_SELECTED
	case core.ResolutionScopeAll:
		return agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_ALL
	default:
		return agentv1.AgentInterventionResolutionScope_AGENT_INTERVENTION_RESOLUTION_SCOPE_UNSPECIFIED
	}
}

func resolutionStatusFromProto(
	value agentv1.AgentInterventionResolutionStatus,
) (string, error) {
	switch value {
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_UNSPECIFIED:
		return "", nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_RESOLVING:
		return core.ResolutionStatusResolving, nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_PUBLISHED:
		return core.ResolutionStatusPublished, nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_ACKNOWLEDGED:
		return core.ResolutionStatusAcknowledged, nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_COMPLETED:
		return core.ResolutionStatusCompleted, nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_ROLLED_BACK:
		return core.ResolutionStatusRolledBack, nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_TIMED_OUT:
		return core.ResolutionStatusTimedOut, nil
	case agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_SESSION_ENDED:
		return core.ResolutionStatusSessionEnded, nil
	default:
		return "", invalidArgument("resolution status is not supported")
	}
}

func resolutionStatusToProto(
	value string,
) agentv1.AgentInterventionResolutionStatus {
	switch value {
	case core.ResolutionStatusResolving:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_RESOLVING
	case core.ResolutionStatusPublished:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_PUBLISHED
	case core.ResolutionStatusAcknowledged:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_ACKNOWLEDGED
	case core.ResolutionStatusCompleted:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_COMPLETED
	case core.ResolutionStatusRolledBack:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_ROLLED_BACK
	case core.ResolutionStatusTimedOut:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_TIMED_OUT
	case core.ResolutionStatusSessionEnded:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_SESSION_ENDED
	default:
		return agentv1.AgentInterventionResolutionStatus_AGENT_INTERVENTION_RESOLUTION_STATUS_UNSPECIFIED
	}
}

func interventionToProto(
	rec *store.AgentInterventionRecord,
) (*agentv1.AgentIntervention, error) {
	deadline, err := toProtoTimestamp(rec.Deadline)
	if err != nil {
		return nil, err
	}
	resolvingAt, err := toProtoOptionalTimestamp(rec.ResolvingAt)
	if err != nil {
		return nil, err
	}
	publishedAt, err := toProtoOptionalTimestamp(rec.PublishedAt)
	if err != nil {
		return nil, err
	}
	resolvedAt, err := toProtoOptionalTimestamp(rec.ResolvedAt)
	if err != nil {
		return nil, err
	}
	producerAckAt, err := toProtoOptionalTimestamp(rec.ProducerAckAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	risk, err := toProtoValue(rec.Risk)
	if err != nil {
		return nil, err
	}
	reviewContext, err := toProtoStruct(rec.ReviewContext)
	if err != nil {
		return nil, err
	}
	sanitizedRequest, err := toProtoStruct(rec.SanitizedRequest)
	if err != nil {
		return nil, err
	}
	var approvalMode *agentv1.AgentInterventionApprovalMode
	if rec.ApprovalMode != nil {
		mapped := interventionApprovalModeToProto(*rec.ApprovalMode)
		approvalMode = &mapped
	}
	allowedActions := append([]string(nil), rec.AllowedActions...)
	return &agentv1.AgentIntervention{
		Id:                      rec.ID,
		OperationId:             rec.OperationID,
		ToolCallId:              rec.ToolCallID,
		ToolMessageId:           stringPtrCopy(rec.ToolMessageID),
		UserId:                  rec.UserID,
		WorkspaceId:             stringPtrCopy(rec.WorkspaceID),
		Source:                  interventionSourceToProto(rec.Source),
		Provider:                stringPtrCopy(rec.Provider),
		InteractionKind:         interventionKindToProto(rec.InteractionKind),
		Surface:                 interventionSurfaceToProto(rec.Surface),
		SystemActionEligibility: interventionEligibilityToProto(rec.SystemActionEligibility),
		ApprovalMode:            approvalMode,
		BatchId:                 rec.BatchID,
		ActivityKey:             rec.ActivityKey,
		StepIndex:               int32Value(rec.StepIndex),
		ItemIndex:               int32Value(rec.ItemIndex),
		ItemCount:               int32Value(rec.ItemCount),
		Sealed:                  rec.Sealed,
		CanonicalToolKey:        stringPtrCopy(rec.CanonicalToolKey),
		RequestRevisionHash:     rec.RequestRevisionHash,
		AllowedActions:          allowedActions,
		Risk:                    risk,
		ReviewTokenHash:         rec.ReviewTokenHash,
		ReviewContext:           reviewContext,
		SanitizedRequest:        sanitizedRequest,
		Deadline:                deadline,
		Status:                  interventionStatusToProto(rec.Status),
		ResolutionId:            stringPtrCopy(rec.ResolutionID),
		ResolvingAt:             resolvingAt,
		PublishedAt:             publishedAt,
		ResolvedAt:              resolvedAt,
		ProducerAckAt:           producerAckAt,
		Version:                 int32Value(rec.Version),
		CreatedAt:               createdAt,
		UpdatedAt:               updatedAt,
	}, nil
}

func resolutionToProto(
	rec *store.AgentInterventionResolutionRecord,
) (*agentv1.AgentInterventionResolution, error) {
	resolvingAt, err := toProtoTimestamp(rec.ResolvingAt)
	if err != nil {
		return nil, err
	}
	publishedAt, err := toProtoOptionalTimestamp(rec.PublishedAt)
	if err != nil {
		return nil, err
	}
	continuationStartedAt, err := toProtoOptionalTimestamp(rec.ContinuationStartedAt)
	if err != nil {
		return nil, err
	}
	producerAckAt, err := toProtoOptionalTimestamp(rec.ProducerAckAt)
	if err != nil {
		return nil, err
	}
	terminalAt, err := toProtoOptionalTimestamp(rec.TerminalAt)
	if err != nil {
		return nil, err
	}
	rolledBackAt, err := toProtoOptionalTimestamp(rec.RolledBackAt)
	if err != nil {
		return nil, err
	}
	leaseExpiresAt, err := toProtoOptionalTimestamp(rec.CustomExecutionLeaseExpiresAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	action, err := toProtoStruct(rec.Action)
	if err != nil {
		return nil, err
	}
	customResult, err := toProtoStruct(rec.CustomExecutionResult)
	if err != nil {
		return nil, err
	}
	versions := make(map[string]int32, len(rec.ExpectedVersions))
	for id, version := range rec.ExpectedVersions {
		versions[id] = int32Value(version)
	}
	hashes := make(map[string]string, len(rec.ExpectedRequestRevisionHashes))
	for id, hash := range rec.ExpectedRequestRevisionHashes {
		hashes[id] = hash
	}
	selected := append([]string(nil), rec.SelectedInterventionIDs...)
	return &agentv1.AgentInterventionResolution{
		Id:                            rec.ID,
		ResolutionRequestId:           rec.ResolutionRequestID,
		OperationId:                   rec.OperationID,
		BatchId:                       rec.BatchID,
		Source:                        interventionSourceToProto(rec.Source),
		UserId:                        rec.UserID,
		WorkspaceId:                   stringPtrCopy(rec.WorkspaceID),
		ActorId:                       rec.ActorID,
		Scope:                         resolutionScopeToProto(rec.Scope),
		SelectedInterventionIds:       selected,
		ExpectedVersions:              versions,
		ExpectedRequestRevisionHashes: hashes,
		ExpectedItemCount:             int32Value(rec.ExpectedItemCount),
		Action:                        action,
		CustomExecutionInputHash:      stringPtrCopy(rec.CustomExecutionInputHash),
		CustomExecutionState:          stringPtrCopy(rec.CustomExecutionState),
		CustomExecutionAttempt:        int32PtrFromInt(rec.CustomExecutionAttempt),
		CustomExecutionLeaseToken:     stringPtrCopy(rec.CustomExecutionLeaseToken),
		CustomExecutionLeaseExpiresAt: leaseExpiresAt,
		CustomExecutionResult:         customResult,
		RememberToolKey:               stringPtrCopy(rec.RememberToolKey),
		RememberEffectStatus:          stringPtrCopy(rec.RememberEffectStatus),
		OriginalArguments:             stringPtrCopy(rec.OriginalArguments),
		EditedArguments:               stringPtrCopy(rec.EditedArguments),
		OriginalRequestRevisionHash:   stringPtrCopy(rec.OriginalRequestRevisionHash),
		EditedRequestRevisionHash:     stringPtrCopy(rec.EditedRequestRevisionHash),
		ArgumentEffectStatus:          stringPtrCopy(rec.ArgumentEffectStatus),
		Status:                        resolutionStatusToProto(rec.Status),
		ResolvingAt:                   resolvingAt,
		PublishedAt:                   publishedAt,
		ContinuationStartedAt:         continuationStartedAt,
		ProducerAckAt:                 producerAckAt,
		TerminalAt:                    terminalAt,
		RolledBackAt:                  rolledBackAt,
		Version:                       int32Value(rec.Version),
		CreatedAt:                     createdAt,
		UpdatedAt:                     updatedAt,
	}, nil
}

func createInterventionBatchInputFromProto(
	msg *agentv1.CreateInterventionBatchRequest,
) (store.CreateAgentInterventionBatchInput, error) {
	source, err := interventionSourceFromProto(msg.GetSource())
	if err != nil {
		return store.CreateAgentInterventionBatchInput{}, err
	}
	if source == "" {
		return store.CreateAgentInterventionBatchInput{}, invalidArgument("source is required")
	}
	eligibility, err := interventionEligibilityFromProto(
		msg.GetSystemActionEligibility(),
	)
	if err != nil {
		return store.CreateAgentInterventionBatchInput{}, err
	}
	if eligibility == "" {
		return store.CreateAgentInterventionBatchInput{}, invalidArgument("system_action_eligibility is required")
	}
	deadline, err := timeFromProtoRequired(msg.GetDeadline(), "deadline")
	if err != nil {
		return store.CreateAgentInterventionBatchInput{}, err
	}
	var approvalMode *string
	if msg.ApprovalMode != agentv1.AgentInterventionApprovalMode_AGENT_INTERVENTION_APPROVAL_MODE_UNSPECIFIED {
		mapped, mapErr := interventionApprovalModeFromProto(msg.ApprovalMode)
		if mapErr != nil || mapped == "" {
			return store.CreateAgentInterventionBatchInput{}, invalidArgument("approval_mode must not be unspecified")
		}
		approvalMode = &mapped
	}
	items := make([]store.CreateAgentInterventionItemInput, 0, len(msg.Items))
	for _, item := range msg.Items {
		if item == nil {
			return store.CreateAgentInterventionBatchInput{}, invalidArgument("items must not contain null")
		}
		kind, kindErr := interventionKindFromProto(item.GetInteractionKind())
		if kindErr != nil || kind == "" {
			return store.CreateAgentInterventionBatchInput{}, invalidArgument("interaction_kind is required")
		}
		surface, surfaceErr := interventionSurfaceFromProto(item.GetSurface())
		if surfaceErr != nil || surface == "" {
			return store.CreateAgentInterventionBatchInput{}, invalidArgument("surface is required")
		}
		items = append(items, store.CreateAgentInterventionItemInput{
			AllowedActions:      append([]string(nil), item.AllowedActions...),
			CanonicalToolKey:    stringPtrCopy(item.CanonicalToolKey),
			InteractionKind:     kind,
			Provider:            stringPtrCopy(item.Provider),
			RequestRevisionHash: item.GetRequestRevisionHash(),
			ReviewContext:       structToMap(item.ReviewContext),
			ReviewTokenHash:     item.GetReviewTokenHash(),
			Risk:                mapFromValue(item.Risk),
			SanitizedRequest:    structToMap(item.SanitizedRequest),
			Surface:             surface,
			ToolCallID:          item.GetToolCallId(),
			ToolMessageID:       stringPtrCopy(item.ToolMessageId),
		})
	}
	return store.CreateAgentInterventionBatchInput{
		ActivityKey:             msg.GetActivityKey(),
		ApprovalMode:            approvalMode,
		BatchID:                 msg.GetBatchId(),
		Deadline:                deadline,
		Items:                   items,
		OperationID:             msg.GetOperationId(),
		Provider:                stringPtrCopy(msg.Provider),
		Source:                  source,
		StepIndex:               int(msg.GetStepIndex()),
		SystemActionEligibility: eligibility,
	}, nil
}

func interventionListParamsFromProto(
	msg *agentv1.ListInterventionsRequest,
) (store.ListAgentInterventionsParams, error) {
	params := store.ListAgentInterventionsParams{
		OperationID:  stringPtrCopy(msg.OperationId),
		BatchID:      stringPtrCopy(msg.BatchId),
		ToolCallID:   stringPtrCopy(msg.ToolCallId),
		ResolutionID: stringPtrCopy(msg.ResolutionId),
		Limit:        int(msg.GetLimit()),
		Offset:       int(msg.GetOffset()),
	}
	if msg.Status != nil {
		status, err := interventionStatusFromProto(*msg.Status)
		if err != nil || status == "" {
			return params, invalidArgument("status must not be unspecified")
		}
		params.Status = &status
	}
	if msg.Source != nil {
		source, err := interventionSourceFromProto(*msg.Source)
		if err != nil || source == "" {
			return params, invalidArgument("source must not be unspecified")
		}
		params.Source = &source
	}
	if msg.InteractionKind != nil {
		kind, err := interventionKindFromProto(*msg.InteractionKind)
		if err != nil || kind == "" {
			return params, invalidArgument("interaction_kind must not be unspecified")
		}
		params.InteractionKind = &kind
	}
	var err error
	if params.CreatedFrom, err = timeFromProtoOptional(msg.CreatedFrom); err != nil {
		return params, err
	}
	if params.CreatedTo, err = timeFromProtoOptional(msg.CreatedTo); err != nil {
		return params, err
	}
	if params.DeadlineFrom, err = timeFromProtoOptional(msg.DeadlineFrom); err != nil {
		return params, err
	}
	if params.DeadlineTo, err = timeFromProtoOptional(msg.DeadlineTo); err != nil {
		return params, err
	}
	return params, nil
}

func resolveInterventionBatchInputFromProto(
	msg *agentv1.ResolveInterventionBatchRequest,
) (store.ResolveAgentInterventionBatchInput, error) {
	scope, err := resolutionScopeFromProto(msg.GetScope())
	if err != nil {
		return store.ResolveAgentInterventionBatchInput{}, err
	}
	if scope == "" {
		return store.ResolveAgentInterventionBatchInput{}, invalidArgument("scope is required")
	}
	expectedVersions := make(map[string]int, len(msg.ExpectedVersions))
	for id, version := range msg.ExpectedVersions {
		expectedVersions[id] = int(version)
	}
	expectedHashes := make(map[string]string, len(msg.ExpectedRequestRevisionHashes))
	for id, hash := range msg.ExpectedRequestRevisionHashes {
		expectedHashes[id] = hash
	}
	return store.ResolveAgentInterventionBatchInput{
		Action:                        structToMap(msg.Action),
		BatchID:                       msg.GetBatchId(),
		ExpectedItemCount:             int(msg.GetExpectedItemCount()),
		ExpectedRequestRevisionHashes: expectedHashes,
		ExpectedVersions:              expectedVersions,
		OperationID:                   msg.GetOperationId(),
		ResolutionRequestID:           msg.GetResolutionRequestId(),
		Scope:                         scope,
		SelectedInterventionIDs:       append([]string(nil), msg.SelectedInterventionIds...),
	}, nil
}

func resolutionListParamsFromProto(
	msg *agentv1.ListInterventionResolutionsRequest,
) (store.ListAgentInterventionResolutionsParams, error) {
	params := store.ListAgentInterventionResolutionsParams{
		OperationID:         stringPtrCopy(msg.OperationId),
		BatchID:             stringPtrCopy(msg.BatchId),
		ActorID:             stringPtrCopy(msg.ActorId),
		ResolutionRequestID: stringPtrCopy(msg.ResolutionRequestId),
		Limit:               int(msg.GetLimit()),
		Offset:              int(msg.GetOffset()),
	}
	if msg.Status != nil {
		status, err := resolutionStatusFromProto(*msg.Status)
		if err != nil || status == "" {
			return params, invalidArgument("status must not be unspecified")
		}
		params.Status = &status
	}
	if msg.Source != nil {
		source, err := interventionSourceFromProto(*msg.Source)
		if err != nil || source == "" {
			return params, invalidArgument("source must not be unspecified")
		}
		params.Source = &source
	}
	var err error
	if params.CreatedFrom, err = timeFromProtoOptional(msg.CreatedFrom); err != nil {
		return params, err
	}
	if params.CreatedTo, err = timeFromProtoOptional(msg.CreatedTo); err != nil {
		return params, err
	}
	return params, nil
}
