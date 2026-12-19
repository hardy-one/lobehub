package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireKnowledgeBase(
	t *testing.T,
	s *store.KnowledgeBaseStore,
	id string,
) *store.KnowledgeBaseRecord {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q) error: %v", id, err)
	}
	if rec == nil {
		t.Fatalf("FindByID(%q) = nil, want knowledge base", id)
	}
	return rec
}

func requireNoKnowledgeBase(t *testing.T, s *store.KnowledgeBaseStore, id string) {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q) error: %v", id, err)
	}
	if rec != nil {
		t.Fatalf("FindByID(%q) = %+v, want nil", id, rec)
	}
}

func knowledgeBaseIDs(records []store.KnowledgeBaseRecord) []string {
	ids := make([]string, len(records))
	for i := range records {
		ids[i] = records[i].ID
	}
	return ids
}

func requireKnowledgeBaseIDs(t *testing.T, got []store.KnowledgeBaseRecord, want []string) {
	t.Helper()
	if !slices.Equal(knowledgeBaseIDs(got), want) {
		t.Fatalf("Query ids = %v, want %v", knowledgeBaseIDs(got), want)
	}
}

func findKnowledgeBaseRecord(
	t *testing.T,
	records []store.KnowledgeBaseRecord,
	id string,
) store.KnowledgeBaseRecord {
	t.Helper()
	for _, rec := range records {
		if rec.ID == id {
			return rec
		}
	}
	t.Fatalf("record %q not found in %v", id, knowledgeBaseIDs(records))
	return store.KnowledgeBaseRecord{}
}

func TestKnowledgeBaseStorePersonalScopeAndRecordMapping(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	updatedAt := createdAt.Add(2 * time.Hour)
	accessedAt := createdAt.Add(time.Hour)
	deletedAt := updatedAt.Add(time.Hour)

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID:          "kb_rich",
		Name:        "Rich KB",
		Description: "desc",
		Avatar:      "avatar",
		Type:        "custom",
		UserID:      "alice",
		ClientID:    "client_1",
		IsPublic:    boolPtr(true),
		Settings:    map[string]any{"model": "gpt", "nested": map[string]any{"k": 1}},
		Visibility:  "private",
		AccessedAt:  &accessedAt,
		CreatedAt:   &createdAt,
		UpdatedAt:   &updatedAt,
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_defaults", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_public_false", UserID: "alice", IsPublic: boolPtr(false),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_deleted_false", UserID: "alice", IsDeleted: boolPtr(false),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_deleted_at_only", UserID: "alice", DeletedAt: &deletedAt,
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_trashed", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_bob_personal", UserID: "bob"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_alice_workspace", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	rich := requireKnowledgeBase(t, alice, "kb_rich")
	if rich.Name != "Rich KB" || rich.Description != "desc" ||
		rich.Avatar != "avatar" || rich.Type != "custom" {
		t.Fatalf("rich record fields = %+v", rich)
	}
	if rich.UserID != "alice" || rich.ClientID != "client_1" || rich.WorkspaceID != "" {
		t.Fatalf("rich ownership fields = %+v", rich)
	}
	if rich.IsPublic == nil || !*rich.IsPublic {
		t.Fatalf("rich IsPublic = %v, want true", rich.IsPublic)
	}
	if rich.Settings["model"] != "gpt" {
		t.Fatalf("rich Settings = %#v", rich.Settings)
	}
	if rich.Visibility != "private" || rich.SoftDeleted || rich.DeletedAt != nil {
		t.Fatalf("rich scope fields = %+v", rich)
	}
	if !rich.CreatedAt.Equal(createdAt) || !rich.UpdatedAt.Equal(updatedAt) ||
		!rich.AccessedAt.Equal(accessedAt) {
		t.Fatalf("rich timestamps = %+v", rich)
	}

	defaults := requireKnowledgeBase(t, alice, "kb_defaults")
	if defaults.Description != "" || defaults.Avatar != "" ||
		defaults.Type != "" || defaults.ClientID != "" {
		t.Fatalf("defaults null strings = %+v", defaults)
	}
	if defaults.IsPublic != nil {
		t.Fatalf("defaults IsPublic = %v, want nil", defaults.IsPublic)
	}
	if defaults.Settings != nil {
		t.Fatalf("defaults Settings = %#v, want nil", defaults.Settings)
	}
	if defaults.Visibility != "public" || defaults.WorkspaceID != "" {
		t.Fatalf("defaults scope fields = %+v", defaults)
	}

	explicitFalse := requireKnowledgeBase(t, alice, "kb_public_false")
	if explicitFalse.IsPublic == nil || *explicitFalse.IsPublic {
		t.Fatalf("kb_public_false IsPublic = %v, want false", explicitFalse.IsPublic)
	}

	requireKnowledgeBase(t, alice, "kb_deleted_false")
	requireKnowledgeBase(t, alice, "kb_deleted_at_only")
	requireNoKnowledgeBase(t, alice, "kb_trashed")
	requireNoKnowledgeBase(t, alice, "kb_bob_personal")
	requireNoKnowledgeBase(t, alice, "kb_alice_workspace")
	requireNoKnowledgeBase(t, alice, "kb_missing")
	requireNoKnowledgeBase(t, alice, "")

	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})
	requireKnowledgeBase(t, bob, "kb_bob_personal")
	requireNoKnowledgeBase(t, bob, "kb_rich")

	// baseline normalizeWorkspaceId: blank workspace falls back to personal.
	blankWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	requireKnowledgeBase(t, blankWorkspace, "kb_rich")
	requireNoKnowledgeBase(t, blankWorkspace, "kb_alice_workspace")

	// non-blank workspace ids are trimmed like normalizeWorkspaceId.
	trimmedWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("  ws_1  "),
	})
	requireKnowledgeBase(t, trimmedWorkspace, "kb_alice_workspace")
	requireNoKnowledgeBase(t, trimmedWorkspace, "kb_rich")

	// Personal mode ignores callerAgentVisibility in both the store and a
	// direct override.
	publicPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	requireKnowledgeBase(t, publicPersonal, "kb_rich")
	rec, err := publicPersonal.FindByID(
		testContext(t), "kb_rich", store.CallerAgentVisibilityPublic,
	)
	if err != nil || rec == nil {
		t.Fatalf("personal public override = (%+v, %v), want record", rec, err)
	}
}

func TestKnowledgeBaseStoreWorkspaceVisibilityMatrix(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	deletedAt := time.Now().UTC().Add(-time.Hour)
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "personal_alice", UserID: "alice", Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_owner", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "owner",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_owner", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "owner",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_live_false", UserID: "bob", WorkspaceID: ptr("ws_1"), IsDeleted: boolPtr(false),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_deleted_at_only", UserID: "bob", WorkspaceID: ptr("ws_1"), DeletedAt: &deletedAt,
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_trashed", UserID: "bob", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_private_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws2_alice_public", UserID: "alice", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	allIDs := []string{
		"personal_alice",
		"ws1_alice_public", "ws1_alice_private", "ws1_alice_owner",
		"ws1_bob_public", "ws1_bob_private", "ws1_bob_owner",
		"ws1_live_false", "ws1_deleted_at_only", "ws1_trashed", "ws1_alice_private_trashed",
		"ws2_carol_public", "ws2_alice_public",
	}

	standardAlice := map[string]bool{
		"ws1_alice_public": true, "ws1_alice_private": true, "ws1_alice_owner": true,
		"ws1_bob_public": true, "ws1_live_false": true, "ws1_deleted_at_only": true,
	}
	standardBob := map[string]bool{
		"ws1_alice_public": true, "ws1_bob_public": true, "ws1_bob_private": true,
		"ws1_bob_owner": true, "ws1_live_false": true, "ws1_deleted_at_only": true,
	}
	publicAgentAlice := map[string]bool{
		"ws1_alice_public": true, "ws1_bob_public": true,
		"ws1_live_false": true, "ws1_deleted_at_only": true,
	}
	carolWS2 := map[string]bool{
		"ws2_carol_public": true, "ws2_alice_public": true,
	}
	aliceWS2 := map[string]bool{
		"ws2_carol_public": true, "ws2_alice_public": true,
	}

	cases := []struct {
		name    string
		opts    store.KnowledgeBaseStoreOptions
		visible map[string]bool
	}{
		{
			name:    "alice workspace standard",
			opts:    store.KnowledgeBaseStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")},
			visible: standardAlice,
		},
		{
			name: "explicit private caller keeps standard filter",
			opts: store.KnowledgeBaseStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPrivate,
			},
			visible: standardAlice,
		},
		{
			name:    "bob workspace standard",
			opts:    store.KnowledgeBaseStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")},
			visible: standardBob,
		},
		{
			name: "public caller agent hides creator-private rows",
			opts: store.KnowledgeBaseStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPublic,
			},
			visible: publicAgentAlice,
		},
		{
			name:    "carol in ws_2",
			opts:    store.KnowledgeBaseStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")},
			visible: carolWS2,
		},
		{
			name:    "alice in ws_2 sees public rows only in ws_2",
			opts:    store.KnowledgeBaseStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_2")},
			visible: aliceWS2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := store.NewKnowledgeBaseStore(testDB, tc.opts)
			for _, id := range allIDs {
				rec, err := s.FindByID(testContext(t), id)
				if err != nil {
					t.Fatalf("FindByID(%q): %v", id, err)
				}
				want := tc.visible[id]
				if (rec != nil) != want {
					t.Errorf("FindByID(%q) found=%v, want %v (rec=%+v)", id, rec != nil, want, rec)
				}
			}
		})
	}

	ctx := testContext(t)
	standardAliceStore := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	if rec, err := standardAliceStore.FindByID(
		ctx, "ws1_alice_private", store.CallerAgentVisibilityPublic,
	); err != nil || rec != nil {
		t.Fatalf("public override = (%+v, %v), want nil", rec, err)
	}

	publicAliceStore := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if rec, err := publicAliceStore.FindByID(
		ctx, "ws1_alice_private", store.CallerAgentVisibilityPrivate,
	); err != nil || rec == nil {
		t.Fatalf("private override = (%+v, %v), want record", rec, err)
	}

	personal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	requireKnowledgeBase(t, personal, "personal_alice")
}

func TestKnowledgeBaseStoreNullVisibilityTreatedAsPublic(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	// The baseline buildScopeWhere treats NULL visibility as public for
	// pre-column rows. db/schema.sql declares visibility NOT NULL, so relax the
	// constraint temporarily in the throwaway test database.
	execSQL(t, `ALTER TABLE knowledge_bases ALTER COLUMN visibility DROP NOT NULL`)
	defer func() {
		execSQL(t, `UPDATE knowledge_bases SET visibility = 'public' WHERE visibility IS NULL`)
		execSQL(t, `ALTER TABLE knowledge_bases ALTER COLUMN visibility SET NOT NULL`)
	}()

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "null_visibility_alice", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "null_visibility_bob", UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	execSQL(t, `UPDATE knowledge_bases SET visibility = NULL WHERE workspace_id = 'ws_1'`)

	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	publicAgent := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})

	ids := []string{"null_visibility_alice", "null_visibility_bob"}
	for _, id := range ids {
		for name, s := range map[string]*store.KnowledgeBaseStore{
			"alice": alice, "bob": bob, "public agent": publicAgent,
		} {
			rec := requireKnowledgeBase(t, s, id)
			if rec.Visibility != "" {
				t.Fatalf("%s NULL visibility mapped to %q, want empty", name, rec.Visibility)
			}
		}
	}

	got, err := alice.Query(testContext(t), store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query NULL visibility: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Query NULL visibility returned %d rows, want 2", len(got))
	}
	filtered, err := alice.Query(testContext(t), store.KnowledgeBaseQueryOptions{Visibility: "public"})
	if err != nil {
		t.Fatalf("Query visibility=public with NULL rows: %v", err)
	}
	if len(filtered) != 0 {
		t.Fatalf("Query visibility=public returned %d NULL-visibility rows, want 0", len(filtered))
	}
}

func TestKnowledgeBaseStoreQuerySemantics(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	at := func(minutes int) *time.Time {
		value := base.Add(time.Duration(minutes) * time.Minute)
		return &value
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_old", UserID: "alice", UpdatedAt: at(1),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_mid", UserID: "alice", Type: "custom", Description: "mid desc",
		Avatar: "mid avatar", IsPublic: boolPtr(true),
		Settings: map[string]any{"k": "v"}, UpdatedAt: at(2),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_private", UserID: "alice", Visibility: "private", UpdatedAt: at(3),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_new", UserID: "alice", UpdatedAt: at(5),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_agent", UserID: "alice", Type: "agent", UpdatedAt: at(6),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_project", UserID: "alice", Type: "project", UpdatedAt: at(7),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_trashed", UserID: "alice", IsDeleted: boolPtr(true), UpdatedAt: at(8),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_bob", UserID: "bob", UpdatedAt: at(9),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_public", UserID: "bob", WorkspaceID: ptr("ws_1"), UpdatedAt: at(10),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_private_alice", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", UpdatedAt: at(11),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws2_public", UserID: "bob", WorkspaceID: ptr("ws_2"), UpdatedAt: at(12),
	})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	got, err := alice.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_new", "kb_private", "kb_mid", "kb_old"})

	mid := findKnowledgeBaseRecord(t, got, "kb_mid")
	if mid.Type != "custom" || mid.Description != "mid desc" ||
		mid.Avatar != "mid avatar" || mid.IsPublic == nil || !*mid.IsPublic ||
		mid.Settings["k"] != "v" {
		t.Fatalf("Query record mapping = %+v", mid)
	}
	if !mid.UpdatedAt.Equal(base.Add(2 * time.Minute)) {
		t.Fatalf("Query UpdatedAt = %s, want %s", mid.UpdatedAt, base.Add(2*time.Minute))
	}

	got, err = alice.Query(ctx, store.KnowledgeBaseQueryOptions{Visibility: "private"})
	if err != nil {
		t.Fatalf("Query visibility=private: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_private"})

	got, err = alice.Query(ctx, store.KnowledgeBaseQueryOptions{Visibility: "public"})
	if err != nil {
		t.Fatalf("Query visibility=public: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_new", "kb_mid", "kb_old"})

	// Dedicated spaces are hidden from Query but remain reachable by id.
	requireKnowledgeBase(t, alice, "kb_agent")
	requireKnowledgeBase(t, alice, "kb_project")

	// Personal mode ignores callerAgentVisibility: both the store default and
	// per-call override keep the private row visible.
	publicAlice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	got, err = publicAlice.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query public store personal: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_new", "kb_private", "kb_mid", "kb_old"})

	got, err = publicAlice.Query(ctx, store.KnowledgeBaseQueryOptions{
		CallerAgentVisibility: store.CallerAgentVisibilityPrivate,
	})
	if err != nil {
		t.Fatalf("Query private override personal: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_new", "kb_private", "kb_mid", "kb_old"})

	wsAlice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	got, err = wsAlice.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query workspace: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_private_alice", "kb_ws1_public"})

	got, err = wsAlice.Query(ctx, store.KnowledgeBaseQueryOptions{Visibility: "private"})
	if err != nil {
		t.Fatalf("Query workspace visibility=private: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_private_alice"})

	got, err = wsAlice.Query(ctx, store.KnowledgeBaseQueryOptions{Visibility: "public"})
	if err != nil {
		t.Fatalf("Query workspace visibility=public: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_public"})

	got, err = wsAlice.Query(ctx, store.KnowledgeBaseQueryOptions{
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if err != nil {
		t.Fatalf("Query workspace public agent: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_public"})

	wsPublic := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	got, err = wsPublic.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query public store workspace: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_public"})

	got, err = wsPublic.Query(ctx, store.KnowledgeBaseQueryOptions{
		CallerAgentVisibility: store.CallerAgentVisibilityPrivate,
	})
	if err != nil {
		t.Fatalf("Query private override workspace: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_private_alice", "kb_ws1_public"})

	// Another workspace member cannot list alice's private library.
	wsBob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	got, err = wsBob.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query bob workspace: %v", err)
	}
	requireKnowledgeBaseIDs(t, got, []string{"kb_ws1_public"})
}

func TestKnowledgeBaseStoreQueryNoImplicitLimit(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	const total = 64
	base := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < total; i++ {
		updated := base.Add(time.Duration(i) * time.Second)
		insertKnowledgeBaseRow(t, knowledgeBaseFixture{
			ID:        fmt.Sprintf("kb_bulk_%02d", i),
			UserID:    "alice",
			UpdatedAt: &updated,
		})
	}

	s := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	got, err := s.Query(testContext(t), store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query bulk: %v", err)
	}
	if len(got) != total {
		t.Fatalf("Query returned %d rows, want %d (baseline has no default limit)", len(got), total)
	}
	if got[0].ID != "kb_bulk_63" || got[total-1].ID != "kb_bulk_00" {
		t.Fatalf("Query order = first %q last %q", got[0].ID, got[total-1].ID)
	}
}

func TestKnowledgeBaseStoreSQLInjectionAndSpecialCharacters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	weirdWorkspace := "ws_' OR '1'='1"
	insertWorkspace(t, weirdWorkspace, "alice")
	insertWorkspace(t, "ws_normal", "bob")

	weirdID := "kb' OR '1'='1"
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID:          weirdID,
		Name:        "'); DROP TABLE knowledge_bases; --",
		Description: "100%_match\nline",
		UserID:      "alice",
		WorkspaceID: ptr(weirdWorkspace),
	})
	specialIDs := []string{
		"kb_percent_%",
		"kb_underscore_",
		"kb unicode üñï 知识库",
		"kb_newline\nvalue",
		"kb_$1",
	}
	for _, id := range specialIDs {
		insertKnowledgeBaseRow(t, knowledgeBaseFixture{
			ID: id, UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
		})
	}
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_bob_private", UserID: "bob", WorkspaceID: ptr("ws_normal"),
		Visibility: "private",
	})

	ctx := testContext(t)
	weird := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})
	rec := requireKnowledgeBase(t, weird, weirdID)
	if rec.Name != "'); DROP TABLE knowledge_bases; --" ||
		rec.Description != "100%_match\nline" ||
		rec.WorkspaceID != weirdWorkspace {
		t.Fatalf("weird record = %+v", rec)
	}
	for _, id := range specialIDs {
		requireKnowledgeBase(t, weird, id)
	}
	requireNoKnowledgeBase(t, weird, "kb_bob_private")
	requireNoKnowledgeBase(t, weird, "' OR '1'='1")

	injectionWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("' OR '1'='1"),
	})
	requireNoKnowledgeBase(t, injectionWorkspace, "kb_bob_private")
	injectedQuery, err := injectionWorkspace.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		t.Fatalf("Query injection workspace: %v", err)
	}
	if len(injectedQuery) != 0 {
		t.Fatalf("Query injection workspace returned %d rows, want 0", len(injectedQuery))
	}

	// A payload in the visibility filter stays a bind parameter and matches no
	// rows instead of widening the predicate.
	injectedVisibility, err := weird.Query(ctx, store.KnowledgeBaseQueryOptions{
		Visibility: "' OR '1'='1",
	})
	if err != nil {
		t.Fatalf("Query injection visibility: %v", err)
	}
	if len(injectedVisibility) != 0 {
		t.Fatalf("Query injection visibility returned %d rows, want 0", len(injectedVisibility))
	}

	normalBob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_normal"),
	})
	requireKnowledgeBase(t, normalBob, "kb_bob_private")
	requireNoKnowledgeBase(t, normalBob, weirdID)

	var kbCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM knowledge_bases`).Scan(&kbCount); err != nil {
		t.Fatalf("count knowledge_bases: %v", err)
	}
	if kbCount != 7 {
		t.Fatalf("knowledge_bases count = %d, want 7", kbCount)
	}
	var linkCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM knowledge_base_files`).Scan(&linkCount); err != nil {
		t.Fatalf("knowledge_base_files readable after injection probes: %v", err)
	}
}

func TestKnowledgeBaseStoreNilDBAndErrors(t *testing.T) {
	ctx := testContext(t)
	nilStores := []*store.KnowledgeBaseStore{
		store.NewKnowledgeBaseStore(nil, store.KnowledgeBaseStoreOptions{UserID: "alice"}),
		nil,
	}

	for i, s := range nilStores {
		if _, err := s.FindByID(ctx, "kb"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store %d FindByID error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.Query(ctx, store.KnowledgeBaseQueryOptions{}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store %d Query error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.CountFileUsage(ctx, "kb"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store %d CountFileUsage error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.HasForeignLinkedRows(ctx, "kb"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store %d HasForeignLinkedRows error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.FindExclusiveFileIDs(ctx, "kb"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store %d FindExclusiveFileIDs error = %v, want ErrNilDB", i, err)
		}
	}
}
