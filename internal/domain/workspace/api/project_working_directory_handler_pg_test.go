package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestProjectWorkingDirectoryServicePGCreateReadUpdateDelete(t *testing.T) {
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
		dPublic     = "11111111-1111-1111-1111-111111111111"
		dMemberPriv = "22222222-2222-2222-2222-222222222222"
		dOtherWs    = "33333333-3333-3333-3333-333333333333"
		dPersonal   = "44444444-4444-4444-4444-444444444444"
	)
	insertProjectDevice(t, dPublic, "owner", "ws1", "public")
	insertProjectDevice(t, dMemberPriv, "member", "ws1", "private")
	insertProjectDevice(t, dOtherWs, "outsider", "ws2", "public")
	insertProjectDevice(t, dPersonal, "owner", "", "private")

	ctx := projectTestContext(t)
	owner := startProjectServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectServer(t, testDB, testActor(t, "owner", ""))

	projectResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_DirApi123456"), Name: "Dir API", Slug: strPtr("dir-api"),
	}))
	if err != nil {
		t.Fatalf("create dirs project: %v", err)
	}
	projectID := projectResp.Msg.GetProject().GetId()
	privateResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id: strPtr("prj_DirApiPriv01"), Name: "Private Dir API",
		Slug:       strPtr("dir-api-private"),
		Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private dirs project: %v", err)
	}
	privateID := privateResp.Msg.GetProject().GetId()

	emptyList, err := owner.directory.ListProjectWorkingDirectories(ctx, connect.NewRequest(
		&workspacev1.ListProjectWorkingDirectoriesRequest{ProjectId: projectID},
	))
	if err != nil || len(emptyList.Msg.GetItems()) != 0 {
		t.Fatalf("empty directory list = %+v err=%v", emptyList, err)
	}

	// Create by workspace member on public project.
	createResp, err := member.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.CreateProjectWorkingDirectoryRequest{
			ProjectId:  projectID,
			DeviceId:   strPtr(dPublic),
			Path:       "/code/app",
			Name:       "app",
			Permission: workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_ONLY,
			IsPrimary:  boolPtr(true),
			SortOrder:  int32Ptr(3),
		},
	))
	if err != nil {
		t.Fatalf("member create directory: %v", err)
	}
	app := createResp.Msg.GetDirectory()
	if app.GetId() == "" || app.GetProjectId() != projectID || app.GetDeviceId() != dPublic ||
		app.GetWorkspaceId() != "ws1" || app.GetAddedByUserId() != "member" ||
		app.GetPath() != "/code/app" || app.GetName() != "app" ||
		app.GetPermission() != workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_ONLY ||
		!app.GetIsPrimary() || app.GetSortOrder() != 3 ||
		app.GetAccessedAt() == nil || app.GetCreatedAt() == nil || app.GetUpdatedAt() == nil {
		t.Fatalf("created directory = %+v", app)
	}
	// Duplicate location conflicts.
	requireCode(t, func() error {
		_, err := member.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{
				ProjectId: projectID, DeviceId: strPtr(dPublic), Path: "/code/app", Name: "dup",
			},
		))
		return err
	}(), connect.CodeAlreadyExists)
	// Second primary clears the first.
	secondResp, err := member.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.CreateProjectWorkingDirectoryRequest{
			ProjectId: projectID, DeviceId: strPtr(dMemberPriv), Path: "/work/data", Name: "data",
			IsPrimary: boolPtr(true), SortOrder: int32Ptr(5),
		},
	))
	if err != nil || !secondResp.Msg.GetDirectory().GetIsPrimary() {
		t.Fatalf("create second primary = %+v err=%v", secondResp, err)
	}
	second := secondResp.Msg.GetDirectory()
	firstAfter, err := member.directory.GetProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.GetProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId()},
	))
	if err != nil || firstAfter.Msg.GetDirectory().GetIsPrimary() || firstAfter.Msg.GetDirectory().GetPermission() !=
		workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_ONLY {
		t.Fatalf("first after second primary = %+v err=%v", firstAfter, err)
	}

	// Create validation and scope.
	requireCode(t, func() error {
		_, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{ProjectId: projectID, Path: " ", Name: "x"},
		))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{ProjectId: projectID, Path: "/x", Name: " "},
		))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{ProjectId: projectID, Path: "/x", Name: strings.Repeat("a", 256)},
		))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{
				ProjectId: projectID, Path: "/x", Name: "x",
				Permission: workspacev1.ProjectWorkingDirectoryPermission(99),
			},
		))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{
				ProjectId: projectID, DeviceId: strPtr("not-a-uuid"), Path: "/x", Name: "x",
			},
		))
		return err
	}(), connect.CodeInvalidArgument)
	for _, deviceID := range []string{dOtherWs, dMemberPriv, dPersonal} {
		requireCode(t, func() error {
			_, err := owner.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
				&workspacev1.CreateProjectWorkingDirectoryRequest{
					ProjectId: projectID, DeviceId: strPtr(deviceID), Path: "/code/bad-" + deviceID, Name: "bad",
				},
			))
			return err
		}(), connect.CodeNotFound)
	}
	requireCode(t, func() error {
		_, err := viewer.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{ProjectId: projectID, Path: "/code/viewer", Name: "viewer"},
		))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := member.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{ProjectId: privateID, Path: "/code/private", Name: "private"},
		))
		return err
	}(), connect.CodeNotFound)

	// Get and isolation.
	requireCode(t, func() error {
		_, err := outsider.directory.GetProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.GetProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId()},
		))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.directory.GetProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.GetProjectWorkingDirectoryRequest{ProjectId: projectID, Id: "cccccccc-cccc-cccc-cccc-cccccccccccc"},
		))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.directory.GetProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.GetProjectWorkingDirectoryRequest{ProjectId: projectID, Id: "not-a-uuid"},
		))
		return err
	}(), connect.CodeInvalidArgument)

	// Update patches, primary switch, clear device, conflicts and validation.
	updateResp, err := member.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectWorkingDirectoryRequest{
			ProjectId:  projectID,
			Id:         app.GetId(),
			DeviceId:   &workspacev1.NullableString{},
			Path:       strPtr("/code/app-v2"),
			Name:       strPtr("app-v2"),
			Permission: workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_WRITE.Enum(),
			IsPrimary:  boolPtr(true),
			SortOrder:  int32Ptr(1),
		},
	))
	if err != nil {
		t.Fatalf("update directory: %v", err)
	}
	updatedApp := updateResp.Msg.GetDirectory()
	if updatedApp.GetDeviceId() != "" || updatedApp.GetPath() != "/code/app-v2" ||
		updatedApp.GetName() != "app-v2" ||
		updatedApp.GetPermission() != workspacev1.ProjectWorkingDirectoryPermission_PROJECT_WORKING_DIRECTORY_PERMISSION_READ_WRITE ||
		!updatedApp.GetIsPrimary() || updatedApp.GetSortOrder() != 1 {
		t.Fatalf("updated directory = %+v", updatedApp)
	}
	secondAfter, err := member.directory.GetProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.GetProjectWorkingDirectoryRequest{ProjectId: projectID, Id: second.GetId()},
	))
	if err != nil || secondAfter.Msg.GetDirectory().GetIsPrimary() {
		t.Fatalf("second primary after update = %+v err=%v", secondAfter, err)
	}
	// Reassign public device and duplicate path conflict.
	if _, err := member.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectWorkingDirectoryRequest{
			ProjectId: projectID, Id: app.GetId(),
			DeviceId: &workspacev1.NullableString{Value: strPtr(dPublic)},
			Path:     strPtr("/code/app"),
		},
	)); err != nil {
		t.Fatalf("reassign directory device: %v", err)
	}
	requireCode(t, func() error {
		_, err := member.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.UpdateProjectWorkingDirectoryRequest{
				ProjectId: projectID, Id: app.GetId(),
				DeviceId: &workspacev1.NullableString{Value: strPtr(dMemberPriv)},
				Path:     strPtr("/work/data"),
			},
		))
		return err
	}(), connect.CodeAlreadyExists)
	invalidUpdates := []*workspacev1.UpdateProjectWorkingDirectoryRequest{
		{ProjectId: projectID, Id: app.GetId(), Path: strPtr(" ")},
		{ProjectId: projectID, Id: app.GetId(), Name: strPtr(" ")},
		{ProjectId: projectID, Id: app.GetId(), Name: strPtr(strings.Repeat("a", 256))},
		{ProjectId: projectID, Id: app.GetId(), Permission: workspacev1.ProjectWorkingDirectoryPermission(99).Enum()},
		{ProjectId: projectID, Id: app.GetId(), DeviceId: &workspacev1.NullableString{Value: strPtr(" ")}},
		{ProjectId: projectID, Id: app.GetId(), DeviceId: &workspacev1.NullableString{Value: strPtr("not-a-uuid")}},
	}
	for _, req := range invalidUpdates {
		requireCode(t, func() error {
			_, err := member.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(req))
			return err
		}(), connect.CodeInvalidArgument)
	}
	for _, deviceID := range []string{dOtherWs, dMemberPriv} {
		requireCode(t, func() error {
			_, err := owner.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
				&workspacev1.UpdateProjectWorkingDirectoryRequest{
					ProjectId: projectID, Id: app.GetId(),
					DeviceId: &workspacev1.NullableString{Value: strPtr(deviceID)},
				},
			))
			return err
		}(), connect.CodeNotFound)
	}
	requireCode(t, func() error {
		_, err := viewer.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.UpdateProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId(), Name: strPtr("no")},
		))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := member.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.UpdateProjectWorkingDirectoryRequest{ProjectId: privateID, Id: app.GetId(), Name: strPtr("no")},
		))
		return err
	}(), connect.CodeNotFound)
	adminUpdate, err := admin.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId(), Name: strPtr("admin-edit")},
	))
	if err != nil || adminUpdate.Msg.GetDirectory().GetName() != "admin-edit" {
		t.Fatalf("admin directory update = %+v err=%v", adminUpdate, err)
	}
	requireCode(t, func() error {
		_, err := member.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.UpdateProjectWorkingDirectoryRequest{ProjectId: projectID, Id: "cccccccc-cccc-cccc-cccc-cccccccccccc"},
		))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.directory.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.UpdateProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId(), Name: strPtr("cross")},
		))
		return err
	}(), connect.CodeNotFound)

	// List ordering and cross-workspace.
	listResp, err := member.directory.ListProjectWorkingDirectories(ctx, connect.NewRequest(
		&workspacev1.ListProjectWorkingDirectoriesRequest{ProjectId: projectID},
	))
	if err != nil || len(listResp.Msg.GetItems()) != 2 {
		t.Fatalf("list directories = %+v err=%v", listResp, err)
	}
	if listResp.Msg.GetItems()[0].GetSortOrder() > listResp.Msg.GetItems()[1].GetSortOrder() {
		t.Fatalf("directory list not sorted: %+v", listResp.Msg.GetItems())
	}
	requireCode(t, func() error {
		_, err := outsider.directory.ListProjectWorkingDirectories(ctx, connect.NewRequest(
			&workspacev1.ListProjectWorkingDirectoriesRequest{ProjectId: projectID},
		))
		return err
	}(), connect.CodeNotFound)

	// Personal project directory scope.
	personalResp, err := personal.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Name: "Personal Dirs API", Slug: strPtr("dirs-api-personal"),
	}))
	if err != nil {
		t.Fatalf("create personal dirs project: %v", err)
	}
	personalID := personalResp.Msg.GetProject().GetId()
	personalDirResp, err := personal.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.CreateProjectWorkingDirectoryRequest{
			ProjectId: personalID, DeviceId: strPtr(dPersonal), Path: "/personal/app", Name: "personal",
		},
	))
	if err != nil || personalDirResp.Msg.GetDirectory().GetWorkspaceId() != "" ||
		personalDirResp.Msg.GetDirectory().GetDeviceId() != dPersonal {
		t.Fatalf("personal directory = %+v err=%v", personalDirResp, err)
	}
	requireCode(t, func() error {
		_, err := personal.directory.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.CreateProjectWorkingDirectoryRequest{
				ProjectId: personalID, DeviceId: strPtr(dPublic), Path: "/personal/bad", Name: "bad",
			},
		))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.directory.ListProjectWorkingDirectories(ctx, connect.NewRequest(
			&workspacev1.ListProjectWorkingDirectoriesRequest{ProjectId: personalID},
		))
		return err
	}(), connect.CodeNotFound)

	// Delete permissions/isolation and cascade via project delete.
	requireCode(t, func() error {
		_, err := viewer.directory.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId()},
		))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.directory.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId()},
		))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.directory.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: projectID, Id: "cccccccc-cccc-cccc-cccc-cccccccccccc"},
		))
		return err
	}(), connect.CodeNotFound)
	removeResp, err := member.directory.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId()},
	))
	if err != nil || !removeResp.Msg.GetDeleted() || removeResp.Msg.GetProjectId() != projectID || removeResp.Msg.GetId() != app.GetId() {
		t.Fatalf("delete directory = %+v err=%v", removeResp, err)
	}
	requireCode(t, func() error {
		_, err := member.directory.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
			&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: projectID, Id: app.GetId()},
		))
		return err
	}(), connect.CodeNotFound)
	// Project deletion cascades remaining directory rows.
	if _, err := owner.project.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: projectID})); err != nil {
		t.Fatalf("delete project with directory: %v", err)
	}
	requireCode(t, func() error {
		_, err := member.directory.ListProjectWorkingDirectories(ctx, connect.NewRequest(
			&workspacev1.ListProjectWorkingDirectoriesRequest{ProjectId: projectID},
		))
		return err
	}(), connect.CodeNotFound)
	if got := countRows(t, "project_working_directories", "project_id = $1", projectID); got != 0 {
		t.Fatalf("directories remaining after project delete = %d", got)
	}
	if removeResp, err := personal.directory.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
		&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: personalID, Id: personalDirResp.Msg.GetDirectory().GetId()},
	)); err != nil || !removeResp.Msg.GetDeleted() {
		t.Fatalf("personal delete directory = %+v err=%v", removeResp, err)
	}
}
