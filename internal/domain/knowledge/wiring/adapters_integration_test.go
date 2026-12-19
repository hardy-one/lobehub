package wiring_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func TestLookupAndResourceMetaAdaptersWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertFolder(t, "docs_parent", "alice", "", "", "", "public", "parent-slug")
	childContent := "child"
	insertDocument(t, documentFixture{
		ID:         "docs_child",
		UserID:     "alice",
		ParentID:   "docs_parent",
		FileType:   core.CustomDocumentFileType,
		Title:      "Child",
		Content:    &childContent,
		Slug:       "child-slug",
		Visibility: "public",
		Metadata:   map[string]any{"origin": "fixture"},
		EditorData: map[string]any{
			"root": map[string]any{"type": "root", "children": []any{}},
		},
	})
	deletedContent := "deleted"
	insertDocument(t, documentFixture{
		ID:         "docs_deleted",
		UserID:     "alice",
		FileType:   core.CustomDocumentFileType,
		Title:      "Deleted",
		Content:    &deletedContent,
		Slug:       "deleted-slug",
		Visibility: "public",
		IsDeleted:  boolPtr(true),
	})
	bobContent := "bob personal"
	insertDocument(t, documentFixture{
		ID:         "docs_bob",
		UserID:     "bob",
		FileType:   core.CustomDocumentFileType,
		Title:      "Bob",
		Content:    &bobContent,
		Slug:       "bob-slug",
		Visibility: "public",
	})
	publicContent := "workspace public"
	insertDocument(t, documentFixture{
		ID:          "docs_ws_public",
		UserID:      "bob",
		WorkspaceID: "ws_1",
		FileType:    core.CustomDocumentFileType,
		Title:       "Workspace Public",
		Content:     &publicContent,
		Slug:        "ws-public-slug",
		Visibility:  "public",
	})
	privateBobContent := "bob private"
	insertDocument(t, documentFixture{
		ID:          "docs_ws_private_bob",
		UserID:      "bob",
		WorkspaceID: "ws_1",
		FileType:    core.CustomDocumentFileType,
		Title:       "Bob Private",
		Content:     &privateBobContent,
		Visibility:  "private",
	})
	privateAliceContent := "alice private"
	insertDocument(t, documentFixture{
		ID:          "docs_ws_private_alice",
		UserID:      "alice",
		WorkspaceID: "ws_1",
		FileType:    core.CustomDocumentFileType,
		Title:       "Alice Private",
		Content:     &privateAliceContent,
		Visibility:  "private",
	})
	ws2Content := "workspace two"
	insertDocument(t, documentFixture{
		ID:          "docs_ws2",
		UserID:      "carol",
		WorkspaceID: "ws_2",
		FileType:    core.CustomDocumentFileType,
		Title:       "Workspace Two",
		Content:     &ws2Content,
		Slug:        "ws2-slug",
		Visibility:  "public",
	})

	ctx := testContext(t)
	alicePersonal := app.Actor{UserID: "alice"}
	aliceWorkspace := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}

	t.Run("personal lookup maps fields and filters scope and trash", func(t *testing.T) {
		lookup := wiring.NewDocumentLookup(testDB, alicePersonal)

		parent, err := lookup.FindByID(ctx, "docs_parent")
		requireNoError(t, err)
		if parent == nil {
			t.Fatal("FindByID(docs_parent) = nil")
		}
		if parent.ID != "docs_parent" || parent.ParentID != "" ||
			parent.FileID != "" || parent.KnowledgeBaseID != "" {
			t.Fatalf("parent mapping = %+v", parent)
		}
		if parent.FileType != core.CustomFolderFileType ||
			parent.Title != "docs_parent" ||
			parent.Visibility != "public" {
			t.Fatalf("parent fields = %+v", parent)
		}

		child, err := lookup.FindByID(ctx, "docs_child")
		requireNoError(t, err)
		if child == nil || child.ParentID != "docs_parent" {
			t.Fatalf("child = %+v", child)
		}

		for _, hiddenID := range []string{
			"docs_deleted", "docs_bob", "docs_ws_public", "docs_ws2", "docs_missing",
		} {
			rec, err := lookup.FindByID(ctx, hiddenID)
			requireNoError(t, err)
			if rec != nil {
				t.Fatalf("FindByID(%q) = %+v, want nil", hiddenID, rec)
			}
		}

		bySlug, err := lookup.FindBySlug(ctx, "child-slug")
		requireNoError(t, err)
		if bySlug == nil || bySlug.ID != "docs_child" ||
			bySlug.Content == nil || *bySlug.Content != childContent {
			t.Fatalf("FindBySlug(child-slug) = %+v", bySlug)
		}
		if _, ok := bySlug.EditorData.(map[string]any)["root"]; !ok {
			t.Fatalf("bySlug.EditorData = %#v", bySlug.EditorData)
		}
		for _, hiddenSlug := range []string{"deleted-slug", "bob-slug", "ws-public-slug", "missing"} {
			rec, err := lookup.FindBySlug(ctx, hiddenSlug)
			requireNoError(t, err)
			if rec != nil {
				t.Fatalf("FindBySlug(%q) = %+v, want nil", hiddenSlug, rec)
			}
		}

		checks := []struct {
			ancestor string
			node     string
			want     bool
		}{
			{"docs_parent", "docs_child", true},
			{"docs_child", "docs_child", true},
			{"docs_child", "docs_parent", false},
			{"docs_parent", "docs_missing", false},
		}
		for _, check := range checks {
			got, err := lookup.IsAncestorOf(ctx, check.ancestor, check.node)
			requireNoError(t, err)
			if got != check.want {
				t.Fatalf("IsAncestorOf(%q, %q) = %v, want %v",
					check.ancestor, check.node, got, check.want)
			}
		}
	})

	t.Run("workspace lookup isolates users workspaces and private rows", func(t *testing.T) {
		lookup := wiring.NewDocumentLookup(testDB, aliceWorkspace)

		for _, visibleID := range []string{"docs_ws_public", "docs_ws_private_alice"} {
			rec, err := lookup.FindByID(ctx, visibleID)
			requireNoError(t, err)
			if rec == nil || rec.ID != visibleID {
				t.Fatalf("FindByID(%q) = %+v, want visible", visibleID, rec)
			}
		}
		for _, hiddenID := range []string{
			"docs_ws_private_bob", "docs_ws2", "docs_parent", "docs_bob",
		} {
			rec, err := lookup.FindByID(ctx, hiddenID)
			requireNoError(t, err)
			if rec != nil {
				t.Fatalf("FindByID(%q) = %+v, want nil", hiddenID, rec)
			}
		}
		rec, err := lookup.FindBySlug(ctx, "ws-public-slug")
		requireNoError(t, err)
		if rec == nil || rec.ID != "docs_ws_public" {
			t.Fatalf("FindBySlug(ws-public-slug) = %+v", rec)
		}
		rec, err = lookup.FindBySlug(ctx, "ws2-slug")
		requireNoError(t, err)
		if rec != nil {
			t.Fatalf("FindBySlug(ws2-slug) = %+v, want nil", rec)
		}

		publicAgent := wiring.NewDocumentLookup(
			testDB,
			aliceWorkspace,
			store.CallerAgentVisibilityPublic,
		)
		rec, err = publicAgent.FindByID(ctx, "docs_ws_private_alice")
		requireNoError(t, err)
		if rec != nil {
			t.Fatalf("public-agent FindByID(private) = %+v, want nil", rec)
		}
		rec, err = publicAgent.FindByID(ctx, "docs_ws_public")
		requireNoError(t, err)
		if rec == nil {
			t.Fatal("public-agent FindByID(public) = nil")
		}
	})

	t.Run("resource meta reader returns scoped metadata", func(t *testing.T) {
		workspaceReader := wiring.NewResourceMetaReader(testDB, aliceWorkspace)
		cases := []struct {
			id   string
			want *app.ResourceMeta
		}{
			{"docs_ws_public", &app.ResourceMeta{UserID: "bob", Visibility: "public", WorkspaceID: "ws_1"}},
			{"docs_ws_private_alice", &app.ResourceMeta{UserID: "alice", Visibility: "private", WorkspaceID: "ws_1"}},
			{"docs_ws_private_bob", nil},
			{"docs_ws2", nil},
			{"docs_missing", nil},
		}
		for _, tc := range cases {
			got, err := workspaceReader.GetResourceMeta(
				ctx, app.ResourceTypeDocument, tc.id,
			)
			requireNoError(t, err)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("GetResourceMeta(%q) = %+v, want nil", tc.id, got)
				}
				continue
			}
			if got == nil || *got != *tc.want {
				t.Fatalf("GetResourceMeta(%q) = %+v, want %+v", tc.id, got, tc.want)
			}
		}

		personalReader := wiring.NewResourceMetaReader(testDB, alicePersonal)
		meta, err := personalReader.GetResourceMeta(ctx, app.ResourceTypeDocument, "docs_parent")
		requireNoError(t, err)
		if meta == nil || *meta != (app.ResourceMeta{
			UserID: "alice", Visibility: "public", WorkspaceID: "",
		}) {
			t.Fatalf("personal meta = %+v", meta)
		}
		for _, hiddenID := range []string{"docs_deleted", "docs_bob"} {
			meta, err := personalReader.GetResourceMeta(ctx, app.ResourceTypeDocument, hiddenID)
			requireNoError(t, err)
			if meta != nil {
				t.Fatalf("personal meta(%q) = %+v, want nil", hiddenID, meta)
			}
		}
		meta, err = workspaceReader.GetResourceMeta(
			ctx, app.ResourceTypeKnowledgeBase, "docs_ws_public",
		)
		requireNoError(t, err)
		if meta != nil {
			t.Fatalf("unsupported resource type meta = %+v, want nil", meta)
		}
	})

	t.Run("nil databases receivers empty inputs and canceled contexts", func(t *testing.T) {
		lookup := wiring.NewDocumentLookup(testDB, alicePersonal)

		emptyID, err := lookup.FindByID(ctx, "")
		requireNoError(t, err)
		if emptyID != nil {
			t.Fatalf("FindByID(empty) = %+v, want nil", emptyID)
		}
		emptySlug, err := lookup.FindBySlug(ctx, "")
		requireNoError(t, err)
		if emptySlug != nil {
			t.Fatalf("FindBySlug(empty) = %+v, want nil", emptySlug)
		}
		ancestor, err := lookup.IsAncestorOf(ctx, "", "")
		requireNoError(t, err)
		if ancestor {
			t.Fatal("IsAncestorOf(empty, empty) = true, want false")
		}

		nilCtxRec, err := lookup.FindByID(nil, "docs_parent")
		requireNoError(t, err)
		if nilCtxRec == nil {
			t.Fatal("FindByID(nil context) = nil")
		}
		reader := wiring.NewResourceMetaReader(testDB, alicePersonal)
		emptyMeta, err := reader.GetResourceMeta(ctx, app.ResourceTypeDocument, "")
		requireNoError(t, err)
		if emptyMeta != nil {
			t.Fatalf("GetResourceMeta(empty) = %+v, want nil", emptyMeta)
		}
		nilCtxMeta, err := reader.GetResourceMeta(nil, app.ResourceTypeDocument, "docs_parent")
		requireNoError(t, err)
		if nilCtxMeta == nil {
			t.Fatal("GetResourceMeta(nil context) = nil")
		}

		var nilLookup *wiring.DocumentLookup
		if _, err := nilLookup.FindByID(ctx, "docs_parent"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil lookup FindByID error = %v", err)
		}
		if _, err := nilLookup.FindBySlug(ctx, "parent-slug"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil lookup FindBySlug error = %v", err)
		}
		if _, err := nilLookup.IsAncestorOf(ctx, "a", "b"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil lookup IsAncestorOf error = %v", err)
		}

		var nilWriter *wiring.DocumentWriter
		if _, err := nilWriter.CreateDocument(ctx, app.CreateDocumentParams{}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil writer error = %v", err)
		}
		var nilRoomWriter *wiring.RoomWriter
		if _, err := nilRoomWriter.UpdateDocumentThroughRoom(
			ctx, "docs_parent", app.UpdateDocumentParams{}, alicePersonal,
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil room writer error = %v", err)
		}
		var nilMeta *wiring.ResourceMetaReader
		if _, err := nilMeta.GetResourceMeta(
			ctx, app.ResourceTypeDocument, "docs_parent",
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil meta reader error = %v", err)
		}

		if _, err := wiring.NewDocumentLookup(nil, alicePersonal).
			FindByID(ctx, "docs_parent"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil-db lookup error = %v", err)
		}
		if _, err := wiring.NewDocumentLookup(nil, alicePersonal).
			FindBySlug(ctx, "parent-slug"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil-db lookup slug error = %v", err)
		}
		if _, err := wiring.NewDocumentLookup(nil, alicePersonal).
			IsAncestorOf(ctx, "a", "b"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil-db lookup ancestor error = %v", err)
		}
		if _, err := wiring.NewResourceMetaReader(nil, alicePersonal).
			GetResourceMeta(ctx, app.ResourceTypeDocument, "docs_parent"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil-db meta reader error = %v", err)
		}
		if _, err := wiring.NewDocumentWriter(nil, alicePersonal).
			CreateDocument(ctx, app.CreateDocumentParams{Title: "x"}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil-db writer error = %v", err)
		}
		if _, err := wiring.NewRoomWriter(nil, alicePersonal).
			UpdateDocumentThroughRoom(
				ctx, "docs_parent", app.UpdateDocumentParams{}, alicePersonal,
			); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil-db room writer error = %v", err)
		}

		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := lookup.FindByID(canceled, "docs_parent"); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled FindByID error = %v", err)
		}
		if _, err := lookup.FindBySlug(canceled, "parent-slug"); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled FindBySlug error = %v", err)
		}
		if _, err := lookup.IsAncestorOf(
			canceled, "docs_parent", "docs_child",
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled IsAncestorOf error = %v", err)
		}
		if _, err := reader.GetResourceMeta(
			canceled, app.ResourceTypeDocument, "docs_parent",
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled GetResourceMeta error = %v", err)
		}
		countBefore := countDocuments(t)
		if _, err := wiring.NewDocumentWriter(testDB, alicePersonal).CreateDocument(
			canceled,
			app.CreateDocumentParams{Content: ptr("canceled"), Title: "Canceled"},
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled CreateDocument error = %v", err)
		}
		if countAfter := countDocuments(t); countAfter != countBefore {
			t.Fatalf("document count = %d, want %d", countAfter, countBefore)
		}
		beforeParent := loadDocumentRow(t, "docs_parent")
		_, err = wiring.NewRoomWriter(testDB, alicePersonal).UpdateDocumentThroughRoom(
			canceled,
			"docs_parent",
			app.UpdateDocumentParams{Title: ptr("Canceled Update")},
			alicePersonal,
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled UpdateDocumentThroughRoom error = %v", err)
		}
		afterParent := loadDocumentRow(t, "docs_parent")
		requireStringValue(t, afterParent.Title, beforeParent.Title.String)
		if !afterParent.UpdatedAt.Equal(beforeParent.UpdatedAt) {
			t.Fatalf("updated_at changed on canceled update")
		}
	})
}

func TestRoomWriterClearsEditorDataForHTMLDocuments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	htmlContent := "<p>old</p>"
	insertDocument(t, documentFixture{
		ID:         "docs_html",
		UserID:     "alice",
		FileType:   core.HTMLDocumentFileType,
		Title:      "HTML Page",
		Content:    &htmlContent,
		Visibility: "public",
		EditorData: map[string]any{
			"root": map[string]any{"type": "root", "children": []any{}},
		},
	})

	actor := app.Actor{UserID: "alice"}
	ctx := testContext(t)
	newContent := "<p>new</p>"
	result, err := wiring.NewRoomWriter(testDB, actor).UpdateDocumentThroughRoom(
		ctx,
		"docs_html",
		app.UpdateDocumentParams{
			Content: &newContent,
			EditorData: map[string]any{
				"root": map[string]any{"type": "root", "children": []any{}},
			},
		},
		actor,
	)
	requireNoError(t, err)
	if result.UpdatedAt.IsZero() || result.SavedAt == nil || !result.SavedAt.Equal(result.UpdatedAt) {
		t.Fatalf("result timestamps = %+v", result)
	}
	row := loadDocumentRow(t, "docs_html")
	if row == nil {
		t.Fatal("HTML document disappeared")
	}
	requireStringValue(t, row.Content, newContent)
	if len(row.EditorData) != 0 {
		t.Fatalf("editor_data = %s, want SQL NULL", row.EditorData)
	}
	if row.TotalCharCount != 10 || row.TotalLineCount != 1 {
		t.Fatalf("counts = %d/%d, want 10/1", row.TotalCharCount, row.TotalLineCount)
	}
}
