package tools

// Task statuses mirror packages/builtin-tool-task/src/constants.ts.
var (
	TaskStatuses = []string{
		"backlog", "running", "scheduled", "paused", "completed", "failed", "canceled",
	}
	TaskUnfinishedStatuses = []string{"backlog", "running", "scheduled", "paused"}
)

func taskManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionTaskRead}
	writePerm := []string{PermissionTaskWrite}
	identifier := map[string]any{
		"type":        "string",
		"description": "Task identifier (e.g. \"T-1\") or id returned by previous results.",
	}
	taskCreateProperties := map[string]any{
		"name":             map[string]any{"type": "string", "description": "A short, descriptive name for the task."},
		"instruction":      map[string]any{"type": "string", "description": "Detailed instruction for what the task should accomplish."},
		"assigneeAgentId":  map[string]any{"type": "string", "description": "Optional agent ID to assign the task to."},
		"assigneeUserId":   map[string]any{"type": "string", "description": "Optional workspace member user ID that owns the outcome."},
		"labels":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional existing task label names to attach."},
		"model":            map[string]any{"type": "string", "description": "Optional model ID this task runs with."},
		"parentIdentifier": map[string]any{"type": "string", "description": "Optional parent task identifier; creates a subtask."},
		"priority":         map[string]any{"type": "number", "description": "Priority level: 0=none, 1=urgent, 2=high, 3=normal, 4=low. Default is 0."},
		"provider":         map[string]any{"type": "string", "description": "Provider ID for model."},
		"sortOrder":        map[string]any{"type": "number", "description": "Sort order within parent task."},
	}
	createRequired := []string{"name", "instruction"}

	taskEditProperties := map[string]any{
		"identifier":         identifier,
		"name":               map[string]any{"type": "string"},
		"description":        map[string]any{"type": "string"},
		"instruction":        map[string]any{"type": "string"},
		"priority":           map[string]any{"type": "number"},
		"assigneeAgentId":    map[string]any{"type": []string{"string", "null"}},
		"assigneeUserId":     map[string]any{"type": []string{"string", "null"}},
		"parentIdentifier":   map[string]any{"type": []string{"string", "null"}},
		"model":              map[string]any{"type": []string{"string", "null"}},
		"provider":           map[string]any{"type": []string{"string", "null"}},
		"addLabels":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"removeLabels":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"addDependencies":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"removeDependencies": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}

	return Manifest{
		Identifier:    TaskIdentifier,
		Name:          "Task",
		Description:   "Create, list, edit, comment on and delete tasks with labels, assignees and dependencies.",
		Avatar:        "📋",
		SystemRole:    "Use the task tool to manage workspace tasks, subtasks, assignees and comments.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "createTask",
				Description:  "Create a new task, optionally as a subtask of another task.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":       "object",
					"properties": taskCreateProperties,
					"required":   createRequired,
				},
			},
			{
				Name:         "createTasks",
				Description:  "Create multiple tasks in a single call. Failures on individual items do not abort the batch.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"tasks": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type":       "object",
								"properties": taskCreateProperties,
								"required":   createRequired,
							},
						},
					},
					"required": []string{"tasks"},
				},
			},
			{
				Name:         "listTasks",
				Description:  "List tasks with optional filters. Without filters returns top-level unfinished tasks.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"assigneeAgentId": map[string]any{"type": "string"},
						"labels":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"limit":           map[string]any{"type": "number", "description": "Max 1-100. Default 20."},
						"offset":          map[string]any{"type": "number", "description": "Pagination offset."},
						"parentIdentifier": map[string]any{
							"type": "string", "minLength": 1,
							"description": "List subtasks of this parent.",
						},
						"priorities": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "number", "enum": []int{0, 1, 2, 3, 4}},
						},
						"statuses": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "string", "enum": TaskStatuses},
						},
					},
				},
			},
			{
				Name:         "listWorkspaceMembers",
				Description:  "List workspace members a task can be assigned to.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"limit": map[string]any{"type": "number", "description": "Maximum number of members (default 50, max 100)."},
						"query": map[string]any{"type": "string", "description": "Case-insensitive filter."},
					},
				},
			},
			{
				Name:         "viewTask",
				Description:  "View details of a specific task. Identifier may be omitted only with a current task context.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"identifier": identifier,
					},
				},
			},
			{
				Name:         "addTaskComment",
				Description:  "Add a comment to a task.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"content":    map[string]any{"type": "string", "description": "Comment content (markdown)."},
						"identifier": identifier,
					},
					"required": []string{"content"},
				},
			},
			{
				Name:         "updateTaskComment",
				Description:  "Update an existing task comment by commentId.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"commentId": map[string]any{"type": "string"},
						"content":   map[string]any{"type": "string"},
					},
					"required": []string{"commentId", "content"},
				},
			},
			{
				Name:         "deleteTaskComment",
				Description:  "Delete an existing task comment by commentId.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"commentId": map[string]any{"type": "string"},
					},
					"required": []string{"commentId"},
				},
			},
			{
				Name:         "editTask",
				Description:  "Edit a task's name, description, instruction, priority, assignees, parent, labels or dependencies.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":       "object",
					"properties": taskEditProperties,
					"required":   []string{"identifier"},
				},
			},
			{
				Name:         "updateTaskStatus",
				Description:  "Update a task's status (e.g. complete, cancel, pause, fail).",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"identifier": identifier,
						"status":     map[string]any{"type": "string", "enum": TaskStatuses},
						"error":      map[string]any{"type": "string", "description": "Failure reason; only valid when status is failed."},
					},
					"required": []string{"status"},
				},
			},
			{
				Name:         "deleteTask",
				Description:  "Delete a task by identifier. The task moves to the recycle bin.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"identifier": identifier,
					},
					"required": []string{"identifier"},
				},
			},
		},
	}
}
