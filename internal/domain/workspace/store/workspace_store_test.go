package store_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkspaceStoreCreateAndRead(t *testing.T) {
	resetWorkspaceTables(t)

	const ownerID = "ws-create-owner"
	mustInsertUser(t, ownerID)

	createdAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	description := "Team workspace"
	avatar := "avatar.png"
	settings := map[string]any{
		"apiKey": map[string]any{"memberCreation": "admins_only"},
		"keep":   true,
	}
	wsStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(createdAt),
	})

	workspace, err := wsStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:          "ws_created",
		Name:        "Acme Labs",
		Slug:        "acme-labs",
		Description: &description,
		Avatar:      &avatar,
		Settings:    settings,
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	if workspace.ID != "ws_created" || workspace.Name != "Acme Labs" || workspace.Slug != "acme-labs" {
		t.Fatalf("created workspace = %+v", workspace)
	}
	if workspace.PrimaryOwnerID != ownerID {
		t.Fatalf("primary owner = %q, want %q", workspace.PrimaryOwnerID, ownerID)
	}
	if workspace.Description == nil || *workspace.Description != description {
		t.Fatalf("description = %v, want %q", workspace.Description, description)
	}
	if workspace.Avatar == nil || *workspace.Avatar != avatar {
		t.Fatalf("avatar = %v, want %q", workspace.Avatar, avatar)
	}
	if !reflect.DeepEqual(workspace.Settings, settings) {
		t.Fatalf("settings = %#v, want %#v", workspace.Settings, settings)
	}
	if workspace.Frozen || workspace.FrozenReason != nil || workspace.FrozenAt != nil {
		t.Fatalf("unexpected frozen mapping: %+v", workspace)
	}
	if !workspace.CreatedAt.Equal(createdAt) || !workspace.UpdatedAt.Equal(createdAt) {
		t.Fatalf("timestamps = %v/%v, want %v", workspace.CreatedAt, workspace.UpdatedAt, createdAt)
	}

	role, deletedAt, config := queryMembership(t, workspace.ID, ownerID)
	if role != "owner" || deletedAt.Valid {
		t.Fatalf("owner membership role=%q deletedAt=%v", role, deletedAt)
	}
	if config != "{}" {
		t.Fatalf("owner membership config = %q, want {}", config)
	}

	var (
		teamID, teamName, identifier, createdBy string
		teamCreated, teamUpdated                time.Time
	)
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT id, name, identifier, created_by, created_at, updated_at
		FROM workspace_teams WHERE workspace_id = $1`,
		workspace.ID,
	).Scan(&teamID, &teamName, &identifier, &createdBy, &teamCreated, &teamUpdated); err != nil {
		t.Fatalf("query default team: %v", err)
	}
	if teamName != "Acme Labs" || identifier != "AL" || createdBy != ownerID {
		t.Fatalf("default team = %q/%q/%q", teamName, identifier, createdBy)
	}
	if !teamCreated.Equal(createdAt) || !teamUpdated.Equal(createdAt) {
		t.Fatalf("default team timestamps = %v/%v", teamCreated, teamUpdated)
	}
	if got := countRows(t, "workspace_team_members", "team_id = $1 AND workspace_id = $2 AND user_id = $3", teamID, workspace.ID, ownerID); got != 1 {
		t.Fatalf("default team member count = %d, want 1", got)
	}

	foundByID, err := wsStore.FindByID(context.Background(), workspace.ID)
	if err != nil || foundByID == nil || !reflect.DeepEqual(foundByID, workspace) {
		t.Fatalf("find by id = %+v, err=%v", foundByID, err)
	}
	foundBySlug, err := wsStore.FindBySlug(context.Background(), workspace.Slug)
	if err != nil || foundBySlug == nil || foundBySlug.ID != workspace.ID {
		t.Fatalf("find by slug = %+v, err=%v", foundBySlug, err)
	}

	// SQL NULL, JSON null, and non-object JSON all map to nil fields/maps.
	frozenAt := createdAt.Add(time.Hour)
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspaces
		SET description = NULL, avatar = NULL, settings = NULL,
			frozen = true, frozen_reason = 'risk', frozen_at = $1
		WHERE id = $2`,
		frozenAt, workspace.ID,
	); err != nil {
		t.Fatalf("set nullable columns: %v", err)
	}
	foundByID, err = wsStore.FindByID(context.Background(), workspace.ID)
	if err != nil || foundByID == nil {
		t.Fatalf("find after nulling: %+v err=%v", foundByID, err)
	}
	if foundByID.Description != nil || foundByID.Avatar != nil || foundByID.Settings != nil {
		t.Fatalf("NULL mapping failed: %+v", foundByID)
	}
	if !foundByID.Frozen || foundByID.FrozenReason == nil || *foundByID.FrozenReason != "risk" {
		t.Fatalf("frozen mapping failed: %+v", foundByID)
	}
	if foundByID.FrozenAt == nil || !foundByID.FrozenAt.Equal(frozenAt) {
		t.Fatalf("frozen_at = %v, want %v", foundByID.FrozenAt, frozenAt)
	}
	for _, raw := range []string{"null", "[]", `"text"`} {
		if _, err := testDB.ExecContext(context.Background(),
			`UPDATE workspaces SET settings = $1::jsonb WHERE id = $2`, raw, workspace.ID); err != nil {
			t.Fatalf("set settings %q: %v", raw, err)
		}
		foundByID, err = wsStore.FindByID(context.Background(), workspace.ID)
		if err != nil || foundByID == nil {
			t.Fatalf("find settings %q: %+v err=%v", raw, foundByID, err)
		}
		if foundByID.Settings != nil {
			t.Fatalf("non-object settings %q = %#v, want nil", raw, foundByID.Settings)
		}
	}
	if _, err := testDB.ExecContext(context.Background(),
		`UPDATE workspaces SET settings = '{"nested":{"a":1}}'::jsonb WHERE id = $1`, workspace.ID); err != nil {
		t.Fatalf("set object settings: %v", err)
	}
	foundByID, err = wsStore.FindByID(context.Background(), workspace.ID)
	if err != nil || foundByID == nil {
		t.Fatalf("find object settings: %+v err=%v", foundByID, err)
	}
	if !reflect.DeepEqual(foundByID.Settings, map[string]any{"nested": map[string]any{"a": float64(1)}}) {
		t.Fatalf("object settings = %#v", foundByID.Settings)
	}

	// Generated id and generic team fallback for a non-Latin name.
	generated, err := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(createdAt.Add(2 * time.Hour)),
	}).Create(context.Background(), store.CreateWorkspaceInput{
		Name: "研发中心",
		Slug: "rd-center",
	})
	if err != nil {
		t.Fatalf("create generated workspace: %v", err)
	}
	if len(generated.ID) != 16 {
		t.Fatalf("generated workspace id length = %d, want 16 (%q)", len(generated.ID), generated.ID)
	}
	if generated.Description != nil || generated.Avatar != nil {
		t.Fatalf("nullable fields = %v/%v, want nil", generated.Description, generated.Avatar)
	}
	if generated.Settings == nil || len(generated.Settings) != 0 {
		t.Fatalf("default settings = %#v, want empty non-nil map", generated.Settings)
	}
	var genericIdentifier string
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT identifier FROM workspace_teams WHERE workspace_id = $1`, generated.ID,
	).Scan(&genericIdentifier); err != nil {
		t.Fatalf("query generated team: %v", err)
	}
	if genericIdentifier != "TEAM" {
		t.Fatalf("generic team identifier = %q, want TEAM", genericIdentifier)
	}

	missing, err := wsStore.FindByID(context.Background(), "missing")
	if err != nil || missing != nil {
		t.Fatalf("missing by id = %+v err=%v, want nil/nil", missing, err)
	}
	missing, err = wsStore.FindBySlug(context.Background(), "missing")
	if err != nil || missing != nil {
		t.Fatalf("missing by slug = %+v err=%v, want nil/nil", missing, err)
	}
	missing, err = wsStore.FindByID(context.Background(), "")
	if err != nil || missing != nil {
		t.Fatalf("empty find by id = %+v err=%v, want nil/nil", missing, err)
	}
	missing, err = wsStore.FindBySlug(context.Background(), "")
	if err != nil || missing != nil {
		t.Fatalf("empty find by slug = %+v err=%v, want nil/nil", missing, err)
	}
}

func TestWorkspaceStoreSlugConflictAndUniqueMapping(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID = "ws-conflict-owner"
		otherID = "ws-conflict-other"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, otherID)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	mustCreateWorkspace(t, ownerID, "ws_conflict_1", "Acme", "acme", at)

	otherStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: otherID,
		Clock:  fixedClock(at.Add(time.Minute)),
	})
	_, err := otherStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:   "ws_conflict_2",
		Name: "Acme Copy",
		Slug: "acme",
	})
	if err == nil {
		t.Fatal("duplicate slug succeeded")
	}
	if !errors.Is(err, store.ErrSlugConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate slug error = %v, want ErrSlugConflict and ErrConflict", err)
	}
	var storeErr *store.Error
	if !errors.As(err, &storeErr) {
		t.Fatalf("error %T is not *store.Error", err)
	}
	if storeErr.Kind != store.ErrorKindConflict || storeErr.SQLState != "23505" ||
		storeErr.Constraint != "workspaces_slug_idx" || storeErr.Cause() == nil {
		t.Fatalf("typed conflict = %+v, cause=%v", storeErr, storeErr.Cause())
	}
	msg := err.Error()
	for _, forbidden := range []string{"INSERT", "duplicate key", "acme", "Detail"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("error message leaked %q: %q", forbidden, msg)
		}
	}
	if countRows(t, "workspaces", "") != 1 || countRows(t, "workspace_members", "") != 1 ||
		countRows(t, "workspace_teams", "") != 1 || countRows(t, "workspace_team_members", "") != 1 {
		t.Fatal("failed create left partial rows behind")
	}

	// workspaces.name is not unique; only slug is.
	second := mustCreateWorkspace(t, otherID, "ws_conflict_named", "Acme", "acme-2", at.Add(2*time.Minute))
	if second.Slug != "acme-2" {
		t.Fatalf("second slug = %q", second.Slug)
	}

	ownerStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: otherID,
		Clock:  fixedClock(at.Add(3 * time.Minute)),
	})
	_, err = ownerStore.Update(context.Background(), second.ID, store.WorkspaceUpdate{
		Slug: store.SetOptional("acme"),
	})
	if !errors.Is(err, store.ErrSlugConflict) {
		t.Fatalf("update to duplicate slug error = %v, want ErrSlugConflict", err)
	}
	afterConflict, err := ownerStore.FindByID(context.Background(), second.ID)
	if err != nil || afterConflict == nil || afterConflict.Slug != "acme-2" {
		t.Fatalf("slug changed after failed update: %+v err=%v", afterConflict, err)
	}

	_, err = otherStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:   "ws_conflict_1",
		Name: "Duplicate id",
		Slug: "duplicate-id",
	})
	if !errors.Is(err, store.ErrWorkspaceIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate workspace id error = %v, want ErrWorkspaceIDConflict", err)
	}

	_, err = otherStore.Create(context.Background(), store.CreateWorkspaceInput{
		Name: "Too long",
		Slug: strings.Repeat("a", 101),
	})
	if !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("overlong slug error = %v, want ErrInvalidInput", err)
	}

	_, err = store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: "missing-user",
		Clock:  fixedClock(at.Add(4 * time.Minute)),
	}).Create(context.Background(), store.CreateWorkspaceInput{
		Name: "Missing owner",
		Slug: "missing-owner",
	})
	if !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing owner error = %v, want ErrReferenceViolation", err)
	}
	if got := countRows(t, "workspaces", ""); got != 2 {
		t.Fatalf("workspace count after failures = %d, want 2", got)
	}
}

func TestWorkspaceStoreListUpdateDeleteScopeAndPermission(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID    = "ws-crud-owner"
		adminID    = "ws-crud-admin"
		memberID   = "ws-crud-member"
		outsiderID = "ws-crud-outsider"
	)
	for _, id := range []string{ownerID, adminID, memberID, outsiderID} {
		mustInsertUser(t, id)
	}

	now := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	wsStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: ownerID,
		Clock:  clock,
	})
	wsA, err := wsStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:   "ws_crud_a",
		Name: "Acme A",
		Slug: "acme-a",
	})
	if err != nil {
		t.Fatalf("create wsA: %v", err)
	}
	now = now.Add(time.Hour)
	wsB, err := wsStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:   "ws_crud_b",
		Name: "Acme B",
		Slug: "acme-b",
	})
	if err != nil {
		t.Fatalf("create wsB: %v", err)
	}

	ownerMembers := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: ownerID,
		Clock:  clock,
	})
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsA.ID,
		UserID:      adminID,
		Role:        "admin",
	}); err != nil {
		t.Fatalf("add admin: %v", err)
	}
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsA.ID,
		UserID:      memberID,
		Role:        "member",
	}); err != nil {
		t.Fatalf("add member: %v", err)
	}
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsB.ID,
		UserID:      memberID,
		Role:        "member",
	}); err != nil {
		t.Fatalf("add member to wsB: %v", err)
	}

	listed, err := wsStore.ListUserWorkspaces(context.Background())
	if err != nil {
		t.Fatalf("list owner workspaces: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != wsB.ID || listed[1].ID != wsA.ID {
		t.Fatalf("owner workspace order = %+v, want [wsB, wsA]", listed)
	}
	if listed[0].Role != "owner" || listed[1].Role != "owner" {
		t.Fatalf("owner roles = %q/%q", listed[0].Role, listed[1].Role)
	}
	ownedIDs, err := wsStore.ListOwnedWorkspaceIDs(context.Background())
	if err != nil {
		t.Fatalf("list owned ids: %v", err)
	}
	if !reflect.DeepEqual(ownedIDs, []string{wsA.ID, wsB.ID}) {
		t.Fatalf("owned ids = %v", ownedIDs)
	}
	if count, err := wsStore.CountUserMemberships(context.Background()); err != nil || count != 2 {
		t.Fatalf("owner membership count = %d err=%v", count, err)
	}

	adminStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: adminID,
		Clock:  clock,
	})
	adminWorkspaces, err := adminStore.ListUserWorkspaces(context.Background())
	if err != nil || len(adminWorkspaces) != 1 || adminWorkspaces[0].ID != wsA.ID ||
		adminWorkspaces[0].Role != "admin" {
		t.Fatalf("admin workspaces = %+v err=%v", adminWorkspaces, err)
	}
	if ids, err := adminStore.ListOwnedWorkspaceIDs(context.Background()); err != nil || len(ids) != 0 {
		t.Fatalf("admin owned ids = %v err=%v, want empty", ids, err)
	}

	memberStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: memberID,
		Clock:  clock,
	})
	memberWorkspaces, err := memberStore.ListUserWorkspaces(context.Background())
	if err != nil || len(memberWorkspaces) != 2 {
		t.Fatalf("member workspaces = %+v err=%v", memberWorkspaces, err)
	}
	removed, err := ownerMembers.RemoveMember(context.Background(), wsA.ID, memberID)
	if err != nil || !removed.Removed {
		t.Fatalf("remove member from wsA = %+v err=%v", removed, err)
	}
	memberWorkspaces, err = memberStore.ListUserWorkspaces(context.Background())
	if err != nil || len(memberWorkspaces) != 1 || memberWorkspaces[0].ID != wsB.ID {
		t.Fatalf("member workspaces after removal = %+v err=%v", memberWorkspaces, err)
	}
	if count, err := memberStore.CountUserMemberships(context.Background()); err != nil || count != 1 {
		t.Fatalf("member membership count = %d err=%v", count, err)
	}
	outsiderStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: outsiderID,
		Clock:  clock,
	})
	if count, err := outsiderStore.CountUserMemberships(context.Background()); err != nil || count != 0 {
		t.Fatalf("outsider membership count = %d err=%v", count, err)
	}

	// Update: owner and admin allowed, regular member and outsider denied.
	now = now.Add(time.Hour)
	name := "Acme A Renamed"
	slug := "acme-a-renamed"
	description := "Updated description"
	avatar := "new-avatar.png"
	updated, err := wsStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Name:        store.SetOptional(name),
		Slug:        store.SetOptional(slug),
		Description: store.SetOptional(&description),
		Avatar:      store.SetOptional(&avatar),
	})
	if err != nil || updated == nil {
		t.Fatalf("update wsA: %+v err=%v", updated, err)
	}
	if updated.Name != name || updated.Slug != slug || updated.Description == nil ||
		*updated.Description != description || updated.Avatar == nil || *updated.Avatar != avatar {
		t.Fatalf("updated workspace = %+v", updated)
	}
	if !updated.UpdatedAt.Equal(now) {
		t.Fatalf("updated_at = %v, want %v", updated.UpdatedAt, now)
	}

	now = now.Add(time.Hour)
	adminUpdated, err := adminStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Name: store.SetOptional("Admin Renamed"),
	})
	if err != nil || adminUpdated == nil || adminUpdated.Name != "Admin Renamed" {
		t.Fatalf("admin update = %+v err=%v", adminUpdated, err)
	}

	if _, err := memberStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Name: store.SetOptional("Member Renamed"),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member update error = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Name: store.SetOptional("Outsider Renamed"),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider update error = %v, want ErrPermissionDenied", err)
	}

	now = now.Add(time.Hour)
	cleared, err := wsStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Description: store.ClearOptional[*string](),
		Avatar:      store.ClearOptional[*string](),
	})
	if err != nil || cleared == nil || cleared.Description != nil || cleared.Avatar != nil {
		t.Fatalf("cleared nullable fields = %+v err=%v", cleared, err)
	}
	now = now.Add(time.Hour)
	emptyPatch, err := wsStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{})
	if err != nil || emptyPatch == nil || !emptyPatch.UpdatedAt.Equal(now) {
		t.Fatalf("empty patch = %+v err=%v", emptyPatch, err)
	}
	if _, err := wsStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Name: store.SetOptional(""),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty name update error = %v, want ErrInvalidInput", err)
	}
	if _, err := wsStore.Update(context.Background(), wsA.ID, store.WorkspaceUpdate{
		Slug: store.SetOptional(""),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty slug update error = %v, want ErrInvalidInput", err)
	}

	// Scope pinning rejects reads/writes targeting another workspace.
	scopedID := wsA.ID
	scoped := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID:      ownerID,
		WorkspaceID: &scopedID,
		Clock:       clock,
	})
	if _, err := scoped.FindByID(context.Background(), wsB.ID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped find other error = %v, want ErrScopeMismatch", err)
	}
	if found, err := scoped.FindBySlug(context.Background(), wsB.Slug); err != nil || found != nil {
		t.Fatalf("scoped find other slug = %+v err=%v, want nil/nil", found, err)
	}
	if _, err := scoped.Update(context.Background(), wsB.ID, store.WorkspaceUpdate{}); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped update other error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scoped.Delete(context.Background(), wsB.ID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped delete other error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scoped.TransferPrimaryOwnership(context.Background(), wsB.ID, adminID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped transfer other error = %v, want ErrScopeMismatch", err)
	}

	// Delete is owner-only and cascades.
	if affected, err := adminStore.Delete(context.Background(), wsA.ID); err != nil || affected != 0 {
		t.Fatalf("admin delete = %d err=%v, want 0", affected, err)
	}
	if affected, err := outsiderStore.Delete(context.Background(), wsA.ID); err != nil || affected != 0 {
		t.Fatalf("outsider delete = %d err=%v, want 0", affected, err)
	}
	if affected, err := wsStore.Delete(context.Background(), wsA.ID); err != nil || affected != 1 {
		t.Fatalf("owner delete = %d err=%v, want 1", affected, err)
	}
	if countRows(t, "workspaces", "id = $1", wsA.ID) != 0 ||
		countRows(t, "workspace_members", "workspace_id = $1", wsA.ID) != 0 ||
		countRows(t, "workspace_teams", "workspace_id = $1", wsA.ID) != 0 ||
		countRows(t, "workspace_team_members", "workspace_id = $1", wsA.ID) != 0 {
		t.Fatal("delete did not cascade workspace rows")
	}
	if countRows(t, "workspaces", "id = $1", wsB.ID) != 1 {
		t.Fatal("delete touched sibling workspace")
	}
	if affected, err := wsStore.Delete(context.Background(), wsA.ID); err != nil || affected != 0 {
		t.Fatalf("delete missing = %d err=%v", affected, err)
	}
	if affected, err := wsStore.Delete(context.Background(), wsB.ID); err != nil || affected != 1 {
		t.Fatalf("delete wsB = %d err=%v", affected, err)
	}
}

func TestWorkspaceStoreTransferPrimaryOwnership(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID    = "ws-transfer-owner"
		adminID    = "ws-transfer-admin"
		memberID   = "ws-transfer-member"
		outsiderID = "ws-transfer-outsider"
		legacyID   = "ws-transfer-legacy"
		helperID   = "ws-transfer-helper"
	)
	for _, id := range []string{ownerID, adminID, memberID, outsiderID, legacyID, helperID} {
		mustInsertUser(t, id)
	}
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	wsStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: ownerID,
		Clock:  clock,
	})
	wsA, err := wsStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:   "ws_transfer_a",
		Name: "Transfer A",
		Slug: "transfer-a",
	})
	if err != nil {
		t.Fatalf("create wsA: %v", err)
	}
	ownerMembers := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: ownerID,
		Clock:  clock,
	})
	for _, input := range []store.AddMemberInput{
		{WorkspaceID: wsA.ID, UserID: adminID, Role: "admin"},
		{WorkspaceID: wsA.ID, UserID: memberID, Role: "member"},
	} {
		if _, err := ownerMembers.AddMember(context.Background(), input); err != nil {
			t.Fatalf("seed %s: %v", input.UserID, err)
		}
	}

	if _, err := wsStore.TransferPrimaryOwnership(context.Background(), wsA.ID, ownerID); !errors.Is(err, store.ErrSamePrimaryOwner) {
		t.Fatalf("self transfer error = %v, want ErrSamePrimaryOwner", err)
	}
	if _, err := wsStore.TransferPrimaryOwnership(context.Background(), "missing", adminID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing workspace transfer error = %v, want ErrNotFound", err)
	}
	adminStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: adminID,
		Clock:  clock,
	})
	if _, err := adminStore.TransferPrimaryOwnership(context.Background(), wsA.ID, memberID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("non-owner transfer error = %v, want ErrPermissionDenied", err)
	}
	if _, err := wsStore.TransferPrimaryOwnership(context.Background(), wsA.ID, outsiderID); !errors.Is(err, store.ErrTargetNotMember) {
		t.Fatalf("outsider target error = %v, want ErrTargetNotMember", err)
	}
	if _, err := wsStore.TransferPrimaryOwnership(context.Background(), wsA.ID, memberID); !errors.Is(err, store.ErrTargetNotAdmin) {
		t.Fatalf("member target error = %v, want ErrTargetNotAdmin", err)
	}

	now = now.Add(30 * time.Minute)
	result, err := wsStore.TransferPrimaryOwnership(context.Background(), wsA.ID, adminID)
	if err != nil || result == nil {
		t.Fatalf("transfer ownership: %+v err=%v", result, err)
	}
	if result.WorkspaceID != wsA.ID || result.PreviousPrimaryOwnerUserID != ownerID ||
		result.NewPrimaryOwnerUserID != adminID || !result.UpdatedAt.Equal(now) {
		t.Fatalf("transfer result = %+v", result)
	}
	var primaryOwner string
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT primary_owner_id FROM workspaces WHERE id = $1`, wsA.ID,
	).Scan(&primaryOwner); err != nil || primaryOwner != adminID {
		t.Fatalf("primary_owner_id = %q err=%v, want %q", primaryOwner, err, adminID)
	}
	if role, _, _ := queryMembership(t, wsA.ID, ownerID); role != "admin" {
		t.Fatalf("previous owner role = %q, want admin", role)
	}
	if role, _, _ := queryMembership(t, wsA.ID, adminID); role != "owner" {
		t.Fatalf("new owner role = %q, want owner", role)
	}
	if _, err := wsStore.TransferPrimaryOwnership(context.Background(), wsA.ID, memberID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("former owner transfer error = %v, want ErrPermissionDenied", err)
	}

	// Legacy co-owner label counts as an eligible Admin target, and the member
	// store exposes the same transfer transaction.
	now = now.Add(time.Hour)
	wsB, err := wsStore.Create(context.Background(), store.CreateWorkspaceInput{
		ID:   "ws_transfer_b",
		Name: "Transfer B",
		Slug: "transfer-b",
	})
	if err != nil {
		t.Fatalf("create wsB: %v", err)
	}
	for _, input := range []store.AddMemberInput{
		{WorkspaceID: wsB.ID, UserID: legacyID, Role: "admin"},
		{WorkspaceID: wsB.ID, UserID: helperID, Role: "admin"},
	} {
		if _, err := ownerMembers.AddMember(context.Background(), input); err != nil {
			t.Fatalf("seed wsB %s: %v", input.UserID, err)
		}
	}
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspace_members SET role = 'admin'
		WHERE workspace_id = $1 AND user_id = $2`,
		wsB.ID, ownerID,
	); err != nil {
		t.Fatalf("demote owner label for legacy fixture: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspace_members SET role = 'owner'
		WHERE workspace_id = $1 AND user_id = $2`,
		wsB.ID, legacyID,
	); err != nil {
		t.Fatalf("promote legacy owner label: %v", err)
	}
	if _, err := wsStore.TransferPrimaryOwnership(context.Background(), wsB.ID, legacyID); err != nil {
		t.Fatalf("transfer to legacy owner label: %v", err)
	}
	if role, _, _ := queryMembership(t, wsB.ID, ownerID); role != "admin" {
		t.Fatalf("legacy transfer old owner role = %q, want admin", role)
	}
	if role, _, _ := queryMembership(t, wsB.ID, legacyID); role != "owner" {
		t.Fatalf("legacy transfer target role = %q, want owner", role)
	}

	scopedID := wsB.ID
	legacyMembers := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID:      legacyID,
		WorkspaceID: &scopedID,
		Clock:       clock,
	})
	if _, err := legacyMembers.TransferPrimaryOwnership(context.Background(), "", helperID); err != nil {
		t.Fatalf("member store transfer: %v", err)
	}
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT primary_owner_id FROM workspaces WHERE id = $1`, wsB.ID,
	).Scan(&primaryOwner); err != nil || primaryOwner != helperID {
		t.Fatalf("wsB primary owner = %q err=%v, want %q", primaryOwner, err, helperID)
	}
}

func TestWorkspaceStoresNilDBAndCanceledContext(t *testing.T) {
	var nilDB *sql.DB
	ctx := context.Background()

	wsStore := store.NewWorkspaceStore(nilDB, store.WorkspaceStoreOptions{UserID: "user"})
	memberStore := store.NewWorkspaceMemberStore(nilDB, store.WorkspaceMemberStoreOptions{UserID: "user"})

	checkNil := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s error = %v, want ErrNilDB", name, err)
		}
	}
	_, err := wsStore.Create(ctx, store.CreateWorkspaceInput{Name: "n", Slug: "slug"})
	checkNil("workspace create", err)
	_, err = wsStore.FindByID(ctx, "id")
	checkNil("workspace find by id", err)
	_, err = wsStore.FindBySlug(ctx, "slug")
	checkNil("workspace find by slug", err)
	_, err = wsStore.ListOwnedWorkspaceIDs(ctx)
	checkNil("workspace owned ids", err)
	_, err = wsStore.CountUserMemberships(ctx)
	checkNil("workspace membership count", err)
	_, err = wsStore.ListUserWorkspaces(ctx)
	checkNil("workspace list", err)
	_, err = wsStore.Update(ctx, "id", store.WorkspaceUpdate{})
	checkNil("workspace update", err)
	_, err = wsStore.Delete(ctx, "id")
	checkNil("workspace delete", err)
	_, err = wsStore.TransferPrimaryOwnership(ctx, "id", "other")
	checkNil("workspace transfer", err)

	_, err = memberStore.AddMember(ctx, store.AddMemberInput{WorkspaceID: "ws", UserID: "u"})
	checkNil("member add", err)
	_, err = memberStore.GetMember(ctx, "ws", "u")
	checkNil("member get", err)
	_, err = memberStore.ListMembers(ctx, "ws", store.ListMembersOptions{})
	checkNil("member list", err)
	_, err = memberStore.GetRolesInWorkspaces(ctx, []string{"ws"}, "u")
	checkNil("member roles", err)
	_, err = memberStore.GetNicknames(ctx, "ws", []string{"u"})
	checkNil("member nicknames", err)
	_, err = memberStore.GetActiveMembershipRole(ctx, "ws", "u")
	checkNil("member active role", err)
	_, err = memberStore.HasActiveMembership(ctx, "ws", "u")
	checkNil("member has membership", err)
	_, err = memberStore.HasOwnerAccess(ctx, "ws", "u")
	checkNil("member has owner", err)
	_, err = memberStore.HasAdminAccess(ctx, "ws", "u")
	checkNil("member has admin", err)
	_, err = memberStore.UpdateMemberRole(ctx, "ws", "u", "member")
	checkNil("member update role", err)
	_, err = memberStore.UpdateMemberProfile(ctx, "ws", "u", store.MemberProfileUpdate{})
	checkNil("member update profile", err)
	_, err = memberStore.RemoveMember(ctx, "ws", "u")
	checkNil("member remove", err)
	_, err = memberStore.RestoreRemovedMember(ctx, "ws", "u", "member")
	checkNil("member restore", err)
	_, err = memberStore.PurgeRemovedMember(ctx, "ws", "u")
	checkNil("member purge", err)
	_, err = memberStore.TransferPrimaryOwnership(ctx, "ws", "other")
	checkNil("member transfer", err)
	if _, err := (*store.WorkspaceStore)(nil).FindByID(ctx, "id"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil workspace store error = %v, want ErrNilDB", err)
	}
	if _, err := (*store.WorkspaceMemberStore)(nil).ListMembers(ctx, "ws", store.ListMembersOptions{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil member store error = %v, want ErrNilDB", err)
	}

	// Canceled contexts propagate as context.Canceled rather than DB errors.
	resetWorkspaceTables(t)
	const (
		ownerID = "ws-cancel-owner"
		adminID = "ws-cancel-admin"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, adminID)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	workspace := mustCreateWorkspace(t, ownerID, "ws_cancel", "Cancel", "cancel", now)
	liveMemberStore := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(now),
	})
	if _, err := liveMemberStore.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      adminID,
		Role:        "admin",
	}); err != nil {
		t.Fatalf("seed cancel workspace: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	liveWorkspaceStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(now),
	})
	liveMemberStore = store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(now),
	})
	checkCanceled := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%s error = %v, want context.Canceled", name, err)
		}
	}
	_, err = liveWorkspaceStore.FindByID(canceledCtx, workspace.ID)
	checkCanceled("canceled workspace find", err)
	_, err = liveWorkspaceStore.FindBySlug(canceledCtx, workspace.Slug)
	checkCanceled("canceled workspace find slug", err)
	_, err = liveWorkspaceStore.ListUserWorkspaces(canceledCtx)
	checkCanceled("canceled workspace list", err)
	_, err = liveWorkspaceStore.ListOwnedWorkspaceIDs(canceledCtx)
	checkCanceled("canceled workspace owned ids", err)
	_, err = liveWorkspaceStore.CountUserMemberships(canceledCtx)
	checkCanceled("canceled workspace membership count", err)
	_, err = liveWorkspaceStore.Update(canceledCtx, workspace.ID, store.WorkspaceUpdate{})
	checkCanceled("canceled workspace update", err)
	_, err = liveWorkspaceStore.Delete(canceledCtx, workspace.ID)
	checkCanceled("canceled workspace delete", err)
	_, err = liveWorkspaceStore.TransferPrimaryOwnership(canceledCtx, workspace.ID, adminID)
	checkCanceled("canceled workspace transfer", err)

	_, err = liveMemberStore.GetMember(canceledCtx, workspace.ID, adminID)
	checkCanceled("canceled member get", err)
	_, err = liveMemberStore.ListMembers(canceledCtx, workspace.ID, store.ListMembersOptions{})
	checkCanceled("canceled member list", err)
	_, err = liveMemberStore.AddMember(canceledCtx, store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      "new-user",
		Role:        "member",
	})
	checkCanceled("canceled member add", err)
	_, err = liveMemberStore.UpdateMemberRole(canceledCtx, workspace.ID, adminID, "member")
	checkCanceled("canceled member role", err)
	_, err = liveMemberStore.RemoveMember(canceledCtx, workspace.ID, adminID)
	checkCanceled("canceled member remove", err)
	_, err = liveMemberStore.GetActiveMembershipRole(canceledCtx, workspace.ID, adminID)
	checkCanceled("canceled member active role", err)
	_, err = liveMemberStore.GetRolesInWorkspaces(canceledCtx, []string{workspace.ID}, adminID)
	checkCanceled("canceled member roles", err)
	_, err = liveMemberStore.GetNicknames(canceledCtx, workspace.ID, []string{adminID})
	checkCanceled("canceled member nicknames", err)
	_, err = liveMemberStore.TransferPrimaryOwnership(canceledCtx, workspace.ID, adminID)
	checkCanceled("canceled member transfer", err)
}
