package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectWorkStoreBindListUpdateRemoveScope(t *testing.T) {
	resetWorkTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider", "pmviewer", "editor"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 6, 3, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-pw-a", "owner", "PW Workspace A", "ws-pw-a", t0)
	seedWorkspace(t, "ws-pw-b", "outsider", "PW Workspace B", "ws-pw-b", t0)
	seedMember(t, "ws-pw-a", "member", "member", t0)
	seedMember(t, "ws-pw-a", "viewer", "viewer", t0)
	seedMember(t, "ws-pw-a", "pmviewer", "member", t0)
	seedMember(t, "ws-pw-a", "editor", "member", t0)

	seedWorkProject(t, "prj_pw_public", "ws-pw-a", "owner", "public")
	seedWorkProject(t, "prj_pw_private", "ws-pw-a", "owner", "private")
	seedWorkProject(t, "prj_pw_personal", "", "owner", "public")
	seedWorkProject(t, "prj_pw_other", "ws-pw-b", "outsider", "public")
	addTaskProjectMember(t, "prj_pw_public", "ws-pw-a", "pmviewer", "viewer")
	addTaskProjectMember(t, "prj_pw_private", "ws-pw-a", "member", "member")

	clock := &mutableProjectClock{now: t0}
	owner := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-pw-a"),
		Clock:       clock.Now,
	})
	memberWS := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "member",
		WorkspaceID: stringPtr("ws-pw-a"),
		Clock:       clock.Now,
	})
	personalOwner := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID: "owner",
		Clock:  clock.Now,
	})

	ownerPublic := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("owner-public"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "public",
	})
	ownerPrivate := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("owner-private"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "private",
	})
	memberPrivate := mustCreateWork(t, memberWS, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("member-private"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "private",
	})
	memberPublic := mustCreateWork(t, memberWS, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("member-public"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "public",
	})
	outsiderWork := mustCreateWork(t, store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID: "outsider", WorkspaceID: stringPtr("ws-pw-b"), Clock: clock.Now,
	}), store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("outsider-work"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "public",
	})
	personalWork := mustCreateWork(t, personalOwner, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("personal-work"),
		ToolName: "createWork", ToolIdentifier: "lobe-work",
	})

	_ = outsiderWork
	pw := func(userID, workspaceID string) *store.ProjectWorkStore {
		return store.NewProjectWorkStore(testDB, store.ProjectWorkStoreOptions{
			UserID:      userID,
			WorkspaceID: stringPtr(workspaceID),
			Clock:       clock.Now,
		})
	}
	ownerPW := pw("owner", "ws-pw-a")
	memberPW := pw("member", "ws-pw-a")
	viewerPW := pw("viewer", "ws-pw-a")
	pmViewerPW := pw("pmviewer", "ws-pw-a")
	editorPW := pw("editor", "ws-pw-a")
	outsiderPW := pw("outsider", "ws-pw-b")
	personalPW := store.NewProjectWorkStore(testDB, store.ProjectWorkStoreOptions{
		UserID: "owner",
		Clock:  clock.Now,
	})
	ctx := context.Background()

	// Add, then upsert sort_order in place.
	first, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public",
		WorkID:    ownerPublic.ID,
		SortOrder: int32Ptr(5),
	})
	if err != nil {
		t.Fatalf("add project work: %v", err)
	}
	if first.ID == "" || first.ProjectID != "prj_pw_public" ||
		first.WorkID != ownerPublic.ID || first.AddedByUserID == nil ||
		*first.AddedByUserID != "owner" || first.WorkspaceID == nil ||
		*first.WorkspaceID != "ws-pw-a" || first.SortOrder != 5 ||
		first.Work == nil || first.Work.ID != ownerPublic.ID {
		t.Fatalf("first binding = %+v", first)
	}
	clock.Advance(2 * time.Second)
	updatedBinding, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public",
		WorkID:    ownerPublic.ID,
		SortOrder: int32Ptr(9),
	})
	if err != nil {
		t.Fatalf("re-add project work: %v", err)
	}
	if updatedBinding.ID != first.ID ||
		updatedBinding.SortOrder != 9 ||
		!updatedBinding.CreatedAt.Equal(first.CreatedAt) ||
		!updatedBinding.UpdatedAt.After(first.UpdatedAt) ||
		updatedBinding.AddedByUserID == nil || *updatedBinding.AddedByUserID != "owner" {
		t.Fatalf("upserted binding = %+v (first %+v)", updatedBinding, first)
	}

	// Distinct bindings with a duplicate caller-supplied id conflict on pkey.
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ID:        first.ID,
		ProjectID: "prj_pw_public",
		WorkID:    memberPublic.ID,
	}); !errors.Is(err, store.ErrProjectWorkConflict) {
		t.Fatalf("duplicate binding id err = %v, want ErrProjectWorkConflict", err)
	}
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public",
		WorkID:    ownerPublic.ID,
		SortOrder: int32Ptr(-1),
	}); err != nil {
		t.Fatalf("negative sort order should be allowed (matches bigint-like int): %v", err)
	}
	// Restore sort order 9 for deterministic ordering below.
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public",
		WorkID:    ownerPublic.ID,
		SortOrder: int32Ptr(9),
	}); err != nil {
		t.Fatalf("restore sort order: %v", err)
	}

	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: ownerPrivate.ID,
		SortOrder: int32Ptr(0),
	}); err != nil {
		t.Fatalf("owner add own private work: %v", err)
	}
	if _, err := memberPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: memberPrivate.ID,
		SortOrder: int32Ptr(2),
	}); err != nil {
		t.Fatalf("member add own private work: %v", err)
	}
	if _, err := memberPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: ownerPrivate.ID,
	}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("member add owner private work err = %v, want ErrWorkNotFound", err)
	}
	if _, err := pmViewerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: ownerPublic.ID,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer add err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: ownerPublic.ID,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer add err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: ownerPublic.ID,
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider add err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_missing", WorkID: ownerPublic.ID,
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("missing project add err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: "wk_missing",
	}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("missing work add err = %v, want ErrWorkNotFound", err)
	}

	// Private project visibility: creator and project members may bind; other
	// members and viewers cannot see the project at all.
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_private", WorkID: ownerPrivate.ID,
	}); err != nil {
		t.Fatalf("owner add to private project: %v", err)
	}
	if _, err := memberPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_private", WorkID: memberPublic.ID,
	}); err != nil {
		t.Fatalf("project member add to private project: %v", err)
	}
	if _, err := viewerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_private", WorkID: memberPublic.ID,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer add to private project err = %v, want ErrPermissionDenied", err)
	}
	if _, err := editorPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_private", WorkID: memberPublic.ID,
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("non-member editor add to private project err = %v, want ErrWorkProjectNotFound", err)
	}

	// Personal project scope is separate from workspace scope.
	if _, err := personalPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_personal", WorkID: personalWork.ID,
	}); err != nil {
		t.Fatalf("personal add: %v", err)
	}
	if _, err := ownerPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_personal", WorkID: personalWork.ID,
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("workspace add to personal project err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, err := personalPW.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_pw_personal", WorkID: ownerPublic.ID,
	}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("personal add workspace work err = %v, want ErrWorkNotFound", err)
	}

	// Owner list: own private (sort 0) and own public (sort 9); member private
	// is hidden by visibility even though it is bound.
	ownerItems, ownerTotal, err := ownerPW.List(ctx, "prj_pw_public", 50, 0)
	if err != nil || ownerTotal != 2 || len(ownerItems) != 2 {
		t.Fatalf("owner list = %d total=%d err=%v", len(ownerItems), ownerTotal, err)
	}
	if ownerItems[0].WorkID != ownerPrivate.ID || ownerItems[1].WorkID != ownerPublic.ID {
		t.Fatalf("owner list order = %s, %s", ownerItems[0].WorkID, ownerItems[1].WorkID)
	}
	if ownerItems[0].Work == nil || ownerItems[1].Work == nil {
		t.Fatalf("owner list must carry joined works: %+v", ownerItems)
	}
	paged, total, err := ownerPW.List(ctx, "prj_pw_public", 1, 1)
	if err != nil || total != 2 || len(paged) != 1 || paged[0].WorkID != ownerPublic.ID {
		t.Fatalf("paged owner list = %+v total=%d err=%v", paged, total, err)
	}

	memberItems, memberTotal, err := memberPW.List(ctx, "prj_pw_public", 50, 0)
	if err != nil || memberTotal != 2 || len(memberItems) != 2 {
		t.Fatalf("member list = %d total=%d err=%v", len(memberItems), memberTotal, err)
	}
	if memberItems[0].WorkID != memberPrivate.ID || memberItems[1].WorkID != ownerPublic.ID {
		t.Fatalf("member list order = %s, %s", memberItems[0].WorkID, memberItems[1].WorkID)
	}

	viewerItems, viewerTotal, err := viewerPW.List(ctx, "prj_pw_public", 50, 0)
	if err != nil || viewerTotal != 1 || len(viewerItems) != 1 || viewerItems[0].WorkID != ownerPublic.ID {
		t.Fatalf("viewer list = %+v total=%d err=%v", viewerItems, viewerTotal, err)
	}
	if _, _, err := outsiderPW.List(ctx, "prj_pw_public", 50, 0); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider list err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, _, err := viewerPW.List(ctx, "prj_pw_private", 50, 0); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("viewer private project list err = %v, want ErrWorkProjectNotFound", err)
	}
	if privateItems, privateTotal, err := memberPW.List(ctx, "prj_pw_private", 50, 0); err != nil ||
		privateTotal != 1 || len(privateItems) != 1 || privateItems[0].WorkID != memberPublic.ID {
		t.Fatalf("member private project list = %+v total=%d err=%v", privateItems, privateTotal, err)
	}
	if _, _, err := ownerPW.List(ctx, "prj_pw_public", 101, 0); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("oversized list limit err = %v, want ErrInvalidInput", err)
	}
	if _, _, err := ownerPW.List(ctx, "prj_pw_public", 50, -1); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset err = %v, want ErrInvalidInput", err)
	}

	// Soft-deleted works drop out of the project list and come back on restore.
	if deleted, err := memberWS.SoftDelete(ctx, memberPublic.ID); err != nil || !deleted {
		t.Fatalf("soft delete bound work = %v err=%v", deleted, err)
	}
	if items, total, err := memberPW.List(ctx, "prj_pw_private", 50, 0); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("member private project list after trash = %+v total=%d err=%v", items, total, err)
	}
	if _, err := memberWS.Restore(ctx, memberPublic.ID); err != nil {
		t.Fatalf("restore bound work: %v", err)
	}
	if items, total, err := memberPW.List(ctx, "prj_pw_private", 50, 0); err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("member private project list after restore = %+v total=%d err=%v", items, total, err)
	}

	// Update sort_order, reject missing/permission/cross-scope.
	clock.Advance(2 * time.Second)
	patched, err := ownerPW.Update(ctx, "prj_pw_public", ownerPublic.ID, store.UpdateProjectWorkInput{
		SortOrder: store.SetOptional(int32(3)),
	})
	if err != nil {
		t.Fatalf("update project work: %v", err)
	}
	if patched.SortOrder != 3 || patched.Work == nil || patched.Work.ID != ownerPublic.ID ||
		!patched.UpdatedAt.After(updatedBinding.UpdatedAt) {
		t.Fatalf("patched binding = %+v", patched)
	}
	for _, call := range []struct {
		store *store.ProjectWorkStore
		id    string
	}{
		{ownerPW, "wk_missing"},
	} {
		if _, err := call.store.Update(ctx, "prj_pw_public", call.id, store.UpdateProjectWorkInput{}); !errors.Is(err, store.ErrProjectWorkNotFound) {
			t.Fatalf("update missing binding err = %v, want ErrProjectWorkNotFound", err)
		}
	}
	if _, err := pmViewerPW.Update(ctx, "prj_pw_public", ownerPublic.ID, store.UpdateProjectWorkInput{
		SortOrder: store.SetOptional(int32(1)),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewerPW.Update(ctx, "prj_pw_public", ownerPublic.ID, store.UpdateProjectWorkInput{
		SortOrder: store.SetOptional(int32(1)),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderPW.Update(ctx, "prj_pw_public", ownerPublic.ID, store.UpdateProjectWorkInput{
		SortOrder: store.SetOptional(int32(1)),
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider update err = %v, want ErrWorkProjectNotFound", err)
	}

	// Remove unbinds without deleting the Work row.
	if removed, err := ownerPW.Remove(ctx, "prj_pw_public", ownerPublic.ID); err != nil || !removed {
		t.Fatalf("remove project work = %v err=%v", removed, err)
	}
	if removed, err := ownerPW.Remove(ctx, "prj_pw_public", ownerPublic.ID); err != nil || removed {
		t.Fatalf("second remove project work = %v err=%v, want false/nil", removed, err)
	}
	if got, err := owner.FindByID(ctx, ownerPublic.ID); err != nil || got == nil || got.ID != ownerPublic.ID {
		t.Fatalf("work must survive unbind: %+v err=%v", got, err)
	}
	if _, err := pmViewerPW.Remove(ctx, "prj_pw_public", ownerPrivate.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer remove err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderPW.Remove(ctx, "prj_pw_public", ownerPrivate.ID); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider remove err = %v, want ErrWorkProjectNotFound", err)
	}

	// Deleting the project cascades its bindings through the schema FK.
	if got := countRows(t, "project_works", "project_id = $1", "prj_pw_private"); got != 2 {
		t.Fatalf("private project bindings = %d, want 2", got)
	}
	mustExecProjectSQL(t, `DELETE FROM projects WHERE id = $1`, "prj_pw_private")
	if got := countRows(t, "project_works", "project_id = $1", "prj_pw_private"); got != 0 {
		t.Fatalf("private project bindings after delete = %d, want 0", got)
	}

	nilStore := store.NewProjectWorkStore(nil, store.ProjectWorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-pw-a"),
	})
	if _, _, err := nilStore.List(ctx, "prj_pw_public", 50, 0); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store err = %v, want ErrNilDB", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ownerPW.Add(canceled, store.AddProjectWorkInput{
		ProjectID: "prj_pw_public", WorkID: ownerPublic.ID,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled add err = %v, want context.Canceled", err)
	}
}
