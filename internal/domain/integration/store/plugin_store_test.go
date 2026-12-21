package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestPluginStorePersonalLifecycleAndFilters(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{UserID: "alice", Clock: now})
	bob := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{UserID: "bob", Clock: now})

	created, isNew, err := alice.Install(ctx, store.InstallPluginInput{
		Identifier:   "subject",
		Type:         "plugin",
		Manifest:     map[string]any{"meta": map[string]any{"title": "Subject"}},
		Settings:     map[string]any{"enabled": true, "mode": "auto"},
		CustomParams: map[string]any{"foo": "bar"},
		Source:       strPtr("market"),
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !isNew || created.UserID != "alice" || created.Identifier != "subject" ||
		created.Type != "plugin" || created.WorkspaceID != nil ||
		created.Source == nil || *created.Source != "market" ||
		created.Settings["mode"] != "auto" || created.CustomParams["foo"] != "bar" ||
		!created.AccessedAt.Equal(clock) || !created.CreatedAt.Equal(clock) ||
		!created.UpdatedAt.Equal(clock) {
		t.Fatalf("created plugin = %#v, isNew=%v", created, isNew)
	}

	fetched, err := alice.Get(ctx, "subject")
	if err != nil || fetched.Identifier != "subject" {
		t.Fatalf("Get = %#v, %v", fetched, err)
	}
	if _, err := bob.Get(ctx, "subject"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob Get err = %v, want ErrNotFound", err)
	}

	// Reinstall updates the existing row and preserves created/accessed timestamps.
	clock = clock.Add(time.Minute)
	updated, isNew, err := alice.Install(ctx, store.InstallPluginInput{
		Identifier: "subject",
		Type:       "customPlugin",
		Manifest:   map[string]any{"meta": map[string]any{"title": "Subject v2"}},
		Settings:   map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if isNew || updated.Type != "customPlugin" || updated.Source != nil ||
		updated.Settings["enabled"] != false || updated.CustomParams != nil ||
		!updated.CreatedAt.Equal(clock.Add(-time.Minute)) ||
		!updated.AccessedAt.Equal(clock.Add(-time.Minute)) || !updated.UpdatedAt.Equal(clock) {
		t.Fatalf("reinstalled plugin = %#v, isNew=%v", updated, isNew)
	}

	clock = clock.Add(time.Minute)
	if _, _, err := alice.Install(ctx, store.InstallPluginInput{
		Identifier: "other",
		Type:       "customPlugin",
		Manifest:   map[string]any{"title": "Alpha"},
		Settings:   map[string]any{"enabled": true},
		Source:     strPtr("custom"),
	}); err != nil {
		t.Fatalf("Install other: %v", err)
	}
	clock = clock.Add(time.Minute)
	if _, _, err := alice.Install(ctx, store.InstallPluginInput{
		Identifier: "eval",
		Type:       "plugin",
		Source:     strPtr("agent-eval"),
	}); err != nil {
		t.Fatalf("Install eval: %v", err)
	}
	if _, err := alice.Get(ctx, "eval"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("eval Get err = %v, want ErrNotFound", err)
	}
	clock = clock.Add(time.Minute)
	reinstalledEval, isNew, err := alice.Install(ctx, store.InstallPluginInput{
		Identifier: "eval",
		Type:       "plugin",
		Settings:   map[string]any{"enabled": true},
	})
	if err != nil {
		t.Fatalf("Install over eval: %v", err)
	}
	if !isNew || reinstalledEval.Identifier != "eval" || reinstalledEval.Source != nil {
		t.Fatalf("reinstalled eval = %#v, isNew=%v", reinstalledEval, isNew)
	}
	if count := countRows(t,
		`SELECT count(*) FROM user_installed_plugins WHERE user_id = 'alice' AND identifier LIKE 'agent-eval:%'`); count != 1 {
		t.Fatalf("quarantined eval rows = %d, want 1", count)
	}
	if visible, err := alice.Get(ctx, "eval"); err != nil || visible.Settings["enabled"] != true {
		t.Fatalf("visible eval plugin = %#v, %v", visible, err)
	}

	items, total, err := alice.List(ctx, store.PluginQuery{})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("List all = %d/%d, %v", len(items), total, err)
	}
	if items[0].Identifier != "eval" || items[1].Identifier != "other" || items[2].Identifier != "subject" {
		t.Fatalf("List order = %#v", []string{items[0].Identifier, items[1].Identifier, items[2].Identifier})
	}
	byType, total, err := alice.List(ctx, store.PluginQuery{Type: "customPlugin"})
	if err != nil || total != 2 || len(byType) != 2 ||
		byType[0].Identifier != "other" || byType[1].Identifier != "subject" {
		t.Fatalf("List type = %v/%d, %v", byType, total, err)
	}
	if bySource, total, err := alice.List(ctx, store.PluginQuery{Source: "custom"}); err != nil ||
		total != 1 || len(bySource) != 1 || bySource[0].Identifier != "other" {
		t.Fatalf("List source = %v/%d, %v", bySource, total, err)
	}
	if byManifest, total, err := alice.List(ctx, store.PluginQuery{Query: "ALPHA"}); err != nil ||
		total != 1 || len(byManifest) != 1 || byManifest[0].Identifier != "other" {
		t.Fatalf("List query manifest = %v/%d, %v", byManifest, total, err)
	}
	if byIdentifier, total, err := alice.List(ctx, store.PluginQuery{Query: "SUBJ"}); err != nil ||
		total != 1 || len(byIdentifier) != 1 || byIdentifier[0].Identifier != "subject" {
		t.Fatalf("List query identifier = %v/%d, %v", byIdentifier, total, err)
	}
	page, total, err := alice.List(ctx, store.PluginQuery{Limit: 1, Offset: 1})
	if err != nil || total != 3 || len(page) != 1 || page[0].Identifier != "other" {
		t.Fatalf("List pagination = %v/%d, %v", page, total, err)
	}
	if _, _, err := alice.List(ctx, store.PluginQuery{Limit: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative limit err = %v", err)
	}
	if _, _, err := alice.List(ctx, store.PluginQuery{Offset: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset err = %v", err)
	}
	if items, total, err := bob.List(ctx, store.PluginQuery{}); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("bob List = %v/%d, %v", items, total, err)
	}

	clock = clock.Add(time.Minute)
	patched, err := alice.Update(ctx, "alice", "subject", store.PluginUpdate{
		Manifest:     store.SetOptional(map[string]any{"title": "Patched"}),
		Settings:     store.SetOptional(map[string]any{"enabled": true}),
		CustomParams: store.ClearOptional[map[string]any](),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if patched.Manifest["title"] != "Patched" || patched.CustomParams != nil ||
		!patched.UpdatedAt.Equal(clock) || !patched.CreatedAt.Equal(clock.Add(-5*time.Minute)) {
		t.Fatalf("patched plugin = %#v", patched)
	}
	if _, err := alice.Update(ctx, "bob", "subject", store.PluginUpdate{
		Manifest: store.SetOptional(map[string]any{"x": 1}),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong owner update err = %v", err)
	}
	if _, err := alice.Update(ctx, "alice", "subject", store.PluginUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update err = %v", err)
	}

	removed, err := bob.Delete(ctx, "subject", strPtr("alice"))
	if err != nil || removed != 0 {
		t.Fatalf("cross-user Delete = %d, %v", removed, err)
	}
	removed, err = alice.Delete(ctx, "subject", strPtr("alice"))
	if err != nil || removed != 1 {
		t.Fatalf("Delete owned = %d, %v", removed, err)
	}
	removed, err = alice.Delete(ctx, "subject", nil)
	if err != nil || removed != 0 {
		t.Fatalf("second Delete = %d, %v", removed, err)
	}
	removed, err = alice.Delete(ctx, "eval", nil)
	if err != nil || removed != 1 {
		t.Fatalf("Delete all for identifier = %d, %v", removed, err)
	}

	if _, _, err := store.NewPluginStore(nil, store.PluginStoreOptions{UserID: "alice"}).List(
		ctx, store.PluginQuery{},
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := alice.List(canceled, store.PluginQuery{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v", err)
	}
}

func TestPluginStoreWorkspaceScopeAndOwnership(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	aliceWS := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	carolWS := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{
		UserID: "carol", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	otherWS := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: now,
	})

	alicePlugin, isNew, err := aliceWS.Install(ctx, store.InstallPluginInput{
		Identifier: "shared",
		Type:       "plugin",
		Settings:   map[string]any{"mode": "alice"},
	})
	if err != nil || !isNew || alicePlugin.WorkspaceID == nil || *alicePlugin.WorkspaceID != wsOne {
		t.Fatalf("aliceWS install = %#v/%v, %v", alicePlugin, isNew, err)
	}
	clock = clock.Add(time.Minute)
	bobPlugin, isNew, err := bobWS.Install(ctx, store.InstallPluginInput{
		Identifier: "shared",
		Type:       "customPlugin",
		Settings:   map[string]any{"mode": "bob"},
	})
	if err != nil || !isNew || bobPlugin.UserID != "bob" {
		t.Fatalf("bobWS install = %#v/%v, %v", bobPlugin, isNew, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM user_installed_plugins WHERE workspace_id = $1 AND identifier = 'shared'`,
		wsOne); count != 2 {
		t.Fatalf("workspace rows = %d, want 2", count)
	}

	// Each member prefers their own row; a third member sees the workspace rows.
	gotAlice, err := aliceWS.Get(ctx, "shared")
	if err != nil || gotAlice.UserID != "alice" {
		t.Fatalf("aliceWS Get = %#v, %v", gotAlice, err)
	}
	gotBob, err := bobWS.Get(ctx, "shared")
	if err != nil || gotBob.UserID != "bob" {
		t.Fatalf("bobWS Get = %#v, %v", gotBob, err)
	}
	gotCarol, err := carolWS.Get(ctx, "shared")
	if err != nil || gotCarol.UserID != "alice" {
		t.Fatalf("carolWS Get = %#v, %v", gotCarol, err)
	}
	items, total, err := carolWS.List(ctx, store.PluginQuery{})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("carolWS List = %d/%d, %v", len(items), total, err)
	}
	if items, total, err := otherWS.List(ctx, store.PluginQuery{}); err != nil ||
		total != 0 || len(items) != 0 {
		t.Fatalf("otherWS List = %v/%d, %v", items, total, err)
	}

	// Workspace owner can patch another member's row when the owner is named,
	// and delete one row or every workspace row for an identifier.
	patched, err := aliceWS.Update(ctx, "bob", "shared", store.PluginUpdate{
		Settings: store.SetOptional(map[string]any{"mode": "patched"}),
	})
	if err != nil || patched.UserID != "bob" || patched.Settings["mode"] != "patched" {
		t.Fatalf("aliceWS patch bob = %#v, %v", patched, err)
	}
	removed, err := aliceWS.Delete(ctx, "shared", strPtr("alice"))
	if err != nil || removed != 1 {
		t.Fatalf("Delete own workspace row = %d, %v", removed, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM user_installed_plugins WHERE workspace_id = $1 AND identifier = 'shared'`,
		wsOne); count != 1 {
		t.Fatalf("remaining workspace rows = %d, want 1", count)
	}
	removed, err = aliceWS.Delete(ctx, "shared", nil)
	if err != nil || removed != 1 {
		t.Fatalf("Delete all workspace rows = %d, %v", removed, err)
	}
	removed, err = otherWS.Delete(ctx, "shared", nil)
	if err != nil || removed != 0 {
		t.Fatalf("cross-workspace Delete = %d, %v", removed, err)
	}

	// The same identifier may exist independently in personal and workspace scope.
	clock = clock.Add(time.Minute)
	if _, _, err := bobWS.Install(ctx, store.InstallPluginInput{
		Identifier: "personal-conflict",
		Type:       "plugin",
	}); err != nil {
		t.Fatalf("Install before personal move: %v", err)
	}
	personalBob := store.NewPluginStore(pgtest.DB, store.PluginStoreOptions{UserID: "bob", Clock: now})
	moved, _, err := personalBob.Install(ctx, store.InstallPluginInput{
		Identifier: "personal-conflict",
		Type:       "plugin",
	})
	if err != nil || moved.WorkspaceID != nil {
		t.Fatalf("personal upsert over workspace row = %#v, %v", moved, err)
	}
	if strings.TrimSpace(moved.UserID) != "bob" {
		t.Fatalf("moved user = %q", moved.UserID)
	}
}
