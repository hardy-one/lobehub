package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func assertJSONEqual(t *testing.T, got, want any) {
	t.Helper()
	gotBytes, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal got value: %v", err)
	}
	wantBytes, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal want value: %v", err)
	}
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("json value = %s, want %s", gotBytes, wantBytes)
	}
}

func TestWorkspaceUserSettingsStoreReadUpsertDefaultsAndScope(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID       = "set-owner"
		memberID      = "set-member"
		otherMemberID = "set-other-member"
		otherOwnerID  = "set-other-owner"
		outsiderID    = "set-outsider"
	)
	for _, id := range []string{ownerID, memberID, otherMemberID, otherOwnerID, outsiderID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	seedWorkspace(t, "ws-set-a", ownerID, "Settings A", "settings-a", t0)
	seedWorkspace(t, "ws-set-b", otherOwnerID, "Settings B", "settings-b", t0)
	seedMember(t, "ws-set-a", memberID, "member", t0)
	seedMember(t, "ws-set-a", otherMemberID, "member", t0)
	seedMember(t, "ws-set-b", memberID, "member", t1)

	now := t0
	clock := func() time.Time { return now }
	settingsStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID,
		Clock:  clock,
	})

	missing, err := settingsStore.Get(context.Background(), "ws-set-a")
	if err != nil || missing != nil {
		t.Fatalf("get missing settings = %+v err=%v", missing, err)
	}
	emptyPref, err := settingsStore.GetPreference(context.Background(), "ws-set-a")
	if err != nil || emptyPref == nil || len(emptyPref) != 0 {
		t.Fatalf("missing preference = %#v err=%v, want empty non-nil map", emptyPref, err)
	}

	preference := map[string]any{
		"theme":  "dark",
		"nested": map[string]any{"enabled": true},
		"tags":   []any{"a", "b"},
	}
	created, err := settingsStore.Upsert(context.Background(), "ws-set-a", preference)
	if err != nil {
		t.Fatalf("upsert settings: %v", err)
	}
	if created.ID == "" || created.WorkspaceID != "ws-set-a" || created.UserID != memberID {
		t.Fatalf("created settings identity = %+v", created)
	}
	if !created.CreatedAt.Equal(t0) || !created.UpdatedAt.Equal(t0) {
		t.Fatalf("created settings timestamps = %v/%v, want %v", created.CreatedAt, created.UpdatedAt, t0)
	}
	assertJSONEqual(t, created.Preference, preference)

	fetched, err := settingsStore.Get(context.Background(), "ws-set-a")
	if err != nil || !reflect.DeepEqual(fetched, created) {
		t.Fatalf("get settings = %+v err=%v, want %+v", fetched, err, created)
	}
	gotPref, err := settingsStore.GetPreference(context.Background(), "ws-set-a")
	if err != nil {
		t.Fatalf("get preference: %v", err)
	}
	assertJSONEqual(t, gotPref, preference)

	// A second upsert replaces the whole bag and preserves created_at.
	now = t1
	replaced, err := settingsStore.Upsert(context.Background(), "ws-set-a", map[string]any{"theme": "light"})
	if err != nil {
		t.Fatalf("replace settings: %v", err)
	}
	assertJSONEqual(t, replaced.Preference, map[string]any{"theme": "light"})
	if !replaced.CreatedAt.Equal(t0) || !replaced.UpdatedAt.Equal(t1) {
		t.Fatalf("replaced timestamps = %v/%v, want %v/%v",
			replaced.CreatedAt, replaced.UpdatedAt, t0, t1)
	}

	// The schema default '{}' on a raw insert decodes to a non-nil empty map.
	deleted, err := settingsStore.Delete(context.Background(), "ws-set-a")
	if err != nil || !deleted {
		t.Fatalf("delete settings = %v err=%v, want true", deleted, err)
	}
	if again, err := settingsStore.Delete(context.Background(), "ws-set-a"); err != nil || again {
		t.Fatalf("delete settings again = %v err=%v, want false", again, err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_user_settings (workspace_id, user_id)
		VALUES ('ws-set-a', $1)`, memberID); err != nil {
		t.Fatalf("insert default settings row: %v", err)
	}
	defaulted, err := settingsStore.Get(context.Background(), "ws-set-a")
	if err != nil || defaulted == nil || defaulted.Preference == nil || len(defaulted.Preference) != 0 {
		t.Fatalf("default settings row = %+v err=%v", defaulted, err)
	}

	// JSON null, arrays, and scalars decode to a nil map; GetPreference falls
	// back to an empty object.
	for _, literal := range []string{"'null'::jsonb", "'[1,2]'::jsonb", "'\"scalar\"'::jsonb"} {
		if _, err := testDB.ExecContext(context.Background(), `
			UPDATE workspace_user_settings SET preference = `+literal+`
			WHERE workspace_id = 'ws-set-a' AND user_id = $1`, memberID); err != nil {
			t.Fatalf("set preference %s: %v", literal, err)
		}
		record, err := settingsStore.Get(context.Background(), "ws-set-a")
		if err != nil || record == nil || record.Preference != nil {
			t.Fatalf("non-object preference %s = %+v err=%v", literal, record, err)
		}
		fallback, err := settingsStore.GetPreference(context.Background(), "ws-set-a")
		if err != nil || fallback == nil || len(fallback) != 0 {
			t.Fatalf("non-object preference fallback %s = %#v err=%v", literal, fallback, err)
		}
	}
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspace_user_settings SET preference = '{}'::jsonb
		WHERE workspace_id = 'ws-set-a' AND user_id = $1`, memberID); err != nil {
		t.Fatalf("set empty object preference: %v", err)
	}
	emptyObject, err := settingsStore.Get(context.Background(), "ws-set-a")
	if err != nil || emptyObject == nil || emptyObject.Preference == nil || len(emptyObject.Preference) != 0 {
		t.Fatalf("empty object preference = %+v err=%v", emptyObject, err)
	}

	// Rows are isolated by both workspace and user.
	otherMemberStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: otherMemberID, Clock: clock,
	})
	if otherRecord, err := otherMemberStore.Get(context.Background(), "ws-set-a"); err != nil || otherRecord != nil {
		t.Fatalf("other member settings = %+v err=%v, want nil", otherRecord, err)
	}
	otherWorkspaceStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID, Clock: clock,
	})
	if otherRecord, err := otherWorkspaceStore.Get(context.Background(), "ws-set-b"); err != nil || otherRecord != nil {
		t.Fatalf("member other workspace settings = %+v err=%v, want nil", otherRecord, err)
	}
	if _, err := otherWorkspaceStore.Upsert(context.Background(), "ws-set-b",
		map[string]any{"theme": "other"}); err != nil {
		t.Fatalf("upsert member other workspace settings: %v", err)
	}
	if _, err := otherMemberStore.Upsert(context.Background(), "ws-set-a",
		map[string]any{"theme": "other-member"}); err != nil {
		t.Fatalf("upsert other member settings: %v", err)
	}
	original, err := settingsStore.Get(context.Background(), "ws-set-a")
	if err != nil || original == nil {
		t.Fatalf("re-read member settings = %+v err=%v", original, err)
	}
	assertJSONEqual(t, original.Preference, map[string]any{})
	if got := countRows(t, "workspace_user_settings", "workspace_id = $1", "ws-set-a"); got != 2 {
		t.Fatalf("workspace settings rows = %d, want 2", got)
	}

	// Deleting one row leaves sibling user/workspace rows intact.
	if deleted, err := settingsStore.Delete(context.Background(), "ws-set-a"); err != nil || !deleted {
		t.Fatalf("delete member settings = %v err=%v", deleted, err)
	}
	if got := countRows(t, "workspace_user_settings",
		"workspace_id = 'ws-set-a' AND user_id = $1", otherMemberID); got != 1 {
		t.Fatalf("other member settings after delete = %d, want 1", got)
	}
	if got := countRows(t, "workspace_user_settings",
		"workspace_id = 'ws-set-b' AND user_id = $1", memberID); got != 1 {
		t.Fatalf("other workspace settings after delete = %d, want 1", got)
	}

	// Non-members are rejected for every operation.
	outsiderStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: outsiderID, Clock: clock,
	})
	if _, err := outsiderStore.Get(context.Background(), "ws-set-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider get error = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderStore.GetPreference(context.Background(), "ws-set-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider get preference error = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderStore.Upsert(context.Background(), "ws-set-a", map[string]any{}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider upsert error = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderStore.UpdatePreference(context.Background(), "ws-set-a", map[string]any{}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider update preference error = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderStore.Delete(context.Background(), "ws-set-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider delete error = %v, want ErrPermissionDenied", err)
	}

	// GetJoinedAt reads the caller's active membership and maps removals/non-members to nil.
	joinedAt, err := settingsStore.GetJoinedAt(context.Background(), "ws-set-a")
	if err != nil || joinedAt == nil || !joinedAt.Equal(t0) {
		t.Fatalf("member joined at = %v err=%v, want %v", joinedAt, err, t0)
	}
	joinedOther, err := settingsStore.GetJoinedAt(context.Background(), "ws-set-b")
	if err != nil || joinedOther == nil || !joinedOther.Equal(t1) {
		t.Fatalf("member joined at other workspace = %v err=%v, want %v", joinedOther, err, t1)
	}
	if outsiderJoined, err := outsiderStore.GetJoinedAt(context.Background(), "ws-set-a"); err != nil || outsiderJoined != nil {
		t.Fatalf("outsider joined at = %v err=%v, want nil", outsiderJoined, err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspace_members SET deleted_at = $1
		WHERE workspace_id = 'ws-set-a' AND user_id = $2`, t1, otherMemberID); err != nil {
		t.Fatalf("soft-delete other member: %v", err)
	}
	if removedJoined, err := otherMemberStore.GetJoinedAt(context.Background(), "ws-set-a"); err != nil || removedJoined != nil {
		t.Fatalf("removed member joined at = %v err=%v, want nil", removedJoined, err)
	}

	// Deleting the workspace cascades its settings rows only.
	if _, err := testDB.ExecContext(context.Background(),
		`DELETE FROM workspaces WHERE id = 'ws-set-a'`); err != nil {
		t.Fatalf("delete workspace: %v", err)
	}
	if got := countRows(t, "workspace_user_settings", "workspace_id = $1", "ws-set-a"); got != 0 {
		t.Fatalf("settings rows after workspace delete = %d, want 0", got)
	}
	if got := countRows(t, "workspace_user_settings", "workspace_id = $1", "ws-set-b"); got != 1 {
		t.Fatalf("other workspace settings after delete = %d, want 1", got)
	}

	// Workspace pinning rejects other workspaces.
	pinned := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID:      memberID,
		WorkspaceID: stringPointer("ws-set-b"),
		Clock:       clock,
	})
	if _, err := pinned.Get(context.Background(), "ws-set-a"); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned get error = %v, want ErrScopeMismatch", err)
	}
	if _, err := pinned.Upsert(context.Background(), "ws-set-a", map[string]any{}); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned upsert error = %v, want ErrScopeMismatch", err)
	}
	if _, err := pinned.UpdatePreference(context.Background(), "ws-set-a", map[string]any{}); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned update preference error = %v, want ErrScopeMismatch", err)
	}
	if _, err := pinned.Delete(context.Background(), "ws-set-a"); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned delete error = %v, want ErrScopeMismatch", err)
	}
	if _, err := pinned.GetJoinedAt(context.Background(), "ws-set-a"); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned joined at error = %v, want ErrScopeMismatch", err)
	}
	if record, err := pinned.Get(context.Background(), ""); err != nil || record == nil {
		t.Fatalf("pinned default workspace get = %+v err=%v, want record", record, err)
	}
}

func TestWorkspaceUserSettingsStoreUpdatePreferenceMerge(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID  = "set-merge-owner"
		memberID = "set-merge-member"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, memberID)
	t0 := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-set-merge", ownerID, "Merge", "merge", t0)
	seedMember(t, "ws-set-merge", memberID, "member", t0)

	now := t0
	clock := func() time.Time { return now }
	settingsStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID, Clock: clock,
	})

	// A nil patch still lazily creates the row, matching mutatePreference.
	empty, err := settingsStore.UpdatePreference(context.Background(), "ws-set-merge", nil)
	if err != nil || empty == nil || empty.Preference == nil || len(empty.Preference) != 0 {
		t.Fatalf("lazy insert with nil patch = %+v err=%v", empty, err)
	}

	now = t0.Add(time.Hour)
	first, err := settingsStore.UpdatePreference(context.Background(), "ws-set-merge", map[string]any{
		"theme": "dark",
		"agentDeviceOverrides": map[string]any{
			"agentX": map[string]any{"executionTarget": "device"},
		},
		"agentModelOverrides": map[string]any{
			"agentX": map[string]any{"model": "m1"},
		},
		"agentModeOverrides":              map[string]any{"agentX": true},
		"sidebarAgentVisibilityOverrides": map[string]any{"agentX": true},
		"sidebarGroupAssignments":         map[string]any{"groupA": "folder-1"},
		"sidebarPinnedOverrides":          map[string]any{"agentX": true},
		"notification": map[string]any{
			"content": map[string]any{"snippet": false},
			"email": map[string]any{
				"enabled": false,
				"items": map[string]any{
					"digest": map[string]any{"daily": true},
				},
			},
			"im": map[string]any{
				"enabled": true,
				"platforms": map[string]any{
					"slack": map[string]any{
						"enabled": true,
						"items": map[string]any{
							"mention": map[string]any{"direct": true},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("first update preference: %v", err)
	}
	if !first.UpdatedAt.Equal(now) || !first.CreatedAt.Equal(t0) {
		t.Fatalf("first update timestamps = %v/%v", first.CreatedAt, first.UpdatedAt)
	}

	now = t0.Add(2 * time.Hour)
	second, err := settingsStore.UpdatePreference(context.Background(), "ws-set-merge", map[string]any{
		"agentDeviceOverrides": map[string]any{
			"agentY": map[string]any{"executionTarget": "sandbox"},
		},
		"agentModelOverrides": map[string]any{
			"agentY": map[string]any{"model": "m2"},
		},
		"agentModeOverrides":              map[string]any{"agentY": false},
		"sidebarAgentVisibilityOverrides": map[string]any{"agentY": false},
		"sidebarGroupAssignments":         map[string]any{"groupB": "folder-2"},
		"sidebarPinnedOverrides":          map[string]any{"agentY": false},
		"notification": map[string]any{
			"content": map[string]any{"preview": true},
			"email": map[string]any{
				"items": map[string]any{
					"digest": map[string]any{"weekly": true},
				},
			},
			"im": map[string]any{
				"platforms": map[string]any{
					"slack": map[string]any{
						"items": map[string]any{
							"mention": map[string]any{"channel": true},
						},
					},
					"discord": map[string]any{"enabled": true},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("second update preference: %v", err)
	}
	assertJSONEqual(t, second.Preference, map[string]any{
		"theme": "dark",
		"agentDeviceOverrides": map[string]any{
			"agentX": map[string]any{"executionTarget": "device"},
			"agentY": map[string]any{"executionTarget": "sandbox"},
		},
		"agentModelOverrides": map[string]any{
			"agentX": map[string]any{"model": "m1"},
			"agentY": map[string]any{"model": "m2"},
		},
		"agentModeOverrides":              map[string]any{"agentX": true, "agentY": false},
		"sidebarAgentVisibilityOverrides": map[string]any{"agentX": true, "agentY": false},
		"sidebarGroupAssignments":         map[string]any{"groupA": "folder-1", "groupB": "folder-2"},
		"sidebarPinnedOverrides":          map[string]any{"agentX": true, "agentY": false},
		"notification": map[string]any{
			"content": map[string]any{"snippet": false, "preview": true},
			"email": map[string]any{
				"enabled": false,
				"items": map[string]any{
					"digest": map[string]any{"daily": true, "weekly": true},
				},
			},
			"im": map[string]any{
				"enabled": true,
				"platforms": map[string]any{
					"slack": map[string]any{
						"enabled": true,
						"items": map[string]any{
							"mention": map[string]any{"direct": true, "channel": true},
						},
					},
					"discord": map[string]any{"enabled": true},
				},
			},
		},
	})

	// Top-level keys replace rather than merge; an explicit JSON null is kept.
	now = t0.Add(3 * time.Hour)
	replaced, err := settingsStore.UpdatePreference(context.Background(), "ws-set-merge", map[string]any{
		"theme":  "light",
		"notice": nil,
	})
	if err != nil {
		t.Fatalf("replace top-level key: %v", err)
	}
	if replaced.Preference["theme"] != "light" {
		t.Fatalf("theme = %v, want light", replaced.Preference["theme"])
	}
	if value, ok := replaced.Preference["notice"]; !ok || value != nil {
		t.Fatalf("explicit null key = %v (present=%v), want present nil", value, ok)
	}
	assertJSONEqual(t, replaced.Preference["agentDeviceOverrides"], map[string]any{
		"agentX": map[string]any{"executionTarget": "device"},
		"agentY": map[string]any{"executionTarget": "sandbox"},
	})

	// Empty patches bump updated_at and preserve the stored bag.
	now = t0.Add(4 * time.Hour)
	touched, err := settingsStore.UpdatePreference(context.Background(), "ws-set-merge", map[string]any{})
	if err != nil || touched == nil || !touched.UpdatedAt.Equal(now) {
		t.Fatalf("empty patch = %+v err=%v", touched, err)
	}
	assertJSONEqual(t, touched.Preference, replaced.Preference)

	// Two per-request stores do not clobber each other's merged keys.
	tabOne := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID, Clock: clock,
	})
	tabTwo := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID, Clock: clock,
	})
	if _, err := tabOne.UpdatePreference(context.Background(), "ws-set-merge",
		map[string]any{"tabOne": true}); err != nil {
		t.Fatalf("tab one update: %v", err)
	}
	if _, err := tabTwo.UpdatePreference(context.Background(), "ws-set-merge",
		map[string]any{"tabTwo": true}); err != nil {
		t.Fatalf("tab two update: %v", err)
	}

	// Concurrent read-merge-write under the row lock keeps every key.
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			workerStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
				UserID: memberID, Clock: clock,
			})
			_, updateErr := workerStore.UpdatePreference(context.Background(), "ws-set-merge",
				map[string]any{"worker" + string(rune('0'+index)): float64(index)})
			if updateErr != nil {
				errs <- updateErr
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent update preference: %v", err)
	}
	final, err := settingsStore.GetPreference(context.Background(), "ws-set-merge")
	if err != nil {
		t.Fatalf("final preference: %v", err)
	}
	if final["tabOne"] != true || final["tabTwo"] != true {
		t.Fatalf("tab keys lost after concurrent writes: %#v", final)
	}
	for i := 0; i < workers; i++ {
		key := "worker" + string(rune('0'+i))
		if final[key] != float64(i) {
			t.Fatalf("worker key %q = %v, want %d", key, final[key], i)
		}
	}

	// Serialized merged outcome is persisted.
	reloaded, err := settingsStore.Get(context.Background(), "ws-set-merge")
	if err != nil || reloaded == nil {
		t.Fatalf("reload merged preference = %+v err=%v", reloaded, err)
	}
	assertJSONEqual(t, reloaded.Preference, final)
}

func TestWorkspaceUserSettingsStoreNilDBAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	nilStores := []*store.WorkspaceUserSettingsStore{
		nil,
		store.NewWorkspaceUserSettingsStore(nil, store.WorkspaceUserSettingsStoreOptions{UserID: "u"}),
	}
	checkNil := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s error = %v, want ErrNilDB", name, err)
		}
	}
	for _, nilStore := range nilStores {
		_, err := nilStore.Get(ctx, "ws")
		checkNil("get", err)
		_, err = nilStore.GetPreference(ctx, "ws")
		checkNil("get preference", err)
		_, err = nilStore.Upsert(ctx, "ws", map[string]any{})
		checkNil("upsert", err)
		_, err = nilStore.UpdatePreference(ctx, "ws", map[string]any{})
		checkNil("update preference", err)
		_, err = nilStore.Delete(ctx, "ws")
		checkNil("delete", err)
		_, err = nilStore.GetJoinedAt(ctx, "ws")
		checkNil("get joined at", err)
	}

	resetWorkspaceTables(t)
	const (
		ownerID  = "set-c-owner"
		memberID = "set-c-member"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, memberID)
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-set-cancel", ownerID, "Cancel", "cancel", now)
	seedMember(t, "ws-set-cancel", memberID, "member", now)

	liveStore := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID, Clock: fixedClock(now),
	})
	if _, err := liveStore.Upsert(context.Background(), "ws-set-cancel",
		map[string]any{"theme": "dark"}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	checkCanceled := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%s error = %v, want context.Canceled", name, err)
		}
	}
	_, err := liveStore.Get(canceledCtx, "ws-set-cancel")
	checkCanceled("get", err)
	_, err = liveStore.GetPreference(canceledCtx, "ws-set-cancel")
	checkCanceled("get preference", err)
	_, err = liveStore.Upsert(canceledCtx, "ws-set-cancel", map[string]any{})
	checkCanceled("upsert", err)
	_, err = liveStore.UpdatePreference(canceledCtx, "ws-set-cancel", map[string]any{})
	checkCanceled("update preference", err)
	_, err = liveStore.Delete(canceledCtx, "ws-set-cancel")
	checkCanceled("delete", err)
	_, err = liveStore.GetJoinedAt(canceledCtx, "ws-set-cancel")
	checkCanceled("get joined at", err)

	unpinned := store.NewWorkspaceUserSettingsStore(testDB, store.WorkspaceUserSettingsStoreOptions{
		UserID: memberID,
	})
	if _, err := unpinned.Get(context.Background(), ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unscoped empty workspace get error = %v, want ErrInvalidInput", err)
	}
	if _, err := unpinned.Upsert(context.Background(), "", map[string]any{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unscoped empty workspace upsert error = %v, want ErrInvalidInput", err)
	}
}
