package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestProjectServicePGCreateReadListUpdateStatusDelete(t *testing.T) {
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
	insertProjectAgent(t, "agt_api123456789", "owner", "ws1", "public")

	ctx := projectTestContext(t)
	owner := startProjectServer(t, testDB, testActor(t, "owner", "ws1"))
	member := startProjectServer(t, testDB, testActor(t, "member", "ws1"))
	admin := startProjectServer(t, testDB, testActor(t, "admin", "ws1"))
	viewer := startProjectServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectServer(t, testDB, testActor(t, "owner", ""))

	// Request validation returns InvalidArgument before touching the database.
	invalidCreate := []*workspacev1.CreateProjectRequest{
		{Name: " "},
		{Name: "Bad slug", Slug: strPtr("Bad Slug")},
		{Name: "Bad id", Id: strPtr("prj_short")},
		{Name: "Bad identifier", Identifier: strPtr("ab")},
		{Name: "Bad visibility", Visibility: workspacev1.ProjectVisibility(99)},
	}
	for _, req := range invalidCreate {
		requireCode(t, func() error {
			_, err := owner.project.CreateProject(ctx, connect.NewRequest(req))
			return err
		}(), connect.CodeInvalidArgument)
	}
	requireCode(t, func() error {
		_, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
			Name: "Missing coordinator", CoordinatorAgentId: strPtr("agt_missing_agent"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := viewer.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{Name: "Viewer"}))
		return err
	}(), connect.CodePermissionDenied)

	// Owner creates the main public project.
	createResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id:                 strPtr("prj_Api123456789"),
		Name:               "Alpha API",
		Slug:               strPtr("alpha-api"),
		Description:        strPtr("api description"),
		Avatar:             strPtr("avatar-api"),
		Identifier:         strPtr(" lobe "),
		Visibility:         workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PUBLIC,
		CoordinatorAgentId: strPtr("agt_api123456789"),
	}))
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	alpha := createResp.Msg.GetProject()
	if alpha.GetId() != "prj_Api123456789" || alpha.GetName() != "Alpha API" ||
		alpha.GetSlug() != "alpha-api" || alpha.GetDescription() != "api description" ||
		alpha.GetAvatar() != "avatar-api" || alpha.GetIdentifier() != "LOBE" ||
		alpha.GetStatus() != workspacev1.ProjectStatus_PROJECT_STATUS_BACKLOG ||
		alpha.GetUserId() != "owner" || alpha.GetWorkspaceId() != "ws1" ||
		alpha.GetVisibility() != workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PUBLIC ||
		alpha.GetCoordinatorAgentId() != "agt_api123456789" ||
		alpha.GetCreatedAt() == nil || alpha.GetUpdatedAt() == nil || alpha.GetAccessedAt() == nil {
		t.Fatalf("created project = %+v", alpha)
	}
	// Generated id and slug defaults.
	generatedResp, err := member.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Name: "Generated",
	}))
	if err != nil || generatedResp.Msg.GetProject().GetId() == "" {
		t.Fatalf("member create generated project: %+v err=%v", generatedResp, err)
	}
	generated := generatedResp.Msg.GetProject()
	if !strings.HasPrefix(generated.GetId(), "prj_") || len(generated.GetId()) != 16 ||
		generated.GetSlug() == "" || generated.GetUserId() != "member" ||
		generated.GetVisibility() != workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PUBLIC {
		t.Fatalf("generated project = %+v", generated)
	}
	// Duplicate slug / identifier conflict codes.
	requireCode(t, func() error {
		_, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
			Name: "Duplicate Slug", Slug: strPtr("alpha-api"),
		}))
		return err
	}(), connect.CodeAlreadyExists)
	requireCode(t, func() error {
		_, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
			Name: "Duplicate Identifier", Identifier: strPtr("lobe"),
		}))
		return err
	}(), connect.CodeAlreadyExists)
	requireCode(t, func() error {
		_, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
			Id: strPtr("prj_Api123456789"), Name: "Duplicate Id",
		}))
		return err
	}(), connect.CodeAlreadyExists)

	// Private project and completed project fixtures.
	privateResp, err := owner.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Id:         strPtr("prj_ApiPriv12345"),
		Name:       "Private API",
		Slug:       strPtr("private-api"),
		Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private project: %v", err)
	}
	privateID := privateResp.Msg.GetProject().GetId()
	insertCompletedProjectRow(t, "prj_ApiComp12345", "api-completed", "Completed API", "owner", "ws1")

	// Availability check.
	availableResp, err := owner.project.CheckProjectIdentifierAvailable(ctx, connect.NewRequest(
		&workspacev1.CheckProjectIdentifierAvailableRequest{Identifier: "lobe"},
	))
	if err != nil || availableResp.Msg.GetAvailable() {
		t.Fatalf("identifier available = %+v err=%v", availableResp, err)
	}
	excludeResp, err := owner.project.CheckProjectIdentifierAvailable(ctx, connect.NewRequest(
		&workspacev1.CheckProjectIdentifierAvailableRequest{Identifier: "lobe", ExcludeProjectId: alpha.GetId()},
	))
	if err != nil || !excludeResp.Msg.GetAvailable() {
		t.Fatalf("identifier available excluding self = %+v err=%v", excludeResp, err)
	}
	requireCode(t, func() error {
		_, err := owner.project.CheckProjectIdentifierAvailable(ctx, connect.NewRequest(
			&workspacev1.CheckProjectIdentifierAvailableRequest{Identifier: "a"},
		))
		return err
	}(), connect.CodeInvalidArgument)
	personalAvail, err := personal.project.CheckProjectIdentifierAvailable(ctx, connect.NewRequest(
		&workspacev1.CheckProjectIdentifierAvailableRequest{Identifier: "lobe"},
	))
	if err != nil || !personalAvail.Msg.GetAvailable() {
		t.Fatalf("personal identifier available = %+v err=%v", personalAvail, err)
	}

	// Get by id, slug and case-insensitive identifier.
	for _, reference := range []string{alpha.GetId(), "alpha-api", "lobe"} {
		getResp, err := member.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: reference}))
		if err != nil || getResp.Msg.GetProject().GetId() != alpha.GetId() {
			t.Fatalf("GetProject(%q) = %+v err=%v", reference, getResp, err)
		}
	}
	requireCode(t, func() error {
		_, err := member.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: "private-api"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: alpha.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: ""}))
		return err
	}(), connect.CodeInvalidArgument)

	// List with visibility/order/pagination/status filtering and invalid args.
	listed, err := member.project.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{}))
	if err != nil {
		t.Fatalf("member list projects: %v", err)
	}
	if len(listed.Msg.GetItems()) != 3 {
		t.Fatalf("member list items = %+v", listed.Msg.GetItems())
	}
	for _, item := range listed.Msg.GetItems() {
		if item.GetId() == privateID {
			t.Fatalf("member list leaked private project: %+v", item)
		}
	}
	viewerList, err := viewer.project.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{}))
	if err != nil || len(viewerList.Msg.GetItems()) != 3 {
		t.Fatalf("viewer list = %+v err=%v", viewerList, err)
	}
	page, err := owner.project.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{
		Limit: 1, Offset: 1,
	}))
	if err != nil || len(page.Msg.GetItems()) != 1 {
		t.Fatalf("owner page = %+v err=%v", page, err)
	}
	filtered, err := owner.project.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{
		Statuses: []workspacev1.ProjectStatus{workspacev1.ProjectStatus_PROJECT_STATUS_COMPLETED},
	}))
	if err != nil || len(filtered.Msg.GetItems()) != 1 || filtered.Msg.GetItems()[0].GetId() != "prj_ApiComp12345" {
		t.Fatalf("status filtered list = %+v err=%v", filtered, err)
	}
	for _, req := range []*workspacev1.ListProjectsRequest{
		{Limit: 101},
		{Limit: -1},
		{Offset: -1},
		{Statuses: []workspacev1.ProjectStatus{workspacev1.ProjectStatus_PROJECT_STATUS_UNSPECIFIED}},
		{Statuses: []workspacev1.ProjectStatus{workspacev1.ProjectStatus(99)}},
	} {
		requireCode(t, func() error {
			_, err := owner.project.ListProjects(ctx, connect.NewRequest(req))
			return err
		}(), connect.CodeInvalidArgument)
	}
	outsiderList, err := outsider.project.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{}))
	if err != nil || len(outsiderList.Msg.GetItems()) != 0 {
		t.Fatalf("outsider list = %+v err=%v", outsiderList, err)
	}
	if got, err := admin.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: alpha.GetId()})); err != nil || got.Msg.GetProject().GetId() != alpha.GetId() {
		t.Fatalf("admin get project = %+v err=%v", got, err)
	}

	// UpdateProject: member edits public visible project, but only creator changes visibility.
	updatedResp, err := member.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
		Id:          alpha.GetId(),
		Name:        strPtr("Alpha Edited"),
		Slug:        &workspacev1.NullableString{Value: strPtr("alpha-edited")},
		Description: &workspacev1.NullableString{}, // clear to NULL
		Avatar:      &workspacev1.NullableString{Value: strPtr("avatar-v2")},
	}))
	if err != nil {
		t.Fatalf("member update project: %v", err)
	}
	edited := updatedResp.Msg.GetProject()
	if edited.GetName() != "Alpha Edited" || edited.GetSlug() != "alpha-edited" ||
		edited.GetDescription() != "" || edited.GetAvatar() != "avatar-v2" {
		t.Fatalf("updated project = %+v", edited)
	}
	requireCode(t, func() error {
		_, err := member.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
			Id:         alpha.GetId(),
			Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE.Enum(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	visUpdated, err := owner.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
		Id:         alpha.GetId(),
		Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE.Enum(),
	}))
	if err != nil || visUpdated.Msg.GetProject().GetVisibility() != workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PRIVATE {
		t.Fatalf("owner visibility update = %+v err=%v", visUpdated, err)
	}
	// Make it public again for member access.
	if _, err := owner.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
		Id:         alpha.GetId(),
		Visibility: workspacev1.ProjectVisibility_PROJECT_VISIBILITY_PUBLIC.Enum(),
	})); err != nil {
		t.Fatalf("restore visibility: %v", err)
	}
	requireCode(t, func() error {
		_, err := viewer.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
			Id: alpha.GetId(), Name: strPtr("Viewer Edit"),
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := member.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
			Id: privateID, Name: strPtr("Hidden Edit"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
			Id: alpha.GetId(), Slug: &workspacev1.NullableString{Value: strPtr("Bad Slug")},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
			Id: alpha.GetId(), Name: strPtr(" "),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := owner.project.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
			Id: alpha.GetId(), Visibility: workspacev1.ProjectVisibility(99).Enum(),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// UpdateProjectStatus transitions and guards.
	activeResp, err := member.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
		Id: alpha.GetId(), Status: workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE,
	}))
	if err != nil || activeResp.Msg.GetProject().GetStatus() != workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE ||
		activeResp.Msg.GetProject().GetStartedAt() == nil {
		t.Fatalf("activate project = %+v err=%v", activeResp, err)
	}
	archivedResp, err := owner.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
		Id: alpha.GetId(), Status: workspacev1.ProjectStatus_PROJECT_STATUS_ARCHIVED,
	}))
	if err != nil || archivedResp.Msg.GetProject().GetArchivedAt() == nil {
		t.Fatalf("archive project = %+v err=%v", archivedResp, err)
	}
	reopenedResp, err := owner.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
		Id: alpha.GetId(), Status: workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE,
	}))
	if err != nil || reopenedResp.Msg.GetProject().GetArchivedAt() != nil {
		t.Fatalf("reopen archive project = %+v err=%v", reopenedResp, err)
	}
	for _, status := range []workspacev1.ProjectStatus{
		workspacev1.ProjectStatus_PROJECT_STATUS_UNSPECIFIED,
		workspacev1.ProjectStatus_PROJECT_STATUS_REVIEWING,
		workspacev1.ProjectStatus_PROJECT_STATUS_COMPLETED,
	} {
		requireCode(t, func() error {
			_, err := owner.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
				Id: alpha.GetId(), Status: status,
			}))
			return err
		}(), connect.CodeInvalidArgument)
	}
	requireCode(t, func() error {
		_, err := owner.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
			Id: "prj_ApiComp12345", Status: workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	completedArchive, err := owner.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
		Id: "prj_ApiComp12345", Status: workspacev1.ProjectStatus_PROJECT_STATUS_ARCHIVED,
	}))
	if err != nil || completedArchive.Msg.GetProject().GetStatus() != workspacev1.ProjectStatus_PROJECT_STATUS_ARCHIVED {
		t.Fatalf("archive completed project = %+v err=%v", completedArchive, err)
	}
	requireCode(t, func() error {
		_, err := viewer.project.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
			Id: alpha.GetId(), Status: workspacev1.ProjectStatus_PROJECT_STATUS_PAUSED,
		}))
		return err
	}(), connect.CodePermissionDenied)

	// Personal scope isolation.
	personalCreate, err := personal.project.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
		Name: "Personal API", Slug: strPtr("personal-api"), Identifier: strPtr("LOBE"),
	}))
	if err != nil || personalCreate.Msg.GetProject().GetWorkspaceId() != "" {
		t.Fatalf("personal create = %+v err=%v", personalCreate, err)
	}
	personalID := personalCreate.Msg.GetProject().GetId()
	if _, err := owner.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: personalID})); err == nil {
		t.Fatal("workspace project read should not see personal project")
	}
	if _, err := personal.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: alpha.GetId()})); err == nil {
		t.Fatal("personal read should not see workspace project")
	}
	personalList, err := personal.project.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{}))
	if err != nil || len(personalList.Msg.GetItems()) != 1 || personalList.Msg.GetItems()[0].GetId() != personalID {
		t.Fatalf("personal list = %+v err=%v", personalList, err)
	}

	// DeleteProject permissions, cascade and idempotency errors.
	requireCode(t, func() error {
		_, err := viewer.project.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: generated.GetId()}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.project.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: generated.GetId()}))
		return err
	}(), connect.CodeNotFound)
	deleteResp, err := member.project.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: generated.GetId()}))
	if err != nil || !deleteResp.Msg.GetDeleted() || deleteResp.Msg.GetProjectId() != generated.GetId() {
		t.Fatalf("delete project = %+v err=%v", deleteResp, err)
	}
	requireCode(t, func() error {
		_, err := member.project.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: generated.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.project.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: generated.GetId()}))
		return err
	}(), connect.CodeNotFound)
	// Personal delete by owner works.
	if resp, err := personal.project.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: personalID})); err != nil || !resp.Msg.GetDeleted() {
		t.Fatalf("personal delete = %+v err=%v", resp, err)
	}
}
