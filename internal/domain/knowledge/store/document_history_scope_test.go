package store_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentHistoryPersonalScopeCreateGetList(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	headEditorData := validHeadEditorData("head")
	documentUpdatedAt := time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC)
	insertDocument(t, documentFixture{
		ID:         "doc_alice",
		UserID:     "alice",
		EditorData: headEditorData,
		UpdatedAt:  &documentUpdatedAt,
	})
	insertDocument(t, documentFixture{ID: "doc_alice_other", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "doc_bob", UserID: "bob"})

	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	bob := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "bob"})
	ctx := testContext(t)

	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	first, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(1)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			AgentID:     historyStringPtr("agt_1"),
			EditorIDs:   []string{"alice"},
			OperationID: historyStringPtr("op_1"),
		},
	})
	if err != nil {
		t.Fatalf("CreateHistory(first): %v", err)
	}
	if len(first.ID) != 18 || strings.Trim(first.ID, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		t.Fatalf("generated id = %q, want 18-char nanoid", first.ID)
	}
	if !first.SavedAt.Equal(base) {
		t.Fatalf("SavedAt = %v, want %v", first.SavedAt, base)
	}

	rawFirst := queryDocumentHistoryRaw(t, first.ID)
	if rawFirst.UserID != "alice" || rawFirst.WorkspaceID.Valid {
		t.Fatalf("raw ownership = user %q workspace %+v, want alice/NULL", rawFirst.UserID, rawFirst.WorkspaceID)
	}
	if rawFirst.DocumentID != "doc_alice" || rawFirst.SaveSource != "manual" {
		t.Fatalf("raw document/source = %q/%q", rawFirst.DocumentID, rawFirst.SaveSource)
	}
	if !reflect.DeepEqual(rawHistoryEditorData(t, rawFirst), map[string]any{"v": float64(1)}) {
		t.Fatalf("raw editor_data = %s, want {\"v\": 1}", rawFirst.EditorData)
	}
	if ids := rawHistoryEditorIDs(t, rawFirst); !reflect.DeepEqual(ids, []string{"alice"}) {
		t.Fatalf("raw editor_ids = %v, want [alice]", ids)
	}
	if !rawFirst.OperationID.Valid || rawFirst.OperationID.String != "op_1" ||
		!rawFirst.AgentID.Valid || rawFirst.AgentID.String != "agt_1" {
		t.Fatalf("raw operation/agent = %+v/%+v", rawFirst.OperationID, rawFirst.AgentID)
	}
	if !rawFirst.SavedAt.Equal(base) {
		t.Fatalf("raw saved_at = %v, want %v", rawFirst.SavedAt, base)
	}

	second, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(2)},
		SaveSource: store.DocumentHistorySaveSourceAutosave,
		SavedAt:    base.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateHistory(second): %v", err)
	}
	third, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(3)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateHistory(third): %v", err)
	}

	head, err := alice.GetHistory(ctx, "doc_alice", "head")
	if err != nil {
		t.Fatalf("GetHistory(head): %v", err)
	}
	if head.ID != "head" || !head.IsCurrent || head.SaveSource != store.DocumentHistorySaveSourceSystem {
		t.Fatalf("unexpected head: %+v", head)
	}
	if !head.SavedAt.Equal(documentUpdatedAt) || !reflect.DeepEqual(head.EditorData, headEditorData) {
		t.Fatalf("head savedAt/editorData = %v/%#v", head.SavedAt, head.EditorData)
	}

	got, err := alice.GetHistory(ctx, "doc_alice", second.ID)
	if err != nil {
		t.Fatalf("GetHistory(second): %v", err)
	}
	if got.ID != second.ID || got.IsCurrent || got.SaveSource != store.DocumentHistorySaveSourceAutosave {
		t.Fatalf("unexpected GetHistory item: %+v", got)
	}
	if !reflect.DeepEqual(got.EditorData, map[string]any{"v": float64(2)}) || !got.SavedAt.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("unexpected GetHistory data: %+v", got)
	}

	latest, err := alice.GetLatestHistory(ctx, "doc_alice")
	if err != nil {
		t.Fatalf("GetLatestHistory: %v", err)
	}
	if latest == nil || latest.ID != third.ID || latest.UserID != "alice" ||
		latest.WorkspaceID != nil || latest.EditorIDs != nil ||
		latest.OperationID != nil || latest.AgentID != nil {
		t.Fatalf("unexpected latest record: %+v", latest)
	}

	list, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{DocumentID: "doc_alice"})
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	wantIDs := []string{"head", third.ID, second.ID, first.ID}
	if !reflect.DeepEqual(historyIDs(list.Items), wantIDs) {
		t.Fatalf("list ids = %v, want %v", historyIDs(list.Items), wantIDs)
	}
	if list.Items[0].SaveSource != store.DocumentHistorySaveSourceSystem ||
		!list.Items[0].SavedAt.Equal(documentUpdatedAt) ||
		list.Items[0].UserID != "alice" {
		t.Fatalf("unexpected head list item: %+v", list.Items[0])
	}
	if list.NextBeforeID != nil || list.NextBeforeSavedAt != nil {
		t.Fatalf("unexpected cursor on short list: %v/%v", list.NextBeforeID, list.NextBeforeSavedAt)
	}
	if list.Items[1].ID != third.ID || list.Items[1].EditorIDs != nil || list.Items[1].AgentID != nil {
		t.Fatalf("unexpected newest item: %+v", list.Items[1])
	}
	if !reflect.DeepEqual(list.Items[3].EditorIDs, []string{"alice"}) ||
		list.Items[3].AgentID == nil || *list.Items[3].AgentID != "agt_1" {
		t.Fatalf("unexpected attribution item: %+v", list.Items[3])
	}

	withoutHead, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID:     "doc_alice",
		IncludeCurrent: historyBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("ListHistory(includeCurrent=false): %v", err)
	}
	if !reflect.DeepEqual(historyIDs(withoutHead.Items), []string{third.ID, second.ID, first.ID}) {
		t.Fatalf("list without head ids = %v", historyIDs(withoutHead.Items))
	}

	// Cross-user and cross-document isolation.
	if _, err := bob.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(9)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(20 * time.Minute),
	}); err == nil {
		t.Fatal("bob CreateHistory on alice document succeeded")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
	if _, err := bob.GetHistory(ctx, "doc_alice", first.ID); err == nil {
		t.Fatal("bob GetHistory on alice document succeeded")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
	bobList, err := bob.ListHistory(ctx, store.ListDocumentHistoryInput{DocumentID: "doc_alice"})
	if err != nil {
		t.Fatalf("bob ListHistory: %v", err)
	}
	if bobList.Items == nil || len(bobList.Items) != 0 || bobList.NextBeforeID != nil {
		t.Fatalf("bob ListHistory = %+v, want empty slice without cursor", bobList)
	}
	if rec, err := bob.GetLatestHistory(ctx, "doc_alice"); err != nil || rec != nil {
		t.Fatalf("bob GetLatestHistory = %+v, %v; want nil, nil", rec, err)
	}

	if _, err := alice.GetHistory(ctx, "doc_alice_other", first.ID); err == nil {
		t.Fatal("cross-document GetHistory succeeded")
	} else {
		requireHistoryError(t, err, store.ErrHistoryNotFound)
	}
	if _, err := alice.GetHistory(ctx, "doc_alice", "missing_history"); err == nil {
		t.Fatal("missing-history GetHistory succeeded")
	} else {
		requireHistoryError(t, err, store.ErrHistoryNotFound)
	}
	if _, err := alice.GetHistory(ctx, "doc_missing", "head"); err == nil {
		t.Fatal("missing-document GetHistory succeeded")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}

	// A visible document with no history still returns head on list/get and
	// no latest row.
	noHistoryList, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{DocumentID: "doc_alice_other"})
	if err != nil {
		t.Fatalf("ListHistory(no history): %v", err)
	}
	if !reflect.DeepEqual(historyIDs(noHistoryList.Items), []string{"head"}) ||
		noHistoryList.NextBeforeID != nil || noHistoryList.NextBeforeSavedAt != nil {
		t.Fatalf("no-history list = %+v, want [head] without cursor", noHistoryList)
	}
	noHistoryHead, err := alice.GetHistory(ctx, "doc_alice_other", "head")
	if err != nil {
		t.Fatalf("GetHistory(no history, head): %v", err)
	}
	if noHistoryHead.ID != "head" || !noHistoryHead.IsCurrent || noHistoryHead.EditorData != nil {
		t.Fatalf("no-history head = %+v, want head with nil editorData", noHistoryHead)
	}
	if rec, err := alice.GetLatestHistory(ctx, "doc_alice_other"); err != nil || rec != nil {
		t.Fatalf("GetLatestHistory(no history) = %+v, %v; want nil, nil", rec, err)
	}
}

func historyBoolPtr(value bool) *bool {
	return &value
}

func TestDocumentHistoryWorkspaceScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertDocument(t, documentFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})
	insertDocument(t, documentFixture{ID: "alice_personal", UserID: "alice"})

	ws1Alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	ws1Bob := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	ws2Carol := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})
	personalAlice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "alice",
	})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	create := func(s *store.DocumentHistoryStore, documentID string, editorData any, editorIDs []string) string {
		t.Helper()
		result, err := s.CreateHistory(ctx, store.CreateDocumentHistoryInput{
			DocumentID: documentID,
			EditorData: editorData,
			SaveSource: store.DocumentHistorySaveSourceManual,
			SavedAt:    base,
			DocumentHistoryAttribution: store.DocumentHistoryAttribution{
				EditorIDs: editorIDs,
			},
		})
		if err != nil {
			t.Fatalf("CreateHistory(%s): %v", documentID, err)
		}
		return result.ID
	}

	alicePublic := create(ws1Alice, "ws1_alice_public", map[string]any{"v": "alice-public"}, []string{"alice"})
	alicePrivate := create(ws1Alice, "ws1_alice_private", map[string]any{"v": "alice-private"}, []string{"alice"})
	bobPublic := create(ws1Bob, "ws1_bob_public", map[string]any{"v": "bob-public"}, []string{"bob"})
	carolWs2 := create(ws2Carol, "ws2_carol_public", map[string]any{"v": "carol-ws2"}, []string{"carol"})
	alicePersonal := create(personalAlice, "alice_personal", map[string]any{"v": "alice-personal"}, []string{"alice"})

	rawWorkspace := queryDocumentHistoryRaw(t, alicePublic)
	if !rawWorkspace.WorkspaceID.Valid || rawWorkspace.WorkspaceID.String != "ws_1" {
		t.Fatalf("workspace row workspace_id = %+v, want ws_1", rawWorkspace.WorkspaceID)
	}
	rawPersonal := queryDocumentHistoryRaw(t, alicePersonal)
	if rawPersonal.WorkspaceID.Valid {
		t.Fatalf("personal row workspace_id = %+v, want NULL", rawPersonal.WorkspaceID)
	}

	// Workspace members see history of public documents, including rows
	// authored by another member.
	if _, err := ws1Bob.GetHistory(ctx, "ws1_alice_public", alicePublic); err != nil {
		t.Fatalf("ws1 bob GetHistory on alice public document: %v", err)
	}
	if _, err := ws1Alice.GetHistory(ctx, "ws1_bob_public", bobPublic); err != nil {
		t.Fatalf("ws1 alice GetHistory on bob public document: %v", err)
	}
	aliceListBobDoc, err := ws1Alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "ws1_bob_public", IncludeCurrent: historyBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("ws1 alice ListHistory on bob public document: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(aliceListBobDoc.Items), []string{bobPublic}) {
		t.Fatalf("ws1 alice list on bob doc = %v", historyIDs(aliceListBobDoc.Items))
	}

	// Private documents are hidden from other members.
	if _, err := ws1Bob.GetHistory(ctx, "ws1_alice_private", alicePrivate); err == nil {
		t.Fatal("ws1 bob read alice private document history")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
	bobPrivateList, err := ws1Bob.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "ws1_alice_private",
	})
	if err != nil {
		t.Fatalf("ws1 bob ListHistory on alice private: %v", err)
	}
	if len(bobPrivateList.Items) != 0 {
		t.Fatalf("ws1 bob list on alice private = %+v, want empty", bobPrivateList.Items)
	}
	if _, err := ws1Bob.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "ws1_alice_private",
		EditorData: map[string]any{"v": "intrusion"},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(time.Minute),
	}); err == nil {
		t.Fatal("ws1 bob created history on alice private document")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
	if rec, err := ws1Bob.GetLatestHistory(ctx, "ws1_alice_private"); err != nil || rec != nil {
		t.Fatalf("ws1 bob GetLatestHistory on alice private = %+v, %v; want nil, nil", rec, err)
	}

	// Cross-workspace and personal/workspace isolation.
	for name, tc := range map[string]struct {
		s          *store.DocumentHistoryStore
		documentID string
		historyID  string
	}{
		"alice ws1 -> ws2 document":    {ws1Alice, "ws2_carol_public", carolWs2},
		"alice ws1 -> personal":        {ws1Alice, "alice_personal", alicePersonal},
		"alice personal -> ws1 doc":    {personalAlice, "ws1_alice_public", alicePublic},
		"carol ws2 -> ws1 public doc":  {ws2Carol, "ws1_alice_public", alicePublic},
		"bob ws1 -> alice private doc": {ws1Bob, "ws1_alice_private", alicePrivate},
	} {
		if _, err := tc.s.GetHistory(ctx, tc.documentID, tc.historyID); err == nil {
			t.Fatalf("%s: GetHistory succeeded", name)
		} else {
			requireHistoryError(t, err, store.ErrDocumentNotFound)
		}
	}

	// CallerAgentVisibilityPublic hides creator-private rows in workspace mode.
	publicGate := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID:                "alice",
		WorkspaceID:           ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	if _, err := publicGate.GetHistory(ctx, "ws1_alice_public", alicePublic); err != nil {
		t.Fatalf("public-gate GetHistory on public document: %v", err)
	}
	if _, err := publicGate.GetHistory(ctx, "ws1_alice_private", alicePrivate); err == nil {
		t.Fatal("public-gate GetHistory on own private document succeeded")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}

	// A blank workspace id behaves as personal mode and writes NULL.
	blankWs := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	blankResult, err := blankWs.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "alice_personal",
		EditorData: map[string]any{"v": "blank-ws"},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("blank-workspace CreateHistory: %v", err)
	}
	if raw := queryDocumentHistoryRaw(t, blankResult.ID); raw.WorkspaceID.Valid {
		t.Fatalf("blank-workspace row workspace_id = %+v, want NULL", raw.WorkspaceID)
	}
	if _, err := blankWs.GetHistory(ctx, "ws1_alice_public", alicePublic); err == nil {
		t.Fatal("blank-workspace store read ws1 document")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
}

func TestDocumentHistoryAttributionAndJSONRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{
		ID: "ws1_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	editorData := map[string]any{
		"root": map[string]any{
			"type": "root",
			"text": "héllo \"world\"",
			"nested": []any{
				float64(1),
				true,
				nil,
				map[string]any{"k": "v\nline"},
			},
		},
	}
	created, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "ws1_doc",
		EditorData: editorData,
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			EditorIDs:   []string{"bob", "alice", "bob"},
			AgentID:     historyStringPtr("agt_7"),
			OperationID: historyStringPtr("op_7"),
		},
	})
	if err != nil {
		t.Fatalf("CreateHistory(attribution): %v", err)
	}

	raw := queryDocumentHistoryRaw(t, created.ID)
	if raw.UserID != "bob" {
		t.Fatalf("raw user_id = %q, want first editor bob", raw.UserID)
	}
	if ids := rawHistoryEditorIDs(t, raw); !reflect.DeepEqual(ids, []string{"bob", "alice"}) {
		t.Fatalf("raw editor_ids = %v, want [bob,alice]", ids)
	}
	if raw.AgentID.String != "agt_7" || raw.OperationID.String != "op_7" {
		t.Fatalf("raw attribution = %+v/%+v", raw.AgentID, raw.OperationID)
	}

	got, err := alice.GetHistory(ctx, "ws1_doc", created.ID)
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	expectedDecoded := map[string]any{
		"root": map[string]any{
			"type": "root",
			"text": "héllo \"world\"",
			"nested": []any{
				float64(1),
				true,
				nil,
				map[string]any{"k": "v\nline"},
			},
		},
	}
	if !reflect.DeepEqual(got.EditorData, expectedDecoded) {
		t.Fatalf("json round-trip = %#v, want %#v", got.EditorData, expectedDecoded)
	}

	// JSON null is a valid NOT NULL jsonb value and decodes back to nil.
	nullData, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "ws1_doc",
		EditorData: nil,
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateHistory(json null): %v", err)
	}
	if rawNull := queryDocumentHistoryRaw(t, nullData.ID); rawNull.EditorData != "null" {
		t.Fatalf("raw json-null editor_data = %q, want null", rawNull.EditorData)
	}
	gotNull, err := alice.GetHistory(ctx, "ws1_doc", nullData.ID)
	if err != nil {
		t.Fatalf("GetHistory(json null): %v", err)
	}
	if gotNull.EditorData != nil {
		t.Fatalf("json-null editorData = %#v, want nil", gotNull.EditorData)
	}
}
