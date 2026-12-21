package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectChatGroupStoreBindingsFiltersPermissionsAndCascade(t *testing.T) {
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

	seedProjectOpsChatGroup(t, "cg_public_owner", "owner", &ws1, "public", "Owner Group", false)
	seedProjectOpsChatGroup(t, "cg_public_admin", "admin", &ws1, "public", "Admin Group", false)
	seedProjectOpsChatGroup(t, "cg_public_member", "member", &ws1, "public", "Member Group", false)
	seedProjectOpsChatGroup(t, "cg_private_owner", "owner", &ws1, "private", "Owner Private Group", false)
	seedProjectOpsChatGroup(t, "cg_private_member", "member", &ws1, "private", "Member Private Group", false)
	seedProjectOpsChatGroup(t, "cg_other_ws", "outsider", &ws2, "public", "Other Workspace Group", false)
	seedProjectOpsChatGroup(t, "cg_deleted", "owner", &ws1, "public", "Deleted Group", true)
	seedProjectOpsChatGroup(t, "cg_personal", "owner", nil, "private", "Personal Group", false)

	seedProjectOpsProject(t, "prj_cg_public", &ws1, "owner", "public", "active", nil)
	seedProjectOpsProject(t, "prj_cg_private", &ws1, "owner", "private", "active", nil)
	seedProjectOpsProject(t, "prj_cg_member", &ws1, "member", "private", "active", nil)
	seedProjectOpsProject(t, "prj_cg_other", &ws2, "outsider", "public", "active", nil)
	seedProjectOpsProject(t, "prj_cg_personal", nil, "owner", "public", "active", nil)

	ownerGroups := chatGroupStoreForTest("owner", ws1, clock.Now)
	adminGroups := chatGroupStoreForTest("admin", ws1, clock.Now)
	memberGroups := chatGroupStoreForTest("member", ws1, clock.Now)
	viewerGroups := chatGroupStoreForTest("viewer", ws1, clock.Now)
	outsiderGroups := chatGroupStoreForTest("outsider", ws2, clock.Now)
	personalGroups := chatGroupStoreForTest("owner", "", clock.Now)

	// Add visibility, shared-project and permission guards.
	if _, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_public", ChatGroupID: "cg_private_owner",
	}); !errors.Is(err, store.ErrProjectChatGroupSharedResource) {
		t.Fatalf("shared private group err = %v", err)
	}
	if _, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_public", ChatGroupID: "cg_private_member",
	}); !errors.Is(err, store.ErrProjectChatGroupChatGroupNotFound) {
		t.Fatalf("other private group err = %v", err)
	}
	for _, chatGroupID := range []string{"cg_deleted", "cg_other_ws", "cg_missing"} {
		if _, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
			ProjectID: "prj_cg_public", ChatGroupID: chatGroupID,
		}); !errors.Is(err, store.ErrProjectChatGroupChatGroupNotFound) {
			t.Fatalf("inaccessible group %s err = %v", chatGroupID, err)
		}
	}
	if _, err := viewerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_public", ChatGroupID: "cg_public_admin",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer add err = %v", err)
	}
	if _, err := memberGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_public", ChatGroupID: "cg_public_member",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member public project add err = %v", err)
	}
	if _, err := outsiderGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_public", ChatGroupID: "cg_public_owner",
	}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider add err = %v", err)
	}
	if _, err := adminGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_private", ChatGroupID: "cg_private_owner",
	}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("admin private project err = %v", err)
	}
	// Private projects accept private groups, including a member's own project.
	privateBinding, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ID:             "44444444-4444-4444-4444-444444444444",
		ProjectID:      "prj_cg_private",
		ChatGroupID:    "cg_private_owner",
		Role:           strPtrProject("  delivery  "),
		Responsibility: strPtrProject("   "),
		Enabled:        boolPtrProject(false),
		SortOrder:      int32PtrProject(3),
	})
	if err != nil || privateBinding == nil ||
		privateBinding.ID != "44444444-4444-4444-4444-444444444444" ||
		privateBinding.WorkspaceID == nil || *privateBinding.WorkspaceID != ws1 ||
		privateBinding.AddedByUserID == nil || *privateBinding.AddedByUserID != "owner" ||
		privateBinding.Role == nil || *privateBinding.Role != "delivery" ||
		privateBinding.Responsibility != nil || privateBinding.Enabled ||
		privateBinding.SortOrder != 3 ||
		!privateBinding.AccessedAt.Equal(at) || !privateBinding.CreatedAt.Equal(at) {
		t.Fatalf("private chat group binding = %+v err=%v", privateBinding, err)
	}
	if got, err := memberGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_member", ChatGroupID: "cg_private_member",
	}); err != nil || got == nil {
		t.Fatalf("member own private project binding = %+v err=%v", got, err)
	}

	// Add/upsert preserves id, creator, workspace, created_at and accessed_at.
	clock.Advance(time.Minute)
	first, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID:      "prj_cg_public",
		ChatGroupID:    "cg_public_member",
		Role:           strPtrProject("builder"),
		Responsibility: strPtrProject("Builds deliverables"),
		SortOrder:      int32PtrProject(2),
	})
	if err != nil || first == nil || len(first.ID) != 36 || !first.Enabled ||
		!first.CreatedAt.Equal(clock.Now()) || !first.AccessedAt.Equal(clock.Now()) {
		t.Fatalf("first chat group binding = %+v err=%v", first, err)
	}
	clock.Advance(time.Minute)
	upserted, err := adminGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID:      "prj_cg_public",
		ChatGroupID:    "cg_public_member",
		Role:           strPtrProject("reviewer"),
		Responsibility: strPtrProject("Reviews deliverables"),
		Enabled:        boolPtrProject(false),
		SortOrder:      int32PtrProject(9),
	})
	if err != nil || upserted == nil || upserted.ID != first.ID ||
		upserted.AddedByUserID == nil || *upserted.AddedByUserID != "owner" ||
		upserted.Role == nil || *upserted.Role != "reviewer" ||
		upserted.Responsibility == nil || *upserted.Responsibility != "Reviews deliverables" ||
		upserted.Enabled || upserted.SortOrder != 9 ||
		!upserted.CreatedAt.Equal(first.CreatedAt) ||
		!upserted.AccessedAt.Equal(first.AccessedAt) ||
		!upserted.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("upserted chat group binding = %+v err=%v", upserted, err)
	}
	clock.Advance(time.Minute)
	second, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_public", ChatGroupID: "cg_public_admin",
		SortOrder: int32PtrProject(0),
	})
	if err != nil {
		t.Fatalf("add second chat group binding: %v", err)
	}
	if _, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ID:          second.ID,
		ProjectID:   "prj_cg_private",
		ChatGroupID: "cg_public_owner",
	}); !errors.Is(err, store.ErrProjectChatGroupConflict) {
		t.Fatalf("duplicate explicit id err = %v", err)
	}
	if _, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_private", ChatGroupID: "cg_public_owner",
		Role: strPtrProject(strings.Repeat("r", 101)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long role err = %v", err)
	}
	if _, err := ownerGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_private", ChatGroupID: "cg_public_owner",
		Responsibility: strPtrProject(strings.Repeat("r", 1001)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long responsibility err = %v", err)
	}

	// Hidden private binding visibility on a public project.
	mustExecProjectSQL(t, `
		INSERT INTO project_chat_groups (
			id, project_id, chat_group_id, added_by_user_id, workspace_id, role,
			enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES (
			'55555555-5555-5555-5555-555555555555', $1, $2, 'owner', $3,
			'hidden', true, 1, $4, $4, $4
		)`, "prj_cg_public", "cg_private_owner", ws1, at)

	ownerList, ownerTotal, err := ownerGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{})
	if err != nil || ownerTotal != 3 || len(ownerList) != 3 {
		t.Fatalf("owner chat list = %+v total=%d err=%v", ownerList, ownerTotal, err)
	}
	if ownerList[0].ChatGroupID != "cg_public_admin" ||
		ownerList[1].ChatGroupID != "cg_private_owner" ||
		ownerList[2].ChatGroupID != "cg_public_member" {
		t.Fatalf("owner chat list order = %+v", ownerList)
	}
	memberList, memberTotal, err := memberGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{})
	if err != nil || memberTotal != 2 || len(memberList) != 2 {
		t.Fatalf("member chat list = %+v total=%d err=%v", memberList, memberTotal, err)
	}
	for _, item := range memberList {
		if item.ChatGroupID == "cg_private_owner" {
			t.Fatalf("member saw private chat group binding: %+v", item)
		}
	}
	filteredEnabled, enabledTotal, err := viewerGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{Enabled: boolPtrProject(false)})
	if err != nil || enabledTotal != 1 || len(filteredEnabled) != 1 ||
		filteredEnabled[0].ChatGroupID != "cg_public_member" {
		t.Fatalf("enabled filter = %+v total=%d err=%v", filteredEnabled, enabledTotal, err)
	}
	nullRoleList, nullRoleTotal, err := viewerGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{Role: strPtrProject("")})
	if err != nil || nullRoleTotal != 1 || len(nullRoleList) != 1 ||
		nullRoleList[0].ChatGroupID != "cg_public_admin" {
		t.Fatalf("null role filter = %+v total=%d err=%v", nullRoleList, nullRoleTotal, err)
	}
	searched, searchedTotal, err := viewerGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{Search: "ADMIN GROUP"})
	if err != nil || searchedTotal != 1 || len(searched) != 1 ||
		searched[0].ChatGroupID != "cg_public_admin" {
		t.Fatalf("search filter = %+v total=%d err=%v", searched, searchedTotal, err)
	}
	paged, pagedTotal, err := viewerGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{Limit: 2, Offset: 0})
	if err != nil || pagedTotal != 2 || len(paged) != 2 ||
		paged[0].ChatGroupID != "cg_public_admin" ||
		paged[1].ChatGroupID != "cg_public_member" {
		t.Fatalf("paged chat list = %+v total=%d err=%v", paged, pagedTotal, err)
	}
	if _, _, err := outsiderGroups.List(ctx, "prj_cg_public",
		store.ListProjectChatGroupsParams{}); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("outsider chat list err = %v", err)
	}

	// Get.
	if got, err := viewerGroups.Get(ctx, "prj_cg_public", "cg_public_member"); err != nil ||
		got.ID != first.ID {
		t.Fatalf("get chat group binding = %+v err=%v", got, err)
	}
	if _, err := memberGroups.Get(ctx, "prj_cg_public", "cg_private_owner"); !errors.Is(
		err, store.ErrProjectChatGroupNotFound,
	) {
		t.Fatalf("member get hidden chat group err = %v", err)
	}
	if _, err := viewerGroups.Get(ctx, "prj_cg_public", "cg_missing"); !errors.Is(
		err, store.ErrProjectChatGroupNotFound,
	) {
		t.Fatalf("missing chat group binding err = %v", err)
	}

	// Update and project-member override.
	clock.Advance(time.Minute)
	updated, err := adminGroups.Update(ctx, "prj_cg_public", "cg_public_member",
		store.UpdateProjectChatGroupInput{
			Enabled:        store.SetOptional(true),
			Role:           store.ClearOptional[*string](),
			Responsibility: store.SetOptional(strPtrProject("  Reviewer  ")),
			SortOrder:      store.SetOptional(int32(7)),
		})
	if err != nil || updated == nil || !updated.Enabled ||
		updated.Role != nil || updated.Responsibility == nil ||
		*updated.Responsibility != "Reviewer" || updated.SortOrder != 7 ||
		!updated.CreatedAt.Equal(first.CreatedAt) ||
		!updated.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated chat group binding = %+v err=%v", updated, err)
	}
	if _, err := ownerGroups.Update(ctx, "prj_cg_public", "cg_missing",
		store.UpdateProjectChatGroupInput{}); !errors.Is(err, store.ErrProjectChatGroupNotFound) {
		t.Fatalf("update missing chat group err = %v", err)
	}
	if _, err := memberGroups.Update(ctx, "prj_cg_public", "cg_public_member",
		store.UpdateProjectChatGroupInput{Enabled: store.SetOptional(false)}); !errors.Is(
		err, store.ErrPermissionDenied,
	) {
		t.Fatalf("member update chat group err = %v", err)
	}
	seedProjectOpsProjectMember(t, "prj_cg_public", ws1, "member", "admin")
	if _, err := memberGroups.Update(ctx, "prj_cg_public", "cg_public_member",
		store.UpdateProjectChatGroupInput{SortOrder: store.SetOptional(int32(4))}); err != nil {
		t.Fatalf("project admin override update chat group err = %v", err)
	}
	mustExecProjectSQL(t, `DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`,
		"prj_cg_public", "member")

	// Remove.
	if removed, err := memberGroups.Remove(ctx, "prj_cg_public", "cg_public_admin"); !errors.Is(
		err, store.ErrPermissionDenied,
	) || removed {
		t.Fatalf("member remove chat group = %v err=%v", removed, err)
	}
	if removed, err := adminGroups.Remove(ctx, "prj_cg_public", "cg_public_admin"); err != nil || !removed {
		t.Fatalf("admin remove chat group = %v err=%v", removed, err)
	}
	if removed, err := adminGroups.Remove(ctx, "prj_cg_public", "cg_public_admin"); err != nil || removed {
		t.Fatalf("remove missing chat group = %v err=%v", removed, err)
	}

	// Personal scope isolation.
	personalBinding, err := personalGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID:   "prj_cg_personal",
		ChatGroupID: "cg_personal",
	})
	if err != nil || personalBinding == nil || personalBinding.WorkspaceID != nil {
		t.Fatalf("personal chat group binding = %+v err=%v", personalBinding, err)
	}
	if _, err := personalGroups.Add(ctx, store.AddProjectChatGroupInput{
		ProjectID: "prj_cg_personal", ChatGroupID: "cg_public_owner",
	}); !errors.Is(err, store.ErrProjectChatGroupChatGroupNotFound) {
		t.Fatalf("workspace chat group in personal project err = %v", err)
	}
	if _, _, err := chatGroupStoreForTest("outsider", "", clock.Now).List(
		ctx, "prj_cg_personal", store.ListProjectChatGroupsParams{},
	); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("personal outsider chat list err = %v", err)
	}

	// Chat group deletion and project deletion cascades.
	if got := countRows(t, "project_chat_groups",
		"project_id = $1 AND chat_group_id = $2",
		"prj_cg_public", "cg_public_member"); got != 1 {
		t.Fatalf("binding before chat group cascade = %d", got)
	}
	mustExecProjectSQL(t, `DELETE FROM chat_groups WHERE id = $1`, "cg_public_member")
	if got := countRows(t, "project_chat_groups",
		"project_id = $1 AND chat_group_id = $2",
		"prj_cg_public", "cg_public_member"); got != 0 {
		t.Fatalf("binding after chat group cascade = %d", got)
	}
	mustExecProjectSQL(t, `DELETE FROM projects WHERE id = $1`, "prj_cg_public")
	if got := countRows(t, "project_chat_groups", "project_id = $1", "prj_cg_public"); got != 0 {
		t.Fatalf("bindings after project cascade = %d", got)
	}
}
