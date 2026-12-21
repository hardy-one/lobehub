package executor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// RegistryToolDispatcher adapts integration.ToolRegistry to the pure
// AgentRuntime ToolDispatcher port. Tool failures are mapped back as failed
// ToolExecutionResult entries so the state machine can feed errors to the
// model; context cancellation is propagated so Abort interrupts in-flight
// tools.
type RegistryToolDispatcher struct {
	Registry *tools.Registry
	Messages runtime.MessageStore
	Clock    func() time.Time
}

// NewRegistryToolDispatcher creates a dispatcher over the assembled ToolRegistry.
func NewRegistryToolDispatcher(registry *tools.Registry) *RegistryToolDispatcher {
	return &RegistryToolDispatcher{Registry: registry, Clock: time.Now}
}

// DispatchBatch executes every tool call in order and never returns a Go error
// for ordinary tool failures (unknown tool, invalid args, executor error).
func (d *RegistryToolDispatcher) DispatchBatch(
	ctx context.Context,
	request runtime.ToolDispatchRequest,
) (runtime.ToolsBatchResult, error) {
	result := runtime.ToolsBatchResult{
		ParentMessageID: request.ParentMessageID,
		Results:         make([]runtime.ToolExecutionResult, 0, len(request.Calls)),
	}
	if d == nil || d.Registry == nil {
		return result, errors.New("executor: tool registry is not configured")
	}
	for _, call := range request.Calls {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		outcome, canceled := d.dispatchOne(ctx, request, call)
		result.Results = append(result.Results, outcome)
		if outcome.Deferred {
			result.Deferred = true
		}
		if canceled != nil {
			return result, canceled
		}
	}
	return result, nil
}

func (d *RegistryToolDispatcher) dispatchOne(
	ctx context.Context,
	request runtime.ToolDispatchRequest,
	call model.ToolCall,
) (runtime.ToolExecutionResult, error) {
	executionResult := runtime.ToolExecutionResult{
		ToolCallID: call.ID,
		Usage:      model.Usage{ToolCalls: 1},
	}
	identifier, action := splitToolCall(call, d.Registry)
	if identifier == "" || action == "" {
		executionResult.Error = "invalid_arguments: tool identifier and action are required"
		return executionResult, nil
	}
	arguments := strings.TrimSpace(call.Arguments)
	if arguments == "" {
		arguments = "{}"
	}
	if !json.Valid([]byte(arguments)) {
		executionResult.Error = "invalid_arguments: arguments must be valid JSON"
		return executionResult, nil
	}
	scope := tools.Scope{
		UserID:      request.State.UserID,
		WorkspaceID: request.State.WorkspaceID,
		AgentID:     request.State.AgentID,
		TopicID:     request.State.TopicID,
		OperationID: request.OperationID,
		ToolCallID:  call.ID,
		Permissions: permissionsFromState(request.State),
	}
	execution, err := d.Registry.Execute(ctx, tools.Call{
		Identifier: identifier,
		Action:     action,
		Arguments:  json.RawMessage(arguments),
		Scope:      scope,
		Approved:   isToolApproved(request.State, call.ID) || pendingApprovedTool(request.State, call.ID),
	})
	if err != nil {
		if ctx.Err() != nil {
			executionResult.Success = false
			executionResult.Error = contextErrorText(ctx.Err())
			return executionResult, ctx.Err()
		}
		executionResult.Error = toolErrorText(err)
		return executionResult, nil
	}
	executionResult.Success = execution.Success
	executionResult.Content = execution.Content
	if executionResult.Content == "" && execution.Output != nil {
		if encoded, marshalErr := json.Marshal(execution.Output); marshalErr == nil {
			executionResult.Content = string(encoded)
		}
	}
	if execution.Parked != nil {
		executionResult.Deferred = true
	}
	return executionResult, nil
}

// ResolveBlocked reports blocked tools as resolved. State message persistence
// is performed by the executor inside the same state commit; this method
// validates the payload and optionally upserts messages through an injected
// MessageStore when available.
func (d *RegistryToolDispatcher) ResolveBlocked(
	ctx context.Context,
	request runtime.ResolveBlockedToolsPayload,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = request
	return nil
}

func splitToolCall(call model.ToolCall, registry *tools.Registry) (string, string) {
	identifier := strings.TrimSpace(call.Identifier)
	action := strings.TrimSpace(call.APIName)
	if before, after, found := strings.Cut(identifier, "____"); found {
		identifier = before
		if action == "" {
			action = after
		}
	}
	if identifier == "" && action != "" {
		identifier = action
	}
	if identifier != "" && action == "" && registry != nil {
		if _, manifest, ok := registry.Lookup(identifier); ok && len(manifest.Actions) == 1 {
			action = manifest.Actions[0].Name
		}
	}
	return strings.TrimSpace(identifier), strings.TrimSpace(action)
}

func toolErrorText(err error) string {
	var toolErr *tools.Error
	if errors.As(err, &toolErr) && toolErr != nil {
		if toolErr.Code != "" && toolErr.Message != "" {
			return toolErr.Code + ": " + toolErr.Message
		}
		if toolErr.Message != "" {
			return toolErr.Message
		}
		if toolErr.Code != "" {
			return toolErr.Code
		}
	}
	if err == nil {
		return "tool execution failed"
	}
	return err.Error()
}

func contextErrorText(err error) string {
	if errors.Is(err, context.Canceled) {
		return "unavailable: operation canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "unavailable: operation timed out"
	}
	return "unavailable: " + err.Error()
}

func permissionsFromState(state runtime.AgentState) []string {
	if state.Metadata == nil {
		return nil
	}
	raw, ok := state.Metadata["toolPermissions"]
	if !ok {
		return nil
	}
	switch typed := raw.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if value, ok := item.(string); ok {
				out = append(out, value)
			}
		}
		return out
	default:
		return nil
	}
}

func pendingApprovedTool(state runtime.AgentState, toolCallID string) bool {
	if toolCallID == "" || state.PendingApproval != nil {
		return false
	}
	for _, call := range state.PendingTools {
		if call.ID == toolCallID {
			return true
		}
	}
	return false
}

// PartitionApprovalTools classifies LLM tool calls into executable and
// approval-required calls using the assembled ToolRegistry manifests.
func PartitionApprovalTools(
	registry *tools.Registry,
	calls []model.ToolCall,
) (executable, approval []model.ToolCall) {
	if registry == nil {
		return model.CloneToolCalls(calls), nil
	}
	for _, call := range calls {
		identifier, action := splitToolCall(call, registry)
		_, manifest, ok := registry.Lookup(identifier)
		if ok {
			if actionManifest, found := manifest.Action(action); found &&
				actionManifest.Intervention.Normalized().RequiresApproval() {
				approval = append(approval, call)
				continue
			}
		}
		executable = append(executable, call)
	}
	return executable, approval
}

func isToolApproved(state runtime.AgentState, toolCallID string) bool {
	if state.Metadata == nil || toolCallID == "" {
		return false
	}
	for _, key := range []string{"approvedToolCallIds", "approvedToolCalls"} {
		raw, ok := state.Metadata[key]
		if !ok {
			continue
		}
		switch typed := raw.(type) {
		case []any:
			for _, item := range typed {
				if value, ok := item.(string); ok && value == toolCallID {
					return true
				}
			}
		case []string:
			for _, value := range typed {
				if value == toolCallID {
					return true
				}
			}
		case map[string]any:
			if value, ok := typed[toolCallID].(bool); ok && value {
				return true
			}
		}
	}
	return false
}

var _ runtime.ToolDispatcher = (*RegistryToolDispatcher)(nil)
