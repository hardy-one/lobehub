package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func validHeadEditorData(text string) map[string]any {
	return map[string]any{
		"root": map[string]any{
			"type":    "root",
			"version": float64(1),
			"children": []any{
				map[string]any{
					"type": "paragraph",
					"children": []any{
						map[string]any{"type": "text", "text": text, "version": float64(1)},
					},
				},
			},
		},
	}
}

func historyStringPtr(value string) *string {
	return &value
}

func historyTimePtr(value time.Time) *time.Time {
	return &value
}

func historyIntPtr(value int) *int {
	return &value
}

func historyNullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

type documentHistoryFixture struct {
	ID          string
	DocumentID  string
	UserID      string
	WorkspaceID *string
	EditorData  any
	SaveSource  string
	SavedAt     time.Time
	EditorIDs   []string
	OperationID *string
	AgentID     *string
}

func insertDocumentHistory(t *testing.T, fixture documentHistoryFixture) {
	t.Helper()
	var editorIDs any
	if fixture.EditorIDs != nil {
		editorIDs = fixture.EditorIDs
	}
	execSQL(t, `INSERT INTO document_histories
		(id, document_id, user_id, workspace_id, editor_data, save_source, saved_at,
		 editor_ids, operation_id, agent_id)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8::text[], $9, $10)`,
		fixture.ID,
		fixture.DocumentID,
		fixture.UserID,
		historyNullableString(fixture.WorkspaceID),
		jsonbArg(t, fixture.EditorData),
		fixture.SaveSource,
		fixture.SavedAt,
		editorIDs,
		historyNullableString(fixture.OperationID),
		historyNullableString(fixture.AgentID),
	)
}

type rawDocumentHistoryRow struct {
	ID          string
	DocumentID  string
	UserID      string
	WorkspaceID sql.NullString
	EditorData  string
	SaveSource  string
	SavedAt     time.Time
	EditorIDs   sql.NullString
	OperationID sql.NullString
	AgentID     sql.NullString
}

func queryDocumentHistoryRaw(t *testing.T, id string) rawDocumentHistoryRow {
	t.Helper()
	var row rawDocumentHistoryRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id, document_id, user_id, workspace_id, editor_data::text, save_source,
			saved_at, array_to_json(editor_ids)::text, operation_id, agent_id
		FROM document_histories WHERE id = $1`, id).Scan(
		&row.ID,
		&row.DocumentID,
		&row.UserID,
		&row.WorkspaceID,
		&row.EditorData,
		&row.SaveSource,
		&row.SavedAt,
		&row.EditorIDs,
		&row.OperationID,
		&row.AgentID,
	)
	if err != nil {
		t.Fatalf("query raw document history %q: %v", id, err)
	}
	return row
}

func rawHistoryEditorData(t *testing.T, row rawDocumentHistoryRow) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(row.EditorData), &value); err != nil {
		t.Fatalf("decode raw editor_data %q: %v", row.EditorData, err)
	}
	return value
}

func rawHistoryEditorIDs(t *testing.T, row rawDocumentHistoryRow) []string {
	t.Helper()
	if !row.EditorIDs.Valid {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(row.EditorIDs.String), &ids); err != nil {
		t.Fatalf("decode raw editor_ids %q: %v", row.EditorIDs.String, err)
	}
	return ids
}

func countDocumentHistories(t *testing.T, documentID, saveSource string) int {
	t.Helper()
	query := `SELECT count(*) FROM document_histories WHERE document_id = $1`
	args := []any{documentID}
	if saveSource != "" {
		query += ` AND save_source = $2`
		args = append(args, saveSource)
	}
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count document histories: %v", err)
	}
	return count
}

func requireHistoryError(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want errors.Is(%v)", err, target)
	}
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v, want errors.Is(store.ErrNotFound)", err)
	}
}

func historyIDs(items []store.DocumentHistoryListItem) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

func TestDocumentHistoryNullAndEmptyEditorIDs(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{
		ID: "doc_null_ids", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "doc_empty_ids", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "doc_latest_null", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "doc_latest_empty", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	insertDocumentHistory(t, documentHistoryFixture{
		ID: "hist_null", DocumentID: "doc_null_ids", UserID: "alice",
		WorkspaceID: ptr("ws_1"), EditorData: map[string]any{"v": "null"},
		SaveSource: "autosave", SavedAt: base, EditorIDs: nil,
	})
	res, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_null_ids",
		EditorData: map[string]any{"v": "joined"},
		SaveSource: store.DocumentHistorySaveSourceAutosave,
		SavedAt:    base.Add(2 * time.Minute),
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			EditorIDs: []string{"bob"},
		},
	})
	if err != nil {
		t.Fatalf("CreateHistory(coalesce null): %v", err)
	}
	if res.ID != "hist_null" {
		t.Fatalf("coalesced id = %q, want hist_null", res.ID)
	}
	raw := queryDocumentHistoryRaw(t, "hist_null")
	if ids := rawHistoryEditorIDs(t, raw); !reflect.DeepEqual(ids, []string{"alice", "bob"}) {
		t.Fatalf("NULL editor_ids merge = %v, want [alice,bob]", ids)
	}

	insertDocumentHistory(t, documentHistoryFixture{
		ID: "hist_empty", DocumentID: "doc_empty_ids", UserID: "alice",
		WorkspaceID: ptr("ws_1"), EditorData: map[string]any{"v": "empty"},
		SaveSource: "autosave", SavedAt: base, EditorIDs: []string{},
	})
	res, err = alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_empty_ids",
		EditorData: map[string]any{"v": "joined"},
		SaveSource: store.DocumentHistorySaveSourceAutosave,
		SavedAt:    base.Add(2 * time.Minute),
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			EditorIDs: []string{"bob"},
		},
	})
	if err != nil {
		t.Fatalf("CreateHistory(coalesce empty): %v", err)
	}
	if res.ID != "hist_empty" {
		t.Fatalf("coalesced id = %q, want hist_empty", res.ID)
	}
	raw = queryDocumentHistoryRaw(t, "hist_empty")
	if ids := rawHistoryEditorIDs(t, raw); !reflect.DeepEqual(ids, []string{"bob"}) {
		t.Fatalf("empty editor_ids merge = %v, want [bob]", ids)
	}

	insertDocumentHistory(t, documentHistoryFixture{
		ID: "hist_latest_null", DocumentID: "doc_latest_null", UserID: "alice",
		WorkspaceID: ptr("ws_1"), EditorData: map[string]any{"v": 1},
		SaveSource: "manual", SavedAt: base, EditorIDs: nil,
	})
	insertDocumentHistory(t, documentHistoryFixture{
		ID: "hist_latest_empty", DocumentID: "doc_latest_empty", UserID: "alice",
		WorkspaceID: ptr("ws_1"), EditorData: map[string]any{"v": 2},
		SaveSource: "manual", SavedAt: base, EditorIDs: []string{},
	})
	nullLatest, err := alice.GetLatestHistory(ctx, "doc_latest_null")
	if err != nil {
		t.Fatalf("GetLatestHistory(null): %v", err)
	}
	if nullLatest == nil || nullLatest.EditorIDs != nil {
		t.Fatalf("NULL editor_ids latest = %+v, want nil slice", nullLatest)
	}
	emptyLatest, err := alice.GetLatestHistory(ctx, "doc_latest_empty")
	if err != nil {
		t.Fatalf("GetLatestHistory(empty): %v", err)
	}
	if emptyLatest == nil || emptyLatest.EditorIDs == nil || len(emptyLatest.EditorIDs) != 0 {
		t.Fatalf("empty-array editor_ids latest = %+v, want non-nil empty slice", emptyLatest)
	}
	listNull, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_latest_null", IncludeCurrent: historyBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("ListHistory(null): %v", err)
	}
	if len(listNull.Items) != 1 || listNull.Items[0].EditorIDs != nil {
		t.Fatalf("list NULL editor_ids = %+v, want nil", listNull.Items)
	}
	listEmpty, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_latest_empty", IncludeCurrent: historyBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("ListHistory(empty): %v", err)
	}
	if len(listEmpty.Items) != 1 || listEmpty.Items[0].EditorIDs == nil || len(listEmpty.Items[0].EditorIDs) != 0 {
		t.Fatalf("list empty editor_ids = %+v, want non-nil empty slice", listEmpty.Items)
	}
}

func TestDocumentHistoryLLMCallCoalescing(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	bob := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "bob"})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	createRun := func(storeUser *store.DocumentHistoryStore, operationID string, editorID string, at time.Time, version float64) *store.DocumentHistorySaveResult {
		t.Helper()
		result, err := storeUser.CreateHistory(ctx, store.CreateDocumentHistoryInput{
			DocumentID: "doc_alice",
			EditorData: map[string]any{"v": version},
			SaveSource: store.DocumentHistorySaveSourceLLMCall,
			SavedAt:    at,
			DocumentHistoryAttribution: store.DocumentHistoryAttribution{
				AgentID:     historyStringPtr("agt_1"),
				EditorIDs:   []string{editorID},
				OperationID: historyStringPtr(operationID),
			},
		})
		if err != nil {
			t.Fatalf("CreateHistory(llm %s/%s): %v", operationID, editorID, err)
		}
		return result
	}

	first := createRun(alice, "op_1", "alice", base, 1)
	// A second workspace member joining the same run in personal scope would
	// change user_id on insert only; with the same op the row already exists.
	second := createRun(alice, "op_1", "bob", base.Add(time.Minute), 2)
	third := createRun(alice, "op_1", "carol", base.Add(2*time.Minute), 3)
	if first.ID != second.ID || first.ID != third.ID {
		t.Fatalf("llm_call ids = %s/%s/%s, want one row", first.ID, second.ID, third.ID)
	}
	if !first.SavedAt.Equal(base) || !second.SavedAt.Equal(base) || !third.SavedAt.Equal(base) {
		t.Fatalf("llm_call savedAt = %v/%v/%v, want first savedAt", first.SavedAt, second.SavedAt, third.SavedAt)
	}
	if count := countDocumentHistories(t, "doc_alice", "llm_call"); count != 1 {
		t.Fatalf("llm_call row count = %d, want 1", count)
	}
	raw := queryDocumentHistoryRaw(t, first.ID)
	if !reflect.DeepEqual(rawHistoryEditorData(t, raw), map[string]any{"v": float64(1)}) {
		t.Fatalf("llm_call coalesced editor_data = %s, want first snapshot", raw.EditorData)
	}
	if ids := rawHistoryEditorIDs(t, raw); !reflect.DeepEqual(ids, []string{"alice", "bob", "carol"}) {
		t.Fatalf("llm_call editor_ids = %v, want [alice,bob,carol]", ids)
	}
	if raw.UserID != "alice" || raw.AgentID.String != "agt_1" || raw.OperationID.String != "op_1" {
		t.Fatalf("llm_call attribution = %+v", raw)
	}

	otherRun := createRun(alice, "op_2", "alice", base.Add(3*time.Minute), 4)
	if otherRun.ID == first.ID {
		t.Fatal("different operationId reused the same row")
	}
	if count := countDocumentHistories(t, "doc_alice", "llm_call"); count != 2 {
		t.Fatalf("llm_call row count after op_2 = %d, want 2", count)
	}

	// An empty operationId is falsy in the baseline and does not coalesce.
	emptyOp, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(5)},
		SaveSource: store.DocumentHistorySaveSourceLLMCall,
		SavedAt:    base.Add(4 * time.Minute),
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			OperationID: historyStringPtr(""),
		},
	})
	if err != nil {
		t.Fatalf("CreateHistory(empty operationId): %v", err)
	}
	if emptyOp.ID == otherRun.ID {
		t.Fatal("empty operationId coalesced into an existing run")
	}
	if rawEmptyOp := queryDocumentHistoryRaw(t, emptyOp.ID); !rawEmptyOp.OperationID.Valid || rawEmptyOp.OperationID.String != "" {
		t.Fatalf("empty operation_id stored as %+v, want empty string", rawEmptyOp.OperationID)
	}
	if count := countDocumentHistories(t, "doc_alice", "llm_call"); count != 3 {
		t.Fatalf("llm_call row count after empty op = %d, want 3", count)
	}

	// A different caller cannot coalesce into alice's run.
	bobRun, err := bob.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(1)},
		SaveSource: store.DocumentHistorySaveSourceLLMCall,
		SavedAt:    base,
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			OperationID: historyStringPtr("op_shared"),
		},
	})
	if err == nil || bobRun != nil {
		t.Fatalf("bob CreateHistory on alice doc = %+v, %v; want not-found", bobRun, err)
	}
}

func TestDocumentHistoryAutosaveCoalescing(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	createAutosave := func(at time.Time, version float64, editorIDs ...string) *store.DocumentHistorySaveResult {
		t.Helper()
		result, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
			DocumentID: "doc_alice",
			EditorData: map[string]any{"v": version},
			SaveSource: store.DocumentHistorySaveSourceAutosave,
			SavedAt:    at,
			DocumentHistoryAttribution: store.DocumentHistoryAttribution{
				EditorIDs: editorIDs,
			},
		})
		if err != nil {
			t.Fatalf("CreateHistory(autosave %v): %v", at, err)
		}
		return result
	}

	first := createAutosave(base, 1)
	second := createAutosave(base.Add(5*time.Minute), 2, "alice")
	third := createAutosave(base.Add(9*time.Minute+59*time.Second), 3)
	if first.ID != second.ID || first.ID != third.ID {
		t.Fatalf("same-window autosave ids = %s/%s/%s, want one row", first.ID, second.ID, third.ID)
	}
	if count := countDocumentHistories(t, "doc_alice", "autosave"); count != 1 {
		t.Fatalf("same-window autosave count = %d, want 1", count)
	}
	raw := queryDocumentHistoryRaw(t, first.ID)
	if !reflect.DeepEqual(rawHistoryEditorData(t, raw), map[string]any{"v": float64(3)}) {
		t.Fatalf("coalesced autosave editor_data = %s, want {\"v\": 3}", raw.EditorData)
	}
	if !raw.SavedAt.Equal(base.Add(9*time.Minute + 59*time.Second)) {
		t.Fatalf("coalesced autosave saved_at = %v", raw.SavedAt)
	}
	if ids := rawHistoryEditorIDs(t, raw); !reflect.DeepEqual(ids, []string{"alice"}) {
		t.Fatalf("coalesced autosave editor_ids = %v, want [alice]", ids)
	}

	nextWindow := createAutosave(base.Add(10*time.Minute), 4)
	if nextWindow.ID == first.ID {
		t.Fatal("autosave at next 10-minute bucket coalesced into previous bucket")
	}
	if count := countDocumentHistories(t, "doc_alice", "autosave"); count != 2 {
		t.Fatalf("next-window autosave count = %d, want 2", count)
	}

	broken, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID:          "doc_alice",
		EditorData:          map[string]any{"v": float64(5)},
		SaveSource:          store.DocumentHistorySaveSourceAutosave,
		SavedAt:             base.Add(11 * time.Minute),
		BreakAutosaveWindow: true,
		DocumentHistoryAttribution: store.DocumentHistoryAttribution{
			EditorIDs: []string{"bob"},
		},
	})
	if err != nil {
		t.Fatalf("CreateHistory(break autosave window): %v", err)
	}
	if broken.ID == nextWindow.ID {
		t.Fatal("breakAutosaveWindow did not insert a new row")
	}
	if count := countDocumentHistories(t, "doc_alice", "autosave"); count != 3 {
		t.Fatalf("break-window autosave count = %d, want 3", count)
	}

	// A manual save becomes the latest row, so the next autosave starts a new
	// window instead of coalescing into an older autosave.
	manual, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(6)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(12 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateHistory(manual): %v", err)
	}
	afterManual := createAutosave(base.Add(13*time.Minute), 7)
	if afterManual.ID == manual.ID || afterManual.ID == broken.ID {
		t.Fatal("autosave after manual save did not create a new row")
	}
	coalescedAfterManual := createAutosave(base.Add(14*time.Minute), 8, "alice")
	if coalescedAfterManual.ID != afterManual.ID {
		t.Fatal("autosave after manual save did not coalesce into its own new row")
	}

	// The coalesced row's editor_ids started NULL (no editors on insert), so
	// joining editors fall back to [userId] for attribution.
	rawCoalesced := queryDocumentHistoryRaw(t, afterManual.ID)
	if ids := rawHistoryEditorIDs(t, rawCoalesced); !reflect.DeepEqual(ids, []string{"alice"}) {
		t.Fatalf("editor_ids after NULL coalesce = %v, want [alice]", ids)
	}

	latest, err := alice.GetLatestHistory(ctx, "doc_alice")
	if err != nil {
		t.Fatalf("GetLatestHistory: %v", err)
	}
	if latest == nil || latest.ID != afterManual.ID || !reflect.DeepEqual(latest.EditorData, map[string]any{"v": float64(8)}) {
		t.Fatalf("latest autosave = %+v", latest)
	}
}

func TestDocumentHistoryTrimBySourceLimits(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "doc_other", UserID: "alice"})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	createAt := func(documentID string, source store.DocumentHistorySaveSource, at time.Time, version float64, operationID string) {
		t.Helper()
		input := store.CreateDocumentHistoryInput{
			DocumentID: documentID,
			EditorData: map[string]any{"v": version},
			SaveSource: source,
			SavedAt:    at,
		}
		if source == store.DocumentHistorySaveSourceAutosave {
			input.BreakAutosaveWindow = true
		}
		if operationID != "" {
			input.OperationID = historyStringPtr(operationID)
		}
		if _, err := alice.CreateHistory(ctx, input); err != nil {
			t.Fatalf("CreateHistory(%s): %v", source, err)
		}
	}

	for i := 0; i < 25; i++ {
		createAt("doc_alice", store.DocumentHistorySaveSourceAutosave, base.Add(time.Duration(i)*time.Minute), float64(i), "")
	}
	for i := 0; i < 25; i++ {
		createAt("doc_alice", store.DocumentHistorySaveSourceManual, base.Add(time.Hour+time.Duration(i)*time.Minute), float64(100+i), "")
	}
	for i := 0; i < 10; i++ {
		createAt("doc_alice", store.DocumentHistorySaveSourceRestore, base.Add(2*time.Hour+time.Duration(i)*time.Minute), float64(200+i), "")
	}
	for i := 0; i < 10; i++ {
		createAt("doc_alice", store.DocumentHistorySaveSourceSystem, base.Add(3*time.Hour+time.Duration(i)*time.Minute), float64(300+i), "")
	}
	for i := 0; i < 10; i++ {
		createAt("doc_alice", store.DocumentHistorySaveSourceLLMCall, base.Add(4*time.Hour+time.Duration(i)*time.Minute), float64(400+i), "op_"+string(rune('a'+i)))
	}
	for i := 0; i < 25; i++ {
		createAt("doc_other", store.DocumentHistorySaveSourceManual, base.Add(5*time.Hour+time.Duration(i)*time.Minute), float64(500+i), "")
	}

	wantCounts := map[store.DocumentHistorySaveSource]int{
		store.DocumentHistorySaveSourceAutosave: 20,
		store.DocumentHistorySaveSourceManual:   20,
		store.DocumentHistorySaveSourceRestore:  5,
		store.DocumentHistorySaveSourceSystem:   5,
		store.DocumentHistorySaveSourceLLMCall:  5,
	}
	for source, want := range wantCounts {
		if got := countDocumentHistories(t, "doc_alice", string(source)); got != want {
			t.Fatalf("%s count = %d, want %d", source, got, want)
		}
	}
	if got := countDocumentHistories(t, "doc_other", ""); got != 20 {
		t.Fatalf("other document count = %d, want 20", got)
	}

	// Newest rows remain; oldest rows beyond the limit are gone.
	var autosaveMin int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT (editor_data->>'v')::int FROM document_histories
		 WHERE document_id = 'doc_alice' AND save_source = 'autosave'
		 ORDER BY (editor_data->>'v')::int ASC LIMIT 1`).Scan(&autosaveMin); err != nil {
		t.Fatalf("query autosave min: %v", err)
	}
	if autosaveMin != 5 {
		t.Fatalf("autosave min version = %d, want 5 (versions 0-4 trimmed)", autosaveMin)
	}
	latest, err := alice.GetLatestHistory(ctx, "doc_alice")
	if err != nil {
		t.Fatalf("GetLatestHistory: %v", err)
	}
	// The latest overall row is doc_alice's llm_call v=409.
	if latest == nil || !reflect.DeepEqual(latest.EditorData, map[string]any{"v": float64(409)}) {
		t.Fatalf("latest row = %+v, want llm_call v=409", latest)
	}
}

func TestDocumentHistoryTrimBatchAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "doc_bob", UserID: "bob"})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	bob := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "bob"})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 130; i++ {
		insertDocumentHistory(t, documentHistoryFixture{
			ID:          "hist_" + strings.Repeat("0", 3-len(itoa(i))) + itoa(i),
			DocumentID:  "doc_alice",
			UserID:      "alice",
			EditorData:  map[string]any{"v": i},
			SaveSource:  "manual",
			SavedAt:     base.Add(time.Duration(i) * time.Second),
			EditorIDs:   []string{"alice"},
			OperationID: historyStringPtr("op"),
		})
	}
	insertDocumentHistory(t, documentHistoryFixture{
		ID: "hist_bob", DocumentID: "doc_bob", UserID: "bob",
		EditorData: map[string]any{"v": 1}, SaveSource: "manual", SavedAt: base,
	})

	// Baseline trims one batch of 100 rows per call at OFFSET limit.
	deleted, err := alice.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSourceManual)
	if err != nil {
		t.Fatalf("TrimHistoryBySource(first): %v", err)
	}
	if deleted != 100 {
		t.Fatalf("first trim deleted = %d, want 100", deleted)
	}
	if got := countDocumentHistories(t, "doc_alice", "manual"); got != 30 {
		t.Fatalf("count after first trim = %d, want 30", got)
	}
	deleted, err = alice.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSourceManual)
	if err != nil {
		t.Fatalf("TrimHistoryBySource(second): %v", err)
	}
	if deleted != 10 {
		t.Fatalf("second trim deleted = %d, want 10", deleted)
	}
	if got := countDocumentHistories(t, "doc_alice", "manual"); got != 20 {
		t.Fatalf("count after second trim = %d, want 20", got)
	}
	if bobCount := countDocumentHistories(t, "doc_bob", ""); bobCount != 1 {
		t.Fatalf("bob rows after alice trim = %d, want 1", bobCount)
	}
	deleted, err = alice.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSourceManual)
	if err != nil || deleted != 0 {
		t.Fatalf("idempotent trim = %d, %v; want 0, nil", deleted, err)
	}

	if deleted, err := bob.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSourceManual); err == nil {
		t.Fatalf("bob trim on alice doc = %d, nil; want not-found", deleted)
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
	if _, err := alice.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSource("bogus")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unknown source trim error = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": 1},
		SaveSource: store.DocumentHistorySaveSource("bogus"),
		SavedAt:    base,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unknown source create error = %v, want ErrInvalidInput", err)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestDocumentHistoryPaginationAndHistorySince(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "doc_many", UserID: "alice"})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	for i := 0; i < 5; i++ {
		insertDocumentHistory(t, documentHistoryFixture{
			ID:         "hist_same_" + itoa(i),
			DocumentID: "doc_alice",
			UserID:     "alice",
			EditorData: map[string]any{"v": i},
			SaveSource: "manual",
			SavedAt:    base,
		})
	}
	rows, err := testDB.QueryContext(context.Background(),
		`SELECT id FROM document_histories
		 WHERE document_id = 'doc_alice'
		 ORDER BY saved_at DESC, id DESC`)
	if err != nil {
		t.Fatalf("query sorted ids: %v", err)
	}
	var sortedIDs []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			t.Fatalf("scan sorted id: %v", scanErr)
		}
		sortedIDs = append(sortedIDs, id)
	}
	_ = rows.Close()
	if len(sortedIDs) != 5 {
		t.Fatalf("sorted ids = %v, want 5", sortedIDs)
	}

	page1, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", IncludeCurrent: historyBoolPtr(false), Limit: historyIntPtr(2),
	})
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(page1.Items), sortedIDs[:2]) {
		t.Fatalf("page1 ids = %v, want %v", historyIDs(page1.Items), sortedIDs[:2])
	}
	if page1.NextBeforeID == nil || *page1.NextBeforeID != sortedIDs[1] ||
		page1.NextBeforeSavedAt == nil || !page1.NextBeforeSavedAt.Equal(base) {
		t.Fatalf("page1 cursor = %v/%v", page1.NextBeforeID, page1.NextBeforeSavedAt)
	}

	page2, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", IncludeCurrent: historyBoolPtr(false), Limit: historyIntPtr(2),
		BeforeID: page1.NextBeforeID, BeforeSavedAt: page1.NextBeforeSavedAt,
	})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(page2.Items), sortedIDs[2:4]) {
		t.Fatalf("page2 ids = %v, want %v", historyIDs(page2.Items), sortedIDs[2:4])
	}
	page3, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", IncludeCurrent: historyBoolPtr(false), Limit: historyIntPtr(2),
		BeforeID: page2.NextBeforeID, BeforeSavedAt: page2.NextBeforeSavedAt,
	})
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(page3.Items), sortedIDs[4:5]) {
		t.Fatalf("page3 ids = %v, want %v", historyIDs(page3.Items), sortedIDs[4:5])
	}
	if page3.NextBeforeID != nil || page3.NextBeforeSavedAt != nil {
		t.Fatalf("page3 cursor = %v/%v, want nil", page3.NextBeforeID, page3.NextBeforeSavedAt)
	}

	// includeCurrent=true must not duplicate head on later pages.
	headPage1, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", Limit: historyIntPtr(2),
	})
	if err != nil {
		t.Fatalf("headPage1: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(headPage1.Items), []string{"head", sortedIDs[0]}) {
		t.Fatalf("headPage1 ids = %v", historyIDs(headPage1.Items))
	}
	if headPage1.NextBeforeID == nil || *headPage1.NextBeforeID != sortedIDs[0] {
		t.Fatalf("headPage1 cursor = %v, want %s", headPage1.NextBeforeID, sortedIDs[0])
	}
	headPage2, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", Limit: historyIntPtr(2),
		BeforeID: headPage1.NextBeforeID, BeforeSavedAt: headPage1.NextBeforeSavedAt,
	})
	if err != nil {
		t.Fatalf("headPage2: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(headPage2.Items), sortedIDs[1:3]) {
		t.Fatalf("headPage2 ids = %v, want %v", historyIDs(headPage2.Items), sortedIDs[1:3])
	}

	// limit=1 with head is promoted to an effective limit of 2 and emits a
	// cursor based on the last returned history row.
	smallPage, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", Limit: historyIntPtr(1),
	})
	if err != nil {
		t.Fatalf("limit=1 head page: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(smallPage.Items), []string{"head", sortedIDs[0]}) {
		t.Fatalf("limit=1 page ids = %v", historyIDs(smallPage.Items))
	}
	if smallPage.NextBeforeID == nil || *smallPage.NextBeforeID != sortedIDs[0] {
		t.Fatalf("limit=1 cursor = %v, want %s", smallPage.NextBeforeID, sortedIDs[0])
	}
	smallNext, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_alice", Limit: historyIntPtr(1),
		BeforeID: smallPage.NextBeforeID, BeforeSavedAt: smallPage.NextBeforeSavedAt,
	})
	if err != nil {
		t.Fatalf("limit=1 next page: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(smallNext.Items), sortedIDs[1:2]) {
		t.Fatalf("limit=1 next ids = %v, want %v", historyIDs(smallNext.Items), sortedIDs[1:2])
	}

	// Default limit (50) and cap (100).
	for i := 0; i < 105; i++ {
		insertDocumentHistory(t, documentHistoryFixture{
			ID:          "hist_many_" + strings.Repeat("0", 3-len(itoa(i))) + itoa(i),
			DocumentID:  "doc_many",
			UserID:      "alice",
			EditorData:  map[string]any{"v": i},
			SaveSource:  "manual",
			SavedAt:     base.Add(time.Duration(i) * time.Second),
			EditorIDs:   []string{"alice"},
			OperationID: historyStringPtr("op"),
		})
	}
	defaultPage, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_many", IncludeCurrent: historyBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("default limit list: %v", err)
	}
	if len(defaultPage.Items) != 50 || defaultPage.NextBeforeID == nil {
		t.Fatalf("default limit len = %d cursor = %v, want 50 + cursor", len(defaultPage.Items), defaultPage.NextBeforeID)
	}
	cappedPage, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_many", IncludeCurrent: historyBoolPtr(false), Limit: historyIntPtr(500),
	})
	if err != nil {
		t.Fatalf("capped list: %v", err)
	}
	if len(cappedPage.Items) != 100 || cappedPage.NextBeforeID == nil {
		t.Fatalf("capped len = %d cursor = %v, want 100 + cursor", len(cappedPage.Items), cappedPage.NextBeforeID)
	}
	if _, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_many", Limit: historyIntPtr(-1),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative limit error = %v, want ErrInvalidInput", err)
	}

	// historySince filters history rows but keeps the synthetic head.
	since := base.Add(30 * time.Second)
	sinceList, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID: "doc_many",
	}, store.DocumentHistoryAccessOptions{HistorySince: &since})
	if err != nil {
		t.Fatalf("historySince list: %v", err)
	}
	if sinceList.Items[0].ID != "head" || len(sinceList.Items) != 50 {
		t.Fatalf("historySince list head=%q len=%d, want head + 49 rows", sinceList.Items[0].ID, len(sinceList.Items))
	}
	for _, item := range sinceList.Items[1:] {
		if item.SavedAt.Before(since) {
			t.Fatalf("historySince leaked older item %+v", item)
		}
	}
	if _, err := alice.GetHistory(
		ctx, "doc_many", "hist_many_000", store.DocumentHistoryAccessOptions{HistorySince: &since},
	); err == nil {
		t.Fatal("history older than historySince was readable")
	} else {
		requireHistoryError(t, err, store.ErrHistoryNotFound)
	}
	newHistoryID := "hist_many_104"
	if _, err := alice.GetHistory(
		ctx, "doc_many", newHistoryID, store.DocumentHistoryAccessOptions{HistorySince: &since},
	); err != nil {
		t.Fatalf("recent history with historySince: %v", err)
	}
	headSince, err := alice.GetHistory(
		ctx, "doc_many", "head", store.DocumentHistoryAccessOptions{HistorySince: &since},
	)
	if err != nil || headSince.ID != "head" {
		t.Fatalf("head with historySince = %+v, %v", headSince, err)
	}

	// beforeSavedAt without beforeId is strict (<).
	beforeOnly, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{
		DocumentID:     "doc_many",
		BeforeSavedAt:  historyTimePtr(base.Add(2 * time.Second)),
		IncludeCurrent: historyBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("beforeSavedAt-only list: %v", err)
	}
	if !reflect.DeepEqual(historyIDs(beforeOnly.Items), []string{"hist_many_001", "hist_many_000"}) {
		t.Fatalf("beforeSavedAt-only ids = %v", historyIDs(beforeOnly.Items))
	}
}

func TestDocumentHistoryGetHistoryItems(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	headData := validHeadEditorData("current")
	insertDocument(t, documentFixture{ID: "doc_valid_head", UserID: "alice", EditorData: headData})
	insertDocument(t, documentFixture{ID: "doc_invalid_head", UserID: "alice", EditorData: map[string]any{}})
	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	ctx := testContext(t)
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	h1, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_valid_head",
		EditorData: map[string]any{"v": float64(1)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
	})
	if err != nil {
		t.Fatalf("CreateHistory(h1): %v", err)
	}
	h2, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_valid_head",
		EditorData: map[string]any{"v": float64(2)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateHistory(h2): %v", err)
	}

	pair, err := alice.GetHistoryItems(ctx, "doc_valid_head", h1.ID, h2.ID)
	if err != nil {
		t.Fatalf("GetHistoryItems(h1,h2): %v", err)
	}
	if pair.From.ID != h1.ID || pair.To.ID != h2.ID ||
		pair.From.IsCurrent || pair.To.IsCurrent {
		t.Fatalf("unexpected pair: %+v", pair)
	}
	if !reflect.DeepEqual(pair.From.EditorData, map[string]any{"v": float64(1)}) ||
		!reflect.DeepEqual(pair.To.EditorData, map[string]any{"v": float64(2)}) {
		t.Fatalf("pair editorData = %#v/%#v", pair.From.EditorData, pair.To.EditorData)
	}

	// The store does not compute a diff; the pair composes with core diff.
	fromMap, ok := pair.From.EditorData.(map[string]any)
	if !ok {
		t.Fatalf("from editorData type = %T", pair.From.EditorData)
	}
	toMap, ok := pair.To.EditorData.(map[string]any)
	if !ok {
		t.Fatalf("to editorData type = %T", pair.To.EditorData)
	}
	if delta := core.CreateJSONPatch(fromMap, toMap); delta == nil {
		t.Fatal("core.CreateJSONPatch returned nil for differing snapshots")
	}

	toHead, err := alice.GetHistoryItems(ctx, "doc_valid_head", h1.ID, "head")
	if err != nil {
		t.Fatalf("GetHistoryItems(h1,head): %v", err)
	}
	if toHead.To.ID != "head" || !toHead.To.IsCurrent ||
		toHead.To.SaveSource != store.DocumentHistorySaveSourceSystem {
		t.Fatalf("unexpected head side: %+v", toHead.To)
	}
	if !reflect.DeepEqual(toHead.To.EditorData, headData) {
		t.Fatalf("head editorData = %#v, want %#v", toHead.To.EditorData, headData)
	}

	// Invalid head editor data is returned as nil, mirroring
	// getDocumentEditorData / isValidEditorData.
	invalidH, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_invalid_head",
		EditorData: map[string]any{"v": float64(1)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
	})
	if err != nil {
		t.Fatalf("CreateHistory(invalid head doc): %v", err)
	}
	invalidPair, err := alice.GetHistoryItems(ctx, "doc_invalid_head", invalidH.ID, "head")
	if err != nil {
		t.Fatalf("GetHistoryItems(invalid head): %v", err)
	}
	if invalidPair.To.EditorData != nil {
		t.Fatalf("invalid head editorData = %#v, want nil", invalidPair.To.EditorData)
	}

	if _, err := alice.GetHistoryItems(ctx, "doc_valid_head", h1.ID, "missing"); err == nil {
		t.Fatal("GetHistoryItems with missing to-id succeeded")
	} else {
		requireHistoryError(t, err, store.ErrHistoryNotFound)
	}
	if _, err := alice.GetHistoryItems(ctx, "doc_missing", h1.ID, h2.ID); err == nil {
		t.Fatal("GetHistoryItems on missing document succeeded")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
}

func TestDocumentHistoryNilDBAndErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	ctx := testContext(t)

	var nilStore *store.DocumentHistoryStore
	nilDBStore := store.NewDocumentHistoryStore(nil, store.DocumentHistoryStoreOptions{UserID: "alice"})
	for name, s := range map[string]*store.DocumentHistoryStore{
		"nil store": nilStore,
		"nil db":    nilDBStore,
	} {
		if _, err := s.CreateHistory(ctx, store.CreateDocumentHistoryInput{
			DocumentID: "doc_alice", EditorData: map[string]any{}, SaveSource: store.DocumentHistorySaveSourceManual,
		}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s CreateHistory error = %v, want ErrNilDB", name, err)
		}
		if _, err := s.GetHistory(ctx, "doc_alice", "head"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s GetHistory error = %v, want ErrNilDB", name, err)
		}
		if _, err := s.GetHistoryItems(ctx, "doc_alice", "head", "head"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s GetHistoryItems error = %v, want ErrNilDB", name, err)
		}
		if _, err := s.ListHistory(ctx, store.ListDocumentHistoryInput{DocumentID: "doc_alice"}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s ListHistory error = %v, want ErrNilDB", name, err)
		}
		if _, err := s.GetLatestHistory(ctx, "doc_alice"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s GetLatestHistory error = %v, want ErrNilDB", name, err)
		}
		if _, err := s.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSourceManual); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s TrimHistoryBySource error = %v, want ErrNilDB", name, err)
		}
	}

	alice := store.NewDocumentHistoryStore(testDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	created, err := alice.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(1)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
	})
	if err != nil {
		t.Fatalf("CreateHistory: %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.CreateHistory(canceled, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(2)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
	}); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("canceled CreateHistory error = %v, want wrapped context.Canceled only", err)
	}
	if _, err := alice.GetHistory(canceled, "doc_alice", created.ID); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("canceled GetHistory error = %v, want wrapped context.Canceled only", err)
	}
	if _, err := alice.ListHistory(canceled, store.ListDocumentHistoryInput{DocumentID: "doc_alice"}); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("canceled ListHistory error = %v, want wrapped context.Canceled only", err)
	}
	if _, err := alice.GetLatestHistory(canceled, "doc_alice"); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("canceled GetLatestHistory error = %v, want wrapped context.Canceled only", err)
	}
	if _, err := alice.TrimHistoryBySource(canceled, "doc_alice", store.DocumentHistorySaveSourceManual); !errors.Is(err, context.Canceled) || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("canceled TrimHistoryBySource error = %v, want wrapped context.Canceled only", err)
	}

	// Closed database connections surface a database error, never not-found.
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close sql.DB: %v", err)
	}
	closedStore := store.NewDocumentHistoryStore(closedDB, store.DocumentHistoryStoreOptions{UserID: "alice"})
	if _, err := closedStore.CreateHistory(ctx, store.CreateDocumentHistoryInput{
		DocumentID: "doc_alice",
		EditorData: map[string]any{"v": float64(2)},
		SaveSource: store.DocumentHistorySaveSourceManual,
		SavedAt:    base,
	}); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("closed-db CreateHistory error = %v, want non-not-found database error", err)
	}
	if _, err := closedStore.GetHistory(ctx, "doc_alice", created.ID); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("closed-db GetHistory error = %v, want non-not-found database error", err)
	}
	if _, err := closedStore.ListHistory(ctx, store.ListDocumentHistoryInput{DocumentID: "doc_alice"}); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("closed-db ListHistory error = %v, want non-not-found database error", err)
	}
	if _, err := closedStore.GetLatestHistory(ctx, "doc_alice"); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("closed-db GetLatestHistory error = %v, want non-not-found database error", err)
	}
	if _, err := closedStore.TrimHistoryBySource(ctx, "doc_alice", store.DocumentHistorySaveSourceManual); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("closed-db TrimHistoryBySource error = %v, want non-not-found database error", err)
	}

	// Identifier-like inputs are bound parameters, not SQL fragments.
	injection := "doc_alice' OR '1'='1"
	if _, err := alice.GetHistory(ctx, injection, created.ID); err == nil {
		t.Fatal("injection document id returned a row")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
	if _, err := alice.GetHistory(ctx, "doc_alice", "hist' OR '1'='1"); err == nil {
		t.Fatal("injection history id returned a row")
	} else {
		requireHistoryError(t, err, store.ErrHistoryNotFound)
	}
	if list, err := alice.ListHistory(ctx, store.ListDocumentHistoryInput{DocumentID: injection}); err != nil || len(list.Items) != 0 {
		t.Fatalf("injection list = %+v, %v; want empty, nil", list, err)
	}
	if _, err := alice.TrimHistoryBySource(ctx, injection, store.DocumentHistorySaveSourceManual); err == nil {
		t.Fatal("injection trim succeeded")
	} else {
		requireHistoryError(t, err, store.ErrDocumentNotFound)
	}
}
