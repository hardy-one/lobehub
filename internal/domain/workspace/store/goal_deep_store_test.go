package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestGoalStoreConfigMergeRunStatsHydrationAndSharedRedaction(t *testing.T) {
	t0, workspaceID, _ := seedGoalUserAndWorkspaces(t)
	clock := fixedClock(t0)
	owner := goalStoreForTest("owner", workspaceID, clock)
	ctx := context.Background()

	goal := mustCreateGoal(t, owner, store.CreateGoalInput{
		Title: "Deep Goal",
		Config: map[string]any{
			"model":           "old",
			"supervisorState": map[string]any{"revision": float64(3)},
			"rollout": map[string]any{
				"spec":  map[string]any{"batch": float64(3)},
				"limit": float64(1),
			},
		},
		MaxTotalCost: goalStrPtr("10"),
	})
	updated, err := owner.Update(ctx, goal.ID, store.GoalUpdate{
		Config: store.SetOptional(map[string]any{
			"model":           "new",
			"supervisorState": map[string]any{"revision": float64(99)},
			"rollout": map[string]any{
				"spec":  map[string]any{"batch": float64(99)},
				"limit": float64(5),
			},
		}),
	})
	if err != nil {
		t.Fatalf("Update goal config: %v", err)
	}
	if updated.Config["model"] != "new" {
		t.Fatalf("model = %#v", updated.Config["model"])
	}
	sup := updated.Config["supervisorState"].(map[string]any)
	if sup["revision"].(float64) != 3 {
		t.Fatalf("runtime supervisorState should be preserved: %#v", sup)
	}
	rollout := updated.Config["rollout"].(map[string]any)
	if rollout["limit"].(float64) != 5 {
		t.Fatalf("rollout limit = %#v", rollout)
	}
	if rollout["spec"].(map[string]any)["batch"].(float64) != 3 {
		t.Fatalf("rollout.spec should be preserved: %#v", rollout)
	}

	// Cost/duration rollup walks the task subtree of graph Task nodes.
	taskID := "task_goal_deep"
	childID := "task_goal_child"
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO tasks (id, identifier, seq, created_by_user_id, instruction, status,
			workspace_id, visibility, created_at, updated_at)
		VALUES
			($1, 'T-1', 1, 'owner', 'run', 'completed', $2, 'public', $3, $3),
			($4, 'T-2', 2, 'owner', 'child', 'completed', $2, 'public', $3, $3)`,
		taskID, workspaceID, t0, childID); err != nil {
		t.Fatalf("insert goal tasks: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		UPDATE tasks SET parent_task_id = $1 WHERE id = $2`, taskID, childID); err != nil {
		t.Fatalf("link child task: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO topics (id, user_id, workspace_id, visibility, total_cost, completed_at)
		VALUES
			('tpc_goal_1', 'owner', $1, 'public', 12.5, $2),
			('tpc_goal_2', 'owner', $1, 'public', 2.5, $3)`,
		workspaceID, t0.Add(time.Minute), t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("insert goal topics: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO task_topics (task_id, topic_id, user_id, workspace_id, seq, status, created_at)
		VALUES
			($1, 'tpc_goal_1', 'owner', $2, 1, 'completed', $3),
			($4, 'tpc_goal_2', 'owner', $2, 1, 'completed', $3)`,
		taskID, workspaceID, t0, childID); err != nil {
		t.Fatalf("insert goal task topics: %v", err)
	}
	node, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind:  "task",
		Title: "Dispatched task",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if _, err := owner.UpdateNode(ctx, goal.ID, node.ID, store.GoalNodeUpdate{
		TaskID: store.SetOptional(&taskID),
	}); err != nil {
		t.Fatalf("UpdateNode task: %v", err)
	}
	list, err := owner.List(ctx, store.GoalListParams{Limit: 10})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("List goals = %+v err=%v", list, err)
	}
	if list.Items[0].TotalRunCost != 15 {
		t.Fatalf("total run cost = %v, want 15", list.Items[0].TotalRunCost)
	}
	if list.Items[0].TotalRunDuration <= 0 {
		t.Fatalf("total run duration = %v, want > 0", list.Items[0].TotalRunDuration)
	}

	// Graph work-version links hydrate the Work/version display snapshot.
	workID, workVersionID := seedGoalWork(t, "work1", workspaceID, "owner", "public", "Deep Report")
	if _, err := owner.AttachWorkVersion(ctx, goal.ID, node.ID, workVersionID, "produced"); err != nil {
		t.Fatalf("AttachWorkVersion: %v", err)
	}
	graph, err := owner.GetGraph(ctx, goal.ID)
	if err != nil || len(graph.WorkVersions) != 1 {
		t.Fatalf("GetGraph = %+v err=%v", graph, err)
	}
	link := graph.WorkVersions[0]
	if link.WorkID == nil || *link.WorkID != workID || link.Title == nil || *link.Title != "Deep Report" ||
		link.WorkType == nil || *link.WorkType != "document" || link.Version == nil || *link.Version != 1 {
		t.Fatalf("hydrated work link = %+v", link)
	}

	// Non-owner shared read redacts owner/run/money fields.
	share, err := owner.CreateShare(ctx, goal.ID, "link")
	if err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
	ownerView, err := owner.GetSharedGoal(ctx, share.ID, "owner")
	if err != nil || ownerView.Redacted || ownerView.Graph.Goal.UserID != "owner" ||
		len(ownerView.Graph.WorkVersions) != 1 {
		t.Fatalf("owner shared view = %+v err=%v", ownerView, err)
	}
	guestView, err := owner.GetSharedGoal(ctx, share.ID, "member")
	if err != nil {
		t.Fatalf("guest GetSharedGoal: %v", err)
	}
	if !guestView.Redacted || guestView.IsOwner {
		t.Fatalf("guest view flags = %+v", guestView)
	}
	if guestView.Graph.Goal.UserID != "" || guestView.Graph.Goal.WorkspaceID != nil ||
		guestView.Graph.Goal.Config != nil || guestView.Graph.Goal.MaxTotalCost != nil ||
		guestView.Graph.Goal.MaxRounds != nil || guestView.Graph.Goal.SubjectID != nil {
		t.Fatalf("guest goal not redacted: %+v", guestView.Graph.Goal)
	}
	if len(guestView.Graph.Decisions) != 0 || len(guestView.Graph.Events) != 0 ||
		len(guestView.Graph.WorkVersions) != 0 {
		t.Fatalf("guest graph leaks decisions/events/work links: %+v", guestView.Graph)
	}
	for _, node := range guestView.Graph.Nodes {
		if node.TaskID != nil || node.CreatedByUserID != nil || node.CreatedByAgentID != nil ||
			node.Description != nil || node.Confidence != nil {
			t.Fatalf("guest node leaks fields: %+v", node)
		}
	}
}
