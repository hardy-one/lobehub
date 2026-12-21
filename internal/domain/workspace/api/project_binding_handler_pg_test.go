package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestProjectAgentHandlerPGBindingsFiltersAndPermissions(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "ws-one", "Workspace One", "owner")
	insertWorkspace(t, "ws2", "ws-two", "Workspace Two", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner")
	insertWorkspaceMember(t, "ws1", "admin", "admin")
	insertWorkspaceMember(t, "ws1", "member", "member")
	insertWorkspaceMember(t, "ws1", "viewer", "viewer")
	insertWorkspaceMember(t, "ws2", "outsider", "owner")
	ws1 := "ws1"

	insertProjectOpsAgent(t, "agt_api_owner", "owner", &ws1, "public", "Owner Planner", false)
	insertProjectOpsAgent(t, "agt_api_admin", "admin", &ws1, "public", "Admin Reviewer", false)
	insertProjectOpsAgent(t, "agt_api_member", "member", &ws1, "public", "Member Builder", false)
	insertProjectOpsAgent(t, "agt_api_private", "owner", &ws1, "private", "Owner Private", false)
	insertProjectOpsAgent(t, "agt_api_private_member", "member", &ws1, "private", "Member Private", false)
	insertProjectOpsAgent(t, "agt_api_other", "outsider", strPtr("ws2"), "public", "Other", false)
	insertProjectOpsAgent(t, "agt_api_deleted", "owner", &ws1, "public", "Deleted", true)
	insertProjectOpsAgent(t, "agt_api_personal", "owner", nil, "private", "Personal", false)

	insertProjectOpsProject(t, "prj_api_agent_pub", &ws1, "owner", "public", "active",
		strPtr("agt_api_owner"))
	insertProjectOpsProject(t, "prj_api_agent_priv", &ws1, "owner", "private", "active", nil)
	insertProjectOpsProject(t, "prj_api_agent_personal", nil, "owner", "public", "active", nil)
	execSQL(t, `
		INSERT INTO project_agents (
			id, project_id, agent_id, added_by_user_id, workspace_id, role,
			enabled, sort_order
		) VALUES (
			'11111111-1111-1111-1111-111111111111', $1, $2, 'owner', $3,
			'coordinator', true, 5
		)`, "prj_api_agent_pub", "agt_api_owner", "ws1")

	ctx := projectTestContext(t)
	owner := startProjectOpsServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectOpsServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectOpsServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectOpsServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectOpsServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectOpsServer(t, testDB, testActor(t, "owner", ""))

	// Add/upsert, defaults and validation.
	added, err := owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId:      "prj_api_agent_pub",
			AgentId:        "agt_api_member",
			Role:           strPtr("  builder  "),
			Responsibility: strPtr("   "),
			SortOrder:      int32Ptr(2),
		}))
	if err != nil {
		t.Fatalf("AddProjectAgent: %v", err)
	}
	binding := added.Msg.GetBinding()
	if len(binding.GetId()) != 36 ||
		binding.GetProjectId() != "prj_api_agent_pub" ||
		binding.GetAgentId() != "agt_api_member" ||
		binding.GetAddedByUserId() != "owner" ||
		binding.GetWorkspaceId() != "ws1" ||
		binding.GetRole() != "builder" || binding.GetResponsibility() != "" ||
		!binding.GetEnabled() || binding.GetSortOrder() != 2 ||
		binding.GetAccessedAt() == nil || binding.GetCreatedAt() == nil ||
		binding.GetUpdatedAt() == nil {
		t.Fatalf("added project agent = %+v", binding)
	}
	upserted, err := admin.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId:      "prj_api_agent_pub",
			AgentId:        "agt_api_member",
			Role:           strPtr("reviewer"),
			Responsibility: strPtr("Reviews"),
			Enabled:        boolPtr(false),
			SortOrder:      int32Ptr(9),
		}))
	if err != nil || upserted.Msg.GetBinding().GetId() != binding.GetId() ||
		upserted.Msg.GetBinding().GetAddedByUserId() != "owner" ||
		upserted.Msg.GetBinding().GetRole() != "reviewer" ||
		upserted.Msg.GetBinding().GetEnabled() ||
		upserted.Msg.GetBinding().GetSortOrder() != 9 {
		t.Fatalf("upserted project agent = %+v err=%v", upserted, err)
	}
	second, err := owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			Id:        strPtr("22222222-2222-2222-2222-222222222222"),
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_admin",
			SortOrder: int32Ptr(0),
		}))
	if err != nil || second.Msg.GetBinding().GetSortOrder() != 0 {
		t.Fatalf("add second project agent = %+v err=%v", second, err)
	}
	_, err = owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			Id:        strPtr("not-a-uuid"),
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_private",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_owner",
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_private",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	for _, agentID := range []string{"agt_api_private_member", "agt_api_deleted", "agt_api_other", "missing"} {
		_, err = owner.agent.AddProjectAgent(ctx,
			connect.NewRequest(&workspacev1.AddProjectAgentRequest{
				ProjectId: "prj_api_agent_pub",
				AgentId:   agentID,
			}))
		requireCode(t, err, connect.CodeNotFound)
	}
	_, err = owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_priv",
			AgentId:   "agt_api_private",
		}))
	if err != nil {
		t.Fatalf("add private agent to private project: %v", err)
	}
	_, err = viewer.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_admin",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = member.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_admin",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_pub",
			AgentId:   "agt_api_admin",
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = admin.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_priv",
			AgentId:   "agt_api_private",
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_priv",
			AgentId:   "agt_api_admin",
			Role:      strPtr(strings.Repeat("r", 101)),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId:      "prj_api_agent_priv",
			AgentId:        "agt_api_admin",
			Responsibility: strPtr(strings.Repeat("r", 1001)),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Hidden private binding visibility in list and get.
	execSQL(t, `
		INSERT INTO project_agents (
			id, project_id, agent_id, added_by_user_id, workspace_id, role,
			enabled, sort_order
		) VALUES (
			'33333333-3333-3333-3333-333333333333', $1, $2, 'owner', $3,
			'hidden', true, 1
		)`, "prj_api_agent_pub", "agt_api_private", "ws1")
	ownerList, err := owner.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
		}))
	if err != nil || ownerList.Msg.GetTotal() != 4 || len(ownerList.Msg.GetItems()) != 4 ||
		ownerList.Msg.GetItems()[0].GetAgentId() != "agt_api_owner" ||
		ownerList.Msg.GetItems()[1].GetAgentId() != "agt_api_admin" ||
		ownerList.Msg.GetItems()[2].GetAgentId() != "agt_api_private" ||
		ownerList.Msg.GetItems()[3].GetAgentId() != "agt_api_member" {
		t.Fatalf("owner ListProjectAgents = %+v err=%v", ownerList, err)
	}
	memberList, err := member.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
		}))
	if err != nil || memberList.Msg.GetTotal() != 3 || len(memberList.Msg.GetItems()) != 3 {
		t.Fatalf("member ListProjectAgents = %+v err=%v", memberList, err)
	}
	filtered, err := viewer.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
			Enabled:   boolPtr(false),
		}))
	if err != nil || filtered.Msg.GetTotal() != 1 ||
		filtered.Msg.GetItems()[0].GetAgentId() != "agt_api_member" {
		t.Fatalf("enabled filtered ListProjectAgents = %+v err=%v", filtered, err)
	}
	searched, err := viewer.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
			Search:    "OWNER PLANNER",
		}))
	if err != nil || searched.Msg.GetTotal() != 1 ||
		searched.Msg.GetItems()[0].GetAgentId() != "agt_api_owner" {
		t.Fatalf("searched ListProjectAgents = %+v err=%v", searched, err)
	}
	paged, err := viewer.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
			Limit:     1,
			Offset:    1,
		}))
	if err != nil || paged.Msg.GetTotal() != 3 ||
		paged.Msg.GetItems()[0].GetAgentId() != "agt_api_admin" {
		t.Fatalf("paged ListProjectAgents = %+v err=%v", paged, err)
	}
	_, err = viewer.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
			Limit:     101,
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.agent.ListProjectAgents(ctx,
		connect.NewRequest(&workspacev1.ListProjectAgentsRequest{
			ProjectId: "prj_api_agent_pub",
		}))
	requireCode(t, err, connect.CodeNotFound)

	got, err := viewer.agent.GetProjectAgent(ctx,
		connect.NewRequest(&workspacev1.GetProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_member",
		}))
	if err != nil || got.Msg.GetBinding().GetId() != binding.GetId() {
		t.Fatalf("GetProjectAgent = %+v err=%v", got, err)
	}
	_, err = member.agent.GetProjectAgent(ctx,
		connect.NewRequest(&workspacev1.GetProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_private",
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Update, project-member override, coordinator guard.
	updated, err := admin.agent.UpdateProjectAgent(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectAgentRequest{
			ProjectId:      "prj_api_agent_pub",
			AgentId:        "agt_api_member",
			Enabled:        boolPtr(true),
			Role:           &workspacev1.NullableString{},
			Responsibility: &workspacev1.NullableString{Value: strPtr("  Reviewer  ")},
			SortOrder:      int32Ptr(7),
		}))
	if err != nil || !updated.Msg.GetBinding().GetEnabled() ||
		updated.Msg.GetBinding().GetRole() != "" ||
		updated.Msg.GetBinding().GetResponsibility() != "Reviewer" ||
		updated.Msg.GetBinding().GetSortOrder() != 7 ||
		updated.Msg.GetBinding().GetCreatedAt().AsTime() != binding.GetCreatedAt().AsTime() {
		t.Fatalf("UpdateProjectAgent = %+v err=%v", updated, err)
	}
	_, err = owner.agent.UpdateProjectAgent(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_owner",
			Enabled: boolPtr(false),
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = viewer.agent.UpdateProjectAgent(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_member",
			Enabled: boolPtr(false),
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = owner.agent.UpdateProjectAgent(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_member",
			Role: &workspacev1.NullableString{Value: strPtr(strings.Repeat("r", 101))},
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	insertProjectOpsProjectMember(t, "prj_api_agent_pub", "ws1", "member", "admin")
	if _, err := member.agent.UpdateProjectAgent(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_member",
			SortOrder: int32Ptr(4),
		})); err != nil {
		t.Fatalf("project admin override update agent: %v", err)
	}
	execSQL(t, `DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`,
		"prj_api_agent_pub", "member")

	// Remove.
	_, err = viewer.agent.RemoveProjectAgent(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_admin",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = owner.agent.RemoveProjectAgent(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_owner",
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	removed, err := admin.agent.RemoveProjectAgent(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_admin",
		}))
	if err != nil || !removed.Msg.GetRemoved() ||
		removed.Msg.GetProjectId() != "prj_api_agent_pub" ||
		removed.Msg.GetAgentId() != "agt_api_admin" {
		t.Fatalf("RemoveProjectAgent = %+v err=%v", removed, err)
	}
	_, err = owner.agent.RemoveProjectAgent(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectAgentRequest{
			ProjectId: "prj_api_agent_pub", AgentId: "agt_api_admin",
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Personal scope.
	personalBinding, err := personal.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_personal",
			AgentId:   "agt_api_personal",
		}))
	if err != nil || personalBinding.Msg.GetBinding().GetWorkspaceId() != "" {
		t.Fatalf("personal AddProjectAgent = %+v err=%v", personalBinding, err)
	}
	_, err = personal.agent.AddProjectAgent(ctx,
		connect.NewRequest(&workspacev1.AddProjectAgentRequest{
			ProjectId: "prj_api_agent_personal",
			AgentId:   "agt_api_owner",
		}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestProjectChatGroupHandlerPGBindingsFiltersAndPermissions(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "ws-one", "Workspace One", "owner")
	insertWorkspace(t, "ws2", "ws-two", "Workspace Two", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner")
	insertWorkspaceMember(t, "ws1", "admin", "admin")
	insertWorkspaceMember(t, "ws1", "member", "member")
	insertWorkspaceMember(t, "ws1", "viewer", "viewer")
	insertWorkspaceMember(t, "ws2", "outsider", "owner")
	ws1 := "ws1"

	insertProjectOpsChatGroup(t, "cg_api_owner", "owner", &ws1, "public", "Owner Group", false)
	insertProjectOpsChatGroup(t, "cg_api_admin", "admin", &ws1, "public", "Admin Group", false)
	insertProjectOpsChatGroup(t, "cg_api_member", "member", &ws1, "public", "Member Group", false)
	insertProjectOpsChatGroup(t, "cg_api_private", "owner", &ws1, "private", "Owner Private", false)
	insertProjectOpsChatGroup(t, "cg_api_private_member", "member", &ws1, "private", "Member Private", false)
	insertProjectOpsChatGroup(t, "cg_api_other", "outsider", strPtr("ws2"), "public", "Other", false)
	insertProjectOpsChatGroup(t, "cg_api_deleted", "owner", &ws1, "public", "Deleted", true)
	insertProjectOpsChatGroup(t, "cg_api_personal", "owner", nil, "private", "Personal", false)

	insertProjectOpsProject(t, "prj_api_cg_pub", &ws1, "owner", "public", "active", nil)
	insertProjectOpsProject(t, "prj_api_cg_priv", &ws1, "owner", "private", "active", nil)
	insertProjectOpsProject(t, "prj_api_cg_personal", nil, "owner", "public", "active", nil)

	ctx := projectTestContext(t)
	owner := startProjectOpsServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectOpsServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectOpsServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectOpsServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectOpsServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectOpsServer(t, testDB, testActor(t, "owner", ""))

	added, err := owner.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId:      "prj_api_cg_pub",
			ChatGroupId:    "cg_api_member",
			Role:           strPtr("  builder  "),
			Responsibility: strPtr("   "),
			SortOrder:      int32Ptr(2),
		}))
	if err != nil {
		t.Fatalf("AddProjectChatGroup: %v", err)
	}
	binding := added.Msg.GetBinding()
	if len(binding.GetId()) != 36 ||
		binding.GetProjectId() != "prj_api_cg_pub" ||
		binding.GetChatGroupId() != "cg_api_member" ||
		binding.GetAddedByUserId() != "owner" ||
		binding.GetWorkspaceId() != "ws1" ||
		binding.GetRole() != "builder" || binding.GetResponsibility() != "" ||
		!binding.GetEnabled() || binding.GetSortOrder() != 2 ||
		binding.GetAccessedAt() == nil || binding.GetCreatedAt() == nil ||
		binding.GetUpdatedAt() == nil {
		t.Fatalf("added project chat group = %+v", binding)
	}
	upserted, err := admin.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId:      "prj_api_cg_pub",
			ChatGroupId:    "cg_api_member",
			Role:           strPtr("reviewer"),
			Responsibility: strPtr("Reviews"),
			Enabled:        boolPtr(false),
			SortOrder:      int32Ptr(9),
		}))
	if err != nil || upserted.Msg.GetBinding().GetId() != binding.GetId() ||
		upserted.Msg.GetBinding().GetAddedByUserId() != "owner" ||
		upserted.Msg.GetBinding().GetRole() != "reviewer" ||
		upserted.Msg.GetBinding().GetEnabled() ||
		upserted.Msg.GetBinding().GetSortOrder() != 9 {
		t.Fatalf("upserted project chat group = %+v err=%v", upserted, err)
	}
	second, err := owner.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			Id:          strPtr("44444444-4444-4444-4444-444444444444"),
			ProjectId:   "prj_api_cg_pub",
			ChatGroupId: "cg_api_admin",
			SortOrder:   int32Ptr(0),
		}))
	if err != nil || second.Msg.GetBinding().GetSortOrder() != 0 {
		t.Fatalf("add second project chat group = %+v err=%v", second, err)
	}
	_, err = owner.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_private",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	for _, chatGroupID := range []string{"cg_api_private_member", "cg_api_deleted", "cg_api_other", "missing"} {
		_, err = owner.chatGroup.AddProjectChatGroup(ctx,
			connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
				ProjectId: "prj_api_cg_pub", ChatGroupId: chatGroupID,
			}))
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := owner.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId: "prj_api_cg_priv", ChatGroupId: "cg_api_private",
		})); err != nil {
		t.Fatalf("add private chat group to private project: %v", err)
	}
	_, err = viewer.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_admin",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = member.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_admin",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_admin",
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId: "prj_api_cg_priv", ChatGroupId: "cg_api_admin",
			Role: strPtr(strings.Repeat("r", 101)),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Hidden private binding visibility and list filters.
	execSQL(t, `
		INSERT INTO project_chat_groups (
			id, project_id, chat_group_id, added_by_user_id, workspace_id, role,
			enabled, sort_order
		) VALUES (
			'55555555-5555-5555-5555-555555555555', $1, $2, 'owner', $3,
			'hidden', true, 1
		)`, "prj_api_cg_pub", "cg_api_private", "ws1")
	ownerList, err := owner.chatGroup.ListProjectChatGroups(ctx,
		connect.NewRequest(&workspacev1.ListProjectChatGroupsRequest{
			ProjectId: "prj_api_cg_pub",
		}))
	if err != nil || ownerList.Msg.GetTotal() != 3 || len(ownerList.Msg.GetItems()) != 3 ||
		ownerList.Msg.GetItems()[0].GetChatGroupId() != "cg_api_admin" ||
		ownerList.Msg.GetItems()[1].GetChatGroupId() != "cg_api_private" ||
		ownerList.Msg.GetItems()[2].GetChatGroupId() != "cg_api_member" {
		t.Fatalf("owner ListProjectChatGroups = %+v err=%v", ownerList, err)
	}
	memberList, err := member.chatGroup.ListProjectChatGroups(ctx,
		connect.NewRequest(&workspacev1.ListProjectChatGroupsRequest{
			ProjectId: "prj_api_cg_pub",
		}))
	if err != nil || memberList.Msg.GetTotal() != 2 || len(memberList.Msg.GetItems()) != 2 {
		t.Fatalf("member ListProjectChatGroups = %+v err=%v", memberList, err)
	}
	filtered, err := viewer.chatGroup.ListProjectChatGroups(ctx,
		connect.NewRequest(&workspacev1.ListProjectChatGroupsRequest{
			ProjectId: "prj_api_cg_pub",
			Enabled:   boolPtr(false),
		}))
	if err != nil || filtered.Msg.GetTotal() != 1 ||
		filtered.Msg.GetItems()[0].GetChatGroupId() != "cg_api_member" {
		t.Fatalf("enabled ListProjectChatGroups = %+v err=%v", filtered, err)
	}
	searched, err := viewer.chatGroup.ListProjectChatGroups(ctx,
		connect.NewRequest(&workspacev1.ListProjectChatGroupsRequest{
			ProjectId: "prj_api_cg_pub",
			Search:    "ADMIN GROUP",
		}))
	if err != nil || searched.Msg.GetTotal() != 1 ||
		searched.Msg.GetItems()[0].GetChatGroupId() != "cg_api_admin" {
		t.Fatalf("searched ListProjectChatGroups = %+v err=%v", searched, err)
	}
	paged, err := viewer.chatGroup.ListProjectChatGroups(ctx,
		connect.NewRequest(&workspacev1.ListProjectChatGroupsRequest{
			ProjectId: "prj_api_cg_pub",
			Limit:     1,
			Offset:    0,
		}))
	if err != nil || paged.Msg.GetTotal() != 2 ||
		paged.Msg.GetItems()[0].GetChatGroupId() != "cg_api_admin" {
		t.Fatalf("paged ListProjectChatGroups = %+v err=%v", paged, err)
	}

	got, err := viewer.chatGroup.GetProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.GetProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_member",
		}))
	if err != nil || got.Msg.GetBinding().GetId() != binding.GetId() {
		t.Fatalf("GetProjectChatGroup = %+v err=%v", got, err)
	}
	_, err = member.chatGroup.GetProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.GetProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_private",
		}))
	requireCode(t, err, connect.CodeNotFound)

	updated, err := admin.chatGroup.UpdateProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectChatGroupRequest{
			ProjectId:      "prj_api_cg_pub",
			ChatGroupId:    "cg_api_member",
			Enabled:        boolPtr(true),
			Role:           &workspacev1.NullableString{},
			Responsibility: &workspacev1.NullableString{Value: strPtr("  Reviewer  ")},
			SortOrder:      int32Ptr(7),
		}))
	if err != nil || !updated.Msg.GetBinding().GetEnabled() ||
		updated.Msg.GetBinding().GetRole() != "" ||
		updated.Msg.GetBinding().GetResponsibility() != "Reviewer" ||
		updated.Msg.GetBinding().GetSortOrder() != 7 {
		t.Fatalf("UpdateProjectChatGroup = %+v err=%v", updated, err)
	}
	_, err = viewer.chatGroup.UpdateProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_member",
			Enabled: boolPtr(false),
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = owner.chatGroup.UpdateProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_missing",
			Enabled: boolPtr(false),
		}))
	requireCode(t, err, connect.CodeNotFound)
	insertProjectOpsProjectMember(t, "prj_api_cg_pub", "ws1", "member", "admin")
	if _, err := member.chatGroup.UpdateProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_member",
			SortOrder: int32Ptr(4),
		})); err != nil {
		t.Fatalf("project admin override update chat group: %v", err)
	}
	execSQL(t, `DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`,
		"prj_api_cg_pub", "member")

	_, err = viewer.chatGroup.RemoveProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_admin",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	removed, err := admin.chatGroup.RemoveProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_admin",
		}))
	if err != nil || !removed.Msg.GetRemoved() ||
		removed.Msg.GetProjectId() != "prj_api_cg_pub" ||
		removed.Msg.GetChatGroupId() != "cg_api_admin" {
		t.Fatalf("RemoveProjectChatGroup = %+v err=%v", removed, err)
	}
	_, err = owner.chatGroup.RemoveProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.RemoveProjectChatGroupRequest{
			ProjectId: "prj_api_cg_pub", ChatGroupId: "cg_api_admin",
		}))
	requireCode(t, err, connect.CodeNotFound)

	personalBinding, err := personal.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId:   "prj_api_cg_personal",
			ChatGroupId: "cg_api_personal",
		}))
	if err != nil || personalBinding.Msg.GetBinding().GetWorkspaceId() != "" {
		t.Fatalf("personal AddProjectChatGroup = %+v err=%v", personalBinding, err)
	}
	_, err = personal.chatGroup.AddProjectChatGroup(ctx,
		connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
			ProjectId:   "prj_api_cg_personal",
			ChatGroupId: "cg_api_owner",
		}))
	requireCode(t, err, connect.CodeNotFound)
}
