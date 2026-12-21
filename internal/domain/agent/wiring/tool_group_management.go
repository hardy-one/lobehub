package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// GroupDispatchRuntime is the deferred AgentRuntime port for group member
// execution (speak/broadcast/task dispatch). It is intentionally optional: a
// nil runtime fails closed with ErrUnavailable instead of faking a reply.
type GroupDispatchRuntime interface {
	Speak(ctx context.Context, scope tools.Scope, input tools.GroupSpeakInput) (tools.GroupOrchestrationReceipt, error)
	Broadcast(ctx context.Context, scope tools.Scope, input tools.GroupBroadcastInput) (tools.GroupOrchestrationReceipt, error)
	ExecuteAgentTask(ctx context.Context, scope tools.Scope, input tools.GroupExecuteTaskInput) (tools.GroupOrchestrationReceipt, error)
	ExecuteAgentTasks(ctx context.Context, scope tools.Scope, input tools.GroupExecuteTasksInput) (tools.GroupOrchestrationReceipt, error)
}

// GroupManagementAdapter implements tools.GroupManagementPort with PG
// membership guards and a deferred runtime dispatcher.
type GroupManagementAdapter struct {
	db      *sql.DB
	now     func() time.Time
	runtime GroupDispatchRuntime
}

var _ tools.GroupManagementPort = (*GroupManagementAdapter)(nil)

// GroupManagementOption customizes GroupManagementAdapter.
type GroupManagementOption func(*GroupManagementAdapter)

// WithGroupDispatchRuntime injects the AgentRuntime dispatcher.
func WithGroupDispatchRuntime(runtime GroupDispatchRuntime) GroupManagementOption {
	return func(a *GroupManagementAdapter) { a.runtime = runtime }
}

// WithGroupManagementClock overrides the clock.
func WithGroupManagementClock(now func() time.Time) GroupManagementOption {
	return func(a *GroupManagementAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// NewGroupManagementAdapter creates the group-management adapter.
func NewGroupManagementAdapter(
	db *sql.DB,
	opts ...GroupManagementOption,
) *GroupManagementAdapter {
	adapter := &GroupManagementAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *GroupManagementAdapter) groupStoreFor(scope tools.Scope) (*store.ChatGroupStore, error) {
	if a == nil || a.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewChatGroupStore(a.db, store.ChatGroupStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func (a *GroupManagementAdapter) requireMembers(
	ctx context.Context,
	scope tools.Scope,
	agentIDs ...string,
) error {
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return err
	}
	groupID := strings.TrimSpace(scope.GroupID)
	if groupID == "" {
		return tools.ErrFailedPrecondition
	}
	if _, err := groupStore.Get(ctx, groupID); err != nil {
		return mapAgentToolError(err)
	}
	for _, agentID := range agentIDs {
		agentID = strings.TrimSpace(agentID)
		if agentID == "" {
			return tools.ErrInvalidInput
		}
		member, err := groupStore.GetMember(ctx, groupID, agentID)
		if err != nil {
			return mapAgentToolError(err)
		}
		if !member.Enabled {
			return fmt.Errorf("%w: group member is disabled", tools.ErrFailedPrecondition)
		}
	}
	return nil
}

func (a *GroupManagementAdapter) requireRuntime() error {
	if a == nil || a.runtime == nil {
		return fmt.Errorf("%w: AgentRuntime group dispatch is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *GroupManagementAdapter) Speak(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupSpeakInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := a.requireMembers(ctx, scope, input.AgentID); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if err := a.requireRuntime(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	return a.runtime.Speak(ctx, scope, input)
}

func (a *GroupManagementAdapter) Broadcast(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupBroadcastInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := a.requireMembers(ctx, scope, input.AgentIDs...); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if err := a.requireRuntime(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	return a.runtime.Broadcast(ctx, scope, input)
}

func (a *GroupManagementAdapter) ExecuteAgentTask(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupExecuteTaskInput,
) (tools.GroupOrchestrationReceipt, error) {
	if err := a.requireMembers(ctx, scope, input.AgentID); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if err := a.requireRuntime(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	return a.runtime.ExecuteAgentTask(ctx, scope, input)
}

func (a *GroupManagementAdapter) ExecuteAgentTasks(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupExecuteTasksInput,
) (tools.GroupOrchestrationReceipt, error) {
	agentIDs := make([]string, 0, len(input.Tasks))
	for _, task := range input.Tasks {
		agentIDs = append(agentIDs, task.AgentID)
	}
	if err := a.requireMembers(ctx, scope, agentIDs...); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	if err := a.requireRuntime(); err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	return a.runtime.ExecuteAgentTasks(ctx, scope, input)
}

// Vote persists one group vote initiation as a pending signal row after
// validating the group roster and explicit voter membership. Tallying and
// member response collection remain an AgentRuntime concern; the persisted
// signal carries everything a worker needs to run the vote.
func (a *GroupManagementAdapter) Vote(
	ctx context.Context,
	scope tools.Scope,
	input tools.GroupVoteInput,
) (tools.GroupOrchestrationReceipt, error) {
	if a == nil || a.db == nil {
		return tools.GroupOrchestrationReceipt{}, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	if strings.TrimSpace(scope.GroupID) == "" {
		return tools.GroupOrchestrationReceipt{}, tools.ErrFailedPrecondition
	}
	question := strings.TrimSpace(input.Question)
	if question == "" || len(input.Options) == 0 {
		return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
	}
	explicitVoters := make([]string, 0, len(input.VoterAgentIDs))
	for _, agentID := range input.VoterAgentIDs {
		if trimmed := strings.TrimSpace(agentID); trimmed != "" {
			explicitVoters = append(explicitVoters, trimmed)
		}
	}
	groupStore, err := a.groupStoreFor(scope)
	if err != nil {
		return tools.GroupOrchestrationReceipt{}, err
	}
	groupID := strings.TrimSpace(scope.GroupID)
	if _, err := groupStore.Get(ctx, groupID); err != nil {
		return tools.GroupOrchestrationReceipt{}, mapAgentToolError(err)
	}
	if len(explicitVoters) > 0 {
		if err := a.requireMembers(ctx, scope, explicitVoters...); err != nil {
			return tools.GroupOrchestrationReceipt{}, err
		}
	} else {
		members, listErr := groupStore.ListMembers(ctx, groupID)
		if listErr != nil {
			return tools.GroupOrchestrationReceipt{}, mapAgentToolError(listErr)
		}
		for _, member := range members {
			if member.Enabled {
				explicitVoters = append(explicitVoters, member.AgentID)
			}
		}
	}
	if len(explicitVoters) == 0 {
		return tools.GroupOrchestrationReceipt{}, fmt.Errorf("%w: group has no enabled voters", tools.ErrFailedPrecondition)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return tools.GroupOrchestrationReceipt{}, tools.ErrPermissionDenied
	}
	payload, err := json.Marshal(map[string]any{
		"question":         question,
		"options":          input.Options,
		"voterAgentIds":    explicitVoters,
		"requireReasoning": input.RequireReasoning,
	})
	if err != nil {
		return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
	}
	metadata, err := json.Marshal(map[string]any{
		"groupId": groupID,
	})
	if err != nil {
		return tools.GroupOrchestrationReceipt{}, tools.ErrInvalidInput
	}
	workspaceArg := any(nil)
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceArg = ws
	}
	now := a.now()
	scopeKey := "group-management:vote:" + groupID
	var voteID string
	err = a.db.QueryRowContext(ctx, `
		INSERT INTO signals (
			user_id, workspace_id, source, type, external_id, payload, status,
			scope_key, metadata, occurred_at, created_at, updated_at
		) VALUES ($1, $2, 'group-management', 'vote', gen_random_uuid()::text,
			$3::jsonb, 'pending', $4, $5::jsonb, $6, $6, $6)
		RETURNING id::text`,
		userID, workspaceArg, string(payload), scopeKey, string(metadata), now,
	).Scan(&voteID)
	if err != nil {
		return tools.GroupOrchestrationReceipt{}, mapAgentToolError(err)
	}
	return tools.GroupOrchestrationReceipt{
		Status:   "pending",
		VoteID:   voteID,
		AgentIDs: explicitVoters,
	}, nil
}
