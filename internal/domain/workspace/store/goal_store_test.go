package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestGoalStoreCRUDListArchivePermissionsAndCascade(t *testing.T) {
	at, ws1, ws2 := seedGoalUserAndWorkspaces(t)
	ctx := context.Background()
	clock := advancingClock(at)
	owner := goalStoreForTest("owner", ws1, clock)
	member := goalStoreForTest("member", ws1, clock)
	viewer := goalStoreForTest("viewer", ws1, clock)
	outsider := goalStoreForTest("outsider", ws2, clock)
	personal := goalStoreForTest("owner", "", clock)

	requirement := "Ship the thing"
	problemDesc := "Figure out how to ship"
	rounds := int32(4)
	cost := "12.50"
	created := mustCreateGoal(t, owner, store.CreateGoalInput{
		Title:              "Ship it",
		Requirement:        &requirement,
		ProblemDescription: &problemDesc,
		MaxRounds:          &rounds,
		MaxTotalCost:       &cost,
		Config:             map[string]any{"acceptance": map[string]any{"criteriaIds": []any{"v1"}}},
		Visibility:         "public",
	})
	if !strings.HasPrefix(created.ID, "goal_") || created.UserID != "owner" ||
		created.WorkspaceID == nil || *created.WorkspaceID != ws1 ||
		created.Status != "planning" || created.Visibility != "public" ||
		created.SubjectType == nil || *created.SubjectType != "standalone" ||
		created.Title != "Ship it" || created.MaxRounds == nil || *created.MaxRounds != 4 ||
		created.MaxTotalCost == nil || !strings.HasPrefix(*created.MaxTotalCost, "12.5") ||
		created.Config == nil || created.ArchivedAt != nil {
		t.Fatalf("created goal = %+v", created)
	}
	// Root problem node and created event were seeded in the same transaction.
	var problemID, nodeKind, nodeStatus, nodeTitle string
	if err := testDB.QueryRowContext(ctx, `
		SELECT id::text, kind, status, title FROM goal_nodes WHERE goal_id = $1`,
		created.ID).Scan(&problemID, &nodeKind, &nodeStatus, &nodeTitle); err != nil {
		t.Fatalf("query seeded problem node: %v", err)
	}
	if nodeKind != "problem" || nodeStatus != "active" || nodeTitle != "Ship it" {
		t.Fatalf("seeded node = %s/%s/%s", nodeKind, nodeStatus, nodeTitle)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_type = 'node' AND entity_id = $2", created.ID, problemID); count != 1 {
		t.Fatalf("seeded events = %d", count)
	}

	// Validation and conflicts.
	if _, err := owner.Create(ctx, store.CreateGoalInput{Title: "  "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank title err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateGoalInput{Title: "Bad", Visibility: "weird"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad visibility err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateGoalInput{ID: created.ID, Title: "Dup"}); !errors.Is(err, store.ErrGoalConflict) {
		t.Fatalf("duplicate goal err = %v", err)
	}
	if _, err := viewer.Create(ctx, store.CreateGoalInput{Title: "Viewer"}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create err = %v", err)
	}
	// A user outside ws1 is scoped to their own workspace and cannot see ws1 goals.
	outsiderOwn := mustCreateGoal(t, outsider, store.CreateGoalInput{Title: "Outsider own"})
	if outsiderOwn.WorkspaceID == nil || *outsiderOwn.WorkspaceID != ws2 {
		t.Fatalf("outsider created goal = %+v", outsiderOwn)
	}

	// Visibility and cross-scope isolation.
	privateGoal := mustCreateGoal(t, member, store.CreateGoalInput{
		Title: "Member private", Visibility: "private",
	})
	if privateGoal.Visibility != "private" {
		t.Fatalf("private goal = %+v", privateGoal)
	}
	if got, err := owner.FindByID(ctx, privateGoal.ID); err != nil || got != nil {
		t.Fatalf("owner read private goal = %+v err=%v", got, err)
	}
	if got, err := member.FindByID(ctx, privateGoal.ID); err != nil || got == nil {
		t.Fatalf("member read own private goal = %+v err=%v", got, err)
	}
	if got, err := viewer.FindByID(ctx, created.ID); err != nil || got == nil {
		t.Fatalf("viewer read public goal = %+v err=%v", got, err)
	}
	if got, err := outsider.FindByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("outsider read goal = %+v err=%v", got, err)
	}
	personalGoal := mustCreateGoal(t, personal, store.CreateGoalInput{Title: "Personal"})
	if personalGoal.WorkspaceID != nil || personalGoal.UserID != "owner" {
		t.Fatalf("personal goal = %+v", personalGoal)
	}
	if got, err := owner.FindByID(ctx, personalGoal.ID); err != nil || got != nil {
		t.Fatalf("workspace store should not see personal goal: %+v err=%v", got, err)
	}
	otherPersonal := goalStoreForTest("member", "", clock)
	if got, err := otherPersonal.FindByID(ctx, personalGoal.ID); err != nil || got != nil {
		t.Fatalf("other user should not see personal goal: %+v err=%v", got, err)
	}

	// Row manageability: creator or workspace owner.
	memberCtxTitle := "Member rename"
	if _, err := member.Update(ctx, created.ID, store.GoalUpdate{Title: store.SetOptional(memberCtxTitle)}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member update owner goal err = %v", err)
	}
	if _, err := viewer.Update(ctx, created.ID, store.GoalUpdate{Title: store.SetOptional("no")}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update err = %v", err)
	}
	if _, err := outsider.Update(ctx, created.ID, store.GoalUpdate{Title: store.SetOptional("no")}); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("outsider update err = %v", err)
	}
	if _, err := member.Update(ctx, privateGoal.ID, store.GoalUpdate{
		Title: store.SetOptional("Member private renamed"),
	}); err != nil {
		t.Fatalf("creator update own private goal: %v", err)
	}
	// Workspace owner may manage a member's public goal.
	memberPublic := mustCreateGoal(t, member, store.CreateGoalInput{Title: "Member public"})
	if _, err := owner.Update(ctx, memberPublic.ID, store.GoalUpdate{
		Title: store.SetOptional("Owner renamed member goal"),
	}); err != nil {
		t.Fatalf("owner update member public goal: %v", err)
	}

	renamed := "Ship it v2"
	newRequirement := "Updated requirement"
	newCost := "99"
	updated, err := owner.Update(ctx, created.ID, store.GoalUpdate{
		Title:        store.SetOptional(renamed),
		Requirement:  store.SetOptional(&newRequirement),
		MaxTotalCost: store.SetOptional(&newCost),
		Config:       store.SetOptional(map[string]any{"foo": "bar"}),
		Visibility:   store.SetOptional("private"),
	})
	if err != nil {
		t.Fatalf("update goal: %v", err)
	}
	if updated.Title != renamed || updated.Requirement == nil || *updated.Requirement != newRequirement ||
		updated.MaxTotalCost == nil || !strings.HasPrefix(*updated.MaxTotalCost, newCost) ||
		updated.Visibility != "private" || updated.Config["foo"] != "bar" {
		t.Fatalf("updated goal = %+v", updated)
	}
	var renamedProblem string
	if err := testDB.QueryRowContext(ctx,
		`SELECT title FROM goal_nodes WHERE goal_id = $1 AND kind = 'problem'`, created.ID,
	).Scan(&renamedProblem); err != nil || renamedProblem != renamed {
		t.Fatalf("problem node title = %q err=%v", renamedProblem, err)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_type = 'goal' AND event_type = 'updated'", created.ID); count != 1 {
		t.Fatalf("goal updated events = %d", count)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_type = 'node' AND reason = 'Goal renamed'", created.ID); count != 1 {
		t.Fatalf("renamed node events = %d", count)
	}

	// Status transitions and timestamps.
	running, err := owner.UpdateStatus(ctx, created.ID, "running", nil)
	if err != nil {
		t.Fatalf("update status running: %v", err)
	}
	if running.Status != "running" || running.StartedAt == nil || running.CompletedAt != nil {
		t.Fatalf("running goal = %+v", running)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_type = 'goal' AND event_type = 'activated'", created.ID); count != 1 {
		t.Fatalf("activated events = %d", count)
	}
	// Same-status update is a no-op without a new event.
	if _, err := owner.UpdateStatus(ctx, created.ID, "running", nil); err != nil {
		t.Fatalf("same status update: %v", err)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND entity_type = 'goal' AND event_type = 'activated'", created.ID); count != 1 {
		t.Fatalf("same status activated events = %d", count)
	}
	achieved, err := owner.UpdateStatus(ctx, created.ID, "achieved", goalStrPtr("done"))
	if err != nil {
		t.Fatalf("update status achieved: %v", err)
	}
	if achieved.Status != "achieved" || achieved.CompletedAt == nil || achieved.StartedAt == nil {
		t.Fatalf("achieved goal = %+v", achieved)
	}
	if count := countRows(t, "goal_events", "goal_id = $1 AND reason = 'done'", created.ID); count != 1 {
		t.Fatalf("achieved event = %d", count)
	}

	// Archive/restore guards.
	archiveBlocked := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Not done"})
	if _, err := owner.Archive(ctx, archiveBlocked.ID); !errors.Is(err, store.ErrGoalArchiveBlocked) {
		t.Fatalf("archive planning err = %v", err)
	}
	archived, err := owner.Archive(ctx, created.ID)
	if err != nil {
		t.Fatalf("archive achieved: %v", err)
	}
	if archived.ArchivedAt == nil || archived.Status != "achieved" {
		t.Fatalf("archived goal = %+v", archived)
	}
	firstArchivedAt := *archived.ArchivedAt
	time.Sleep(10 * time.Millisecond)
	rearchived, err := owner.Archive(ctx, created.ID)
	if err != nil || rearchived.ArchivedAt == nil || !rearchived.ArchivedAt.Equal(firstArchivedAt) {
		t.Fatalf("re-archive should preserve archived_at: %+v err=%v", rearchived, err)
	}
	if _, err := owner.UpdateStatus(ctx, created.ID, "paused", nil); !errors.Is(err, store.ErrGoalArchived) {
		t.Fatalf("status on archived err = %v", err)
	}
	restored, err := owner.Restore(ctx, created.ID)
	if err != nil || restored.ArchivedAt != nil {
		t.Fatalf("restore goal = %+v err=%v", restored, err)
	}
	if _, err := viewer.Archive(ctx, archiveBlocked.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer archive err = %v", err)
	}
	if _, err := member.Archive(ctx, archiveBlocked.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member archive owner goal err = %v", err)
	}

	// List filters, archived tab, ordering and pagination.
	// owner sees: created (achieved), archiveBlocked (planning), memberPublic (planning),
	// plus personal not in workspace.
	list, err := owner.List(ctx, store.GoalListParams{})
	if err != nil {
		t.Fatalf("list goals: %v", err)
	}
	if list.Total != 3 || len(list.Items) != 3 {
		t.Fatalf("owner list total=%d items=%d", list.Total, len(list.Items))
	}
	// Newest first.
	if list.Items[0].Goal.ID != archiveBlocked.ID || list.Items[1].Goal.ID != memberPublic.ID ||
		list.Items[2].Goal.ID != created.ID {
		t.Fatalf("list order = %v %v %v", list.Items[0].Goal.ID, list.Items[1].Goal.ID, list.Items[2].Goal.ID)
	}
	if list.Items[2].Goal.Title != renamed {
		t.Fatalf("list item goal title = %q", list.Items[2].Goal.Title)
	}
	// Member sees public goals plus own private one, not owner's private (created is now private!).
	// Actually created became private owner-only, so member sees memberPublic + privateGoal + archiveBlocked.
	memberList, err := member.List(ctx, store.GoalListParams{})
	if err != nil || memberList.Total != 3 {
		t.Fatalf("member list = %+v err=%v", memberList, err)
	}
	// Outsider sees none.
	outsiderList, err := outsider.List(ctx, store.GoalListParams{})
	if err != nil || outsiderList.Total != 1 || outsiderList.Items[0].Goal.ID != outsiderOwn.ID {
		t.Fatalf("outsider list = %+v err=%v", outsiderList, err)
	}
	// Status filter.
	runningFilter, err := owner.List(ctx, store.GoalListParams{Statuses: []string{"planning"}})
	if err != nil || runningFilter.Total != 2 {
		t.Fatalf("planning filter = %+v err=%v", runningFilter, err)
	}
	// Pagination.
	page, err := owner.List(ctx, store.GoalListParams{Limit: 1, Offset: 1})
	if err != nil || page.Total != 3 || len(page.Items) != 1 || page.Items[0].Goal.ID != memberPublic.ID {
		t.Fatalf("paged list = %+v err=%v", page, err)
	}
	if _, err := owner.List(ctx, store.GoalListParams{Limit: 101}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("limit cap err = %v", err)
	}
	if _, err := owner.List(ctx, store.GoalListParams{Offset: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset err = %v", err)
	}
	// Archived tab.
	if _, err := owner.Archive(ctx, created.ID); err != nil {
		t.Fatalf("archive again: %v", err)
	}
	archivedList, err := owner.List(ctx, store.GoalListParams{Archived: true})
	if err != nil || archivedList.Total != 1 || archivedList.Items[0].Goal.ID != created.ID {
		t.Fatalf("archived list = %+v err=%v", archivedList, err)
	}
	// List excludes goals without graph nodes.
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO goals (id, user_id, workspace_id, title, status, visibility)
		VALUES ('goal_legacy', 'owner', $1, 'Legacy', 'planning', 'public')`, ws1); err != nil {
		t.Fatalf("seed legacy goal: %v", err)
	}
	afterLegacy, err := owner.List(ctx, store.GoalListParams{})
	if err != nil || afterLegacy.Total != 2 {
		t.Fatalf("legacy goal should be hidden: %+v err=%v", afterLegacy, err)
	}
	// Roll-up counts.
	graph, err := owner.GetGraph(ctx, created.ID)
	if err != nil || graph == nil {
		t.Fatalf("graph for archive test: %+v err=%v", graph, err)
	}
	if _, err := owner.CreateNode(ctx, created.ID, store.CreateGoalNodeInput{
		Kind: "task", Title: "Do work1",
	}); err != nil {
		t.Fatalf("create task node: %v", err)
	}
	if _, err := owner.CreateNode(ctx, created.ID, store.CreateGoalNodeInput{
		Kind: "finding", Title: "Finding",
	}); err != nil {
		t.Fatalf("create finding node: %v", err)
	}
	rollup, err := owner.List(ctx, store.GoalListParams{Archived: true})
	if err != nil || len(rollup.Items) != 1 {
		t.Fatalf("rollup list = %+v err=%v", rollup, err)
	}
	if rollup.Items[0].TaskTotal != 1 || rollup.Items[0].TaskDone != 0 || rollup.Items[0].FindingCount != 1 {
		t.Fatalf("rollup counts = %+v", rollup.Items[0])
	}

	// Project guards.
	seedTaskProject(t, "prj-goal", ws1, "owner", "public", "GOAL")
	seedTaskProject(t, "prj-private", ws1, "owner", "private", "PRIV")
	memberProject := goalStoreForTest("member", ws1, clock)
	if _, err := memberProject.Create(ctx, store.CreateGoalInput{
		Title: "Private project goal", ProjectID: goalStrPtr("prj-private"),
	}); !errors.Is(err, store.ErrGoalProjectNotFound) {
		t.Fatalf("member create on private project err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateGoalInput{
		Title: "Project goal", ProjectID: goalStrPtr("prj-goal"),
	}); err != nil {
		t.Fatalf("owner create on public project: %v", err)
	}
	seedTaskProject(t, "prj-goal-2", ws1, "member", "public", "G2")
	if _, err := owner.Create(ctx, store.CreateGoalInput{
		Title: "Cross user project goal", ProjectID: goalStrPtr("prj-goal-2"),
	}); err != nil {
		t.Fatalf("owner create on member public project: %v", err)
	}

	// Delete cascade: graph, decisions, edges, work version links, events, share, trace.
	seedGoalUserAndWorkspaces(t) // fresh state for cascade test
	owner = goalStoreForTest("owner", ws1, clock)
	doomed := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Doomed"})
	doomedGraph, err := owner.GetGraph(ctx, doomed.ID)
	if err != nil || len(doomedGraph.Nodes) != 1 {
		t.Fatalf("doomed graph = %+v err=%v", doomedGraph, err)
	}
	taskNode, err := owner.CreateNode(ctx, doomed.ID, store.CreateGoalNodeInput{Kind: "task", Title: "Task node"})
	if err != nil {
		t.Fatalf("create doomed task node: %v", err)
	}
	if _, err := owner.CreateEdge(ctx, doomed.ID, doomedGraph.Nodes[0].ID, taskNode.ID, "decomposes"); err != nil {
		t.Fatalf("create doomed edge: %v", err)
	}
	decisionNode, err := owner.CreateNode(ctx, doomed.ID, store.CreateGoalNodeInput{Kind: "decision", Title: "Gate"})
	if err != nil {
		t.Fatalf("create doomed decision node: %v", err)
	}
	if _, err := owner.CreateDecision(ctx, doomed.ID, decisionNode.ID, store.CreateDecisionInput{
		Authority: "user", Question: "Proceed?",
	}); err != nil {
		t.Fatalf("create doomed decision: %v", err)
	}
	if _, err := owner.CreateShare(ctx, doomed.ID, "link"); err != nil {
		t.Fatalf("create doomed share: %v", err)
	}
	if _, err := owner.UpsertTrace(ctx, store.UpsertGoalTraceInput{GoalID: doomed.ID}); err != nil {
		t.Fatalf("upsert doomed trace: %v", err)
	}
	if _, err := member.Delete(ctx, doomed.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member delete owner goal err = %v", err)
	}
	deleted, err := owner.Delete(ctx, doomed.ID)
	if err != nil || !deleted {
		t.Fatalf("delete goal = %v err=%v", deleted, err)
	}
	for _, table := range []string{
		"goal_nodes", "goal_edges", "goal_events", "goal_shares", "goal_traces",
	} {
		if count := countRows(t, table, "goal_id = $1", doomed.ID); count != 0 {
			t.Fatalf("%s rows after delete = %d", table, count)
		}
	}
	if count := countRows(t, "goal_node_decisions", ""); count != 0 {
		t.Fatalf("goal_node_decisions rows after delete = %d", count)
	}
	if count := countRows(t, "goals", "id = $1", doomed.ID); count != 0 {
		t.Fatalf("goal rows after delete = %d", count)
	}
}
