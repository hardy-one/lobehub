package api

import (
	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"google.golang.org/protobuf/types/known/structpb"
)

func operationStatusFromProto(
	value agentv1.AgentOperationStatus,
) (string, error) {
	switch value {
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED:
		return "", nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_IDLE:
		return core.OperationStatusIdle, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING:
		return core.OperationStatusRunning, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN:
		return core.OperationStatusWaitingForHuman, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_ASYNC_TOOL:
		return core.OperationStatusWaitingForAsync, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_CLIENT:
		return core.OperationStatusWaitingForClient, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE:
		return core.OperationStatusDone, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_ERROR:
		return core.OperationStatusError, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_INTERRUPTED:
		return core.OperationStatusInterrupted, nil
	case agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_ABANDONED:
		return core.OperationStatusAbandoned, nil
	default:
		return "", invalidArgument("status is not supported")
	}
}

func operationStatusToProto(value string) agentv1.AgentOperationStatus {
	switch value {
	case core.OperationStatusIdle:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_IDLE
	case core.OperationStatusRunning:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING
	case core.OperationStatusWaitingForHuman:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_HUMAN
	case core.OperationStatusWaitingForAsync:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_ASYNC_TOOL
	case core.OperationStatusWaitingForClient:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_WAITING_FOR_CLIENT
	case core.OperationStatusDone:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_DONE
	case core.OperationStatusError:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_ERROR
	case core.OperationStatusInterrupted:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_INTERRUPTED
	case core.OperationStatusAbandoned:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_ABANDONED
	default:
		return agentv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED
	}
}

func operationCompletionReasonFromProto(
	value agentv1.AgentOperationCompletionReason,
) (string, error) {
	switch value {
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_UNSPECIFIED:
		return "", nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_COST_LIMIT:
		return core.OperationCompletionCostLimit, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_DONE:
		return core.OperationCompletionDone, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_ERROR:
		return core.OperationCompletionError, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_INTERRUPTED:
		return core.OperationCompletionInterrupted, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_LEASE_EXPIRED:
		return core.OperationCompletionLeaseExpired, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_MAX_STEPS:
		return core.OperationCompletionMaxSteps, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_TOOL_CALL_REPEAT_LIMIT:
		return core.OperationCompletionRepeatLimit, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_WAITING_FOR_ASYNC_TOOL:
		return core.OperationCompletionWaitingAsync, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_WAITING_FOR_CLIENT:
		return core.OperationCompletionWaitingClient, nil
	case agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_WAITING_FOR_HUMAN:
		return core.OperationCompletionWaitingHuman, nil
	default:
		return "", invalidArgument("completion reason is not supported")
	}
}

func operationCompletionReasonToProto(
	value string,
) agentv1.AgentOperationCompletionReason {
	switch value {
	case core.OperationCompletionCostLimit:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_COST_LIMIT
	case core.OperationCompletionDone:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_DONE
	case core.OperationCompletionError:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_ERROR
	case core.OperationCompletionInterrupted:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_INTERRUPTED
	case core.OperationCompletionLeaseExpired:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_LEASE_EXPIRED
	case core.OperationCompletionMaxSteps:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_MAX_STEPS
	case core.OperationCompletionRepeatLimit:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_TOOL_CALL_REPEAT_LIMIT
	case core.OperationCompletionWaitingAsync:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_WAITING_FOR_ASYNC_TOOL
	case core.OperationCompletionWaitingClient:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_WAITING_FOR_CLIENT
	case core.OperationCompletionWaitingHuman:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_WAITING_FOR_HUMAN
	default:
		return agentv1.AgentOperationCompletionReason_AGENT_OPERATION_COMPLETION_REASON_UNSPECIFIED
	}
}

func stringPtrCopy(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func float64PtrCopy(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func operationToProto(rec *store.AgentOperationRecord) (*agentv1.AgentOperation, error) {
	startedAt, err := toProtoOptionalTimestamp(rec.StartedAt)
	if err != nil {
		return nil, err
	}
	completedAt, err := toProtoOptionalTimestamp(rec.CompletedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	verifiedAt, err := toProtoOptionalTimestamp(rec.VerifyPlanConfirmedAt)
	if err != nil {
		return nil, err
	}
	interruption, err := toProtoValue(rec.Interruption)
	if err != nil {
		return nil, err
	}
	operationError, err := toProtoValue(rec.Error)
	if err != nil {
		return nil, err
	}
	cost, err := toProtoStruct(rec.Cost)
	if err != nil {
		return nil, err
	}
	usage, err := toProtoStruct(rec.Usage)
	if err != nil {
		return nil, err
	}
	costLimit, err := toProtoStruct(rec.CostLimit)
	if err != nil {
		return nil, err
	}
	modelConfig, err := toProtoStruct(rec.ModelRuntimeConfig)
	if err != nil {
		return nil, err
	}
	appContext, err := toProtoStruct(rec.AppContext)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	verifyPlan, err := toProtoValue(rec.VerifyPlan)
	if err != nil {
		return nil, err
	}
	var completionReason *agentv1.AgentOperationCompletionReason
	if rec.CompletionReason != nil {
		mapped := operationCompletionReasonToProto(*rec.CompletionReason)
		completionReason = &mapped
	}
	return &agentv1.AgentOperation{
		Id:                    rec.ID,
		UserId:                rec.UserID,
		WorkspaceId:           stringPtrCopy(rec.WorkspaceID),
		AgentId:               stringPtrCopy(rec.AgentID),
		TopicId:               stringPtrCopy(rec.TopicID),
		ThreadId:              stringPtrCopy(rec.ThreadID),
		TaskId:                stringPtrCopy(rec.TaskID),
		ChatGroupId:           stringPtrCopy(rec.ChatGroupID),
		ParentOperationId:     stringPtrCopy(rec.ParentOperationID),
		Status:                operationStatusToProto(rec.Status),
		CompletionReason:      completionReason,
		StartedAt:             startedAt,
		CompletedAt:           completedAt,
		StepCount:             int32PtrFromInt(rec.StepCount),
		MaxSteps:              int32PtrFromInt(rec.MaxSteps),
		ForceFinish:           rec.ForceFinish,
		Interruption:          interruption,
		Error:                 operationError,
		TotalCost:             float64PtrCopy(rec.TotalCost),
		Currency:              rec.Currency,
		TotalInputTokens:      rec.TotalInputTokens,
		TotalOutputTokens:     rec.TotalOutputTokens,
		TotalTokens:           rec.TotalTokens,
		LlmCalls:              int32PtrFromInt(rec.LLMCalls),
		ToolCalls:             int32PtrFromInt(rec.ToolCalls),
		HumanInterventions:    int32PtrFromInt(rec.HumanInterventions),
		ProcessingTimeMs:      int32PtrFromInt(rec.ProcessingTimeMs),
		HumanWaitingTimeMs:    int32PtrFromInt(rec.HumanWaitingTimeMs),
		Cost:                  cost,
		Usage:                 usage,
		CostLimit:             costLimit,
		Model:                 stringPtrCopy(rec.Model),
		Provider:              stringPtrCopy(rec.Provider),
		ModelRuntimeConfig:    modelConfig,
		Trigger:               stringPtrCopy(rec.Trigger),
		AppContext:            appContext,
		TraceS3Key:            stringPtrCopy(rec.TraceS3Key),
		Metadata:              metadata,
		AccessedAt:            accessedAt,
		CreatedAt:             createdAt,
		UpdatedAt:             updatedAt,
		VerifyStatus:          stringPtrCopy(rec.VerifyStatus),
		VerifyPlan:            verifyPlan,
		VerifyPlanConfirmedAt: verifiedAt,
	}, nil
}

func createOperationInputFromProto(
	msg *agentv1.CreateOperationRequest,
) (store.CreateAgentOperationInput, error) {
	status, err := operationStatusFromProto(msg.GetStatus())
	if err != nil {
		return store.CreateAgentOperationInput{}, err
	}
	startedAt, err := timeFromProtoOptional(msg.StartedAt)
	if err != nil {
		return store.CreateAgentOperationInput{}, err
	}
	confirmedAt, err := timeFromProtoOptional(msg.VerifyPlanConfirmedAt)
	if err != nil {
		return store.CreateAgentOperationInput{}, err
	}
	input := store.CreateAgentOperationInput{
		Status:                status,
		AgentID:               stringPtrCopy(msg.AgentId),
		TopicID:               stringPtrCopy(msg.TopicId),
		ThreadID:              stringPtrCopy(msg.ThreadId),
		TaskID:                stringPtrCopy(msg.TaskId),
		ChatGroupID:           stringPtrCopy(msg.ChatGroupId),
		ParentOperationID:     stringPtrCopy(msg.ParentOperationId),
		Model:                 stringPtrCopy(msg.Model),
		Provider:              stringPtrCopy(msg.Provider),
		ModelRuntimeConfig:    structToMap(msg.ModelRuntimeConfig),
		Trigger:               stringPtrCopy(msg.Trigger),
		AppContext:            structToMap(msg.AppContext),
		Metadata:              structToMap(msg.Metadata),
		StartedAt:             startedAt,
		StepCount:             intPtrFromInt32(msg.StepCount),
		MaxSteps:              intPtrFromInt32(msg.MaxSteps),
		ForceFinish:           msg.ForceFinish,
		Interruption:          mapFromValue(msg.Interruption),
		Error:                 mapFromValue(msg.Error),
		TotalCost:             float64PtrCopy(msg.TotalCost),
		TotalInputTokens:      msg.TotalInputTokens,
		TotalOutputTokens:     msg.TotalOutputTokens,
		TotalTokens:           msg.TotalTokens,
		LLMCalls:              intPtrFromInt32(msg.LlmCalls),
		ToolCalls:             intPtrFromInt32(msg.ToolCalls),
		HumanInterventions:    intPtrFromInt32(msg.HumanInterventions),
		ProcessingTimeMs:      intPtrFromInt32(msg.ProcessingTimeMs),
		HumanWaitingTimeMs:    intPtrFromInt32(msg.HumanWaitingTimeMs),
		Cost:                  structToMap(msg.Cost),
		Usage:                 structToMap(msg.Usage),
		CostLimit:             structToMap(msg.CostLimit),
		TraceS3Key:            stringPtrCopy(msg.TraceS3Key),
		VerifyStatus:          stringPtrCopy(msg.VerifyStatus),
		VerifyPlan:            valueToAny(msg.VerifyPlan),
		VerifyPlanConfirmedAt: confirmedAt,
	}
	if msg.OperationId != nil {
		input.ID = *msg.OperationId
	}
	if msg.Currency != nil {
		input.Currency = *msg.Currency
	}
	return input, nil
}

func mapFromValue(value *structpb.Value) map[string]any {
	if value == nil {
		return nil
	}
	object, _ := value.AsInterface().(map[string]any)
	return object
}

func operationListParamsFromProto(
	msg *agentv1.ListOperationsRequest,
) (store.ListAgentOperationsParams, error) {
	params := store.ListAgentOperationsParams{
		AgentID:           stringPtrCopy(msg.AgentId),
		TopicID:           stringPtrCopy(msg.TopicId),
		ThreadID:          stringPtrCopy(msg.ThreadId),
		TaskID:            stringPtrCopy(msg.TaskId),
		ChatGroupID:       stringPtrCopy(msg.ChatGroupId),
		ParentOperationID: stringPtrCopy(msg.ParentOperationId),
		Trigger:           stringPtrCopy(msg.Trigger),
		Model:             stringPtrCopy(msg.Model),
		Provider:          stringPtrCopy(msg.Provider),
		Limit:             int(msg.GetLimit()),
		Offset:            int(msg.GetOffset()),
	}
	if msg.Status != nil {
		status, err := operationStatusFromProto(*msg.Status)
		if err != nil || status == "" {
			return params, invalidArgument("status must not be unspecified")
		}
		params.Status = &status
	}
	var err error
	if params.CreatedFrom, err = timeFromProtoOptional(msg.CreatedFrom); err != nil {
		return params, err
	}
	if params.CreatedTo, err = timeFromProtoOptional(msg.CreatedTo); err != nil {
		return params, err
	}
	if params.UpdatedFrom, err = timeFromProtoOptional(msg.UpdatedFrom); err != nil {
		return params, err
	}
	if params.UpdatedTo, err = timeFromProtoOptional(msg.UpdatedTo); err != nil {
		return params, err
	}
	if params.StartedFrom, err = timeFromProtoOptional(msg.StartedFrom); err != nil {
		return params, err
	}
	if params.StartedTo, err = timeFromProtoOptional(msg.StartedTo); err != nil {
		return params, err
	}
	if params.CompletedFrom, err = timeFromProtoOptional(msg.CompletedFrom); err != nil {
		return params, err
	}
	if params.CompletedTo, err = timeFromProtoOptional(msg.CompletedTo); err != nil {
		return params, err
	}
	return params, nil
}

func updateOperationStatusInputFromProto(
	msg *agentv1.UpdateOperationStatusRequest,
) (store.UpdateAgentOperationStatusInput, error) {
	status, err := operationStatusFromProto(msg.GetStatus())
	if err != nil {
		return store.UpdateAgentOperationStatusInput{}, err
	}
	if status == "" {
		return store.UpdateAgentOperationStatusInput{}, invalidArgument("status is required")
	}
	input := store.UpdateAgentOperationStatusInput{
		Status:             status,
		StepCount:          intPtrFromInt32(msg.StepCount),
		MaxSteps:           intPtrFromInt32(msg.MaxSteps),
		ForceFinish:        msg.ForceFinish,
		Interruption:       mapFromValue(msg.Interruption),
		Error:              mapFromValue(msg.Error),
		TotalCost:          float64PtrCopy(msg.TotalCost),
		TotalInputTokens:   msg.TotalInputTokens,
		TotalOutputTokens:  msg.TotalOutputTokens,
		TotalTokens:        msg.TotalTokens,
		LLMCalls:           intPtrFromInt32(msg.LlmCalls),
		ToolCalls:          intPtrFromInt32(msg.ToolCalls),
		HumanInterventions: intPtrFromInt32(msg.HumanInterventions),
		ProcessingTimeMs:   intPtrFromInt32(msg.ProcessingTimeMs),
		HumanWaitingTimeMs: intPtrFromInt32(msg.HumanWaitingTimeMs),
		Cost:               structToMap(msg.Cost),
		Usage:              structToMap(msg.Usage),
		CostLimit:          structToMap(msg.CostLimit),
		Model:              stringPtrCopy(msg.Model),
		Provider:           stringPtrCopy(msg.Provider),
		TraceS3Key:         stringPtrCopy(msg.TraceS3Key),
		MetadataPatch:      structToMap(msg.MetadataPatch),
	}
	if msg.ExpectedStatus != nil {
		expected, expectedErr := operationStatusFromProto(*msg.ExpectedStatus)
		if expectedErr != nil || expected == "" {
			return input, invalidArgument("expected_status must not be unspecified")
		}
		input.ExpectedStatus = &expected
	}
	if msg.CompletionReason != nil {
		reason, reasonErr := operationCompletionReasonFromProto(*msg.CompletionReason)
		if reasonErr != nil {
			return input, reasonErr
		}
		if reason == "" {
			return input, invalidArgument("completion_reason must not be unspecified")
		}
		input.CompletionReason = &reason
	}
	if msg.Currency != nil {
		currency := *msg.Currency
		input.Currency = &currency
	}
	if input.StartedAt, err = timeFromProtoOptional(msg.StartedAt); err != nil {
		return input, err
	}
	if input.CompletedAt, err = timeFromProtoOptional(msg.CompletedAt); err != nil {
		return input, err
	}
	return input, nil
}
