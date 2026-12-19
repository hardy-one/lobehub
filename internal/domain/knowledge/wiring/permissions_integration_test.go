package wiring_test

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type resourcePermissionRow struct {
	ID          string
	AccessLevel string
	CreatedBy   sql.NullString
	UserID      sql.NullString
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func loadResourcePermissionRows(
	t *testing.T,
	workspaceID string,
	resourceType string,
	resourceID string,
) []resourcePermissionRow {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(), `SELECT
		id::text, access_level, created_by, user_id, created_at, updated_at
		FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3
		ORDER BY user_id NULLS FIRST, id`, workspaceID, resourceType, resourceID)
	if err != nil {
		t.Fatalf("query resource_permissions: %v", err)
	}
	defer rows.Close()
	var out []resourcePermissionRow
	for rows.Next() {
		var row resourcePermissionRow
		if err := rows.Scan(
			&row.ID,
			&row.AccessLevel,
			&row.CreatedBy,
			&row.UserID,
			&row.CreatedAt,
			&row.UpdatedAt,
		); err != nil {
			t.Fatalf("scan resource_permissions: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate resource_permissions: %v", err)
	}
	return out
}

func insertResourcePermissionFixture(
	t *testing.T,
	workspaceID string,
	resourceType string,
	resourceID string,
	accessLevel string,
	userID string,
	createdBy string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO resource_permissions
		(workspace_id, resource_type, resource_id, access_level, user_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		workspaceID,
		resourceType,
		resourceID,
		accessLevel,
		nullableStringArg(userID),
		nullableStringArg(createdBy),
	)
}

func TestResourcePermissionWriterWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	// Existing collaborator grant and another workspace's general row must
	// both remain untouched by ws_1's workspace-wide upsert.
	insertResourcePermissionFixture(t, "ws_1", "document", "doc_a", "view", "bob", "alice")
	insertResourcePermissionFixture(t, "ws_2", "document", "doc_a", "view", "", "carol")

	ctx := testContext(t)
	actor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	writer := wiring.NewResourcePermissionWriter(testDB, actor)

	err := writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
		WorkspaceID:  "ws_1",
		ResourceType: app.ResourceTypeDocument,
		ResourceID:   "doc_a",
		AccessLevel:  "edit",
		CreatedBy:    "alice",
	})
	requireNoError(t, err)

	ws1Rows := loadResourcePermissionRows(t, "ws_1", "document", "doc_a")
	if len(ws1Rows) != 2 {
		t.Fatalf("ws_1 rows = %+v, want general + collaborator", ws1Rows)
	}
	var general, collaborator *resourcePermissionRow
	for i := range ws1Rows {
		if ws1Rows[i].UserID.Valid {
			collaborator = &ws1Rows[i]
		} else {
			general = &ws1Rows[i]
		}
	}
	if general == nil || collaborator == nil {
		t.Fatalf("ws_1 rows = %+v, want one general and one collaborator row", ws1Rows)
	}
	if general.AccessLevel != "edit" || !general.CreatedBy.Valid ||
		general.CreatedBy.String != "alice" {
		t.Fatalf("general row = %+v, want edit by alice", *general)
	}
	if general.CreatedAt.IsZero() || general.UpdatedAt.Before(general.CreatedAt) {
		t.Fatalf("general timestamps = created %v updated %v", general.CreatedAt, general.UpdatedAt)
	}
	if collaborator.UserID.String != "bob" || collaborator.AccessLevel != "view" ||
		!collaborator.CreatedBy.Valid || collaborator.CreatedBy.String != "alice" {
		t.Fatalf("collaborator row changed = %+v", *collaborator)
	}

	ws2Rows := loadResourcePermissionRows(t, "ws_2", "document", "doc_a")
	if len(ws2Rows) != 1 || ws2Rows[0].AccessLevel != "view" ||
		!ws2Rows[0].CreatedBy.Valid || ws2Rows[0].CreatedBy.String != "carol" {
		t.Fatalf("ws_2 rows = %+v, want untouched view by carol", ws2Rows)
	}

	// Force an old timestamp so the update path's preserved created_at and
	// refreshed updated_at are unambiguous.
	execSQL(t, `UPDATE resource_permissions
		SET created_at = '2000-01-01 00:00:00+00', updated_at = '2000-01-01 00:00:00+00'
		WHERE workspace_id = 'ws_1' AND resource_type = 'document'
		  AND resource_id = 'doc_a' AND user_id IS NULL`)
	generalID := general.ID

	err = writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
		WorkspaceID:  "ws_1",
		ResourceType: app.ResourceTypeDocument,
		ResourceID:   "doc_a",
		AccessLevel:  "view",
		CreatedBy:    "bob",
	})
	requireNoError(t, err)

	updatedRows := loadResourcePermissionRows(t, "ws_1", "document", "doc_a")
	if len(updatedRows) != 2 {
		t.Fatalf("ws_1 rows after update = %+v, want 2", updatedRows)
	}
	var updatedGeneral *resourcePermissionRow
	for i := range updatedRows {
		if !updatedRows[i].UserID.Valid {
			updatedGeneral = &updatedRows[i]
		}
	}
	if updatedGeneral == nil {
		t.Fatalf("general row missing after update: %+v", updatedRows)
	}
	if updatedGeneral.ID != generalID {
		t.Fatalf("general row id = %q, want preserved %q", updatedGeneral.ID, generalID)
	}
	if updatedGeneral.AccessLevel != "view" || !updatedGeneral.CreatedBy.Valid ||
		updatedGeneral.CreatedBy.String != "bob" {
		t.Fatalf("updated general row = %+v, want view by bob", *updatedGeneral)
	}
	wantCreated := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if !updatedGeneral.CreatedAt.Equal(wantCreated) {
		t.Fatalf("created_at = %v, want preserved %v", updatedGeneral.CreatedAt, wantCreated)
	}
	if !updatedGeneral.UpdatedAt.After(updatedGeneral.CreatedAt) {
		t.Fatalf("updated_at = %v, want after %v", updatedGeneral.UpdatedAt, updatedGeneral.CreatedAt)
	}

	t.Run("validation nil db receiver and canceled context", func(t *testing.T) {
		before := loadResourcePermissionRows(t, "ws_1", "document", "doc_a")
		invalid := []struct {
			name   string
			writer *wiring.ResourcePermissionWriter
			params app.SetAccessLevelParams
		}{
			{
				name:   "empty workspace",
				writer: writer,
				params: app.SetAccessLevelParams{
					ResourceType: app.ResourceTypeDocument, ResourceID: "doc_a",
					AccessLevel: "edit", CreatedBy: "alice",
				},
			},
			{
				name:   "empty resource type",
				writer: writer,
				params: app.SetAccessLevelParams{
					WorkspaceID: "ws_1", ResourceID: "doc_a",
					AccessLevel: "edit", CreatedBy: "alice",
				},
			},
			{
				name:   "empty resource id",
				writer: writer,
				params: app.SetAccessLevelParams{
					WorkspaceID: "ws_1", ResourceType: app.ResourceTypeDocument,
					AccessLevel: "edit", CreatedBy: "alice",
				},
			},
			{
				name:   "empty access level",
				writer: writer,
				params: app.SetAccessLevelParams{
					WorkspaceID: "ws_1", ResourceType: app.ResourceTypeDocument,
					ResourceID: "doc_a", CreatedBy: "alice",
				},
			},
			{
				name:   "mismatched workspace",
				writer: writer,
				params: app.SetAccessLevelParams{
					WorkspaceID: "ws_2", ResourceType: app.ResourceTypeDocument,
					ResourceID: "doc_a", AccessLevel: "edit", CreatedBy: "alice",
				},
			},
			{
				name:   "empty actor workspace scope",
				writer: wiring.NewResourcePermissionWriter(testDB, app.Actor{UserID: "alice"}),
				params: app.SetAccessLevelParams{
					WorkspaceID: "ws_1", ResourceType: app.ResourceTypeDocument,
					ResourceID: "doc_a", AccessLevel: "edit", CreatedBy: "alice",
				},
			},
		}
		for _, tc := range invalid {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.writer.SetAccessLevel(ctx, tc.params)
				if !errors.Is(err, wiring.ErrInvalidResourcePermissionParams) {
					t.Fatalf("error = %v, want ErrInvalidResourcePermissionParams", err)
				}
			})
		}

		ws2Before := loadResourcePermissionRows(t, "ws_2", "document", "doc_a")
		err = writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
			WorkspaceID: "ws_2", ResourceType: app.ResourceTypeDocument,
			ResourceID: "doc_a", AccessLevel: "edit", CreatedBy: "alice",
		})
		if !errors.Is(err, wiring.ErrInvalidResourcePermissionParams) {
			t.Fatalf("mismatched workspace error = %v", err)
		}
		ws2After := loadResourcePermissionRows(t, "ws_2", "document", "doc_a")
		if len(ws2After) != len(ws2Before) || ws2After[0] != ws2Before[0] {
			t.Fatalf("ws_2 row changed: before %+v after %+v", ws2Before, ws2After)
		}

		var nilWriter *wiring.ResourcePermissionWriter
		if err := nilWriter.SetAccessLevel(ctx, app.SetAccessLevelParams{
			WorkspaceID: "ws_1", ResourceType: app.ResourceTypeDocument,
			ResourceID: "doc_a", AccessLevel: "edit", CreatedBy: "alice",
		}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil receiver error = %v, want ErrNilDB", err)
		}
		if err := wiring.NewResourcePermissionWriter(nil, actor).SetAccessLevel(
			ctx,
			app.SetAccessLevelParams{
				WorkspaceID: "ws_1", ResourceType: app.ResourceTypeDocument,
				ResourceID: "doc_a", AccessLevel: "edit", CreatedBy: "alice",
			},
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db error = %v, want ErrNilDB", err)
		}

		canceled, cancel := context.WithCancel(ctx)
		cancel()
		err = writer.SetAccessLevel(canceled, app.SetAccessLevelParams{
			WorkspaceID: "ws_1", ResourceType: app.ResourceTypeDocument,
			ResourceID: "doc_a", AccessLevel: "edit", CreatedBy: "alice",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled context error = %v, want context.Canceled", err)
		}
		after := loadResourcePermissionRows(t, "ws_1", "document", "doc_a")
		if len(after) != len(before) || after[0] != before[0] || after[1] != before[1] {
			t.Fatalf("rejected calls changed rows: before %+v after %+v", before, after)
		}
	})
}

func insertWorkspaceMemberForTest(
	t *testing.T,
	workspaceID string,
	userID string,
	role string,
	removed bool,
) {
	t.Helper()
	var deletedAt any
	if removed {
		deletedAt = time.Now()
	}
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role, deleted_at)
		VALUES ($1, $2, $3, $4)`, workspaceID, userID, role, deletedAt)
}

func insertRBACRoleForTest(t *testing.T, id string, active bool, workspaceID string) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_roles (id, name, display_name, is_active, workspace_id)
		VALUES ($1, $1, $1, $2, $3)`,
		id, active, nullableStringArg(workspaceID))
}

func insertRBACPermissionForTest(t *testing.T, id, code string, active bool) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_permissions (id, code, name, category, is_active)
		VALUES ($1, $2, $2, 'test', $3)`, id, code, active)
}

func linkRolePermissionForTest(t *testing.T, roleID, permissionID string) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_role_permissions (role_id, permission_id)
		VALUES ($1, $2)`, roleID, permissionID)
}

func assignUserRoleForTest(
	t *testing.T,
	userID string,
	roleID string,
	workspaceID string,
	expiresAt *time.Time,
) {
	t.Helper()
	var expires any
	if expiresAt != nil {
		expires = *expiresAt
	}
	execSQL(t, `INSERT INTO rbac_user_roles (user_id, role_id, workspace_id, expires_at)
		VALUES ($1, $2, $3, $4)`,
		userID, roleID, nullableStringArg(workspaceID), expires)
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func requireCodesContain(t *testing.T, userID string, codes []string, want ...string) {
	t.Helper()
	set := make(map[string]int, len(codes))
	for _, code := range codes {
		set[code]++
	}
	for _, code := range want {
		if set[code] == 0 {
			t.Fatalf("%s codes missing %q: %v", userID, code, codes)
		}
		if set[code] > 1 {
			t.Fatalf("%s codes duplicate %q: %v", userID, code, codes)
		}
	}
}

func requireCodesExclude(t *testing.T, userID string, codes []string, excluded ...string) {
	t.Helper()
	for _, code := range excluded {
		for _, actual := range codes {
			if actual == code {
				t.Fatalf("%s codes = %v, must exclude %q", userID, codes, code)
			}
		}
	}
}

func TestWorkspacePermissionsReaderWithRealPG(t *testing.T) {
	resetDatabase(t)

	userIDs := []string{
		"owner_user", "admin_user", "member_user", "viewer_user",
		"removed_user", "outsider_user", "nonprimary_owner",
		"other_owner", "other_member",
	}
	for _, id := range userIDs {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "owner_user")
	insertWorkspace(t, "ws_2", "other_owner")
	insertWorkspace(t, "ws_3", "owner_user")
	insertWorkspaceMemberForTest(t, "ws_1", "owner_user", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "admin_user", "admin", false)
	insertWorkspaceMemberForTest(t, "ws_1", "member_user", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "viewer_user", "viewer", false)
	insertWorkspaceMemberForTest(t, "ws_1", "removed_user", "member", true)
	insertWorkspaceMemberForTest(t, "ws_2", "other_owner", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_2", "other_member", "member", false)
	insertWorkspaceMemberForTest(t, "ws_2", "member_user", "viewer", false)
	insertWorkspaceMemberForTest(t, "ws_3", "nonprimary_owner", "owner", false)

	insertRBACRoleForTest(t, "role_active", true, "")
	insertRBACRoleForTest(t, "role_future", true, "")
	insertRBACRoleForTest(t, "role_expired", true, "")
	insertRBACRoleForTest(t, "role_inactive", false, "")
	insertRBACRoleForTest(t, "role_ws_scoped", true, "ws_1")

	insertRBACPermissionForTest(t, "perm_active", "custom:active:all", true)
	insertRBACPermissionForTest(t, "perm_future", "custom:future:all", true)
	insertRBACPermissionForTest(t, "perm_expired", "custom:expired:all", true)
	insertRBACPermissionForTest(t, "perm_inactive", "custom:inactive:all", false)
	insertRBACPermissionForTest(t, "perm_duplicate", "agent:read:all", true)
	insertRBACPermissionForTest(t, "perm_ws_scoped", "custom:workspace_scoped:all", true)

	linkRolePermissionForTest(t, "role_active", "perm_active")
	linkRolePermissionForTest(t, "role_active", "perm_duplicate")
	linkRolePermissionForTest(t, "role_future", "perm_future")
	linkRolePermissionForTest(t, "role_expired", "perm_expired")
	linkRolePermissionForTest(t, "role_inactive", "perm_active")
	linkRolePermissionForTest(t, "role_ws_scoped", "perm_ws_scoped")

	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	expired := now.Add(-time.Hour)
	exact := now

	assignUserRoleForTest(t, "member_user", "role_active", "", nil)
	assignUserRoleForTest(t, "member_user", "role_future", "", &future)
	assignUserRoleForTest(t, "member_user", "role_expired", "", &expired)
	assignUserRoleForTest(t, "member_user", "role_inactive", "", nil)
	assignUserRoleForTest(t, "member_user", "role_ws_scoped", "ws_1", nil)
	assignUserRoleForTest(t, "outsider_user", "role_active", "", nil)
	assignUserRoleForTest(t, "removed_user", "role_active", "", nil)
	assignUserRoleForTest(t, "admin_user", "role_expired", "", &exact)
	assignUserRoleForTest(t, "other_member", "role_active", "", nil)

	ctx := testContext(t)
	actor := app.Actor{UserID: "owner_user", WorkspaceID: "ws_1"}
	clock := func() time.Time { return now }
	reader := wiring.NewWorkspacePermissionsReader(
		testDB,
		actor,
		wiring.WithWorkspacePermissionsClock(clock),
	)

	t.Run("role matrix db grants expiry and membership filter", func(t *testing.T) {
		result, err := reader.GetWorkspaceUsersPermissions(
			ctx,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs: []string{
					"owner_user", "admin_user", "member_user", "viewer_user",
					"removed_user", "outsider_user", "nonprimary_owner",
					"other_member", "unknown_user", "", "member_user",
				},
				WorkspaceID: "ws_1",
			},
		)
		requireNoError(t, err)

		wantKeys := []string{
			"admin_user", "member_user", "owner_user", "viewer_user",
		}
		if got := sortedKeys(result); !equalStrings(got, wantKeys) {
			t.Fatalf("keys = %v, want %v", got, wantKeys)
		}

		requireCodesContain(t, "owner_user", result["owner_user"],
			"workspace:delete:all", "workspace:read:all", "document:update:all",
			"knowledge_base:update:all",
		)
		requireCodesContain(t, "admin_user", result["admin_user"],
			"workspace:read:all", "agent:update:all", "document:delete:owner",
		)
		requireCodesExclude(t, "admin_user", result["admin_user"],
			"workspace:delete:all", "workspace:billing_manage:all", "custom:expired:all", "document:delete:all",
		)
		requireCodesContain(t, "member_user", result["member_user"],
			"workspace:read:all", "agent:update:owner", "custom:active:all",
			"custom:future:all", "agent:read:all",
		)
		requireCodesExclude(t, "member_user", result["member_user"],
			"custom:expired:all", "custom:inactive:all", "custom:workspace_scoped:all",
			"agent:update:all", "workspace:delete:all",
		)
		requireCodesContain(t, "viewer_user", result["viewer_user"],
			"workspace:read:all", "document:read:all", "knowledge_base:read:all",
		)
		requireCodesExclude(t, "viewer_user", result["viewer_user"],
			"document:update:owner", "agent:create:owner", "document:delete:owner",
		)
		// nonprimary_owner belongs to ws_3, so ws_1 omits it.
		if _, ok := result["nonprimary_owner"]; ok {
			t.Fatalf("nonprimary_owner leaked into ws_1: %v", result["nonprimary_owner"])
		}
	})

	t.Run("require membership false keeps nonmembers global grants and empty slices", func(t *testing.T) {
		result, err := reader.GetWorkspaceUsersPermissions(
			ctx,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: false,
				UserIDs: []string{
					"removed_user", "outsider_user", "unknown_user", "",
					"other_member", "viewer_user",
				},
				WorkspaceID: "ws_1",
			},
		)
		requireNoError(t, err)

		wantKeys := []string{
			"", "other_member", "outsider_user", "removed_user", "unknown_user", "viewer_user",
		}
		if got := sortedKeys(result); !equalStrings(got, wantKeys) {
			t.Fatalf("keys = %v, want %v", got, wantKeys)
		}
		for _, userID := range []string{"removed_user", "outsider_user"} {
			requireCodesContain(t, userID, result[userID],
				"custom:active:all", "agent:read:all",
			)
			requireCodesExclude(t, userID, result[userID],
				"workspace:read:all", "document:update:owner", "custom:expired:all",
			)
		}
		requireCodesContain(t, "other_member", result["other_member"],
			"custom:active:all", "agent:read:all",
		)
		requireCodesExclude(t, "other_member", result["other_member"],
			"workspace:read:all", "document:update:owner",
		)
		for _, userID := range []string{"unknown_user", ""} {
			codes, ok := result[userID]
			if !ok {
				t.Fatalf("missing key %q", userID)
			}
			if codes == nil {
				t.Fatalf("%q codes = nil, want non-nil empty slice", userID)
			}
			if len(codes) != 0 {
				t.Fatalf("%q codes = %v, want empty", userID, codes)
			}
		}
		requireCodesContain(t, "viewer_user", result["viewer_user"], "workspace:read:all")
	})

	t.Run("cross workspace isolation and scope mismatch", func(t *testing.T) {
		otherReader := wiring.NewWorkspacePermissionsReader(
			testDB,
			app.Actor{UserID: "other_owner", WorkspaceID: "ws_2"},
			wiring.WithWorkspacePermissionsClock(clock),
		)
		result, err := otherReader.GetWorkspaceUsersPermissions(
			ctx,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           []string{"other_member", "member_user", "owner_user"},
				WorkspaceID:       "ws_2",
			},
		)
		requireNoError(t, err)
		if got := sortedKeys(result); !equalStrings(got, []string{"member_user", "other_member"}) {
			t.Fatalf("ws_2 keys = %v, want member_user + other_member", got)
		}
		requireCodesContain(t, "other_member", result["other_member"],
			"workspace:read:all", "agent:update:owner", "custom:active:all",
		)
		requireCodesContain(t, "member_user", result["member_user"],
			"workspace:read:all", "document:read:all", "custom:active:all",
		)
		requireCodesExclude(t, "member_user", result["member_user"],
			"document:update:owner", "agent:update:owner", "custom:workspace_scoped:all",
		)

		ws3Reader := wiring.NewWorkspacePermissionsReader(
			testDB,
			app.Actor{UserID: "nonprimary_owner", WorkspaceID: "ws_3"},
			wiring.WithWorkspacePermissionsClock(clock),
		)
		ws3Result, err := ws3Reader.GetWorkspaceUsersPermissions(
			ctx,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           []string{"nonprimary_owner"},
				WorkspaceID:       "ws_3",
			},
		)
		requireNoError(t, err)
		requireCodesContain(t, "nonprimary_owner", ws3Result["nonprimary_owner"],
			"workspace:read:all", "agent:update:all",
		)
		requireCodesExclude(t, "nonprimary_owner", ws3Result["nonprimary_owner"],
			"workspace:delete:all", "workspace:billing_manage:all",
		)

		_, err = reader.GetWorkspaceUsersPermissions(ctx, app.WorkspaceUsersPermissionsParams{
			RequireMembership: true,
			UserIDs:           []string{"other_member"},
			WorkspaceID:       "ws_2",
		})
		if !errors.Is(err, wiring.ErrInvalidWorkspacePermissionsParams) {
			t.Fatalf("mismatched workspace error = %v", err)
		}
		_, err = reader.GetWorkspaceUsersPermissions(ctx, app.WorkspaceUsersPermissionsParams{
			RequireMembership: true,
			UserIDs:           []string{"other_member"},
			WorkspaceID:       "",
		})
		if !errors.Is(err, wiring.ErrInvalidWorkspacePermissionsParams) {
			t.Fatalf("empty workspace error = %v", err)
		}
	})

	t.Run("empty user ids nil db receiver and canceled context", func(t *testing.T) {
		empty, err := reader.GetWorkspaceUsersPermissions(ctx, app.WorkspaceUsersPermissionsParams{
			RequireMembership: true,
			UserIDs:           nil,
			WorkspaceID:       "",
		})
		requireNoError(t, err)
		if empty == nil || len(empty) != 0 {
			t.Fatalf("empty UserIDs = %#v, want empty map", empty)
		}
		dup, err := reader.GetWorkspaceUsersPermissions(nil, app.WorkspaceUsersPermissionsParams{
			RequireMembership: true,
			UserIDs:           []string{"viewer_user", "viewer_user"},
			WorkspaceID:       "ws_1",
		})
		requireNoError(t, err)
		if len(dup) != 1 {
			t.Fatalf("deduped result = %#v, want one user", dup)
		}

		var nilReader *wiring.WorkspacePermissionsReader
		if _, err := nilReader.GetWorkspaceUsersPermissions(
			ctx,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           []string{"viewer_user"},
				WorkspaceID:       "ws_1",
			},
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil receiver error = %v, want ErrNilDB", err)
		}
		if _, err := wiring.NewWorkspacePermissionsReader(nil, actor).
			GetWorkspaceUsersPermissions(ctx, app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           []string{"viewer_user"},
				WorkspaceID:       "ws_1",
			}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db error = %v, want ErrNilDB", err)
		}
		emptyScope := wiring.NewWorkspacePermissionsReader(
			testDB,
			app.Actor{UserID: "owner_user"},
		)
		if _, err := emptyScope.GetWorkspaceUsersPermissions(
			ctx,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           []string{"viewer_user"},
				WorkspaceID:       "ws_1",
			},
		); !errors.Is(err, wiring.ErrInvalidWorkspacePermissionsParams) {
			t.Fatalf("empty actor workspace error = %v", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := reader.GetWorkspaceUsersPermissions(
			canceled,
			app.WorkspaceUsersPermissionsParams{
				RequireMembership: true,
				UserIDs:           []string{"viewer_user"},
				WorkspaceID:       "ws_1",
			},
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled context error = %v, want context.Canceled", err)
		}
	})
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
