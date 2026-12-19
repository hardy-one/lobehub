package store_test

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func intPtr(value int) *int {
	return &value
}

func queryIDs(result store.QueryDocumentsResult) []string {
	ids := make([]string, len(result.Items))
	for i, item := range result.Items {
		ids[i] = item.ID
	}
	return ids
}

func sortedQueryIDs(result store.QueryDocumentsResult) []string {
	ids := queryIDs(result)
	sort.Strings(ids)
	return ids
}

func requireQueryIDs(t *testing.T, label string, result store.QueryDocumentsResult, want ...string) {
	t.Helper()
	got := queryIDs(result)
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s ids = %v, want %v", label, got, want)
	}
}

func requireQueryIDSet(t *testing.T, label string, result store.QueryDocumentsResult, want ...string) {
	t.Helper()
	got := sortedQueryIDs(result)
	wantSorted := append([]string(nil), want...)
	sort.Strings(wantSorted)
	if len(got) == 0 && len(wantSorted) == 0 {
		return
	}
	if !reflect.DeepEqual(got, wantSorted) {
		t.Fatalf("%s ids = %v, want %v", label, got, wantSorted)
	}
}

func TestQueryDocumentsScopeVisibilityAndSoftDelete(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	ws1 := ptr("ws_1")

	insertFileRow(t, fileFixture{
		ID: "file_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	deletedAt := time.Now().UTC()

	insertDocument(t, documentFixture{ID: "alice_personal_public", UserID: "alice", Visibility: "public", Title: "Alice public"})
	insertDocument(t, documentFixture{ID: "alice_personal_private", UserID: "alice", Visibility: "private", Title: "Alice private"})
	insertDocument(t, documentFixture{ID: "alice_deleted_false", UserID: "alice", IsDeleted: boolPtr(false)})
	insertDocument(t, documentFixture{ID: "alice_deleted_null", UserID: "alice", IsDeleted: nil})
	insertDocument(t, documentFixture{ID: "alice_deleted_true", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: &deletedAt})
	insertDocument(t, documentFixture{ID: "alice_deleted_at_only", UserID: "alice", IsDeleted: boolPtr(false), DeletedAt: &deletedAt})
	insertDocument(t, documentFixture{
		ID: "alice_agent_share_doc", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "alice_agent_share_file", UserID: "alice", FileID: "file_share"})
	insertDocument(t, documentFixture{ID: "alice_workspace", UserID: "alice", WorkspaceID: ws1})
	insertDocument(t, documentFixture{ID: "bob_personal", UserID: "bob"})
	insertDocument(t, documentFixture{ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ws1, Visibility: "public"})
	insertDocument(t, documentFixture{ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ws1, Visibility: "private"})
	insertDocument(t, documentFixture{ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ws1, Visibility: "public"})
	insertDocument(t, documentFixture{ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ws1, Visibility: "private"})
	insertDocument(t, documentFixture{ID: "ws1_trashed", UserID: "alice", WorkspaceID: ws1, IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2")})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ws1})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ws1})
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ws1,
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})

	personal, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("alice personal QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "alice personal",
		personal,
		"alice_personal_public",
		"alice_personal_private",
		"alice_deleted_false",
		"alice_deleted_null",
		"alice_deleted_at_only",
	)
	if personal.Total != int64(len(personal.Items)) {
		t.Fatalf("alice personal total = %d, want %d", personal.Total, len(personal.Items))
	}

	bobPersonal, err := bob.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("bob personal QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "bob personal", bobPersonal, "bob_personal")

	aliceWorkspace, err := aliceWS.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("alice workspace QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "alice workspace",
		aliceWorkspace,
		"alice_workspace",
		"ws1_alice_public",
		"ws1_bob_public",
		"ws1_alice_private",
	)

	bobWorkspace, err := bobWS.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("bob workspace QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "bob workspace",
		bobWorkspace,
		"alice_workspace",
		"ws1_alice_public",
		"ws1_bob_public",
		"ws1_bob_private",
	)

	publicWorkspace, err := publicAgent.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("public agent QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "public agent workspace",
		publicWorkspace,
		"alice_workspace",
		"ws1_alice_public",
		"ws1_bob_public",
	)

	// QueryDocuments always applies readScope, regardless of IncludeTrashed.
	trashedStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	})
	trashedQuery, err := trashedStore.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("IncludeTrashed QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "IncludeTrashed still hides trashed rows",
		trashedQuery,
		"alice_personal_public",
		"alice_personal_private",
		"alice_deleted_false",
		"alice_deleted_null",
		"alice_deleted_at_only",
	)

	// Cross-workspace isolation: carol's ws_2 sees only its own row.
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})
	carolResult, err := carolWS2.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("carol ws2 QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "carol ws2", carolResult, "ws2_carol_public")
}

func TestQueryDocumentsFiltersProjectionAndCombinations(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")

	insertKnowledgeBase(t, "kb_a", "alice", nil)
	insertKnowledgeBase(t, "kb_b", "alice", nil)
	insertFileRow(t, fileFixture{ID: "file_kb_b", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "file_orphan", UserID: "alice"})
	insertKnowledgeBaseFile(t, "kb_b", "file_kb_b", "alice", nil)

	insertDocument(t, documentFixture{ID: "root1", UserID: "alice", FileType: "custom/folder", Title: "Root One", Slug: "root-one", Filename: "root1.md"})
	insertDocument(t, documentFixture{
		ID: "d_alpha_percent", UserID: "alice", FileType: "article", Title: "Alpha 50% report",
		ParentID: "root1", SourceType: "api", KnowledgeBaseID: "kb_a",
		Description: "desc", CreatedByAgentID: "agent_x", ClientID: "client_1",
		Slug: "alpha-percent", Filename: "alpha.md", Metadata: map[string]any{"k": "v"},
		Content: ptr("body"), EditorData: map[string]any{"root": true}, Pages: []any{"p"},
		TotalCharCount: 12, TotalLineCount: 2,
	})
	insertDocument(t, documentFixture{
		ID: "d_alpha_under", UserID: "alice", FileType: "custom/folder", Title: "alpha_under score",
		ParentID: "root1", SourceType: "file",
	})
	insertDocument(t, documentFixture{
		ID: "d_alpha_x_under", UserID: "alice", FileType: "article", Title: "alphaXunder score",
		SourceType: "api",
	})
	insertDocument(t, documentFixture{
		ID: "d_beta", UserID: "alice", FileType: "article", Title: "Beta Report",
		SourceType: "web",
	})
	insertDocument(t, documentFixture{ID: "d_500", UserID: "alice", Title: "500 report", SourceType: "api"})
	insertDocument(t, documentFixture{ID: "d_backslash", UserID: "alice", Title: `Back\slash`, SourceType: "api"})
	insertDocument(t, documentFixture{ID: "d_agent", UserID: "alice", Title: "Agent Doc", SourceType: "agent"})
	insertDocument(t, documentFixture{ID: "d_agent_signal", UserID: "alice", Title: "Signal Doc", SourceType: "agent-signal"})
	insertDocument(t, documentFixture{
		ID: "d_kb_b_direct", UserID: "alice", Title: "KB B direct", SourceType: "api", KnowledgeBaseID: "kb_b",
	})
	insertDocument(t, documentFixture{
		ID: "d_kb_b_via_file", UserID: "alice", Title: "KB B via file", SourceType: "api", FileID: "file_kb_b",
	})
	insertDocument(t, documentFixture{
		ID: "d_orphan_file", UserID: "alice", Title: "Orphan file", SourceType: "api", FileID: "file_orphan",
	})
	insertDocument(t, documentFixture{
		ID: "d_ws_bob", UserID: "bob", WorkspaceID: ws1, Title: "Bob workspace doc", SourceType: "api",
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	// Keyword is trimmed, case-insensitive, and escapes %, _ and \.
	for _, tc := range []struct {
		keyword string
		want    []string
	}{
		{"alpha", []string{"d_alpha_percent", "d_alpha_under", "d_alpha_x_under"}},
		{"  Beta  ", []string{"d_beta"}},
		{"50%", []string{"d_alpha_percent"}},
		{"alpha_", []string{"d_alpha_under"}},
		{`\`, []string{"d_backslash"}},
		{"%", []string{"d_alpha_percent"}},
		{"_", []string{"d_alpha_under"}},
		{"' OR '1'='1", nil},
	} {
		result, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{Keyword: tc.keyword})
		if err != nil {
			t.Fatalf("QueryDocuments keyword %q: %v", tc.keyword, err)
		}
		if len(tc.want) == 0 {
			if len(result.Items) != 0 || result.Total != 0 {
				t.Fatalf("keyword %q returned %v (total %d), want empty", tc.keyword, queryIDs(result), result.Total)
			}
			continue
		}
		requireQueryIDSet(t, "keyword "+tc.keyword, result, tc.want...)
	}

	// ParentID: unset = no filter; Set(nil) = root; Set(value) = direct children;
	// Set("") = no filter (baseline `else if (parentId)`).
	allResult, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("all QueryDocuments: %v", err)
	}
	// 12 alice personal docs; the two agent-artifact sources are excluded by default.
	if allResult.Total != 10 || len(allResult.Items) != 10 {
		t.Fatalf("all total/items = %d/%d, want 10/10", allResult.Total, len(allResult.Items))
	}
	rootResult, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		ParentID: store.SetOptional[*string](nil),
	})
	if err != nil {
		t.Fatalf("root QueryDocuments: %v", err)
	}
	if len(rootResult.Items) == 0 || rootResult.Total != int64(len(rootResult.Items)) {
		t.Fatalf("root result total/items = %d/%d", rootResult.Total, len(rootResult.Items))
	}
	for _, item := range rootResult.Items {
		if item.ParentID != "" {
			t.Fatalf("root result contains %q with parent %q", item.ID, item.ParentID)
		}
	}
	for _, excluded := range []string{"d_alpha_percent", "d_alpha_under"} {
		for _, item := range rootResult.Items {
			if item.ID == excluded {
				t.Fatalf("root result unexpectedly contains child %q", excluded)
			}
		}
	}
	childrenResult, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		ParentID: store.SetOptional(ptr("root1")),
	})
	if err != nil {
		t.Fatalf("children QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "children of root1", childrenResult, "d_alpha_percent", "d_alpha_under")
	emptyParent, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		ParentID: store.SetOptional(ptr("")),
	})
	if err != nil {
		t.Fatalf("empty parent QueryDocuments: %v", err)
	}
	if emptyParent.Total != allResult.Total {
		t.Fatalf("empty parent total = %d, want %d", emptyParent.Total, allResult.Total)
	}

	// FileTypes.
	articles, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		FileTypes: []string{"article"},
	})
	if err != nil {
		t.Fatalf("FileTypes QueryDocuments: %v", err)
	}
	if articles.Total != 3 {
		t.Fatalf("article total = %d, want 3", articles.Total)
	}
	for _, item := range articles.Items {
		if item.FileType != "article" {
			t.Fatalf("FileTypes result %q file_type = %q", item.ID, item.FileType)
		}
	}
	foldersAndArticles, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		FileTypes: []string{"article", "custom/folder"},
	})
	if err != nil {
		t.Fatalf("multi FileTypes QueryDocuments: %v", err)
	}
	if foldersAndArticles.Total != 5 {
		t.Fatalf("article+folder total = %d, want 5", foldersAndArticles.Total)
	}

	// SourceTypes: empty excludes agent artifacts; explicit list overrides.
	for _, item := range allResult.Items {
		if item.SourceType == "agent" || item.SourceType == "agent-signal" {
			t.Fatalf("default source filter returned agent artifact %q", item.ID)
		}
	}
	agentSources, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		SourceTypes: []string{"agent", "agent-signal"},
	})
	if err != nil {
		t.Fatalf("agent SourceTypes QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "agent source types", agentSources, "d_agent", "d_agent_signal")
	webSources, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		SourceTypes: []string{"web"},
	})
	if err != nil {
		t.Fatalf("web SourceTypes QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "web source types", webSources, "d_beta")

	// Creator filter in workspace mode.
	wsStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ws1})
	others, err := wsStore.QueryDocuments(ctx, store.QueryDocumentsParams{
		Creator: store.DocumentQueryCreatorOthers,
	})
	if err != nil {
		t.Fatalf("others QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "others in ws1", others, "d_ws_bob")
	aliceInWS, err := wsStore.QueryDocuments(ctx, store.QueryDocumentsParams{
		Creator: store.DocumentQueryCreatorSelf,
	})
	if err != nil {
		t.Fatalf("self QueryDocuments: %v", err)
	}
	if aliceInWS.Total != 0 || len(aliceInWS.Items) != 0 {
		t.Fatalf("self in ws1 = %v (total %d), want empty", queryIDs(aliceInWS), aliceInWS.Total)
	}

	// standaloneOnly: no knowledge_base_id and file not linked to any KB.
	standalone, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{StandaloneOnly: true})
	if err != nil {
		t.Fatalf("standaloneOnly QueryDocuments: %v", err)
	}
	standaloneIDs := map[string]bool{}
	for _, item := range standalone.Items {
		standaloneIDs[item.ID] = true
	}
	for _, excluded := range []string{"d_alpha_percent", "d_kb_b_direct", "d_kb_b_via_file"} {
		if standaloneIDs[excluded] {
			t.Fatalf("standaloneOnly included %q", excluded)
		}
	}
	for _, included := range []string{"d_beta", "d_orphan_file"} {
		if !standaloneIDs[included] {
			t.Fatalf("standaloneOnly missing %q (got %v)", included, queryIDs(standalone))
		}
	}

	// ExcludeKnowledgeBaseIDs drops both direct KB rows and file-linked rows.
	excluded, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		ExcludeKnowledgeBaseIDs: []string{"kb_b"},
	})
	if err != nil {
		t.Fatalf("exclude KB QueryDocuments: %v", err)
	}
	for _, item := range excluded.Items {
		if item.ID == "d_kb_b_direct" || item.ID == "d_kb_b_via_file" {
			t.Fatalf("exclude kb_b still returned %q", item.ID)
		}
	}
	if excluded.Total != allResult.Total-2 {
		t.Fatalf("exclude kb_b total = %d, want %d", excluded.Total, allResult.Total-2)
	}

	// Combination: keyword + parent + fileTypes + sourceTypes + creator + exclude.
	combined, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		Creator:                 store.DocumentQueryCreatorSelf,
		ParentID:                store.SetOptional(ptr("root1")),
		FileTypes:               []string{"article"},
		SourceTypes:             []string{"api"},
		Keyword:                 "alpha",
		ExcludeKnowledgeBaseIDs: []string{"kb_b"},
	})
	if err != nil {
		t.Fatalf("combined QueryDocuments: %v", err)
	}
	requireQueryIDSet(t, "combined", combined, "d_alpha_percent")
	if combined.Total != 1 {
		t.Fatalf("combined total = %d, want 1", combined.Total)
	}

	// Projection: body fields are nil and baseline-omitted columns stay zero;
	// overlapping fields match FindByID.
	item := combined.Items[0]
	if item.Content != nil || item.EditorData != nil || item.Pages != nil {
		t.Fatalf("query projection body = content %v editor %v pages %v, want nil", item.Content, item.EditorData, item.Pages)
	}
	if item.KnowledgeBaseID != "" || item.Description != "" || item.CreatedByAgentID != "" ||
		item.SoftDeleted || item.DeletedAt != nil {
		t.Fatalf("query projection baseline-omitted fields = %+v", item)
	}
	if item.Title != "Alpha 50% report" || item.Filename != "alpha.md" || item.FileType != "article" ||
		item.Source != "test" || item.SourceType != "api" || item.ClientID != "client_1" ||
		item.Slug != "alpha-percent" || item.ParentID != "root1" || item.TotalCharCount != 12 ||
		item.TotalLineCount != 2 || item.Visibility != "public" || item.WorkspaceID != "" ||
		item.UserID != "alice" {
		t.Fatalf("query projection fields = %+v", item)
	}
	requireJSONEqual(t, "query metadata", item.Metadata, map[string]any{"k": "v"})
	full, err := alice.FindByIDFull(ctx, "d_alpha_percent")
	if err != nil || full == nil {
		t.Fatalf("FindByIDFull(d_alpha_percent) = (%+v, %v)", full, err)
	}
	if item.ID != full.ID || item.Title != full.Title || item.Filename != full.Filename ||
		item.FileType != full.FileType || item.UserID != full.UserID || item.ParentID != full.ParentID ||
		item.FileID != full.FileID || item.Source != full.Source || item.SourceType != full.SourceType ||
		item.ClientID != full.ClientID || item.Slug != full.Slug ||
		item.TotalCharCount != full.TotalCharCount || item.TotalLineCount != full.TotalLineCount ||
		item.Visibility != full.Visibility || item.WorkspaceID != full.WorkspaceID ||
		!item.AccessedAt.Equal(full.AccessedAt) || !item.CreatedAt.Equal(full.CreatedAt) ||
		!item.UpdatedAt.Equal(full.UpdatedAt) {
		t.Fatalf("query item %+v differs from FindByID %+v", item, full)
	}
	requireJSONEqual(t, "query vs FindByID metadata", item.Metadata, full.Metadata)
}

func TestQueryDocumentsSortingPaginationAndEmpty(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at := func(d time.Duration) *time.Time {
		value := base.Add(d)
		return &value
	}
	insertDocument(t, documentFixture{
		ID: "a", UserID: "alice", Title: "Bravo",
		CreatedAt: at(1 * time.Hour), UpdatedAt: at(3 * time.Hour),
	})
	insertDocument(t, documentFixture{
		ID: "b", UserID: "alice", Title: "Alpha",
		CreatedAt: at(2 * time.Hour), UpdatedAt: at(2 * time.Hour),
	})
	insertDocument(t, documentFixture{
		ID: "c", UserID: "alice", Title: "Alpha",
		CreatedAt: at(3 * time.Hour), UpdatedAt: at(1 * time.Hour),
	})
	insertDocument(t, documentFixture{
		ID: "d", UserID: "alice", Title: "Charlie",
		CreatedAt: at(4 * time.Hour), UpdatedAt: at(4 * time.Hour),
	})
	insertDocument(t, documentFixture{
		ID: "e", UserID: "alice", Title: "Alpha",
		CreatedAt: at(2 * time.Hour), UpdatedAt: at(2 * time.Hour),
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	// Default sort is updated_at DESC, id ASC.
	updated, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{})
	if err != nil {
		t.Fatalf("default sort: %v", err)
	}
	requireQueryIDs(t, "updatedAt sort", updated, "d", "a", "b", "e", "c")

	created, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		SortBy: store.DocumentQuerySortByCreatedAt,
	})
	if err != nil {
		t.Fatalf("createdAt sort: %v", err)
	}
	requireQueryIDs(t, "createdAt sort", created, "d", "c", "b", "e", "a")

	// title ASC, updated_at DESC, id ASC.
	byTitle, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		SortBy: store.DocumentQuerySortByTitle,
	})
	if err != nil {
		t.Fatalf("title sort: %v", err)
	}
	requireQueryIDs(t, "title sort", byTitle, "b", "e", "c", "a", "d")

	// current/pageSize pages.
	page0, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		PageSize: intPtr(2), Current: intPtr(0),
	})
	if err != nil {
		t.Fatalf("page 0: %v", err)
	}
	requireQueryIDs(t, "page 0", page0, "d", "a")
	if page0.Total != 5 {
		t.Fatalf("page 0 total = %d, want 5", page0.Total)
	}
	page1, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		PageSize: intPtr(2), Current: intPtr(1),
	})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	requireQueryIDs(t, "page 1", page1, "b", "e")
	if page1.Total != 5 {
		t.Fatalf("page 1 total = %d, want 5", page1.Total)
	}
	page2, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		PageSize: intPtr(2), Current: intPtr(2),
	})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	requireQueryIDs(t, "page 2", page2, "c")
	if page2.Total != 5 {
		t.Fatalf("page 2 total = %d, want 5", page2.Total)
	}

	// Offset takes precedence over current*pageSize.
	offset, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		PageSize: intPtr(2), Current: intPtr(2), Offset: intPtr(1),
	})
	if err != nil {
		t.Fatalf("offset override: %v", err)
	}
	requireQueryIDs(t, "offset override", offset, "a", "b")

	// pageSize 0 keeps the total but returns no items.
	zero, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{PageSize: intPtr(0)})
	if err != nil {
		t.Fatalf("pageSize 0: %v", err)
	}
	if len(zero.Items) != 0 || zero.Total != 5 {
		t.Fatalf("pageSize 0 = %d items / total %d, want 0/5", len(zero.Items), zero.Total)
	}

	// Offset beyond the end returns a non-nil empty slice with the total.
	beyond, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{
		PageSize: intPtr(10), Offset: intPtr(99),
	})
	if err != nil {
		t.Fatalf("offset beyond: %v", err)
	}
	if beyond.Items == nil || len(beyond.Items) != 0 || beyond.Total != 5 {
		t.Fatalf("offset beyond = items %v (nil=%v), total %d", beyond.Items, beyond.Items == nil, beyond.Total)
	}

	// No matching rows: non-nil empty slice and zero total.
	empty, err := alice.QueryDocuments(ctx, store.QueryDocumentsParams{Keyword: "no-such-title"})
	if err != nil {
		t.Fatalf("empty query: %v", err)
	}
	if empty.Items == nil || len(empty.Items) != 0 || empty.Total != 0 {
		t.Fatalf("empty query = items %v (nil=%v), total %d", empty.Items, empty.Items == nil, empty.Total)
	}
}

func TestQueryDocumentsNilDBInvalidInputAndCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)

	var nilStore *store.DocumentStore
	if _, err := nilStore.QueryDocuments(ctx, store.QueryDocumentsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store error = %v, want ErrNilDB", err)
	}
	nilDB := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"})
	if _, err := nilDB.QueryDocuments(ctx, store.QueryDocumentsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	for _, tc := range []struct {
		name   string
		params store.QueryDocumentsParams
	}{
		{"bad sort", store.QueryDocumentsParams{SortBy: store.DocumentQuerySortBy("bogus")}},
		{"bad creator", store.QueryDocumentsParams{Creator: store.DocumentQueryCreator("bogus")}},
		{"negative current", store.QueryDocumentsParams{Current: intPtr(-1)}},
		{"negative pageSize", store.QueryDocumentsParams{PageSize: intPtr(-1)}},
		{"negative offset", store.QueryDocumentsParams{Offset: intPtr(-1)}},
	} {
		if _, err := alice.QueryDocuments(ctx, tc.params); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s error = %v, want ErrInvalidInput", tc.name, err)
		}
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.QueryDocuments(canceled, store.QueryDocumentsParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled QueryDocuments error = %v, want context.Canceled", err)
	}
}
