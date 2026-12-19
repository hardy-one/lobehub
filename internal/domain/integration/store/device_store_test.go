package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestDeviceStorePersonalLifecycleAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	clock := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	alice := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return clock },
	})

	ctx := context.Background()
	created, err := alice.RegisterPersonal(ctx, store.RegisterDeviceInput{
		DeviceID:       "dev-alice",
		IdentitySource: "machine-id",
		Hostname:       strPtr("host-1"),
		Platform:       strPtr("linux"),
		Architecture:   strPtr("x64"),
		Metadata:       map[string]string{"appVersion": "1.0.0"},
	})
	if err != nil {
		t.Fatalf("RegisterPersonal: %v", err)
	}
	if created.UserID != "alice" || created.DeviceID != "dev-alice" ||
		created.WorkspaceID != nil || created.Visibility != "private" {
		t.Fatalf("created ownership = %#v", created)
	}
	if created.Metadata["appVersion"] != "1.0.0" || created.WorkingDirs == nil {
		t.Fatalf("created json defaults = %#v", created)
	}
	firstSeen := created.FirstSeenAt

	updated, err := alice.UpdatePersonal(ctx, "dev-alice", store.DeviceUpdate{
		FriendlyName: store.SetOptional(strPtr("Alice Box")),
		DefaultCWD:   store.SetOptional(strPtr("/work")),
		WorkingDirs: store.SetOptional(any([]any{
			map[string]any{"path": "/work"},
		})),
	})
	if err != nil {
		t.Fatalf("UpdatePersonal: %v", err)
	}
	if updated.FriendlyName == nil || *updated.FriendlyName != "Alice Box" ||
		updated.DefaultCWD == nil || *updated.DefaultCWD != "/work" {
		t.Fatalf("updated user fields = %#v", updated)
	}
	if got, ok := updated.WorkingDirs.([]any); !ok || len(got) != 1 {
		t.Fatalf("updated workingDirs = %#v", updated.WorkingDirs)
	}

	clock = clock.Add(time.Minute)
	reRegistered, err := alice.RegisterPersonal(ctx, store.RegisterDeviceInput{
		DeviceID:       "dev-alice",
		IdentitySource: "fallback",
		Hostname:       strPtr("host-2"),
		Metadata:       map[string]string{"cliVersion": "2.0.0"},
	})
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if reRegistered.ID != created.ID || !reRegistered.FirstSeenAt.Equal(firstSeen) {
		t.Fatalf("re-register identity/timestamps changed: id=%s firstSeen=%v", reRegistered.ID, reRegistered.FirstSeenAt)
	}
	if reRegistered.FriendlyName == nil || *reRegistered.FriendlyName != "Alice Box" ||
		reRegistered.DefaultCWD == nil || *reRegistered.DefaultCWD != "/work" {
		t.Fatal("re-register overwrote user-owned fields")
	}
	if reRegistered.Hostname == nil || *reRegistered.Hostname != "host-2" ||
		reRegistered.IdentitySource != "fallback" ||
		reRegistered.Platform == nil || *reRegistered.Platform != "linux" ||
		reRegistered.Architecture == nil || *reRegistered.Architecture != "x64" {
		t.Fatalf("re-register did not refresh machine fields correctly: %#v", reRegistered)
	}
	if reRegistered.Metadata["appVersion"] != "1.0.0" || reRegistered.Metadata["cliVersion"] != "2.0.0" {
		t.Fatalf("metadata merge failed: %#v", reRegistered.Metadata)
	}
	if !reRegistered.LastSeenAt.After(firstSeen) {
		t.Fatal("last_seen_at did not advance on re-register")
	}

	// A nil metadata report keeps the stored bag.
	reRegistered, err = alice.RegisterPersonal(ctx, store.RegisterDeviceInput{
		DeviceID:       "dev-alice",
		IdentitySource: "machine-id",
	})
	if err != nil {
		t.Fatalf("re-register without metadata: %v", err)
	}
	if reRegistered.Metadata["cliVersion"] != "2.0.0" {
		t.Fatalf("nil metadata cleared bag: %#v", reRegistered.Metadata)
	}

	bob := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{UserID: "bob"})
	bobList, err := bob.ListPersonal(ctx)
	if err != nil || len(bobList) != 0 {
		t.Fatalf("bob personal list = %v, %v", bobList, err)
	}
	if _, err := bob.GetPersonal(ctx, "dev-alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetPersonal err = %v, want ErrNotFound", err)
	}
	if err := bob.DeletePersonal(ctx, "dev-alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob DeletePersonal err = %v, want ErrNotFound", err)
	}
	if _, err := bob.UpdatePersonal(ctx, "dev-alice", store.DeviceUpdate{
		FriendlyName: store.SetOptional(strPtr("stolen")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob UpdatePersonal err = %v, want ErrNotFound", err)
	}
	// The same device_id is an independent personal row for another user.
	if _, err := bob.RegisterPersonal(ctx, store.RegisterDeviceInput{
		DeviceID: "dev-alice", IdentitySource: "machine-id",
	}); err != nil {
		t.Fatalf("bob RegisterPersonal: %v", err)
	}
	aliceList, err := alice.ListPersonal(ctx)
	if err != nil || len(aliceList) != 1 || aliceList[0].UserID != "alice" {
		t.Fatalf("alice list after bob register = %v, %v", aliceList, err)
	}

	if err := alice.DeletePersonal(ctx, "dev-alice"); err != nil {
		t.Fatalf("DeletePersonal: %v", err)
	}
	if err := alice.DeletePersonal(ctx, "dev-alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second DeletePersonal err = %v, want ErrNotFound", err)
	}
	if got := countRows(t, `SELECT count(*) FROM devices WHERE user_id = 'bob'`); got != 1 {
		t.Fatalf("bob device count = %d, want 1", got)
	}
}

func TestDeviceStoreManagedCloudConflict(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, wsOne)
	insertManagedDevice(t, "alice", "managed-personal", nil)
	insertManagedDevice(t, "alice", "managed-workspace", strPtr(wsOne))

	ctx := context.Background()
	personal := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{UserID: "alice"})
	if _, err := personal.RegisterPersonal(ctx, store.RegisterDeviceInput{
		DeviceID: "managed-personal", IdentitySource: "machine-id", Hostname: strPtr("hijack"),
	}); !errors.Is(err, store.ErrManagedDeviceConflict) {
		t.Fatalf("personal managed conflict err = %v, want ErrManagedDeviceConflict", err)
	}
	workspace := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})
	if _, err := workspace.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "managed-workspace", IdentitySource: "machine-id", Hostname: strPtr("hijack"),
	}); !errors.Is(err, store.ErrManagedDeviceConflict) {
		t.Fatalf("workspace managed conflict err = %v, want ErrManagedDeviceConflict", err)
	}
	if got := countRows(t, `SELECT count(*) FROM devices WHERE hostname = 'hijack'`); got != 0 {
		t.Fatalf("managed row was modified: %d rows with hijack hostname", got)
	}
}

func TestDeviceStoreWorkspaceUpsertVisibilityAndIsolation(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)

	ctx := context.Background()
	alice := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})
	bob := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne),
	})
	carol := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "carol", WorkspaceID: strPtr(wsOne),
	})

	created, err := alice.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID:       "shared-box",
		IdentitySource: "machine-id",
		Metadata:       map[string]string{"source": "alice"},
	})
	if err != nil {
		t.Fatalf("alice RegisterWorkspace: %v", err)
	}
	if created.WorkspaceID == nil || *created.WorkspaceID != wsOne ||
		created.Visibility != "private" || created.UserID != "alice" {
		t.Fatalf("workspace create = %#v", created)
	}

	// Explicit public publishes the row; re-enrollment preserves the enroller.
	published, err := alice.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "shared-box", IdentitySource: "machine-id",
		Hostname: strPtr("shared-host"), Visibility: strPtr("public"),
	})
	if err != nil {
		t.Fatalf("alice publish: %v", err)
	}
	if published.Visibility != "public" || published.UserID != "alice" ||
		published.Hostname == nil || *published.Hostname != "shared-host" {
		t.Fatalf("publish result = %#v", published)
	}
	// Bob re-enrolling without explicit public keeps it public but must not
	// take ownership; an explicit private does not demote.
	reenrolled, err := bob.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "shared-box", IdentitySource: "fallback", Visibility: strPtr("private"),
	})
	if err != nil {
		t.Fatalf("bob re-enroll: %v", err)
	}
	if reenrolled.UserID != "alice" || reenrolled.Visibility != "public" ||
		reenrolled.IdentitySource != "fallback" ||
		reenrolled.Metadata["source"] != "alice" {
		t.Fatalf("re-enroll mutated ownership/visibility: %#v", reenrolled)
	}

	bobPrivate, err := bob.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "bob-private", IdentitySource: "machine-id", Visibility: strPtr("private"),
	})
	if err != nil {
		t.Fatalf("bob private register: %v", err)
	}
	if bobPrivate.Visibility != "private" || bobPrivate.UserID != "bob" {
		t.Fatalf("bob private = %#v", bobPrivate)
	}

	// Cross-user private collision fails closed.
	if _, err := alice.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "bob-private", IdentitySource: "machine-id",
	}); !errors.Is(err, store.ErrPrivateDeviceConflict) {
		t.Fatalf("alice collision err = %v, want ErrPrivateDeviceConflict", err)
	}

	aliceItems, err := alice.ListWorkspace(ctx)
	if err != nil {
		t.Fatalf("alice ListWorkspace: %v", err)
	}
	if len(aliceItems) != 1 || aliceItems[0].DeviceID != "shared-box" {
		t.Fatalf("alice sees %d devices, want only shared-box", len(aliceItems))
	}
	if _, err := alice.GetWorkspace(ctx, "bob-private"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("alice GetWorkspace(bob-private) err = %v, want ErrNotFound", err)
	}
	bobItems, err := bob.ListWorkspace(ctx)
	if err != nil || len(bobItems) != 2 {
		t.Fatalf("bob ListWorkspace = %d, %v; want 2", len(bobItems), err)
	}
	carolItems, err := carol.ListWorkspace(ctx)
	if err != nil || len(carolItems) != 1 || carolItems[0].DeviceID != "shared-box" {
		t.Fatalf("carol ListWorkspace = %v, %v", carolItems, err)
	}

	// Visibility flip makes the private row visible to teammates.
	flipped, err := bob.SetWorkspaceVisibility(ctx, "bob-private", "public")
	if err != nil || flipped.Visibility != "public" {
		t.Fatalf("SetWorkspaceVisibility = %#v, %v", flipped, err)
	}
	if _, err := alice.GetWorkspace(ctx, "bob-private"); err != nil {
		t.Fatalf("alice GetWorkspace after publish: %v", err)
	}

	updated, err := bob.UpdateWorkspace(ctx, "bob-private", store.DeviceUpdate{
		FriendlyName: store.SetOptional(strPtr("Bob's box")),
	})
	if err != nil || updated.FriendlyName == nil || *updated.FriendlyName != "Bob's box" {
		t.Fatalf("UpdateWorkspace = %#v, %v", updated, err)
	}

	// Workspace isolation: another workspace sees neither row and cannot read
	// or delete them.
	other := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo),
	})
	if items, err := other.ListWorkspace(ctx); err != nil || len(items) != 0 {
		t.Fatalf("other workspace list = %v, %v", items, err)
	}
	if _, err := other.GetWorkspace(ctx, "shared-box"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other GetWorkspace err = %v", err)
	}
	if err := other.DeleteWorkspace(ctx, "shared-box"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other DeleteWorkspace err = %v", err)
	}
	// Same device_id may exist independently in another workspace.
	otherRow, err := other.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "shared-box", IdentitySource: "machine-id",
	})
	if err != nil || otherRow.WorkspaceID == nil || *otherRow.WorkspaceID != wsTwo {
		t.Fatalf("other workspace register = %#v, %v", otherRow, err)
	}

	if err := bob.DeleteWorkspace(ctx, "bob-private"); err != nil {
		t.Fatalf("DeleteWorkspace: %v", err)
	}
	if err := bob.DeleteWorkspace(ctx, "bob-private"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second DeleteWorkspace err = %v", err)
	}
}

func TestDeviceStoreScopeMismatchAndNilDB(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, wsOne)

	personal := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{UserID: "alice"})
	ctx := context.Background()
	if _, err := personal.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "d", IdentitySource: "machine-id",
	}); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("RegisterWorkspace without workspace err = %v", err)
	}
	if _, err := personal.ListWorkspace(ctx); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("ListWorkspace without workspace err = %v", err)
	}
	if _, err := personal.GetWorkspace(ctx, "d"); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("GetWorkspace without workspace err = %v", err)
	}
	nilStore := store.NewDeviceStore(nil, store.DeviceStoreOptions{UserID: "alice"})
	if _, err := nilStore.ListPersonal(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestDeviceStorePersonalAndWorkspaceRowsCoexist(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, wsOne)

	ctx := context.Background()
	personal := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{UserID: "alice"})
	workspace := store.NewDeviceStore(pgtest.DB, store.DeviceStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})
	if _, err := personal.RegisterPersonal(ctx, store.RegisterDeviceInput{
		DeviceID: "same-id", IdentitySource: "machine-id", Hostname: strPtr("personal"),
	}); err != nil {
		t.Fatalf("personal register: %v", err)
	}
	if _, err := workspace.RegisterWorkspace(ctx, store.RegisterDeviceInput{
		DeviceID: "same-id", IdentitySource: "machine-id", Hostname: strPtr("workspace"),
	}); err != nil {
		t.Fatalf("workspace register: %v", err)
	}
	personalRec, err := personal.GetPersonal(ctx, "same-id")
	if err != nil || personalRec.WorkspaceID != nil || *personalRec.Hostname != "personal" {
		t.Fatalf("personal row = %#v, %v", personalRec, err)
	}
	workspaceRec, err := workspace.GetWorkspace(ctx, "same-id")
	if err != nil || workspaceRec.WorkspaceID == nil || *workspaceRec.Hostname != "workspace" {
		t.Fatalf("workspace row = %#v, %v", workspaceRec, err)
	}
	personalList, _ := personal.ListPersonal(ctx)
	if len(personalList) != 1 || personalList[0].WorkspaceID != nil {
		t.Fatalf("personal list leaked workspace row: %#v", personalList)
	}
	workspaceList, _ := workspace.ListWorkspace(ctx)
	if len(workspaceList) != 1 || workspaceList[0].WorkspaceID == nil {
		t.Fatalf("workspace list leaked personal row: %#v", workspaceList)
	}
}
