package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestProjectKnowledgeBaseStoreBindListUpdateRemoveScope(t *testing.T) {
	resetWorkTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider", "pmviewer", "editor"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 6, 4, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-pkb-a", "owner", "PKB Workspace A", "ws-pkb-a", t0)
	seedWorkspace(t, "ws-pkb-b", "outsider", "PKB Workspace B", "ws-pkb-b", t0)
	seedMember(t, "ws-pkb-a", "member", "member", t0)
	seedMember(t, "ws-pkb-a", "viewer", "viewer", t0)
	seedMember(t, "ws-pkb-a", "pmviewer", "member", t0)
	seedMember(t, "ws-pkb-a", "editor", "member", t0)

	seedWorkProject(t, "prj_kb_public", "ws-pkb-a", "owner", "public")
	seedWorkProject(t, "prj_kb_private", "ws-pkb-a", "owner", "private")
	seedWorkProject(t, "prj_kb_personal", "", "owner", "public")
	seedWorkProject(t, "prj_kb_other", "ws-pkb-b", "outsider", "public")
	addTaskProjectMember(t, "prj_kb_public", "ws-pkb-a", "pmviewer", "viewer")
	addTaskProjectMember(t, "prj_kb_private", "ws-pkb-a", "member", "member")

	seedWorkKnowledgeBase(t, "kb_public_owner", "ws-pkb-a", "owner", "public", nil, false)
	seedWorkKnowledgeBase(t, "kb_private_owner", "ws-pkb-a", "owner", "private", nil, false)
	seedWorkKnowledgeBase(t, "kb_public_member", "ws-pkb-a", "member", "public", nil, false)
	seedWorkKnowledgeBase(t, "kb_private_member", "ws-pkb-a", "member", "private", nil, false)
	seedWorkKnowledgeBase(t, "kb_agent", "ws-pkb-a", "owner", "public", stringPtr("agent"), false)
	seedWorkKnowledgeBase(t, "kb_project", "ws-pkb-a", "owner", "public", stringPtr("project"), false)
	seedWorkKnowledgeBase(t, "kb_trashed", "ws-pkb-a", "owner", "public", nil, true)
	seedWorkKnowledgeBase(t, "kb_other", "ws-pkb-b", "outsider", "public", nil, false)
	seedWorkKnowledgeBase(t, "kb_personal", "", "owner", "public", nil, false)

	clock := &mutableProjectClock{now: t0}
	pkb := func(userID, workspaceID string) *store.ProjectKnowledgeBaseStore {
		return store.NewProjectKnowledgeBaseStore(
			testDB,
			store.ProjectKnowledgeBaseStoreOptions{
				UserID:      userID,
				WorkspaceID: stringPtr(workspaceID),
				Clock:       clock.Now,
			},
		)
	}
	ownerKB := pkb("owner", "ws-pkb-a")
	memberKB := pkb("member", "ws-pkb-a")
	viewerKB := pkb("viewer", "ws-pkb-a")
	pmViewerKB := pkb("pmviewer", "ws-pkb-a")
	editorKB := pkb("editor", "ws-pkb-a")
	outsiderKB := pkb("outsider", "ws-pkb-b")
	personalKB := store.NewProjectKnowledgeBaseStore(
		testDB,
		store.ProjectKnowledgeBaseStoreOptions{UserID: "owner", Clock: clock.Now},
	)
	ctx := context.Background()

	// Add with defaults, then upsert enabled/sort_order in place.
	first, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_owner",
	})
	if err != nil {
		t.Fatalf("add project knowledge base: %v", err)
	}
	if first.ID == "" || len(first.ID) != 36 ||
		first.ProjectID != "prj_kb_public" ||
		first.KnowledgeBaseID != "kb_public_owner" ||
		first.AddedByUserID == nil || *first.AddedByUserID != "owner" ||
		first.WorkspaceID == nil || *first.WorkspaceID != "ws-pkb-a" ||
		!first.Enabled || first.SortOrder != 0 {
		t.Fatalf("first binding = %+v", first)
	}
	clock.Advance(2 * time.Second)
	enabled := false
	updatedBinding, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_owner",
		Enabled:         &enabled,
		SortOrder:       int32Ptr(7),
	})
	if err != nil {
		t.Fatalf("re-add project knowledge base: %v", err)
	}
	if updatedBinding.ID != first.ID ||
		updatedBinding.Enabled ||
		updatedBinding.SortOrder != 7 ||
		!updatedBinding.CreatedAt.Equal(first.CreatedAt) ||
		!updatedBinding.UpdatedAt.After(first.UpdatedAt) ||
		updatedBinding.AddedByUserID == nil || *updatedBinding.AddedByUserID != "owner" {
		t.Fatalf("upserted binding = %+v (first %+v)", updatedBinding, first)
	}

	// Duplicate caller-supplied binding id conflicts on pkey.
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ID:              first.ID,
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_member",
	}); !errors.Is(err, store.ErrProjectKnowledgeBaseConflict) {
		t.Fatalf("duplicate binding id err = %v, want ErrProjectKnowledgeBaseConflict", err)
	}

	// Shared workspace project only accepts public knowledge bases.
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_private_owner",
	}); !errors.Is(err, store.ErrWorkSharedResource) {
		t.Fatalf("private kb on public project err = %v, want ErrWorkSharedResource", err)
	}
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_private",
		KnowledgeBaseID: "kb_private_owner",
	}); err != nil {
		t.Fatalf("private kb on private project: %v", err)
	}
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_private",
		KnowledgeBaseID: "kb_public_member",
	}); err != nil {
		t.Fatalf("public member kb on private project: %v", err)
	}

	// Dedicated, trashed, cross-scope and missing knowledge bases are invisible.
	for _, kbID := range []string{"kb_agent", "kb_project", "kb_trashed", "kb_other", "kb_missing"} {
		if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
			ProjectID:       "prj_kb_public",
			KnowledgeBaseID: kbID,
		}); !errors.Is(err, store.ErrWorkKnowledgeBaseNotFound) {
			t.Fatalf("add %s err = %v, want ErrWorkKnowledgeBaseNotFound", kbID, err)
		}
	}
	if _, err := memberKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_member",
	}); err != nil {
		t.Fatalf("member add own public kb: %v", err)
	}
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_private_member",
	}); !errors.Is(err, store.ErrWorkKnowledgeBaseNotFound) {
		t.Fatalf("owner add member private kb err = %v, want ErrWorkKnowledgeBaseNotFound", err)
	}
	if _, err := pmViewerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_owner",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer add err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_owner",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer add err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_public",
		KnowledgeBaseID: "kb_public_owner",
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider add err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_missing",
		KnowledgeBaseID: "kb_public_owner",
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("missing project add err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, err := memberKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_private",
		KnowledgeBaseID: "kb_public_member",
	}); err != nil {
		t.Fatalf("member add to private project: %v", err)
	}
	if _, err := viewerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_private",
		KnowledgeBaseID: "kb_public_member",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer add to private project err = %v, want ErrPermissionDenied", err)
	}
	if _, err := editorKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_private",
		KnowledgeBaseID: "kb_public_member",
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("non-member editor add to private project err = %v, want ErrWorkProjectNotFound", err)
	}

	// Personal project scope is separate from workspace scope.
	if _, err := personalKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_personal",
		KnowledgeBaseID: "kb_personal",
	}); err != nil {
		t.Fatalf("personal add: %v", err)
	}
	if _, err := ownerKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_personal",
		KnowledgeBaseID: "kb_personal",
	}); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("workspace add to personal project err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, err := personalKB.Add(ctx, store.AddProjectKnowledgeBaseInput{
		ProjectID:       "prj_kb_personal",
		KnowledgeBaseID: "kb_public_owner",
	}); !errors.Is(err, store.ErrWorkKnowledgeBaseNotFound) {
		t.Fatalf("personal add workspace kb err = %v, want ErrWorkKnowledgeBaseNotFound", err)
	}

	// Direct SQL bindings for out-of-scope/dedicated/trashed KBs verify the
	// list join filters rather than relying on write-path validation.
	mustExecProjectSQL(t, `
		INSERT INTO project_knowledge_bases (project_id, knowledge_base_id, added_by_user_id, workspace_id)
		VALUES ('prj_kb_public', 'kb_private_member', 'member', 'ws-pkb-a'),
		       ('prj_kb_public', 'kb_agent', 'owner', 'ws-pkb-a'),
		       ('prj_kb_public', 'kb_trashed', 'owner', 'ws-pkb-a')`)

	// List: order by sort_order/created_at/id, visibility and type filters.
	ownerItems, ownerTotal, err := ownerKB.List(ctx, "prj_kb_public", 50, 0)
	if err != nil || ownerTotal != 2 || len(ownerItems) != 2 {
		t.Fatalf("owner list = %d total=%d err=%v", len(ownerItems), ownerTotal, err)
	}
	if ownerItems[0].KnowledgeBaseID != "kb_public_member" ||
		ownerItems[1].KnowledgeBaseID != "kb_public_owner" ||
		ownerItems[0].SortOrder != 0 || ownerItems[1].SortOrder != 7 {
		t.Fatalf("owner list order = %+v", ownerItems)
	}
	memberItems, memberTotal, err := memberKB.List(ctx, "prj_kb_public", 50, 0)
	if err != nil || memberTotal != 3 || len(memberItems) != 3 {
		t.Fatalf("member list = %d total=%d err=%v", len(memberItems), memberTotal, err)
	}
	if memberItems[0].KnowledgeBaseID != "kb_public_member" ||
		memberItems[1].KnowledgeBaseID != "kb_private_member" ||
		memberItems[2].KnowledgeBaseID != "kb_public_owner" {
		t.Fatalf("member list order = %+v", memberItems)
	}
	viewerItems, viewerTotal, err := viewerKB.List(ctx, "prj_kb_public", 50, 0)
	if err != nil || viewerTotal != 2 || len(viewerItems) != 2 {
		t.Fatalf("viewer list = %d total=%d err=%v", len(viewerItems), viewerTotal, err)
	}
	paged, total, err := ownerKB.List(ctx, "prj_kb_public", 1, 1)
	if err != nil || total != 2 || len(paged) != 1 ||
		paged[0].KnowledgeBaseID != "kb_public_owner" {
		t.Fatalf("paged owner list = %+v total=%d err=%v", paged, total, err)
	}
	if _, _, err := ownerKB.List(ctx, "prj_kb_public", 101, 0); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("oversized list limit err = %v, want ErrInvalidInput", err)
	}
	if _, _, err := ownerKB.List(ctx, "prj_kb_public", 50, -1); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset err = %v, want ErrInvalidInput", err)
	}

	// Private project: owner sees own private KB; member sees only public KB.
	privateOwner, privateOwnerTotal, err := ownerKB.List(ctx, "prj_kb_private", 50, 0)
	if err != nil || privateOwnerTotal != 2 || len(privateOwner) != 2 {
		t.Fatalf("owner private project list = %+v total=%d err=%v",
			privateOwner, privateOwnerTotal, err)
	}
	privateMember, privateMemberTotal, err := memberKB.List(ctx, "prj_kb_private", 50, 0)
	if err != nil || privateMemberTotal != 1 || len(privateMember) != 1 ||
		privateMember[0].KnowledgeBaseID != "kb_public_member" {
		t.Fatalf("member private project list = %+v total=%d err=%v",
			privateMember, privateMemberTotal, err)
	}
	if _, _, err := outsiderKB.List(ctx, "prj_kb_public", 50, 0); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider list err = %v, want ErrWorkProjectNotFound", err)
	}
	if _, _, err := viewerKB.List(ctx, "prj_kb_private", 50, 0); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("viewer private project list err = %v, want ErrWorkProjectNotFound", err)
	}

	// Update enabled/sort_order and permission/scope guards.
	clock.Advance(2 * time.Second)
	enabledTrue := true
	patched, err := ownerKB.Update(
		ctx,
		"prj_kb_public",
		"kb_public_owner",
		store.UpdateProjectKnowledgeBaseInput{
			Enabled:   store.SetOptional(enabledTrue),
			SortOrder: store.SetOptional(int32(5)),
		},
	)
	if err != nil {
		t.Fatalf("update project knowledge base: %v", err)
	}
	if !patched.Enabled || patched.SortOrder != 5 ||
		!patched.UpdatedAt.After(updatedBinding.UpdatedAt) {
		t.Fatalf("patched binding = %+v", patched)
	}
	if _, err := ownerKB.Update(
		ctx, "prj_kb_public", "kb_missing", store.UpdateProjectKnowledgeBaseInput{},
	); !errors.Is(err, store.ErrProjectKnowledgeBaseNotFound) {
		t.Fatalf("update missing binding err = %v, want ErrProjectKnowledgeBaseNotFound", err)
	}
	if _, err := pmViewerKB.Update(
		ctx, "prj_kb_public", "kb_public_owner", store.UpdateProjectKnowledgeBaseInput{},
	); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewerKB.Update(
		ctx, "prj_kb_public", "kb_public_owner", store.UpdateProjectKnowledgeBaseInput{},
	); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderKB.Update(
		ctx, "prj_kb_public", "kb_public_owner", store.UpdateProjectKnowledgeBaseInput{},
	); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider update err = %v, want ErrWorkProjectNotFound", err)
	}

	// Remove leaves the knowledge base row intact and reports missing bindings.
	if removed, err := ownerKB.Remove(ctx, "prj_kb_public", "kb_public_member"); err != nil || !removed {
		t.Fatalf("remove project knowledge base = %v err=%v", removed, err)
	}
	if removed, err := ownerKB.Remove(ctx, "prj_kb_public", "kb_public_member"); err != nil || removed {
		t.Fatalf("second remove = %v err=%v, want false/nil", removed, err)
	}
	if got := countRows(t, "knowledge_bases", "id = $1", "kb_public_member"); got != 1 {
		t.Fatalf("knowledge base row after unbind = %d, want 1", got)
	}
	if _, err := pmViewerKB.Remove(ctx, "prj_kb_public", "kb_public_owner"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer remove err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderKB.Remove(ctx, "prj_kb_public", "kb_public_owner"); !errors.Is(err, store.ErrWorkProjectNotFound) {
		t.Fatalf("outsider remove err = %v, want ErrWorkProjectNotFound", err)
	}

	// Deleting a knowledge base cascades its project bindings.
	if got := countRows(t, "project_knowledge_bases",
		"project_id = $1 AND knowledge_base_id = $2", "prj_kb_public", "kb_public_owner"); got != 1 {
		t.Fatalf("binding before kb delete = %d, want 1", got)
	}
	mustExecProjectSQL(t, `DELETE FROM knowledge_bases WHERE id = $1`, "kb_public_owner")
	if got := countRows(t, "project_knowledge_bases",
		"project_id = $1 AND knowledge_base_id = $2", "prj_kb_public", "kb_public_owner"); got != 0 {
		t.Fatalf("binding after kb delete = %d, want 0", got)
	}

	nilStore := store.NewProjectKnowledgeBaseStore(nil, store.ProjectKnowledgeBaseStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-pkb-a"),
	})
	if _, _, err := nilStore.List(ctx, "prj_kb_public", 50, 0); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store err = %v, want ErrNilDB", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ownerKB.Add(canceled, store.AddProjectKnowledgeBaseInput{
		ProjectID: "prj_kb_public", KnowledgeBaseID: "kb_public_member",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled add err = %v, want context.Canceled", err)
	}
}
