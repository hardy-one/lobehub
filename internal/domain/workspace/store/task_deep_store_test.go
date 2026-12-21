package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func seedTaskAgent(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO agents (id, user_id, workspace_id, visibility, title)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5)`,
		id, userID, workspaceID, visibility, id,
	); err != nil {
		t.Fatalf("seed agent %s: %v", id, err)
	}
}

func TestTaskStoreDeepMergeConfigContextAndAssigneeInvariants(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member", "viewer"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 5, 2, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-task-deep", "owner", "Deep Workspace", "task-deep", t0)
	seedMember(t, "ws-task-deep", "member", "member", t0)
	seedMember(t, "ws-task-deep", "viewer", "viewer", t0)
	seedTaskProject(t, "prj-deep", "ws-task-deep", "owner", "public", "DEEP")
	seedTaskAgent(t, "agt-a", "ws-task-deep", "owner", "public")
	seedTaskAgent(t, "agt-b", "ws-task-deep", "owner", "public")
	seedTaskAgent(t, "agt-private", "ws-task-deep", "owner", "private")

	owner := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-task-deep"),
		Clock:       fixedClock(t0),
	})
	ctx := context.Background()

	created := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction:     "deep merge",
		ProjectID:       stringPtr("prj-deep"),
		AssigneeAgentID: stringPtr("agt-a"),
		Context: map[string]any{
			"scheduler": map[string]any{
				"failures": float64(1),
				"nested":   map[string]any{"keep": "yes", "drop": "old"},
			},
			"keep": "value",
			"tags": []any{"one", "two"},
		},
		Config: map[string]any{
			"execution": map[string]any{
				"boundDeviceId":    "dev-1",
				"repos":            []any{"lobehub/lobehub"},
				"workingDirectory": "lobehub/lobehub",
			},
			"verify": map[string]any{"enabled": true, "rubric": "strict"},
		},
	})

	updated, err := owner.Update(ctx, created.ID, store.TaskUpdate{
		Context: store.SetOptional(map[string]any{
			"scheduler": map[string]any{
				"failures": float64(2),
				"nested":   map[string]any{"drop": nil},
			},
			"tags":  []any{"three"},
			"added": "yes",
		}),
		Config: store.SetOptional(map[string]any{
			"verify": map[string]any{"enabled": false},
		}),
	})
	if err != nil {
		t.Fatalf("Update deep merge: %v", err)
	}
	if updated.Context["keep"] != "value" || updated.Context["added"] != "yes" {
		t.Fatalf("context top-level keys = %#v", updated.Context)
	}
	scheduler := updated.Context["scheduler"].(map[string]any)
	if scheduler["failures"].(float64) != 2 {
		t.Fatalf("scheduler failures = %#v", scheduler)
	}
	nested := scheduler["nested"].(map[string]any)
	if nested["keep"] != "yes" {
		t.Fatalf("nested keep = %#v", nested)
	}
	if _, exists := nested["drop"]; exists {
		t.Fatalf("null should delete nested key, got %#v", nested)
	}
	if tags, ok := updated.Context["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "three" {
		t.Fatalf("arrays should replace wholesale, got %#v", updated.Context["tags"])
	}
	verify := updated.Config["verify"].(map[string]any)
	if verify["enabled"] != false || verify["rubric"] != "strict" {
		t.Fatalf("config verify merge = %#v", verify)
	}
	if _, ok := updated.Config["execution"]; !ok {
		t.Fatalf("unrelated config.execution must survive: %#v", updated.Config)
	}

	// Switching assignee agent clears the stale repo selection while keeping
	// the device pin.
	switched, err := owner.Update(ctx, created.ID, store.TaskUpdate{
		AssigneeAgentID: store.SetOptional(stringPtr("agt-b")),
	})
	if err != nil {
		t.Fatalf("switch assignee agent: %v", err)
	}
	execution := switched.Config["execution"].(map[string]any)
	if execution["boundDeviceId"] != "dev-1" {
		t.Fatalf("device pin should survive assignee change: %#v", execution)
	}
	for _, key := range []string{"repos", "workingDirectory"} {
		if _, exists := execution[key]; exists {
			t.Fatalf("stale %s should be cleared: %#v", key, execution)
		}
	}
	// An explicit execution in the same write is honoured.
	explicit, err := owner.Update(ctx, created.ID, store.TaskUpdate{
		AssigneeAgentID: store.SetOptional(stringPtr("agt-a")),
		Config: store.SetOptional(map[string]any{
			"execution": map[string]any{"repos": []any{"org/new"}},
		}),
	})
	if err != nil {
		t.Fatalf("explicit execution update: %v", err)
	}
	explicitExec := explicit.Config["execution"].(map[string]any)
	if repos, ok := explicitExec["repos"].([]any); !ok || len(repos) != 1 || repos[0] != "org/new" {
		t.Fatalf("explicit repos = %#v", explicitExec)
	}

	// Assignee invariants.
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction: "bad agent", AssigneeAgentID: stringPtr("agt-missing"),
	}); !errors.Is(err, store.ErrTaskAgentNotFound) {
		t.Fatalf("missing agent err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction: "viewer assignee", AssigneeUserID: stringPtr("viewer"),
	}); !errors.Is(err, store.ErrTaskAssigneeNotFound) {
		t.Fatalf("viewer assignee err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction: "private other assignee", AssigneeUserID: stringPtr("member"),
		Visibility: "private",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("private assignee err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction: "public private agent", AssigneeAgentID: stringPtr("agt-private"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("public task private agent err = %v", err)
	}
	publicAssigned := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "public assigned", AssigneeUserID: stringPtr("member"),
	})
	if _, err := owner.Update(ctx, publicAssigned.ID, store.TaskUpdate{
		Visibility: store.SetOptional("private"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("demote assigned public task err = %v", err)
	}
}

func TestTaskStoreSubtreeVisibilityAndTakeover(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 5, 3, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-task-sub", "owner", "Subtree Workspace", "task-sub", t0)
	seedMember(t, "ws-task-sub", "member", "member", t0)
	seedTaskProject(t, "prj-sub", "ws-task-sub", "owner", "public", "SUB")
	seedTaskDocument(t, "doc-sub", "ws-task-sub", "owner", "public")
	seedTaskTopic(t, "tpc-sub", "ws-task-sub", "owner", "public")

	owner := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-task-sub"),
		Clock:       fixedClock(t0),
	})
	member := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "member",
		WorkspaceID: stringPtr("ws-task-sub"),
		Clock:       fixedClock(t0),
	})
	ctx := context.Background()

	root := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "root", ProjectID: stringPtr("prj-sub"),
		AssigneeUserID: stringPtr("member"),
	})
	child := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "child", ParentTaskID: stringPtr(root.ID),
	})
	grandchild := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "grandchild", ParentTaskID: stringPtr(child.ID),
	})
	other := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "other", ProjectID: stringPtr("prj-sub"),
	})
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: root.ID, DependsOnID: other.ID, Type: "blocks",
	}); err != nil {
		t.Fatalf("AddDependency: %v", err)
	}
	if _, err := owner.PinDocument(ctx, root.ID, "doc-sub", ""); err != nil {
		t.Fatalf("PinDocument: %v", err)
	}
	if _, err := owner.AddTopic(ctx, store.AddTaskTopicInput{TaskID: root.ID, TopicID: "tpc-sub"}); err != nil {
		t.Fatalf("AddTopic: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO task_comments (id, task_id, user_id, workspace_id, content, visibility)
		VALUES ('cmt-sub', $1, 'owner', 'ws-task-sub', 'note', 'public')`, root.ID); err != nil {
		t.Fatalf("insert comment: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO task_activities (task_id, user_id, workspace_id, type, visibility)
		VALUES ($1, 'owner', 'ws-task-sub', 'comment', 'public')`, root.ID); err != nil {
		t.Fatalf("insert activity: %v", err)
	}

	result, err := owner.UpdateSubtreeVisibility(ctx, root.ID, "private", false)
	if err != nil {
		t.Fatalf("UpdateSubtreeVisibility private: %v", err)
	}
	if result.UpdatedCount != 3 || result.Root.Visibility != "private" {
		t.Fatalf("visibility result = %+v", result)
	}
	for _, id := range []string{root.ID, child.ID, grandchild.ID} {
		rec, err := owner.FindByID(ctx, id)
		if err != nil || rec == nil || rec.Visibility != "private" {
			t.Fatalf("task %s visibility = %+v err=%v", id, rec, err)
		}
	}
	demoted, err := owner.FindByID(ctx, root.ID)
	if err != nil || demoted.AssigneeUserID != nil {
		t.Fatalf("non-creator assignee should clear on demotion: %+v err=%v", demoted, err)
	}
	// Dependencies, documents, topics, comments and activities mirror public→private.
	for _, check := range []struct {
		query string
		arg   string
	}{
		{`SELECT visibility FROM task_dependencies WHERE task_id = $1`, root.ID},
		{`SELECT visibility FROM task_documents WHERE task_id = $1`, root.ID},
		{`SELECT visibility FROM task_topics WHERE task_id = $1`, root.ID},
		{`SELECT visibility FROM task_comments WHERE task_id = $1`, root.ID},
		{`SELECT visibility FROM task_activities WHERE task_id = $1`, root.ID},
	} {
		var visibility string
		if err := testDB.QueryRowContext(ctx, check.query, check.arg).Scan(&visibility); err != nil {
			t.Fatalf("mirror query %s: %v", check.query, err)
		}
		if visibility != "private" {
			t.Fatalf("mirror query %s = %s, want private", check.query, visibility)
		}
	}

	// Promotion cascades tasks/dependency/document but keeps event rows private.
	if _, err := owner.UpdateSubtreeVisibility(ctx, root.ID, "public", false); err != nil {
		t.Fatalf("promote subtree: %v", err)
	}
	for _, query := range []string{
		`SELECT visibility FROM tasks WHERE id = $1`,
		`SELECT visibility FROM task_dependencies WHERE task_id = $1`,
		`SELECT visibility FROM task_documents WHERE task_id = $1`,
	} {
		var visibility string
		if err := testDB.QueryRowContext(ctx, query, root.ID).Scan(&visibility); err != nil {
			t.Fatalf("promotion query %s: %v", query, err)
		}
		if visibility != "public" {
			t.Fatalf("promotion query %s = %s, want public", query, visibility)
		}
	}
	var commentVisibility string
	if err := testDB.QueryRowContext(ctx,
		`SELECT visibility FROM task_comments WHERE id = 'cmt-sub'`).Scan(&commentVisibility); err != nil {
		t.Fatalf("comment promotion query: %v", err)
	}
	if commentVisibility != "private" {
		t.Fatalf("promotion must not expose public-era comments, got %s", commentVisibility)
	}

	// Another member can take over a public subtree when demoting it.
	memberRoot := mustCreateTask(t, member, store.CreateTaskInput{
		Instruction: "member root", Visibility: "public",
	})
	taken, err := owner.UpdateSubtreeVisibility(ctx, memberRoot.ID, "private", true)
	if err != nil {
		t.Fatalf("takeover subtree: %v", err)
	}
	if taken.Root.CreatedByUserID != "owner" || taken.Root.Visibility != "private" {
		t.Fatalf("takeover root = %+v", taken.Root)
	}
	// Hidden private descendant blocks takeover.
	memberHiddenRoot := mustCreateTask(t, member, store.CreateTaskInput{
		Instruction: "member hidden root", Visibility: "public",
	})
	memberPrivateChild := mustCreateTask(t, member, store.CreateTaskInput{
		Instruction:  "member private child",
		ParentTaskID: stringPtr(memberHiddenRoot.ID), Visibility: "private",
	})
	_ = memberPrivateChild
	if _, err := owner.UpdateSubtreeVisibility(ctx, memberHiddenRoot.ID, "private", true); !errors.Is(err, store.ErrTaskTakeoverHiddenSubtasks) {
		t.Fatalf("hidden takeover err = %v", err)
	}
}

func TestTaskStoreMoveTreeAndBatchOutcomes(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member", "viewer"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-task-move", "owner", "Move Workspace", "task-move", t0)
	seedMember(t, "ws-task-move", "member", "member", t0)
	seedMember(t, "ws-task-move", "viewer", "viewer", t0)
	seedTaskProject(t, "prj-move", "ws-task-move", "owner", "public", "MOV")
	seedTaskProject(t, "prj-move-2", "ws-task-move", "owner", "public", "MV2")

	owner := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-task-move"),
		Clock:       fixedClock(t0),
	})
	ctx := context.Background()

	root := mustCreateTask(t, owner, store.CreateTaskInput{Instruction: "unfiled root"})
	child := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "unfiled child", ParentTaskID: stringPtr(root.ID),
	})
	moved, err := owner.MoveTreeToProject(ctx, root.ID, "prj-move")
	if err != nil {
		t.Fatalf("MoveTreeToProject: %v", err)
	}
	if moved.MovedCount != 2 || moved.Root.ProjectID == nil || *moved.Root.ProjectID != "prj-move" {
		t.Fatalf("move result = %+v", moved)
	}
	childAfter, err := owner.FindByID(ctx, child.ID)
	if err != nil || childAfter.ProjectID == nil || *childAfter.ProjectID != "prj-move" {
		t.Fatalf("child after move = %+v err=%v", childAfter, err)
	}
	// A filed root cannot move again; a subtask cannot be moved as a root.
	if _, err := owner.MoveTreeToProject(ctx, root.ID, "prj-move-2"); !errors.Is(err, store.ErrTaskTreeMoveInvalid) {
		t.Fatalf("filed root move err = %v", err)
	}
	if _, err := owner.MoveTreeToProject(ctx, child.ID, "prj-move-2"); !errors.Is(err, store.ErrTaskTreeMoveInvalid) {
		t.Fatalf("subtask root move err = %v", err)
	}
	// A dependency reaching a task in another project blocks the move.
	unfiled := mustCreateTask(t, owner, store.CreateTaskInput{Instruction: "unfiled external"})
	other := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "other project task", ProjectID: stringPtr("prj-move"),
	})
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: unfiled.ID, DependsOnID: other.ID, Type: "blocks",
	}); !errors.Is(err, store.ErrTaskDependencyCrossProject) {
		t.Fatalf("cross-project dependency err = %v", err)
	}

	// Batch update: updated + skipped outcomes.
	ids := []string{root.ID, child.ID, "task_missing"}
	priority := int32(2)
	outcomes, err := owner.BatchUpdateTasks(ctx, ids, store.TaskBatchPatch{
		Status:   store.SetOptional("paused"),
		Priority: store.SetOptional(&priority),
	})
	if err != nil {
		t.Fatalf("BatchUpdateTasks: %v", err)
	}
	if len(outcomes) != 3 || outcomes[0].Outcome != "updated" || outcomes[1].Outcome != "updated" ||
		outcomes[2].Outcome != "skipped" || outcomes[2].Reason != "notFound" {
		t.Fatalf("batch update outcomes = %+v", outcomes)
	}
	archived, err := owner.BatchArchiveTasks(ctx, []string{root.ID}, true)
	if err != nil || len(archived) != 1 || archived[0].Outcome != "updated" {
		t.Fatalf("BatchArchiveTasks = %+v err=%v", archived, err)
	}
	archivedAgain, err := owner.BatchArchiveTasks(ctx, []string{root.ID}, true)
	if err != nil || archivedAgain[0].Reason != "unchanged" {
		t.Fatalf("BatchArchiveTasks unchanged = %+v err=%v", archivedAgain, err)
	}
	deleted, err := owner.BatchDeleteTasks(ctx, []string{child.ID, "task_missing"})
	if err != nil || len(deleted) != 2 || deleted[0].Outcome != "updated" ||
		deleted[1].Reason != "notFound" {
		t.Fatalf("BatchDeleteTasks = %+v err=%v", deleted, err)
	}
}
