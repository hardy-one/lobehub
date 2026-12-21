package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectSiteStoreCRUDPaginationTouchAndIsolation(t *testing.T) {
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

	seedProjectOpsProject(t, "prj_ops_site", &ws1, "owner", "public", "active", nil)
	seedProjectOpsProject(t, "prj_ops_site_priv", &ws1, "owner", "private", "active", nil)
	seedProjectOpsProject(t, "prj_ops_site_other", &ws2, "outsider", "public", "active", nil)
	seedProjectOpsProject(t, "prj_ops_site_personal", nil, "owner", "public", "active", nil)

	const (
		acceptanceSite   = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		acceptanceOther  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		acceptanceWs2    = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		acceptancePrv    = "dddddddd-dddd-dddd-dddd-dddddddddddd"
		acceptanceTask   = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
		acceptanceSiteID = "psite_SiteCreate01"
	)
	insertProjectOpsAcceptance(t, acceptanceSite, "member", &ws1,
		strPtrProject("prj_ops_site"), "public", "site", acceptanceSiteID)
	insertProjectOpsAcceptance(t, acceptanceOther, "owner", &ws1,
		strPtrProject("prj_ops_site_priv"), "public", "site", "psite_OtherProj01")
	insertProjectOpsAcceptance(t, acceptanceWs2, "outsider", &ws2,
		strPtrProject("prj_ops_site_other"), "public", "site", "psite_Other1234567")
	insertProjectOpsAcceptance(t, acceptancePrv, "admin", &ws1,
		strPtrProject("prj_ops_site"), "private", "site", "psite_OtherPriv01")
	insertProjectOpsAcceptance(t, acceptanceTask, "owner", &ws1,
		strPtrProject("prj_ops_site"), "public", "task", "task-1")

	ownerSites := siteStoreForTest("owner", ws1, clock.Now)
	memberSites := siteStoreForTest("member", ws1, clock.Now)
	adminSites := siteStoreForTest("admin", ws1, clock.Now)
	viewerSites := siteStoreForTest("viewer", ws1, clock.Now)
	outsiderSites := siteStoreForTest("outsider", ws2, clock.Now)
	personalSites := siteStoreForTest("owner", "", clock.Now)

	site, err := memberSites.Create(ctx, store.CreateProjectSiteInput{
		ID:           acceptanceSiteID,
		ProjectID:    "prj_ops_site",
		Name:         "  Marketing site  ",
		Origins:      []string{"HTTPS://Fieldnotes.App/", "https://fieldnotes.app", "https://*.fieldnotes.app"},
		AcceptanceID: strPtrProject(acceptanceSite),
	})
	if err != nil || site == nil {
		t.Fatalf("create site = %+v err=%v", site, err)
	}
	if site.ID != acceptanceSiteID || site.ProjectID != "prj_ops_site" ||
		site.WorkspaceID == nil || *site.WorkspaceID != ws1 ||
		site.CreatedByUserID == nil || *site.CreatedByUserID != "member" ||
		site.Name != "Marketing site" ||
		strings.Join(site.Origins, ",") != "https://fieldnotes.app,https://*.fieldnotes.app" ||
		site.AcceptanceID == nil || *site.AcceptanceID != acceptanceSite ||
		site.LastSeenAt != nil || !site.AccessedAt.Equal(at) ||
		!site.CreatedAt.Equal(at) || !site.UpdatedAt.Equal(at) {
		t.Fatalf("created site = %+v", site)
	}

	// Generated id, explicit conflict, and input validation.
	clock.Advance(time.Minute)
	generated, err := adminSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      "Docs",
		Origins:   []string{"https://docs.fieldnotes.app"},
	})
	if err != nil || generated == nil ||
		!strings.HasPrefix(generated.ID, "psite_") || len(generated.ID) != len("psite_")+12 ||
		generated.CreatedByUserID == nil || *generated.CreatedByUserID != "admin" ||
		!generated.CreatedAt.Equal(clock.Now()) {
		t.Fatalf("generated site = %+v err=%v", generated, err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ID:        acceptanceSiteID,
		ProjectID: "prj_ops_site",
		Name:      "Duplicate",
		Origins:   []string{"https://fieldnotes.app"},
	}); !errors.Is(err, store.ErrProjectSiteConflict) {
		t.Fatalf("duplicate site id err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      " ",
		Origins:   []string{"https://fieldnotes.app"},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank name err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      strings.Repeat("a", 256),
		Origins:   []string{"https://fieldnotes.app"},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long name err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      "No origins",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty origins err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      "Too many",
		Origins:   make([]string, 21),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("too many origins err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      "Long origin",
		Origins:   []string{"https://" + strings.Repeat("a", 510)},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long origin err = %v", err)
	}
	_, err = ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site",
		Name:      "Bad origin",
		Origins:   []string{"https://fieldnotes.app", "https://*.vercel.app"},
	})
	var originErr *core.InvalidSiteOriginError
	if !errors.Is(err, store.ErrInvalidInput) || !errors.As(err, &originErr) ||
		originErr.Index != 1 || originErr.Reason != core.SiteOriginReasonSharedHostWildcard ||
		originErr.Error() != "invalidOrigin:1:sharedHostWildcard" {
		t.Fatalf("bad origin err = %v originErr=%+v", err, originErr)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID:    "prj_ops_site",
		Name:         "Bad acceptance",
		Origins:      []string{"https://fieldnotes.app"},
		AcceptanceID: strPtrProject("not-a-uuid"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid acceptance uuid err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID:    "prj_ops_site",
		Name:         "Cross workspace acceptance",
		Origins:      []string{"https://fieldnotes.app"},
		AcceptanceID: strPtrProject(acceptanceWs2),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross workspace acceptance err = %v", err)
	}
	if _, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID:    "prj_ops_site",
		Name:         "Other member private acceptance",
		Origins:      []string{"https://fieldnotes.app"},
		AcceptanceID: strPtrProject(acceptancePrv),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("other private acceptance err = %v", err)
	}
	// Permission and scope gates.
	if _, err := viewerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site", Name: "Viewer", Origins: []string{"https://viewer.fieldnotes.app"},
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create err = %v", err)
	}
	seedProjectOpsProjectMember(t, "prj_ops_site", ws1, "member", "viewer")
	if _, err := memberSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site", Name: "Override viewer", Origins: []string{"https://override.fieldnotes.app"},
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("override viewer create err = %v", err)
	}
	mustExecProjectSQL(t, `DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`,
		"prj_ops_site", "member")
	if _, err := adminSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site_priv", Name: "Private", Origins: []string{"https://private.fieldnotes.app"},
	}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("admin private create err = %v", err)
	}
	if _, err := outsiderSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site", Name: "Outsider", Origins: []string{"https://outsider.fieldnotes.app"},
	}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider create err = %v", err)
	}

	// List order, pagination, search and acceptance filtering.
	clock.Advance(time.Minute)
	second, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ID:        "psite_Second123456",
		ProjectID: "prj_ops_site",
		Name:      "Second site",
		Origins:   []string{"https://second.fieldnotes.app"},
	})
	if err != nil {
		t.Fatalf("create second site: %v", err)
	}
	items, total, err := viewerSites.List(ctx, "prj_ops_site", store.ListProjectSitesParams{})
	if err != nil || total != 3 || len(items) != 3 ||
		items[0].ID != acceptanceSiteID || items[1].ID != generated.ID ||
		items[2].ID != second.ID {
		t.Fatalf("list sites = %+v total=%d err=%v", items, total, err)
	}
	page, pageTotal, err := viewerSites.List(ctx, "prj_ops_site",
		store.ListProjectSitesParams{Limit: 1, Offset: 1})
	if err != nil || pageTotal != 3 || len(page) != 1 || page[0].ID != generated.ID {
		t.Fatalf("paged sites = %+v total=%d err=%v", page, pageTotal, err)
	}
	searched, searchedTotal, err := viewerSites.List(ctx, "prj_ops_site",
		store.ListProjectSitesParams{Search: "MARKETING"})
	if err != nil || searchedTotal != 1 || len(searched) != 1 || searched[0].ID != acceptanceSiteID {
		t.Fatalf("searched sites = %+v total=%d err=%v", searched, searchedTotal, err)
	}
	byAcceptance, acceptanceTotal, err := viewerSites.List(ctx, "prj_ops_site",
		store.ListProjectSitesParams{AcceptanceID: strPtrProject(acceptanceSite)})
	if err != nil || acceptanceTotal != 1 || len(byAcceptance) != 1 || byAcceptance[0].ID != acceptanceSiteID {
		t.Fatalf("acceptance filtered sites = %+v total=%d err=%v",
			byAcceptance, acceptanceTotal, err)
	}
	if _, _, err := viewerSites.List(ctx, "prj_ops_site",
		store.ListProjectSitesParams{AcceptanceID: strPtrProject("bad")}); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("invalid acceptance filter err = %v", err)
	}
	if _, _, err := viewerSites.List(ctx, "prj_ops_site",
		store.ListProjectSitesParams{Limit: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative limit err = %v", err)
	}
	if _, _, err := outsiderSites.List(ctx, "prj_ops_site",
		store.ListProjectSitesParams{}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider list err = %v", err)
	}

	// Get and update.
	if got, err := viewerSites.Get(ctx, "prj_ops_site", acceptanceSiteID); err != nil ||
		got.ID != acceptanceSiteID {
		t.Fatalf("get site = %+v err=%v", got, err)
	}
	if _, err := ownerSites.Get(ctx, "prj_ops_site", "psite_Missing123456"); !errors.Is(
		err, store.ErrProjectSiteNotFound,
	) {
		t.Fatalf("missing site err = %v", err)
	}
	clock.Advance(time.Minute)
	updated, err := memberSites.Update(ctx, "prj_ops_site", acceptanceSiteID,
		store.UpdateProjectSiteInput{
			Name:         store.SetOptional("  Landing pages  "),
			Origins:      store.SetOptional([]string{"https://www.fieldnotes.app/"}),
			AcceptanceID: store.ClearOptional[*string](),
		})
	if err != nil || updated == nil ||
		updated.Name != "Landing pages" ||
		strings.Join(updated.Origins, ",") != "https://www.fieldnotes.app" ||
		updated.AcceptanceID != nil ||
		!updated.CreatedAt.Equal(at) || !updated.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated site = %+v err=%v", updated, err)
	}
	if _, err := memberSites.Update(ctx, "prj_ops_site", acceptanceSiteID,
		store.UpdateProjectSiteInput{
			AcceptanceID: store.SetOptional(strPtrProject(acceptanceSite)),
		}); err != nil {
		t.Fatalf("restore acceptance link: %v", err)
	}
	if _, err := memberSites.Update(ctx, "prj_ops_site", acceptanceSiteID,
		store.UpdateProjectSiteInput{
			AcceptanceID: store.SetOptional(strPtrProject(acceptanceOther)),
		}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross project acceptance err = %v", err)
	}
	if _, err := memberSites.Update(ctx, "prj_ops_site", acceptanceSiteID,
		store.UpdateProjectSiteInput{
			Origins: store.SetOptional([]string{}),
		}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update origins err = %v", err)
	}
	if _, err := viewerSites.Update(ctx, "prj_ops_site", acceptanceSiteID,
		store.UpdateProjectSiteInput{Name: store.SetOptional("Viewer")}); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("viewer update err = %v", err)
	}

	// Touch throttles to once per hour and leaves updated_at untouched.
	clock.Advance(time.Hour)
	touched, changed, err := memberSites.Touch(ctx, "prj_ops_site", acceptanceSiteID)
	if err != nil || !changed || touched.LastSeenAt == nil ||
		!touched.LastSeenAt.Equal(clock.Now()) || !touched.UpdatedAt.Equal(updated.UpdatedAt) {
		t.Fatalf("first touch = %+v changed=%v err=%v", touched, changed, err)
	}
	clock.Advance(30 * time.Minute)
	again, changed, err := memberSites.Touch(ctx, "prj_ops_site", acceptanceSiteID)
	if err != nil || changed || again.LastSeenAt == nil ||
		!again.LastSeenAt.Equal(*touched.LastSeenAt) {
		t.Fatalf("throttled touch = %+v changed=%v err=%v", again, changed, err)
	}
	clock.Advance(31 * time.Minute)
	refreshed, changed, err := memberSites.Touch(ctx, "prj_ops_site", acceptanceSiteID)
	if err != nil || !changed || refreshed.LastSeenAt == nil ||
		!refreshed.LastSeenAt.Equal(clock.Now()) {
		t.Fatalf("refreshed touch = %+v changed=%v err=%v", refreshed, changed, err)
	}
	if _, _, err := viewerSites.Touch(ctx, "prj_ops_site", acceptanceSiteID); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("viewer touch err = %v", err)
	}

	// Personal scope.
	personalSite, err := personalSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID: "prj_ops_site_personal",
		Name:      "Personal site",
		Origins:   []string{"http://localhost:3000/"},
	})
	if err != nil || personalSite == nil || personalSite.WorkspaceID != nil ||
		strings.Join(personalSite.Origins, ",") != "http://localhost:3000" {
		t.Fatalf("personal site = %+v err=%v", personalSite, err)
	}
	if _, err := siteStoreForTest("outsider", "", clock.Now).Get(
		ctx, "prj_ops_site_personal", personalSite.ID,
	); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("personal outsider get err = %v", err)
	}

	// Delete cascades acceptance_reviews and removes only site-owned acceptances.
	mustExecProjectSQL(t, `
		INSERT INTO acceptance_reviews (site_id, project_id, workspace_id, status)
		VALUES ($1, $2, $3, 'draft')`,
		acceptanceSiteID, "prj_ops_site", ws1)
	if deleted, err := memberSites.Delete(ctx, "prj_ops_site", acceptanceSiteID); err != nil || !deleted {
		t.Fatalf("delete site = %v err=%v", deleted, err)
	}
	if got := countRows(t, "project_sites", "id = $1", acceptanceSiteID); got != 0 {
		t.Fatalf("site rows after delete = %d", got)
	}
	if got := countRows(t, "acceptances", "id = $1::uuid", acceptanceSite); got != 0 {
		t.Fatalf("site acceptance rows after delete = %d", got)
	}
	if got := countRows(t, "acceptance_reviews", "site_id = $1", acceptanceSiteID); got != 0 {
		t.Fatalf("acceptance_reviews after delete = %d", got)
	}

	taskSite, err := ownerSites.Create(ctx, store.CreateProjectSiteInput{
		ProjectID:    "prj_ops_site",
		Name:         "Task linked site",
		Origins:      []string{"https://task.fieldnotes.app"},
		AcceptanceID: strPtrProject(acceptanceTask),
	})
	if err != nil {
		t.Fatalf("create task linked site: %v", err)
	}
	if deleted, err := ownerSites.Delete(ctx, "prj_ops_site", taskSite.ID); err != nil || !deleted {
		t.Fatalf("delete task linked site = %v err=%v", deleted, err)
	}
	if got := countRows(t, "acceptances", "id = $1::uuid", acceptanceTask); got != 1 {
		t.Fatalf("non-site acceptance rows after delete = %d, want 1", got)
	}
	if _, err := ownerSites.Delete(ctx, "prj_ops_site", taskSite.ID); !errors.Is(
		err, store.ErrProjectSiteNotFound,
	) {
		t.Fatalf("delete missing site err = %v", err)
	}
	if deleted, err := viewerSites.Delete(ctx, "prj_ops_site", generated.ID); !errors.Is(
		err, store.ErrPermissionDenied,
	) || deleted {
		t.Fatalf("viewer delete = %v err=%v", deleted, err)
	}

	// Project deletion cascades sites.
	mustExecProjectSQL(t, `DELETE FROM projects WHERE id = $1`, "prj_ops_site")
	if got := countRows(t, "project_sites", "project_id = $1", "prj_ops_site"); got != 0 {
		t.Fatalf("sites after project delete = %d", got)
	}
}
