package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func environmentStoreForTest(
	userID, workspaceID string,
	clock func() time.Time,
) *store.ProjectEnvironmentStore {
	var pin *string
	if workspaceID != "" {
		pin = &workspaceID
	}
	return store.NewProjectEnvironmentStore(testDB, store.ProjectEnvironmentStoreOptions{
		UserID:      userID,
		WorkspaceID: pin,
		Clock:       clock,
	})
}

func TestProjectEnvironmentStoreLinkDefaultsUpdateRemoveAndScope(t *testing.T) {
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
		devicePublic = "11111111-1111-1111-1111-111111111111"
		envPublic    = "22222222-2222-2222-2222-222222222222"
		envMemberPrv = "33333333-3333-3333-3333-333333333333"
		envOwnerPrv  = "44444444-4444-4444-4444-444444444444"
		envOtherWs   = "55555555-5555-5555-5555-555555555555"
		envPersonal  = "66666666-6666-6666-6666-666666666666"
		envThird     = "77777777-7777-7777-7777-777777777777"
		envAdminPrv  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
		instanceOne  = "88888888-8888-8888-8888-888888888888"
		instanceTwo  = "99999999-9999-9999-9999-999999999999"
		instanceEnv3 = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	)
	seedProjectDevice(t, devicePublic, "owner", &ws1, "public")
	seedProjectEnvironment(t, envPublic, "owner", &ws1, nil, "public")
	seedProjectEnvironment(t, envMemberPrv, "member", &ws1, nil, "private")
	seedProjectEnvironment(t, envOwnerPrv, "owner", &ws1, nil, "private")
	seedProjectEnvironment(t, envOtherWs, "outsider", &ws2, nil, "public")
	seedProjectEnvironment(t, envPersonal, "owner", nil, nil, "private")
	seedProjectEnvironment(t, envThird, "owner", &ws1, nil, "public")
	seedProjectEnvironment(t, envAdminPrv, "admin", &ws1, nil, "private")
	seedProjectInstance(t, instanceOne, envPublic, devicePublic, "/work/one")
	seedProjectInstance(t, instanceTwo, envPublic, devicePublic, "/work/two")
	seedProjectInstance(t, instanceEnv3, envThird, devicePublic, "/work/three")

	clock := &mutableProjectClock{now: at}
	ctx := context.Background()
	ownerStore := workspaceStoreForTest("owner", ws1, clock.Now)
	project, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_Envs12345678",
		Name: "Envs Project",
		Slug: strPtrProject("envs-project"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	privateProject, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:         "prj_EnvPriv12345",
		Name:       "Private Envs",
		Slug:       strPtrProject("envs-private"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create private project: %v", err)
	}
	otherProject, err := ownerStore.Create(ctx, store.CreateProjectInput{
		ID:   "prj_EnvsOther123",
		Name: "Other Project Owns Env",
		Slug: strPtrProject("envs-other"),
	})
	if err != nil {
		t.Fatalf("create other project: %v", err)
	}
	ownedEnv := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	seedProjectEnvironment(t, ownedEnv, "owner", &ws1, &otherProject.ID, "public")
	personalProject, err := workspaceStoreForTest("owner", "", clock.Now).Create(ctx, store.CreateProjectInput{
		ID:   "prj_EnvPers12345",
		Name: "Personal Envs",
		Slug: strPtrProject("envs-personal"),
	})
	if err != nil {
		t.Fatalf("create personal project: %v", err)
	}

	memberEnvs := environmentStoreForTest("member", ws1, clock.Now)
	link, err := memberEnvs.Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envPublic,
	})
	if err != nil || link == nil {
		t.Fatalf("add env link: %+v err=%v", link, err)
	}
	if len(link.ID) != 36 || link.ProjectID != project.ID || link.EnvironmentID != envPublic ||
		link.WorkspaceID == nil || *link.WorkspaceID != ws1 ||
		link.AddedByUserID == nil || *link.AddedByUserID != "member" ||
		!link.Enabled || link.IsDefault || link.SortOrder != 0 || link.DefaultInstanceID != nil {
		t.Fatalf("created env link = %+v", link)
	}
	if !link.CreatedAt.Equal(at) || !link.UpdatedAt.Equal(at) || !link.AccessedAt.Equal(at) {
		t.Fatalf("link timestamps = %+v", link)
	}

	// Upsert same (project, environment) updates settings, keeps id/creator/created_at.
	clock.Advance(time.Minute)
	upserted, err := environmentStoreForTest("admin", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:         project.ID,
		EnvironmentID:     envPublic,
		DefaultInstanceID: strPtrProject(instanceTwo),
		Enabled:           boolPtrProject(false),
		IsDefault:         boolPtrProject(false),
		SortOrder:         int32PtrProject(7),
	})
	if err != nil || upserted == nil || upserted.ID != link.ID {
		t.Fatalf("upsert env link = %+v err=%v", upserted, err)
	}
	if upserted.Enabled || upserted.IsDefault || upserted.SortOrder != 7 ||
		upserted.DefaultInstanceID == nil || *upserted.DefaultInstanceID != instanceTwo ||
		upserted.AddedByUserID == nil || *upserted.AddedByUserID != "member" ||
		!upserted.CreatedAt.Equal(at) || !upserted.UpdatedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("upserted env link fields = %+v", upserted)
	}
	if got := countRows(t, "project_environments", "project_id = $1 AND environment_id = $2::uuid", project.ID, envPublic); got != 1 {
		t.Fatalf("upserted link row count = %d", got)
	}

	// Member links own private environment to public project.
	memberPrivateLink, err := memberEnvs.Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envMemberPrv,
	})
	if err != nil || memberPrivateLink == nil {
		t.Fatalf("add member private env = %+v err=%v", memberPrivateLink, err)
	}
	// A member can link their own private environment; another member's private
	// environment is invisible.
	if _, err := environmentStoreForTest("admin", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envAdminPrv,
	}); err != nil {
		t.Fatalf("admin link own visible private env: %v", err)
	}
	// Private environment of another user is rejected for owner (not visible).
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envMemberPrv,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("link another's private env err = %v", err)
	}

	// Default switching across links.
	thirdLink, err := memberEnvs.Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envThird,
		IsDefault:     boolPtrProject(true),
		SortOrder:     int32PtrProject(1),
	})
	if err != nil || thirdLink == nil || !thirdLink.IsDefault || !thirdLink.Enabled {
		t.Fatalf("add default link = %+v err=%v", thirdLink, err)
	}
	firstAfterDefault, err := memberEnvs.Get(ctx, project.ID, link.ID)
	if err != nil || firstAfterDefault == nil || firstAfterDefault.IsDefault {
		t.Fatalf("first link after default switch = %+v err=%v", firstAfterDefault, err)
	}
	// Setting another link default clears third.
	firstDefault, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		Enabled:   store.SetOptional(true),
		IsDefault: store.SetOptional(true),
		SortOrder: store.SetOptional(int32(0)),
	})
	if err != nil || firstDefault == nil || !firstDefault.IsDefault || !firstDefault.Enabled {
		t.Fatalf("update first default = %+v err=%v", firstDefault, err)
	}
	thirdAfter, err := memberEnvs.Get(ctx, project.ID, thirdLink.ID)
	if err != nil || thirdAfter == nil || thirdAfter.IsDefault {
		t.Fatalf("third after default switch = %+v err=%v", thirdAfter, err)
	}
	if got := countRows(t, "project_environments", "project_id = $1 AND is_default = true", project.ID); got != 1 {
		t.Fatalf("default environment count = %d", got)
	}

	// Update clear default_instance, re-set, and clear is_default.
	clearedInstance, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		DefaultInstanceID: store.ClearOptional[*string](),
	})
	if err != nil || clearedInstance == nil || clearedInstance.DefaultInstanceID != nil {
		t.Fatalf("clear default instance = %+v err=%v", clearedInstance, err)
	}
	setInstance, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		DefaultInstanceID: store.SetOptional(strPtrProject(instanceOne)),
	})
	if err != nil || setInstance == nil || setInstance.DefaultInstanceID == nil || *setInstance.DefaultInstanceID != instanceOne {
		t.Fatalf("set default instance = %+v err=%v", setInstance, err)
	}
	// Disabling default directly is invalid; unset default then disable works.
	if _, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		Enabled: store.SetOptional(false),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("disable default link err = %v", err)
	}
	disabled, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		Enabled:   store.SetOptional(false),
		IsDefault: store.SetOptional(false),
	})
	if err != nil || disabled == nil || disabled.Enabled || disabled.IsDefault {
		t.Fatalf("disable non-default = %+v err=%v", disabled, err)
	}
	// Updating missing link returns nil; invalid default instance rejected.
	if got, err := memberEnvs.Update(ctx, project.ID, "cccccccc-cccc-cccc-cccc-cccccccccccc", store.UpdateProjectEnvironmentInput{}); err != nil || got != nil {
		t.Fatalf("missing update = %+v err=%v", got, err)
	}
	if _, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		DefaultInstanceID: store.SetOptional(strPtrProject(instanceEnv3)),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("instance of another env err = %v", err)
	}
	if _, err := memberEnvs.Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{
		DefaultInstanceID: store.SetOptional(strPtrProject(" ")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank default instance err = %v", err)
	}

	// List ordering and Get.
	list, err := memberEnvs.List(ctx, project.ID)
	if err != nil || len(list) != 4 {
		t.Fatalf("list env links = %+v err=%v", list, err)
	}
	// sort orders: first link 0, third 1, owner private 0 (created earlier/later ordering by created_at)
	if list[0].SortOrder > list[1].SortOrder || list[1].SortOrder > list[2].SortOrder {
		t.Fatalf("env link list not sorted: %+v", list)
	}
	if got, err := memberEnvs.Get(ctx, project.ID, link.ID); err != nil || got == nil || got.ID != link.ID {
		t.Fatalf("get env link = %+v err=%v", got, err)
	}
	if got, err := memberEnvs.Get(ctx, project.ID, "not-a-uuid"); !errors.Is(err, store.ErrInvalidInput) || got != nil {
		t.Fatalf("invalid uuid get = %+v err=%v", got, err)
	}
	if got, err := memberEnvs.Get(ctx, project.ID, "cccccccc-cccc-cccc-cccc-cccccccccccc"); err != nil || got != nil {
		t.Fatalf("missing get = %+v err=%v", got, err)
	}

	// Scope validation on add.
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envOtherWs,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross workspace env err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envPersonal,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("personal env in workspace project err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: ownedEnv,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("other project's env err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     otherProject.ID,
		EnvironmentID: ownedEnv,
	}); err != nil {
		t.Fatalf("own project's env link err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:         project.ID,
		EnvironmentID:     envPublic,
		DefaultInstanceID: strPtrProject("dddddddd-dddd-dddd-dddd-dddddddddddd"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing default instance err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: envPublic,
		Enabled:       boolPtrProject(false),
		IsDefault:     boolPtrProject(true),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("default disabled add err = %v", err)
	}
	// Duplicate explicit id across a different environment maps to pkey conflict.
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ID:                link.ID,
		ProjectID:         project.ID,
		EnvironmentID:     envPublic,
		DefaultInstanceID: strPtrProject(instanceTwo),
	}); err != nil {
		t.Fatalf("same natural key with explicit id upsert err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ID:            link.ID,
		ProjectID:     project.ID,
		EnvironmentID: envOwnerPrv,
	}); !errors.Is(err, store.ErrProjectEnvironmentIDConflict) {
		t.Fatalf("duplicate link id conflict err = %v", err)
	}
	if _, err := environmentStoreForTest("owner", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     project.ID,
		EnvironmentID: "not-a-uuid",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid environment uuid err = %v", err)
	}

	// Permission and isolation boundaries.
	for _, actor := range []string{"member", "viewer"} {
		if got, err := environmentStoreForTest(actor, ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
			ProjectID: privateProject.ID, EnvironmentID: envPublic,
		}); err != nil || got != nil {
			t.Fatalf("%s private project add = %+v err=%v", actor, got, err)
		}
	}
	if _, err := environmentStoreForTest("viewer", ws1, clock.Now).Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID: project.ID, EnvironmentID: envPublic,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer add err = %v", err)
	}
	if _, err := environmentStoreForTest("viewer", ws1, clock.Now).Update(ctx, project.ID, link.ID, store.UpdateProjectEnvironmentInput{SortOrder: store.SetOptional(int32(2))}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update err = %v", err)
	}
	if _, err := environmentStoreForTest("viewer", ws1, clock.Now).Remove(ctx, project.ID, link.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer remove err = %v", err)
	}
	outsiderEnvs := environmentStoreForTest("outsider", ws2, clock.Now)
	if list, err := outsiderEnvs.List(ctx, project.ID); err != nil || list != nil {
		t.Fatalf("cross workspace list = %+v err=%v", list, err)
	}
	if got, err := outsiderEnvs.Get(ctx, project.ID, link.ID); err != nil || got != nil {
		t.Fatalf("cross workspace get = %+v err=%v", got, err)
	}
	if got, err := outsiderEnvs.Add(ctx, store.AddProjectEnvironmentInput{ProjectID: project.ID, EnvironmentID: envOtherWs}); err != nil || got != nil {
		t.Fatalf("cross workspace add = %+v err=%v", got, err)
	}
	if _, err := outsiderEnvs.Remove(ctx, project.ID, link.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross workspace remove err = %v", err)
	}
	if got, err := memberEnvs.Update(ctx, privateProject.ID, link.ID, store.UpdateProjectEnvironmentInput{}); err != nil || got != nil {
		t.Fatalf("member private update = %+v err=%v", got, err)
	}

	// Personal project links only personal environments owned by the actor.
	personalEnvs := environmentStoreForTest("owner", "", clock.Now)
	personalLink, err := personalEnvs.Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     personalProject.ID,
		EnvironmentID: envPersonal,
	})
	if err != nil || personalLink == nil || personalLink.WorkspaceID != nil {
		t.Fatalf("personal env link = %+v err=%v", personalLink, err)
	}
	if _, err := personalEnvs.Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID:     personalProject.ID,
		EnvironmentID: envPublic,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("workspace env in personal project err = %v", err)
	}
	if list, err := personalEnvs.List(ctx, personalProject.ID); err != nil || len(list) != 1 || list[0].ID != personalLink.ID {
		t.Fatalf("personal env list = %+v err=%v", list, err)
	}
	if list, err := memberEnvs.List(ctx, personalProject.ID); err != nil || list != nil {
		t.Fatalf("personal project from workspace list = %+v err=%v", list, err)
	}

	// Remove links; environment rows stay intact; missing link false.
	if removed, err := memberEnvs.Remove(ctx, project.ID, thirdLink.ID); err != nil || !removed {
		t.Fatalf("remove third link = %v err=%v", removed, err)
	}
	if removed, err := memberEnvs.Remove(ctx, project.ID, thirdLink.ID); err != nil || removed {
		t.Fatalf("second remove = %v err=%v", removed, err)
	}
	if got := countRows(t, "environments", "id = $1::uuid", envThird); got != 1 {
		t.Fatalf("environment row should remain after unlink: %d", got)
	}
	if removed, err := personalEnvs.Remove(ctx, personalProject.ID, personalLink.ID); err != nil || !removed {
		t.Fatalf("remove personal link = %v err=%v", removed, err)
	}
}

func TestProjectEnvironmentStoreValidation(t *testing.T) {
	resetWorkspaceTables(t)
	mustInsertUser(t, "owner")
	at := projectTime(0)
	seedProjectWorkspace(t, "ws1", "owner", at)
	ws1 := "ws1"
	ctx := context.Background()
	project, err := workspaceStoreForTest("owner", ws1, fixedClock(at)).Create(ctx, store.CreateProjectInput{
		ID:   "prj_EnvValid1234",
		Name: "Env Validation",
		Slug: strPtrProject("env-validation"),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	storeInstance := environmentStoreForTest("owner", ws1, fixedClock(at))
	if _, err := storeInstance.List(ctx, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank list project err = %v", err)
	}
	if _, err := storeInstance.Get(ctx, project.ID, ""); err != nil {
		t.Fatalf("blank get should be nil,nil: %v", err)
	}
	invalidAdds := []store.AddProjectEnvironmentInput{
		{ProjectID: "", EnvironmentID: "22222222-2222-2222-2222-222222222222"},
		{ProjectID: project.ID, EnvironmentID: " "},
	}
	for _, input := range invalidAdds {
		if _, err := storeInstance.Add(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid add %+v err = %v", input, err)
		}
	}
	if _, err := storeInstance.Update(ctx, project.ID, "", store.UpdateProjectEnvironmentInput{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank update ids err = %v", err)
	}
	if _, err := storeInstance.Remove(ctx, "", "id"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank remove project err = %v", err)
	}
	if _, err := storeInstance.Remove(ctx, project.ID, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank remove id err = %v", err)
	}
	if got, err := storeInstance.Add(ctx, store.AddProjectEnvironmentInput{
		ProjectID: "prj_Missing12345", EnvironmentID: "22222222-2222-2222-2222-222222222222",
	}); err != nil || got != nil {
		t.Fatalf("missing project add = %+v err=%v", got, err)
	}
}
