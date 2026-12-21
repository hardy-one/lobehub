package wiring_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func editorDataWithText(value string) map[string]any {
	return map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{
					"type": "paragraph",
					"children": []any{
						map[string]any{"type": "text", "text": value, "version": 1},
					},
					"version": 1,
				},
			},
			"version": 1,
		},
	}
}

func mentionNode(id string) map[string]any {
	return map[string]any{
		"type":     "mention",
		"metadata": map[string]any{"type": "member", "id": id},
	}
}

func mentionEditorData(ids ...string) map[string]any {
	children := make([]any, 0, len(ids))
	for _, id := range ids {
		children = append(children, mentionNode(id))
	}
	return map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "paragraph", "children": children},
			},
		},
	}
}

func mentionEditorWithPending(accepted []string, pending ...string) map[string]any {
	acceptedNodes := make([]any, 0, len(accepted))
	for _, id := range accepted {
		acceptedNodes = append(acceptedNodes, mentionNode(id))
	}
	pendingNodes := make([]any, 0, len(pending))
	for _, id := range pending {
		pendingNodes = append(pendingNodes, mentionNode(id))
	}
	return map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "paragraph", "children": acceptedNodes},
				map[string]any{
					"type":     "diff",
					"diffType": "add",
					"children": []any{
						map[string]any{"type": "paragraph", "children": pendingNodes},
					},
				},
			},
		},
	}
}

type wiringHistoryRow struct {
	ID          string
	DocumentID  string
	UserID      string
	EditorData  map[string]any
	SaveSource  string
	SavedAt     time.Time
	WorkspaceID sql.NullString
	EditorIDs   []string
	OperationID sql.NullString
	AgentID     sql.NullString
}

func loadWiringHistoryRow(t *testing.T, id string) *wiringHistoryRow {
	t.Helper()
	var (
		row          wiringHistoryRow
		editorRaw    []byte
		editorIDsRaw sql.NullString
	)
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id, document_id, user_id, editor_data, save_source, saved_at,
		       workspace_id, array_to_json(editor_ids)::text, operation_id, agent_id
		FROM document_histories WHERE id = $1`, id).Scan(
		&row.ID, &row.DocumentID, &row.UserID, &editorRaw, &row.SaveSource,
		&row.SavedAt, &row.WorkspaceID, &editorIDsRaw, &row.OperationID, &row.AgentID,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatalf("load history %q: %v", id, err)
	}
	if err := json.Unmarshal(editorRaw, &row.EditorData); err != nil {
		t.Fatalf("decode history editor_data: %v", err)
	}
	if editorIDsRaw.Valid {
		if err := json.Unmarshal([]byte(editorIDsRaw.String), &row.EditorIDs); err != nil {
			t.Fatalf("decode history editor_ids: %v", err)
		}
	}
	return &row
}

func countWiringHistories(t *testing.T, documentID string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM document_histories WHERE document_id = $1`, documentID,
	).Scan(&count); err != nil {
		t.Fatalf("count histories: %v", err)
	}
	return count
}

func TestRoomWriterHistoryAutosaveAndRestore(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewRoomWriterWithOptions(
		testDB,
		actor,
		wiring.WithRoomWriterEditLockChecker(wiring.AllowAllDocumentEditLock{}),
	)
	ctx := testContext(t)

	insertDocument(t, documentFixture{
		ID:         "docs_history",
		UserID:     "alice",
		FileType:   core.CustomDocumentFileType,
		Title:      "History",
		Filename:   "History",
		Content:    ptr("old body"),
		Visibility: "public",
		EditorData: editorDataWithText("v1"),
	})

	first, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{
		Content:    ptr("body v2"),
		EditorData: editorDataWithText("v2"),
		SaveSource: "manual",
		History: &app.DocumentHistoryAttribution{
			AgentID:     "agt_1",
			EditorIDs:   []string{"alice", "bob"},
			OperationID: "op_1",
		},
	}, actor)
	requireNoError(t, err)
	if !first.HistoryAppended || first.HistoryID == "" || first.SavedAt == nil ||
		!first.SavedAt.Equal(first.UpdatedAt) || !first.Changed {
		t.Fatalf("first history result = %+v", first)
	}
	hist := loadWiringHistoryRow(t, first.HistoryID)
	if hist == nil {
		t.Fatalf("history %q not found", first.HistoryID)
	}
	if hist.DocumentID != "docs_history" || hist.UserID != "alice" ||
		hist.SaveSource != "manual" || hist.WorkspaceID.Valid ||
		!reflect.DeepEqual(hist.EditorIDs, []string{"alice", "bob"}) ||
		hist.OperationID.String != "op_1" || hist.AgentID.String != "agt_1" {
		t.Fatalf("history row = %+v", hist)
	}
	if !core.EditorDataEqual(hist.EditorData, core.NormalizeEditorDataDiffNodes(editorDataWithText("v1"))) {
		t.Fatalf("history editor_data = %#v, want previous normalized accepted state", hist.EditorData)
	}
	if !hist.SavedAt.Equal(first.UpdatedAt) {
		t.Fatalf("history saved_at = %v, want %v", hist.SavedAt, first.UpdatedAt)
	}

	noop, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{}, actor)
	requireNoError(t, err)
	if noop.HistoryAppended || noop.SavedAt != nil || noop.Changed ||
		!noop.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("no-op result = %+v", noop)
	}

	// Default save source is autosave; the previous manual version prevents
	// coalescing, so the first autosave inserts a new row.
	firstAutosave, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{
		EditorData: editorDataWithText("v3"),
	}, actor)
	requireNoError(t, err)
	if !firstAutosave.HistoryAppended || firstAutosave.HistoryID == first.HistoryID ||
		firstAutosave.SavedAt == nil || !firstAutosave.SavedAt.Equal(firstAutosave.UpdatedAt) {
		t.Fatalf("first autosave result = %+v", firstAutosave)
	}
	autosaveRow := loadWiringHistoryRow(t, firstAutosave.HistoryID)
	if autosaveRow == nil || autosaveRow.SaveSource != "autosave" ||
		!core.EditorDataEqual(autosaveRow.EditorData, core.NormalizeEditorDataDiffNodes(editorDataWithText("v2"))) {
		t.Fatalf("first autosave row = %+v", autosaveRow)
	}

	// A second autosave in the same 10-minute grid bucket coalesces into the
	// same row, keeping its id while overwriting editor_data and saved_at.
	// Pin both the row version and the history timestamp to the middle of the
	// current grid bucket so the test cannot straddle a boundary.
	bucketMid := time.Now().Truncate(10 * time.Minute).Add(5 * time.Minute)
	if !bucketMid.After(time.Now()) {
		bucketMid = bucketMid.Add(10 * time.Minute)
	}
	execSQL(t, `UPDATE documents SET updated_at = $1 WHERE id = $2`, bucketMid, "docs_history")
	execSQL(t, `UPDATE document_histories SET saved_at = $1 WHERE id = $2`,
		bucketMid, firstAutosave.HistoryID)
	secondAutosave, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{
		EditorData: editorDataWithText("v4"),
	}, actor)
	requireNoError(t, err)
	if !secondAutosave.HistoryAppended || secondAutosave.HistoryID != firstAutosave.HistoryID {
		t.Fatalf("coalesced autosave result = %+v, want history %q", secondAutosave, firstAutosave.HistoryID)
	}
	if secondAutosave.SavedAt == nil || !secondAutosave.SavedAt.Equal(secondAutosave.UpdatedAt) {
		t.Fatalf("coalesced autosave savedAt = %v, updatedAt = %v", secondAutosave.SavedAt, secondAutosave.UpdatedAt)
	}
	if countWiringHistories(t, "docs_history") != 2 {
		t.Fatalf("history rows = %d, want 2 after coalescing", countWiringHistories(t, "docs_history"))
	}
	coalesced := loadWiringHistoryRow(t, secondAutosave.HistoryID)
	if coalesced == nil || coalesced.SaveSource != "autosave" ||
		!coalesced.SavedAt.Equal(secondAutosave.UpdatedAt) ||
		!core.EditorDataEqual(coalesced.EditorData, core.NormalizeEditorDataDiffNodes(editorDataWithText("v3"))) {
		t.Fatalf("coalesced history row = %+v", coalesced)
	}

	// breakAutosaveWindow forces a fresh row inside the same bucket.
	broken, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{
		EditorData:          editorDataWithText("v5"),
		BreakAutosaveWindow: boolPtr(true),
	}, actor)
	requireNoError(t, err)
	if !broken.HistoryAppended || broken.HistoryID == secondAutosave.HistoryID {
		t.Fatalf("breakAutosaveWindow result = %+v", broken)
	}

	// A new 10-minute bucket also starts a new autosave row.
	execSQL(t, `UPDATE document_histories SET saved_at = $1 WHERE id = $2`,
		bucketMid.Add(-25*time.Minute), broken.HistoryID)
	newBucket, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{
		EditorData: editorDataWithText("v6"),
	}, actor)
	requireNoError(t, err)
	if !newBucket.HistoryAppended || newBucket.HistoryID == broken.HistoryID {
		t.Fatalf("new bucket result = %+v", newBucket)
	}

	// Restore writes the previous accepted state as a restore version.
	restoreHistoryID := ptr("hist_restored")
	restored, err := writer.UpdateDocumentThroughRoom(ctx, "docs_history", app.UpdateDocumentParams{
		Content:              ptr("restored body"),
		EditorData:           editorDataWithText("v7"),
		RestoreFromHistoryID: restoreHistoryID,
		SaveSource:           "restore",
	}, actor)
	requireNoError(t, err)
	if !restored.HistoryAppended || restored.HistoryID == "" || restored.SavedAt == nil {
		t.Fatalf("restore result = %+v", restored)
	}
	restoreRow := loadWiringHistoryRow(t, restored.HistoryID)
	if restoreRow == nil || restoreRow.SaveSource != "restore" ||
		!core.EditorDataEqual(restoreRow.EditorData, core.NormalizeEditorDataDiffNodes(editorDataWithText("v6"))) {
		t.Fatalf("restore history row = %+v", restoreRow)
	}
	docRow := loadDocumentRow(t, "docs_history")
	if docRow == nil || docRow.Content.String != "restored body" {
		t.Fatalf("restored document row = %+v", docRow)
	}
}

func TestRoomWriterHistoryFailureRollsBackDocumentUpdate(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewRoomWriterWithOptions(
		testDB,
		actor,
		wiring.WithRoomWriterEditLockChecker(wiring.AllowAllDocumentEditLock{}),
	)
	ctx := testContext(t)
	insertDocument(t, documentFixture{
		ID:         "docs_rollback_history",
		UserID:     "alice",
		FileType:   core.CustomDocumentFileType,
		Title:      "Before",
		Content:    ptr("before body"),
		EditorData: editorDataWithText("before"),
	})
	before := loadDocumentRow(t, "docs_rollback_history")

	execSQL(t, `CREATE OR REPLACE FUNCTION wiring_fail_history_insert() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'simulated history failure';
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER wiring_fail_history_insert
		BEFORE INSERT ON document_histories
		FOR EACH ROW EXECUTE FUNCTION wiring_fail_history_insert()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(),
			`DROP TRIGGER IF EXISTS wiring_fail_history_insert ON document_histories`)
		_, _ = testDB.ExecContext(context.Background(),
			`DROP FUNCTION IF EXISTS wiring_fail_history_insert()`)
	})

	_, err := writer.UpdateDocumentThroughRoom(ctx, "docs_rollback_history", app.UpdateDocumentParams{
		Content:    ptr("after body"),
		EditorData: editorDataWithText("after"),
		SaveSource: "manual",
	}, actor)
	if err == nil {
		t.Fatal("update succeeded despite failing history insert")
	}
	after := loadDocumentRow(t, "docs_rollback_history")
	if after == nil {
		t.Fatal("document disappeared after rollback")
	}
	requireStringValue(t, after.Content, "before body")
	requireStringValue(t, after.Title, "Before")
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("updated_at moved from %v to %v despite rollback", before.UpdatedAt, after.UpdatedAt)
	}
	if got := countWiringHistories(t, "docs_rollback_history"); got != 0 {
		t.Fatalf("history rows = %d, want 0", got)
	}
}

func TestRoomWriterMentionDiffUsesAcceptedEditorData(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewRoomWriterWithOptions(
		testDB,
		actor,
		wiring.WithRoomWriterEditLockChecker(wiring.AllowAllDocumentEditLock{}),
	)
	ctx := testContext(t)
	insertDocument(t, documentFixture{
		ID:         "docs_mentions",
		UserID:     "alice",
		FileType:   core.CustomDocumentFileType,
		Title:      "Mentions",
		Content:    ptr("mention body"),
		EditorData: mentionEditorData("u1"),
	})

	result, err := writer.UpdateDocumentThroughRoom(ctx, "docs_mentions", app.UpdateDocumentParams{
		EditorData: mentionEditorWithPending([]string{"u1", "u2", "u2"}, "u3"),
	}, actor)
	requireNoError(t, err)
	if !result.HistoryAppended || !result.Changed {
		t.Fatalf("mention update result = %+v", result)
	}
	if !reflect.DeepEqual(result.AddedMentionUserIDs, []string{"u2"}) {
		t.Fatalf("added mentions = %v, want [u2] (duplicates deduped, pending add ignored)",
			result.AddedMentionUserIDs)
	}

	unchanged, err := writer.UpdateDocumentThroughRoom(ctx, "docs_mentions", app.UpdateDocumentParams{
		EditorData: map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{
						"type": "paragraph",
						"children": []any{
							map[string]any{"type": "text", "text": "edited ", "version": 1},
							mentionNode("u1"),
							mentionNode("u2"),
						},
					},
				},
			},
		},
	}, actor)
	requireNoError(t, err)
	if !unchanged.HistoryAppended {
		t.Fatalf("text-edit historyAppended = false, want true")
	}
	if len(unchanged.AddedMentionUserIDs) != 0 {
		t.Fatalf("unchanged mentions = %v, want empty", unchanged.AddedMentionUserIDs)
	}
}
