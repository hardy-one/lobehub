package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func newPersonalAgentStore(dbUser string, clock *time.Time) *store.AgentStore {
	return store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID: dbUser,
		Clock:  func() time.Time { return *clock },
	})
}

func newWorkspaceAgentStore(dbUser, workspaceID string, clock *time.Time) *store.AgentStore {
	return store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID:      dbUser,
		WorkspaceID: strPtr(workspaceID),
		Clock:       func() time.Time { return *clock },
	})
}

func TestAgentStorePersonalLifecycleAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newPersonalAgentStore("alice", &clock)
	bob := newPersonalAgentStore("bob", &clock)

	created, err := alice.Create(ctx, store.CreateAgentInput{
		ID:               "agt_alpha",
		Slug:             strPtr("alpha"),
		Title:            strPtr("Alpha"),
		Name:             strPtr("Alpha Name"),
		Description:      strPtr("Alpha description"),
		Tags:             []string{"work", "demo"},
		Avatar:           strPtr("emoji:robot"),
		BackgroundColor:  strPtr("#fff"),
		Plugins:          []any{"tool-a"},
		ChatConfig:       map[string]any{"historyCount": float64(10)},
		FewShots:         []any{map[string]any{"role": "user"}},
		Model:            strPtr("gpt-test"),
		Params:           map[string]any{"temperature": float64(0.5)},
		Provider:         strPtr("openai"),
		SystemRole:       strPtr("You are helpful"),
		TTS:              map[string]any{"voice": "alloy"},
		ClientID:         strPtr("client-1"),
		OpeningMessage:   strPtr("Hi"),
		OpeningQuestions: []string{"What can you do?"},
		Virtual:          false,
		MarketIdentifier: strPtr("market-1"),
		EditorData:       map[string]any{"blocks": []any{}},
		Pinned:           boolPtr(true),
		SessionGroupID:   nil,
		AgencyConfig:     map[string]any{"executionTarget": "auto"},
		Metadata:         map[string]any{"source": "test"},
		Profile:          map[string]any{"traits": []any{"calm"}},
		SocietyID:        strPtr("soc-1"),
	})
	if err != nil {
		t.Fatalf("alice Create: %v", err)
	}
	if created.ID != "agt_alpha" || created.UserID != "alice" || created.WorkspaceID != nil ||
		created.Visibility != "public" || created.Virtual || created.Pinned == nil || !*created.Pinned {
		t.Fatalf("created ownership = %#v", created)
	}
	if created.Slug == nil || *created.Slug != "alpha" || created.Title == nil || *created.Title != "Alpha" ||
		created.Name == nil || *created.Name != "Alpha Name" ||
		created.Description == nil || *created.Description != "Alpha description" {
		t.Fatalf("created scalar fields = %#v", created)
	}
	if len(created.Tags) != 2 || created.Tags[0] != "work" || len(created.OpeningQuestions) != 1 ||
		created.OpeningQuestions[0] != "What can you do?" {
		t.Fatalf("created list fields = tags=%#v questions=%#v", created.Tags, created.OpeningQuestions)
	}
	if created.Params.(map[string]any)["temperature"] != float64(0.5) ||
		created.Metadata.(map[string]any)["source"] != "test" ||
		created.Profile.(map[string]any)["traits"] == nil ||
		created.ChatConfig.(map[string]any)["historyCount"] != float64(10) ||
		created.AgencyConfig.(map[string]any)["executionTarget"] != "auto" {
		t.Fatalf("created json fields = %#v", created)
	}
	if created.DeletedAt != nil || created.IsDeleted != nil ||
		!created.CreatedAt.Equal(clock) || !created.UpdatedAt.Equal(clock) || !created.AccessedAt.Equal(clock) {
		t.Fatalf("created timestamps/deletion = %#v", created)
	}

	// Duplicate slug in the same personal scope conflicts; another user's scope
	// is independent and may claim the same slug.
	if _, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_dup", Slug: strPtr("alpha"),
	}); !errors.Is(err, store.ErrAgentSlugConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate slug err = %v, want ErrAgentSlugConflict", err)
	}
	bobAgent, err := bob.Create(ctx, store.CreateAgentInput{
		ID: "agt_bob", Slug: strPtr("alpha"), Title: strPtr("Bob Alpha"),
	})
	if err != nil {
		t.Fatalf("bob create same slug: %v", err)
	}
	if bobAgent.UserID != "bob" || bobAgent.WorkspaceID != nil {
		t.Fatalf("bob agent = %#v", bobAgent)
	}

	// Cross-user isolation: bob cannot read, update, rename, delete or resolve
	// alice's row, and only sees his own personal list.
	if _, err := bob.GetByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v, want ErrNotFound", err)
	}
	if _, err := bob.Update(ctx, created.ID, store.AgentUpdate{
		Title: store.SetOptional(strPtr("stolen")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob Update err = %v, want ErrNotFound", err)
	}
	if _, err := bob.RenameSlug(ctx, created.ID, "stolen"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob RenameSlug err = %v, want ErrNotFound", err)
	}
	if _, err := bob.SoftDelete(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob SoftDelete err = %v, want ErrNotFound", err)
	}
	bobItems, bobTotal, err := bob.List(ctx, store.ListAgentsParams{})
	if err != nil || bobTotal != 1 || len(bobItems) != 1 || bobItems[0].ID != "agt_bob" {
		t.Fatalf("bob List = %#v total=%d err=%v", bobItems, bobTotal, err)
	}

	if id, err := alice.ResolveIDBySlug(ctx, " alpha "); err != nil || id != created.ID {
		t.Fatalf("alice ResolveIDBySlug = %q, %v", id, err)
	}
	if _, err := alice.ResolveIDBySlug(ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing slug err = %v", err)
	}
	if _, err := alice.ResolveIDBySlug(ctx, "   "); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("blank slug err = %v", err)
	}

	// Patch fields, clear a nullable scalar and replace JSON blobs.
	clock = clock.Add(time.Minute)
	updated, err := alice.Update(ctx, created.ID, store.AgentUpdate{
		Title:            store.SetOptional(strPtr("Alpha v2")),
		Description:      store.ClearOptional[*string](),
		Tags:             store.SetOptional([]string{"new-tag"}),
		Params:           store.SetOptional[any](map[string]any{"topP": float64(0.9)}),
		OpeningQuestions: store.SetOptional([]string{"Q1", "Q2"}),
		Metadata:         store.SetOptional[any](map[string]any{"replaced": true}),
	})
	if err != nil {
		t.Fatalf("alice Update: %v", err)
	}
	if updated.Title == nil || *updated.Title != "Alpha v2" {
		t.Fatalf("updated title = %#v", updated.Title)
	}
	if updated.Description != nil {
		t.Fatalf("description was not cleared: %#v", updated.Description)
	}
	if len(updated.Tags) != 1 || updated.Tags[0] != "new-tag" {
		t.Fatalf("updated tags = %#v", updated.Tags)
	}
	if len(updated.OpeningQuestions) != 2 || updated.OpeningQuestions[1] != "Q2" {
		t.Fatalf("updated opening questions = %#v", updated.OpeningQuestions)
	}
	if updated.Params.(map[string]any)["topP"] != float64(0.9) {
		t.Fatalf("updated params = %#v", updated.Params)
	}
	if updated.Metadata.(map[string]any)["replaced"] != true {
		t.Fatalf("updated metadata = %#v", updated.Metadata)
	}
	if !updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated_at = %v, want %v", updated.UpdatedAt, clock)
	}
	if _, err := alice.Update(ctx, created.ID, store.AgentUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty Update err = %v, want ErrInvalidInput", err)
	}

	// Rename slug and conflict on a taken target.
	renamed, err := alice.RenameSlug(ctx, created.ID, "beta")
	if err != nil || renamed.Slug == nil || *renamed.Slug != "beta" {
		t.Fatalf("alice RenameSlug = %#v, %v", renamed, err)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_gamma", Slug: strPtr("gamma"),
	}); err != nil {
		t.Fatalf("create gamma: %v", err)
	}
	if _, err := alice.RenameSlug(ctx, created.ID, "gamma"); !errors.Is(err, store.ErrAgentSlugConflict) {
		t.Fatalf("taken RenameSlug err = %v, want ErrAgentSlugConflict", err)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInput{ID: "agt_alpha"}); !errors.Is(err, store.ErrAgentIDConflict) {
		t.Fatalf("duplicate id err = %v, want ErrAgentIDConflict", err)
	}

	// Recycle-bin soft delete, hide from ordinary reads, restore.
	clock = clock.Add(time.Minute)
	deleted, err := alice.SoftDelete(ctx, created.ID)
	if err != nil {
		t.Fatalf("alice SoftDelete: %v", err)
	}
	if deleted.DeletedAt == nil || !deleted.DeletedAt.Equal(clock) ||
		deleted.IsDeleted == nil || !*deleted.IsDeleted {
		t.Fatalf("deleted record = %#v", deleted)
	}
	if _, err := alice.GetByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetByID after delete err = %v, want ErrNotFound", err)
	}
	if _, err := alice.SoftDelete(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second SoftDelete err = %v, want ErrNotFound", err)
	}
	if _, err := bob.GetTrashedByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetTrashedByID err = %v, want ErrNotFound", err)
	}
	if trashed, err := alice.GetTrashedByID(ctx, created.ID); err != nil || trashed.ID != created.ID {
		t.Fatalf("alice GetTrashedByID = %#v, %v", trashed, err)
	}
	restored, err := alice.Restore(ctx, created.ID)
	if err != nil {
		t.Fatalf("alice Restore: %v", err)
	}
	if restored.DeletedAt != nil || restored.IsDeleted != nil {
		t.Fatalf("restored record = %#v", restored)
	}
	if _, err := alice.Restore(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Restore err = %v, want ErrNotFound", err)
	}
	if got, err := alice.GetByID(ctx, created.ID); err != nil || got.ID != created.ID {
		t.Fatalf("GetByID after restore = %#v, %v", got, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE user_id = 'bob'`); got != 1 {
		t.Fatalf("bob agent count = %d, want 1", got)
	}
}

func TestAgentStoreWorkspaceVisibilityAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)

	clock := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)
	carol := newWorkspaceAgentStore("carol", wsOne, &clock)
	aliceOther := newWorkspaceAgentStore("alice", wsTwo, &clock)

	priv, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_priv", Slug: strPtr("shared-slug"), Title: strPtr("Private"),
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("alice create private: %v", err)
	}
	if priv.WorkspaceID == nil || *priv.WorkspaceID != wsOne || priv.Visibility != "private" || priv.UserID != "alice" {
		t.Fatalf("private workspace agent = %#v", priv)
	}
	pub, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_pub", Slug: strPtr("public-slug"), Title: strPtr("Public"),
		Visibility: "public",
	})
	if err != nil {
		t.Fatalf("alice create public: %v", err)
	}
	if pub.Visibility != "public" || pub.WorkspaceID == nil || *pub.WorkspaceID != wsOne {
		t.Fatalf("public workspace agent = %#v", pub)
	}

	// Workspace slug uniqueness is per workspace; another workspace and another
	// member in the same workspace conflict / stay isolated accordingly.
	if _, err := bob.Create(ctx, store.CreateAgentInput{
		ID: "agt_clash", Slug: strPtr("public-slug"),
	}); !errors.Is(err, store.ErrAgentSlugConflict) {
		t.Fatalf("workspace slug clash err = %v", err)
	}
	if _, err := aliceOther.Create(ctx, store.CreateAgentInput{
		ID: "agt_other", Slug: strPtr("public-slug"),
	}); err != nil {
		t.Fatalf("other workspace same slug create: %v", err)
	}
	bobAgent, err := bob.Create(ctx, store.CreateAgentInput{
		ID: "agt_bob", Slug: strPtr("bob-public"), Title: strPtr("Bob Public"),
	})
	if err != nil {
		t.Fatalf("bob create: %v", err)
	}
	if bobAgent.UserID != "bob" || bobAgent.WorkspaceID == nil || *bobAgent.WorkspaceID != wsOne {
		t.Fatalf("bob workspace agent = %#v", bobAgent)
	}

	// Visibility-aware reads: public rows plus the caller's own private rows.
	bobItems, bobTotal, err := bob.List(ctx, store.ListAgentsParams{})
	if err != nil || bobTotal != 2 || len(bobItems) != 2 {
		t.Fatalf("bob List = %#v total=%d err=%v", bobItems, bobTotal, err)
	}
	for _, item := range bobItems {
		if item.ID == "agt_priv" {
			t.Fatalf("bob saw alice's private agent: %#v", item)
		}
	}
	carolItems, carolTotal, err := carol.List(ctx, store.ListAgentsParams{})
	if err != nil || carolTotal != 2 || len(carolItems) != 2 {
		t.Fatalf("carol List = %#v total=%d err=%v", carolItems, carolTotal, err)
	}
	carolSeen := map[string]bool{}
	for _, item := range carolItems {
		carolSeen[item.ID] = true
	}
	if !carolSeen["agt_pub"] || !carolSeen["agt_bob"] || carolSeen["agt_priv"] {
		t.Fatalf("carol visible agents = %#v", carolSeen)
	}
	if _, err := bob.GetByID(ctx, "agt_priv"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.Update(ctx, "agt_priv", store.AgentUpdate{
		Title: store.SetOptional(strPtr("stolen")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol Update private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.RenameSlug(ctx, "agt_priv", "stolen"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol RenameSlug private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.SoftDelete(ctx, "agt_priv"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol SoftDelete private err = %v, want ErrNotFound", err)
	}
	otherItems, otherTotal, err := aliceOther.List(ctx, store.ListAgentsParams{IncludeInbox: true})
	if err != nil || otherTotal != 1 || len(otherItems) != 1 || otherItems[0].ID != "agt_other" {
		t.Fatalf("aliceOther scoped list = %#v total=%d err=%v", otherItems, otherTotal, err)
	}
	if _, err := aliceOther.GetByID(ctx, "agt_pub"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("aliceOther GetByID err = %v, want ErrNotFound", err)
	}

	// Public rows are visible to every member; edits at the store layer stay
	// within the visible scope.
	if seen, err := carol.GetByID(ctx, "agt_pub"); err != nil || seen.ID != "agt_pub" {
		t.Fatalf("carol GetByID public = %#v, %v", seen, err)
	}
	if updated, err := bob.Update(ctx, "agt_pub", store.AgentUpdate{
		Name: store.SetOptional(strPtr("Shared Name")),
	}); err != nil || updated.Name == nil || *updated.Name != "Shared Name" {
		t.Fatalf("bob Update public = %#v, %v", updated, err)
	}

	// Visibility toggle hides/unhides across workspace members.
	clock = clock.Add(time.Minute)
	privatized, err := alice.SetVisibility(ctx, "agt_pub", "private")
	if err != nil || privatized.Visibility != "private" {
		t.Fatalf("alice privatize public = %#v, %v", privatized, err)
	}
	if _, err := carol.GetByID(ctx, "agt_pub"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol GetByID privatized err = %v, want ErrNotFound", err)
	}
	if _, err := alice.SetVisibility(ctx, "agt_priv", "public"); err != nil {
		t.Fatalf("alice publish private: %v", err)
	}
	if seen, err := carol.GetByID(ctx, "agt_priv"); err != nil || seen.ID != "agt_priv" {
		t.Fatalf("carol GetByID published = %#v, %v", seen, err)
	}

	// Soft delete / restore honor workspace scope and visibility.
	clock = clock.Add(time.Minute)
	if _, err := alice.SoftDelete(ctx, "agt_pub"); err != nil {
		t.Fatalf("alice soft delete private agent: %v", err)
	}
	if _, err := carol.GetTrashedByID(ctx, "agt_pub"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol GetTrashedByID private err = %v", err)
	}
	if trashed, err := alice.GetTrashedByID(ctx, "agt_pub"); err != nil || trashed.ID != "agt_pub" {
		t.Fatalf("alice GetTrashedByID = %#v, %v", trashed, err)
	}
	if _, err := alice.Restore(ctx, "agt_pub"); err != nil {
		t.Fatalf("alice restore: %v", err)
	}
	// A public trashed row is visible to teammates' trash scope at the store
	// layer; the app layer still gates restore on edit authority.
	if _, err := alice.SoftDelete(ctx, "agt_priv"); err != nil {
		t.Fatalf("alice soft delete public agent: %v", err)
	}
	if seen, err := carol.GetTrashedByID(ctx, "agt_priv"); err != nil || seen.ID != "agt_priv" {
		t.Fatalf("carol GetTrashedByID public = %#v, %v", seen, err)
	}
	if _, err := alice.Restore(ctx, "agt_priv"); err != nil {
		t.Fatalf("alice restore public: %v", err)
	}
	if _, err := aliceOther.SoftDelete(ctx, "agt_priv"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("aliceOther SoftDelete err = %v, want ErrNotFound", err)
	}
}

func TestAgentStoreListPaginationAndFilters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newPersonalAgentStore("alice", &clock)

	inputs := []store.CreateAgentInput{
		{
			ID: "agt_a1", Slug: strPtr("s1"), Title: strPtr("Alpha Bot"),
			Name: strPtr("NameOne"), Description: strPtr("first helper"),
			Tags: []string{"work", "x"},
		},
		{
			ID: "agt_a2", Slug: strPtr("s2"), Title: strPtr("Beta Bot"),
			Description: strPtr("second helper"), Tags: []string{"work"},
		},
		{
			ID: "agt_a3", Slug: strPtr("s3"), Title: strPtr("Hidden Virtual"),
			Tags: []string{}, Virtual: true,
		},
		{
			ID: "agt_a4", Slug: strPtr("inbox"), Title: strPtr("Inbox"),
			Virtual: true,
		},
	}
	for _, input := range inputs {
		clock = clock.Add(time.Second)
		if _, err := alice.Create(ctx, input); err != nil {
			t.Fatalf("create %s: %v", input.ID, err)
		}
	}

	assertList := func(name string, params store.ListAgentsParams, wantIDs []string, wantTotal int) {
		t.Helper()
		items, total, err := alice.List(ctx, params)
		if err != nil {
			t.Fatalf("%s List: %v", name, err)
		}
		if total != wantTotal {
			t.Fatalf("%s total = %d, want %d", name, total, wantTotal)
		}
		if len(items) != len(wantIDs) {
			t.Fatalf("%s items = %d, want %d", name, len(items), len(wantIDs))
		}
		for i, id := range wantIDs {
			if items[i].ID != id {
				t.Fatalf("%s[%d] = %s, want %s", name, i, items[i].ID, id)
			}
		}
		count, err := alice.Count(ctx, params)
		if err != nil || count != wantTotal {
			t.Fatalf("%s Count = %d, %v; want %d", name, count, err, wantTotal)
		}
	}

	assertList("default", store.ListAgentsParams{}, []string{"agt_a2", "agt_a1"}, 2)
	assertList("includeInbox", store.ListAgentsParams{IncludeInbox: true},
		[]string{"agt_a4", "agt_a2", "agt_a1"}, 3)
	assertList("includeVirtual", store.ListAgentsParams{IncludeVirtual: true},
		[]string{"agt_a4", "agt_a3", "agt_a2", "agt_a1"}, 4)
	assertList("keyword title", store.ListAgentsParams{Keyword: strPtr("alpha")},
		[]string{"agt_a1"}, 1)
	assertList("keyword name", store.ListAgentsParams{Keyword: strPtr("nameone")},
		[]string{"agt_a1"}, 1)
	assertList("keyword description", store.ListAgentsParams{Keyword: strPtr("second")},
		[]string{"agt_a2"}, 1)
	assertList("empty keyword", store.ListAgentsParams{Keyword: strPtr("")},
		[]string{"agt_a2", "agt_a1"}, 2)
	assertList("tag work", store.ListAgentsParams{Tag: strPtr("work")},
		[]string{"agt_a2", "agt_a1"}, 2)
	assertList("tag x", store.ListAgentsParams{Tag: strPtr("x")},
		[]string{"agt_a1"}, 1)
	assertList("tag missing", store.ListAgentsParams{Tag: strPtr("missing")}, nil, 0)
	assertList("page 1", store.ListAgentsParams{Limit: 1},
		[]string{"agt_a2"}, 2)
	assertList("page 2", store.ListAgentsParams{Limit: 1, Offset: 1},
		[]string{"agt_a1"}, 2)

	if _, err := alice.SoftDelete(ctx, "agt_a2"); err != nil {
		t.Fatalf("soft delete a2: %v", err)
	}
	assertList("after delete", store.ListAgentsParams{}, []string{"agt_a1"}, 1)
	assertList("after delete includeInbox", store.ListAgentsParams{IncludeInbox: true},
		[]string{"agt_a4", "agt_a1"}, 2)
}

func TestAgentStoreScopeAndNilDBErrors(t *testing.T) {
	var nilStore *store.AgentStore
	if _, err := nilStore.Create(context.Background(), store.CreateAgentInput{ID: "x"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Create err = %v", err)
	}
	if _, _, err := nilStore.List(context.Background(), store.ListAgentsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store List err = %v", err)
	}

	resetDatabase(t)
	insertUser(t, "alice")
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	ctx := context.Background()
	storeWithNilDB := store.NewAgentStore(nil, store.AgentStoreOptions{UserID: "alice"})
	if _, err := storeWithNilDB.Create(ctx, store.CreateAgentInput{ID: "x"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Create err = %v", err)
	}
	blankUserStore := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{})
	if _, err := blankUserStore.Create(ctx, store.CreateAgentInput{ID: "x"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank user Create err = %v", err)
	}
	if _, _, err := blankUserStore.List(ctx, store.ListAgentsParams{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank user List err = %v", err)
	}

	alice := newPersonalAgentStore("alice", &clock)
	if _, err := alice.Create(ctx, store.CreateAgentInput{ID: ""}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank id Create err = %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInput{ID: "agt_ok", Slug: strPtr("ok")}); err != nil {
		t.Fatalf("create ok: %v", err)
	}
	if _, err := alice.GetByID(ctx, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank GetByID err = %v", err)
	}
	if _, err := alice.RenameSlug(ctx, "agt_ok", ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank RenameSlug err = %v", err)
	}
	if _, err := alice.SetVisibility(ctx, "agt_ok", ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank SetVisibility err = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := alice.List(cancelled, store.ListAgentsParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled List err = %v", err)
	}
}
