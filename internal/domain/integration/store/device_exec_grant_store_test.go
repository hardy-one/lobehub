package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestDeviceExecGrantStoreLifecycleAndContext(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertDeviceRow(t, "alice", "dev-1", strPtr(wsOne), "public")
	insertDeviceRow(t, "alice", "dev-2", strPtr(wsTwo), "public")
	execSQL(t, `UPDATE devices SET friendly_name = 'Build Box', hostname = 'build-01' WHERE device_id = 'dev-1'`)

	clock := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	grants := store.NewDeviceExecGrantStore(pgtest.DB, store.DeviceExecGrantStoreOptions{
		WorkspaceID: wsOne,
		Clock:       now,
	})
	ctx := context.Background()
	expiresAt := clock.Add(time.Hour)

	first, err := grants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID:  "dev-1",
		GranteeID: "bob",
		GrantedBy: "alice",
		Note:      strPtr("pairing session"),
		ExpiresAt: &expiresAt,
	})
	if err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if first.WorkspaceID != wsOne || first.DeviceID != "dev-1" ||
		first.GranteeID != "bob" || first.GrantedBy != "alice" ||
		first.Note == nil || *first.Note != "pairing session" {
		t.Fatalf("grant row = %#v", first)
	}
	if first.ExpiresAt == nil || !first.ExpiresAt.Equal(expiresAt) ||
		first.RevokedAt != nil || first.RevokedBy != nil {
		t.Fatalf("grant lifecycle fields = %#v", first)
	}

	active, err := grants.FindActive(ctx, "dev-1", "bob")
	if err != nil || active.ID != first.ID {
		t.Fatalf("FindActive = %#v, %v", active, err)
	}
	if _, err := grants.FindActive(ctx, "dev-1", "carol"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("FindActive other grantee err = %v", err)
	}

	// Re-granting revokes the previous active row and inserts a new one.
	clock = clock.Add(time.Minute)
	later := clock.Add(2 * time.Hour)
	replaced, err := grants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-1", GranteeID: "bob", GrantedBy: "alice", ExpiresAt: &later,
	})
	if err != nil {
		t.Fatalf("re-Grant: %v", err)
	}
	if replaced.ID == first.ID {
		t.Fatal("re-grant reused the revoked row id")
	}
	if got := countRows(t, `SELECT count(*) FROM device_exec_grants
		WHERE workspace_id = $1 AND device_id = 'dev-1' AND grantee_id = 'bob' AND revoked_at IS NULL`, wsOne); got != 1 {
		t.Fatalf("active grant count = %d, want 1", got)
	}
	if got := countRows(t, `SELECT count(*) FROM device_exec_grants
		WHERE workspace_id = $1 AND device_id = 'dev-1' AND grantee_id = 'bob' AND revoked_at IS NOT NULL AND revoked_by = 'alice'`, wsOne); got != 1 {
		t.Fatalf("revoked grant count = %d, want 1", got)
	}
	active, err = grants.FindActive(ctx, "dev-1", "bob")
	if err != nil || active.ID != replaced.ID {
		t.Fatalf("FindActive after re-grant = %#v, %v", active, err)
	}

	if err := grants.Touch(ctx, active.ID); err != nil {
		t.Fatalf("Touch: %v", err)
	}
	active, err = grants.FindActive(ctx, "dev-1", "bob")
	if err != nil || active.LastUsedAt == nil || !active.LastUsedAt.Equal(clock) {
		t.Fatalf("Touch did not set last_used_at: %#v, %v", active, err)
	}

	items, err := grants.ListActive(ctx, "dev-1")
	if err != nil || len(items) != 1 || items[0].ID != replaced.ID {
		t.Fatalf("ListActive = %v, %v", items, err)
	}
	contextItems, err := grants.ListActiveWithContext(ctx)
	if err != nil || len(contextItems) != 1 {
		t.Fatalf("ListActiveWithContext = %v, %v", contextItems, err)
	}
	item := contextItems[0]
	if item.EnrollerUserID != "alice" || item.DeviceFriendlyName == nil ||
		*item.DeviceFriendlyName != "Build Box" ||
		item.DeviceHostname == nil || *item.DeviceHostname != "build-01" ||
		item.DeviceVisibility != "public" {
		t.Fatalf("device context = %#v", item)
	}
	if item.GranteeUsername == nil || *item.GranteeUsername != "bob_name" ||
		item.GranteeFullName == nil || *item.GranteeFullName != "Full bob" ||
		item.GranterUsername == nil || *item.GranterUsername != "alice_name" {
		t.Fatalf("user context = %#v", item)
	}

	// Expired grants are neither active nor listed.
	soon := clock.Add(30 * time.Second)
	if _, err := grants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-1", GranteeID: "carol", GrantedBy: "alice", ExpiresAt: &soon,
	}); err != nil {
		t.Fatalf("Grant carol: %v", err)
	}
	clock = clock.Add(time.Minute)
	if _, err := grants.FindActive(ctx, "dev-1", "carol"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired grant err = %v, want ErrNotFound", err)
	}
	items, err = grants.ListActive(ctx, "dev-1")
	if err != nil || len(items) != 1 || items[0].GranteeID != "bob" {
		t.Fatalf("ListActive after carol expiry = %v, %v", items, err)
	}

	// Revoke stamps the row and is idempotent.
	clock = time.Date(2026, 12, 19, 14, 0, 0, 0, time.UTC)
	if _, err := grants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-1", GranteeID: "carol", GrantedBy: "alice",
	}); err != nil {
		t.Fatalf("Grant carol (no expiry): %v", err)
	}
	revoked, err := grants.Revoke(ctx, "dev-1", "carol", "bob")
	if err != nil || !revoked {
		t.Fatalf("Revoke = %v, %v", revoked, err)
	}
	if revokedAgain, err := grants.Revoke(ctx, "dev-1", "carol", "bob"); err != nil || revokedAgain {
		t.Fatalf("second Revoke = %v, %v", revokedAgain, err)
	}
	if _, err := grants.FindActive(ctx, "dev-1", "carol"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked grant still active: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM device_exec_grants
		WHERE workspace_id = $1 AND device_id = 'dev-1' AND grantee_id = 'carol'
			AND revoked_at IS NOT NULL AND revoked_by = 'bob'`, wsOne); got != 1 {
		t.Fatalf("revoked_by not stamped: count=%d", got)
	}
}

func TestDeviceExecGrantStoreWorkspaceIsolationAndErrors(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertDeviceRow(t, "alice", "dev-1", strPtr(wsOne), "public")
	insertDeviceRow(t, "alice", "dev-2", strPtr(wsTwo), "public")

	ctx := context.Background()
	wsOneGrants := store.NewDeviceExecGrantStore(pgtest.DB, store.DeviceExecGrantStoreOptions{
		WorkspaceID: wsOne,
	})
	wsTwoGrants := store.NewDeviceExecGrantStore(pgtest.DB, store.DeviceExecGrantStoreOptions{
		WorkspaceID: wsTwo,
	})
	if _, err := wsOneGrants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-1", GranteeID: "bob", GrantedBy: "alice",
	}); err != nil {
		t.Fatalf("wsOne Grant: %v", err)
	}
	if items, err := wsTwoGrants.ListActive(ctx, "dev-1"); err != nil || len(items) != 0 {
		t.Fatalf("wsTwo ListActive(dev-1) = %v, %v", items, err)
	}
	if _, err := wsTwoGrants.FindActive(ctx, "dev-1", "bob"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wsTwo FindActive err = %v", err)
	}
	if revoked, err := wsTwoGrants.Revoke(ctx, "dev-1", "bob", "alice"); err != nil || revoked {
		t.Fatalf("wsTwo Revoke = %v, %v", revoked, err)
	}
	if contextItems, err := wsTwoGrants.ListActiveWithContext(ctx); err != nil || len(contextItems) != 0 {
		t.Fatalf("wsTwo ListActiveWithContext = %v, %v", contextItems, err)
	}
	if _, err := wsTwoGrants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-2", GranteeID: "bob", GrantedBy: "alice",
	}); err != nil {
		t.Fatalf("wsTwo Grant: %v", err)
	}

	// Missing user satisfies FK violation; missing device simply has no row.
	if _, err := wsOneGrants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-1", GranteeID: "ghost", GrantedBy: "alice",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("unknown grantee err = %v, want ErrReferenceViolation", err)
	}
	// Grants whose device left the workspace are dropped from context list.
	insertDeviceRow(t, "alice", "dev-gone", strPtr(wsOne), "public")
	if _, err := wsOneGrants.Grant(ctx, store.GrantDeviceExecInput{
		DeviceID: "dev-gone", GranteeID: "bob", GrantedBy: "alice",
	}); err != nil {
		t.Fatalf("Grant dev-gone: %v", err)
	}
	execSQL(t, `DELETE FROM devices WHERE workspace_id = $1 AND device_id = 'dev-gone'`, wsOne)
	contextItems, err := wsOneGrants.ListActiveWithContext(ctx)
	if err != nil {
		t.Fatalf("ListActiveWithContext after device removal: %v", err)
	}
	for _, item := range contextItems {
		if item.Grant.DeviceID == "dev-gone" {
			t.Fatal("context list kept a grant whose device left the workspace")
		}
	}

	if _, err := store.NewDeviceExecGrantStore(pgtest.DB, store.DeviceExecGrantStoreOptions{}).
		ListActive(ctx, "dev-1"); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("empty workspace err = %v, want ErrScopeMismatch", err)
	}
	if _, err := store.NewDeviceExecGrantStore(nil, store.DeviceExecGrantStoreOptions{
		WorkspaceID: wsOne,
	}).ListActive(ctx, "dev-1"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v, want ErrNilDB", err)
	}
}
