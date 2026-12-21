package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectStoreMoveOverviewsAndDirectoryTopicFlows(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "member"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-proj-deep", "owner", "Project Deep", "proj-deep", t0)
	seedMember(t, "ws-proj-deep", "member", "member", t0)

	projects := store.NewProjectStore(testDB, store.ProjectStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-proj-deep"), Clock: fixedClock(t0),
	})
	ctx := context.Background()
	p1, err := projects.Create(ctx, store.CreateProjectInput{ID: "prj_d1", Name: "One"})
	if err != nil {
		t.Fatalf("create p1: %v", err)
	}
	p2, err := projects.Create(ctx, store.CreateProjectInput{ID: "prj_d2", Name: "Two"})
	if err != nil {
		t.Fatalf("create p2: %v", err)
	}
	p3, err := projects.Create(ctx, store.CreateProjectInput{ID: "prj_d3", Name: "Three"})
	if err != nil {
		t.Fatalf("create p3: %v", err)
	}
	p1ID := "prj_d1"
	if err := projects.Move(ctx, p3.ID, store.ProjectMoveAnchor{BeforeID: &p1ID}); err != nil {
		t.Fatalf("Move before: %v", err)
	}
	p3ID := "prj_d3"
	if err := projects.Move(ctx, p2.ID, store.ProjectMoveAnchor{AfterID: &p3ID}); err != nil {
		t.Fatalf("Move after: %v", err)
	}
	rows, err := testDB.QueryContext(ctx, `
		SELECT id, sort_order FROM projects
		WHERE workspace_id = 'ws-proj-deep' AND is_deleted IS NOT TRUE
		ORDER BY sort_order ASC`)
	if err != nil {
		t.Fatalf("query project order: %v", err)
	}
	order := make([]string, 0)
	for rows.Next() {
		var id string
		var sortOrder sql.NullInt32
		if err := rows.Scan(&id, &sortOrder); err != nil {
			t.Fatalf("scan project order: %v", err)
		}
		order = append(order, id)
	}
	_ = rows.Close()
	if len(order) != 3 || order[0] != "prj_d3" || order[1] != "prj_d2" || order[2] != "prj_d1" {
		t.Fatalf("project order = %v", order)
	}

	// Overview counts tasks (excluding canceled) and agents.
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO tasks (id, identifier, seq, created_by_user_id, name, description,
			instruction, status, project_id, workspace_id, visibility, updated_at)
		VALUES
			('task_ov_1', 'T-1', 1, 'owner', 'Completed', 'latest summary', 'x', 'completed', 'prj_d1', 'ws-proj-deep', 'public', $1),
			('task_ov_2', 'T-2', 2, 'owner', 'Backlog', 'other', 'x', 'backlog', 'prj_d1', 'ws-proj-deep', 'public', $2),
			('task_ov_3', 'T-3', 3, 'owner', 'Canceled', 'skip', 'x', 'canceled', 'prj_d1', 'ws-proj-deep', 'public', $3)`,
		t0.Add(2*time.Hour), t0.Add(time.Hour), t0.Add(3*time.Hour)); err != nil {
		t.Fatalf("insert overview tasks: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO agents (id, user_id, workspace_id, visibility, name, title, avatar, background_color)
		VALUES
			('agt_ov_1', 'owner', 'ws-proj-deep', 'public', 'Main', 'Coordinator', 'a1', '#111'),
			('agt_ov_2', 'owner', 'ws-proj-deep', 'public', 'Helper', 'Member', 'a2', '#222')`,
	); err != nil {
		t.Fatalf("insert overview agents: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO project_agents (project_id, agent_id, workspace_id, sort_order, added_by_user_id)
		VALUES
			('prj_d1', 'agt_ov_1', 'ws-proj-deep', 0, 'owner'),
			('prj_d1', 'agt_ov_2', 'ws-proj-deep', 1, 'owner')`); err != nil {
		t.Fatalf("insert project agents: %v", err)
	}
	overviews, err := projects.ListOverviews(ctx)
	if err != nil {
		t.Fatalf("ListOverviews: %v", err)
	}
	byID := make(map[string]store.ProjectOverview, len(overviews))
	for _, overview := range overviews {
		byID[overview.ProjectID] = overview
	}
	p1Overview := byID[p1.ID]
	if p1Overview.TaskCount != 2 || p1Overview.TaskDone != 1 || p1Overview.AgentCount != 2 {
		t.Fatalf("p1 overview counts = %+v", p1Overview)
	}
	if len(p1Overview.RecentTasks) != 2 || p1Overview.RecentTasks[0].Name == nil ||
		*p1Overview.RecentTasks[0].Name != "Completed" ||
		p1Overview.RecentTasks[0].Summary == nil || *p1Overview.RecentTasks[0].Summary != "latest summary" {
		t.Fatalf("p1 recent tasks = %+v", p1Overview.RecentTasks)
	}
	if p1Overview.RecentTasks[1].Summary != nil {
		t.Fatalf("only latest task carries summary: %+v", p1Overview.RecentTasks[1])
	}
	if len(p1Overview.Agents) != 2 || p1Overview.Agents[0].ID != "agt_ov_1" {
		t.Fatalf("p1 agents = %+v", p1Overview.Agents)
	}

	dirs := store.NewProjectWorkingDirectoryStore(testDB, store.ProjectWorkingDirectoryStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-proj-deep"), Clock: fixedClock(t0),
	})
	d1, err := dirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: p1.ID, Path: "/code/one", Name: "one",
	})
	if err != nil {
		t.Fatalf("create directory one: %v", err)
	}
	d2, err := dirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: p1.ID, Path: "/code/two", Name: "two",
	})
	if err != nil {
		t.Fatalf("create directory two: %v", err)
	}
	resolved, err := dirs.Resolve(ctx, d1.ID)
	if err != nil || resolved == nil || resolved.Path != "/code/one" {
		t.Fatalf("Resolve = %+v err=%v", resolved, err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO topics (id, user_id, workspace_id, visibility, title, project_id,
			project_working_directory_id)
		VALUES ('tpc_dir_1', 'owner', 'ws-proj-deep', 'public', 'Bound', 'prj_d1', $1)`,
		d1.ID); err != nil {
		t.Fatalf("insert bound topic: %v", err)
	}
	topics, err := dirs.ListTopics(ctx, d1.ID)
	if err != nil || len(topics) != 1 || topics[0].ID != "tpc_dir_1" {
		t.Fatalf("ListTopics = %+v err=%v", topics, err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO topics (id, user_id, workspace_id, visibility, title)
		VALUES ('tpc_dir_2', 'owner', 'ws-proj-deep', 'public', 'Free')`); err != nil {
		t.Fatalf("insert free topic: %v", err)
	}
	if _, updated, err := dirs.AssociateTopic(ctx, p1.ID, "tpc_dir_2", &d1.ID); err != nil || !updated {
		t.Fatalf("AssociateTopic = updated=%v err=%v", updated, err)
	}
	var topicProject, topicDir string
	if err := testDB.QueryRowContext(ctx, `
		SELECT project_id, project_working_directory_id::text FROM topics WHERE id = 'tpc_dir_2'`,
	).Scan(&topicProject, &topicDir); err != nil {
		t.Fatalf("query associated topic: %v", err)
	}
	execOrder, err := dirs.GetExecutionOrder(ctx, p1.ID)
	if err != nil || len(execOrder) != 3 || execOrder[2] != "sandbox" {
		t.Fatalf("GetExecutionOrder = %v err=%v", execOrder, err)
	}
	reordered, err := dirs.ReorderExecutionEnvironments(ctx, p1.ID, []string{d2.ID, "sandbox", d1.ID})
	if err != nil || len(reordered) != 3 || reordered[0] != d2.ID || reordered[1] != "sandbox" {
		t.Fatalf("ReorderExecutionEnvironments = %v err=%v", reordered, err)
	}
	if _, err := dirs.ReorderExecutionEnvironments(ctx, p1.ID, []string{d2.ID}); err == nil {
		t.Fatalf("incomplete order should fail")
	}
	_ = p2
}

func TestWorkspaceMemberQueriesAndGuards(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-mem-query", "owner", "Member Query", "mem-query", t0)
	seedMember(t, "ws-mem-query", "member", "member", t0)
	seedMember(t, "ws-mem-query", "viewer", "viewer", t0)
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspace_members SET deleted_at = $1, config = '{}'::jsonb
		WHERE workspace_id = 'ws-mem-query' AND user_id = 'viewer'`, t0); err != nil {
		t.Fatalf("tombstone viewer: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_audit_logs (id, workspace_id, user_id, action, resource_type, resource_id, metadata, created_at)
		VALUES ('aud_mem_1', 'ws-mem-query', 'owner', 'member.removed', 'member', 'viewer', '{}'::jsonb, $1)`,
		t0.Add(time.Second)); err != nil {
		t.Fatalf("insert removal audit: %v", err)
	}
	owner := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-mem-query"), Clock: fixedClock(t0),
	})
	member := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-mem-query"), Clock: fixedClock(t0),
	})
	removed, err := owner.ListRemovedMembers(context.Background(), "ws-mem-query")
	if err != nil || len(removed) != 1 || removed[0].UserID != "viewer" ||
		removed[0].Reason != "removed" || removed[0].RemovedBy == nil || *removed[0].RemovedBy != "owner" {
		t.Fatalf("ListRemovedMembers = %+v err=%v", removed, err)
	}
	if _, err := member.ListRemovedMembers(context.Background(), "ws-mem-query"); err == nil {
		t.Fatalf("member should not read removed-member audit attribution")
	}
	assignable, err := member.SearchAssignableMembers(context.Background(), "ws-mem-query", "", 50)
	if err != nil || assignable.Total != 2 || len(assignable.Items) != 2 {
		t.Fatalf("SearchAssignableMembers = %+v err=%v", assignable, err)
	}
	for _, item := range assignable.Items {
		if item.UserID == "viewer" {
			t.Fatalf("viewer/tombstone must not be assignable: %+v", assignable.Items)
		}
	}
	if _, err := member.SearchAssignableMembers(context.Background(), "ws-mem-query", "owner", 50); err != nil {
		t.Fatalf("search by query: %v", err)
	}
	outside := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: "outsider", WorkspaceID: stringPtr("ws-mem-query"),
	})
	if _, err := outside.SearchAssignableMembers(context.Background(), "ws-mem-query", "", 50); err == nil {
		t.Fatalf("non-member should be denied")
	}
}
