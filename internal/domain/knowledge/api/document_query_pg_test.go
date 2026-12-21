package api_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func queryTime(hours int, minutes int) *time.Time {
	base := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	value := base.Add(time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute)
	return &value
}

func queryIDs(resp *knowledgev1.QueryDocumentsResponse) []string {
	ids := make([]string, 0, len(resp.GetItems()))
	for _, item := range resp.GetItems() {
		ids = append(ids, item.GetId())
	}
	return ids
}

func queryIDSet(resp *knowledgev1.QueryDocumentsResponse) map[string]*knowledgev1.Document {
	out := make(map[string]*knowledgev1.Document, len(resp.GetItems()))
	for _, item := range resp.GetItems() {
		out[item.GetId()] = item
	}
	return out
}

func assertStringSet(t *testing.T, label string, got []string, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s ids = %v, want %v", label, got, want)
	}
	seen := make(map[string]int, len(got))
	for _, id := range got {
		seen[id]++
	}
	for _, id := range want {
		if seen[id] != 1 {
			t.Fatalf("%s ids = %v, want set %v", label, got, want)
		}
	}
}

func TestDocumentQueryAndBreadcrumbServicePG(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")

	insertKnowledgeBaseFixture(t, "kb_1", "alice", "", "public", "", false)
	insertFileFixture(t, "file_in_kb", "alice", "", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id)
		VALUES ('kb_1', 'file_in_kb', 'alice')`)

	updated := queryTime(2, 0)
	created := queryTime(1, 0)
	content := "full body"

	// Personal alice documents.
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_a1", UserID: "alice", Visibility: "private", Title: "Alpha",
		FileType: "text/markdown", SourceType: "api", Source: "https://example.test/a1",
		Slug: "a1", Content: &content, TotalCharCount: 9, TotalLineCount: 1,
		Metadata: map[string]any{"tag": "one"}, UpdatedAt: updated, CreatedAt: created,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_a2", UserID: "alice", Visibility: "public", Title: "Beta",
		FileType: "text/plain", SourceType: "file", KnowledgeBaseID: "kb_1",
		Slug: "a2", UpdatedAt: queryTime(1, 30), CreatedAt: queryTime(0, 50),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_a4", UserID: "alice", Visibility: "public", Title: "KB file doc",
		FileType: "text/plain", SourceType: "file", FileID: "file_in_kb",
		Slug: "a4", UpdatedAt: queryTime(1, 20), CreatedAt: queryTime(0, 40),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_agent", UserID: "alice", Title: "Agent artifact",
		SourceType: "agent", UpdatedAt: queryTime(1, 10),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_share", UserID: "alice", Title: "Shared artifact",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_a_trashed", UserID: "alice", Title: "Trashed", Slug: "trashed-slug",
		IsDeleted: &trashed, UpdatedAt: queryTime(1, 0),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_bob_personal", UserID: "bob", Title: "Bob personal", Slug: "bob-personal-slug",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_bob_parent", UserID: "bob", Visibility: "private", Title: "Bob hidden parent",
		Slug: "bob-hidden-parent", FileType: "custom/folder",
	})

	// Folder chain: root -> child (filename + id fallbacks) -> leaf.
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_root", UserID: "alice", Visibility: "private", Title: "Root",
		Slug: "root", FileType: "custom/folder", UpdatedAt: queryTime(0, 30),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_child", UserID: "alice", Visibility: "private", ParentID: "docs_root",
		Filename: "child-file", FileType: "custom/folder", UpdatedAt: queryTime(0, 20),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_leaf", UserID: "alice", Visibility: "private", ParentID: "docs_child",
		Title: "Leaf", Slug: "leaf", UpdatedAt: queryTime(0, 10),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_child_hidden", UserID: "alice", Visibility: "private", ParentID: "docs_bob_parent",
		Title: "Child hidden", Slug: "child-hidden", UpdatedAt: queryTime(0, 5),
	})

	// Workspace ws_1 documents (public visible to members, bob private only bob).
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_pub", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		Title: "WS Public", Slug: "ws-pub", FileType: "text/markdown", SourceType: "api",
		UpdatedAt: queryTime(5, 0), CreatedAt: queryTime(3, 0),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_bob_pub", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
		Title: "Bob WS Public", Slug: "bob-ws-pub", SourceType: "api",
		UpdatedAt: queryTime(4, 0), CreatedAt: queryTime(1, 0),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_third", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
		Title: "Zeta WS", Slug: "zeta-ws", SourceType: "api",
		UpdatedAt: queryTime(3, 0), CreatedAt: queryTime(2, 0),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_bob_priv", UserID: "bob", WorkspaceID: "ws_1", Visibility: "private",
		Title: "Bob WS Private", Slug: "bob-ws-priv",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws2_pub", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		Title: "WS2 Public", Slug: "ws2-pub",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	handler := api.NewKnowledgeBaseHandler(testDB)
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	carolPersonal := startServer(t, handler, browserActor(t, "carol", ""))
	carolWS2 := startServer(t, handler, browserActor(t, "carol", "ws_2"))

	// --- QueryDocuments ---

	// Personal default: own non-trashed, non-agentShare, non-agent-source docs.
	defaultResp, err := alicePersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("QueryDocuments personal default: %v", err)
	}
	assertStringSet(t, "personal default", queryIDs(defaultResp.Msg), []string{
		"docs_a1", "docs_a2", "docs_a4", "docs_root", "docs_child", "docs_leaf", "docs_child_hidden",
	})
	if defaultResp.Msg.GetTotal() != 7 {
		t.Fatalf("personal default total = %d, want 7", defaultResp.Msg.GetTotal())
	}
	for id, doc := range queryIDSet(defaultResp.Msg) {
		if doc.Content != nil || doc.EditorData != nil || doc.Pages != nil {
			t.Fatalf("query summary %s leaked body columns: %+v", id, doc)
		}
	}

	// fileTypes filter + summary projection fields.
	markdown := "text/markdown"
	fileTypesResp, err := alicePersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		FileTypes: []string{markdown},
	}))
	if err != nil {
		t.Fatalf("QueryDocuments fileTypes: %v", err)
	}
	if len(fileTypesResp.Msg.GetItems()) != 1 || fileTypesResp.Msg.GetTotal() != 1 {
		t.Fatalf("fileTypes result = %+v", fileTypesResp.Msg)
	}
	alpha := fileTypesResp.Msg.GetItems()[0]
	if alpha.GetId() != "docs_a1" || alpha.GetTitle() != "Alpha" || alpha.GetUserId() != "alice" ||
		alpha.GetFileType() != "text/markdown" || alpha.GetSourceType() != "api" ||
		alpha.GetSlug() != "a1" || alpha.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE ||
		alpha.GetMetadata().AsMap()["tag"] != "one" ||
		alpha.GetTotalCharCount() != 9 || alpha.GetTotalLineCount() != 1 ||
		!alpha.GetUpdatedAt().AsTime().Equal(*updated) ||
		!alpha.GetCreatedAt().AsTime().Equal(*created) {
		t.Fatalf("alpha mapped doc = %+v", alpha)
	}

	// sourceTypes explicit overrides the default agent-artifact exclusion.
	agentResp, err := alicePersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		SourceTypes: []string{"agent"},
	}))
	if err != nil {
		t.Fatalf("QueryDocuments agent source: %v", err)
	}
	assertStringSet(t, "agent source", queryIDs(agentResp.Msg), []string{"docs_agent"})

	// standaloneOnly excludes KB-linked rows (direct knowledge_base_id and
	// file linked through knowledge_base_files).
	standalone := true
	standaloneResp, err := alicePersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		StandaloneOnly: &standalone,
	}))
	if err != nil {
		t.Fatalf("QueryDocuments standaloneOnly: %v", err)
	}
	standaloneSet := queryIDSet(standaloneResp.Msg)
	if standaloneSet["docs_a1"] == nil {
		t.Fatal("standaloneOnly dropped plain document docs_a1")
	}
	if standaloneSet["docs_a2"] != nil || standaloneSet["docs_a4"] != nil {
		t.Fatalf("standaloneOnly kept KB-linked docs: %v", queryIDs(standaloneResp.Msg))
	}

	// Empty query result.
	emptyResp, err := alicePersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		FileTypes: []string{"application/x-none"},
	}))
	if err != nil {
		t.Fatalf("QueryDocuments empty: %v", err)
	}
	if len(emptyResp.Msg.GetItems()) != 0 || emptyResp.Msg.GetTotal() != 0 {
		t.Fatalf("empty query = %+v", emptyResp.Msg)
	}
	carolResp, err := carolPersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("QueryDocuments carol personal: %v", err)
	}
	if len(carolResp.Msg.GetItems()) != 0 || carolResp.Msg.GetTotal() != 0 {
		t.Fatalf("carol personal query = %+v", carolResp.Msg)
	}

	// Workspace scope: ordering, filters, creator, pagination.
	wsResp, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("QueryDocuments workspace default: %v", err)
	}
	if got := queryIDs(wsResp.Msg); len(got) != 3 || got[0] != "docs_ws_pub" || got[1] != "docs_ws_bob_pub" || got[2] != "docs_ws_third" {
		t.Fatalf("workspace updatedAt order = %v (total %d)", got, wsResp.Msg.GetTotal())
	}
	if wsResp.Msg.GetTotal() != 3 {
		t.Fatalf("workspace total = %d, want 3", wsResp.Msg.GetTotal())
	}

	selfCreator := knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_SELF
	othersCreator := knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_OTHERS
	selfResp, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{Creator: &selfCreator}))
	if err != nil {
		t.Fatalf("QueryDocuments creator self: %v", err)
	}
	assertStringSet(t, "creator self", queryIDs(selfResp.Msg), []string{"docs_ws_pub"})
	othersResp, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{Creator: &othersCreator}))
	if err != nil {
		t.Fatalf("QueryDocuments creator others: %v", err)
	}
	assertStringSet(t, "creator others", queryIDs(othersResp.Msg), []string{"docs_ws_bob_pub", "docs_ws_third"})

	sortTitle := knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_TITLE
	titleResp, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{SortBy: &sortTitle}))
	if err != nil {
		t.Fatalf("QueryDocuments sort title: %v", err)
	}
	if got := queryIDs(titleResp.Msg); len(got) != 3 || got[0] != "docs_ws_bob_pub" || got[1] != "docs_ws_pub" || got[2] != "docs_ws_third" {
		t.Fatalf("workspace title order = %v", got)
	}
	sortCreated := knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_CREATED_AT
	createdResp, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{SortBy: &sortCreated}))
	if err != nil {
		t.Fatalf("QueryDocuments sort createdAt: %v", err)
	}
	if got := queryIDs(createdResp.Msg); len(got) != 3 || got[0] != "docs_ws_pub" || got[1] != "docs_ws_third" || got[2] != "docs_ws_bob_pub" {
		t.Fatalf("workspace createdAt order = %v", got)
	}

	current0 := int32(0)
	pageSize2 := int32(2)
	page0, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		Current: &current0, PageSize: &pageSize2,
	}))
	if err != nil {
		t.Fatalf("QueryDocuments page 0: %v", err)
	}
	if got := queryIDs(page0.Msg); len(got) != 2 || got[0] != "docs_ws_pub" || got[1] != "docs_ws_bob_pub" || page0.Msg.GetTotal() != 3 {
		t.Fatalf("page 0 = %v total %d", got, page0.Msg.GetTotal())
	}
	current1 := int32(1)
	page1, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		Current: &current1, PageSize: &pageSize2,
	}))
	if err != nil {
		t.Fatalf("QueryDocuments page 1: %v", err)
	}
	if got := queryIDs(page1.Msg); len(got) != 1 || got[0] != "docs_ws_third" || page1.Msg.GetTotal() != 3 {
		t.Fatalf("page 1 = %v total %d", got, page1.Msg.GetTotal())
	}
	current2 := int32(2)
	page2, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{
		Current: &current2, PageSize: &pageSize2,
	}))
	if err != nil {
		t.Fatalf("QueryDocuments page 2: %v", err)
	}
	if len(page2.Msg.GetItems()) != 0 || page2.Msg.GetTotal() != 3 {
		t.Fatalf("page 2 = %v total %d", queryIDs(page2.Msg), page2.Msg.GetTotal())
	}

	// Scope isolation for QueryDocuments.
	alicePersonalSet := queryIDSet(defaultResp.Msg)
	for _, id := range []string{"docs_ws_pub", "docs_ws_bob_priv", "docs_bob_personal", "docs_ws2_pub"} {
		if alicePersonalSet[id] != nil {
			t.Fatalf("alice personal query leaked %s", id)
		}
	}
	bobWsResp, err := bobWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("QueryDocuments bob ws: %v", err)
	}
	assertStringSet(t, "bob ws", queryIDs(bobWsResp.Msg), []string{
		"docs_ws_pub", "docs_ws_bob_pub", "docs_ws_third", "docs_ws_bob_priv",
	})
	carolWsResp, err := carolWS2.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("QueryDocuments carol ws2: %v", err)
	}
	assertStringSet(t, "carol ws2", queryIDs(carolWsResp.Msg), []string{"docs_ws2_pub"})

	// --- GetFolderBreadcrumb ---

	leafResp, err := alicePersonal.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "leaf"}))
	if err != nil {
		t.Fatalf("GetFolderBreadcrumb leaf: %v", err)
	}
	items := leafResp.Msg.GetItems()
	if len(items) != 3 {
		t.Fatalf("leaf breadcrumb len = %d: %+v", len(items), items)
	}
	if items[0].GetId() != "docs_root" || items[0].GetName() != "Root" || items[0].GetSlug() != "root" ||
		items[1].GetId() != "docs_child" || items[1].GetName() != "child-file" || items[1].GetSlug() != "docs_child" ||
		items[2].GetId() != "docs_leaf" || items[2].GetName() != "Leaf" || items[2].GetSlug() != "leaf" {
		t.Fatalf("leaf breadcrumb = %+v", items)
	}

	// Folder URLs carry the id; legacy links still carry the slug.
	idResp, err := alicePersonal.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "docs_child"}))
	if err != nil {
		t.Fatalf("GetFolderBreadcrumb by id: %v", err)
	}
	if got := idResp.Msg.GetItems(); len(got) != 2 || got[0].GetId() != "docs_root" || got[1].GetId() != "docs_child" {
		t.Fatalf("breadcrumb by id = %+v", got)
	}

	// An invisible parent stops the chain (baseline findById returns nil).
	hiddenResp, err := alicePersonal.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "child-hidden"}))
	if err != nil {
		t.Fatalf("GetFolderBreadcrumb hidden parent: %v", err)
	}
	if got := hiddenResp.Msg.GetItems(); len(got) != 1 || got[0].GetId() != "docs_child_hidden" ||
		got[0].GetName() != "Child hidden" {
		t.Fatalf("breadcrumb hidden parent = %+v", got)
	}

	// Workspace visible public document resolves; personal slug invisible in
	// workspace scope.
	wsCrumb, err := aliceWS.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "ws-pub"}))
	if err != nil {
		t.Fatalf("GetFolderBreadcrumb workspace: %v", err)
	}
	if got := wsCrumb.Msg.GetItems(); len(got) != 1 || got[0].GetId() != "docs_ws_pub" || got[0].GetSlug() != "ws-pub" {
		t.Fatalf("workspace breadcrumb = %+v", got)
	}

	notFoundCases := []struct {
		name   string
		server testServer
		slug   string
	}{
		{"missing slug", alicePersonal, "missing-slug"},
		{"trashed doc", alicePersonal, "trashed-slug"},
		{"other personal doc", alicePersonal, "bob-personal-slug"},
		{"workspace doc from personal", alicePersonal, "ws-pub"},
		{"personal doc from workspace", aliceWS, "leaf"},
		{"cross workspace doc", aliceWS, "ws2-pub"},
		{"other private workspace doc", aliceWS, "bob-ws-priv"},
		{"ws2 doc from carol personal", carolPersonal, "ws2-pub"},
	}
	for _, tc := range notFoundCases {
		t.Run("breadcrumb/"+tc.name, func(t *testing.T) {
			_, err := tc.server.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: tc.slug}))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "document not found" {
				t.Fatalf("message = %q", connectErr.Message())
			}
		})
	}

	// Parameter validation over real Connect.
	tooBig := int32(101)
	if _, err := alicePersonal.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{PageSize: &tooBig})); err == nil {
		t.Fatal("expected invalid argument for pageSize > 100")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alicePersonal.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{})); err == nil {
		t.Fatal("expected invalid argument for empty slug")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
}

func TestDocumentQueryHandlerPGActorAndValidation(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx := context.Background()
	handler := api.NewKnowledgeBaseHandler(testDB)

	// Missing / anonymous actors are rejected before touching the DB.
	for _, tc := range []struct {
		name  string
		actor func(t *testing.T) *kernelActor
	}{
		{"missing", func(*testing.T) *kernelActor { return nil }},
		{"anonymous", func(t *testing.T) *kernelActor { return anonymousActor(t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startServer(t, handler, tc.actor(t))
			calls := map[string]func() error{
				"QueryDocuments": func() error {
					_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
					return err
				},
				"GetFolderBreadcrumb": func() error {
					_, err := server.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "root"}))
					return err
				},
				"SaveDocumentHistory": func() error {
					_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
						DocumentId: "docs_missing", EditorData: "{}",
						SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
					}))
					return err
				},
				"SnapshotPageVersion": func() error {
					_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
						DocumentId: "docs_missing",
						SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
					}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
					if connectErr.Message() != "authentication required" {
						t.Fatalf("message = %q", connectErr.Message())
					}
				})
			}
		})
	}

	server := startServer(t, handler, browserActor(t, "alice", ""))
	badCreator := knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_UNSPECIFIED
	badSort := knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_UNSPECIFIED
	negative := int32(-1)
	tooBig := int32(101)
	invalidCalls := map[string]func() error{
		"QueryDocuments creator": func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{Creator: &badCreator}))
			return err
		},
		"QueryDocuments sortBy": func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{SortBy: &badSort}))
			return err
		},
		"QueryDocuments pageSize": func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{PageSize: &tooBig}))
			return err
		},
		"QueryDocuments negative current": func() error {
			_, err := server.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{Current: &negative}))
			return err
		},
		"GetFolderBreadcrumb empty slug": func() error {
			_, err := server.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{}))
			return err
		},
		"SaveDocumentHistory missing documentId": func() error {
			_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				EditorData: "{}", SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			return err
		},
		"SaveDocumentHistory invalid json": func() error {
			_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: "docs_missing", EditorData: "{",
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			return err
		},
		"SaveDocumentHistory unspecified source": func() error {
			_, err := server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: "docs_missing", EditorData: "{}",
			}))
			return err
		},
		"SnapshotPageVersion missing documentId": func() error {
			_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			return err
		},
		"SnapshotPageVersion non-manual source": func() error {
			_, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
				DocumentId: "docs_missing",
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE,
			}))
			return err
		},
	}
	for name, call := range invalidCalls {
		t.Run("invalid/"+name, func(t *testing.T) {
			requireCode(t, call(), connect.CodeInvalidArgument)
		})
	}
}

type kernelActor = kernel.ActorContext

func TestDocumentHistoryWriteServicePG(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "carol", "dave", "eve"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")

	content := "current body"
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_personal", UserID: "alice", Visibility: "private", Title: "Personal",
		Content: &content, EditorData: validDocumentEditorData("head"),
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_trashed", UserID: "alice", Title: "Trashed",
		Content: &content, IsDeleted: &trashed,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_public", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		Title: "WS Public", Content: &content, EditorData: validDocumentEditorData("ws head"),
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_bob_private", UserID: "bob", WorkspaceID: "ws_1", Visibility: "private",
		Title: "Bob private", Content: &content,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws2_public", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		Title: "WS2 public", Content: &content,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	handler := api.NewKnowledgeBaseHandler(testDB)
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	bobPersonal := startServer(t, handler, browserActor(t, "bob", ""))
	carolPersonal := startServer(t, handler, browserActor(t, "carol", ""))
	carolWS2 := startServer(t, handler, browserActor(t, "carol", "ws_2"))

	// --- SaveDocumentHistory ---

	before := time.Now().Add(-time.Minute)
	manualResp, err := alicePersonal.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_personal",
		EditorData: writeValidEditorJSON,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory manual: %v", err)
	}
	if manualResp.Msg.GetHistoryId() == "" || !manualResp.Msg.GetSavedAt().IsValid() {
		t.Fatalf("manual save response = %+v", manualResp.Msg)
	}
	if savedAt := manualResp.Msg.GetSavedAt().AsTime(); savedAt.Before(before) || savedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("manual savedAt out of range: %v", savedAt)
	}

	var (
		rowID          string
		rowDocumentID  string
		rowUserID      string
		rowWorkspace   *string
		rowSaveSource  string
		rowSavedAt     time.Time
		rowEditorBytes []byte
	)
	if err := testDB.QueryRowContext(ctx, `SELECT id, document_id, user_id, workspace_id, save_source, saved_at, editor_data
		FROM document_histories WHERE id = $1`, manualResp.Msg.GetHistoryId()).Scan(
		&rowID, &rowDocumentID, &rowUserID, &rowWorkspace, &rowSaveSource, &rowSavedAt, &rowEditorBytes,
	); err != nil {
		t.Fatalf("load created history row: %v", err)
	}
	if rowID != manualResp.Msg.GetHistoryId() || rowDocumentID != "docs_personal" ||
		rowUserID != "alice" || rowWorkspace != nil || rowSaveSource != "manual" {
		t.Fatalf("history row = id=%q doc=%q user=%q ws=%v source=%q", rowID, rowDocumentID, rowUserID, rowWorkspace, rowSaveSource)
	}
	if delta := manualResp.Msg.GetSavedAt().AsTime().Sub(rowSavedAt); delta < -time.Millisecond || delta > time.Millisecond {
		t.Fatalf("savedAt delta = %v (resp %v row %v)", delta, manualResp.Msg.GetSavedAt().AsTime(), rowSavedAt)
	}
	var storedEditor map[string]any
	if err := json.Unmarshal(rowEditorBytes, &storedEditor); err != nil {
		t.Fatalf("decode stored editor_data: %v", err)
	}
	if root, ok := storedEditor["root"].(map[string]any); !ok || root["type"] != "root" {
		t.Fatalf("stored editor_data = %#v", storedEditor)
	}

	// Diff nodes are normalized to their origin content before storage.
	diffJSON := `{"root":{"type":"root","children":[` +
		`{"type":"diff","diffType":"add","children":[{"type":"text","text":"added"}]},` +
		`{"type":"paragraph","children":[{"type":"text","text":"kept"}]}]}}`
	diffResp, err := alicePersonal.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_personal",
		EditorData: diffJSON,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory diff nodes: %v", err)
	}
	var diffEditorBytes []byte
	if err := testDB.QueryRowContext(ctx, `SELECT editor_data FROM document_histories WHERE id = $1`,
		diffResp.Msg.GetHistoryId()).Scan(&diffEditorBytes); err != nil {
		t.Fatalf("load diff history editor_data: %v", err)
	}
	var diffEditor map[string]any
	if err := json.Unmarshal(diffEditorBytes, &diffEditor); err != nil {
		t.Fatalf("decode diff editor_data: %v", err)
	}
	diffChildren := diffEditor["root"].(map[string]any)["children"].([]any)
	if len(diffChildren) != 1 || diffChildren[0].(map[string]any)["type"] != "paragraph" {
		t.Fatalf("normalized diff children = %#v", diffChildren)
	}

	// Manual duplicates create distinct versions.
	manual2, err := alicePersonal.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_personal",
		EditorData: writeValidEditorJSON,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory manual duplicate: %v", err)
	}
	if manual2.Msg.GetHistoryId() == manualResp.Msg.GetHistoryId() {
		t.Fatal("manual duplicate reused history id")
	}

	// Autosave duplicates coalesce into the latest 10-minute bucket.
	auto1, err := alicePersonal.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_personal",
		EditorData: `{"root":{"type":"root","children":[{"type":"text","text":"first"}]}}`,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory autosave first: %v", err)
	}
	auto2, err := alicePersonal.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_personal",
		EditorData: `{"root":{"type":"root","children":[{"type":"text","text":"second"}]}}`,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory autosave second: %v", err)
	}
	if auto1.Msg.GetHistoryId() != auto2.Msg.GetHistoryId() {
		t.Fatalf("autosave did not coalesce: %q vs %q", auto1.Msg.GetHistoryId(), auto2.Msg.GetHistoryId())
	}
	if count := writeCount(t, `SELECT count(*) FROM document_histories
		WHERE document_id = 'docs_personal' AND save_source = 'autosave'`); count != 1 {
		t.Fatalf("autosave row count = %d, want 1", count)
	}
	var autoEditorBytes []byte
	if err := testDB.QueryRowContext(ctx, `SELECT editor_data FROM document_histories WHERE id = $1`,
		auto2.Msg.GetHistoryId()).Scan(&autoEditorBytes); err != nil {
		t.Fatalf("load autosave editor_data: %v", err)
	}
	var autoEditor map[string]any
	if err := json.Unmarshal(autoEditorBytes, &autoEditor); err != nil {
		t.Fatalf("decode autosave editor_data: %v", err)
	}
	autoChildren := autoEditor["root"].(map[string]any)["children"].([]any)
	if len(autoChildren) != 1 || autoChildren[0].(map[string]any)["text"] != "second" {
		t.Fatalf("autosave latest editor_data = %#v", autoEditor)
	}

	// Other save sources insert their own rows.
	for _, src := range []knowledgev1.DocumentHistorySaveSource{
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE,
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM,
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_LLM_CALL,
	} {
		if _, err := alicePersonal.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
			DocumentId: "docs_personal", EditorData: "{}", SaveSource: src,
		})); err != nil {
			t.Fatalf("SaveDocumentHistory source %s: %v", src, err)
		}
	}

	// Workspace save: bob (member) can save a history version for alice's
	// public workspace document; the row carries workspace scope and bob's id.
	bobSave, err := bobWS.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_ws_public",
		EditorData: writeValidEditorJSON,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE,
	}))
	if err != nil {
		t.Fatalf("SaveDocumentHistory workspace bob: %v", err)
	}
	var wsUser, wsSource string
	var wsWorkspace *string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id, workspace_id, save_source
		FROM document_histories WHERE id = $1`, bobSave.Msg.GetHistoryId()).Scan(
		&wsUser, &wsWorkspace, &wsSource,
	); err != nil {
		t.Fatalf("load workspace history row: %v", err)
	}
	if wsUser != "bob" || wsWorkspace == nil || *wsWorkspace != "ws_1" || wsSource != "restore" {
		t.Fatalf("workspace history row = user=%q ws=%v source=%q", wsUser, wsWorkspace, wsSource)
	}
	if _, err := aliceWS.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_ws_public",
		EditorData: "{}",
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM,
	})); err != nil {
		t.Fatalf("SaveDocumentHistory workspace alice: %v", err)
	}

	// Scope isolation and missing/trashed documents -> NotFound.
	scopeCases := []struct {
		name        string
		server      testServer
		docID       string
		wantCode    connect.Code
		wantMessage string
	}{
		{"bob personal cannot save alice personal", bobPersonal, "docs_personal", connect.CodeNotFound, "document not found"},
		{"alice ws cannot save own personal", aliceWS, "docs_personal", connect.CodeNotFound, "document not found"},
		{"alice ws cannot save bob private", aliceWS, "docs_ws_bob_private", connect.CodePermissionDenied, "You do not have permission to view this document"},
		{"alice ws cannot save ws2 public", aliceWS, "docs_ws2_public", connect.CodeNotFound, "document not found"},
		{"carol personal cannot save ws1 public", carolPersonal, "docs_ws_public", connect.CodeNotFound, "document not found"},
		{"carol ws2 cannot save ws1 public", carolWS2, "docs_ws_public", connect.CodeNotFound, "document not found"},
		{"trashed doc", alicePersonal, "docs_trashed", connect.CodeNotFound, "document not found"},
		{"missing doc", alicePersonal, "docs_missing", connect.CodeNotFound, "document not found"},
	}
	for _, tc := range scopeCases {
		t.Run("save/"+tc.name, func(t *testing.T) {
			_, err := tc.server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: tc.docID,
				EditorData: "{}",
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			connectErr := requireCode(t, err, tc.wantCode)
			if connectErr.Message() != tc.wantMessage {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.wantMessage)
			}
		})
	}

	// --- SnapshotPageVersion ---

	historyCountBefore := writeCount(t, `SELECT count(*) FROM document_histories`)
	manualSource := knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL

	// Personal owner returns recorded=false and writes no history row.
	personalSnap, err := alicePersonal.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_personal", SaveSource: manualSource,
	}))
	if err != nil {
		t.Fatalf("SnapshotPageVersion personal: %v", err)
	}
	if personalSnap.Msg.GetRecorded() {
		t.Fatal("personal snapshot recorded = true, want false (no live room)")
	}

	// Workspace owner and member with default edit access.
	for name, server := range map[string]testServer{"alice owner": aliceWS, "bob member": bobWS} {
		snap, err := server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
			DocumentId: "docs_ws_public", SaveSource: manualSource,
		}))
		if err != nil {
			t.Fatalf("SnapshotPageVersion %s: %v", name, err)
		}
		if snap.Msg.GetRecorded() {
			t.Fatalf("SnapshotPageVersion %s recorded = true", name)
		}
	}

	// Workspace-wide general access view denies bob edit, even though the
	// document is visible; a collaborator edit grant lifts it back to allowed.
	writeInsertPermission(t, "ws_1", "document", "docs_ws_public", "view", "", "alice")
	if _, err := bobWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_public", SaveSource: manualSource,
	})); err == nil {
		t.Fatal("bob snapshot succeeded with view-only general access")
	} else {
		connectErr := requireCode(t, err, connect.CodePermissionDenied)
		if connectErr.Message() != "No permission to edit this page" {
			t.Fatalf("permission denied message = %q", connectErr.Message())
		}
	}
	// The creator still has edit access despite the general view row.
	if _, err := aliceWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_public", SaveSource: manualSource,
	})); err != nil {
		t.Fatalf("creator snapshot with general view: %v", err)
	}
	writeInsertPermission(t, "ws_1", "document", "docs_ws_public", "edit", "bob", "alice")
	if snap, err := bobWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_public", SaveSource: manualSource,
	})); err != nil {
		t.Fatalf("SnapshotPageVersion bob collaborator edit: %v", err)
	} else if snap.Msg.GetRecorded() {
		t.Fatal("bob collaborator snapshot recorded = true")
	}

	// Viewer role lacks document:update capability -> PermissionDenied.
	daveWS := startServer(t, handler, browserActor(t, "dave", "ws_1"))
	if _, err := daveWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_public", SaveSource: manualSource,
	})); err == nil {
		t.Fatal("viewer snapshot succeeded")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// A caller acting in the workspace scope without an active workspace
	// membership is not allowed to edit a visible public workspace page.
	eveWS := startServer(t, handler, browserActor(t, "eve", "ws_1"))
	if _, err := eveWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_public", SaveSource: manualSource,
	})); err == nil {
		t.Fatal("non-member snapshot succeeded")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Own private workspace page is editable by its owner; another member gets
	// NotFound because the document is outside their read scope.
	if snap, err := bobWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_bob_private", SaveSource: manualSource,
	})); err != nil {
		t.Fatalf("SnapshotPageVersion bob private: %v", err)
	} else if snap.Msg.GetRecorded() {
		t.Fatal("bob private snapshot recorded = true")
	}
	if _, err := aliceWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
		DocumentId: "docs_ws_bob_private", SaveSource: manualSource,
	})); err == nil {
		t.Fatal("alice snapshot of bob private succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Scope isolation / missing / trashed -> NotFound.
	snapshotNotFound := []struct {
		name   string
		server testServer
		docID  string
	}{
		{"alice ws cross workspace", aliceWS, "docs_ws2_public"},
		{"alice ws personal doc", aliceWS, "docs_personal"},
		{"carol personal workspace doc", carolPersonal, "docs_ws_public"},
		{"trashed doc", alicePersonal, "docs_trashed"},
		{"missing doc", alicePersonal, "docs_missing"},
	}
	for _, tc := range snapshotNotFound {
		t.Run("snapshot/"+tc.name, func(t *testing.T) {
			_, err := tc.server.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
				DocumentId: tc.docID, SaveSource: manualSource,
			}))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "document not found" {
				t.Fatalf("message = %q", connectErr.Message())
			}
		})
	}

	if historyCountAfter := writeCount(t, `SELECT count(*) FROM document_histories`); historyCountAfter != historyCountBefore {
		t.Fatalf("SnapshotPageVersion wrote history rows: %d -> %d", historyCountBefore, historyCountAfter)
	}
}
