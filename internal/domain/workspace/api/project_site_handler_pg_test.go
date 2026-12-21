package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestProjectSiteHandlerPGCreateListUpdateTouchDelete(t *testing.T) {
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

	insertProjectOpsProject(t, "prj_api_site", &ws1, "owner", "public", "active", nil)
	insertProjectOpsProject(t, "prj_api_site_priv", &ws1, "owner", "private", "active", nil)
	insertProjectOpsProject(t, "prj_api_site_personal", nil, "owner", "public", "active", nil)

	const (
		acceptanceSite   = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		acceptanceOther  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		acceptanceOtherW = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		acceptanceTask   = "dddddddd-dddd-dddd-dddd-dddddddddddd"
		siteID           = "psite_SiteApi12345"
	)
	insertProjectOpsAcceptance(t, acceptanceSite, "member", &ws1,
		strPtr("prj_api_site"), "public", "site", siteID)
	insertProjectOpsAcceptance(t, acceptanceOther, "owner", &ws1,
		strPtr("prj_api_site_priv"), "public", "site", "psite_OtherProj01")
	insertProjectOpsAcceptance(t, acceptanceOtherW, "outsider", strPtr("ws2"),
		strPtr("prj_api_site"), "public", "site", "psite_OtherProf01")
	insertProjectOpsAcceptance(t, acceptanceTask, "owner", &ws1,
		strPtr("prj_api_site"), "public", "task", "task-1")

	ctx := projectTestContext(t)
	owner := startProjectOpsServer(t, testDB, testActor(t, "owner", "ws1"))
	admin := startProjectOpsServer(t, testDB, testActor(t, "admin", "ws1"))
	member := startProjectOpsServer(t, testDB, testActor(t, "member", "ws1"))
	viewer := startProjectOpsServer(t, testDB, testActor(t, "viewer", "ws1"))
	outsider := startProjectOpsServer(t, testDB, testActor(t, "outsider", "ws2"))
	personal := startProjectOpsServer(t, testDB, testActor(t, "owner", ""))

	created, err := member.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			Id:           strPtr(siteID),
			ProjectId:    "prj_api_site",
			Name:         "  Marketing site  ",
			Origins:      []string{"HTTPS://Fieldnotes.App/", "https://fieldnotes.app", "https://*.fieldnotes.app"},
			AcceptanceId: strPtr(acceptanceSite),
		}))
	if err != nil {
		t.Fatalf("CreateProjectSite: %v", err)
	}
	site := created.Msg.GetSite()
	if site.GetId() != siteID || site.GetProjectId() != "prj_api_site" ||
		site.GetWorkspaceId() != "ws1" || site.GetCreatedByUserId() != "member" ||
		site.GetName() != "Marketing site" ||
		strings.Join(site.GetOrigins(), ",") !=
			"https://fieldnotes.app,https://*.fieldnotes.app" ||
		site.GetAcceptanceId() != acceptanceSite ||
		site.GetLastSeenAt() != nil ||
		site.GetAccessedAt() == nil || site.GetCreatedAt() == nil ||
		site.GetUpdatedAt() == nil {
		t.Fatalf("created site = %+v", site)
	}

	// Validation errors preserve the invalid origin index and reason.
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Name:      "Bad origins",
			Origins:   []string{"https://fieldnotes.app", "https://*.vercel.app"},
		}))
	connectErr := requireCode(t, err, connect.CodeInvalidArgument)
	if connectErr.Message() != "invalidOrigin:1:sharedHostWildcard" {
		t.Fatalf("invalid origin message = %q", connectErr.Message())
	}
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Name:      " ",
			Origins:   []string{"https://fieldnotes.app"},
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Name:      "No origins",
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Name:      "Too many",
			Origins:   make([]string, 21),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			Id:        strPtr("bad-id"),
			ProjectId: "prj_api_site",
			Name:      "Bad id",
			Origins:   []string{"https://fieldnotes.app"},
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId:    "prj_api_site",
			Name:         "Cross workspace acceptance",
			Origins:      []string{"https://fieldnotes.app"},
			AcceptanceId: strPtr(acceptanceOtherW),
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId:    "prj_api_site",
			Name:         "Other project acceptance",
			Origins:      []string{"https://fieldnotes.app"},
			AcceptanceId: strPtr(acceptanceOther),
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Permission and scope gates.
	_, err = viewer.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Name:      "Viewer site",
			Origins:   []string{"https://viewer.fieldnotes.app"},
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = admin.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site_priv",
			Name:      "Private site",
			Origins:   []string{"https://private.fieldnotes.app"},
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Name:      "Outsider site",
			Origins:   []string{"https://outsider.fieldnotes.app"},
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Create a second site for list ordering/filtering.
	second, err := admin.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			Id:        strPtr("psite_SecondApi123"),
			ProjectId: "prj_api_site",
			Name:      "Docs portal",
			Origins:   []string{"https://docs.fieldnotes.app"},
		}))
	if err != nil {
		t.Fatalf("create second site: %v", err)
	}
	if second.Msg.GetSite().GetId() != "psite_SecondApi123" ||
		second.Msg.GetSite().GetCreatedByUserId() != "admin" {
		t.Fatalf("second site = %+v", second.Msg.GetSite())
	}

	list, err := viewer.site.ListProjectSites(ctx,
		connect.NewRequest(&workspacev1.ListProjectSitesRequest{
			ProjectId: "prj_api_site",
		}))
	if err != nil || list.Msg.GetTotal() != 2 || len(list.Msg.GetItems()) != 2 ||
		list.Msg.GetItems()[0].GetId() != siteID ||
		list.Msg.GetItems()[1].GetId() != "psite_SecondApi123" {
		t.Fatalf("ListProjectSites = %+v err=%v", list, err)
	}
	searched, err := viewer.site.ListProjectSites(ctx,
		connect.NewRequest(&workspacev1.ListProjectSitesRequest{
			ProjectId: "prj_api_site",
			Search:    strPtr("DOCS"),
		}))
	if err != nil || searched.Msg.GetTotal() != 1 ||
		searched.Msg.GetItems()[0].GetId() != "psite_SecondApi123" {
		t.Fatalf("searched sites = %+v err=%v", searched, err)
	}
	byAcceptance, err := viewer.site.ListProjectSites(ctx,
		connect.NewRequest(&workspacev1.ListProjectSitesRequest{
			ProjectId:    "prj_api_site",
			AcceptanceId: strPtr(acceptanceSite),
		}))
	if err != nil || byAcceptance.Msg.GetTotal() != 1 ||
		byAcceptance.Msg.GetItems()[0].GetId() != siteID {
		t.Fatalf("acceptance sites = %+v err=%v", byAcceptance, err)
	}
	paged, err := viewer.site.ListProjectSites(ctx,
		connect.NewRequest(&workspacev1.ListProjectSitesRequest{
			ProjectId: "prj_api_site",
			Limit:     1,
			Offset:    1,
		}))
	if err != nil || paged.Msg.GetTotal() != 2 || len(paged.Msg.GetItems()) != 1 ||
		paged.Msg.GetItems()[0].GetId() != "psite_SecondApi123" {
		t.Fatalf("paged sites = %+v err=%v", paged, err)
	}
	_, err = viewer.site.ListProjectSites(ctx,
		connect.NewRequest(&workspacev1.ListProjectSitesRequest{
			ProjectId: "prj_api_site",
			Limit:     101,
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.site.ListProjectSites(ctx,
		connect.NewRequest(&workspacev1.ListProjectSitesRequest{ProjectId: "prj_api_site"}))
	requireCode(t, err, connect.CodeNotFound)

	// Get and update, including nullable acceptance clearing/setting.
	got, err := viewer.site.GetProjectSite(ctx,
		connect.NewRequest(&workspacev1.GetProjectSiteRequest{
			ProjectId: "prj_api_site", Id: siteID,
		}))
	if err != nil || got.Msg.GetSite().GetId() != siteID {
		t.Fatalf("GetProjectSite = %+v err=%v", got, err)
	}
	_, err = owner.site.GetProjectSite(ctx,
		connect.NewRequest(&workspacev1.GetProjectSiteRequest{
			ProjectId: "prj_api_site_priv", Id: siteID,
		}))
	requireCode(t, err, connect.CodeNotFound)
	updated, err := member.site.UpdateProjectSite(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Id:        siteID,
			Name:      strPtr("  Landing pages  "),
			Origins: &workspacev1.ProjectSiteOriginsPatch{
				Origins: []string{"https://www.fieldnotes.app/"},
			},
			AcceptanceId: &workspacev1.NullableString{},
		}))
	if err != nil {
		t.Fatalf("UpdateProjectSite: %v", err)
	}
	if updated.Msg.GetSite().GetName() != "Landing pages" ||
		strings.Join(updated.Msg.GetSite().GetOrigins(), ",") !=
			"https://www.fieldnotes.app" ||
		updated.Msg.GetSite().GetAcceptanceId() != "" {
		t.Fatalf("updated site = %+v", updated.Msg.GetSite())
	}
	restored, err := member.site.UpdateProjectSite(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Id:        siteID,
			AcceptanceId: &workspacev1.NullableString{
				Value: strPtr(acceptanceSite),
			},
		}))
	if err != nil || restored.Msg.GetSite().GetAcceptanceId() != acceptanceSite {
		t.Fatalf("restore acceptance = %+v err=%v", restored, err)
	}
	_, err = member.site.UpdateProjectSite(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectSiteRequest{
			ProjectId: "prj_api_site",
			Id:        siteID,
			Origins:   &workspacev1.ProjectSiteOriginsPatch{},
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = viewer.site.UpdateProjectSite(ctx,
		connect.NewRequest(&workspacev1.UpdateProjectSiteRequest{
			ProjectId: "prj_api_site", Id: siteID, Name: strPtr("Viewer"),
		}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Touch is idempotent inside the one-hour window.
	touched, err := member.site.TouchProjectSite(ctx,
		connect.NewRequest(&workspacev1.TouchProjectSiteRequest{
			ProjectId: "prj_api_site", Id: siteID,
		}))
	if err != nil || !touched.Msg.GetUpdated() ||
		touched.Msg.GetSite().GetLastSeenAt() == nil {
		t.Fatalf("TouchProjectSite = %+v err=%v", touched, err)
	}
	again, err := member.site.TouchProjectSite(ctx,
		connect.NewRequest(&workspacev1.TouchProjectSiteRequest{
			ProjectId: "prj_api_site", Id: siteID,
		}))
	if err != nil || again.Msg.GetUpdated() ||
		again.Msg.GetSite().GetLastSeenAt().AsTime() !=
			touched.Msg.GetSite().GetLastSeenAt().AsTime() {
		t.Fatalf("second TouchProjectSite = %+v err=%v", again, err)
	}
	_, err = viewer.site.TouchProjectSite(ctx,
		connect.NewRequest(&workspacev1.TouchProjectSiteRequest{
			ProjectId: "prj_api_site", Id: siteID,
		}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Personal scope.
	personalSite, err := personal.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId: "prj_api_site_personal",
			Name:      "Personal site",
			Origins:   []string{"http://localhost:3000"},
		}))
	if err != nil || personalSite.Msg.GetSite().GetWorkspaceId() != "" {
		t.Fatalf("personal site = %+v err=%v", personalSite, err)
	}
	_, err = owner.site.GetProjectSite(ctx,
		connect.NewRequest(&workspacev1.GetProjectSiteRequest{
			ProjectId: "prj_api_site_personal",
			Id:        personalSite.Msg.GetSite().GetId(),
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete removes the site and its own linked acceptance/reviews.
	execSQL(t, `
		INSERT INTO acceptance_reviews (site_id, project_id, workspace_id, status)
		VALUES ($1, $2, $3, 'draft')`, siteID, "prj_api_site", "ws1")
	deleted, err := member.site.DeleteProjectSite(ctx,
		connect.NewRequest(&workspacev1.DeleteProjectSiteRequest{
			ProjectId: "prj_api_site", Id: siteID,
		}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteProjectSite = %+v err=%v", deleted, err)
	}
	if got := countRows(t, "project_sites", "id = $1", siteID); got != 0 {
		t.Fatalf("site rows after delete = %d", got)
	}
	if got := countRows(t, "acceptances", "id = $1::uuid", acceptanceSite); got != 0 {
		t.Fatalf("site acceptance after delete = %d", got)
	}
	if got := countRows(t, "acceptance_reviews", "site_id = $1", siteID); got != 0 {
		t.Fatalf("site acceptance reviews after delete = %d", got)
	}
	_, err = viewer.site.DeleteProjectSite(ctx,
		connect.NewRequest(&workspacev1.DeleteProjectSiteRequest{
			ProjectId: "prj_api_site", Id: "psite_SecondApi123",
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = owner.site.DeleteProjectSite(ctx,
		connect.NewRequest(&workspacev1.DeleteProjectSiteRequest{
			ProjectId: "prj_api_site", Id: "psite_Missing12345",
		}))
	requireCode(t, err, connect.CodeNotFound)

	// Non-site acceptance links survive site deletion.
	taskSite, err := owner.site.CreateProjectSite(ctx,
		connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
			ProjectId:    "prj_api_site",
			Name:         "Task linked",
			Origins:      []string{"https://task.fieldnotes.app"},
			AcceptanceId: strPtr(acceptanceTask),
		}))
	if err != nil {
		t.Fatalf("create task-linked site: %v", err)
	}
	if _, err := owner.site.DeleteProjectSite(ctx,
		connect.NewRequest(&workspacev1.DeleteProjectSiteRequest{
			ProjectId: "prj_api_site", Id: taskSite.Msg.GetSite().GetId(),
		})); err != nil {
		t.Fatalf("delete task-linked site: %v", err)
	}
	if got := countRows(t, "acceptances", "id = $1::uuid", acceptanceTask); got != 1 {
		t.Fatalf("task acceptance after delete = %d, want 1", got)
	}
}
