package tools

import (
	"context"
	"fmt"
	"strings"
)

// GroupManagementPort is the domain port consumed by the group-management
// tool. Implementations own AgentRuntime/member dispatch and barriers.
type GroupManagementPort interface {
	Speak(ctx context.Context, scope Scope, input GroupSpeakInput) (GroupOrchestrationReceipt, error)
	Broadcast(ctx context.Context, scope Scope, input GroupBroadcastInput) (GroupOrchestrationReceipt, error)
	ExecuteAgentTask(ctx context.Context, scope Scope, input GroupExecuteTaskInput) (GroupOrchestrationReceipt, error)
	ExecuteAgentTasks(ctx context.Context, scope Scope, input GroupExecuteTasksInput) (GroupOrchestrationReceipt, error)
}

// GroupSpeakInput is the speak payload.
type GroupSpeakInput struct {
	AgentID            string `json:"agentId"`
	Instruction        string `json:"instruction,omitempty"`
	SkipCallSupervisor bool   `json:"skipCallSupervisor,omitempty"`
}

// GroupBroadcastInput is the broadcast payload.
type GroupBroadcastInput struct {
	AgentIDs           []string `json:"agentIds"`
	Instruction        string   `json:"instruction,omitempty"`
	SkipCallSupervisor bool     `json:"skipCallSupervisor,omitempty"`
}

// GroupExecuteTaskInput is one isolated member task.
type GroupExecuteTaskInput struct {
	AgentID            string `json:"agentId"`
	Title              string `json:"title"`
	Instruction        string `json:"instruction"`
	Timeout            int    `json:"timeout,omitempty"`
	SkipCallSupervisor bool   `json:"skipCallSupervisor,omitempty"`
}

// GroupExecuteTasksInput is a parallel batch of isolated member tasks.
type GroupExecuteTasksInput struct {
	Tasks              []GroupExecuteTaskInput `json:"tasks"`
	SkipCallSupervisor bool                    `json:"skipCallSupervisor,omitempty"`
}

// GroupOrchestrationReceipt is returned when member dispatch starts.
type GroupOrchestrationReceipt struct {
	AgentID  string   `json:"agentId,omitempty"`
	AgentIDs []string `json:"agentIds,omitempty"`
	Deferred bool     `json:"deferred,omitempty"`
	Status   string   `json:"status"`
	TaskID   string   `json:"taskId,omitempty"`
}

// GroupManagementTool implements lobe-group-management.
type GroupManagementTool struct {
	port GroupManagementPort
}

// NewGroupManagementTool constructs the tool over port.
func NewGroupManagementTool(port GroupManagementPort) (*GroupManagementTool, error) {
	if port == nil {
		return nil, fmt.Errorf("group management tool requires a GroupManagementPort")
	}
	return &GroupManagementTool{port: port}, nil
}

// Manifest returns the lobe-group-management manifest.
func (*GroupManagementTool) Manifest() Manifest {
	executePolicy := InterventionPolicy{
		Mode:   InterventionRequired,
		Type:   "task_execution",
		Reason: "Starting background agent tasks consumes resources and changes the group conversation.",
	}
	return Manifest{
		Identifier:    GroupManagementIdentifier,
		Name:          "Group Management",
		Description:   "Orchestrate multi-agent group conversations, including speak, broadcast and task execution.",
		Avatar:        "👥",
		SystemRole:    "Use the group management tool to coordinate agents in this group conversation.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("speak", "Let a specific agent speak in the conversation.", []string{PermissionGroupManagementOrch}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentId":            map[string]any{"type": "string"},
					"instruction":        map[string]any{"type": "string"},
					"skipCallSupervisor": map[string]any{"default": false, "type": "boolean"},
				}, "agentId")),
			batchAction("broadcast", "Let multiple agents respond simultaneously.", []string{PermissionGroupManagementOrch}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"agentIds":           batchArray(map[string]any{"type": "string"}, 0, 0),
					"instruction":        map[string]any{"type": "string"},
					"skipCallSupervisor": map[string]any{"default": false, "type": "boolean"},
				}, "agentIds")),
			batchAction("executeAgentTask", "Assign an asynchronous task to an agent.", []string{PermissionGroupManagementExec}, executePolicy,
				batchObject(map[string]any{
					"agentId":            map[string]any{"type": "string"},
					"title":              map[string]any{"type": "string"},
					"instruction":        map[string]any{"type": "string"},
					"timeout":            map[string]any{"default": 1_800_000, "minimum": 0, "type": "number"},
					"skipCallSupervisor": map[string]any{"default": false, "type": "boolean"},
				}, "agentId", "title", "instruction")),
			batchAction("executeAgentTasks", "Assign parallel tasks to multiple agents.", []string{PermissionGroupManagementExec}, executePolicy,
				batchObject(map[string]any{
					"tasks": batchArray(batchObject(map[string]any{
						"agentId":     map[string]any{"type": "string"},
						"title":       map[string]any{"type": "string"},
						"instruction": map[string]any{"type": "string"},
						"timeout":     map[string]any{"minimum": 0, "type": "number"},
					}, "agentId", "title", "instruction"), 0, 0),
					"skipCallSupervisor": map[string]any{"default": false, "type": "boolean"},
				}, "tasks")),
			batchAction("vote", "Initiate a vote among agents (not implemented; use broadcast instead).", []string{PermissionGroupManagementOrch}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"question": map[string]any{"type": "string"},
					"options": batchArray(batchObject(map[string]any{
						"description": map[string]any{"type": "string"},
						"id":          map[string]any{"type": "string"},
						"label":       map[string]any{"type": "string"},
					}, "id", "label"), 0, 0),
					"voterAgentIds":    batchArray(map[string]any{"type": "string"}, 0, 0),
					"requireReasoning": map[string]any{"default": true, "type": "boolean"},
				}, "question", "options")),
		},
	}
}

// Execute dispatches a group-management action.
func (t *GroupManagementTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "group management service is not configured")
	}
	if strings.TrimSpace(inv.Scope.GroupID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "group orchestration requires an active group conversation")
	}
	switch inv.Action {
	case "speak":
		agentID, err := batchRequireString(inv.Action, inv.Arguments, "agentId")
		if err != nil {
			return ToolOutput{}, err
		}
		receipt, err := t.port.Speak(ctx, inv.Scope, GroupSpeakInput{
			AgentID:            agentID,
			Instruction:        stringArg(inv.Arguments, "instruction"),
			SkipCallSupervisor: boolArg(inv.Arguments, "skipCallSupervisor"),
		})
		if err != nil {
			return ToolOutput{}, err
		}
		return groupReceiptOutput("speak", receipt, fmt.Sprintf("Agent %s will speak.", agentID)), nil
	case "broadcast":
		agentIDs := cleanNonEmptyStrings(stringSliceArg(inv.Arguments, "agentIds"))
		if len(agentIDs) == 0 {
			return ToolOutput{}, actionError(inv.Action, "agentIds", "requires at least one agent id")
		}
		receipt, err := t.port.Broadcast(ctx, inv.Scope, GroupBroadcastInput{
			AgentIDs:           agentIDs,
			Instruction:        stringArg(inv.Arguments, "instruction"),
			SkipCallSupervisor: boolArg(inv.Arguments, "skipCallSupervisor"),
		})
		if err != nil {
			return ToolOutput{}, err
		}
		return groupReceiptOutput("broadcast", receipt, fmt.Sprintf("Asked %d agent(s) to respond.", len(agentIDs))), nil
	case "executeAgentTask":
		task, err := parseGroupTask(inv.Action, inv.Arguments, 1_800_000)
		if err != nil {
			return ToolOutput{}, err
		}
		receipt, err := t.port.ExecuteAgentTask(ctx, inv.Scope, GroupExecuteTaskInput{
			AgentID:            task.AgentID,
			Title:              task.Title,
			Instruction:        task.Instruction,
			Timeout:            task.Timeout,
			SkipCallSupervisor: boolArg(inv.Arguments, "skipCallSupervisor"),
		})
		if err != nil {
			return ToolOutput{}, err
		}
		return groupReceiptOutput("executeAgentTask", receipt, fmt.Sprintf("Task %q started for agent %s.", task.Title, task.AgentID)), nil
	case "executeAgentTasks":
		rawTasks, ok := inv.Arguments["tasks"].([]any)
		if !ok || len(rawTasks) == 0 {
			return ToolOutput{}, actionError(inv.Action, "tasks", "requires at least one task")
		}
		tasks := make([]GroupExecuteTaskInput, 0, len(rawTasks))
		for index, raw := range rawTasks {
			item, ok := raw.(map[string]any)
			if !ok {
				return ToolOutput{}, actionError(inv.Action, fmt.Sprintf("tasks[%d]", index), "must be an object")
			}
			task, err := parseGroupTask(inv.Action, item, 1_800_000)
			if err != nil {
				return ToolOutput{}, err
			}
			tasks = append(tasks, GroupExecuteTaskInput{
				AgentID:     task.AgentID,
				Title:       task.Title,
				Instruction: task.Instruction,
				Timeout:     task.Timeout,
			})
		}
		receipt, err := t.port.ExecuteAgentTasks(ctx, inv.Scope, GroupExecuteTasksInput{
			Tasks:              tasks,
			SkipCallSupervisor: boolArg(inv.Arguments, "skipCallSupervisor"),
		})
		if err != nil {
			return ToolOutput{}, err
		}
		return groupReceiptOutput("executeAgentTasks", receipt, fmt.Sprintf("Started %d parallel task(s).", len(tasks))), nil
	case "vote":
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition,
			"voting is not yet implemented; use broadcast to collect opinions instead")
	default:
		return ToolOutput{}, batchUnknownAction("group-management", inv.Action)
	}
}

func parseGroupTask(action string, args map[string]any, defaultTimeout int) (GroupExecuteTaskInput, error) {
	agentID, err := batchRequireString(action, args, "agentId")
	if err != nil {
		return GroupExecuteTaskInput{}, err
	}
	title, err := batchRequireString(action, args, "title")
	if err != nil {
		return GroupExecuteTaskInput{}, err
	}
	instruction, err := batchRequireString(action, args, "instruction")
	if err != nil {
		return GroupExecuteTaskInput{}, err
	}
	timeout := defaultTimeout
	if value := optionalIntArg(args, "timeout"); value != nil {
		if *value < 0 {
			return GroupExecuteTaskInput{}, actionError(action, "timeout", "must be non-negative")
		}
		if *value > 0 {
			timeout = *value
		}
	}
	return GroupExecuteTaskInput{AgentID: agentID, Title: title, Instruction: instruction, Timeout: timeout}, nil
}

func groupReceiptOutput(action string, receipt GroupOrchestrationReceipt, content string) ToolOutput {
	status := receipt.Status
	if status == "" {
		status = "pending"
	}
	state := map[string]any{"type": action, "status": status, "deferred": receipt.Deferred}
	if receipt.AgentID != "" {
		state["agentId"] = receipt.AgentID
	}
	if len(receipt.AgentIDs) > 0 {
		state["agentIds"] = receipt.AgentIDs
	}
	if receipt.TaskID != "" {
		state["taskId"] = receipt.TaskID
	}
	return batchPortOutput(state, content)
}

func cleanNonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}
