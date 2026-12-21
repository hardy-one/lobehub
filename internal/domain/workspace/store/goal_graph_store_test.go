package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestGoalStoreGraphNodesEdgesDecisionsEventsWorkAndDraftEdits(t *testing.T) {
	at, ws1, ws2 := seedGoalUserAndWorkspaces(t)
	ctx := context.Background()
	clock := advancingClock(at)
	owner := goalStoreForTest("owner", ws1, clock)
	member := goalStoreForTest("member", ws1, clock)
	viewer := goalStoreForTest("viewer", ws1, clock)
	outsider := goalStoreForTest("outsider", ws2, clock)

	goal := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Graph goal"})
	graph, err := owner.GetGraph(ctx, goal.ID)
	if err != nil || graph == nil || len(graph.Nodes) != 1 || graph.Nodes[0].Kind != "problem" {
		t.Fatalf("initial graph = %+v err=%v", graph, err)
	}
	problemID := graph.Nodes[0].ID
	if got, err := outsider.GetGraph(ctx, goal.ID); err != nil || got != nil {
		t.Fatalf("outsider graph = %+v err=%v", got, err)
	}
	if _, err := viewer.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "finding", Title: "Viewer node",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create node err = %v", err)
	}

	// Experiments answer questions; nodes nest through contains.
	experiment, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "experiment", Title: "Experiment A", QuestionID: goalStrPtr(problemID),
	})
	if err != nil {
		t.Fatalf("create experiment: %v", err)
	}
	if experiment.Status != "proposed" {
		t.Fatalf("experiment status = %q", experiment.Status)
	}
	taskNode, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "task", Title: "Task A", ScopeID: goalStrPtr(experiment.ID),
		Confidence: goalStrPtr("0.5"), Priority: goalInt32Ptr(3), Description: goalStrPtr("desc"),
	})
	if err != nil {
		t.Fatalf("create task node: %v", err)
	}
	if taskNode.Confidence == nil || *taskNode.Confidence != "0.500" || taskNode.Priority != 3 {
		t.Fatalf("task node = %+v", taskNode)
	}
	if _, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "experiment", Title: "No question",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("experiment without question err = %v", err)
	}
	if _, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "task", Title: "Task with question", QuestionID: goalStrPtr(problemID),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("non-experiment with question err = %v", err)
	}
	if _, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "task", Title: "Bad confidence", Confidence: goalStrPtr("1.5"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad confidence err = %v", err)
	}
	if _, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "task", Title: "Bad status", Status: goalStrPtr("weird"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad node status err = %v", err)
	}

	// Edge validation, conflicts and container rules.
	secondExperiment, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{
		Kind: "experiment", Title: "Experiment B", QuestionID: goalStrPtr(problemID),
	})
	if err != nil {
		t.Fatalf("create second experiment: %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, secondExperiment.ID, taskNode.ID, "contains"); !errors.Is(err, store.ErrGoalEdgeInvalid) {
		t.Fatalf("cross-experiment contains err = %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, taskNode.ID, secondExperiment.ID, "contains"); !errors.Is(err, store.ErrGoalEdgeInvalid) {
		t.Fatalf("non-container source contains err = %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, problemID, problemID, "leads_to"); !errors.Is(err, store.ErrGoalEdgeInvalid) {
		t.Fatalf("self edge err = %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, problemID, taskNode.ID, "revises"); !errors.Is(err, store.ErrGoalEdgeInvalid) {
		t.Fatalf("revises writable err = %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, problemID, "not-a-uuid", "decomposes"); !errors.Is(err, store.ErrGoalEdgeInvalid) {
		t.Fatalf("bad uuid edge err = %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, problemID, "22222222-2222-2222-2222-222222222222", "decomposes"); !errors.Is(err, store.ErrGoalEdgeNotFound) {
		t.Fatalf("missing node edge err = %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, problemID, taskNode.ID, "decomposes"); err != nil {
		t.Fatalf("create edge: %v", err)
	}
	if _, err := owner.CreateEdge(ctx, goal.ID, problemID, taskNode.ID, "decomposes"); !errors.Is(err, store.ErrGoalEdgeConflict) {
		t.Fatalf("duplicate edge err = %v", err)
	}

	// Update node fields/status/events.
	updatedNode, err := owner.UpdateNode(ctx, goal.ID, taskNode.ID, store.GoalNodeUpdate{
		Title:       store.SetOptional(goalStrPtr("Task A v2")),
		Description: store.SetOptional(goalStrPtr("new description")),
		Priority:    store.SetOptional(goalInt32Ptr(7)),
		Status:      store.SetOptional("active"),
		Reason:      goalStrPtr("start"),
	})
	if err != nil {
		t.Fatalf("update node active: %v", err)
	}
	if updatedNode.Title != "Task A v2" || updatedNode.Description == nil || *updatedNode.Description != "new description" ||
		updatedNode.Priority != 7 || updatedNode.Status != "active" || updatedNode.ResolvedAt != nil {
		t.Fatalf("updated node = %+v", updatedNode)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_id = $2 AND event_type = 'activated'", goal.ID, taskNode.ID); count != 1 {
		t.Fatalf("activated node events = %d", count)
	}
	resolvedNode, err := owner.UpdateNode(ctx, goal.ID, taskNode.ID, store.GoalNodeUpdate{
		Status: store.SetOptional("resolved"), Reason: goalStrPtr("done"),
	})
	if err != nil || resolvedNode.Status != "resolved" || resolvedNode.ResolvedAt == nil {
		t.Fatalf("resolve node = %+v err=%v", resolvedNode, err)
	}
	if _, err := owner.UpdateNode(ctx, goal.ID, taskNode.ID, store.GoalNodeUpdate{
		Status: store.SetOptional("resolved"),
	}); err != nil {
		t.Fatalf("same status update: %v", err)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_id = $2 AND event_type = 'resolved'", goal.ID, taskNode.ID); count != 1 {
		t.Fatalf("resolved node events = %d", count)
	}
	if _, err := owner.UpdateNode(ctx, goal.ID, taskNode.ID, store.GoalNodeUpdate{
		Status: store.SetOptional("retired"),
	}); err != nil {
		t.Fatalf("retire node: %v", err)
	}
	if _, err := owner.UpdateNode(ctx, goal.ID, taskNode.ID, store.GoalNodeUpdate{
		Status: store.SetOptional("active"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("retired node update err = %v", err)
	}
	if _, err := member.UpdateNode(ctx, goal.ID, taskNode.ID, store.GoalNodeUpdate{
		Description: store.SetOptional(goalStrPtr("member edit")),
	}); err != nil {
		t.Fatalf("member edit public goal node: %v", err)
	}
	if _, err := owner.UpdateNode(ctx, goal.ID, "not-a-uuid", store.GoalNodeUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad node id err = %v", err)
	}
	if _, err := owner.UpdateNode(ctx, goal.ID, "33333333-3333-3333-3333-333333333333", store.GoalNodeUpdate{
		Title: store.SetOptional(goalStrPtr("missing")),
	}); !errors.Is(err, store.ErrGoalNodeNotFound) {
		t.Fatalf("missing node err = %v", err)
	}

	// Decisions, briefs settling and node transitions.
	if _, err := owner.CreateDecision(ctx, goal.ID, taskNode.ID, store.CreateDecisionInput{
		Authority: "user", Question: "Not a decision node",
	}); !errors.Is(err, store.ErrGoalDecisionInvalid) {
		t.Fatalf("decision on task node err = %v", err)
	}
	if _, err := owner.CreateDecision(ctx, goal.ID, "33333333-3333-3333-3333-333333333333", store.CreateDecisionInput{
		Authority: "user", Question: "Missing node",
	}); !errors.Is(err, store.ErrGoalDecisionNotFound) {
		t.Fatalf("decision on missing node err = %v", err)
	}
	decisionNode, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{Kind: "decision", Title: "Gate 1"})
	if err != nil {
		t.Fatalf("create decision node: %v", err)
	}
	decision, err := owner.CreateDecision(ctx, goal.ID, decisionNode.ID, store.CreateDecisionInput{
		Authority: "user",
		Question:  "Which option?",
		Options: []any{
			map[string]any{"id": "a", "label": "A"},
			map[string]any{"id": "b", "label": "B"},
		},
		RecommendedOptionID: goalStrPtr("a"),
		RequestedUserID:     goalStrPtr("owner"),
	})
	if err != nil || decision.Status != "pending" || decision.RecommendedOptionID == nil ||
		*decision.RecommendedOptionID != "a" || decision.Options == nil {
		t.Fatalf("created decision = %+v err=%v", decision, err)
	}
	if _, err := owner.CreateDecision(ctx, goal.ID, decisionNode.ID, store.CreateDecisionInput{
		Authority: "user", Question: "Duplicate",
	}); !errors.Is(err, store.ErrGoalDecisionConflict) {
		t.Fatalf("duplicate decision err = %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO briefs (id, user_id, type, title, summary, metadata)
		VALUES ('brf_goal_1', 'owner', 'goal', 'Gate', 'Summary', jsonb_build_object('goal', jsonb_build_object('decisionId', $1::text)))`,
		decision.ID); err != nil {
		t.Fatalf("seed brief: %v", err)
	}
	resolved, err := owner.ResolveDecision(ctx, goal.ID, decision.ID, "a", goalStrPtr("picked A"))
	if err != nil || resolved.Status != "resolved" || resolved.ResolvedOptionID == nil ||
		*resolved.ResolvedOptionID != "a" || resolved.ResolvedByUserID == nil ||
		*resolved.ResolvedByUserID != "owner" || resolved.ResolvedAt == nil {
		t.Fatalf("resolved decision = %+v err=%v", resolved, err)
	}
	if _, err := owner.ResolveDecision(ctx, goal.ID, decision.ID, "a", nil); !errors.Is(err, store.ErrGoalDecisionNotFound) {
		t.Fatalf("resolve twice err = %v", err)
	}
	if resolvedNode, err := owner.GetGraph(ctx, goal.ID); err != nil {
		t.Fatalf("graph after decision resolve: %v", err)
	} else {
		found := false
		for _, node := range resolvedNode.Nodes {
			if node.ID == decisionNode.ID && node.Status == "resolved" && node.ResolvedAt != nil {
				found = true
			}
		}
		if !found {
			t.Fatalf("decision node was not resolved: %+v", resolvedNode.Nodes)
		}
	}
	var resolvedAction string
	var resolvedAt *time.Time
	if err := testDB.QueryRowContext(ctx, `
		SELECT COALESCE(resolved_action, ''), resolved_at FROM briefs WHERE id = 'brf_goal_1'`,
	).Scan(&resolvedAction, &resolvedAt); err != nil {
		t.Fatalf("query brief: %v", err)
	}
	if resolvedAction != "a" || resolvedAt == nil {
		t.Fatalf("brief after resolve = %q %v", resolvedAction, resolvedAt)
	}

	decisionNode2, err := owner.CreateNode(ctx, goal.ID, store.CreateGoalNodeInput{Kind: "decision", Title: "Gate 2"})
	if err != nil {
		t.Fatalf("create decision node 2: %v", err)
	}
	decision2, err := owner.CreateDecision(ctx, goal.ID, decisionNode2.ID, store.CreateDecisionInput{
		Authority: "agent", Question: "Cancel me?",
	})
	if err != nil {
		t.Fatalf("create decision 2: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO briefs (id, user_id, type, title, summary, metadata)
		VALUES ('brf_goal_2', 'owner', 'goal', 'Gate 2', 'Summary', jsonb_build_object('goal', jsonb_build_object('decisionId', $1::text)))`,
		decision2.ID); err != nil {
		t.Fatalf("seed brief 2: %v", err)
	}
	canceled, err := owner.CancelDecision(ctx, goal.ID, decision2.ID, goalStrPtr("moot"))
	if err != nil || canceled.Status != "canceled" || canceled.CanceledAt == nil {
		t.Fatalf("canceled decision = %+v err=%v", canceled, err)
	}
	var canceledAction string
	if err := testDB.QueryRowContext(ctx,
		`SELECT COALESCE(resolved_action, '') FROM briefs WHERE id = 'brf_goal_2'`).Scan(&canceledAction); err != nil || canceledAction != "canceled" {
		t.Fatalf("brief 2 action = %q err=%v", canceledAction, err)
	}
	if _, err := owner.CancelDecision(ctx, goal.ID, decision2.ID, nil); !errors.Is(err, store.ErrGoalDecisionNotFound) {
		t.Fatalf("cancel twice err = %v", err)
	}

	// Work version attachment and visibility.
	_, visibleVersion := seedGoalWork(t, "wk_goal_1", ws1, "owner", "public", "Deliverable")
	_, privateVersion := seedGoalWork(t, "wk_goal_2", ws1, "owner", "private", "Private deliverable")
	link, err := owner.AttachWorkVersion(ctx, goal.ID, decisionNode.ID, visibleVersion, "produced")
	if err != nil || link.WorkVersionID != visibleVersion || link.Relation != "produced" {
		t.Fatalf("attach work version = %+v err=%v", link, err)
	}
	if _, err := owner.AttachWorkVersion(ctx, goal.ID, decisionNode.ID, visibleVersion, "produced"); !errors.Is(err, store.ErrGoalWorkVersionConflict) {
		t.Fatalf("duplicate work version link err = %v", err)
	}
	if _, err := member.AttachWorkVersion(ctx, goal.ID, decisionNode.ID, privateVersion, "input"); !errors.Is(err, store.ErrGoalWorkVersionNotFound) {
		t.Fatalf("member attach owner private work err = %v", err)
	}
	if _, err := owner.AttachWorkVersion(ctx, goal.ID, decisionNode.ID, visibleVersion, "weird"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid relation err = %v", err)
	}
	if _, err := owner.AttachWorkVersion(ctx, goal.ID, "33333333-3333-3333-3333-333333333333", visibleVersion, "input"); !errors.Is(err, store.ErrGoalNodeNotFound) {
		t.Fatalf("attach missing node err = %v", err)
	}

	// Audit trail keyset paging and filters.
	fullGraph, err := owner.GetGraph(ctx, goal.ID)
	if err != nil || fullGraph == nil {
		t.Fatalf("full graph = %+v err=%v", fullGraph, err)
	}
	if len(fullGraph.WorkVersions) != 1 || len(fullGraph.Decisions) != 2 || len(fullGraph.Edges) < 4 {
		t.Fatalf("full graph shape = nodes %d edges %d decisions %d links %d",
			len(fullGraph.Nodes), len(fullGraph.Edges), len(fullGraph.Decisions), len(fullGraph.WorkVersions))
	}
	page1, err := owner.ListEvents(ctx, goal.ID, store.GoalEventListOptions{Limit: 2})
	if err != nil || len(page1.Events) != 2 || page1.NextCursor == nil {
		t.Fatalf("events page1 = %+v err=%v", page1, err)
	}
	page2, err := owner.ListEvents(ctx, goal.ID, store.GoalEventListOptions{
		Limit: 2, Cursor: page1.NextCursor,
	})
	if err != nil || len(page2.Events) == 0 {
		t.Fatalf("events page2 = %+v err=%v", page2, err)
	}
	seen := map[string]bool{}
	for _, ev := range page1.Events {
		seen[ev.ID] = true
	}
	for _, ev := range page2.Events {
		if seen[ev.ID] {
			t.Fatalf("cursor page repeated event %s", ev.ID)
		}
	}
	linkedEvents, err := owner.ListEvents(ctx, goal.ID, store.GoalEventListOptions{
		EventType: goalStrPtr("linked"), Limit: 50,
	})
	if err != nil || len(linkedEvents.Events) == 0 {
		t.Fatalf("linked events = %+v err=%v", linkedEvents, err)
	}
	for _, ev := range linkedEvents.Events {
		if ev.EventType != "linked" {
			t.Fatalf("event filter leaked %q", ev.EventType)
		}
	}
	edgeEvents, err := owner.ListEvents(ctx, goal.ID, store.GoalEventListOptions{
		EntityType: goalStrPtr("edge"), Limit: 50,
	})
	if err != nil || len(edgeEvents.Events) == 0 {
		t.Fatalf("edge events = %+v err=%v", edgeEvents, err)
	}
	if _, err := owner.ListEvents(ctx, goal.ID, store.GoalEventListOptions{Limit: 201}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("event limit cap err = %v", err)
	}
	if _, err := outsider.ListEvents(ctx, goal.ID, store.GoalEventListOptions{}); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("outsider events err = %v", err)
	}

	// Draft node/edge removal rules.
	draft := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Draft goal", Status: "draft"})
	draftGraph, err := owner.GetGraph(ctx, draft.ID)
	if err != nil || len(draftGraph.Nodes) != 1 {
		t.Fatalf("draft graph = %+v err=%v", draftGraph, err)
	}
	draftProblem := draftGraph.Nodes[0].ID
	nodeA, err := owner.CreateNode(ctx, draft.ID, store.CreateGoalNodeInput{Kind: "task", Title: "Draft A"})
	if err != nil {
		t.Fatalf("create draft node A: %v", err)
	}
	nodeB, err := owner.CreateNode(ctx, draft.ID, store.CreateGoalNodeInput{Kind: "task", Title: "Draft B"})
	if err != nil {
		t.Fatalf("create draft node B: %v", err)
	}
	if _, err := owner.CreateEdge(ctx, draft.ID, draftProblem, nodeA.ID, "decomposes"); err != nil {
		t.Fatalf("draft edge A: %v", err)
	}
	if _, err := owner.CreateEdge(ctx, draft.ID, draftProblem, nodeB.ID, "decomposes"); err != nil {
		t.Fatalf("draft edge B: %v", err)
	}
	if _, err := member.DeleteEdges(ctx, draft.ID, draftProblem, nodeA.ID, nil, nil); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member delete edges err = %v", err)
	}
	edgeIDs, err := owner.DeleteEdges(ctx, draft.ID, draftProblem, nodeA.ID, goalStrPtr("decomposes"), goalStrPtr("undo"))
	if err != nil || len(edgeIDs) != 1 {
		t.Fatalf("delete draft edge = %v err=%v", edgeIDs, err)
	}
	if _, err := owner.DeleteEdges(ctx, draft.ID, draftProblem, nodeA.ID, nil, nil); !errors.Is(err, store.ErrGoalEdgeNotFound) {
		t.Fatalf("delete missing edge err = %v", err)
	}
	if _, err := owner.DeleteEdges(ctx, goal.ID, problemID, taskNode.ID, nil, nil); !errors.Is(err, store.ErrGoalEdgeDeleteBlocked) {
		t.Fatalf("delete edge non-draft err = %v", err)
	}
	deletedNodes, err := owner.DeleteNodes(ctx, draft.ID, []string{nodeA.ID}, goalStrPtr("remove A"))
	if err != nil || deletedNodes != 1 {
		t.Fatalf("delete draft node = %d err=%v", deletedNodes, err)
	}
	if count := countRows(t, "goal_nodes", "goal_id = $1 AND id = $2", draft.ID, nodeA.ID); count != 0 {
		t.Fatalf("draft node A remains = %d", count)
	}
	if _, err := owner.DeleteNodes(ctx, draft.ID, []string{nodeA.ID}, nil); !errors.Is(err, store.ErrGoalNodeDeleteBlocked) {
		t.Fatalf("delete missing draft node err = %v", err)
	}
	if _, err := owner.DeleteNodes(ctx, goal.ID, []string{taskNode.ID}, nil); !errors.Is(err, store.ErrGoalNodeDeleteBlocked) {
		t.Fatalf("delete non-draft node err = %v", err)
	}

	// Bound task nodes cannot be removed from a draft; ordering node binds a task.
	taskStore := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: goalStrPtr(ws1), Clock: clock,
	})
	task := mustCreateTask(t, taskStore, store.CreateTaskInput{Instruction: "Bind me"})
	boundNode, err := owner.CreateNode(ctx, draft.ID, store.CreateGoalNodeInput{Kind: "task", Title: "Bound"})
	if err != nil {
		t.Fatalf("create bound node: %v", err)
	}
	bound, err := owner.UpdateNode(ctx, draft.ID, boundNode.ID, store.GoalNodeUpdate{
		TaskID: store.SetOptional(goalStrPtr(task.ID)),
	})
	if err != nil || bound.Status != "active" || bound.TaskID == nil || *bound.TaskID != task.ID {
		t.Fatalf("bind task node = %+v err=%v", bound, err)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_id = $2 AND event_type = 'linked'", draft.ID, task.ID); count != 1 {
		t.Fatalf("task linked events = %d", count)
	}
	if _, err := owner.DeleteNodes(ctx, draft.ID, []string{boundNode.ID}, nil); !errors.Is(err, store.ErrGoalNodeDeleteBlocked) {
		t.Fatalf("delete bound node err = %v", err)
	}
	nodeC, err := owner.CreateNode(ctx, draft.ID, store.CreateGoalNodeInput{Kind: "task", Title: "Missing task node"})
	if err != nil {
		t.Fatalf("create node C: %v", err)
	}
	if _, err := owner.UpdateNode(ctx, draft.ID, nodeC.ID, store.GoalNodeUpdate{
		TaskID: store.SetOptional(goalStrPtr("task_missing")),
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("bind missing task err = %v", err)
	}
	if _, err := owner.UpdateNode(ctx, draft.ID, boundNode.ID, store.GoalNodeUpdate{
		TaskID: store.SetOptional(goalStrPtr(task.ID)),
	}); err != nil {
		t.Fatalf("rebind same task should be idempotent: %v", err)
	}
	if _, err := owner.UpdateNode(ctx, draft.ID, nodeB.ID, store.GoalNodeUpdate{
		TaskID: store.SetOptional(goalStrPtr(task.ID)),
	}); !errors.Is(err, store.ErrGoalNodeConflict) {
		t.Fatalf("bind already-bound task err = %v", err)
	}
	if strings.TrimSpace(problemID) == "" {
		t.Fatal("unexpected empty problem id")
	}
}
