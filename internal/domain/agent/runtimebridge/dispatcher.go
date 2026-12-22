package runtimebridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// Dispatcher implements the runtime-dependent Tier 1 actions callAgent and
// group speak/broadcast/executeAgentTask(s). It verifies agent visibility and
// group membership in PostgreSQL and starts durable operations through the
// injected Invoker. Without an Invoker every action fails closed.
type Dispatcher struct {
	db      *sql.DB
	invoker Invoker
	now     func() time.Time
}

// DispatcherOption customizes a Dispatcher.
type DispatcherOption func(*Dispatcher)

// WithDispatcherClock overrides the clock.
func WithDispatcherClock(now func() time.Time) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		if now != nil {
			dispatcher.now = now
		}
	}
}

// NewDispatcher builds the runtime dispatcher over PostgreSQL and an invoker.
func NewDispatcher(
	db *sql.DB,
	invoker Invoker,
	opts ...DispatcherOption,
) (*Dispatcher, error) {
	if db == nil {
		return nil, errors.New("runtimebridge: database is required")
	}
	if invoker == nil {
		return nil, errors.New("runtimebridge: invoker is required")
	}
	dispatcher := &Dispatcher{db: db, invoker: invoker, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(dispatcher)
		}
	}
	return dispatcher, nil
}

// CallAgent implements agentwiring.AgentCallRuntime for lobe-agent-management.
func (d *Dispatcher) CallAgent(
	ctx context.Context,
	scope tools.Scope,
	input tools.CallAgentInput,
) (tools.CallAgentResult, error) {
	if d == nil || d.db == nil || d.invoker == nil {
		return tools.CallAgentResult{}, fmt.Errorf("%w: agent runtime is not configured", tools.ErrUnavailable)
	}
	userID, agentID, instruction, err := validateCallAgentScope(scope, input)
	if err != nil {
		return tools.CallAgentResult{}, err
	}
	modelName, provider, err := d.resolveAgent(ctx, scope, agentID)
	if err != nil {
		return tools.CallAgentResult{}, err
	}
	operationID := "op_call_" + uuid.NewString()
	topicID := "tpc_call_" + uuid.NewString()
	metadata := map[string]any{
		"source":             "callAgent",
		"callerAgentId":      strings.TrimSpace(scope.AgentID),
		"skipCallSupervisor": input.SkipCallSupervisor,
		"scopeOperationId":   strings.TrimSpace(scope.OperationID),
	}
	if err := d.ensureTopic(ctx, topicScope{
		UserID:      userID,
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
		AgentID:     agentID,
		TopicID:     topicID,
		Title:       "Call " + agentID,
		Metadata:    metadata,
	}); err != nil {
		return tools.CallAgentResult{}, err
	}
	request := InvokeRequest{
		OperationID: operationID,
		UserID:      userID,
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
		AgentID:     agentID,
		TopicID:     topicID,
		Instruction: instruction,
		Model:       modelName,
		Provider:    provider,
		Metadata:    metadata,
	}
	if input.RunInBackground {
		receipt, startErr := d.invoker.Start(ctx, request)
		if startErr != nil {
			return tools.CallAgentResult{}, startErr
		}
		return tools.CallAgentResult{
			AgentID:            agentID,
			Instruction:        instruction,
			Mode:               "background",
			TaskID:             receipt.OperationID,
			SkipCallSupervisor: input.SkipCallSupervisor,
		}, nil
	}
	result, invokeErr := d.invoker.Invoke(ctx, request)
	if invokeErr != nil {
		return tools.CallAgentResult{}, invokeErr
	}
	return tools.CallAgentResult{
		AgentID:            agentID,
		Instruction:        instruction,
		Mode:               "sync",
		TaskID:             result.OperationID,
		SkipCallSupervisor: input.SkipCallSupervisor,
	}, nil
}

// Speak implements GroupDispatchRuntime.
func (d *Dispatcher) Speak(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupSpeakInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := d.requireReady(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if err := d.requireGroupMember(ctx, scope, input.AgentID); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	operationID, err := d.startGroupMember(
		ctx, scope, input.AgentID, input.Instruction, input.SkipCallSupervisor,
	)
	if err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	return tools.GroupOrchestrationReceipt{
		AgentID:  input.AgentID,
		Status:   "started",
		TaskID:   operationID,
		Deferred: true,
	}, nil
}

// Broadcast implements GroupDispatchRuntime.
func (d *Dispatcher) Broadcast(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupBroadcastInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := d.requireReady(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	agentIDs := uniqueNonEmpty(input.AgentIDs)
	if len(agentIDs) == 0 {
		return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
	}
	receipt := tools.GroupOrchestrationReceipt{AgentIDs: agentIDs, Status: "started", Deferred: true}
	for _, agentID := range agentIDs {
		if err := d.requireGroupMember(ctx, scope, agentID); err != nil {
			return tools.GroupOrchestrationReceipt{}, err
		}
	}
	for _, agentID := range agentIDs {
		operationID, err := d.startGroupMember(
			ctx, scope, agentID, input.Instruction, input.SkipCallSupervisor,
		)
		if err != nil {
			return tools.GroupOrchestrationReceipt{}, err
		}
		if receipt.TaskID == "" {
			receipt.TaskID = operationID
		}
	}
	return receipt, nil
}

// ExecuteAgentTask implements GroupDispatchRuntime.
func (d *Dispatcher) ExecuteAgentTask(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupExecuteTaskInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := d.requireReady(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if strings.TrimSpace(input.Title) == "" || strings.TrimSpace(input.Instruction) == "" {
		return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
	}
	if err := d.requireGroupMember(ctx, scope, input.AgentID); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	operationID, err := d.startGroupMemberWithOptions(ctx, groupInvokeOptions{
		Scope:              scope,
		AgentID:            input.AgentID,
		Instruction:        input.Instruction,
		SkipCallSupervisor: input.SkipCallSupervisor,
		Title:              input.Title,
		Timeout:            time.Duration(input.Timeout) * time.Millisecond,
		Metadata:           map[string]any{"source": "groupExecuteAgentTask", "taskTitle": input.Title},
	})
	if err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	return tools.GroupOrchestrationReceipt{
		AgentID:  input.AgentID,
		Status:   "started",
		TaskID:   operationID,
		Deferred: true,
	}, nil
}

// ExecuteAgentTasks implements GroupDispatchRuntime.
func (d *Dispatcher) ExecuteAgentTasks(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupExecuteTasksInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := d.requireReady(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if len(input.Tasks) == 0 {
		return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
	}
	for _, task := range input.Tasks {
		if strings.TrimSpace(task.Title) == "" || strings.TrimSpace(task.Instruction) == "" {
			return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
		}
		if err := d.requireGroupMember(ctx, scope, task.AgentID); err != nil {
			return tools.GroupOrchestrationReceipt{}, err
		}
	}
	receipt := tools.GroupOrchestrationReceipt{Status: "started", Deferred: true}
	for _, task := range input.Tasks {
		operationID, err := d.startGroupMemberWithOptions(ctx, groupInvokeOptions{
			Scope:              scope,
			AgentID:            task.AgentID,
			Instruction:        task.Instruction,
			SkipCallSupervisor: input.SkipCallSupervisor || task.SkipCallSupervisor,
			Title:              task.Title,
			Timeout:            time.Duration(task.Timeout) * time.Millisecond,
			Metadata: map[string]any{
				"source":    "groupExecuteAgentTasks",
				"taskTitle": task.Title,
			},
		})
		if err != nil {
			return tools.GroupOrchestrationReceipt{}, err
		}
		receipt.AgentIDs = append(receipt.AgentIDs, task.AgentID)
		if receipt.TaskID == "" {
			receipt.TaskID = operationID
		}
	}
	return receipt, nil
}

type groupInvokeOptions struct {
	Scope              tools.Scope
	AgentID            string
	Instruction        string
	SkipCallSupervisor bool
	Title              string
	Timeout            time.Duration
	Metadata           map[string]any
}

func (d *Dispatcher) startGroupMember(
	ctx context.Context,
	scope tools.Scope,
	agentID, instruction string,
	skipSupervisor bool,
) (string, error) {
	return d.startGroupMemberWithOptions(ctx, groupInvokeOptions{
		Scope:              scope,
		AgentID:            agentID,
		Instruction:        instruction,
		SkipCallSupervisor: skipSupervisor,
		Title:              "Group dispatch " + agentID,
		Metadata:           map[string]any{"source": "groupDispatch"},
	})
}

func (d *Dispatcher) startGroupMemberWithOptions(
	ctx context.Context,
	opts groupInvokeOptions,
) (string, error) {
	groupID := strings.TrimSpace(opts.Scope.GroupID)
	modelName, provider, err := d.resolveGroupMember(ctx, opts.Scope, opts.AgentID)
	if err != nil {
		return "", err
	}
	operationID := "op_group_" + uuid.NewString()
	topicID := "tpc_group_" + uuid.NewString()
	metadata := map[string]any{
		"source":             "groupDispatch",
		"groupId":            groupID,
		"skipCallSupervisor": opts.SkipCallSupervisor,
	}
	for key, value := range opts.Metadata {
		metadata[key] = value
	}
	if err := d.ensureTopic(ctx, topicScope{
		UserID:      strings.TrimSpace(opts.Scope.UserID),
		WorkspaceID: strings.TrimSpace(opts.Scope.WorkspaceID),
		AgentID:     opts.AgentID,
		GroupID:     groupID,
		TopicID:     topicID,
		Title:       firstNonEmptyString(opts.Title, "Group dispatch"),
		Metadata:    metadata,
	}); err != nil {
		return "", err
	}
	receipt, err := d.invoker.Start(ctx, InvokeRequest{
		OperationID: operationID,
		UserID:      strings.TrimSpace(opts.Scope.UserID),
		WorkspaceID: strings.TrimSpace(opts.Scope.WorkspaceID),
		AgentID:     opts.AgentID,
		TopicID:     topicID,
		Instruction: strings.TrimSpace(opts.Instruction),
		Model:       modelName,
		Provider:    provider,
		Timeout:     opts.Timeout,
		Metadata:    metadata,
	})
	if err != nil {
		return "", err
	}
	return receipt.OperationID, nil
}

func (d *Dispatcher) requireReady() error {
	if d == nil || d.db == nil || d.invoker == nil {
		return fmt.Errorf("%w: agent runtime is not configured", tools.ErrUnavailable)
	}
	return nil
}

type topicScope struct {
	UserID      string
	WorkspaceID string
	AgentID     string
	GroupID     string
	TopicID     string
	Title       string
	Metadata    map[string]any
}

func (d *Dispatcher) ensureTopic(ctx context.Context, scope topicScope) error {
	if scope.UserID == "" || scope.TopicID == "" {
		return tools.ErrInvalidInput
	}
	metadata, err := json.Marshal(scope.Metadata)
	if err != nil {
		return err
	}
	now := d.now().UTC()
	_, err = d.db.ExecContext(ctx, `
		INSERT INTO topics (
			id, user_id, workspace_id, agent_id, group_id, title, visibility,
			created_at, updated_at, accessed_at, metadata
		) VALUES (
			$1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, ''),
			'private', $7, $7, $7, $8::jsonb
		)
		ON CONFLICT (id) DO NOTHING`,
		scope.TopicID, scope.UserID, scope.WorkspaceID, scope.AgentID, scope.GroupID,
		scope.Title, now, string(metadata),
	)
	return err
}

func (d *Dispatcher) resolveAgent(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) (string, string, error) {
	userID := strings.TrimSpace(scope.UserID)
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	var modelName, provider sql.NullString
	err := d.db.QueryRowContext(ctx, `
		SELECT model, provider FROM agents
		WHERE id = $1 AND is_deleted IS NOT TRUE
		  AND (
		    ($2 = '' AND user_id = $3 AND workspace_id IS NULL)
		    OR ($2 <> '' AND workspace_id = $2
		        AND (visibility IS NULL OR visibility = 'public'
		             OR (visibility IN ('private', 'owner') AND user_id = $3)))
		  )`, agentID, workspaceID, userID,
	).Scan(&modelName, &provider)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", tools.ErrPermissionDenied
	}
	if err != nil {
		return "", "", err
	}
	return modelName.String, provider.String, nil
}

func (d *Dispatcher) groupStoreFor(scope tools.Scope) (*store.ChatGroupStore, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if trimmed := strings.TrimSpace(scope.WorkspaceID); trimmed != "" {
		workspaceID = &trimmed
	}
	return store.NewChatGroupStore(d.db, store.ChatGroupStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       d.now,
	}), nil
}

func (d *Dispatcher) requireGroupMember(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) error {
	groupID := strings.TrimSpace(scope.GroupID)
	if groupID == "" {
		return tools.ErrFailedPrecondition
	}
	if strings.TrimSpace(agentID) == "" {
		return tools.ErrInvalidInput
	}
	groupStore, err := d.groupStoreFor(scope)
	if err != nil {
		return err
	}
	if _, err := groupStore.Get(ctx, groupID); err != nil {
		return mapGroupError(err)
	}
	member, err := groupStore.GetMember(ctx, groupID, agentID)
	if err != nil {
		return mapGroupError(err)
	}
	if !member.Enabled {
		return fmt.Errorf("%w: group member is disabled", tools.ErrFailedPrecondition)
	}
	return nil
}

func (d *Dispatcher) resolveGroupMember(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) (string, string, error) {
	if err := d.requireGroupMember(ctx, scope, agentID); err != nil {
		return "", "", err
	}
	modelName, provider, err := d.resolveAgent(ctx, scope, agentID)
	if err != nil {
		return "", "", err
	}
	return modelName, provider, nil
}

func mapGroupError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return tools.ErrNotFound
	case errors.Is(err, store.ErrNotMember):
		return tools.ErrPermissionDenied
	default:
		return err
	}
}

func validateCallAgentScope(
	scope tools.Scope,
	input tools.CallAgentInput,
) (string, string, string, error) {
	userID := strings.TrimSpace(scope.UserID)
	agentID := strings.TrimSpace(input.AgentID)
	instruction := strings.TrimSpace(input.Instruction)
	if userID == "" {
		return "", "", "", tools.ErrPermissionDenied
	}
	if agentID == "" || instruction == "" {
		return "", "", "", tools.ErrInvalidInput
	}
	return userID, agentID, instruction, nil
}

func uniqueNonEmpty(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
