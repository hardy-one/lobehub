package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectAgentStoreBindingsFiltersPermissionsAndCascade(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		mustInsertUser(t, id)
	}
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	seedMember(t, "ws1", "admin", "admin", at)
	seedMember(t, "ws1", "member", "member", at)
	seedMember(t, "ws1", "viewer", "viewer", at)
	seedProjectWorkspace(t, "ws2", "outsider", at)
	ws1, ws2 := "ws1", "ws2"
	clock := &mutableProjectClock{now: at}
	ctx := context.Background()

	seedProjectOpsAgent(t, "agt_public_owner", "owner", &ws1, "public", "Owner Planner", false)
	seedProjectOpsAgent(t, "agt_public_admin", "admin", &ws1, "public", "Admin Reviewer", false)
	seedProjectOpsAgent(t, "agt_public_member", "member", &ws1, "public", "Member Builder", false)
	seedProjectOpsAgent(t, "agt_private_owner", "owner", &ws1, "private", "Owner Private", false)
	seedProjectOpsAgent(t, "agt_private_member", "member", &ws1, "private", "Member Private", false)
	seedProjectOpsAgent(t, "agt_other_ws", "outsider", &ws2, "public", "Other Workspace", false)
	seedProjectOpsAgent(t, "agt_deleted", "owner", &ws1, "public", "Deleted Agent", true)
	seedProjectOpsAgent(t, "agt_personal", "owner", nil, "private", "Personal Agent", false)

	seedProjectOpsProject(t, "prj_agent_public", &ws1, "owner", "public", "active",
		strPtrProject("agt_public_owner"))
	seedProjectOpsProject(t, "prj_agent_private", &ws1, "owner", "private", "active", nil)
	seedProjectOpsProject(t, "prj_agent_member", &ws1, "member", "private", "active", nil)
	seedProjectOpsProject(t, "prj_agent_other", &ws2, "outsider", "public", "active", nil)
	seedProjectOpsProject(t, "prj_agent_personal", nil, "owner", "public", "active", nil)

	// Coordinator binding is seeded by the project lifecycle, not Add.
	mustExecProjectSQL(t, `
		INSERT INTO project_agents (
			id, project_id, agent_id, added_by_user_id, workspace_id, role,
			responsibility, enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES (
			'11111111-1111-1111-1111-111111111111', $1, $2, 'owner', $3,
			'coordinator', 'Coordinates project work', true, 5, $4, $4, $4
		)`, "prj_agent_public", "agt_public_owner", ws1, at)

	ownerAgents := agentStoreForTest("owner", ws1, clock.Now)
	adminAgents := agentStoreForTest("admin", ws1, clock.Now)
	memberAgents := agentStoreForTest("member", ws1, clock.Now)
	viewerAgents := agentStoreForTest("viewer", ws1, clock.Now)
	outsiderAgents := agentStoreForTest("outsider", ws2, clock.Now)
	personalAgents := agentStoreForTest("owner", "", clock.Now)

	// Add validation, visibility, shared-resource and coordinator guards.
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_public_owner",
	}); !errors.Is(err, store.ErrProjectAgentCoordinator) {
		t.Fatalf("add coordinator err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_private_owner",
	}); !errors.Is(err, store.ErrProjectAgentSharedResource) {
		t.Fatalf("shared project private agent err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_private_member",
	}); !errors.Is(err, store.ErrProjectAgentAgentNotFound) {
		t.Fatalf("other member private agent err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_deleted",
	}); !errors.Is(err, store.ErrProjectAgentAgentNotFound) {
		t.Fatalf("deleted agent err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_other_ws",
	}); !errors.Is(err, store.ErrProjectAgentAgentNotFound) {
		t.Fatalf("cross workspace agent err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_missing",
	}); !errors.Is(err, store.ErrProjectAgentAgentNotFound) {
		t.Fatalf("missing agent err = %v", err)
	}
	// Private project may accept a private agent.
	privateBinding, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ID:             "22222222-2222-2222-2222-222222222222",
		ProjectID:      "prj_agent_private",
		AgentID:        "agt_private_owner",
		Role:           strPtrProject("  lead  "),
		Responsibility: strPtrProject("   "),
		Enabled:        boolPtrProject(false),
		SortOrder:      int32PtrProject(3),
	})
	if err != nil || privateBinding == nil ||
		privateBinding.ID != "22222222-2222-2222-2222-222222222222" ||
		privateBinding.WorkspaceID == nil || *privateBinding.WorkspaceID != ws1 ||
		privateBinding.AddedByUserID == nil || *privateBinding.AddedByUserID != "owner" ||
		privateBinding.Role == nil || *privateBinding.Role != "lead" ||
		privateBinding.Responsibility != nil || privateBinding.Enabled ||
		privateBinding.SortOrder != 3 ||
		!privateBinding.AccessedAt.Equal(at) || !privateBinding.CreatedAt.Equal(at) {
		t.Fatalf("private binding = %+v err=%v", privateBinding, err)
	}
	// Member owns their private project and can bind their own private agent.
	if got, err := memberAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_member", AgentID: "agt_private_member",
	}); err != nil || got == nil {
		t.Fatalf("member own private project binding = %+v err=%v", got, err)
	}
	// Non-creator member cannot manage public project agents.
	if _, err := memberAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_public_member",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member manage public project err = %v", err)
	}
	// Viewers cannot bind; outsiders cannot see the project.
	if _, err := viewerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_public_admin",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer add err = %v", err)
	}
	if _, err := outsiderAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public", AgentID: "agt_public_admin",
	}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider add err = %v", err)
	}
	if _, err := adminAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_private", AgentID: "agt_private_owner",
	}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("admin private project err = %v", err)
	}

	// Add and upsert preserve id, creator, created_at and accessed_at.
	clock.Advance(time.Minute)
	first, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID:      "prj_agent_public",
		AgentID:        "agt_public_member",
		Role:           strPtrProject("builder"),
		Responsibility: strPtrProject("Owns implementation"),
		SortOrder:      int32PtrProject(2),
	})
	if err != nil || first == nil || len(first.ID) != 36 || !first.Enabled ||
		!first.CreatedAt.Equal(clock.Now()) || !first.AccessedAt.Equal(clock.Now()) {
		t.Fatalf("first binding = %+v err=%v", first, err)
	}
	clock.Advance(time.Minute)
	upserted, err := adminAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID:      "prj_agent_public",
		AgentID:        "agt_public_member",
		Role:           strPtrProject("reviewer"),
		Responsibility: strPtrProject("Reviews work"),
		Enabled:        boolPtrProject(false),
		SortOrder:      int32PtrProject(9),
	})
	if err != nil || upserted == nil || upserted.ID != first.ID ||
		upserted.AddedByUserID == nil || *upserted.AddedByUserID != "owner" ||
		upserted.Role == nil || *upserted.Role != "reviewer" ||
		upserted.Responsibility == nil || *upserted.Responsibility != "Reviews work" ||
		upserted.Enabled || upserted.SortOrder != 9 ||
		!upserted.CreatedAt.Equal(first.CreatedAt) ||
		!upserted.AccessedAt.Equal(first.AccessedAt) ||
		!upserted.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("upserted binding = %+v err=%v", upserted, err)
	}
	// Explicit binding id conflict.
	clock.Advance(time.Minute)
	second, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_public",
		AgentID:   "agt_public_admin",
		SortOrder: int32PtrProject(0),
	})
	if err != nil {
		t.Fatalf("add second binding: %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ID:        second.ID,
		ProjectID: "prj_agent_private",
		AgentID:   "agt_public_owner",
	}); !errors.Is(err, store.ErrProjectAgentConflict) {
		t.Fatalf("duplicate explicit id err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_private",
		AgentID:   "agt_public_owner",
		Role:      strPtrProject(strings.Repeat("r", 101)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long role err = %v", err)
	}
	if _, err := ownerAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID:      "prj_agent_private",
		AgentID:        "agt_public_owner",
		Responsibility: strPtrProject(strings.Repeat("r", 1001)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long responsibility err = %v", err)
	}

	// List ordering: coordinator first, then sort_order, created_at, id.
	// Seed a private binding on a public project directly to verify visibility
	// filtering joins the agent scope.
	mustExecProjectSQL(t, `
		INSERT INTO project_agents (
			id, project_id, agent_id, added_by_user_id, workspace_id, role,
			enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES (
			'33333333-3333-3333-3333-333333333333', $1, $2, 'owner', $3,
			'hidden', true, 1, $4, $4, $4
		)`, "prj_agent_public", "agt_private_owner", ws1, at)
	ownerList, ownerTotal, err := ownerAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{})
	if err != nil || ownerTotal != 4 || len(ownerList) != 4 {
		t.Fatalf("owner list = %+v total=%d err=%v", ownerList, ownerTotal, err)
	}
	if ownerList[0].AgentID != "agt_public_owner" ||
		ownerList[1].AgentID != "agt_public_admin" ||
		ownerList[2].AgentID != "agt_private_owner" ||
		ownerList[3].AgentID != "agt_public_member" {
		t.Fatalf("owner list order = %+v", ownerList)
	}
	memberList, memberTotal, err := memberAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{})
	if err != nil || memberTotal != 3 || len(memberList) != 3 {
		t.Fatalf("member list = %+v total=%d err=%v", memberList, memberTotal, err)
	}
	for _, item := range memberList {
		if item.AgentID == "agt_private_owner" {
			t.Fatalf("member saw hidden private agent binding: %+v", item)
		}
	}
	filteredEnabled, filteredEnabledTotal, err := viewerAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{Enabled: boolPtrProject(false)})
	if err != nil || filteredEnabledTotal != 1 || len(filteredEnabled) != 1 ||
		filteredEnabled[0].AgentID != "agt_public_member" {
		t.Fatalf("enabled filter = %+v total=%d err=%v",
			filteredEnabled, filteredEnabledTotal, err)
	}
	filteredRole, roleTotal, err := viewerAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{Role: strPtrProject("coordinator")})
	if err != nil || roleTotal != 1 || len(filteredRole) != 1 ||
		filteredRole[0].AgentID != "agt_public_owner" {
		t.Fatalf("role filter = %+v total=%d err=%v", filteredRole, roleTotal, err)
	}
	nullRoleList, nullRoleTotal, err := viewerAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{Role: strPtrProject("")})
	if err != nil || nullRoleTotal != 1 || len(nullRoleList) != 1 ||
		nullRoleList[0].AgentID != "agt_public_admin" {
		t.Fatalf("null role filter = %+v total=%d err=%v",
			nullRoleList, nullRoleTotal, err)
	}
	searched, searchedTotal, err := viewerAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{Search: "OWNER PLANNER"})
	if err != nil || searchedTotal != 1 || len(searched) != 1 ||
		searched[0].AgentID != "agt_public_owner" {
		t.Fatalf("search filter = %+v total=%d err=%v", searched, searchedTotal, err)
	}
	paged, pagedTotal, err := viewerAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{Limit: 2, Offset: 1})
	if err != nil || pagedTotal != 3 || len(paged) != 2 ||
		paged[0].AgentID != "agt_public_admin" || paged[1].AgentID != "agt_public_member" {
		t.Fatalf("paged list = %+v total=%d err=%v", paged, pagedTotal, err)
	}
	if _, _, err := outsiderAgents.List(ctx, "prj_agent_public",
		store.ListProjectAgentsParams{}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider list err = %v", err)
	}

	// Get hides invisible agents and missing bindings.
	if got, err := viewerAgents.Get(ctx, "prj_agent_public", "agt_public_member"); err != nil ||
		got.ID != first.ID {
		t.Fatalf("get agent binding = %+v err=%v", got, err)
	}
	if _, err := memberAgents.Get(ctx, "prj_agent_public", "agt_private_owner"); !errors.Is(
		err, store.ErrProjectAgentNotFound,
	) {
		t.Fatalf("member get hidden binding err = %v", err)
	}
	if _, err := viewerAgents.Get(ctx, "prj_agent_public", "agt_missing"); !errors.Is(
		err, store.ErrProjectAgentNotFound,
	) {
		t.Fatalf("missing binding err = %v", err)
	}

	// Update patches nullable text, enabled and sort order; coordinator guarded.
	clock.Advance(time.Minute)
	updated, err := adminAgents.Update(ctx, "prj_agent_public", "agt_public_member",
		store.UpdateProjectAgentInput{
			Enabled:        store.SetOptional(true),
			Role:           store.ClearOptional[*string](),
			Responsibility: store.SetOptional(strPtrProject("  Reviewer  ")),
			SortOrder:      store.SetOptional(int32(7)),
		})
	if err != nil || updated == nil || !updated.Enabled ||
		updated.Role != nil || updated.Responsibility == nil ||
		*updated.Responsibility != "Reviewer" || updated.SortOrder != 7 ||
		!updated.CreatedAt.Equal(first.CreatedAt) ||
		!updated.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated binding = %+v err=%v", updated, err)
	}
	if _, err := ownerAgents.Update(ctx, "prj_agent_public", "agt_public_owner",
		store.UpdateProjectAgentInput{Enabled: store.SetOptional(false)}); !errors.Is(
		err, store.ErrProjectAgentCoordinator,
	) {
		t.Fatalf("update coordinator err = %v", err)
	}
	if _, err := ownerAgents.Update(ctx, "prj_agent_public", "agt_missing",
		store.UpdateProjectAgentInput{}); !errors.Is(err, store.ErrProjectAgentNotFound) {
		t.Fatalf("update missing err = %v", err)
	}
	if _, err := memberAgents.Update(ctx, "prj_agent_public", "agt_public_member",
		store.UpdateProjectAgentInput{Enabled: store.SetOptional(false)}); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("member update err = %v", err)
	}
	// Project member override admin grants binding management.
	seedProjectOpsProjectMember(t, "prj_agent_public", ws1, "member", "admin")
	if _, err := memberAgents.Update(ctx, "prj_agent_public", "agt_public_member",
		store.UpdateProjectAgentInput{SortOrder: store.SetOptional(int32(4))}); err != nil {
		t.Fatalf("project admin override update err = %v", err)
	}
	mustExecProjectSQL(t, `DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`,
		"prj_agent_public", "member")

	// Remove: permissions, coordinator, missing, and cascade checks.
	if _, err := ownerAgents.Remove(ctx, "prj_agent_public", "agt_public_owner"); !errors.Is(
		err, store.ErrProjectAgentCoordinator,
	) {
		t.Fatalf("remove coordinator err = %v", err)
	}
	if _, err := memberAgents.Remove(ctx, "prj_agent_public", "agt_public_admin"); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("member remove err = %v", err)
	}
	if removed, err := adminAgents.Remove(ctx, "prj_agent_public", "agt_public_admin"); err != nil || !removed {
		t.Fatalf("admin remove = %v err=%v", removed, err)
	}
	if removed, err := adminAgents.Remove(ctx, "prj_agent_public", "agt_public_admin"); err != nil || removed {
		t.Fatalf("remove missing = %v err=%v", removed, err)
	}

	// Personal scope isolation.
	personalBinding, err := personalAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_personal",
		AgentID:   "agt_personal",
	})
	if err != nil || personalBinding == nil || personalBinding.WorkspaceID != nil {
		t.Fatalf("personal binding = %+v err=%v", personalBinding, err)
	}
	if _, err := personalAgents.Add(ctx, store.AddProjectAgentInput{
		ProjectID: "prj_agent_personal", AgentID: "agt_public_owner",
	}); !errors.Is(err, store.ErrProjectAgentAgentNotFound) {
		t.Fatalf("workspace agent in personal project err = %v", err)
	}
	if _, _, err := agentStoreForTest("outsider", "", clock.Now).List(
		ctx, "prj_agent_personal", store.ListProjectAgentsParams{},
	); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("personal outsider list err = %v", err)
	}

	// Agent deletion cascades its binding; project deletion cascades the rest.
	if got := countRows(t, "project_agents", "project_id = $1 AND agent_id = $2",
		"prj_agent_public", "agt_public_member"); got != 1 {
		t.Fatalf("binding before agent cascade = %d", got)
	}
	mustExecProjectSQL(t, `DELETE FROM agents WHERE id = $1`, "agt_public_member")
	if got := countRows(t, "project_agents", "project_id = $1 AND agent_id = $2",
		"prj_agent_public", "agt_public_member"); got != 0 {
		t.Fatalf("binding after agent cascade = %d", got)
	}
	mustExecProjectSQL(t, `DELETE FROM projects WHERE id = $1`, "prj_agent_public")
	if got := countRows(t, "project_agents", "project_id = $1", "prj_agent_public"); got != 0 {
		t.Fatalf("bindings after project cascade = %d", got)
	}
}
