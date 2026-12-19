package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
)

func TestWorkspaceHandlerPGMemberLifecyclePermissionsAndIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "target", "guest", "outsider"} {
		insertUser(t, id)
	}
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	admin := startWorkspaceServer(t, testDB, testActor(t, "admin", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	target := startWorkspaceServer(t, testDB, testActor(t, "target", ""))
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

	// Add members: UNSPECIFIED defaults to member; duplicate add upserts role.
	addDefault, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "member",
	}))
	if err != nil {
		t.Fatalf("add member default: %v", err)
	}
	if m := addDefault.Msg.GetMember(); m.GetWorkspaceId() != ws1 || m.GetUserId() != "member" ||
		m.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER ||
		m.GetJoinedAt() == nil || m.GetUpdatedAt() == nil || m.GetDeletedAt() != nil {
		t.Fatalf("default member = %+v", m)
	}
	if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "admin",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
	})); err != nil {
		t.Fatalf("add admin: %v", err)
	}
	if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
	})); err != nil {
		t.Fatalf("add target: %v", err)
	}
	upsertResp, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
	}))
	if err != nil || upsertResp.Msg.GetMember().GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN {
		t.Fatalf("upsert target admin = %+v err=%v", upsertResp, err)
	}
	// A plain member cannot add; a missing referenced user is NotFound.
	requireCode(t, func() error {
		_, err := member.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "guest",
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "ghost",
		}))
		return err
	}(), connect.CodeNotFound)

	// Get member permissions and visibility.
	getResp, err := member.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "owner",
	}))
	if err != nil || getResp.Msg.GetMember().GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER {
		t.Fatalf("member GetWorkspaceMember owner = %+v err=%v", getResp, err)
	}
	requireCode(t, func() error {
		_, err := owner.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "ghost",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "owner",
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "owner",
		}))
		return err
	}(), connect.CodeNotFound)

	// List member rows active vs include_deleted, ordering, permissions/scope.
	listResp, err := owner.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(listResp.Msg.GetItems()) != 4 {
		t.Fatalf("ListWorkspaceMembers active = %+v err=%v", listResp, err)
	}
	wantOrder := []string{"admin", "member", "owner", "target"}
	for i, item := range listResp.Msg.GetItems() {
		if item.GetUserId() != wantOrder[i] || item.GetDeletedAt() != nil {
			t.Fatalf("member[%d] = %+v, want %s", i, item, wantOrder[i])
		}
	}
	// Scoped actor omitting workspace_id falls back to its workspace.
	scopedList, err := memberWS1.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{}))
	if err != nil || len(scopedList.Msg.GetItems()) != 4 {
		t.Fatalf("scoped ListWorkspaceMembers = %+v err=%v", scopedList, err)
	}
	requireCode(t, func() error {
		_, err := outsider.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodeNotFound)

	// Role updates: manager succeeds, non-manager and owner demotion refused.
	roleResp, err := owner.client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
		WorkspaceId: ws1,
		UserId:      "member",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER,
	}))
	if err != nil || !roleResp.Msg.GetUpdated() {
		t.Fatalf("UpdateWorkspaceMemberRole = %+v err=%v", roleResp, err)
	}
	if role, _, _ := queryMembership(t, ws1, "member"); role != "viewer" {
		t.Fatalf("member role after update = %q", role)
	}
	requireCode(t, func() error {
		_, err := member.client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
			WorkspaceId: ws1,
			UserId:      "target",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := owner.client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
			WorkspaceId: ws1,
			UserId:      "owner",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := owner.client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
			WorkspaceId: ws1,
			UserId:      "ghost",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER,
		}))
		return err
	}(), connect.CodeNotFound)

	// Profiles: self edit, admin edit, preservation of extra config keys and clears.
	execSQL(t, `UPDATE workspace_members SET config = jsonb_set(config, '{extra}', '"keep"')
		WHERE workspace_id = $1 AND user_id = 'member'`, ws1)
	profileResp, err := member.client.UpdateWorkspaceMemberProfile(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberProfileRequest{
		WorkspaceId:      ws1,
		UserId:           "member",
		Title:            &workspacev1.NullableString{Value: strPtr("Engineer")},
		Responsibilities: &workspacev1.NullableString{Value: strPtr("Build")},
		Nickname:         &workspacev1.NullableString{Value: strPtr("Mem")},
		BadgeColor:       &workspacev1.NullableString{Value: strPtr("#123456")},
	}))
	if err != nil {
		t.Fatalf("member self profile update: %v", err)
	}
	profile := profileResp.Msg.GetMember()
	if profile.GetTitle() != "Engineer" || profile.GetResponsibilities() != "Build" {
		t.Fatalf("profile fields = %+v", profile)
	}
	configMap := profile.GetConfig().AsMap()
	if configMap["nickname"] != "Mem" || configMap["badgeColor"] != "#123456" || configMap["extra"] != "keep" {
		t.Fatalf("profile config = %#v", configMap)
	}
	requireCode(t, func() error {
		_, err := member.client.UpdateWorkspaceMemberProfile(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberProfileRequest{
			WorkspaceId: ws1,
			UserId:      "target",
			Title:       &workspacev1.NullableString{Value: strPtr("Hijack")},
		}))
		return err
	}(), connect.CodePermissionDenied)
	adminProfile, err := admin.client.UpdateWorkspaceMemberProfile(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberProfileRequest{
		WorkspaceId: ws1,
		UserId:      "target",
		Title:       &workspacev1.NullableString{Value: strPtr("Boss")},
	}))
	if err != nil || adminProfile.Msg.GetMember().GetTitle() != "Boss" {
		t.Fatalf("admin profile update = %+v err=%v", adminProfile, err)
	}
	clearedResp, err := owner.client.UpdateWorkspaceMemberProfile(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberProfileRequest{
		WorkspaceId:      ws1,
		UserId:           "member",
		Title:            &workspacev1.NullableString{},
		Responsibilities: &workspacev1.NullableString{},
		Nickname:         &workspacev1.NullableString{},
		BadgeColor:       &workspacev1.NullableString{},
	}))
	if err != nil {
		t.Fatalf("clear member profile: %v", err)
	}
	cleared := clearedResp.Msg.GetMember()
	if cleared.Title != nil || cleared.Responsibilities != nil {
		t.Fatalf("cleared fields = %+v", cleared)
	}
	clearedConfig := cleared.GetConfig().AsMap()
	if _, ok := clearedConfig["nickname"]; ok {
		t.Fatalf("nickname survived clear: %#v", clearedConfig)
	}
	if _, ok := clearedConfig["badgeColor"]; ok {
		t.Fatalf("badgeColor survived clear: %#v", clearedConfig)
	}
	if clearedConfig["extra"] != "keep" {
		t.Fatalf("extra config lost: %#v", clearedConfig)
	}

	// Remove: soft-delete tombstone, clears profile/config, permission/owner guards.
	removeResp, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
	}))
	if err != nil || !removeResp.Msg.GetRemoved() || removeResp.Msg.GetTeamMembershipsRemoved() != 0 {
		t.Fatalf("RemoveWorkspaceMember = %+v err=%v", removeResp, err)
	}
	role, deletedAt, configJSON := queryMembership(t, ws1, "target")
	if role != "admin" || !deletedAt.Valid || configJSON != "{}" {
		t.Fatalf("removed member row role=%q deleted=%v config=%s", role, deletedAt, configJSON)
	}
	if removedAgain, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
	})); err != nil || removedAgain.Msg.GetRemoved() {
		t.Fatalf("second RemoveWorkspaceMember = %+v err=%v", removedAgain, err)
	}
	requireCode(t, func() error {
		_, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "owner",
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := member.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "admin",
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := target.client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: ws1}))
		return err
	}(), connect.CodeNotFound)
	if targetList, err := target.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{})); err != nil ||
		len(targetList.Msg.GetItems()) != 0 {
		t.Fatalf("removed member ListWorkspaces = %+v err=%v", targetList, err)
	}

	tombstones, err := owner.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{
		WorkspaceId:    ws1,
		IncludeDeleted: true,
	}))
	if err != nil || len(tombstones.Msg.GetItems()) != 4 {
		t.Fatalf("ListWorkspaceMembers include_deleted = %+v err=%v", tombstones, err)
	}
	var tombstone *workspacev1.WorkspaceMember
	for _, item := range tombstones.Msg.GetItems() {
		if item.GetUserId() == "target" {
			tombstone = item
		}
	}
	if tombstone == nil || tombstone.GetDeletedAt() == nil ||
		tombstone.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN {
		t.Fatalf("removed tombstone = %+v", tombstone)
	}

	// Restore and purge lifecycle.
	restoreResp, err := owner.client.RestoreWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RestoreWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
	}))
	if err != nil || restoreResp.Msg.GetMember().GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER ||
		restoreResp.Msg.GetMember().GetDeletedAt() != nil {
		t.Fatalf("RestoreWorkspaceMember = %+v err=%v", restoreResp, err)
	}
	requireCode(t, func() error {
		_, err := owner.client.RestoreWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RestoreWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "target",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
		}))
		return err
	}(), connect.CodeNotFound)
	purgeActive, err := owner.client.PurgeWorkspaceMember(ctx, connect.NewRequest(&workspacev1.PurgeWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
	}))
	if err != nil || purgeActive.Msg.GetPurged() {
		t.Fatalf("PurgeWorkspaceMember active = %+v err=%v", purgeActive, err)
	}
	if removeAgain, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
	})); err != nil || !removeAgain.Msg.GetRemoved() {
		t.Fatalf("remove target again = %+v err=%v", removeAgain, err)
	}
	purgeResp, err := owner.client.PurgeWorkspaceMember(ctx, connect.NewRequest(&workspacev1.PurgeWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "target",
	}))
	if err != nil || !purgeResp.Msg.GetPurged() {
		t.Fatalf("PurgeWorkspaceMember tombstone = %+v err=%v", purgeResp, err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'target'", ws1); got != 0 {
		t.Fatalf("purged member rows = %d", got)
	}

	// Cross-workspace isolated writes and forged headers cannot escape scope.
	requireCode(t, func() error {
		_, err := outsiderWS2.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      "guest",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := ownerWS1.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: ws2,
			UserId:      "guest",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := ownerWS1.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{
			WorkspaceId: ws2,
		}))
		return err
	}(), connect.CodeNotFound)

	forged := workspacev1connect.NewWorkspaceServiceClient(ownerWS1.h2c, ownerWS1.url, withRequestHeaders(map[string]string{
		"X-User-Id":      "outsider",
		"X-Workspace-Id": ws2,
	}))
	forgedGet, err := forged.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: ws1}))
	if err != nil || forgedGet.Msg.GetWorkspace().GetPrimaryOwnerId() != "owner" {
		t.Fatalf("forged header GetWorkspace = %+v err=%v", forgedGet, err)
	}
	requireCode(t, func() error {
		_, err := forged.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: ws2}))
		return err
	}(), connect.CodeNotFound)

	// Scoped member add with empty workspace_id writes to the actor workspace.
	if _, err := ownerWS1.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		UserId: "guest",
	})); err != nil {
		t.Fatalf("scoped add member: %v", err)
	}
	if got := countRows(t, "workspace_members",
		"workspace_id = $1 AND user_id = 'guest' AND deleted_at IS NULL", ws1); got != 1 {
		t.Fatalf("guest in ws1 count = %d", got)
	}
	if got := countRows(t, "workspace_members",
		"workspace_id = $1 AND user_id = 'guest'", ws2); got != 0 {
		t.Fatalf("guest leaked into ws2 count = %d", got)
	}
}
