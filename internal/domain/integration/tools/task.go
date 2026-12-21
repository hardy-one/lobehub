package tools

import (
	"context"
	"fmt"
	"strings"
)

// TaskPort is the domain port consumed by the task tool. Implementations bind
// workspace/project authorization to the supplied Scope.
type TaskPort interface {
	CreateTask(ctx context.Context, scope Scope, input TaskCreateInput) (TaskRecord, error)
	ListTasks(ctx context.Context, scope Scope, filter TaskListFilter) (TaskListResult, error)
	GetTask(ctx context.Context, scope Scope, identifier string) (TaskRecord, error)
	UpdateTask(ctx context.Context, scope Scope, identifier string, patch map[string]any) (TaskRecord, error)
	UpdateTaskStatus(ctx context.Context, scope Scope, identifier, status string, errorMessage *string) (TaskRecord, error)
	DeleteTask(ctx context.Context, scope Scope, identifier string) (bool, error)
	AddTaskComment(ctx context.Context, scope Scope, identifier, content string) (TaskComment, error)
	UpdateTaskComment(ctx context.Context, scope Scope, commentID, content string) (TaskComment, error)
	DeleteTaskComment(ctx context.Context, scope Scope, commentID string) (bool, error)
	ListWorkspaceMembers(ctx context.Context, scope Scope, query string, limit int) ([]WorkspaceMember, error)
}

// TaskRecord is the task projection returned by the tool.
type TaskRecord struct {
	ID               string   `json:"id"`
	Identifier       string   `json:"identifier,omitempty"`
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	Instruction      string   `json:"instruction,omitempty"`
	Status           string   `json:"status"`
	Priority         int      `json:"priority"`
	AssigneeAgentID  string   `json:"assigneeAgentId,omitempty"`
	AssigneeUserID   string   `json:"assigneeUserId,omitempty"`
	ParentIdentifier string   `json:"parentIdentifier,omitempty"`
	Labels           []string `json:"labels,omitempty"`
	Model            string   `json:"model,omitempty"`
	Provider         string   `json:"provider,omitempty"`
	SortOrder        int      `json:"sortOrder,omitempty"`
	Error            string   `json:"error,omitempty"`
	CreatedAt        string   `json:"createdAt,omitempty"`
	UpdatedAt        string   `json:"updatedAt,omitempty"`
}

// TaskCreateInput is the createTask payload.
type TaskCreateInput struct {
	Name             string
	Instruction      string
	AssigneeAgentID  string
	AssigneeUserID   string
	Labels           []string
	Model            string
	ParentIdentifier string
	Priority         *int
	Provider         string
	SortOrder        *int
}

// TaskListFilter is the normalized listTasks query.
type TaskListFilter struct {
	AssigneeAgentID  string
	Labels           []string
	Limit            int
	Offset           int
	ParentIdentifier string
	TopLevelOnly     bool
	Priorities       []int
	Statuses         []string
}

// TaskListResult is the listTasks projection.
type TaskListResult struct {
	Tasks []TaskRecord `json:"tasks"`
	Total int          `json:"total"`
}

// TaskComment is one task comment.
type TaskComment struct {
	ID        string `json:"id"`
	TaskID    string `json:"taskId,omitempty"`
	Content   string `json:"content"`
	AuthorID  string `json:"authorId,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// WorkspaceMember is one assignable member projection.
type WorkspaceMember struct {
	UserID string `json:"userId"`
	Name   string `json:"name,omitempty"`
	Email  string `json:"email,omitempty"`
	Handle string `json:"handle,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	Role   string `json:"role,omitempty"`
}

// TaskTool implements the in-process Tier 1 lobe-task tool.
type TaskTool struct {
	port TaskPort
}

// NewTaskTool builds the tool over port.
func NewTaskTool(port TaskPort) (*TaskTool, error) {
	if port == nil {
		return nil, fmt.Errorf("task tool requires a TaskPort")
	}
	return &TaskTool{port: port}, nil
}

// Manifest returns the task manifest aligned with packages/builtin-tool-task
// for the implemented CRUD/comment actions.
func (*TaskTool) Manifest() Manifest { return taskManifest() }

// Execute dispatches one task action.
func (t *TaskTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "task service is not configured")
	}
	switch inv.Action {
	case "createTask":
		return t.createTask(ctx, inv)
	case "createTasks":
		return t.createTasks(ctx, inv)
	case "listTasks":
		return t.listTasks(ctx, inv)
	case "listWorkspaceMembers":
		return t.listWorkspaceMembers(ctx, inv)
	case "viewTask":
		return t.viewTask(ctx, inv)
	case "addTaskComment":
		return t.addTaskComment(ctx, inv)
	case "updateTaskComment":
		return t.updateTaskComment(ctx, inv)
	case "deleteTaskComment":
		return t.deleteTaskComment(ctx, inv)
	case "editTask":
		return t.editTask(ctx, inv)
	case "updateTaskStatus":
		return t.updateTaskStatus(ctx, inv)
	case "deleteTask":
		return t.deleteTask(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown task action %q", inv.Action))
	}
}

func taskPriorityArg(action string, args map[string]any, key string) (*int, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return nil, nil
	}
	priority, ok := asInt(value)
	if !ok || priority < 0 || priority > 4 {
		return nil, actionError(action, key, "must be an integer between 0 and 4")
	}
	return &priority, nil
}

func parseTaskCreateInput(action string, args map[string]any) (TaskCreateInput, error) {
	name, err := requiredStringArg(args, "name")
	if err != nil {
		return TaskCreateInput{}, actionError(action, "name", "is required")
	}
	instruction, err := requiredStringArg(args, "instruction")
	if err != nil {
		return TaskCreateInput{}, actionError(action, "instruction", "is required")
	}
	priority, err := taskPriorityArg(action, args, "priority")
	if err != nil {
		return TaskCreateInput{}, err
	}
	sortOrder := optionalIntArg(args, "sortOrder")
	if raw, exists := args["sortOrder"]; exists && raw != nil && sortOrder == nil {
		return TaskCreateInput{}, actionError(action, "sortOrder", "must be an integer")
	}
	parent := optionalStringArg(args, "parentIdentifier")
	if parent != nil && strings.TrimSpace(*parent) == "" {
		return TaskCreateInput{}, actionError(action, "parentIdentifier", "must not be blank")
	}
	input := TaskCreateInput{
		Name:            name,
		Instruction:     instruction,
		AssigneeAgentID: stringArg(args, "assigneeAgentId"),
		AssigneeUserID:  stringArg(args, "assigneeUserId"),
		Labels:          stringSliceArg(args, "labels"),
		Model:           stringArg(args, "model"),
		Priority:        priority,
		Provider:        stringArg(args, "provider"),
		SortOrder:       sortOrder,
	}
	if parent != nil {
		input.ParentIdentifier = *parent
	}
	return input, nil
}

func (t *TaskTool) createTask(ctx context.Context, inv Invocation) (ToolOutput, error) {
	input, err := parseTaskCreateInput("createTask", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	record, err := t.port.CreateTask(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return taskMutationOutput("Task created", record), nil
}

func (t *TaskTool) createTasks(ctx context.Context, inv Invocation) (ToolOutput, error) {
	rawTasks, ok := inv.Arguments["tasks"].([]any)
	if !ok {
		return ToolOutput{}, actionError("createTasks", "tasks", "is required")
	}
	results := make([]map[string]any, 0, len(rawTasks))
	succeeded := 0
	failed := 0
	for _, raw := range rawTasks {
		item, ok := raw.(map[string]any)
		if !ok {
			results = append(results, map[string]any{"success": false, "error": "invalid task item"})
			failed++
			continue
		}
		name := stringArg(item, "name")
		input, err := parseTaskCreateInput("createTasks", item)
		if err != nil {
			results = append(results, map[string]any{
				"name":    name,
				"success": false,
				"error":   err.Error(),
			})
			failed++
			continue
		}
		record, err := t.port.CreateTask(ctx, inv.Scope, input)
		if err != nil {
			results = append(results, map[string]any{
				"name":    name,
				"success": false,
				"error":   ErrorCategory(err).Message,
			})
			failed++
			continue
		}
		succeeded++
		results = append(results, map[string]any{
			"identifier": record.Identifier,
			"name":       name,
			"success":    true,
			"taskId":     record.ID,
		})
	}
	output := map[string]any{
		"failed":    failed,
		"succeeded": succeeded,
		"results":   results,
	}
	return ToolOutput{
		Content: fmt.Sprintf("%d succeeded, %d failed", succeeded, failed),
		Output:  output,
	}, nil
}

func (t *TaskTool) listTasks(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	if parent, ok := args["parentIdentifier"]; ok {
		raw, _ := parent.(string)
		if strings.TrimSpace(raw) == "" {
			return ToolOutput{}, actionError("listTasks", "parentIdentifier",
				"must be a task identifier; omit it to list tasks without a parent filter")
		}
	}
	limit := intArg(args, "limit", 20)
	if limit < 1 || limit > 100 {
		return ToolOutput{}, actionError("listTasks", "limit", "must be between 1 and 100")
	}
	offset := intArg(args, "offset", 0)
	if offset < 0 {
		return ToolOutput{}, actionError("listTasks", "offset", "must not be negative")
	}
	priorities := numberListArg(args, "priorities", -1)
	for _, priority := range priorities {
		if priority < 0 || priority > 4 {
			return ToolOutput{}, actionError("listTasks", "priorities", "must contain values between 0 and 4")
		}
	}
	statuses := stringSliceArg(args, "statuses")
	for _, status := range statuses {
		if !isValidTaskStatus(status) {
			return ToolOutput{}, actionError("listTasks", "statuses", "contains an unsupported status")
		}
	}
	filter := TaskListFilter{
		AssigneeAgentID:  stringArg(args, "assigneeAgentId"),
		Labels:           stringSliceArg(args, "labels"),
		Limit:            limit,
		Offset:           offset,
		ParentIdentifier: stringArg(args, "parentIdentifier"),
		Priorities:       priorities,
		Statuses:         statuses,
	}
	hasExplicitFilter := filter.AssigneeAgentID != "" || filter.ParentIdentifier != "" ||
		len(filter.Labels) > 0 || len(filter.Priorities) > 0 || len(filter.Statuses) > 0
	if !hasExplicitFilter {
		if inv.Scope.AgentID != "" {
			filter.AssigneeAgentID = inv.Scope.AgentID
		}
		filter.TopLevelOnly = true
		filter.Statuses = append([]string(nil), TaskUnfinishedStatuses...)
	}
	result, err := t.port.ListTasks(ctx, inv.Scope, filter)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.Tasks == nil {
		result.Tasks = []TaskRecord{}
	}
	output := map[string]any{
		"count":   len(result.Tasks),
		"success": true,
		"tasks":   result.Tasks,
		"total":   result.Total,
	}
	return ToolOutput{Content: fmt.Sprintf("%d tasks", len(result.Tasks)), Output: output}, nil
}

func (t *TaskTool) listWorkspaceMembers(ctx context.Context, inv Invocation) (ToolOutput, error) {
	limit := intArg(inv.Arguments, "limit", 50)
	if limit < 1 || limit > 100 {
		return ToolOutput{}, actionError("listWorkspaceMembers", "limit", "must be between 1 and 100")
	}
	query := stringArg(inv.Arguments, "query")
	members, err := t.port.ListWorkspaceMembers(ctx, inv.Scope, query, limit)
	if err != nil {
		return ToolOutput{}, err
	}
	if members == nil {
		members = []WorkspaceMember{}
	}
	output := map[string]any{
		"count":   len(members),
		"members": members,
		"query":   query,
		"success": true,
		"total":   len(members),
	}
	return ToolOutput{Content: fmt.Sprintf("%d members", len(members)), Output: output}, nil
}

func (t *TaskTool) resolveTaskIdentifier(args map[string]any, scope Scope, action string, required bool) (string, error) {
	identifier, has := args["identifier"]
	if has && identifier != nil {
		str, ok := identifier.(string)
		if !ok || strings.TrimSpace(str) == "" {
			return "", actionError(action, "identifier", "must not be blank")
		}
		return str, nil
	}
	if scope.TaskID != "" {
		return scope.TaskID, nil
	}
	if required {
		return "", actionError(action, "identifier", "is required when there is no current task context")
	}
	return "", nil
}

func (t *TaskTool) viewTask(ctx context.Context, inv Invocation) (ToolOutput, error) {
	identifier, err := t.resolveTaskIdentifier(inv.Arguments, inv.Scope, "viewTask", true)
	if err != nil {
		return ToolOutput{}, err
	}
	record, err := t.port.GetTask(ctx, inv.Scope, identifier)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: record.Name,
		Output: map[string]any{
			"identifier": record.Identifier,
			"success":    true,
			"task":       record,
			"taskId":     record.ID,
		},
	}, nil
}

func (t *TaskTool) addTaskComment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	identifier, err := t.resolveTaskIdentifier(inv.Arguments, inv.Scope, "addTaskComment", true)
	if err != nil {
		return ToolOutput{}, err
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("addTaskComment", "content", "is required")
	}
	comment, err := t.port.AddTaskComment(ctx, inv.Scope, identifier, content)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: "Comment added",
		Output: map[string]any{
			"comment":    comment,
			"commentId":  comment.ID,
			"identifier": identifier,
			"success":    true,
			"taskId":     comment.TaskID,
		},
	}, nil
}

func (t *TaskTool) updateTaskComment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	commentID, err := requiredStringArg(inv.Arguments, "commentId")
	if err != nil {
		return ToolOutput{}, actionError("updateTaskComment", "commentId", "is required")
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("updateTaskComment", "content", "is required")
	}
	comment, err := t.port.UpdateTaskComment(ctx, inv.Scope, commentID, content)
	if err != nil {
		return ToolOutput{}, err
	}
	if comment.ID == "" {
		comment.ID = commentID
	}
	return ToolOutput{
		Content: "Comment updated",
		Output: map[string]any{
			"comment":   comment,
			"commentId": comment.ID,
			"success":   true,
		},
	}, nil
}

func (t *TaskTool) deleteTaskComment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	commentID, err := requiredStringArg(inv.Arguments, "commentId")
	if err != nil {
		return ToolOutput{}, actionError("deleteTaskComment", "commentId", "is required")
	}
	deleted, err := t.port.DeleteTaskComment(ctx, inv.Scope, commentID)
	if err != nil {
		return ToolOutput{}, err
	}
	if !deleted {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "task comment not found")
	}
	return ToolOutput{
		Content: "Comment deleted",
		Output:  map[string]any{"commentId": commentID, "success": true},
	}, nil
}

var editableTaskFields = []string{
	"name", "description", "instruction", "priority", "assigneeAgentId",
	"assigneeUserId", "parentIdentifier", "model", "provider",
	"addLabels", "removeLabels", "addDependencies", "removeDependencies",
}

func (t *TaskTool) editTask(ctx context.Context, inv Invocation) (ToolOutput, error) {
	identifier, err := t.resolveTaskIdentifier(inv.Arguments, inv.Scope, "editTask", true)
	if err != nil {
		return ToolOutput{}, err
	}
	patch := map[string]any{}
	for _, field := range editableTaskFields {
		if value, exists := inv.Arguments[field]; exists {
			patch[field] = value
		}
	}
	if len(patch) == 0 {
		return ToolOutput{}, actionError("editTask", "", "requires at least one editable field")
	}
	if value, exists := patch["name"]; exists {
		if str, ok := value.(string); !ok || strings.TrimSpace(str) == "" {
			return ToolOutput{}, actionError("editTask", "name", "must not be blank")
		}
	}
	if value, exists := patch["instruction"]; exists {
		if str, ok := value.(string); !ok || strings.TrimSpace(str) == "" {
			return ToolOutput{}, actionError("editTask", "instruction", "must not be blank")
		}
	}
	if value, exists := patch["priority"]; exists {
		priority, ok := asInt(value)
		if !ok || priority < 0 || priority > 4 {
			return ToolOutput{}, actionError("editTask", "priority", "must be an integer between 0 and 4")
		}
		patch["priority"] = priority
	}
	for _, key := range []string{"assigneeAgentId", "assigneeUserId", "parentIdentifier", "model", "provider"} {
		if value, exists := patch[key]; exists && value != nil {
			str, ok := value.(string)
			if !ok || strings.TrimSpace(str) == "" {
				return ToolOutput{}, actionError("editTask", key, "must be a non-blank string or null")
			}
		}
	}
	record, err := t.port.UpdateTask(ctx, inv.Scope, identifier, patch)
	if err != nil {
		return ToolOutput{}, err
	}
	return taskMutationOutput("Task updated", record), nil
}

func (t *TaskTool) updateTaskStatus(ctx context.Context, inv Invocation) (ToolOutput, error) {
	identifier, err := t.resolveTaskIdentifier(inv.Arguments, inv.Scope, "updateTaskStatus", true)
	if err != nil {
		return ToolOutput{}, err
	}
	status, err := requiredStringArg(inv.Arguments, "status")
	if err != nil {
		return ToolOutput{}, actionError("updateTaskStatus", "status", "is required")
	}
	if !isValidTaskStatus(status) {
		return ToolOutput{}, actionError("updateTaskStatus", "status", "is not a supported status")
	}
	errorMessage := optionalStringArg(inv.Arguments, "error")
	if status != "failed" && errorMessage != nil && strings.TrimSpace(*errorMessage) != "" {
		return ToolOutput{}, actionError("updateTaskStatus", "error", "is only valid when status is failed")
	}
	record, err := t.port.UpdateTaskStatus(ctx, inv.Scope, identifier, status, errorMessage)
	if err != nil {
		return ToolOutput{}, err
	}
	return taskMutationOutput("Task status updated", record), nil
}

func (t *TaskTool) deleteTask(ctx context.Context, inv Invocation) (ToolOutput, error) {
	identifier, err := requiredStringArg(inv.Arguments, "identifier")
	if err != nil {
		return ToolOutput{}, actionError("deleteTask", "identifier", "is required")
	}
	deleted, err := t.port.DeleteTask(ctx, inv.Scope, identifier)
	if err != nil {
		return ToolOutput{}, err
	}
	if !deleted {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "task not found")
	}
	return ToolOutput{
		Content: "Task deleted",
		Output:  map[string]any{"identifier": identifier, "success": true},
	}, nil
}

func taskMutationOutput(content string, record TaskRecord) ToolOutput {
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"identifier":       record.Identifier,
			"name":             record.Name,
			"parentIdentifier": record.ParentIdentifier,
			"priority":         record.Priority,
			"status":           record.Status,
			"success":          true,
			"task":             record,
			"taskId":           record.ID,
		},
	}
}

func isValidTaskStatus(status string) bool {
	for _, candidate := range TaskStatuses {
		if candidate == status {
			return true
		}
	}
	return false
}
