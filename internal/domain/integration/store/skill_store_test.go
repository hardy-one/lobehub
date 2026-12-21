package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func intPtr(value int) *int { return &value }

func TestSkillStoreLibraryScopeAndCRUD(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "alice", Clock: now})
	bob := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "bob", Clock: now})

	created, version, err := alice.Create(ctx, store.CreateSkillInput{
		ID:          "skl_review",
		Name:        "review",
		Description: "Review pull requests",
		Identifier:  "user.review",
		Source:      "user",
		Manifest:    map[string]any{"name": "review", "description": "Review pull requests"},
		Content:     strPtr("# Review\n\nCheck tests."),
		EditorData:  map[string]any{"theme": "light"},
		Resources:   map[string]any{"scripts/check.sh": map[string]any{"fileHash": "h1", "size": 1}},
		Visibility:  "public",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if version != nil {
		t.Fatalf("library Create version = %#v, want nil", version)
	}
	if created.ID != "skl_review" || created.UserID != "alice" || created.WorkspaceID != nil ||
		created.OwnerAgentID != nil || created.Identifier != "user.review" ||
		created.Visibility != "public" || created.LatestVersion != nil ||
		created.Content == nil || *created.Content != "# Review\n\nCheck tests." ||
		!created.AccessedAt.Equal(clock) || !created.CreatedAt.Equal(clock) ||
		!created.UpdatedAt.Equal(clock) {
		t.Fatalf("created skill = %#v", created)
	}

	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_review_dup", Name: "review", Description: "dup", Identifier: "user.dup",
	}); !errors.Is(err, store.ErrSkillNameConflict) {
		t.Fatalf("duplicate name err = %v, want ErrSkillNameConflict", err)
	}
	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_review", Name: "other", Description: "dup", Identifier: "user.other",
	}); !errors.Is(err, store.ErrSkillIDConflict) {
		t.Fatalf("duplicate id err = %v, want ErrSkillIDConflict", err)
	}
	if _, _, err := bob.Create(ctx, store.CreateSkillInput{
		ID: "skl_bob_review", Name: "review", Description: "Bob review", Identifier: "user.bob-review",
	}); err != nil {
		t.Fatalf("same name in another personal library: %v", err)
	}

	fetched, err := alice.GetByID(ctx, "skl_review")
	if err != nil || fetched.Name != "review" {
		t.Fatalf("GetByID = %#v, %v", fetched, err)
	}
	if _, err := bob.GetByID(ctx, "skl_review"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v, want ErrNotFound", err)
	}
	if _, err := bob.GetByIdentifier(ctx, "user.review"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByIdentifier err = %v, want ErrNotFound", err)
	}
	if got, err := alice.GetByName(ctx, "REVIEW", "agt_missing"); err != nil || got.ID != "skl_review" {
		t.Fatalf("alice GetByName = %#v, %v", got, err)
	}

	// Workspace visibility: public rows are shared, private rows stay with their
	// creator, and other workspaces see nothing.
	aliceWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	otherWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: now,
	})
	if _, _, err := aliceWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_private", Name: "ws-private", Description: "Private", Identifier: "user.ws-private",
		Visibility: "private",
	}); err != nil {
		t.Fatalf("create workspace private: %v", err)
	}
	if _, _, err := aliceWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_public", Name: "ws-public", Description: "Public", Identifier: "user.ws-public",
		Visibility: "public",
	}); err != nil {
		t.Fatalf("create workspace public: %v", err)
	}
	if _, _, err := bobWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_bob_private", Name: "bob-private", Description: "Bob private",
		Identifier: "user.bob-private", Visibility: "private",
	}); err != nil {
		t.Fatalf("create bob workspace private: %v", err)
	}
	if _, err := bobWS.GetByID(ctx, "skl_ws_private"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob private GetByID err = %v", err)
	}
	if got, err := bobWS.GetByID(ctx, "skl_ws_public"); err != nil || got.ID != "skl_ws_public" {
		t.Fatalf("bob public GetByID = %#v, %v", got, err)
	}
	bobItems, total, err := bobWS.List(ctx, store.SkillQuery{})
	if err != nil || total != 2 || len(bobItems) != 2 {
		t.Fatalf("bobWS List = %d/%d, %v", len(bobItems), total, err)
	}
	aliceItems, total, err := aliceWS.List(ctx, store.SkillQuery{})
	if err != nil || total != 2 || len(aliceItems) != 2 {
		t.Fatalf("aliceWS List = %d/%d, %v", len(aliceItems), total, err)
	}
	if items, total, err := otherWS.List(ctx, store.SkillQuery{}); err != nil ||
		total != 0 || len(items) != 0 {
		t.Fatalf("otherWS List = %v/%d, %v", items, total, err)
	}

	// Patch fields, clear nullable content/resources and enforce non-empty updates.
	clock = clock.Add(time.Minute)
	patched, err := alice.Update(ctx, "skl_review", store.SkillUpdate{
		Name:        store.SetOptional("review-updated"),
		Description: store.SetOptional("Updated description"),
		Identifier:  store.SetOptional("user.review-updated"),
		Source:      store.SetOptional("market"),
		Manifest:    store.SetOptional(map[string]any{"name": "review-updated"}),
		Content:     store.ClearOptional[*string](),
		EditorData:  store.ClearOptional[map[string]any](),
		Resources:   store.SetOptional(map[string]any{}),
		ZipFileHash: store.ClearOptional[*string](),
		Upstream:    store.SetOptional(map[string]any{"repo": "lobehub/skills"}),
		Visibility:  store.SetOptional("private"),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if patched.Name != "review-updated" || patched.Description != "Updated description" ||
		patched.Identifier != "user.review-updated" || patched.Source != "market" ||
		patched.Content != nil || patched.EditorData != nil ||
		patched.Visibility != "private" || patched.Manifest["name"] != "review-updated" ||
		patched.Upstream["repo"] != "lobehub/skills" || !patched.UpdatedAt.Equal(clock) {
		t.Fatalf("patched skill = %#v", patched)
	}
	if _, err := alice.Update(ctx, "skl_review", store.SkillUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update err = %v", err)
	}
	if _, err := alice.Update(ctx, "skl_review", store.SkillUpdate{
		Manifest: store.SetOptional[map[string]any](nil),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("nil manifest update err = %v", err)
	}
	if _, err := alice.Update(ctx, "skl_missing", store.SkillUpdate{
		Name: store.SetOptional("missing"),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing update err = %v", err)
	}

	clock = clock.Add(time.Minute)
	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_summarize", Name: "summarize", Description: "Summarize text",
		Identifier: "user.summarize",
	}); err != nil {
		t.Fatalf("create second library skill: %v", err)
	}
	items, total, err := alice.List(ctx, store.SkillQuery{Source: "user"})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "skl_summarize" {
		t.Fatalf("List source = %v/%d, %v", items, total, err)
	}
	items, total, err = alice.List(ctx, store.SkillQuery{Query: "UPDATED"})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "skl_review" {
		t.Fatalf("List query = %v/%d, %v", items, total, err)
	}
	items, total, err = alice.List(ctx, store.SkillQuery{Limit: 1, Offset: 1})
	if err != nil || total != 2 || len(items) != 1 || items[0].ID != "skl_review" {
		t.Fatalf("List pagination = %v/%d, %v", items, total, err)
	}
	if _, _, err := alice.List(ctx, store.SkillQuery{Limit: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative limit err = %v", err)
	}
	if _, _, err := alice.List(ctx, store.SkillQuery{Offset: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset err = %v", err)
	}

	if removed, err := bob.Delete(ctx, "skl_review"); err != nil || removed != 0 {
		t.Fatalf("bob cross-scope Delete = %d, %v", removed, err)
	}
	if removed, err := alice.Delete(ctx, "skl_review"); err != nil || removed != 1 {
		t.Fatalf("alice Delete = %d, %v", removed, err)
	}
	if _, err := alice.GetByID(ctx, "skl_review"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted GetByID err = %v", err)
	}

	if _, _, err := store.NewSkillStore(nil, store.SkillStoreOptions{UserID: "alice"}).List(
		ctx, store.SkillQuery{},
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := alice.List(canceled, store.SkillQuery{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v", err)
	}
}

func TestSkillStoreAgentOwnedAndUsability(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertAgent(t, "agt_a_personal", "alice", nil, "private")
	insertAgent(t, "agt_b_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_priv", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_ws_two", "alice", strPtr(wsTwo), "public")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "alice", Clock: now})
	bob := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "bob", Clock: now})

	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_lib", Name: "library", Description: "Library skill", Identifier: "user.library",
		Visibility: "public",
	}); err != nil {
		t.Fatalf("create library: %v", err)
	}
	owned, version, err := alice.Create(ctx, store.CreateSkillInput{
		ID:             "skl_owned",
		Name:           "bom",
		Description:    "BOM skill",
		Identifier:     "agent-skills:bom",
		Source:         "user",
		Manifest:       map[string]any{"name": "bom"},
		Content:        strPtr("# BOM"),
		Resources:      map[string]any{"scripts/run.sh": map[string]any{"fileHash": "h", "size": 1}},
		OwnerAgentID:   strPtr("agt_a_personal"),
		Visibility:     "public",
		InitialVersion: &store.SkillVersionInput{Content: "# BOM", Manifest: map[string]any{"name": "bom"}, Note: strPtr("first")},
	})
	if err != nil {
		t.Fatalf("create agent-owned: %v", err)
	}
	if owned.OwnerAgentID == nil || *owned.OwnerAgentID != "agt_a_personal" ||
		owned.LatestVersion == nil || *owned.LatestVersion != 1 ||
		owned.Visibility != "private" || version == nil || version.Version != 1 ||
		version.Note == nil || *version.Note != "first" || version.Content != "# BOM" {
		t.Fatalf("owned skill = %#v, version = %#v", owned, version)
	}
	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_owned_dup", Name: "bom", Description: "dup", Identifier: "agent-skills:bom-dup",
		OwnerAgentID: strPtr("agt_a_personal"),
	}); !errors.Is(err, store.ErrSkillNameConflict) {
		t.Fatalf("duplicate agent-owned name err = %v", err)
	}
	if _, _, err := bob.Create(ctx, store.CreateSkillInput{
		ID: "skl_foreign", Name: "foreign", Description: "Foreign", Identifier: "agent-skills:foreign",
		OwnerAgentID: strPtr("agt_a_personal"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign owner agent err = %v", err)
	}

	// Library-only lists never include agent-owned skills.
	items, total, err := alice.List(ctx, store.SkillQuery{})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "skl_lib" {
		t.Fatalf("library List = %v/%d, %v", items, total, err)
	}
	withAgent, total, err := alice.List(ctx, store.SkillQuery{AgentID: "agt_a_personal"})
	if err != nil || total != 2 || len(withAgent) != 2 {
		t.Fatalf("agent List = %d/%d, %v", len(withAgent), total, err)
	}
	ownedOnly, total, err := alice.List(ctx, store.SkillQuery{
		AgentID: "agt_a_personal", OwnedOnly: true,
	})
	if err != nil || total != 1 || len(ownedOnly) != 1 || ownedOnly[0].ID != "skl_owned" {
		t.Fatalf("owned-only List = %v/%d, %v", ownedOnly, total, err)
	}
	if _, err := bob.GetByID(ctx, "skl_owned"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID owned err = %v", err)
	}
	if _, _, err := bob.List(ctx, store.SkillQuery{AgentID: "agt_a_personal"}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob List foreign agent err = %v", err)
	}

	// Workspace visibility mirrors the owning agent; even a raw public flag on
	// an agent-owned skill stays hidden behind an unusable private agent.
	aliceWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	pubOwned, _, err := aliceWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_pub_owned", Name: "pub-owned", Description: "Public agent skill",
		Identifier: "agent-skills:pub-owned", OwnerAgentID: strPtr("agt_ws_pub"),
		Visibility: "private",
	})
	if err != nil || pubOwned.Visibility != "public" {
		t.Fatalf("public agent owned = %#v, %v", pubOwned, err)
	}
	privOwned, _, err := aliceWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_priv_owned", Name: "priv-owned", Description: "Private agent skill",
		Identifier: "agent-skills:priv-owned", OwnerAgentID: strPtr("agt_ws_priv"),
		Visibility: "public",
	})
	if err != nil || privOwned.Visibility != "private" {
		t.Fatalf("private agent owned = %#v, %v", privOwned, err)
	}
	if _, err := bobWS.GetByID(ctx, "skl_ws_pub_owned"); err != nil {
		t.Fatalf("bob public owned GetByID: %v", err)
	}
	if _, err := bobWS.GetByID(ctx, "skl_ws_priv_owned"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob private owned GetByID err = %v", err)
	}
	execSQL(t, `UPDATE agent_skills SET visibility = 'public' WHERE id = 'skl_ws_priv_owned'`)
	if _, err := bobWS.GetByID(ctx, "skl_ws_priv_owned"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob private agent owned after raw public err = %v", err)
	}
	if _, _, err := bobWS.List(ctx, store.SkillQuery{AgentID: "agt_ws_priv"}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bobWS List private agent err = %v", err)
	}
	if _, _, err := bobWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_cross_agent", Name: "cross", Description: "Cross workspace",
		Identifier: "agent-skills:cross", OwnerAgentID: strPtr("agt_ws_two"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-workspace owner agent err = %v", err)
	}
	if _, _, err := bobWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_bob_owned", Name: "bob-owned", Description: "Owned by public agent",
		Identifier: "agent-skills:bob-owned", OwnerAgentID: strPtr("agt_ws_pub"),
	}); err != nil {
		t.Fatalf("bobWS create owned on public agent: %v", err)
	}
}

func TestSkillStoreVersionsPublishAndConflicts(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "alice", Clock: now})
	bob := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "bob", Clock: now})

	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_versioned", Name: "versioned", Description: "Original description",
		Identifier: "user.versioned", Content: strPtr("v0"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create skill: %v", err)
	}
	clock = clock.Add(time.Minute)
	firstSkill, first, err := alice.PublishVersion(ctx, "skl_versioned", store.PublishSkillVersionInput{
		BaseVersion: intPtr(0),
		Content:     "v1 body",
		Manifest:    map[string]any{"name": "versioned"},
		Resources:   map[string]any{"a.txt": map[string]any{"fileHash": "h1", "size": 1}},
		Note:        strPtr("first version"),
		Origin:      map[string]any{"kind": "editor"},
	})
	if err != nil {
		t.Fatalf("PublishVersion first: %v", err)
	}
	if firstSkill.LatestVersion == nil || *firstSkill.LatestVersion != 1 ||
		firstSkill.Description != "Original description" || firstSkill.Content == nil ||
		*firstSkill.Content != "v1 body" || first.Version != 1 || first.SkillID != "skl_versioned" ||
		first.UserID != "alice" || first.Note == nil || *first.Note != "first version" ||
		!first.CreatedAt.Equal(clock) {
		t.Fatalf("first publish = %#v / %#v", firstSkill, first)
	}
	clock = clock.Add(time.Minute)
	secondSkill, second, err := alice.PublishVersion(ctx, "skl_versioned", store.PublishSkillVersionInput{
		BaseVersion: intPtr(1),
		Content:     "v2 body",
		Description: strPtr("Updated description"),
		Manifest:    map[string]any{"name": "versioned", "version": "2"},
		Resources:   map[string]any{},
		Note:        strPtr("second version"),
	})
	if err != nil {
		t.Fatalf("PublishVersion second: %v", err)
	}
	if secondSkill.LatestVersion == nil || *secondSkill.LatestVersion != 2 ||
		secondSkill.Description != "Updated description" || second.Version != 2 ||
		!second.CreatedAt.Equal(clock) {
		t.Fatalf("second publish = %#v / %#v", secondSkill, second)
	}
	if _, _, err := alice.PublishVersion(ctx, "skl_versioned", store.PublishSkillVersionInput{
		BaseVersion: intPtr(1),
		Content:     "stale",
	}); !errors.Is(err, store.ErrSkillVersionStale) {
		t.Fatalf("stale publish err = %v, want ErrSkillVersionStale", err)
	}
	if _, _, err := bob.PublishVersion(ctx, "skl_versioned", store.PublishSkillVersionInput{
		Content: "other scope",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-user publish err = %v", err)
	}

	versions, err := alice.ListVersions(ctx, "skl_versioned")
	if err != nil || len(versions) != 2 ||
		versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("ListVersions = %v, %v", versions, err)
	}
	if got, err := alice.GetVersion(ctx, "skl_versioned", 1); err != nil ||
		got.Content != "v1 body" || got.Note == nil || *got.Note != "first version" {
		t.Fatalf("GetVersion 1 = %#v, %v", got, err)
	}
	if _, err := alice.GetVersion(ctx, "skl_versioned", 99); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing version err = %v", err)
	}
	if _, err := bob.GetVersion(ctx, "skl_versioned", 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetVersion err = %v", err)
	}
	if _, err := bob.ListVersions(ctx, "skl_versioned"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob ListVersions err = %v", err)
	}
	if _, err := alice.ListVersions(ctx, "skl_missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing skill ListVersions err = %v", err)
	}
	if _, err := alice.GetVersion(ctx, "skl_versioned", 0); err == nil {
		t.Fatal("GetVersion zero accepted")
	}
}

func TestSkillStoreBindingsAndCascade(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertAgent(t, "agt_a_personal", "alice", nil, "private")
	insertAgent(t, "agt_b_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_two", "alice", strPtr(wsTwo), "public")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "alice", Clock: now})
	bob := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{UserID: "bob", Clock: now})

	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_lib", Name: "library", Description: "Library", Identifier: "user.library",
		Visibility: "public",
	}); err != nil {
		t.Fatalf("create library: %v", err)
	}
	if _, _, err := alice.PublishVersion(ctx, "skl_lib", store.PublishSkillVersionInput{
		Content: "v1",
	}); err != nil {
		t.Fatalf("publish v1: %v", err)
	}

	bound, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib",
	})
	if err != nil {
		t.Fatalf("Bind latest: %v", err)
	}
	if bound.AgentID != "agt_a_personal" || bound.SkillID != "skl_lib" ||
		bound.UserID != "alice" || bound.WorkspaceID != nil ||
		bound.VersionPolicy != "latest" || bound.PinnedVersion != nil ||
		!bound.CreatedAt.Equal(clock) {
		t.Fatalf("latest binding = %#v", bound)
	}
	clock = clock.Add(time.Minute)
	pinned, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib",
		VersionPolicy: "pinned", PinnedVersion: intPtr(1),
	})
	if err != nil {
		t.Fatalf("Bind pinned: %v", err)
	}
	if pinned.ID != bound.ID || pinned.VersionPolicy != "pinned" ||
		pinned.PinnedVersion == nil || *pinned.PinnedVersion != 1 ||
		!pinned.CreatedAt.Equal(clock.Add(-time.Minute)) || !pinned.UpdatedAt.Equal(clock) {
		t.Fatalf("pinned binding = %#v", pinned)
	}
	if _, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib",
		VersionPolicy: "pinned", PinnedVersion: intPtr(99),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing pinned version err = %v", err)
	}
	if _, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib", VersionPolicy: "pinned",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("pinned without version err = %v", err)
	}
	if _, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib", VersionPolicy: "weird",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid policy err = %v", err)
	}

	owned, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_owned", Name: "owned", Description: "Owned", Identifier: "agent-skills:owned",
		OwnerAgentID: strPtr("agt_a_personal"), InitialVersion: &store.SkillVersionInput{Content: "x"},
	})
	if err != nil || owned.OwnerAgentID == nil {
		t.Fatalf("create owned: %#v, %v", owned, err)
	}
	if _, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_owned",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("binding agent-owned skill err = %v", err)
	}
	if _, err := bob.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_b_personal", SkillID: "skl_lib",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("binding foreign skill err = %v", err)
	}
	if _, err := bob.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("binding foreign agent err = %v", err)
	}
	listed, err := alice.ListAgentSkillBindings(ctx, "agt_a_personal")
	if err != nil || len(listed) != 1 || listed[0].ID != bound.ID ||
		listed[0].VersionPolicy != "pinned" {
		t.Fatalf("ListAgentSkillBindings = %#v, %v", listed, err)
	}
	if _, err := bob.ListAgentSkillBindings(ctx, "agt_a_personal"); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bob List foreign agent err = %v", err)
	}
	if items, err := bob.ListAgentSkillBindings(ctx, "agt_b_personal"); err != nil || len(items) != 0 {
		t.Fatalf("bob empty bindings = %v, %v", items, err)
	}
	if removed, err := bob.UnbindAgentSkill(ctx, "agt_a_personal", "skl_lib"); !errors.Is(err, store.ErrReferenceViolation) || removed {
		t.Fatalf("bob foreign unbind = %v, %v", removed, err)
	}
	if removed, err := alice.UnbindAgentSkill(ctx, "agt_a_personal", "skl_lib"); err != nil || !removed {
		t.Fatalf("alice unbind = %v, %v", removed, err)
	}
	if removed, err := alice.UnbindAgentSkill(ctx, "agt_a_personal", "skl_lib"); err != nil || removed {
		t.Fatalf("second unbind = %v, %v", removed, err)
	}

	// Workspace bindings are shared across members; out-of-scope existing rows
	// collide on the unique key and surface ErrSkillBindingConflict.
	aliceWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewSkillStore(pgtest.DB, store.SkillStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	if _, _, err := aliceWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_lib", Name: "ws-lib", Description: "Workspace library",
		Identifier: "user.ws-lib", Visibility: "public",
	}); err != nil {
		t.Fatalf("create workspace library: %v", err)
	}
	if _, _, err := aliceWS.PublishVersion(ctx, "skl_ws_lib", store.PublishSkillVersionInput{
		Content: "ws v1",
	}); err != nil {
		t.Fatalf("publish workspace v1: %v", err)
	}
	wsBound, err := bobWS.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_ws_pub", SkillID: "skl_ws_lib",
	})
	if err != nil || wsBound.UserID != "bob" || wsBound.WorkspaceID == nil ||
		*wsBound.WorkspaceID != wsOne {
		t.Fatalf("bobWS bind = %#v, %v", wsBound, err)
	}
	listed, err = aliceWS.ListAgentSkillBindings(ctx, "agt_ws_pub")
	if err != nil || len(listed) != 1 || listed[0].ID != wsBound.ID {
		t.Fatalf("aliceWS bindings = %#v, %v", listed, err)
	}
	wsPinned, err := bobWS.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_ws_pub", SkillID: "skl_ws_lib",
		VersionPolicy: "pinned", PinnedVersion: intPtr(1),
	})
	if err != nil || wsPinned.ID != wsBound.ID || wsPinned.VersionPolicy != "pinned" {
		t.Fatalf("bobWS pinned = %#v, %v", wsPinned, err)
	}
	if removed, err := aliceWS.UnbindAgentSkill(ctx, "agt_ws_pub", "skl_ws_lib"); err != nil || !removed {
		t.Fatalf("aliceWS unbind = %v, %v", removed, err)
	}

	if _, _, err := aliceWS.Create(ctx, store.CreateSkillInput{
		ID: "skl_ws_lib_2", Name: "ws-lib-2", Description: "Workspace library 2",
		Identifier: "user.ws-lib-2", Visibility: "public",
	}); err != nil {
		t.Fatalf("create workspace library 2: %v", err)
	}
	execSQL(t, `INSERT INTO agent_skill_bindings (agent_id, skill_id, user_id, workspace_id)
		VALUES ('agt_ws_pub', 'skl_ws_lib_2', 'alice', $1)`, wsTwo)
	if _, err := bobWS.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_ws_pub", SkillID: "skl_ws_lib_2",
	}); !errors.Is(err, store.ErrSkillBindingConflict) {
		t.Fatalf("out-of-scope workspace binding err = %v", err)
	}

	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_lib_out", Name: "lib-out", Description: "Library out",
		Identifier: "user.lib-out", Visibility: "public",
	}); err != nil {
		t.Fatalf("create out-of-scope library: %v", err)
	}
	execSQL(t, `INSERT INTO agent_skill_bindings (agent_id, skill_id, user_id, workspace_id)
		VALUES ('agt_a_personal', 'skl_lib_out', 'bob', $1)`, wsOne)
	if _, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_lib_out",
	}); !errors.Is(err, store.ErrSkillBindingConflict) {
		t.Fatalf("out-of-scope personal binding err = %v", err)
	}

	// Deleting a skill cascades its versions and bindings.
	if _, _, err := alice.Create(ctx, store.CreateSkillInput{
		ID: "skl_cascade", Name: "cascade", Description: "Cascade", Identifier: "user.cascade",
	}); err != nil {
		t.Fatalf("create cascade skill: %v", err)
	}
	if _, _, err := alice.PublishVersion(ctx, "skl_cascade", store.PublishSkillVersionInput{
		Content: "v1",
	}); err != nil {
		t.Fatalf("publish cascade version: %v", err)
	}
	if _, err := alice.BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID: "agt_a_personal", SkillID: "skl_cascade",
	}); err != nil {
		t.Fatalf("bind cascade skill: %v", err)
	}
	if removed, err := alice.Delete(ctx, "skl_cascade"); err != nil || removed != 1 {
		t.Fatalf("delete cascade skill = %d, %v", removed, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM agent_skill_versions WHERE skill_id = 'skl_cascade'`); count != 0 {
		t.Fatalf("cascade versions = %d", count)
	}
	if count := countRows(t,
		`SELECT count(*) FROM agent_skill_bindings WHERE skill_id = 'skl_cascade'`); count != 0 {
		t.Fatalf("cascade bindings = %d", count)
	}
}
