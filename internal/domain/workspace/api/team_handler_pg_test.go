package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
)

func TestWorkspaceHandlerPGTeamCRUDMembersPermissionsAndIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "target", "outsider"} {
		insertUser(t, id)
	}
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	admin := startWorkspaceServer(t, testDB, testActor(t, "admin", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	viewer := startWorkspaceServer(t, testDB, testActor(t, "viewer", ""))
	outsider := startWorkspaceServer(t, testDB, testActor(t, "outsider", ""))

	ws1Resp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Workspace One",
		Slug: "workspace-one",
	}))
	if err != nil {
		t.Fatalf("create ws1: %v", err)
	}
	ws1 := ws1Resp.Msg.GetWorkspace().GetId()
	ws2Resp, err := outsider.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Workspace Two",
		Slug: "workspace-two",
	}))
	if err != nil {
		t.Fatalf("create ws2: %v", err)
	}
	ws2 := ws2Resp.Msg.GetWorkspace().GetId()

	ownerWS1 := startWorkspaceServer(t, testDB, testActor(t, "owner", ws1))
	memberWS1 := startWorkspaceServer(t, testDB, testActor(t, "member", ws1))
	outsiderWS2 := startWorkspaceServer(t, testDB, testActor(t, "outsider", ws2))

	for _, item := range []struct {
		userID string
		role   workspacev1.WorkspaceMemberRole
	}{
		{"admin", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN},
		{"member", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER},
		{"viewer", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER},
		{"target", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER},
	} {
		if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      item.userID,
			Role:        item.role,
		})); err != nil {
			t.Fatalf("add workspace member %s: %v", item.userID, err)
		}
	}

	initialList, err := owner.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(initialList.Msg.GetItems()) != 1 {
		t.Fatalf("initial ListWorkspaceTeams = %+v err=%v", initialList, err)
	}
	defaultSummary := initialList.Msg.GetItems()[0]
	if defaultSummary.GetTeam().GetName() != "Workspace One" ||
		defaultSummary.GetTeam().GetIdentifier() != "WO" ||
		defaultSummary.GetTeam().GetWorkspaceId() != ws1 ||
		defaultSummary.GetMemberCount() != 1 {
		t.Fatalf("default team summary = %+v", defaultSummary)
	}
	defaultTeamID := defaultSummary.GetTeam().GetId()

	memberList, err := member.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(memberList.Msg.GetItems()) != 1 {
		t.Fatalf("member ListWorkspaceTeams = %+v err=%v", memberList, err)
	}
	scopedList, err := memberWS1.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{}))
	if err != nil || len(scopedList.Msg.GetItems()) != 1 {
		t.Fatalf("scoped ListWorkspaceTeams = %+v err=%v", scopedList, err)
	}
	viewerList, err := viewer.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(viewerList.Msg.GetItems()) != 1 {
		t.Fatalf("viewer ListWorkspaceTeams = %+v err=%v", viewerList, err)
	}
	requireCode(t, func() error {
		_, err := outsider.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodeNotFound)

	available, err := owner.client.CheckWorkspaceTeamIdentifierAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest{
		WorkspaceId: ws1,
		Identifier:  "ENG",
	}))
	if err != nil || !available.Msg.GetAvailable() {
		t.Fatalf("identifier available before create = %+v err=%v", available, err)
	}
	requireCode(t, func() error {
		_, err := member.client.CreateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceTeamRequest{
			WorkspaceId: ws1,
			Name:        "Engineering",
			Identifier:  "ENG",
		}))
		return err
	}(), connect.CodePermissionDenied)

	createResp, err := admin.client.CreateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceTeamRequest{
		WorkspaceId:   ws1,
		Name:          "Engineering",
		Identifier:    "ENG",
		Description:   strPtr("Build tools"),
		Avatar:        strPtr("avatar-eng"),
		MemberUserIds: []string{"member", "viewer", "target", "ghost", "member", ""},
	}))
	if err != nil {
		t.Fatalf("admin CreateWorkspaceTeam = %v", err)
	}
	engineering := createResp.Msg.GetTeam()
	if engineering.GetId() == "" || engineering.GetWorkspaceId() != ws1 ||
		engineering.GetName() != "Engineering" || engineering.GetIdentifier() != "ENG" ||
		engineering.GetDescription() != "Build tools" || engineering.GetAvatar() != "avatar-eng" ||
		engineering.GetCreatedBy() != "admin" ||
		engineering.GetCreatedAt() == nil || engineering.GetUpdatedAt() == nil {
		t.Fatalf("created team = %+v", engineering)
	}
	engineeringID := engineering.GetId()

	requireCode(t, func() error {
		_, err := owner.client.CreateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceTeamRequest{
			WorkspaceId: ws1,
			Name:        "Duplicate",
			Identifier:  "ENG",
		}))
		return err
	}(), connect.CodeAlreadyExists)
	taken, err := owner.client.CheckWorkspaceTeamIdentifierAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest{
		WorkspaceId: ws1,
		Identifier:  "ENG",
	}))
	if err != nil || taken.Msg.GetAvailable() {
		t.Fatalf("identifier available after create = %+v err=%v", taken, err)
	}
	availableExcluding, err := owner.client.CheckWorkspaceTeamIdentifierAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest{
		WorkspaceId:   ws1,
		Identifier:    "ENG",
		ExcludeTeamId: engineeringID,
	}))
	if err != nil || !availableExcluding.Msg.GetAvailable() {
		t.Fatalf("identifier available excluding self = %+v err=%v", availableExcluding, err)
	}

	listOnes, err := owner.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(listOnes.Msg.GetItems()) != 2 {
		t.Fatalf("ListWorkspaceTeams after create = %+v err=%v", listOnes, err)
	}
	if listOnes.Msg.GetItems()[0].GetTeam().GetName() != "Engineering" ||
		listOnes.Msg.GetItems()[0].GetMemberCount() != 3 ||
		listOnes.Msg.GetItems()[1].GetTeam().GetId() != defaultTeamID {
		t.Fatalf("ordered team list = %+v", listOnes.Msg.GetItems())
	}

	getTeam, err := member.client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
	}))
	if err != nil || getTeam.Msg.GetTeam().GetIdentifier() != "ENG" {
		t.Fatalf("GetWorkspaceTeam = %+v err=%v", getTeam, err)
	}
	requireCode(t, func() error {
		_, err := owner.client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      "team_missing",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      defaultTeamID,
		}))
		return err
	}(), connect.CodeNotFound)

	teamMembers, err := member.client.ListWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamMembersRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
	}))
	if err != nil || len(teamMembers.Msg.GetItems()) != 3 {
		t.Fatalf("ListWorkspaceTeamMembers = %+v err=%v", teamMembers, err)
	}
	initialOrder := []string{"member", "target", "viewer"}
	for i, item := range teamMembers.Msg.GetItems() {
		if item.GetUserId() != initialOrder[i] ||
			item.GetTeamId() != engineeringID ||
			item.GetWorkspaceId() != ws1 ||
			item.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER ||
			item.GetId() == "" || item.GetCreatedAt() == nil {
			t.Fatalf("team member[%d] = %+v", i, item)
		}
	}
	unknownTeamMembers, err := owner.client.ListWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamMembersRequest{
		WorkspaceId: ws1,
		TeamId:      "team_missing",
	}))
	if err != nil || len(unknownTeamMembers.Msg.GetItems()) != 0 {
		t.Fatalf("unknown team member list = %+v err=%v", unknownTeamMembers, err)
	}
	gotMember, err := owner.client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserId:      "member",
	}))
	if err != nil || gotMember.Msg.GetMember().GetUserId() != "member" {
		t.Fatalf("GetWorkspaceTeamMember = %+v err=%v", gotMember, err)
	}
	requireCode(t, func() error {
		_, err := owner.client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			UserId:      "ghost",
		}))
		return err
	}(), connect.CodeNotFound)

	added, err := admin.client.AddWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.AddWorkspaceTeamMembersRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserIds:     []string{"target", "admin", "ghost", "admin"},
	}))
	if err != nil || len(added.Msg.GetAddedUserIds()) != 1 || added.Msg.GetAddedUserIds()[0] != "admin" {
		t.Fatalf("AddWorkspaceTeamMembers = %+v err=%v", added, err)
	}
	addedAgain, err := admin.client.AddWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.AddWorkspaceTeamMembersRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserIds:     []string{"admin"},
	}))
	if err != nil || len(addedAgain.Msg.GetAddedUserIds()) != 0 {
		t.Fatalf("re-add team member = %+v err=%v", addedAgain, err)
	}
	requireCode(t, func() error {
		_, err := member.client.AddWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.AddWorkspaceTeamMembersRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			UserIds:     []string{"viewer"},
		}))
		return err
	}(), connect.CodePermissionDenied)

	roleResp, err := admin.client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserId:      "target",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
	}))
	if err != nil || !roleResp.Msg.GetUpdated() ||
		roleResp.Msg.GetWorkspaceId() != ws1 ||
		roleResp.Msg.GetTeamId() != engineeringID ||
		roleResp.Msg.GetUserId() != "target" {
		t.Fatalf("UpdateWorkspaceTeamMemberRole = %+v err=%v", roleResp, err)
	}
	targetMember, err := owner.client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserId:      "target",
	}))
	if err != nil || targetMember.Msg.GetMember().GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN {
		t.Fatalf("target team role = %+v err=%v", targetMember, err)
	}
	requireCode(t, func() error {
		_, err := admin.client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			UserId:      "ghost",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			UserId:      "viewer",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
		}))
		return err
	}(), connect.CodePermissionDenied)

	removeResp, err := admin.client.RemoveWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceTeamMemberRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserId:      "viewer",
	}))
	if err != nil || !removeResp.Msg.GetRemoved() {
		t.Fatalf("RemoveWorkspaceTeamMember = %+v err=%v", removeResp, err)
	}
	removeAgain, err := admin.client.RemoveWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceTeamMemberRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		UserId:      "viewer",
	}))
	if err != nil || removeAgain.Msg.GetRemoved() {
		t.Fatalf("second RemoveWorkspaceTeamMember = %+v err=%v", removeAgain, err)
	}
	requireCode(t, func() error {
		_, err := owner.client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			UserId:      "viewer",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.client.RemoveWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceTeamMemberRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			UserId:      "target",
		}))
		return err
	}(), connect.CodePermissionDenied)

	requireCode(t, func() error {
		_, err := member.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			Name:        strPtr("Denied"),
		}))
		return err
	}(), connect.CodePermissionDenied)
	updateResp, err := admin.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
		Name:        strPtr("Platform"),
		Identifier:  strPtr("PLAT"),
		Description: &workspacev1.NullableString{},
		Avatar:      &workspacev1.NullableString{Value: strPtr("avatar-plat")},
	}))
	if err != nil {
		t.Fatalf("UpdateWorkspaceTeam = %v", err)
	}
	updatedTeam := updateResp.Msg.GetTeam()
	if updatedTeam.GetName() != "Platform" || updatedTeam.GetIdentifier() != "PLAT" ||
		updatedTeam.Description != nil || updatedTeam.GetAvatar() != "avatar-plat" ||
		updatedTeam.GetCreatedBy() != "admin" {
		t.Fatalf("updated team = %+v", updatedTeam)
	}
	requireCode(t, func() error {
		_, err := admin.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
			Identifier:  strPtr("WO"),
		}))
		return err
	}(), connect.CodeAlreadyExists)
	requireCode(t, func() error {
		_, err := admin.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      "team_missing",
			Name:        strPtr("Missing"),
		}))
		return err
	}(), connect.CodeNotFound)

	requireCode(t, func() error {
		_, err := member.client.DeleteWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
		}))
		return err
	}(), connect.CodePermissionDenied)
	deleteResp, err := admin.client.DeleteWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceTeamRequest{
		WorkspaceId: ws1,
		TeamId:      engineeringID,
	}))
	if err != nil || !deleteResp.Msg.GetDeleted() || deleteResp.Msg.GetTeamId() != engineeringID {
		t.Fatalf("DeleteWorkspaceTeam = %+v err=%v", deleteResp, err)
	}
	if got := countRows(t, "workspace_team_members", "team_id = $1", engineeringID); got != 0 {
		t.Fatalf("team members after team delete = %d", got)
	}
	requireCode(t, func() error {
		_, err := admin.client.DeleteWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
			WorkspaceId: ws1,
			TeamId:      engineeringID,
		}))
		return err
	}(), connect.CodeNotFound)

	scopedAfter, err := ownerWS1.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{}))
	if err != nil || len(scopedAfter.Msg.GetItems()) != 1 ||
		scopedAfter.Msg.GetItems()[0].GetTeam().GetWorkspaceId() != ws1 {
		t.Fatalf("scoped ListWorkspaceTeams after delete = %+v err=%v", scopedAfter, err)
	}
	requireCode(t, func() error {
		_, err := ownerWS1.client.CreateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceTeamRequest{
			WorkspaceId: ws2,
			Name:        "Cross Scope",
			Identifier:  "CROSS",
		}))
		return err
	}(), connect.CodeNotFound)

	forged := workspacev1connect.NewWorkspaceServiceClient(ownerWS1.h2c, ownerWS1.url, withRequestHeaders(map[string]string{
		"X-User-Id":      "outsider",
		"X-Workspace-Id": ws2,
	}))
	forgedList, err := forged.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{}))
	if err != nil || len(forgedList.Msg.GetItems()) != 1 ||
		forgedList.Msg.GetItems()[0].GetTeam().GetWorkspaceId() != ws1 {
		t.Fatalf("forged header ListWorkspaceTeams = %+v err=%v", forgedList, err)
	}
}
