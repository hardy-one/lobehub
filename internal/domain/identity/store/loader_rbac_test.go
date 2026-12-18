package store_test

import (
	"database/sql"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestEffectiveRBACPermissionCodesFiltering(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, id := range []string{"user_target", "user_owner1", "user_owner2"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner1")
	insertWorkspace(t, "ws_2", "user_owner2")
	insertWorkspaceMember(t, "ws_1", "user_owner1", "owner", false)
	insertWorkspaceMember(t, "ws_2", "user_owner2", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_target", "viewer", false)

	// Active role with one active permission and one inactive permission.
	insertRBACRole(t, "role_active", true, sql.NullString{})
	insertRBACPermission(t, "perm_read", "agent:read:all", true)
	insertRBACPermission(t, "perm_extra", "custom:extra:all", true)
	insertRBACPermission(t, "perm_inactive", "custom:inactive:all", false)
	linkRolePermission(t, "role_active", "perm_read")
	linkRolePermission(t, "role_active", "perm_extra")
	linkRolePermission(t, "role_active", "perm_inactive")

	// Second active role granting the same code (tests DISTINCT/dedup).
	insertRBACRole(t, "role_dup", true, sql.NullString{})
	linkRolePermission(t, "role_dup", "perm_read")

	// Future expiration is still active at now.
	insertRBACRole(t, "role_future", true, sql.NullString{})
	insertRBACPermission(t, "perm_future", "custom:future:all", true)
	linkRolePermission(t, "role_future", "perm_future")

	// Expired assignments: expires_at == now and expires_at < now.
	insertRBACRole(t, "role_expired_equal", true, sql.NullString{})
	insertRBACPermission(t, "perm_expired_equal", "custom:expired_equal:all", true)
	linkRolePermission(t, "role_expired_equal", "perm_expired_equal")
	insertRBACRole(t, "role_expired_past", true, sql.NullString{})
	insertRBACPermission(t, "perm_expired_past", "custom:expired_past:all", true)
	linkRolePermission(t, "role_expired_past", "perm_expired_past")

	// Inactive role must not contribute even with an active permission.
	insertRBACRole(t, "role_inactive", false, sql.NullString{})
	insertRBACPermission(t, "perm_inactive_role", "custom:inactive_role:all", true)
	linkRolePermission(t, "role_inactive", "perm_inactive_role")

	// Workspace-scoped assignments: ws1 (current), ws2 (other workspace).
	insertRBACRole(t, "role_scope_ws1", true, sql.NullString{})
	insertRBACPermission(t, "perm_scope_ws1", "custom:workspace_scope:all", true)
	linkRolePermission(t, "role_scope_ws1", "perm_scope_ws1")
	insertRBACRole(t, "role_scope_ws2", true, sql.NullString{})
	insertRBACPermission(t, "perm_scope_ws2", "custom:other_workspace:all", true)
	linkRolePermission(t, "role_scope_ws2", "perm_scope_ws2")

	assignUserRole(t, "user_target", "role_active", sql.NullString{}, sql.NullTime{})
	assignUserRole(t, "user_target", "role_dup", sql.NullString{}, sql.NullTime{})
	assignUserRole(t, "user_target", "role_future", sql.NullString{},
		sql.NullTime{Time: now.Add(time.Hour), Valid: true})
	assignUserRole(t, "user_target", "role_expired_equal", sql.NullString{},
		sql.NullTime{Time: now, Valid: true})
	assignUserRole(t, "user_target", "role_expired_past", sql.NullString{},
		sql.NullTime{Time: now.Add(-time.Hour), Valid: true})
	assignUserRole(t, "user_target", "role_inactive", sql.NullString{}, sql.NullTime{})
	assignUserRole(t, "user_target", "role_scope_ws1", nullString("ws_1"), sql.NullTime{})
	assignUserRole(t, "user_target", "role_scope_ws2", nullString("ws_2"), sql.NullTime{})

	loader := store.NewLoader(testDB, store.WithClock(func() time.Time { return now }))

	t.Run("workspace context reads global assignments only", func(t *testing.T) {
		got, err := loader.EffectivePermissionCodes(ctx, "user_target", "ws_1", now)
		if err != nil {
			t.Fatalf("EffectivePermissionCodes: %v", err)
		}
		want := []string{"agent:read:all", "custom:extra:all", "custom:future:all"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("codes = %v, want %v", got, want)
		}
	})

	t.Run("non-workspace context reads every workspace scope", func(t *testing.T) {
		got, err := loader.EffectivePermissionCodes(ctx, "user_target", "", now)
		if err != nil {
			t.Fatalf("EffectivePermissionCodes: %v", err)
		}
		want := []string{
			"agent:read:all",
			"custom:extra:all",
			"custom:future:all",
			"custom:other_workspace:all",
			"custom:workspace_scope:all",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("codes = %v, want %v", got, want)
		}
	})

	t.Run("loader unions role matrix with global DB codes", func(t *testing.T) {
		insertAgent(t, "agent_ws1", "user_owner1", nullString("ws_1"), "public", "", false, false)
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_target", WorkspaceID: "ws_1",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_ws1",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("LoadPermissionContext: %v", err)
		}

		// Viewer role matrix supplies agent:read:all; global DB grants add the
		// custom codes; duplicates from role_dup collapse to a single entry.
		wantPresent := []string{
			"agent:read:all",
			"workspace:read:all",
			"custom:extra:all",
			"custom:future:all",
		}
		for _, code := range wantPresent {
			if !containsCode(req.Actor.PermissionCodes, code) {
				t.Fatalf("codes missing %q: %v", code, req.Actor.PermissionCodes)
			}
		}
		wantAbsent := []string{
			"agent:update:all",
			"custom:inactive:all",
			"custom:inactive_role:all",
			"custom:expired_equal:all",
			"custom:expired_past:all",
			"custom:workspace_scope:all",
			"custom:other_workspace:all",
		}
		for _, code := range wantAbsent {
			if containsCode(req.Actor.PermissionCodes, code) {
				t.Fatalf("codes unexpectedly contain %q: %v", code, req.Actor.PermissionCodes)
			}
		}
		count := 0
		for _, code := range req.Actor.PermissionCodes {
			if code == "agent:read:all" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("agent:read:all appears %d times, want 1: %v", count, req.Actor.PermissionCodes)
		}
		if decision := identity.EvaluatePermission(req); !decision.Allowed ||
			decision.Reason != identity.ReasonAllowGeneralAccessDefault {
			t.Fatalf("viewer view decision = %#v", decision)
		}
	})
}
