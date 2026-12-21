package wiring_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func taskScope(userID, workspaceID, agentID string) tools.Scope {
	return tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AgentID:     agentID,
		Permissions: []string{
			tools.PermissionTaskRead,
			tools.PermissionTaskWrite,
		},
	}
}

func intPtr(value int) *int {
	return &value
}

func containsTaskLabel(labels []string, want string) bool {
	for _, label := range labels {
		if label == want {
			return true
		}
	}
	return false
}

func containsTaskRecord(tasks []tools.TaskRecord, id string) bool {
	for _, task := range tasks {
		if task.ID == id {
			return true
		}
	}
	return false
}

func TestTaskPortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	ws := ptrString(wsOne)
	seedAgent(t, agentOneID, aliceID, ws, "public")
	seedTaskLabel(t, labelGroupTypeID, "Type", aliceID, ws, nil, true)
	seedTaskLabel(t, labelBugID, "Bug", aliceID, ws, ptrString(labelGroupTypeID), false)
	seedTaskLabel(t, labelFrontendID, "Frontend", aliceID, ws, nil, false)

	ctx := context.Background()
	deps, err := toolswiring.NewBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	port := deps.Task
	alice := taskScope(aliceID, wsOne, agentOneID)
	alicePersonal := taskScope(aliceID, "", "")
	bob := taskScope(bobID, wsOne, "")
	carol := taskScope(carolID, wsOne, "")

	parent, err := port.CreateTask(ctx, alice, tools.TaskCreateInput{
		Name:            "Parent Task",
		Instruction:     "Do parent work",
		AssigneeAgentID: agentOneID,
		Priority:        intPtr(2),
		Model:           "gpt-4",
		Provider:        "openai",
	})
	if err != nil || parent.ID == "" || parent.Identifier == "" {
		t.Fatalf("CreateTask(parent) = %#v, %v", parent, err)
	}
	if parent.Priority != 2 || parent.Model != "gpt-4" || parent.Provider != "openai" {
		t.Fatalf("parent fields = %#v", parent)
	}
	child, err := port.CreateTask(ctx, alice, tools.TaskCreateInput{
		Name:             "Child Task",
		Instruction:      "Do child work",
		AssigneeAgentID:  agentOneID,
		ParentIdentifier: parent.Identifier,
		Labels:           []string{"Bug"},
	})
	if err != nil || child.ID == "" || child.ParentIdentifier != parent.Identifier {
		t.Fatalf("CreateTask(child) = %#v, %v", child, err)
	}
	if !containsTaskLabel(child.Labels, "Bug") {
		t.Fatalf("child labels = %#v, want Bug", child.Labels)
	}

	// Default top-level listing and label-group filtering.
	topLevel, err := port.ListTasks(ctx, alice, tools.TaskListFilter{
		AssigneeAgentID: agentOneID,
		Statuses:        tools.TaskUnfinishedStatuses,
		Limit:           20,
		TopLevelOnly:    true,
	})
	if err != nil || !containsTaskRecord(topLevel.Tasks, parent.ID) ||
		containsTaskRecord(topLevel.Tasks, child.ID) {
		t.Fatalf("ListTasks(top-level) = %#v, %v", topLevel, err)
	}
	byGroup, err := port.ListTasks(ctx, alice, tools.TaskListFilter{
		Labels: []string{"Type"},
		Limit:  20,
	})
	if err != nil || len(byGroup.Tasks) != 1 || byGroup.Tasks[0].ID != child.ID {
		t.Fatalf("ListTasks(label group) = %#v, %v", byGroup, err)
	}
	byParent, err := port.ListTasks(ctx, alice, tools.TaskListFilter{
		ParentIdentifier: parent.Identifier,
		Limit:            20,
	})
	if err != nil || len(byParent.Tasks) != 1 || byParent.Tasks[0].ID != child.ID {
		t.Fatalf("ListTasks(parent) = %#v, %v", byParent, err)
	}
	byBob, err := port.GetTask(ctx, bob, child.Identifier)
	if err != nil || byBob.ID != child.ID {
		t.Fatalf("GetTask(bob workspace member) = %#v, %v", byBob, err)
	}

	// Workspace member directory.
	members, err := port.ListWorkspaceMembers(ctx, alice, "", 10)
	if err != nil || len(members) != 3 {
		t.Fatalf("ListWorkspaceMembers = %#v, %v", members, err)
	}
	filteredMembers, err := port.ListWorkspaceMembers(ctx, alice, "bob", 10)
	if err != nil || len(filteredMembers) != 1 || filteredMembers[0].UserID != bobID {
		t.Fatalf("ListWorkspaceMembers(query) = %#v, %v", filteredMembers, err)
	}
	personalMembers, err := port.ListWorkspaceMembers(ctx, alicePersonal, "", 10)
	if err != nil || len(personalMembers) != 1 || personalMembers[0].UserID != aliceID {
		t.Fatalf("ListWorkspaceMembers(personal) = %#v, %v", personalMembers, err)
	}

	// Comments, including author agent and non-author permission denial.
	comment, err := port.AddTaskComment(ctx, alice, child.Identifier, "First comment")
	if err != nil || comment.ID == "" || comment.TaskID != child.ID {
		t.Fatalf("AddTaskComment = %#v, %v", comment, err)
	}
	if comment.AuthorID != agentOneID {
		t.Fatalf("comment author = %q, want %q", comment.AuthorID, agentOneID)
	}
	if _, err := port.UpdateTaskComment(ctx, bob, comment.ID, "bob cannot edit"); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("UpdateTaskComment(non-author) err = %v, want ErrPermissionDenied", err)
	}
	updatedComment, err := port.UpdateTaskComment(ctx, alice, comment.ID, "Updated comment")
	if err != nil || updatedComment.Content != "Updated comment" {
		t.Fatalf("UpdateTaskComment = %#v, %v", updatedComment, err)
	}
	deletedComment, err := port.DeleteTaskComment(ctx, alice, comment.ID)
	if err != nil || !deletedComment {
		t.Fatalf("DeleteTaskComment = %v, %v", deletedComment, err)
	}
	if deleted, err := port.DeleteTaskComment(ctx, alice, comment.ID); err != nil || deleted {
		t.Fatalf("DeleteTaskComment(missing) = %v, %v", deleted, err)
	}

	// Edit task fields, labels, model config, parent and dependency.
	edited, err := port.UpdateTask(ctx, alice, child.Identifier, map[string]any{
		"name":            "Edited Child",
		"description":     "new description",
		"priority":        4,
		"model":           "deepseek-chat",
		"provider":        "deepseek",
		"addLabels":       []string{"Frontend"},
		"removeLabels":    []string{"Bug"},
		"addDependencies": []string{parent.Identifier},
	})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	if edited.Name != "Edited Child" || edited.Description != "new description" ||
		edited.Priority != 4 || edited.Model != "deepseek-chat" || edited.Provider != "deepseek" {
		t.Fatalf("UpdateTask result = %#v", edited)
	}
	if !containsTaskLabel(edited.Labels, "Frontend") || containsTaskLabel(edited.Labels, "Bug") {
		t.Fatalf("UpdateTask labels = %#v", edited.Labels)
	}
	if count := queryCount(t,
		`SELECT count(*) FROM task_dependencies WHERE task_id = $1 AND depends_on_id = $2`,
		child.ID, parent.ID,
	); count != 1 {
		t.Fatalf("task dependencies count = %d, want 1", count)
	}
	if _, err := port.UpdateTask(ctx, alice, child.Identifier, map[string]any{
		"addDependencies": []string{parent.Identifier},
	}); !errors.Is(err, tools.ErrConflict) {
		t.Fatalf("UpdateTask(duplicate dependency) err = %v, want ErrConflict", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeConflict {
		t.Fatalf("duplicate dependency code = %s, want %s", code, tools.ErrorCodeConflict)
	}
	cleared, err := port.UpdateTask(ctx, alice, child.Identifier, map[string]any{
		"parentIdentifier": nil,
		"model":            nil,
		"provider":         nil,
	})
	if err != nil {
		t.Fatalf("UpdateTask(clear parent/model): %v", err)
	}
	if cleared.ParentIdentifier != "" || cleared.Model != "" || cleared.Provider != "" {
		t.Fatalf("cleared task = %#v", cleared)
	}

	status, err := port.UpdateTaskStatus(ctx, alice, child.Identifier, "running", nil)
	if err != nil || status.Status != "running" {
		t.Fatalf("UpdateTaskStatus(running) = %#v, %v", status, err)
	}
	status, err = port.UpdateTaskStatus(ctx, alice, child.Identifier, "completed", nil)
	if err != nil || status.Status != "completed" {
		t.Fatalf("UpdateTaskStatus(completed) = %#v, %v", status, err)
	}

	// Permission, scope, validation and classification.
	if _, err := port.CreateTask(ctx, carol, tools.TaskCreateInput{
		Name: "Viewer Task", Instruction: "nope",
	}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("CreateTask(viewer) err = %v, want ErrPermissionDenied", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodePermissionDenied {
		t.Fatalf("CreateTask(viewer) code = %s", code)
	}
	if _, err := port.GetTask(ctx, alicePersonal, child.Identifier); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("GetTask(personal scope) err = %v, want ErrNotFound", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeNotFound {
		t.Fatalf("GetTask(personal scope) code = %s", code)
	}
	if _, err := port.CreateTask(ctx, alice, tools.TaskCreateInput{
		Name: "Provider only", Instruction: "x", Provider: "openai",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("CreateTask(provider only) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.CreateTask(ctx, alice, tools.TaskCreateInput{
		Name: "Bad label", Instruction: "x", Labels: []string{"Missing"},
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("CreateTask(unknown label) err = %v, want ErrNotFound", err)
	}
	if _, err := port.CreateTask(ctx, alice, tools.TaskCreateInput{
		Name: "Bad parent", Instruction: "x", ParentIdentifier: "T-999",
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("CreateTask(unknown parent) err = %v, want ErrNotFound", err)
	}
	if _, err := port.ListTasks(ctx, alice, tools.TaskListFilter{
		Labels: []string{"Unknown"}, Limit: 20,
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("ListTasks(unknown label) err = %v, want ErrNotFound", err)
	}
	if _, err := port.ListTasks(ctx, alice, tools.TaskListFilter{Limit: 0}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("ListTasks(limit=0) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.ListTasks(ctx, alice, tools.TaskListFilter{
		Priorities: []int{9}, Limit: 20,
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("ListTasks(bad priority) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.UpdateTask(ctx, alice, child.Identifier, map[string]any{
		"provider": "without-model",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("UpdateTask(provider without model) err = %v, want ErrInvalidInput", err)
	}

	deleted, err := port.DeleteTask(ctx, alice, child.Identifier)
	if err != nil || !deleted {
		t.Fatalf("DeleteTask = %v, %v", deleted, err)
	}
	if _, err := port.GetTask(ctx, alice, child.Identifier); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("GetTask(deleted) err = %v, want ErrNotFound", err)
	}
}
