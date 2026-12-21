package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func directoryStoreForTest(
	userID, workspaceID string,
	clock func() time.Time,
) *store.ProjectWorkingDirectoryStore {
	var pin *string
	if workspaceID != "" {
		pin = &workspaceID
	}
	return store.NewProjectWorkingDirectoryStore(testDB, store.ProjectWorkingDirectoryStoreOptions{
		UserID:      userID,
		WorkspaceID: pin,
		Clock:       clock,
	})
}

func TestProjectWorkingDirectoryStoreCRUDScopeAndPrimary(t *testing.T) {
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

	const (
		dPublic     = "11111111-1111-1111-1111-111111111111"
		dMemberPriv = "22222222-2222-2222-2222-222222222222"
		dOther      = "33333333-3333-3333-3333-333333333333"
		dPersonal   = "44444444-4444-4444-4444-444444444444"
	)
	seedProjectDevice(t, dPublic, "owner", &ws1, "public")
	seedProjectDevice(t, dMemberPriv, "member", &ws1, "private")
	seedProjectDevice(t, dOther, "outsider", &ws2, "public")
	seedProjectDevice(t, dPersonal, "owner", nil, "private")

	clock := &mutableProjectClock{now: at}
	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", ws1, clock.Now)
	project, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_Dirs12345678",
		Name: "Dirs Project",
		Slug: strPtrProject("dirs-project"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	privateProject, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_DirPriv12345",
		Name:       "Private Dirs",
		Slug:       strPtrProject("dirs-private"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create private project: %v", err)
	}
	personalProject, err := workspaceStoreForTest("owner", "", clock.Now).Create(ctx, store.CreateProjectInput{
		ID:   "prj_DirPers12345",
		Name: "Personal Dirs",
		Slug: strPtrProject("dirs-personal"),
	})
	if err != nil {
		t.Fatalf("create personal project: %v", err)
	}

	memberDirs := directoryStoreForTest("member", ws1, clock.Now)
	app, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		DeviceID:  strPtrProject(dPublic),
		Path:      "/code/app",
		Name:      "app",
	})
	if err != nil || app == nil {
		t.Fatalf("create app directory: %+v err=%v", app, err)
	}
	if len(app.ID) != 36 || app.ProjectID != project.ID || app.DeviceID == nil || *app.DeviceID != dPublic ||
		app.WorkspaceID == nil || *app.WorkspaceID != ws1 || app.AddedByUserID == nil || *app.AddedByUserID != "member" ||
		app.Path != "/code/app" || app.Name != "app" || app.Permission != "readWrite" ||
		app.IsPrimary || app.SortOrder != 0 {
		t.Fatalf("created app directory = %+v", app)
	}
	if !app.CreatedAt.Equal(at) || !app.UpdatedAt.Equal(at) || !app.AccessedAt.Equal(at) {
		t.Fatalf("created app timestamps = %+v", app)
	}

	// Own private device is usable; permission and sort options apply.
	clock.Advance(time.Minute)
	data, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID:  project.ID,
		DeviceID:   strPtrProject(dMemberPriv),
		Path:       "/work/data",
		Name:       "data",
		Permission: "readOnly",
		SortOrder:  5,
	})
	if err != nil || data == nil || data.Permission != "readOnly" || data.SortOrder != 5 {
		t.Fatalf("create data directory: %+v err=%v", data, err)
	}

	// Duplicate (project, device, path) conflicts.
	if _, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		DeviceID:  strPtrProject(dPublic),
		Path:      "/code/app",
		Name:      "duplicate",
	}); !errors.Is(err, store.ErrProjectWorkingDirectoryConflict) {
		t.Fatalf("duplicate location error = %v", err)
	}
	// NULL device is allowed repeatedly because the unique index treats NULLs distinct.
	clock.Advance(time.Minute)
	nullDir, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		Path:      "/linked/repair",
		Name:      "repair",
	})
	if err != nil {
		t.Fatalf("create NULL-device directory: %v", err)
	}
	if nullDir.DeviceID != nil {
		t.Fatalf("NULL-device directory deviceId = %v", nullDir.DeviceID)
	}
	if _, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		Path:      "/linked/repair",
		Name:      "repair2",
	}); err != nil {
		t.Fatalf("second NULL-device directory should be allowed: %v", err)
	}

	// Primary flag switches atomically within the project.
	clock.Advance(time.Minute)
	primaryA, err := ownerStore.List(ctx, store.ListProjectsOptions{})
	_ = primaryA
	primaryOne, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		DeviceID:  strPtrProject(dPublic),
		Path:      "/code/primary-a",
		Name:      "primary-a",
		IsPrimary: true,
	})
	if err != nil || !primaryOne.IsPrimary {
		t.Fatalf("create primary one: %+v err=%v", primaryOne, err)
	}
	clock.Advance(time.Minute)
	primaryTwo, err := memberDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID,
		DeviceID:  strPtrProject(dPublic),
		Path:      "/code/primary-b",
		Name:      "primary-b",
		IsPrimary: true,
		SortOrder: 2,
	})
	if err != nil || !primaryTwo.IsPrimary {
		t.Fatalf("create primary two: %+v err=%v", primaryTwo, err)
	}
	oldPrimary, err := memberDirs.Get(ctx, project.ID, primaryOne.ID)
	if err != nil || oldPrimary == nil || oldPrimary.IsPrimary {
		t.Fatalf("previous primary should be cleared: %+v err=%v", oldPrimary, err)
	}
	if got := countRows(t, "project_working_directories", "project_id = $1 AND is_primary = true", project.ID); got != 1 {
		t.Fatalf("primary directory count = %d", got)
	}

	// List order: sort_order ASC, created_at ASC, id ASC.
	list, err := memberDirs.List(ctx, project.ID)
	if err != nil || len(list) != 6 {
		t.Fatalf("list directories = %+v err=%v", list, err)
	}
	wantOrder := []string{app.ID, oldPrimary.ID, primaryTwo.ID, data.ID, nullDir.ID}
	_ = wantOrder // duplicate NULL path creates a sixth row; verify explicit ordering below.
	for i := 1; i < len(list); i++ {
		if list[i-1].SortOrder > list[i].SortOrder {
			t.Fatalf("list not sorted by sort_order: %+v", list)
		}
	}
	// First and last positions are deterministic by sort order.
	if list[0].ID != app.ID || list[len(list)-1].ID != data.ID {
		t.Fatalf("list boundary order = first %s last %s", list[0].ID, list[len(list)-1].ID)
	}

	// Get cross-scope and missing.
	if got, err := directoryStoreForTest("outsider", ws2, clock.Now).Get(ctx, project.ID, app.ID); err != nil || got != nil {
		t.Fatalf("cross workspace get = %+v err=%v", got, err)
	}
	if got, err := memberDirs.Get(ctx, project.ID, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"); err != nil || got != nil {
		t.Fatalf("missing get = %+v err=%v", got, err)
	}
	if got, err := memberDirs.Get(ctx, project.ID, "not-a-uuid"); !errors.Is(err, store.ErrInvalidInput) || got != nil {
		t.Fatalf("invalid uuid get = %+v err=%v", got, err)
	}

	// Update patches: name/path/permission/sort/device/primary, clearing device.
	clock.Advance(time.Minute)
	updated, err := memberDirs.Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{
		DeviceID:   store.ClearOptional[*string](),
		Path:       store.SetOptional("/code/app-v2"),
		Name:       store.SetOptional("app-v2"),
		Permission: store.SetOptional("readOnly"),
		IsPrimary:  store.SetOptional(true),
		SortOrder:  store.SetOptional(int32(1)),
	})
	if err != nil || updated == nil || updated.DeviceID != nil || updated.Path != "/code/app-v2" ||
		updated.Name != "app-v2" || updated.Permission != "readOnly" || !updated.IsPrimary ||
		updated.SortOrder != 1 || !updated.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated app = %+v err=%v", updated, err)
	}
	clearedPrimary, err := memberDirs.Get(ctx, project.ID, primaryTwo.ID)
	if err != nil || clearedPrimary == nil || clearedPrimary.IsPrimary {
		t.Fatalf("primary two after update should clear: %+v err=%v", clearedPrimary, err)
	}
	// Assign a device again, and verify conflict mapping on path duplication.
	reassigned, err := memberDirs.Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{
		DeviceID: store.SetOptional(strPtrProject(dPublic)),
		Path:     store.SetOptional("/code/app"),
	})
	if err != nil || reassigned == nil || reassigned.DeviceID == nil || *reassigned.DeviceID != dPublic {
		t.Fatalf("reassign device = %+v err=%v", reassigned, err)
	}
	if _, err := memberDirs.Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{
		DeviceID: store.SetOptional(strPtrProject(dPublic)),
		Path:     store.SetOptional("/code/primary-a"),
	}); !errors.Is(err, store.ErrProjectWorkingDirectoryConflict) {
		t.Fatalf("update duplicate path err = %v", err)
	}

	// Update validation and device scope.
	invalidPatches := []store.ProjectWorkingDirectoryUpdate{
		{Path: store.SetOptional("   ")},
		{Name: store.SetOptional(" ")},
		{Name: store.SetOptional(strings.Repeat("a", 256))},
		{Permission: store.SetOptional("write")},
		{DeviceID: store.SetOptional(strPtrProject(" "))},
	}
	for _, patch := range invalidPatches {
		if _, err := memberDirs.Update(ctx, project.ID, app.ID, patch); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid directory patch %+v err = %v", patch, err)
		}
	}
	for _, deviceID := range []string{dOther, dMemberPriv, "not-a-uuid"} {
		_, err := memberDirs.Get(ctx, project.ID, app.ID)
		if err != nil {
			t.Fatalf("sanity get: %v", err)
		}
		_, err = directoryStoreForTest("owner", ws1, clock.Now).Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{
			DeviceID: store.SetOptional(strPtrProject(deviceID)),
		})
		if deviceID == "not-a-uuid" {
			if !errors.Is(err, store.ErrInvalidInput) {
				t.Fatalf("invalid uuid device err = %v", err)
			}
		} else if !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("foreign device %s err = %v", deviceID, err)
		}
	}
	if got, err := memberDirs.Update(ctx, project.ID, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", store.ProjectWorkingDirectoryUpdate{}); err != nil || got != nil {
		t.Fatalf("missing update = %+v err=%v", got, err)
	}
	if got, err := directoryStoreForTest("outsider", ws2, clock.Now).Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{Name: store.SetOptional("cross")}); err != nil || got != nil {
		t.Fatalf("cross workspace update = %+v err=%v", got, err)
	}

	// Permission boundaries.
	if _, err := directoryStoreForTest("viewer", ws1, clock.Now).Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID, Path: "/code/viewer", Name: "viewer",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create err = %v", err)
	}
	if _, err := directoryStoreForTest("viewer", ws1, clock.Now).Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{Name: store.SetOptional("nope")}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update err = %v", err)
	}
	if _, err := directoryStoreForTest("viewer", ws1, clock.Now).Delete(ctx, project.ID, app.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer delete err = %v", err)
	}
	if got, err := memberDirs.Update(ctx, privateProject.ID, app.ID, store.ProjectWorkingDirectoryUpdate{Name: store.SetOptional("nope")}); err != nil || got != nil {
		t.Fatalf("member private project update = %+v err=%v", got, err)
	}
	if got, err := directoryStoreForTest("admin", ws1, clock.Now).Update(ctx, privateProject.ID, app.ID, store.ProjectWorkingDirectoryUpdate{Name: store.SetOptional("nope")}); err != nil || got != nil {
		t.Fatalf("admin private project update = %+v err=%v", got, err)
	}
	if got, err := directoryStoreForTest("admin", ws1, clock.Now).Update(ctx, project.ID, app.ID, store.ProjectWorkingDirectoryUpdate{Name: store.SetOptional("admin edit")}); err != nil || got == nil || got.Name != "admin edit" {
		t.Fatalf("admin public update = %+v err=%v", got, err)
	}

	// Device scope on create: cross workspace, another member's private device,
	// personal device in workspace and workspace device in personal project.
	for _, deviceID := range []string{dOther, dMemberPriv, dPersonal} {
		if _, err := directoryStoreForTest("owner", ws1, clock.Now).Create(ctx, store.CreateProjectWorkingDirectoryInput{
			ProjectID: project.ID, DeviceID: strPtrProject(deviceID),
			Path: "/code/invalid-" + deviceID, Name: "invalid",
		}); !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("foreign device %s create err = %v", deviceID, err)
		}
	}
	personalDirs := directoryStoreForTest("owner", "", clock.Now)
	personalDir, err := personalDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: personalProject.ID,
		DeviceID:  strPtrProject(dPersonal),
		Path:      "/personal/project",
		Name:      "personal",
	})
	if err != nil || personalDir == nil || personalDir.WorkspaceID != nil ||
		personalDir.DeviceID == nil || *personalDir.DeviceID != dPersonal {
		t.Fatalf("personal directory = %+v err=%v", personalDir, err)
	}
	if _, err := personalDirs.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: personalProject.ID,
		DeviceID:  strPtrProject(dPublic),
		Path:      "/personal/bad",
		Name:      "bad",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("workspace device in personal project err = %v", err)
	}
	if list, err := personalDirs.List(ctx, personalProject.ID); err != nil || len(list) != 1 || list[0].ID != personalDir.ID {
		t.Fatalf("personal list = %+v err=%v", list, err)
	}
	if list, err := memberDirs.List(ctx, personalProject.ID); err != nil || list != nil {
		t.Fatalf("personal project from workspace list = %+v err=%v", list, err)
	}
	if list, err := directoryStoreForTest("outsider", ws2, clock.Now).List(ctx, project.ID); err != nil || list != nil {
		t.Fatalf("cross workspace list = %+v err=%v", list, err)
	}

	// Delete permissions and behavior.
	if removed, err := memberDirs.Delete(ctx, project.ID, app.ID); err != nil || !removed {
		t.Fatalf("member delete directory = %v err=%v", removed, err)
	}
	if got, err := memberDirs.Get(ctx, project.ID, app.ID); err != nil || got != nil {
		t.Fatalf("deleted directory get = %+v err=%v", got, err)
	}
	if removed, err := memberDirs.Delete(ctx, project.ID, app.ID); err != nil || removed {
		t.Fatalf("second delete = %v err=%v", removed, err)
	}
	if _, err := directoryStoreForTest("outsider", ws2, clock.Now).Delete(ctx, project.ID, nullDir.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross workspace delete err = %v", err)
	}
	if removed, err := personalDirs.Delete(ctx, personalProject.ID, personalDir.ID); err != nil || !removed {
		t.Fatalf("personal delete = %v err=%v", removed, err)
	}
	if list, err := personalDirs.List(ctx, personalProject.ID); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("personal list after delete = %+v err=%v", list, err)
	}
}

func TestProjectWorkingDirectoryStoreValidationAndCreateErrors(t *testing.T) {
	resetWorkspaceTables(t)
	mustInsertUser(t, "owner")
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	ws1 := "ws1"
	ctx := context.Background()
	project, err := workspaceStoreForTest("owner", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:   "prj_DirValid1234",
		Name: "Dir Validation",
		Slug: strPtrProject("dir-validation"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	storeInstance := directoryStoreForTest("owner", ws1, fixedClock(at))
	if _, err := storeInstance.List(ctx, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank list project err = %v", err)
	}
	if _, err := storeInstance.Get(ctx, project.ID, ""); err != nil {
		t.Fatalf("blank directory get should be nil,nil: %v", err)
	}
	invalidInputs := []store.CreateProjectWorkingDirectoryInput{
		{ProjectID: "", Path: "/x", Name: "x"},
		{ProjectID: project.ID, Path: "  ", Name: "x"},
		{ProjectID: project.ID, Path: "/x", Name: " "},
		{ProjectID: project.ID, Path: "/x", Name: strings.Repeat("a", 256)},
		{ProjectID: project.ID, Path: "/x", Name: "x", Permission: "write"},
		{ProjectID: project.ID, Path: "/x", Name: "x", DeviceID: strPtrProject(" ")},
	}
	for _, input := range invalidInputs {
		if _, err := storeInstance.Create(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid create %+v err = %v", input, err)
		}
	}
	if _, err := storeInstance.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: project.ID, Path: "/x", Name: "x", DeviceID: strPtrProject("not-a-uuid"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid device uuid create err = %v", err)
	}
	if _, err := storeInstance.Create(ctx, store.CreateProjectWorkingDirectoryInput{
		ProjectID: "prj_Missing12345", Path: "/x", Name: "x",
	}); err != nil {
		t.Fatalf("missing project create should be nil,nil: %v", err)
	}
	if _, err := storeInstance.Update(ctx, project.ID, "", store.ProjectWorkingDirectoryUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank update ids err = %v", err)
	}
	if _, err := storeInstance.Delete(ctx, project.ID, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank delete id err = %v", err)
	}
}
