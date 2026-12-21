package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func workspaceStoreForTest(userID, workspaceID string, clock func() time.Time) *store.ProjectStore {
	var pin *string
	if workspaceID != "" {
		pin = &workspaceID
	}
	return store.NewProjectStore(testDB, store.ProjectStoreOptions{
		UserID:      userID,
		WorkspaceID: pin,
		Clock:       clock,
	})
}

func TestProjectStoreCreateDefaultsValidationAndConflicts(t *testing.T) {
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
	seedProjectAgent(t, "agt_public123456", "owner", &ws1, "public")
	seedProjectAgent(t, "agt_private12345", "member", &ws1, "private")

	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", ws1, fixedClock(at))
	desc := "Project description"
	avatar := "avatar.png"
	identifier := "  lobe "
	record, err := ownerStore.Create(ctx, store.CreateProjectInput{
		Name:               "Alpha",
		Description:        &desc,
		Avatar:             &avatar,
		Identifier:         &identifier,
		CoordinatorAgentID: strPtrProject("agt_public123456"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if !strings.HasPrefix(record.ID, "prj_") || len(record.ID) != 16 {
		t.Fatalf("generated id = %q", record.ID)
	}
	if record.Slug == nil || *record.Slug == "" {
		t.Fatalf("generated slug = %v", record.Slug)
	}
	if record.Status != "backlog" || record.Visibility != "public" ||
		record.UserID != "owner" || record.WorkspaceID == nil || *record.WorkspaceID != "ws1" {
		t.Fatalf("created project = %+v", record)
	}
	if record.Identifier == nil || *record.Identifier != "LOBE" {
		t.Fatalf("normalized identifier = %v", record.Identifier)
	}
	if record.Description == nil || *record.Description != desc ||
		record.Avatar == nil || *record.Avatar != avatar {
		t.Fatalf("nullable fields = %+v", record)
	}
	if record.CoordinatorAgentID == nil || *record.CoordinatorAgentID != "agt_public123456" {
		t.Fatalf("coordinator = %v", record.CoordinatorAgentID)
	}
	if !record.AccessedAt.Equal(at) || !record.CreatedAt.Equal(at) || !record.UpdatedAt.Equal(at) {
		t.Fatalf("timestamps = %v %v %v", record.AccessedAt, record.CreatedAt, record.UpdatedAt)
	}
	if record.SortOrder != nil || record.DeletedAt != nil || record.IsDeleted != nil {
		t.Fatalf("optional columns should be NULL: %+v", record)
	}

	owned, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_ABCdef123456",
		Name:       "Explicit",
		Slug:       strPtrProject("explicit-slug"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create explicit project: %v", err)
	}
	if owned.ID != "prj_ABCdef123456" || owned.Slug == nil || *owned.Slug != "explicit-slug" ||
		owned.Visibility != "private" || owned.Identifier != nil || owned.Description != nil {
		t.Fatalf("explicit project = %+v", owned)
	}

	// Other workspace members do not see another member's private project through
	// create conflicts, but unique indexes still span the workspace.
	if _, err := workspaceStoreForTest("member", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:   "prj_ABCdef123456",
		Name: "Duplicate ID",
	}); !errors.Is(err, store.ErrProjectIDConflict) {
		t.Fatalf("duplicate id error = %v", err)
	}
	if _, err := workspaceStoreForTest("admin", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		Name: "Duplicate slug",
		Slug: strPtrProject("explicit-slug"),
	}); !errors.Is(err, store.ErrProjectSlugConflict) {
		t.Fatalf("duplicate slug error = %v", err)
	}
	if _, err := workspaceStoreForTest("admin", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		Name:       "Duplicate identifier",
		Slug:       strPtrProject("other-slug"),
		Identifier: strPtrProject("lobe"),
	}); !errors.Is(err, store.ErrProjectIdentifierConflict) {
		t.Fatalf("duplicate identifier error = %v", err)
	}

	// Same slug/identifier values are allowed in another workspace and in
	// personal scope (partial unique indexes).
	if _, err := workspaceStoreForTest("outsider", ws2, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		Name:       "Other Workspace",
		Slug:       strPtrProject("explicit-slug"),
		Identifier: strPtrProject("lobe"),
	}); err != nil {
		t.Fatalf("cross-workspace duplicate values should be allowed: %v", err)
	}
	personal, err := workspaceStoreForTest("owner", "", fixedClock(at)).Create(ctx, store.CreateProjectInput{
		Name:       "Personal",
		Slug:       strPtrProject("explicit-slug"),
		Identifier: strPtrProject("lobe"),
	})
	if err != nil {
		t.Fatalf("personal duplicate values should be allowed: %v", err)
	}
	if personal.WorkspaceID != nil {
		t.Fatalf("personal workspace_id = %v, want nil", personal.WorkspaceID)
	}

	// Permissions: viewer, non-member and wrong-workspace actor cannot create.
	if _, err := workspaceStoreForTest("viewer", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{Name: "Viewer"}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create error = %v", err)
	}
	if _, err := workspaceStoreForTest("owner", ws2, fixedClock(at)).Create(ctx, store.CreateProjectInput{Name: "Cross"}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("non-member create error = %v", err)
	}
	if _, err := workspaceStoreForTest("", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{Name: "Anon"}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("blank actor create error = %v", err)
	}

	// Validation.
	badInputs := []store.CreateProjectInput{
		{Name: "   "},
		{Name: "Bad identifier", Identifier: strPtrProject("AB")},
		{Name: "Bad visibility", Visibility: "shared"},
	}
	for _, input := range badInputs {
		if _, err := ownerStore.Create(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Errorf("expected invalid input for %+v, got %v", input, err)
		}
	}
	if _, err := ownerStore.Create(ctx, store.CreateProjectInput{
		Name: "Missing coordinator", CoordinatorAgentID: strPtrProject("agt_missing"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing coordinator error = %v", err)
	}
	if _, err := ownerStore.Create(ctx, store.CreateProjectInput{
		Name: "Private coordinator of another", CoordinatorAgentID: strPtrProject("agt_private12345"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("private coordinator error = %v", err)
	}
	// A member's private coordinator is visible to that member.
	if _, err := workspaceStoreForTest("member", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		Name:               "Own Coordinator",
		CoordinatorAgentID: strPtrProject("agt_private12345"),
	}); err != nil {
		t.Fatalf("own coordinator create: %v", err)
	}

	// Identifier availability: workspace scope, exclude, empty, other scope.
	if free, err := ownerStore.CheckIdentifierAvailable(ctx, "lobe", ""); err != nil || free {
		t.Fatalf("identifier available = %v err=%v", free, err)
	}
	if free, err := ownerStore.CheckIdentifierAvailable(ctx, "lobe", record.ID); err != nil || !free {
		t.Fatalf("identifier available excluding self = %v err=%v", free, err)
	}
	if free, err := ownerStore.CheckIdentifierAvailable(ctx, "  ", ""); err != nil || !free {
		t.Fatalf("empty identifier available = %v err=%v", free, err)
	}
	if free, err := workspaceStoreForTest("owner", "", fixedClock(at)).CheckIdentifierAvailable(ctx, "lobe", ""); err != nil || free {
		t.Fatalf("personal scope shares identifier? available=%v err=%v", free, err)
	}
	if free, err := workspaceStoreForTest("owner", "", fixedClock(at)).CheckIdentifierAvailable(ctx, "newid", ""); err != nil || !free {
		t.Fatalf("personal free identifier = %v err=%v", free, err)
	}
}

func TestProjectStoreFindListUpdatePermissionsAndIsolation(t *testing.T) {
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

	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", "ws1", fixedClock(at))
	one, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_One123456789",
		Name:       "One",
		Slug:       strPtrProject("one"),
		Identifier: strPtrProject("ONE"),
	})
	if err != nil {
		t.Fatalf("create one: %v", err)
	}
	two, err := workspaceStoreForTest("owner", "ws1", fixedClock(at.Add(time.Minute))).Create(ctx, store.CreateProjectInput{
		ID:   "prj_Two123456789",
		Name: "Two",
		Slug: strPtrProject("two"),
	})
	if err != nil {
		t.Fatalf("create two: %v", err)
	}
	privateOwner, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_Priv12345678",
		Name:       "Private Owner",
		Slug:       strPtrProject("private-owner"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create private owner project: %v", err)
	}
	memberStore := workspaceStoreForTest("member", "ws1", fixedClock(at.Add(2*time.Minute)))
	privateMember, err := memberStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_PrivMem12345",
		Name:       "Private Member",
		Slug:       strPtrProject("private-member"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create private member project: %v", err)
	}
	// Soft-deleted row in workspace ws1: hidden from find/list.
	mustExecProjectSQL(t, `
		INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility, is_deleted, deleted_at)
		VALUES ('prj_Trashed12345', 'trashed', 'Trashed', 'owner', 'ws1', 'public', true, $1)`,
		at,
	)
	// Another workspace and personal scope with the same slug/identifier.
	other, err := workspaceStoreForTest("outsider", "ws2", fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:         "prj_Other1234567",
		Name:       "Other",
		Slug:       strPtrProject("one"),
		Identifier: strPtrProject("ONE"),
	})
	if err != nil {
		t.Fatalf("create other workspace project: %v", err)
	}
	personal, err := workspaceStoreForTest("owner", "", fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:         "prj_Personal1234",
		Name:       "Personal",
		Slug:       strPtrProject("one"),
		Identifier: strPtrProject("ONE"),
	})
	if err != nil {
		t.Fatalf("create personal project: %v", err)
	}

	// Owner sees all live workspace ws1 projects (including member's private? no,
	// private member project belongs to member only) ordered updated_at DESC.
	listed, err := ownerStore.List(ctx, store.ListProjectsOptions{})
	if err != nil {
		t.Fatalf("list owner: %v", err)
	}
	// owner sees one, two, privateOwner; not privateMember, not trashed.
	ids := make([]string, 0, len(listed))
	for _, item := range listed {
		ids = append(ids, item.ID)
	}
	if len(ids) != 3 {
		t.Fatalf("owner list ids = %v", ids)
	}
	// Timestamps: two at +1m, one at 0, privateOwner at 0; tie id ASC.
	if ids[0] != two.ID || ids[1] != one.ID || ids[2] != privateOwner.ID {
		t.Fatalf("owner list order = %v", ids)
	}
	// Member sees public one/two and own privateMember, not owner's privateOwner.
	memberList, err := memberStore.List(ctx, store.ListProjectsOptions{})
	if err != nil {
		t.Fatalf("list member: %v", err)
	}
	memberIDs := make([]string, 0, len(memberList))
	for _, item := range memberList {
		memberIDs = append(memberIDs, item.ID)
	}
	if len(memberIDs) != 3 {
		t.Fatalf("member list ids = %v", memberIDs)
	}
	for _, id := range memberIDs {
		if id == privateOwner.ID || id == "prj_Trashed12345" || id == other.ID {
			t.Fatalf("member list leaked %s: %v", id, memberIDs)
		}
	}
	// Viewer reads public projects only (no private member/owner).
	viewerList, err := workspaceStoreForTest("viewer", "ws1", fixedClock(at)).List(ctx, store.ListProjectsOptions{})
	if err != nil || len(viewerList) != 2 {
		t.Fatalf("viewer list len=%d err=%v", len(viewerList), err)
	}
	// Pagination and status filter.
	page, err := ownerStore.List(ctx, store.ListProjectsOptions{Limit: 1, Offset: 1})
	if err != nil || len(page) != 1 || page[0].ID != one.ID {
		t.Fatalf("owner page = %+v err=%v", page, err)
	}
	if _, err := ownerStore.List(ctx, store.ListProjectsOptions{Statuses: []string{"active"}}); err != nil {
		t.Fatalf("status filter: %v", err)
	}
	if _, err := ownerStore.List(ctx, store.ListProjectsOptions{Statuses: []string{"bogus"}}); !errors.Is(err, store.ErrInvalidProjectStatus) {
		t.Fatalf("invalid status filter error = %v", err)
	}
	for _, opts := range []store.ListProjectsOptions{{Limit: -1}, {Limit: 101}, {Offset: -1}} {
		if _, err := ownerStore.List(ctx, opts); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid list opts %+v err = %v", opts, err)
		}
	}

	// FindByReference resolution and isolation.
	bySlug, err := memberStore.FindByReference(ctx, "one")
	if err != nil || bySlug == nil || bySlug.ID != one.ID {
		t.Fatalf("find by slug = %+v err=%v", bySlug, err)
	}
	byIdentifier, err := memberStore.FindByReference(ctx, "  one  ")
	if err != nil || byIdentifier == nil || byIdentifier.ID != one.ID {
		t.Fatalf("find by identifier precedence/slug = %+v err=%v", byIdentifier, err)
	}
	byID, err := memberStore.FindByReference(ctx, one.ID)
	if err != nil || byID == nil || byID.ID != one.ID {
		t.Fatalf("find by id = %+v err=%v", byID, err)
	}
	if got, err := memberStore.FindByReference(ctx, "private-owner"); err != nil || got != nil {
		t.Fatalf("private find should be hidden = %+v err=%v", got, err)
	}
	if got, err := memberStore.FindByReference(ctx, "trashed"); err != nil || got != nil {
		t.Fatalf("trashed find = %+v err=%v", got, err)
	}
	if got, err := memberStore.FindByReference(ctx, "private-member"); err != nil || got == nil || got.ID != privateMember.ID {
		t.Fatalf("own private find = %+v err=%v", got, err)
	}
	// Cross-workspace and personal isolation.
	if got, err := workspaceStoreForTest("outsider", "ws2", fixedClock(at)).FindByReference(ctx, one.ID); err != nil || got != nil {
		t.Fatalf("cross workspace find = %+v err=%v", got, err)
	}
	if got, err := workspaceStoreForTest("owner", "", fixedClock(at)).FindByReference(ctx, one.ID); err != nil || got != nil {
		t.Fatalf("workspace project from personal = %+v err=%v", got, err)
	}
	if got, err := memberStore.FindByReference(ctx, personal.ID); err != nil || got != nil {
		t.Fatalf("personal project from workspace = %+v err=%v", got, err)
	}
	if got, err := workspaceStoreForTest("owner", "", fixedClock(at)).FindByReference(ctx, "one"); err != nil || got == nil || got.ID != personal.ID {
		t.Fatalf("personal find = %+v err=%v", got, err)
	}

	// Update permissions and patch semantics.
	memberCanEdit, err := memberStore.Update(ctx, one.ID, store.ProjectUpdate{
		Name:        store.SetOptional("One Edited"),
		Description: store.SetOptional[*string](nil),
		Avatar:      store.SetOptional(strPtrProject("avatar")),
		Slug:        store.SetOptional(strPtrProject("one-edited")),
	})
	if err != nil || memberCanEdit == nil || memberCanEdit.Name != "One Edited" ||
		memberCanEdit.Description != nil || memberCanEdit.Avatar == nil || *memberCanEdit.Avatar != "avatar" ||
		memberCanEdit.Slug == nil || *memberCanEdit.Slug != "one-edited" {
		t.Fatalf("member update = %+v err=%v", memberCanEdit, err)
	}
	if _, err := memberStore.Update(ctx, one.ID, store.ProjectUpdate{
		Visibility: store.SetOptional("private"),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member visibility change error = %v", err)
	}
	updatedVisibility, err := ownerStore.Update(ctx, two.ID, store.ProjectUpdate{
		Visibility:  store.SetOptional("private"),
		Description: store.SetOptional(strPtrProject("desc")),
	})
	if err != nil || updatedVisibility == nil || updatedVisibility.Visibility != "private" ||
		updatedVisibility.Description == nil || *updatedVisibility.Description != "desc" {
		t.Fatalf("owner visibility update = %+v err=%v", updatedVisibility, err)
	}
	// Viewer cannot update public project; member cannot update another's private.
	if _, err := workspaceStoreForTest("viewer", "ws1", fixedClock(at)).Update(ctx, one.ID, store.ProjectUpdate{Name: store.SetOptional("Nope")}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update error = %v", err)
	}
	if got, err := memberStore.Update(ctx, privateOwner.ID, store.ProjectUpdate{Name: store.SetOptional("Nope")}); err != nil || got != nil {
		t.Fatalf("other private update = %+v err=%v", got, err)
	}
	// Admin can edit public project, cannot edit private owner project.
	if got, err := workspaceStoreForTest("admin", "ws1", fixedClock(at)).Update(ctx, one.ID, store.ProjectUpdate{Name: store.SetOptional("Admin Edit")}); err != nil || got == nil || got.Name != "Admin Edit" {
		t.Fatalf("admin update = %+v err=%v", got, err)
	}
	if got, err := workspaceStoreForTest("admin", "ws1", fixedClock(at)).Update(ctx, privateOwner.ID, store.ProjectUpdate{Name: store.SetOptional("Nope")}); err != nil || got != nil {
		t.Fatalf("admin private update = %+v err=%v", got, err)
	}
	// Slug conflict, null clear, validation, missing and cross-workspace updates.
	if _, err := ownerStore.Update(ctx, two.ID, store.ProjectUpdate{Slug: store.SetOptional(strPtrProject("one-edited"))}); !errors.Is(err, store.ErrProjectSlugConflict) {
		t.Fatalf("update slug conflict error = %v", err)
	}
	cleared, err := ownerStore.Update(ctx, privateOwner.ID, store.ProjectUpdate{
		Slug: store.SetOptional[*string](nil),
	})
	if err != nil || cleared == nil || cleared.Slug != nil {
		t.Fatalf("clear slug = %+v err=%v", cleared, err)
	}
	for _, patch := range []store.ProjectUpdate{
		{Name: store.SetOptional("  ")},
		{Slug: store.SetOptional(strPtrProject(""))},
		{Visibility: store.SetOptional("shared")},
	} {
		if _, err := ownerStore.Update(ctx, one.ID, patch); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid update patch %+v err = %v", patch, err)
		}
	}
	if got, err := ownerStore.Update(ctx, "prj_Missing12345", store.ProjectUpdate{Name: store.SetOptional("Missing")}); err != nil || got != nil {
		t.Fatalf("missing update = %+v err=%v", got, err)
	}
	if got, err := ownerStore.Update(ctx, other.ID, store.ProjectUpdate{Name: store.SetOptional("Cross")}); err != nil || got != nil {
		t.Fatalf("cross workspace update = %+v err=%v", got, err)
	}
	// Empty patch still refreshes updated_at.
	now := at.Add(10 * time.Minute)
	clock := func() time.Time { return now }
	emptyUpdated, err := workspaceStoreForTest("owner", "ws1", clock).Update(ctx, one.ID, store.ProjectUpdate{})
	if err != nil || emptyUpdated == nil || !emptyUpdated.UpdatedAt.Equal(now) {
		t.Fatalf("empty patch update = %+v err=%v", emptyUpdated, err)
	}
}

func TestProjectStoreStatusTransitionsAndSoftDeleteVisibility(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "viewer", "member"} {
		mustInsertUser(t, id)
	}
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	seedMember(t, "ws1", "viewer", "viewer", at)
	seedMember(t, "ws1", "member", "member", at)
	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", "ws1", fixedClock(at))
	record, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_Status123456",
		Name: "Status Project",
		Slug: strPtrProject("status-project"),
	})
	if err != nil {
		t.Fatalf("create status project: %v", err)
	}
	// backlog -> active sets started_at; starting again preserves it.
	active, err := workspaceStoreForTest("member", "ws1", fixedClock(at.Add(time.Minute))).UpdateStatus(ctx, record.ID, "active")
	if err != nil || active == nil || active.Status != "active" || active.StartedAt == nil || !active.StartedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("activate = %+v err=%v", active, err)
	}
	activeAgain, err := workspaceStoreForTest("owner", "ws1", fixedClock(at.Add(2*time.Minute))).UpdateStatus(ctx, record.ID, "active")
	if err != nil || activeAgain == nil || activeAgain.StartedAt == nil || !activeAgain.StartedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("reactivate = %+v err=%v", activeAgain, err)
	}
	archived, err := workspaceStoreForTest("owner", "ws1", fixedClock(at.Add(3*time.Minute))).UpdateStatus(ctx, record.ID, "archived")
	if err != nil || archived == nil || archived.Status != "archived" || archived.ArchivedAt == nil || !archived.ArchivedAt.Equal(at.Add(3*time.Minute)) {
		t.Fatalf("archive = %+v err=%v", archived, err)
	}
	reopened, err := workspaceStoreForTest("owner", "ws1", fixedClock(at.Add(4*time.Minute))).UpdateStatus(ctx, record.ID, "active")
	if err != nil || reopened == nil || reopened.ArchivedAt != nil || reopened.Status != "active" {
		t.Fatalf("unarchive = %+v err=%v", reopened, err)
	}
	// Direct reviewing/completed are invalid arguments; unknown too.
	for _, status := range []string{"reviewing", "completed", "bogus"} {
		if _, err := ownerStore.UpdateStatus(ctx, record.ID, status); !errors.Is(err, store.ErrInvalidProjectStatus) {
			t.Fatalf("UpdateStatus(%q) err = %v", status, err)
		}
	}
	// Viewer cannot update status.
	if _, err := workspaceStoreForTest("viewer", "ws1", fixedClock(at)).UpdateStatus(ctx, record.ID, "paused"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer UpdateStatus err = %v", err)
	}
	// Missing and cross-workspace targets.
	if got, err := ownerStore.UpdateStatus(ctx, "prj_Missing12345", "active"); err != nil || got != nil {
		t.Fatalf("missing status update = %+v err=%v", got, err)
	}

	// Completed project requires review id + completed_at (CHECK) and only
	// moves to archived via direct updates.
	mustExecProjectSQL(t, `
		INSERT INTO projects (
			id, slug, name, user_id, workspace_id, visibility, status,
			completed_review_id, completed_at, started_at
		) VALUES ('prj_Completed1234', 'completed', 'Completed', 'owner', 'ws1', 'public',
			'completed', 'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', $1, $2)`,
		at, at,
	)
	if _, err := ownerStore.UpdateStatus(ctx, "prj_Completed1234", "active"); !errors.Is(err, store.ErrProjectStatusTransition) {
		t.Fatalf("completed -> active err = %v", err)
	}
	completedArchived, err := ownerStore.UpdateStatus(ctx, "prj_Completed1234", "archived")
	if err != nil || completedArchived == nil || completedArchived.Status != "archived" || completedArchived.CompletedReviewID == nil {
		t.Fatalf("completed -> archived = %+v err=%v", completedArchived, err)
	}
	// Archived completed project cannot move back until reopened through review.
	if _, err := ownerStore.UpdateStatus(ctx, "prj_Completed1234", "active"); !errors.Is(err, store.ErrProjectStatusTransition) {
		t.Fatalf("archived completed -> active err = %v", err)
	}
	// Reviewing project rejects every direct update.
	mustExecProjectSQL(t, `
		INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility, status)
		VALUES ('prj_Review123456', 'reviewing', 'Reviewing', 'owner', 'ws1', 'public', 'reviewing')`)
	if _, err := ownerStore.UpdateStatus(ctx, "prj_Review123456", "active"); !errors.Is(err, store.ErrProjectStatusTransition) {
		t.Fatalf("reviewing -> active err = %v", err)
	}

	// Soft-deleted rows are invisible to find/list/status.
	mustExecProjectSQL(t, `
		UPDATE projects SET is_deleted = true, deleted_at = $2 WHERE id = $1`,
		record.ID, at,
	)
	if got, err := ownerStore.FindByReference(ctx, record.ID); err != nil || got != nil {
		t.Fatalf("soft deleted find = %+v err=%v", got, err)
	}
	if _, err := ownerStore.UpdateStatus(ctx, record.ID, "paused"); err != nil {
		t.Fatalf("soft deleted status update should be nil,nil: %v", err)
	}
	// is_deleted alone (without deleted_at) is also hidden (IS NOT TRUE).
	mustExecProjectSQL(t, `
		INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility, is_deleted)
		VALUES ('prj_OnlyFlag1234', 'only-flag', 'Only Flag', 'owner', 'ws1', 'public', true)`)
	if got, err := ownerStore.FindByReference(ctx, "only-flag"); err != nil || got != nil {
		t.Fatalf("is_deleted-only find = %+v err=%v", got, err)
	}
	list, err := ownerStore.List(ctx, store.ListProjectsOptions{})
	if err != nil {
		t.Fatalf("list after soft delete: %v", err)
	}
	for _, item := range list {
		if item.ID == record.ID || item.ID == "prj_OnlyFlag1234" {
			t.Fatalf("soft-deleted item listed: %+v", item)
		}
	}
}

func TestProjectStoreDeleteCascadesAndEnvironmentRelease(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "member", "viewer"} {
		mustInsertUser(t, id)
	}
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	seedMember(t, "ws1", "member", "member", at)
	seedMember(t, "ws1", "viewer", "viewer", at)
	ws1 := "ws1"
	seedProjectDevice(t, "11111111-1111-1111-1111-111111111111", "owner", &ws1, "public")
	seedProjectEnvironment(t, "22222222-2222-2222-2222-222222222222", "owner", &ws1, nil, "public")
	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", "ws1", fixedClock(at))

	record, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_Delete123456",
		Name:       "Delete Me",
		Slug:       strPtrProject("delete-me"),
		Visibility: "public",
	})
	if err != nil {
		t.Fatalf("create delete project: %v", err)
	}
	// Viewer cannot delete; attached member/directory/environment links cascade.
	if _, err := workspaceStoreForTest("viewer", "ws1", fixedClock(at)).Delete(ctx, record.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer delete err = %v", err)
	}
	// Seed child rows directly to isolate cascade behavior.
	mustExecProjectSQL(t, `
		INSERT INTO project_members (project_id, workspace_id, user_id, role)
		VALUES ($1, 'ws1', 'member', 'viewer')`, record.ID)
	dir, err := store.NewProjectWorkingDirectoryStore(testDB, store.ProjectWorkingDirectoryStoreOptions{
		UserID: "owner", WorkspaceID: &ws1, Clock: fixedClock(at),
	}).Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: record.ID,
		DeviceID:  strPtrProject("11111111-1111-1111-1111-111111111111"),
		Path:      "/workspace/project",
		Name:      "project",
	})
	if err != nil {
		t.Fatalf("create directory: %v", err)
	}
	link, err := store.NewProjectEnvironmentStore(testDB, store.ProjectEnvironmentStoreOptions{
		UserID: "owner", WorkspaceID: &ws1, Clock: fixedClock(at),
	}).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     record.ID,
		EnvironmentID: "22222222-2222-2222-2222-222222222222",
	})
	if err != nil {
		t.Fatalf("link environment: %v", err)
	}
	// Member (non-viewer workspace role) may edit a public project and delete it.
	deleted, err := workspaceStoreForTest("member", "ws1", fixedClock(at)).Delete(ctx, record.ID)
	if err != nil || !deleted.Deleted || deleted.ProjectID != record.ID {
		t.Fatalf("delete project = %+v err=%v", deleted, err)
	}
	if got := countRows(t, "projects", "id = $1", record.ID); got != 0 {
		t.Fatalf("deleted projects row count = %d", got)
	}
	if got := countRows(t, "project_members", "project_id = $1", record.ID); got != 0 {
		t.Fatalf("project members remaining = %d", got)
	}
	if got := countRows(t, "project_working_directories", "id = $1", dir.ID); got != 0 {
		t.Fatalf("project directories remaining = %d", got)
	}
	if got := countRows(t, "project_environments", "id = $1", link.ID); got != 0 {
		t.Fatalf("project environment links remaining = %d", got)
	}
	// Standalone linked environment stays.
	if got := countRows(t, "environments", "id = '22222222-2222-2222-2222-222222222222'"); got != 1 {
		t.Fatalf("standalone environment row count = %d", got)
	}

	// Project-owned environment with no instances is deleted with its links.
	ownedProject, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_OwnEnv123456",
		Name: "Own Env",
		Slug: strPtrProject("own-env"),
	})
	if err != nil {
		t.Fatalf("create owned env project: %v", err)
	}
	url := "33333333-3333-3333-3333-333333333333"
	seedProjectEnvironment(t, url, "owner", &ws1, &ownedProject.ID, "public")
	if _, err := ownerStore.Delete(ctx, ownedProject.ID); err != nil {
		t.Fatalf("delete owned env project: %v", err)
	}
	if got := countRows(t, "environments", "id = $1::uuid", url); got != 0 {
		t.Fatalf("unbuilt project environment remaining = %d", got)
	}

	// Project-owned environment with an instance is released standalone under a
	// project-derived unique name.
	builtProject, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_Built1234567",
		Name: "Built Env",
		Slug: strPtrProject("built-env"),
	})
	if err != nil {
		t.Fatalf("create built env project: %v", err)
	}
	builtEnv := "44444444-4444-4444-4444-444444444444"
	seedProjectEnvironment(t, builtEnv, "owner", &ws1, &builtProject.ID, "public")
	seedProjectInstance(t, "55555555-5555-5555-5555-555555555555", builtEnv, "11111111-1111-1111-1111-111111111111", "/workspace/built")
	if _, err := ownerStore.Delete(ctx, builtProject.ID); err != nil {
		t.Fatalf("delete built env project: %v", err)
	}
	var (
		releasedName    string
		releasedProject *string
	)
	if err := testDB.QueryRowContext(ctx, `
		SELECT name, project_id FROM environments WHERE id = $1::uuid`, builtEnv,
	).Scan(&releasedName, &releasedProject); err != nil {
		t.Fatalf("read released environment: %v", err)
	}
	if releasedProject != nil || !strings.Contains(releasedName, "(44444444)") {
		t.Fatalf("released environment name=%q project=%v", releasedName, releasedProject)
	}

	// Missing and cross-workspace deletes are no-ops.
	if got, err := ownerStore.Delete(ctx, "prj_Missing12345"); err != nil || got.Deleted {
		t.Fatalf("missing delete = %+v err=%v", got, err)
	}
}

func TestProjectStoresNilDBAndCanceledContext(t *testing.T) {
	resetWorkspaceTables(t)
	mustInsertUser(t, "owner")
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	ws1 := "ws1"
	ctx := context.Background()

	nilProject := store.NewProjectStore(nil, store.ProjectStoreOptions{UserID: "owner"})
	nilMember := store.NewProjectMemberStore(nil, store.ProjectMemberStoreOptions{UserID: "owner"})
	nilDirectory := store.NewProjectWorkingDirectoryStore(nil, store.ProjectWorkingDirectoryStoreOptions{UserID: "owner"})
	nilEnvironment := store.NewProjectEnvironmentStore(nil, store.ProjectEnvironmentStoreOptions{UserID: "owner"})

	if _, err := nilProject.CheckIdentifierAvailable(ctx, "ABC", ""); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil check identifier err = %v", err)
	}
	if _, err := nilProject.Create(ctx, store.CreateProjectInput{Name: "X"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil create project err = %v", err)
	}
	if _, err := nilProject.FindByReference(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil find project err = %v", err)
	}
	if _, err := nilProject.List(ctx, store.ListProjectsOptions{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil list project err = %v", err)
	}
	if _, err := nilProject.Update(ctx, "id", store.ProjectUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil update project err = %v", err)
	}
	if _, err := nilProject.UpdateStatus(ctx, "id", "active"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil update status err = %v", err)
	}
	if _, err := nilProject.Delete(ctx, "id"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil delete project err = %v", err)
	}
	if _, err := nilMember.GetActive(ctx, "p", "u"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil get member err = %v", err)
	}
	if _, err := nilMember.List(ctx, "p"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil list member err = %v", err)
	}
	if _, err := nilMember.Add(ctx, store.AddProjectMemberInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil add member err = %v", err)
	}
	if _, err := nilMember.UpdateRole(ctx, "p", "u", "member"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil update member role err = %v", err)
	}
	if _, err := nilMember.Remove(ctx, "p", "u"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil remove member err = %v", err)
	}
	if _, err := nilDirectory.List(ctx, "p"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil list directory err = %v", err)
	}
	if _, err := nilDirectory.Get(ctx, "p", "d"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil get directory err = %v", err)
	}
	if _, err := nilDirectory.Create(ctx, store.CreateProjectWorkingDirectoryInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil create directory err = %v", err)
	}
	if _, err := nilDirectory.Update(ctx, "p", "d", store.ProjectWorkingDirectoryUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil update directory err = %v", err)
	}
	if _, err := nilDirectory.Delete(ctx, "p", "d"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil delete directory err = %v", err)
	}
	if _, err := nilEnvironment.List(ctx, "p"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil list environment err = %v", err)
	}
	if _, err := nilEnvironment.Get(ctx, "p", "e"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil get environment err = %v", err)
	}
	if _, err := nilEnvironment.Add(ctx, store.AddProjectEnvironmentInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil add environment err = %v", err)
	}
	if _, err := nilEnvironment.Update(ctx, "p", "e", store.UpdateProjectEnvironmentInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil update environment err = %v", err)
	}
	if _, err := nilEnvironment.Remove(ctx, "p", "e"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil remove environment err = %v", err)
	}

	// Context cancellation propagates through each store's SQL boundary.
	project, err := workspaceStoreForTest("owner", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:   "prj_Context12345",
		Name: "Context",
		Slug: strPtrProject("context-project"),
	})
	if err != nil {
		t.Fatalf("create context project: %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledProject := workspaceStoreForTest("owner", ws1, fixedClock(at))
	if _, err := canceledProject.FindByReference(canceled, project.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled find err = %v", err)
	}
	if _, err := canceledProject.Update(canceled, project.ID, store.ProjectUpdate{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled update err = %v", err)
	}
	if _, err := store.NewProjectMemberStore(testDB, store.ProjectMemberStoreOptions{
		UserID: "owner", WorkspaceID: &ws1,
	}).List(canceled, project.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled member list err = %v", err)
	}
	if _, err := store.NewProjectWorkingDirectoryStore(testDB, store.ProjectWorkingDirectoryStoreOptions{
		UserID: "owner", WorkspaceID: &ws1,
	}).List(canceled, project.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled directory list err = %v", err)
	}
	if _, err := store.NewProjectEnvironmentStore(testDB, store.ProjectEnvironmentStoreOptions{
		UserID: "owner", WorkspaceID: &ws1,
	}).List(canceled, project.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled environment list err = %v", err)
	}
}
