package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeTaskPort struct {
	scope          Scope
	lastAction     string
	createInput    TaskCreateInput
	listFilter     TaskListFilter
	identifier     string
	patch          map[string]any
	status         string
	statusError    *string
	commentIdent   string
	commentContent string
	commentID      string
	memberQuery    string
	memberLimit    int

	record       TaskRecord
	listResult   TaskListResult
	comment      TaskComment
	members      []WorkspaceMember
	deleteResult bool
	err          error
	failName     string
	failNameErr  error
}

func (f *fakeTaskPort) recordCall(action string, scope Scope) error {
	f.scope = scope
	f.lastAction = action
	return f.err
}

func (f *fakeTaskPort) CreateTask(ctx context.Context, scope Scope, input TaskCreateInput) (TaskRecord, error) {
	f.createInput = input
	if err := f.recordCall("createTask", scope); err != nil {
		return TaskRecord{}, err
	}
	if f.failName != "" && input.Name == f.failName {
		return TaskRecord{}, f.failNameErr
	}
	return f.record, nil
}

func (f *fakeTaskPort) ListTasks(ctx context.Context, scope Scope, filter TaskListFilter) (TaskListResult, error) {
	f.listFilter = filter
	if err := f.recordCall("listTasks", scope); err != nil {
		return TaskListResult{}, err
	}
	return f.listResult, nil
}

func (f *fakeTaskPort) GetTask(ctx context.Context, scope Scope, identifier string) (TaskRecord, error) {
	f.identifier = identifier
	if err := f.recordCall("viewTask", scope); err != nil {
		return TaskRecord{}, err
	}
	return f.record, nil
}

func (f *fakeTaskPort) UpdateTask(ctx context.Context, scope Scope, identifier string, patch map[string]any) (TaskRecord, error) {
	f.identifier = identifier
	f.patch = patch
	if err := f.recordCall("editTask", scope); err != nil {
		return TaskRecord{}, err
	}
	return f.record, nil
}

func (f *fakeTaskPort) UpdateTaskStatus(ctx context.Context, scope Scope, identifier, status string, errorMessage *string) (TaskRecord, error) {
	f.identifier = identifier
	f.status = status
	f.statusError = errorMessage
	if err := f.recordCall("updateTaskStatus", scope); err != nil {
		return TaskRecord{}, err
	}
	return f.record, nil
}

func (f *fakeTaskPort) DeleteTask(ctx context.Context, scope Scope, identifier string) (bool, error) {
	f.identifier = identifier
	if err := f.recordCall("deleteTask", scope); err != nil {
		return false, err
	}
	return f.deleteResult, nil
}

func (f *fakeTaskPort) AddTaskComment(ctx context.Context, scope Scope, identifier, content string) (TaskComment, error) {
	f.commentIdent = identifier
	f.commentContent = content
	if err := f.recordCall("addTaskComment", scope); err != nil {
		return TaskComment{}, err
	}
	return f.comment, nil
}

func (f *fakeTaskPort) UpdateTaskComment(ctx context.Context, scope Scope, commentID, content string) (TaskComment, error) {
	f.commentID = commentID
	f.commentContent = content
	if err := f.recordCall("updateTaskComment", scope); err != nil {
		return TaskComment{}, err
	}
	return f.comment, nil
}

func (f *fakeTaskPort) DeleteTaskComment(ctx context.Context, scope Scope, commentID string) (bool, error) {
	f.commentID = commentID
	if err := f.recordCall("deleteTaskComment", scope); err != nil {
		return false, err
	}
	return f.deleteResult, nil
}

func (f *fakeTaskPort) ListWorkspaceMembers(ctx context.Context, scope Scope, query string, limit int) ([]WorkspaceMember, error) {
	f.memberQuery = query
	f.memberLimit = limit
	if err := f.recordCall("listWorkspaceMembers", scope); err != nil {
		return nil, err
	}
	return f.members, nil
}

func taskScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		Permissions: []string{PermissionTaskRead, PermissionTaskWrite},
	}
}

func TestTaskToolCreateListView(t *testing.T) {
	port := &fakeTaskPort{
		record: TaskRecord{
			ID: "task_1", Identifier: "T-1", Name: "Ship release", Status: "backlog", Priority: 2,
		},
		listResult: TaskListResult{
			Tasks: []TaskRecord{{ID: "task_1", Identifier: "T-1", Name: "Ship release"}},
			Total: 1,
		},
		members: []WorkspaceMember{{UserID: "u1", Name: "Alice", Email: "alice@example.test"}},
	}
	tool, err := NewTaskTool(port)
	if err != nil {
		t.Fatalf("NewTaskTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	created := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "createTask",
		Arguments: mustArgs(t, map[string]any{
			"name": "Ship release", "instruction": "Do the release", "priority": 2, "sortOrder": 5,
			"parentIdentifier": "T-0", "labels": []string{"Release"}, "assigneeAgentId": "agent-1",
			"assigneeUserId": "user-2", "model": "gpt", "provider": "openai",
		}),
		Scope: taskScope(),
	})
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if port.createInput.Name != "Ship release" || port.createInput.Instruction != "Do the release" ||
		port.createInput.Priority == nil || *port.createInput.Priority != 2 ||
		port.createInput.SortOrder == nil || *port.createInput.SortOrder != 5 ||
		port.createInput.ParentIdentifier != "T-0" || len(port.createInput.Labels) != 1 ||
		port.createInput.AssigneeAgentID != "agent-1" || port.createInput.AssigneeUserID != "user-2" ||
		port.createInput.Model != "gpt" || port.createInput.Provider != "openai" {
		t.Fatalf("create input = %#v", port.createInput)
	}
	createdOut := outputMap(t, created)
	if createdOut["taskId"] != "task_1" || createdOut["identifier"] != "T-1" ||
		createdOut["success"] != true || createdOut["status"] != "backlog" {
		t.Fatalf("create output = %#v", createdOut)
	}

	// Default listTasks scope: current agent, unfinished statuses, top-level only.
	listed := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listTasks",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope: Scope{
			UserID:      "user-1",
			WorkspaceID: "ws-1",
			AgentID:     "agent-1",
			Permissions: []string{PermissionTaskRead},
		},
	})
	if port.listFilter.AssigneeAgentID != "agent-1" || !port.listFilter.TopLevelOnly ||
		len(port.listFilter.Statuses) != len(TaskUnfinishedStatuses) ||
		port.listFilter.Limit != 20 || port.listFilter.Offset != 0 {
		t.Fatalf("default list filter = %#v", port.listFilter)
	}
	if listed.Content != "1 tasks" {
		t.Fatalf("list content = %q", listed.Content)
	}
	listOut := outputMap(t, listed)
	if listOut["count"] != 1 || listOut["total"] != 1 || listOut["success"] != true {
		t.Fatalf("list output = %#v", listOut)
	}

	// Explicit filters do not apply implicit defaults.
	executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listTasks",
		Arguments: mustArgs(t, map[string]any{
			"statuses": []string{"completed"}, "priorities": []any{1},
			"parentIdentifier": "T-1", "limit": 50, "offset": 10, "labels": []string{"Bug"},
		}),
		Scope: taskScope(),
	})
	if port.listFilter.TopLevelOnly || len(port.listFilter.Statuses) != 1 ||
		port.listFilter.Statuses[0] != "completed" || port.listFilter.Limit != 50 ||
		port.listFilter.Offset != 10 || port.listFilter.ParentIdentifier != "T-1" ||
		len(port.listFilter.Priorities) != 1 || port.listFilter.Priorities[0] != 1 ||
		len(port.listFilter.Labels) != 1 {
		t.Fatalf("explicit list filter = %#v", port.listFilter)
	}

	executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listWorkspaceMembers",
		Arguments:  mustArgs(t, map[string]any{"query": "alice", "limit": 10}),
		Scope:      taskScope(),
	})
	if port.memberQuery != "alice" || port.memberLimit != 10 {
		t.Fatalf("member query = %q limit=%d", port.memberQuery, port.memberLimit)
	}
	executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listWorkspaceMembers",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      taskScope(),
	})
	if port.memberLimit != 50 {
		t.Fatalf("default member limit = %d", port.memberLimit)
	}

	viewed := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "viewTask",
		Arguments:  mustArgs(t, map[string]any{"identifier": "T-1"}),
		Scope:      taskScope(),
	})
	if port.identifier != "T-1" || viewed.Content != "Ship release" ||
		outputMap(t, viewed)["taskId"] != "task_1" {
		t.Fatalf("viewTask = %#v identifier=%q", viewed, port.identifier)
	}

	// Identifier falls back to the current task context.
	executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "viewTask",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope: Scope{
			UserID: "user-1", TaskID: "T-9", Permissions: []string{PermissionTaskRead},
		},
	})
	if port.identifier != "T-9" {
		t.Fatalf("task context fallback identifier = %q", port.identifier)
	}
}

func TestTaskToolBatchCommentsEditStatusDelete(t *testing.T) {
	port := &fakeTaskPort{
		record:       TaskRecord{ID: "task_1", Identifier: "T-1", Name: "Updated", Status: "completed"},
		comment:      TaskComment{ID: "cmt_1", TaskID: "task_1", Content: "Looks good", AuthorID: "user-1"},
		deleteResult: true,
		failName:     "Bad task",
		failNameErr:  ErrConflict,
	}
	tool, err := NewTaskTool(port)
	if err != nil {
		t.Fatalf("NewTaskTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	batch := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "createTasks",
		Arguments: mustArgs(t, map[string]any{
			"tasks": []any{
				map[string]any{"name": "Good task", "instruction": "do"},
				map[string]any{"name": "Bad task", "instruction": "fail"},
			},
		}),
		Scope: taskScope(),
	})
	batchOut := outputMap(t, batch)
	if batchOut["succeeded"] != 1 || batchOut["failed"] != 1 {
		t.Fatalf("batch output = %#v", batchOut)
	}
	results := batchOut["results"].([]map[string]any)
	if results[0]["success"] != true || results[0]["taskId"] != "task_1" {
		t.Fatalf("batch result 0 = %#v", results[0])
	}
	if results[1]["success"] != false || results[1]["error"] != "resource conflict" {
		t.Fatalf("batch result 1 = %#v", results[1])
	}

	added := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "addTaskComment",
		Arguments:  mustArgs(t, map[string]any{"identifier": "T-1", "content": "Looks good"}),
		Scope:      taskScope(),
	})
	if port.commentIdent != "T-1" || port.commentContent != "Looks good" ||
		outputMap(t, added)["commentId"] != "cmt_1" ||
		outputMap(t, added)["identifier"] != "T-1" {
		t.Fatalf("addTaskComment = %#v ident=%q content=%q", added, port.commentIdent, port.commentContent)
	}

	// Comment identifier may fall back to current task context.
	executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "addTaskComment",
		Arguments:  mustArgs(t, map[string]any{"content": "Context comment"}),
		Scope: Scope{
			UserID: "user-1", TaskID: "T-7", Permissions: []string{PermissionTaskWrite},
		},
	})
	if port.commentIdent != "T-7" {
		t.Fatalf("comment context identifier = %q", port.commentIdent)
	}

	updated := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "updateTaskComment",
		Arguments:  mustArgs(t, map[string]any{"commentId": "cmt_1", "content": "Revised"}),
		Scope:      taskScope(),
	})
	if port.commentID != "cmt_1" || port.commentContent != "Revised" ||
		outputMap(t, updated)["commentId"] != "cmt_1" {
		t.Fatalf("updateTaskComment = %#v", updated)
	}

	deletedComment := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "deleteTaskComment",
		Arguments:  mustArgs(t, map[string]any{"commentId": "cmt_1"}),
		Scope:      taskScope(),
	})
	if port.commentID != "cmt_1" || outputMap(t, deletedComment)["success"] != true {
		t.Fatalf("deleteTaskComment = %#v", deletedComment)
	}

	edited := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "editTask",
		Arguments: mustArgs(t, map[string]any{
			"identifier": "T-1", "name": "Updated", "priority": 4,
			"assigneeAgentId": nil, "model": "deepseek", "addLabels": []string{"Release"},
		}),
		Scope: taskScope(),
	})
	if port.identifier != "T-1" || port.patch["name"] != "Updated" || port.patch["priority"] != 4 ||
		port.patch["assigneeAgentId"] != nil || port.patch["model"] != "deepseek" {
		t.Fatalf("edit patch = %#v", port.patch)
	}
	if outputMap(t, edited)["taskId"] != "task_1" || outputMap(t, edited)["success"] != true {
		t.Fatalf("editTask = %#v", edited)
	}

	statusResult := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "updateTaskStatus",
		Arguments:  mustArgs(t, map[string]any{"identifier": "T-1", "status": "failed", "error": "boom"}),
		Scope:      taskScope(),
	})
	if port.status != "failed" || port.statusError == nil || *port.statusError != "boom" ||
		outputMap(t, statusResult)["status"] != "completed" {
		t.Fatalf("updateTaskStatus = %#v status=%q", statusResult, port.status)
	}

	deleted := executeOK(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "deleteTask",
		Arguments:  mustArgs(t, map[string]any{"identifier": "T-1"}),
		Scope:      taskScope(),
	})
	if port.identifier != "T-1" || outputMap(t, deleted)["success"] != true {
		t.Fatalf("deleteTask = %#v", deleted)
	}
}

func TestTaskToolErrorsAndPermissions(t *testing.T) {
	port := &fakeTaskPort{}
	tool, err := NewTaskTool(port)
	if err != nil {
		t.Fatalf("NewTaskTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	toolErr := executeErr(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listTasks",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      Scope{Permissions: []string{PermissionTaskRead}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listTasks",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionTaskWrite}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "deleteTask",
		Arguments:  mustArgs(t, map[string]any{"identifier": "T-1"}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionTaskRead}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission = %#v", toolErr)
	}

	invalidCases := []struct {
		name   string
		action string
		args   map[string]any
	}{
		{"create missing name", "createTask", map[string]any{"instruction": "do"}},
		{"create blank name", "createTask", map[string]any{"name": " ", "instruction": "do"}},
		{"create invalid priority", "createTask", map[string]any{"name": "n", "instruction": "do", "priority": 5}},
		{"create non-integer sortOrder", "createTask", map[string]any{"name": "n", "instruction": "do", "sortOrder": 1.5}},
		{"create blank parent", "createTask", map[string]any{"name": "n", "instruction": "do", "parentIdentifier": " "}},
		{"list blank parent", "listTasks", map[string]any{"parentIdentifier": " "}},
		{"list limit high", "listTasks", map[string]any{"limit": 101}},
		{"list limit zero", "listTasks", map[string]any{"limit": 0}},
		{"list negative offset", "listTasks", map[string]any{"offset": -1}},
		{"list invalid status", "listTasks", map[string]any{"statuses": []string{"bogus"}}},
		{"members limit high", "listWorkspaceMembers", map[string]any{"limit": 101}},
		{"view no context", "viewTask", map[string]any{}},
		{"comment missing content", "addTaskComment", map[string]any{"identifier": "T-1", "content": ""}},
		{"update comment missing id", "updateTaskComment", map[string]any{"content": "x"}},
		{"edit no fields", "editTask", map[string]any{"identifier": "T-1"}},
		{"edit blank name", "editTask", map[string]any{"identifier": "T-1", "name": " "}},
		{"edit bad priority", "editTask", map[string]any{"identifier": "T-1", "priority": 9}},
		{"status error on completed", "updateTaskStatus", map[string]any{
			"identifier": "T-1", "status": "completed", "error": "nope",
		}},
		{"status invalid", "updateTaskStatus", map[string]any{"identifier": "T-1", "status": "bogus"}},
		{"delete missing identifier", "deleteTask", map[string]any{"identifier": " "}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			toolErr := executeErr(t, registry, Call{
				Identifier: TaskIdentifier,
				Action:     tc.action,
				Arguments:  mustArgs(t, tc.args),
				Scope:      taskScope(),
			})
			if toolErr.Code != ErrorCodeInvalidArguments {
				t.Fatalf("code = %q (%s)", toolErr.Code, toolErr.Message)
			}
		})
	}

	// delete false -> not_found; port error classification.
	port.deleteResult = false
	toolErr = executeErr(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "deleteTaskComment",
		Arguments:  mustArgs(t, map[string]any{"commentId": "missing"}),
		Scope:      taskScope(),
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("delete false = %#v", toolErr)
	}
	port.err = errors.New("db connection secret reset")
	toolErr = executeErr(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "listTasks",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      taskScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("port internal = %#v", toolErr)
	}
	port.err = ErrConflict
	toolErr = executeErr(t, registry, Call{
		Identifier: TaskIdentifier,
		Action:     "updateTaskComment",
		Arguments:  mustArgs(t, map[string]any{"commentId": "cmt_1", "content": "x"}),
		Scope:      taskScope(),
	})
	if toolErr.Code != ErrorCodeConflict {
		t.Fatalf("port conflict = %#v", toolErr)
	}
}
