package app_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestAddCollaboratorsWritesGrantsAndItems(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	insertUser(t, "user_owner")
	insertUserProfile(t, "member_a", "https://avatar/a.png", "a@example.com", "Member A", "membera")
	insertUserProfile(t, "member_b", "", "", "", "")
	insertUser(t, "member_c")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_a", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_b", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_c", "member", false)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)

	actor := resolveActor(t, svc, "user_owner", "ws_1")
	added, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_1",
		AccessLevel:  identity.AccessEdit,
		UserIDs:      []string{"member_b", "member_a", "member_b", "user_owner", "member_c"},
	})
	if err != nil {
		t.Fatalf("AddCollaborators: %v", err)
	}

	if len(added.Items) != 3 {
		t.Fatalf("items = %d, want 3 (creator skipped, duplicates collapsed): %+v", len(added.Items), added.Items)
	}
	// Same transaction timestamp breaks ties by user_id ASC (baseline order).
	wantUserIDs := []string{"member_a", "member_b", "member_c"}
	for i, want := range wantUserIDs {
		if added.Items[i].UserID != want {
			t.Fatalf("items[%d].UserID = %q, want %q (order: %+v)", i, added.Items[i].UserID, want, added.Items)
		}
		if added.Items[i].AccessLevel != identity.AccessEdit {
			t.Fatalf("items[%d].AccessLevel = %q, want edit", i, added.Items[i].AccessLevel)
		}
		if added.Items[i].CreatedAt.IsZero() {
			t.Fatalf("items[%d].CreatedAt is zero", i)
		}
	}
	if added.Items[0].User == nil || added.Items[0].User.ID != "member_a" ||
		added.Items[0].User.FullName == nil || *added.Items[0].User.FullName != "Member A" ||
		added.Items[0].User.Email == nil || *added.Items[0].User.Email != "a@example.com" ||
		added.Items[0].User.Avatar == nil || *added.Items[0].User.Avatar != "https://avatar/a.png" ||
		added.Items[0].User.Username == nil || *added.Items[0].User.Username != "membera" {
		t.Fatalf("member_a profile = %+v", added.Items[0].User)
	}
	if added.Items[1].User == nil || added.Items[1].User.ID != "member_b" {
		t.Fatalf("member_b profile = %+v", added.Items[1].User)
	}
	if added.Items[1].User.Avatar != nil || added.Items[1].User.Email != nil ||
		added.Items[1].User.FullName != nil || added.Items[1].User.Username != nil {
		t.Fatalf("member_b nullable profile fields should be nil: %+v", added.Items[1].User)
	}
	if added.Items[2].User == nil || added.Items[2].User.ID != "member_c" {
		t.Fatalf("member_c profile = %+v", added.Items[2].User)
	}
	if added.Items[2].User.Avatar != nil || added.Items[2].User.Email != nil ||
		added.Items[2].User.FullName != nil || added.Items[2].User.Username != nil {
		t.Fatalf("member_c nullable profile fields should be nil: %+v", added.Items[2].User)
	}

	for _, userID := range wantUserIDs {
		row, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString(userID))
		if !ok {
			t.Fatalf("missing grant for %s", userID)
		}
		if row.AccessLevel != "edit" {
			t.Fatalf("%s access_level = %q, want edit", userID, row.AccessLevel)
		}
		if !row.CreatedBy.Valid || row.CreatedBy.String != "user_owner" {
			t.Fatalf("%s created_by = %+v, want user_owner", userID, row.CreatedBy)
		}
		if row.UpdatedAt.Before(row.CreatedAt) {
			t.Fatalf("%s updated_at %v before created_at %v", userID, row.UpdatedAt, row.CreatedAt)
		}
	}
	if _, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("user_owner")); ok {
		t.Fatal("creator must be skipped and must not get a grant row")
	}
	if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 3 {
		t.Fatalf("grant count = %d, want 3", got)
	}

	// Re-adding by a workspace admin re-grades existing rows: access_level and
	// created_by are updated, id/created_at preserved, no duplicate row.
	before, _ := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_a"))
	time.Sleep(5 * time.Millisecond)
	// Add an admin member and use it to prove created_by tracks the acting user.
	insertUser(t, "user_admin")
	insertWorkspaceMember(t, "ws_1", "user_admin", "admin", false)
	adminActor := resolveActor(t, svc, "user_admin", "ws_1")
	if _, err := svc.AddCollaborators(ctx, adminActor, app.AddCollaboratorsInput{
		ResourceType: identity.ResourceAgent,
		ResourceID:   "agent_1",
		AccessLevel:  identity.AccessView,
		UserIDs:      []string{"member_a", "member_b", "member_c"},
	}); err != nil {
		t.Fatalf("re-add: %v", err)
	}
	after, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_a"))
	if !ok {
		t.Fatal("member_a grant disappeared after upsert")
	}
	if after.ID != before.ID {
		t.Fatalf("id changed on upsert: %s -> %s", before.ID, after.ID)
	}
	if !after.CreatedAt.Equal(before.CreatedAt) {
		t.Fatalf("created_at changed on upsert: %v -> %v", before.CreatedAt, after.CreatedAt)
	}
	if after.AccessLevel != "view" {
		t.Fatalf("access_level = %q, want view", after.AccessLevel)
	}
	if !after.CreatedBy.Valid || after.CreatedBy.String != "user_admin" {
		t.Fatalf("created_by = %+v, want user_admin (baseline updates created_by)", after.CreatedBy)
	}
	if !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("updated_at did not advance: %v -> %v", before.UpdatedAt, after.UpdatedAt)
	}
	if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 3 {
		t.Fatalf("grant count after re-add = %d, want 3 (idempotent)", got)
	}
}

func TestAddCollaboratorsSkipsCreatorOnlyAndValidatesInputs(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	insertUser(t, "user_owner")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)
	insertKnowledgeBase(t, "kb_1", "user_owner", nullString("ws_1"), "public", false)
	insertDocument(t, "doc_1", "user_owner", nullString("ws_1"), "public", false)
	actor := resolveActor(t, svc, "user_owner", "ws_1")

	t.Run("creator-only result is success with no rows", func(t *testing.T) {
		added, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  identity.AccessEdit,
			UserIDs:      []string{"user_owner", "user_owner"},
		})
		if err != nil {
			t.Fatalf("AddCollaborators: %v", err)
		}
		if added.Items == nil || len(added.Items) != 0 {
			t.Fatalf("items = %#v, want non-nil empty slice", added.Items)
		}
		if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 0 {
			t.Fatalf("grant count = %d, want 0", got)
		}
	})

	t.Run("empty userIds rejected", func(t *testing.T) {
		_, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  identity.AccessEdit,
			UserIDs:      nil,
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("more than max userIds rejected before lookup", func(t *testing.T) {
		ids := make([]string, identity.MaxResourceCollaboratorsPerAdd+1)
		for i := range ids {
			ids[i] = fmt.Sprintf("member_%03d", i)
		}
		_, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  identity.AccessEdit,
			UserIDs:      ids,
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("invalid level enum rejected", func(t *testing.T) {
		_, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  identity.AccessLevel("owner"),
			UserIDs:      []string{"user_owner"},
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("type-incompatible levels rejected", func(t *testing.T) {
		_, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceKnowledgeBase,
			ResourceID:   "kb_1",
			AccessLevel:  identity.AccessView,
			UserIDs:      []string{"user_owner"},
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "view access is not supported for knowledgeBase" {
			t.Fatalf("message = %q", appErr.Message())
		}

		_, err = svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceDocument,
			ResourceID:   "doc_1",
			AccessLevel:  identity.AccessUse,
			UserIDs:      []string{"user_owner"},
		})
		appErr = requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "use access is not supported for document" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("non-manager cannot add even with valid input", func(t *testing.T) {
		insertUser(t, "member_x")
		insertWorkspaceMember(t, "ws_1", "member_x", "member", false)
		memberActor := resolveActor(t, svc, "member_x", "ws_1")
		_, err := svc.AddCollaborators(ctx, memberActor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  identity.AccessEdit,
			UserIDs:      []string{"member_x"},
		})
		requireErrorKind(t, err, app.ErrorKindForbidden)
	})
}

func TestAddCollaboratorsInactiveMemberRollsBackWholeBatch(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "member_a", "member_removed", "member_outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_a", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_removed", "member", true)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)
	// Existing grant that must remain untouched when the batch rolls back.
	insertResourcePermission(t, "ws_1", "agent", "agent_1", "edit", nullString("member_a"))

	actor := resolveActor(t, svc, "user_owner", "ws_1")

	cases := []struct {
		name    string
		userIDs []string
	}{
		{"removed member", []string{"member_a", "member_removed"}},
		{"non-member", []string{"member_a", "member_outsider"}},
		{"unknown user", []string{"member_a", "ghost_user"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
				ResourceType: identity.ResourceAgent,
				ResourceID:   "agent_1",
				AccessLevel:  identity.AccessView,
				UserIDs:      tc.userIDs,
			})
			appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
			if appErr.Message() != "Every collaborator must be an active member of the workspace" {
				t.Fatalf("message = %q", appErr.Message())
			}

			if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 1 {
				t.Fatalf("grant count = %d, want 1 (only pre-existing grant)", got)
			}
			existing, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_a"))
			if !ok {
				t.Fatal("pre-existing grant disappeared")
			}
			if existing.AccessLevel != "edit" {
				t.Fatalf("pre-existing grant was modified: %q", existing.AccessLevel)
			}
			for _, target := range tc.userIDs {
				if target == "member_a" {
					continue
				}
				if _, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString(target)); ok {
					t.Fatalf("partial grant written for %s", target)
				}
			}
		})
	}
}

func TestAddCollaboratorsLocksMembershipRowsWithForUpdate(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	insertUser(t, "user_owner")
	insertUser(t, "member_a")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_a", "member", false)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)
	actor := resolveActor(t, svc, "user_owner", "ws_1")

	// Connection 1 simulates removeMember holding the same FOR UPDATE lock on
	// the membership row before revoking grants.
	lockTx, err := testDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	defer func() { _ = lockTx.Rollback() }()
	var lockedUser string
	if err := lockTx.QueryRowContext(ctx, `SELECT user_id FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 FOR UPDATE`, "ws_1", "member_a").Scan(&lockedUser); err != nil {
		t.Fatalf("lock membership row: %v", err)
	}

	type addResult struct {
		res app.AddedCollaborators
		err error
	}
	done := make(chan addResult, 1)
	addCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	go func() {
		res, err := svc.AddCollaborators(addCtx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent_1",
			AccessLevel:  identity.AccessEdit,
			UserIDs:      []string{"member_a"},
		})
		done <- addResult{res: res, err: err}
	}()

	select {
	case got := <-done:
		t.Fatalf("AddCollaborators did not block on FOR UPDATE membership lock: %+v, err=%v", got.res, got.err)
	case <-time.After(150 * time.Millisecond):
	}

	// Connection 1 performs the membership removal and commits; the waiting
	// add must re-evaluate deleted_at IS NULL, see the removed member, and fail
	// without writing any grant.
	if _, err := lockTx.ExecContext(ctx, `UPDATE workspace_members SET deleted_at = now()
		WHERE workspace_id = $1 AND user_id = $2`, "ws_1", "member_a"); err != nil {
		t.Fatalf("soft delete member in lock tx: %v", err)
	}
	if err := lockTx.Commit(); err != nil {
		t.Fatalf("commit lock tx: %v", err)
	}

	select {
	case got := <-done:
		requireErrorKind(t, got.err, app.ErrorKindBadRequest)
	case <-time.After(5 * time.Second):
		t.Fatal("AddCollaborators did not resume after membership lock released")
	}
	if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 0 {
		t.Fatalf("grant count = %d, want 0 after membership removal won the race", got)
	}
}

func TestListCollaboratorsProfilesOrderingAndIsolation(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	insertUser(t, "user_owner")
	insertUserProfile(t, "member_a", "avatar-a", "a@example.com", "Alice", "alice")
	insertUser(t, "member_b")
	insertUser(t, "member_c")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_a", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_b", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_c", "member", false)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)
	insertAgent(t, "agent_empty", "user_owner", nullString("ws_1"), "public", "", false, false)
	insertAgent(t, "agent_orphan", "user_owner", nullString("ws_1"), "public", "", false, false)

	// Explicit timestamps exercise created_at ordering + user_id tiebreak.
	execSQL(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id, created_at)
		VALUES ('agent', 'agent_1', 'ws_1', 'edit', NULL, '2026-01-01T00:00:00Z')`)
	execSQL(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id, created_at)
		VALUES ('agent', 'agent_1', 'ws_1', 'edit', 'member_b', '2026-01-02T00:00:00Z')`)
	execSQL(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id, created_at)
		VALUES ('agent', 'agent_1', 'ws_1', 'view', 'member_a', '2026-01-01T00:00:00Z')`)
	execSQL(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id, created_at)
		VALUES ('agent', 'agent_1', 'ws_1', 'use', 'member_c', '2026-01-02T00:00:00Z')`)

	// A grant whose users row is missing must surface with user = null. The FK
	// would normally block it, so insert it with replication triggers disabled
	// on a dedicated connection.
	conn, err := testDB.Conn(ctx)
	if err != nil {
		t.Fatalf("open conn: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `SET session_replication_role = 'replica'`); err != nil {
		_ = conn.Close()
		t.Fatalf("disable replication triggers: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO resource_permissions
		(resource_type, resource_id, workspace_id, access_level, user_id)
		VALUES ('agent', 'agent_orphan', 'ws_1', 'view', 'ghost_member')`); err != nil {
		_, _ = conn.ExecContext(ctx, `SET session_replication_role = 'origin'`)
		_ = conn.Close()
		t.Fatalf("insert orphan grant: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `SET session_replication_role = 'origin'`); err != nil {
		_ = conn.Close()
		t.Fatalf("restore replication triggers: %v", err)
	}
	_ = conn.Close()

	actor := resolveActor(t, svc, "user_owner", "ws_1")
	rows, err := svc.ListCollaborators(ctx, actor, identity.ResourceAgent, "agent_1")
	if err != nil {
		t.Fatalf("ListCollaborators: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("len = %d, want 3 (general row excluded): %+v", len(rows), rows)
	}
	wantOrder := []struct {
		userID string
		level  identity.AccessLevel
	}{
		{"member_a", identity.AccessView},
		{"member_b", identity.AccessEdit},
		{"member_c", identity.AccessUse},
	}
	for i, want := range wantOrder {
		if rows[i].UserID != want.userID || rows[i].AccessLevel != want.level {
			t.Fatalf("rows[%d] = (%s,%s), want (%s,%s)", i, rows[i].UserID, rows[i].AccessLevel, want.userID, want.level)
		}
	}
	if rows[0].User == nil || rows[0].User.ID != "member_a" ||
		rows[0].User.Avatar == nil || *rows[0].User.Avatar != "avatar-a" ||
		rows[0].User.Email == nil || *rows[0].User.Email != "a@example.com" ||
		rows[0].User.FullName == nil || *rows[0].User.FullName != "Alice" ||
		rows[0].User.Username == nil || *rows[0].User.Username != "alice" {
		t.Fatalf("member_a profile = %+v", rows[0].User)
	}
	if rows[1].User == nil || rows[1].User.ID != "member_b" || rows[1].User.Avatar != nil ||
		rows[1].User.Email != nil || rows[1].User.FullName != nil || rows[1].User.Username != nil {
		t.Fatalf("member_b profile = %+v, want non-nil user with null nullable fields", rows[1].User)
	}

	orphanRows, err := svc.ListCollaborators(ctx, actor, identity.ResourceAgent, "agent_orphan")
	if err != nil {
		t.Fatalf("list orphan: %v", err)
	}
	if len(orphanRows) != 1 || orphanRows[0].UserID != "ghost_member" || orphanRows[0].User != nil {
		t.Fatalf("orphan rows = %+v, want single row with nil profile", orphanRows)
	}

	emptyRows, err := svc.ListCollaborators(ctx, actor, identity.ResourceAgent, "agent_empty")
	if err != nil {
		t.Fatalf("list empty: %v", err)
	}
	if emptyRows == nil || len(emptyRows) != 0 {
		t.Fatalf("empty rows = %#v, want non-nil empty slice", emptyRows)
	}

	// Non-manager cannot list.
	insertUser(t, "member_plain")
	insertWorkspaceMember(t, "ws_1", "member_plain", "member", false)
	plainActor := resolveActor(t, svc, "member_plain", "ws_1")
	_, err = svc.ListCollaborators(ctx, plainActor, identity.ResourceAgent, "agent_1")
	requireErrorKind(t, err, app.ErrorKindForbidden)
}

func TestRemoveCollaboratorTargetsOnlyOneMemberAndIsIdempotent(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "member_a", "member_b", "member_plain"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "member_a", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_b", "member", false)
	insertWorkspaceMember(t, "ws_1", "member_plain", "member", false)
	insertAgent(t, "agent_1", "user_owner", nullString("ws_1"), "public", "", false, false)

	insertResourcePermission(t, "ws_1", "agent", "agent_1", "edit", nullString("member_a"))
	insertResourcePermission(t, "ws_1", "agent", "agent_1", "view", nullString("member_b"))
	insertResourcePermission(t, "ws_1", "agent", "agent_1", "use", sql.NullString{})

	actor := resolveActor(t, svc, "user_owner", "ws_1")
	res, err := svc.RemoveCollaborator(ctx, actor, identity.ResourceAgent, "agent_1", "member_a")
	if err != nil {
		t.Fatalf("RemoveCollaborator: %v", err)
	}
	if !res.Deleted || res.ID != "member_a" {
		t.Fatalf("result = %+v, want deleted member_a", res)
	}
	if _, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_a")); ok {
		t.Fatal("member_a grant still exists")
	}
	if _, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_b")); !ok {
		t.Fatal("member_b grant was deleted")
	}
	if _, ok := loadGrant(t, "ws_1", "agent", "agent_1", sql.NullString{}); !ok {
		t.Fatal("general access row was deleted")
	}

	// Idempotent second delete of the same member.
	res, err = svc.RemoveCollaborator(ctx, actor, identity.ResourceAgent, "agent_1", "member_a")
	if err != nil || !res.Deleted || res.ID != "member_a" {
		t.Fatalf("second remove = %+v, err=%v", res, err)
	}
	// Removing a user with no grant is also a successful no-op.
	res, err = svc.RemoveCollaborator(ctx, actor, identity.ResourceAgent, "agent_1", "never_granted")
	if err != nil || !res.Deleted || res.ID != "never_granted" {
		t.Fatalf("remove never_granted = %+v, err=%v", res, err)
	}

	// Non-manager cannot remove.
	plainActor := resolveActor(t, svc, "member_plain", "ws_1")
	_, err = svc.RemoveCollaborator(ctx, plainActor, identity.ResourceAgent, "agent_1", "member_b")
	requireErrorKind(t, err, app.ErrorKindForbidden)
	if _, ok := loadGrant(t, "ws_1", "agent", "agent_1", nullString("member_b")); !ok {
		t.Fatal("member_b grant was deleted by a non-manager request")
	}
}
