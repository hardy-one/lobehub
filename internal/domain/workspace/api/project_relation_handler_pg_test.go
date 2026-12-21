package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestProjectServicePGProjectMembers(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "target", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "ws-one", "Workspace One", "owner")
	insertWorkspaceMember(t, "ws1", "owner", "owner")
	for _, item := range []struct{ userID, role string }{
		{"admin", "admin"}, {"member", "member"}, {"viewer", "viewer"}, {"target", "member"},
	} {
		insertWorkspaceMember(t, "ws1", item.userID, item.role)
	}
	insertWorkspace(t, "ws2", "ws-two", "Workspace Two", "outsider")
	insertWorkspaceMember(t, "ws2", "outsider", "owner")

	ctx := projectTestContext(t)
	owner := startProjectServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectServer(t, testDB, testActor(t, "owner", ""))

	projectResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_MemApi123456"), Name: "Members API", Slug: strPtr("members-api"),
	}))
	if err != nil {
		t.Fatalf("create members project: %v", err)
	}
	projectID := projectResp.Msg.GetProject().GetId()
	privateResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_MemApiPriv01"), Name: "Private Members API",
		Slug:       strPtr("members-api-private"),
		Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private members project: %v", err)
	}
	privateID := privateResp.Msg.GetProject().GetId()

	addResp, err := owner.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
		ProjectId: projectID, UserId: "target",
	}))
	if err != nil {
		t.Fatalf("add project member: %v", err)
	}
	added := addResp.Msg.GetMember()
	if added.GetId() == "" || added.GetProjectId() != projectID || added.GetWorkspaceId() != "ws1" ||
		added.GetUserId() != "target" || added.GetAddedByUserId() != "owner" ||
		added.GetRole() != workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_MEMBER ||
		added.GetAccessedAt() == nil || added.GetCreatedAt() == nil || added.GetUpdatedAt() == nil {
		t.Fatalf("added project member = %+v", added)
	}
	// Adding a non-workspace-member is NotFound; invalid enum is InvalidArgument.
	requireCode(t, func() error {
		_, err := owner.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
			ProjectId: projectID, UserId: "outsider",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
			ProjectId: projectID, UserId: "target", Role: workspacev1.ProjectMemberRole(99),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
			ProjectId: projectID, UserId: "",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	// Non-creator member and viewer cannot manage overrides.
	for _, server := range []projectTestServer{member, viewer} {
		requireCode(t, func() error {
			_, err := server.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
				ProjectId: projectID, UserId: "target",
			}))
			return err
		}(), connect.CodePermissionDenied)
		requireCode(t, func() error {
			_, err := server.project.UpdateProjectMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateProjectMemberRoleRequest{
				ProjectId: projectID, UserId: "target",
				Role: workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_MEMBER,
			}))
			return err
		}(), connect.CodePermissionDenied)
		requireCode(t, func() error {
			_, err := server.project.RemoveProjectMember(ctx, connect.NewRequest(&workspacev1.RemoveProjectMemberRequest{
				ProjectId: projectID, UserId: "target",
			}))
			return err
		}(), connect.CodePermissionDenied)
	}
	// Workspace admin/owner can manage overrides for readable public project.
	upsertResp, err := admin.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
		ProjectId: projectID, UserId: "target",
		Role: workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_ADMIN,
	}))
	if err != nil || upsertResp.Msg.GetMember().GetId() != added.GetId() ||
		upsertResp.Msg.GetMember().GetRole() != workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_ADMIN ||
		upsertResp.Msg.GetMember().GetAddedByUserId() != "owner" {
		t.Fatalf("admin upsert project member = %+v err=%v", upsertResp, err)
	}
	getResp, err := viewer.project.GetProjectMember(ctx, connect.NewRequest(&workspacev1.GetProjectMemberRequest{
		ProjectId: projectID, UserId: "target",
	}))
	if err != nil || getResp.Msg.GetMember().GetRole() != workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_ADMIN {
		t.Fatalf("viewer get project member = %+v err=%v", getResp, err)
	}
	requireCode(t, func() error {
		_, err := viewer.project.GetProjectMember(ctx, connect.NewRequest(&workspacev1.GetProjectMemberRequest{
			ProjectId: projectID, UserId: "admin",
		}))
		return err
	}(), connect.CodeNotFound)
	listResp, err := member.project.ListProjectMembers(ctx, connect.NewRequest(&workspacev1.ListProjectMembersRequest{
		ProjectId: projectID,
	}))
	if err != nil || len(listResp.Msg.GetItems()) != 1 || listResp.Msg.GetItems()[0].GetUserId() != "target" {
		t.Fatalf("list project members = %+v err=%v", listResp, err)
	}
	// Private project of another member is hidden, not permission-leaked.
	requireCode(t, func() error {
		_, err := admin.project.ListProjectMembers(ctx, connect.NewRequest(&workspacev1.ListProjectMembersRequest{
			ProjectId: privateID,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := admin.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
			ProjectId: privateID, UserId: "target",
		}))
		return err
	}(), connect.CodeNotFound)
	// Cross-workspace isolation.
	requireCode(t, func() error {
		_, err := outsider.project.GetProjectMember(ctx, connect.NewRequest(&workspacev1.GetProjectMemberRequest{
			ProjectId: projectID, UserId: "target",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.project.ListProjectMembers(ctx, connect.NewRequest(&workspacev1.ListProjectMembersRequest{
			ProjectId: projectID,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.project.RemoveProjectMember(ctx, connect.NewRequest(&workspacev1.RemoveProjectMemberRequest{
			ProjectId: projectID, UserId: "target",
		}))
		return err
	}(), connect.CodeNotFound)

	// Update role; missing override -> NotFound; invalid role -> InvalidArgument.
	updateResp, err := admin.project.UpdateProjectMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateProjectMemberRoleRequest{
		ProjectId: projectID, UserId: "target",
		Role: workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_VIEWER,
	}))
	if err != nil || updateResp.Msg.GetMember().GetRole() != workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_VIEWER {
		t.Fatalf("update project member role = %+v err=%v", updateResp, err)
	}
	requireCode(t, func() error {
		_, err := owner.project.UpdateProjectMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateProjectMemberRoleRequest{
			ProjectId: projectID, UserId: "admin",
			Role: workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_MEMBER,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.project.UpdateProjectMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateProjectMemberRoleRequest{
			ProjectId: projectID, UserId: "target",
			Role: workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_UNSPECIFIED,
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.project.UpdateProjectMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateProjectMemberRoleRequest{
			ProjectId: projectID, UserId: "target",
			Role: workspacev1.ProjectMemberRole(99),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Remove override; second remove NotFound.
	removeResp, err := admin.project.RemoveProjectMember(ctx, connect.NewRequest(&workspacev1.RemoveProjectMemberRequest{
		ProjectId: projectID, UserId: "target",
	}))
	if err != nil || !removeResp.Msg.GetRemoved() ||
		removeResp.Msg.GetProjectId() != projectID || removeResp.Msg.GetUserId() != "target" {
		t.Fatalf("remove project member = %+v err=%v", removeResp, err)
	}
	requireCode(t, func() error {
		_, err := admin.project.RemoveProjectMember(ctx, connect.NewRequest(&workspacev1.RemoveProjectMemberRequest{
			ProjectId: projectID, UserId: "target",
		}))
		return err
	}(), connect.CodeNotFound)

	// Personal projects reject member overrides with FailedPrecondition; list is empty.
	personalResp, err := personal.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Name: "Personal Members API", Slug: strPtr("members-api-personal"),
	}))
	if err != nil {
		t.Fatalf("create personal project: %v", err)
	}
	personalID := personalResp.Msg.GetProject().GetId()
	requireCode(t, func() error {
		_, err := personal.project.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
			ProjectId: personalID, UserId: "target",
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	personalList, err := personal.project.ListProjectMembers(ctx, connect.NewRequest(&workspacev1.ListProjectMembersRequest{
		ProjectId: personalID,
	}))
	if err != nil || len(personalList.Msg.GetItems()) != 0 {
		t.Fatalf("personal project member list = %+v err=%v", personalList, err)
	}
}

func TestProjectServicePGProjectEnvironments(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "ws-one", "Workspace One", "owner")
	insertWorkspaceMember(t, "ws1", "owner", "owner")
	for _, item := range []struct{ userID, role string }{
		{"admin", "admin"}, {"member", "member"}, {"viewer", "viewer"},
	} {
		insertWorkspaceMember(t, "ws1", item.userID, item.role)
	}
	insertWorkspace(t, "ws2", "ws-two", "Workspace Two", "outsider")
	insertWorkspaceMember(t, "ws2", "outsider", "owner")

	const (
		devicePublic = "11111111-1111-1111-1111-111111111111"
		envPublic    = "22222222-2222-2222-2222-222222222222"
		envMemberPrv = "33333333-3333-3333-3333-333333333333"
		envAdminPrv  = "44444444-4444-4444-4444-444444444444"
		envOtherWs   = "55555555-5555-5555-5555-555555555555"
		envPersonal  = "66666666-6666-6666-6666-666666666666"
		envThird     = "77777777-7777-7777-7777-777777777777"
		envOwned     = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		instanceOne  = "88888888-8888-8888-8888-888888888888"
		instanceTwo  = "99999999-9999-9999-9999-999999999999"
		instanceEnv3 = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	)
	insertProjectDevice(t, devicePublic, "owner", "ws1", "public")
	insertProjectEnvironment(t, envPublic, "owner", "ws1", "", "public")
	insertProjectEnvironment(t, envMemberPrv, "member", "ws1", "", "private")
	insertProjectEnvironment(t, envAdminPrv, "admin", "ws1", "", "private")
	insertProjectEnvironment(t, envOtherWs, "outsider", "ws2", "", "public")
	insertProjectEnvironment(t, envPersonal, "owner", "", "", "private")
	insertProjectEnvironment(t, envThird, "owner", "ws1", "", "public")
	insertProjectInstance(t, instanceOne, envPublic, devicePublic, "/one")
	insertProjectInstance(t, instanceTwo, envPublic, devicePublic, "/two")
	insertProjectInstance(t, instanceEnv3, envThird, devicePublic, "/three")

	ctx := projectTestContext(t)
	owner := startProjectServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectServer(t, testDB, testActor(t, "owner", ""))

	projectResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_EnvApi123456"), Name: "Envs API", Slug: strPtr("envs-api"),
	}))
	if err != nil {
		t.Fatalf("create envs project: %v", err)
	}
	projectID := projectResp.Msg.GetProject().GetId()
	privateResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_EnvApiPriv01"), Name: "Private Envs API",
		Slug:       strPtr("envs-api-private"),
		Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private envs project: %v", err)
	}
	privateID := privateResp.Msg.GetProject().GetId()
	otherResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_EnvApiOther1"), Name: "Other Envs API", Slug: strPtr("envs-api-other"),
	}))
	if err != nil {
		t.Fatalf("create other envs project: %v", err)
	}
	otherProjectID := otherResp.Msg.GetProject().GetId()
	insertProjectEnvironment(t, envOwned, "owner", "ws1", otherProjectID, "public")

	emptyList, err := owner.project.ListProjectEnvironments(ctx, connect.NewRequest(&workspacev1.ListProjectEnvironmentsRequest{
		ProjectId: projectID,
	}))
	if err != nil || len(emptyList.Msg.GetItems()) != 0 {
		t.Fatalf("empty env list = %+v err=%v", emptyList, err)
	}

	// Member links public env; admin upserts same pair with defaults.
	addResp, err := member.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: projectID, EnvironmentId: envPublic,
	}))
	if err != nil {
		t.Fatalf("member add env link: %v", err)
	}
	link := addResp.Msg.GetEnvironment()
	if link.GetId() == "" || link.GetProjectId() != projectID ||
		link.GetEnvironmentId() != envPublic || link.GetWorkspaceId() != "ws1" ||
		link.GetAddedByUserId() != "member" || !link.GetEnabled() || link.GetIsDefault() ||
		link.GetSortOrder() != 0 || link.GetDefaultInstanceId() != "" ||
		link.GetAccessedAt() == nil || link.GetCreatedAt() == nil || link.GetUpdatedAt() == nil {
		t.Fatalf("added env link = %+v", link)
	}
	upsertResp, err := admin.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: projectID, EnvironmentId: envPublic,
		DefaultInstanceId: strPtr(instanceOne), Enabled: boolPtr(true), IsDefault: boolPtr(true),
		SortOrder: int32Ptr(4),
	}))
	if err != nil || upsertResp.Msg.GetEnvironment().GetId() != link.GetId() ||
		upsertResp.Msg.GetEnvironment().GetAddedByUserId() != "member" ||
		upsertResp.Msg.GetEnvironment().GetDefaultInstanceId() != instanceOne ||
		!upsertResp.Msg.GetEnvironment().GetIsDefault() ||
		upsertResp.Msg.GetEnvironment().GetSortOrder() != 4 {
		t.Fatalf("upsert env link = %+v err=%v", upsertResp, err)
	}
	// Member links own private env; admin links own private env; owner cannot see member's.
	if _, err := member.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: projectID, EnvironmentId: envMemberPrv,
	})); err != nil {
		t.Fatalf("member link own private env: %v", err)
	}
	if _, err := admin.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: projectID, EnvironmentId: envAdminPrv,
	})); err != nil {
		t.Fatalf("admin link own private env: %v", err)
	}
	for _, envID := range []string{envMemberPrv, envOtherWs, envPersonal, envOwned} {
		requireCode(t, func() error {
			_, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
				ProjectId: projectID, EnvironmentId: envID,
			}))
			return err
		}(), connect.CodeNotFound)
	}
	requireCode(t, func() error {
		_, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
			ProjectId: projectID, EnvironmentId: "not-a-uuid",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	// Validation for default/disabled and cross-instance.
	requireCode(t, func() error {
		_, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
			ProjectId: projectID, EnvironmentId: envThird,
			Enabled: boolPtr(false), IsDefault: boolPtr(true),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
			ProjectId: projectID, EnvironmentId: envThird,
			DefaultInstanceId: strPtr(instanceOne),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
			ProjectId: projectID, EnvironmentId: envThird,
			DefaultInstanceId: strPtr("dddddddd-dddd-dddd-dddd-dddddddddddd"),
		}))
		return err
	}(), connect.CodeNotFound)
	// envOwned is visible to owner and linked to its owning project.
	ownedLink, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: otherProjectID, EnvironmentId: envOwned,
	}))
	if err != nil || ownedLink.Msg.GetEnvironment().GetEnvironmentId() != envOwned {
		t.Fatalf("link owned env = %+v err=%v", ownedLink, err)
	}
	// Link envThird as default; it clears envPublic's default.
	thirdResp, err := owner.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: projectID, EnvironmentId: envThird, IsDefault: boolPtr(true),
		SortOrder: int32Ptr(1),
	}))
	if err != nil || !thirdResp.Msg.GetEnvironment().GetIsDefault() {
		t.Fatalf("add default third env = %+v err=%v", thirdResp, err)
	}
	firstAfter, err := member.project.GetProjectEnvironment(ctx, connect.NewRequest(&workspacev1.GetProjectEnvironmentRequest{
		ProjectId: projectID, Id: link.GetId(),
	}))
	if err != nil || firstAfter.Msg.GetEnvironment().GetIsDefault() {
		t.Fatalf("first env after default switch = %+v err=%v", firstAfter, err)
	}

	// List order and hidden/missing gets.
	listResp, err := member.project.ListProjectEnvironments(ctx, connect.NewRequest(&workspacev1.ListProjectEnvironmentsRequest{
		ProjectId: projectID,
	}))
	if err != nil || len(listResp.Msg.GetItems()) != 4 {
		t.Fatalf("list project environments = %+v err=%v", listResp, err)
	}
	prev := int32(-1)
	for _, item := range listResp.Msg.GetItems() {
		if item.GetSortOrder() < prev {
			t.Fatalf("env list not sorted: %+v", listResp.Msg.GetItems())
		}
		prev = item.GetSortOrder()
	}
	requireCode(t, func() error {
		_, err := member.project.GetProjectEnvironment(ctx, connect.NewRequest(&workspacev1.GetProjectEnvironmentRequest{
			ProjectId: projectID, Id: "cccccccc-cccc-cccc-cccc-cccccccccccc",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.project.GetProjectEnvironment(ctx, connect.NewRequest(&workspacev1.GetProjectEnvironmentRequest{
			ProjectId: projectID, Id: "not-a-uuid",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := outsider.project.ListProjectEnvironments(ctx, connect.NewRequest(&workspacev1.ListProjectEnvironmentsRequest{
			ProjectId: projectID,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.project.GetProjectEnvironment(ctx, connect.NewRequest(&workspacev1.GetProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	// Update patch semantics.
	clearedResp, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
		ProjectId: projectID, Id: link.GetId(), DefaultInstanceId: &workspacev1.NullableString{},
	}))
	if err != nil || clearedResp.Msg.GetEnvironment().GetDefaultInstanceId() != "" {
		t.Fatalf("clear default instance = %+v err=%v", clearedResp, err)
	}
	setResp, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
		ProjectId: projectID, Id: link.GetId(),
		DefaultInstanceId: &workspacev1.NullableString{Value: strPtr(instanceTwo)},
		IsDefault:         boolPtr(true),
	}))
	if err != nil || setResp.Msg.GetEnvironment().GetDefaultInstanceId() != instanceTwo ||
		!setResp.Msg.GetEnvironment().GetIsDefault() {
		t.Fatalf("set default instance = %+v err=%v", setResp, err)
	}
	thirdAfter, err := owner.project.GetProjectEnvironment(ctx, connect.NewRequest(&workspacev1.GetProjectEnvironmentRequest{
		ProjectId: projectID, Id: thirdResp.Msg.GetEnvironment().GetId(),
	}))
	if err != nil || thirdAfter.Msg.GetEnvironment().GetIsDefault() {
		t.Fatalf("third env after default switch = %+v err=%v", thirdAfter, err)
	}
	requireCode(t, func() error {
		_, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(), Enabled: boolPtr(false),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(),
			DefaultInstanceId: &workspacev1.NullableString{Value: strPtr(instanceEnv3)},
		}))
		return err
	}(), connect.CodeNotFound)
	disabledResp, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
		ProjectId: projectID, Id: link.GetId(), Enabled: boolPtr(false), IsDefault: boolPtr(false),
	}))
	if err != nil || disabledResp.Msg.GetEnvironment().GetEnabled() || disabledResp.Msg.GetEnvironment().GetIsDefault() {
		t.Fatalf("disable env link = %+v err=%v", disabledResp, err)
	}
	requireCode(t, func() error {
		_, err := viewer.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(), SortOrder: int32Ptr(2),
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
			ProjectId: privateID, Id: link.GetId(), SortOrder: int32Ptr(2),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.project.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
			ProjectId: projectID, Id: "cccccccc-cccc-cccc-cccc-cccccccccccc",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := viewer.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
			ProjectId: projectID, EnvironmentId: envPublic,
		}))
		return err
	}(), connect.CodePermissionDenied)

	// Personal project environment scope.
	personalResp, err := personal.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Name: "Personal Envs API", Slug: strPtr("envs-api-personal"),
	}))
	if err != nil {
		t.Fatalf("create personal envs project: %v", err)
	}
	personalID := personalResp.Msg.GetProject().GetId()
	personalLink, err := personal.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
		ProjectId: personalID, EnvironmentId: envPersonal,
	}))
	if err != nil || personalLink.Msg.GetEnvironment().GetWorkspaceId() != "" {
		t.Fatalf("personal env link = %+v err=%v", personalLink, err)
	}
	requireCode(t, func() error {
		_, err := personal.project.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
			ProjectId: personalID, EnvironmentId: envPublic,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.project.ListProjectEnvironments(ctx, connect.NewRequest(&workspacev1.ListProjectEnvironmentsRequest{
			ProjectId: personalID,
		}))
		return err
	}(), connect.CodeNotFound)

	// Remove links: permission/isolation/missing semantics; environment rows stay.
	requireCode(t, func() error {
		_, err := viewer.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
			ProjectId: projectID, Id: "cccccccc-cccc-cccc-cccc-cccccccccccc",
		}))
		return err
	}(), connect.CodeNotFound)
	removeResp, err := owner.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
		ProjectId: projectID, Id: link.GetId(),
	}))
	if err != nil || !removeResp.Msg.GetRemoved() ||
		removeResp.Msg.GetProjectId() != projectID || removeResp.Msg.GetId() != link.GetId() {
		t.Fatalf("remove env link = %+v err=%v", removeResp, err)
	}
	if got := countRows(t, "environments", "id = $1::uuid", envPublic); got != 1 {
		t.Fatalf("environment row should remain after unlink: %d", got)
	}
	requireCode(t, func() error {
		_, err := owner.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
			ProjectId: projectID, Id: link.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	if removeResp, err := member.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
		ProjectId: projectID, Id: thirdResp.Msg.GetEnvironment().GetId(),
	})); err != nil || !removeResp.Msg.GetRemoved() {
		t.Fatalf("member remove third link = %+v err=%v", removeResp, err)
	}
	if removeResp, err := personal.project.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
		ProjectId: personalID, Id: personalLink.Msg.GetEnvironment().GetId(),
	})); err != nil || !removeResp.Msg.GetRemoved() {
		t.Fatalf("personal remove env link = %+v err=%v", removeResp, err)
	}
	if got := countRows(t, "project_environments", "project_id = $1", projectID); got != 2 {
		t.Fatalf("remaining project env links = %d, want 2", got)
	}
}
