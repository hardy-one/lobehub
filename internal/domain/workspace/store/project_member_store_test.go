package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func memberStoreForTest(userID, workspaceID string, clock func() time.Time) *store.ProjectMemberStore {
	var pin *string
	if workspaceID != "" {
		pin = &workspaceID
	}
	return store.NewProjectMemberStore(testDB, store.ProjectMemberStoreOptions{
		UserID:      userID,
		WorkspaceID: pin,
		Clock:       clock,
	})
}

func TestProjectMemberStoreUpsertListUpdateRemoveAndPermissions(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "target", "outsider"} {
		mustInsertUser(t, id)
	}
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	seedMember(t, "ws1", "admin", "admin", at)
	seedMember(t, "ws1", "member", "member", at)
	seedMember(t, "ws1", "viewer", "viewer", at)
	seedMember(t, "ws1", "target", "member", at)
	seedProjectWorkspace(t, "ws2", "outsider", at)
	ws1 := "ws1"
	clock := &mutableProjectClock{now: at}
	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", ws1, clock.Now)
	project, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_Members12345",
		Name: "Members Project",
		Slug: strPtrProject("members-project"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	privateProject, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_MemPriv12345",
		Name:       "Private Members Project",
		Slug:       strPtrProject("members-private"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create private project: %v", err)
	}
	personalProject, err := workspaceStoreForTest("owner", "", clock.Now).Create(ctx, store.CreateProjectInput{
		ID:   "prj_MemPers12345",
		Name: "Personal Members",
		Slug: strPtrProject("members-personal"),
	})
	if err != nil {
		t.Fatalf("create personal project: %v", err)
	}

	ownerMembers := memberStoreForTest("owner", ws1, clock.Now)
	// Default role is member; id is a UUID; workspace_id derives from project.
	added, err := ownerMembers.Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    "target",
	})
	if err != nil || added == nil {
		t.Fatalf("add project member: %+v err=%v", added, err)
	}
	if added.Role != "member" || added.ProjectID != project.ID || added.WorkspaceID != ws1 ||
		added.UserID != "target" || added.AddedByUserID == nil || *added.AddedByUserID != "owner" ||
		len(added.ID) != 36 {
		t.Fatalf("added member = %+v", added)
	}
	if !added.CreatedAt.Equal(at) || !added.UpdatedAt.Equal(at) || !added.AccessedAt.Equal(at) {
		t.Fatalf("added member timestamps = %+v", added)
	}

	// Upsert updates role/updated_at while preserving id/creator/created_at.
	clock.Advance(time.Minute)
	upserted, err := memberStoreForTest("admin", ws1, clock.Now).Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    "target",
		Role:      "admin",
	})
	if err != nil || upserted == nil {
		t.Fatalf("upsert project member: %+v err=%v", upserted, err)
	}
	if upserted.ID != added.ID || upserted.Role != "admin" ||
		upserted.AddedByUserID == nil || *upserted.AddedByUserID != "owner" ||
		!upserted.CreatedAt.Equal(at) || !upserted.UpdatedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("upserted member = %+v", upserted)
	}
	// Another override for ordering/list coverage.
	clock.Advance(time.Minute)
	if _, err := ownerMembers.Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    "member",
		Role:      "viewer",
	}); err != nil {
		t.Fatalf("add second override: %v", err)
	}
	if _, err := ownerMembers.Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    "target",
		Role:      "owner",
	}); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("invalid role add err = %v", err)
	}
	// Missing/non-active workspace member is rejected.
	if _, err := ownerMembers.Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    "outsider",
	}); !errors.Is(err, store.ErrTargetNotMember) {
		t.Fatalf("non-member target add err = %v", err)
	}
	if _, err := ownerMembers.Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    "ghost",
	}); !errors.Is(err, store.ErrTargetNotMember) {
		t.Fatalf("ghost target add err = %v", err)
	}

	// GetActive and List.
	got, err := memberStoreForTest("viewer", ws1, clock.Now).GetActive(ctx, project.ID, "target")
	if err != nil || got == nil || got.ID != added.ID || got.Role != "admin" {
		t.Fatalf("get active member = %+v err=%v", got, err)
	}
	if got, err := ownerMembers.GetActive(ctx, project.ID, "ghost"); err != nil || got != nil {
		t.Fatalf("missing get active = %+v err=%v", got, err)
	}
	list, err := memberStoreForTest("member", ws1, clock.Now).List(ctx, project.ID)
	if err != nil || len(list) != 2 || list[0].UserID != "target" || list[1].UserID != "member" {
		t.Fatalf("list members = %+v err=%v", list, err)
	}
	// Inactive workspace membership hides the override from get/list.
	mustExecProjectSQL(t, `
		UPDATE workspace_members SET deleted_at = $3
		WHERE workspace_id = $1 AND user_id = $2`, ws1, "target", at)
	if got, err := ownerMembers.GetActive(ctx, project.ID, "target"); err != nil || got != nil {
		t.Fatalf("departed get active = %+v err=%v", got, err)
	}
	departedList, err := ownerMembers.List(ctx, project.ID)
	if err != nil || len(departedList) != 1 || departedList[0].UserID != "member" {
		t.Fatalf("departed list = %+v err=%v", departedList, err)
	}
	if _, err := ownerMembers.UpdateRole(ctx, project.ID, "target", "viewer"); !errors.Is(err, store.ErrTargetNotMember) {
		t.Fatalf("departed update role err = %v", err)
	}
	mustExecProjectSQL(t, `
		UPDATE workspace_members SET deleted_at = NULL
		WHERE workspace_id = $1 AND user_id = $2`, ws1, "target")

	// UpdateRole explicit role and missing override.
	clock.Advance(time.Minute)
	updated, err := memberStoreForTest("admin", ws1, clock.Now).UpdateRole(ctx, project.ID, "target", "viewer")
	if err != nil || updated == nil || updated.Role != "viewer" || !updated.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("update role = %+v err=%v", updated, err)
	}
	if _, err := ownerMembers.UpdateRole(ctx, project.ID, "viewer", "member"); err != nil {
		t.Fatalf("update missing override should be nil,nil: %v", err)
	}
	if _, err := ownerMembers.UpdateRole(ctx, project.ID, "target", "owner"); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("update invalid role err = %v", err)
	}
	if _, err := ownerMembers.UpdateRole(ctx, project.ID, "target", ""); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("update empty role err = %v", err)
	}

	// Permission boundaries: creator and workspace admin/owner manage; member
	// and viewer cannot manage; private project hidden from non-creators.
	for _, actor := range []string{"member", "viewer"} {
		if _, err := memberStoreForTest(actor, ws1, clock.Now).Add(ctx, store.AddProjectMemberInput{
			ProjectID: project.ID, UserID: "viewer", Role: "member",
		}); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("%s add err = %v", actor, err)
		}
		if _, err := memberStoreForTest(actor, ws1, clock.Now).UpdateRole(ctx, project.ID, "target", "member"); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("%s update role err = %v", actor, err)
		}
		if _, err := memberStoreForTest(actor, ws1, clock.Now).Remove(ctx, project.ID, "target"); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("%s remove err = %v", actor, err)
		}
	}
	if got, err := memberStoreForTest("admin", ws1, clock.Now).Add(ctx, store.AddProjectMemberInput{
		ProjectID: privateProject.ID, UserID: "target", Role: "member",
	}); err != nil || got != nil {
		t.Fatalf("admin private project add = %+v err=%v", got, err)
	}
	if list, err := memberStoreForTest("admin", ws1, clock.Now).List(ctx, privateProject.ID); err != nil || list != nil {
		t.Fatalf("admin private project list = %+v err=%v", list, err)
	}
	// Cross workspace: hidden reads/adds are nil; deletes report ErrNotFound.
	if list, err := memberStoreForTest("outsider", "ws2", clock.Now).List(ctx, project.ID); err != nil || list != nil {
		t.Fatalf("outsider list = %+v err=%v", list, err)
	}
	if got, err := memberStoreForTest("outsider", "ws2", clock.Now).GetActive(ctx, project.ID, "target"); err != nil || got != nil {
		t.Fatalf("outsider get = %+v err=%v", got, err)
	}
	if got, err := memberStoreForTest("outsider", "ws2", clock.Now).Add(ctx, store.AddProjectMemberInput{
		ProjectID: project.ID, UserID: "outsider", Role: "member",
	}); err != nil || got != nil {
		t.Fatalf("outsider add = %+v err=%v", got, err)
	}
	if _, err := memberStoreForTest("outsider", "ws2", clock.Now).Remove(ctx, project.ID, "target"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("outsider remove err = %v", err)
	}

	// Personal project has no workspace_id; member overrides are unsupported.
	ownerPersonalMembers := memberStoreForTest("owner", "", clock.Now)
	if _, err := ownerPersonalMembers.Add(ctx, store.AddProjectMemberInput{
		ProjectID: personalProject.ID, UserID: "target", Role: "member",
	}); !errors.Is(err, store.ErrProjectMemberRequiresWorkspace) {
		t.Fatalf("personal add err = %v", err)
	}
	if list, err := ownerPersonalMembers.List(ctx, personalProject.ID); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("personal list = %+v err=%v", list, err)
	}
	if _, err := ownerPersonalMembers.Remove(ctx, personalProject.ID, "target"); !errors.Is(err, store.ErrProjectMemberRequiresWorkspace) {
		t.Fatalf("personal remove err = %v", err)
	}

	// Remove override; idempotent second remove reports false.
	removed, err := memberStoreForTest("admin", ws1, clock.Now).Remove(ctx, project.ID, "target")
	if err != nil || !removed {
		t.Fatalf("remove override = %v err=%v", removed, err)
	}
	if got, err := ownerMembers.GetActive(ctx, project.ID, "target"); err != nil || got != nil {
		t.Fatalf("removed get active = %+v err=%v", got, err)
	}
	removedAgain, err := ownerMembers.Remove(ctx, project.ID, "target")
	if err != nil || removedAgain {
		t.Fatalf("second remove = %v err=%v", removedAgain, err)
	}
}

func TestProjectMemberStoreValidationAndCascade(t *testing.T) {
	resetWorkspaceTables(t)
	for _, id := range []string{"owner", "target"} {
		mustInsertUser(t, id)
	}
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	seedMember(t, "ws1", "target", "member", at)
	ws1 := "ws1"
	ctx := context.Background()
	project, err := workspaceStoreForTest("owner", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:   "prj_MemCascade12",
		Name: "Cascade Members",
		Slug: strPtrProject("members-cascade"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	storeInstance := memberStoreForTest("owner", ws1, fixedClock(at))
	if _, err := storeInstance.Add(ctx, store.AddProjectMemberInput{ProjectID: project.ID, UserID: "  ", Role: "member"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank user id err = %v", err)
	}
	if _, err := storeInstance.Add(ctx, store.AddProjectMemberInput{ProjectID: "", UserID: "target"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank project id err = %v", err)
	}
	if _, err := storeInstance.GetActive(ctx, "", "target"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank get project err = %v", err)
	}
	if _, err := storeInstance.UpdateRole(ctx, project.ID, "target", "bogus"); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("bogus role err = %v", err)
	}
	added, err := storeInstance.Add(ctx, store.AddProjectMemberInput{ProjectID: project.ID, UserID: "target", Role: "admin"})
	if err != nil || added == nil {
		t.Fatalf("add member: %+v err=%v", added, err)
	}
	// Removing the workspace member cleans project_members through the existing
	// workspace lifecycle cleanup (foreign key test via direct member removal).
	mustExecProjectSQL(t, `DELETE FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, ws1, "target")
	if got, err := storeInstance.GetActive(ctx, project.ID, "target"); err != nil || got != nil {
		t.Fatalf("membership-deleted get = %+v err=%v", got, err)
	}
	// Project deletion cascades overrides.
	seedMember(t, ws1, "target", "member", at)
	if _, err := storeInstance.Add(ctx, store.AddProjectMemberInput{ProjectID: project.ID, UserID: "target", Role: "admin"}); err != nil {
		t.Fatalf("add member after restore: %v", err)
	}
	if _, err := workspaceStoreForTest("owner", ws1, fixedClock(at)).Delete(ctx, project.ID); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	if got := countRows(t, "project_members", "project_id = $1", project.ID); got != 0 {
		t.Fatalf("project_members remaining after cascade = %d", got)
	}
}
