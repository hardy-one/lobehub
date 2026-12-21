package api_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func apiEditorTextJSON(t *testing.T, value string) string {
	t.Helper()
	encoded, err := json.Marshal(map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{
					"type": "paragraph",
					"children": []any{
						map[string]any{"type": "text", "text": value, "version": 1},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal editor data: %v", err)
	}
	return string(encoded)
}

func apiMentionNode(id string) map[string]any {
	return map[string]any{
		"type":     "mention",
		"metadata": map[string]any{"type": "member", "id": id},
	}
}

func apiMentionJSON(t *testing.T, accepted []string, pending ...string) string {
	t.Helper()
	acceptedNodes := make([]any, 0, len(accepted))
	for _, id := range accepted {
		acceptedNodes = append(acceptedNodes, apiMentionNode(id))
	}
	children := []any{
		map[string]any{"type": "paragraph", "children": acceptedNodes},
	}
	if len(pending) > 0 {
		pendingNodes := make([]any, 0, len(pending))
		for _, id := range pending {
			pendingNodes = append(pendingNodes, apiMentionNode(id))
		}
		children = append(children, map[string]any{
			"type":     "diff",
			"diffType": "add",
			"children": []any{
				map[string]any{"type": "paragraph", "children": pendingNodes},
			},
		})
	}
	encoded, err := json.Marshal(map[string]any{
		"root": map[string]any{"type": "root", "children": children},
	})
	if err != nil {
		t.Fatalf("marshal mention editor data: %v", err)
	}
	return string(encoded)
}

type apiHistoryState struct {
	ID         string
	SaveSource string
	EditorData []byte
	SavedAt    time.Time
}

func apiLatestHistory(t *testing.T, documentID string) *apiHistoryState {
	t.Helper()
	var row apiHistoryState
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id, save_source, editor_data, saved_at
		FROM document_histories
		WHERE document_id = $1
		ORDER BY saved_at DESC, id DESC
		LIMIT 1`, documentID).Scan(
		&row.ID, &row.SaveSource, &row.EditorData, &row.SavedAt,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatalf("load latest history %q: %v", documentID, err)
	}
	return &row
}

func apiHistoryCount(t *testing.T, documentID string) int {
	t.Helper()
	return writeCount(t, `SELECT count(*) FROM document_histories WHERE document_id = $1`, documentID)
}

func apiEditorTextValue(t *testing.T, raw []byte) string {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode editor data %s: %v", raw, err)
	}
	root, _ := value["root"].(map[string]any)
	children, _ := root["children"].([]any)
	if len(children) == 0 {
		return ""
	}
	paragraph, _ := children[0].(map[string]any)
	leaves, _ := paragraph["children"].([]any)
	if len(leaves) == 0 {
		return ""
	}
	text, _ := leaves[0].(map[string]any)
	valueText, _ := text["text"].(string)
	return valueText
}

func TestUpdateDocumentPGWriteSideHistoryAutosaveRestore(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	doc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:      "History Doc",
		EditorData: stringPointer(apiEditorTextJSON(t, "v1")),
	})
	if apiHistoryCount(t, doc.GetId()) != 0 {
		t.Fatal("create wrote history rows")
	}

	first := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiEditorTextJSON(t, "v2")),
	})
	if !first.GetHistoryAppended() || first.SavedAt == nil ||
		first.SavedAt.AsTime().UnixMilli() != first.GetUpdatedAt().AsTime().UnixMilli() {
		t.Fatalf("first update = %+v", first)
	}
	hist := apiLatestHistory(t, doc.GetId())
	if hist == nil || hist.SaveSource != "autosave" ||
		!hist.SavedAt.Equal(first.GetUpdatedAt().AsTime()) ||
		apiEditorTextValue(t, hist.EditorData) != "v1" {
		t.Fatalf("first history row = %+v", hist)
	}
	firstHistoryID := hist.ID

	// Re-sending the same accepted editorData updates the raw body but
	// appends no history and omits saved_at.
	same := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiEditorTextJSON(t, "v2")),
		Title:      stringPointer("History Doc Renamed"),
	})
	if same.GetHistoryAppended() || same.SavedAt != nil {
		t.Fatalf("unchanged editorData update = %+v", same)
	}
	if got := apiHistoryCount(t, doc.GetId()); got != 1 {
		t.Fatalf("history rows after unchanged editorData = %d, want 1", got)
	}

	// Pin both timestamps to the middle of the 10-minute grid bucket so the
	// third update deterministically coalesces into the first autosave row.
	bucketMid := time.Now().Truncate(10 * time.Minute).Add(5 * time.Minute)
	if !bucketMid.After(time.Now()) {
		bucketMid = bucketMid.Add(10 * time.Minute)
	}
	execSQL(t, `UPDATE documents SET updated_at = $1 WHERE id = $2`, bucketMid, doc.GetId())
	execSQL(t, `UPDATE document_histories SET saved_at = $1 WHERE id = $2`,
		bucketMid, firstHistoryID)

	coalesced := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiEditorTextJSON(t, "v3")),
	})
	if !coalesced.GetHistoryAppended() || coalesced.SavedAt == nil ||
		!coalesced.SavedAt.AsTime().Equal(coalesced.GetUpdatedAt().AsTime()) {
		t.Fatalf("coalesced update = %+v", coalesced)
	}
	if got := apiHistoryCount(t, doc.GetId()); got != 1 {
		t.Fatalf("history rows after autosave coalescing = %d, want 1", got)
	}
	hist = apiLatestHistory(t, doc.GetId())
	if hist == nil || hist.ID != firstHistoryID || hist.SaveSource != "autosave" ||
		!hist.SavedAt.Equal(coalesced.GetUpdatedAt().AsTime()) ||
		apiEditorTextValue(t, hist.EditorData) != "v2" {
		t.Fatalf("coalesced history row = %+v", hist)
	}

	broken := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:                  doc.GetId(),
		EditorData:          stringPointer(apiEditorTextJSON(t, "v4")),
		BreakAutosaveWindow: writeBoolPtr(true),
	})
	if !broken.GetHistoryAppended() || broken.SavedAt == nil {
		t.Fatalf("breakAutosaveWindow update = %+v", broken)
	}
	if got := apiHistoryCount(t, doc.GetId()); got != 2 {
		t.Fatalf("history rows after breakAutosaveWindow = %d, want 2", got)
	}

	restored := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:                   doc.GetId(),
		EditorData:           stringPointer(apiEditorTextJSON(t, "v5")),
		RestoreFromHistoryId: stringPointer("hist_source"),
		SaveSource: ptrSaveSource(
			knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE,
		),
	})
	if !restored.GetHistoryAppended() || restored.SavedAt == nil {
		t.Fatalf("restore update = %+v", restored)
	}
	hist = apiLatestHistory(t, doc.GetId())
	if hist == nil || hist.SaveSource != "restore" ||
		!hist.SavedAt.Equal(restored.GetUpdatedAt().AsTime()) ||
		apiEditorTextValue(t, hist.EditorData) != "v4" {
		t.Fatalf("restore history row = %+v", hist)
	}

	manual := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiEditorTextJSON(t, "v6")),
		SaveSource: ptrSaveSource(
			knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
		),
	})
	if !manual.GetHistoryAppended() || manual.SavedAt == nil {
		t.Fatalf("manual update = %+v", manual)
	}
	hist = apiLatestHistory(t, doc.GetId())
	if hist == nil || hist.SaveSource != "manual" ||
		apiEditorTextValue(t, hist.EditorData) != "v5" {
		t.Fatalf("manual history row = %+v", hist)
	}
	if got := apiHistoryCount(t, doc.GetId()); got != 4 {
		t.Fatalf("final history rows = %d, want 4", got)
	}
}

type apiRecordingMentionNotifier struct {
	mu    sync.Mutex
	calls []app.DocumentMentionParams
}

func (n *apiRecordingMentionNotifier) NotifyDocumentMention(
	_ context.Context,
	params app.DocumentMentionParams,
) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls = append(n.calls, params)
	return nil
}

func (n *apiRecordingMentionNotifier) snapshot() []app.DocumentMentionParams {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]app.DocumentMentionParams(nil), n.calls...)
}

type apiDeferredScheduler struct {
	mu   sync.Mutex
	work []func()
}

func (s *apiDeferredScheduler) ScheduleAfterResponse(work func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.work = append(s.work, work)
}

func (s *apiDeferredScheduler) runAll() {
	s.mu.Lock()
	pending := append([]func(){}, s.work...)
	s.work = nil
	s.mu.Unlock()
	for _, work := range pending {
		work()
	}
}

func TestUpdateDocumentPGMentionDiffNotificationAndAfterResponse(t *testing.T) {
	writeResetDB(t)
	for _, id := range []string{"alice", "bob", "carol", "ghost"} {
		insertUser(t, id)
	}
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ('ws_1', 'ws_1', 'ws_1', 'alice')`)
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "carol", "member")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	notifier := &apiRecordingMentionNotifier{}
	handler := api.NewKnowledgeBaseHandler(
		testDB,
		api.WithKnowledgeBaseWriteOptions(wiring.WithMentionNotifier(notifier)),
	)
	alice := startServer(t, handler, browserActor(t, "alice", "ws_1"))

	doc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:      "Mention Doc",
		EditorData: stringPointer(apiMentionJSON(t, []string{"bob"})),
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	})
	result := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiMentionJSON(t, []string{"bob", "carol"}, "dave")),
	})
	if !result.GetHistoryAppended() || result.SavedAt == nil ||
		!equalStrings(result.GetAddedMentionUserIds(), []string{"carol"}) {
		t.Fatalf("mention update = %+v", result)
	}
	calls := notifier.snapshot()
	if len(calls) != 1 || calls[0].RecipientUserID != "carol" ||
		calls[0].ActorUserID != "alice" || calls[0].DocumentID != doc.GetId() ||
		calls[0].WorkspaceID != "ws_1" ||
		!calls[0].SavedAt.Equal(result.SavedAt.AsTime()) {
		t.Fatalf("mention notifications = %+v", calls)
	}

	// Persisted raw editorData still has the pending 'add' node; a follow-up
	// save without it compares equal on the accepted view and does not re-ping.
	same := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiMentionJSON(t, []string{"bob", "carol"})),
	})
	if same.GetHistoryAppended() || same.SavedAt != nil ||
		len(same.GetAddedMentionUserIds()) != 0 {
		t.Fatalf("unchanged accepted mentions update = %+v", same)
	}
	if got := len(notifier.snapshot()); got != 1 {
		t.Fatalf("mention notifications after unchanged save = %d, want 1", got)
	}

	// A private workspace document still reports the raw diff, but notification
	// re-checks access and suppresses the ping.
	privateDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:      "Private Mentions",
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE),
	})
	privateUpdate := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         privateDoc.GetId(),
		EditorData: stringPointer(apiMentionJSON(t, []string{"bob"})),
	})
	if !equalStrings(privateUpdate.GetAddedMentionUserIds(), []string{"bob"}) {
		t.Fatalf("private mention diff = %v, want [bob]", privateUpdate.GetAddedMentionUserIds())
	}
	if got := len(notifier.snapshot()); got != 1 {
		t.Fatalf("private doc leaked mention notification: %+v", notifier.snapshot())
	}

	// Non-member recipients are skipped by the workspace permissions re-check.
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         doc.GetId(),
		EditorData: stringPointer(apiMentionJSON(t, []string{"bob", "carol", "ghost"})),
	})
	if got := len(notifier.snapshot()); got != 1 {
		t.Fatalf("non-member mention notification = %+v", notifier.snapshot())
	}

	// AfterResponse defers delivery until the host flushes deferred work.
	deferredNotifier := &apiRecordingMentionNotifier{}
	scheduler := &apiDeferredScheduler{}
	deferredHandler := api.NewKnowledgeBaseHandler(
		testDB,
		api.WithKnowledgeBaseWriteOptions(
			wiring.WithMentionNotifier(deferredNotifier),
			wiring.WithAfterResponse(scheduler),
		),
	)
	deferredAlice := startServer(t, deferredHandler, browserActor(t, "alice", "ws_1"))
	deferredDoc := writeCreate(t, ctx, deferredAlice.client, &knowledgev1.CreateDocumentRequest{
		Title:      "Deferred Mentions",
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	})
	writeUpdate(t, ctx, deferredAlice.client, &knowledgev1.UpdateDocumentRequest{
		Id:         deferredDoc.GetId(),
		EditorData: stringPointer(apiMentionJSON(t, []string{"bob"})),
	})
	if got := len(deferredNotifier.snapshot()); got != 0 {
		t.Fatalf("mention ran before AfterResponse flush: %+v", deferredNotifier.snapshot())
	}
	scheduler.runAll()
	if got := len(deferredNotifier.snapshot()); got != 1 {
		t.Fatalf("deferred mention notifications = %d, want 1", got)
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func TestDocumentWritePGMirrorFileAndUpdateSync(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertKnowledgeBaseFixture(t, "kb_files", "alice", "", "public", "", false)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	folderOne := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:           "Folder One",
		FileType:        stringPointer("custom/folder"),
		KnowledgeBaseId: stringPointer("kb_files"),
	})
	if folderOne.GetFileId() != "" {
		t.Fatalf("folder mirror file id = %q, want empty", folderOne.GetFileId())
	}
	if got := scalarCount(t, "files", "1=1"); got != 0 {
		t.Fatalf("folder creation wrote %d file rows", got)
	}

	doc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:           "Mirror Doc",
		Content:         stringPointer("abc"),
		KnowledgeBaseId: stringPointer("kb_files"),
		ParentId:        stringPointer(folderOne.GetId()),
	})
	if doc.GetFileId() == "" {
		t.Fatal("KB document mirror file id is empty")
	}
	fileRow := loadAPIFileRow(t, doc.GetFileId())
	if fileRow == nil {
		t.Fatalf("mirror file %q not found", doc.GetFileId())
	}
	if fileRow.Name != "Mirror Doc" || fileRow.Size != 3 ||
		fileRow.URL != "internal://document/placeholder" ||
		!fileRow.ParentID.Valid || fileRow.ParentID.String != folderOne.GetId() ||
		fileRow.Visibility != "public" {
		t.Fatalf("mirror file row = %+v", fileRow)
	}
	if got := writeCount(t, `SELECT count(*) FROM knowledge_base_files
		WHERE knowledge_base_id = 'kb_files' AND file_id = $1`, doc.GetFileId()); got != 1 {
		t.Fatalf("knowledge_base_files links = %d, want 1", got)
	}

	folderTwo := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:           "Folder Two",
		FileType:        stringPointer("custom/folder"),
		KnowledgeBaseId: stringPointer("kb_files"),
	})
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:       doc.GetId(),
		Title:    stringPointer("Mirror Renamed"),
		ParentId: stringPointer(folderTwo.GetId()),
	})
	fileRow = loadAPIFileRow(t, doc.GetFileId())
	if fileRow == nil || fileRow.Name != "Mirror Renamed" ||
		!fileRow.ParentID.Valid || fileRow.ParentID.String != folderTwo.GetId() {
		t.Fatalf("synced mirror file row = %+v", fileRow)
	}
	beforeMetadataUpdate := fileRow.UpdatedAt
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:       doc.GetId(),
		Metadata: writeMustStruct(t, map[string]any{"k": "v"}),
	})
	afterMetadata := loadAPIFileRow(t, doc.GetFileId())
	if !afterMetadata.UpdatedAt.Equal(beforeMetadataUpdate) {
		t.Fatalf("metadata-only update touched file updated_at: %v -> %v",
			beforeMetadataUpdate, afterMetadata.UpdatedAt)
	}

	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id: doc.GetId(), ParentId: stringPointer(""),
	})
	detached := loadAPIFileRow(t, doc.GetFileId())
	if detached == nil || detached.ParentID.Valid {
		t.Fatalf("detached mirror file = %+v, want NULL parent_id", detached)
	}
}

type apiFileRow struct {
	Name       string
	Size       int
	URL        string
	ParentID   sql.NullString
	Visibility string
	UpdatedAt  time.Time
}

func loadAPIFileRow(t *testing.T, id string) *apiFileRow {
	t.Helper()
	var row apiFileRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT name, size, url, parent_id, visibility, updated_at
		FROM files WHERE id = $1`, id).Scan(
		&row.Name, &row.Size, &row.URL, &row.ParentID, &row.Visibility, &row.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatalf("load api file %q: %v", id, err)
	}
	return &row
}

func insertAPIAgentOperation(
	t *testing.T,
	id, userID, workspaceID, status, agentID, topicID, parentID string,
) {
	t.Helper()
	if workspaceID != "" {
		execSQL(t, `INSERT INTO agent_operations
			(workspace_id, id, user_id, status, agent_id, topic_id, parent_operation_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			workspaceID, id, userID, status, docNullString(agentID),
			docNullString(topicID), docNullString(parentID))
		return
	}
	execSQL(t, `INSERT INTO agent_operations
		(id, user_id, status, agent_id, topic_id, parent_operation_id)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id, userID, status, docNullString(agentID),
		docNullString(topicID), docNullString(parentID))
}

func TestUpdateDocumentPGWorkHookViaOperationID(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ('ws_1', 'ws_1', 'ws_1', 'alice')`)
	writeInsertMember(t, "ws_1", "alice", "owner")
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug)
		VALUES ('agt_1', 'alice', 'Agent 1', 'agt-1')`)
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id) VALUES ('tpc_1', 'alice', 'ws_1')`)
	insertAPIAgentOperation(t, "op_root", "alice", "ws_1", "running", "agt_1", "tpc_1", "")
	insertAPIAgentOperation(t, "op_child", "alice", "ws_1", "running", "agt_1", "tpc_1", "op_root")
	insertAPIAgentOperation(t, "op_done", "alice", "ws_1", "succeeded", "agt_1", "tpc_1", "op_root")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", "ws_1"))

	doc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:       "Run Doc",
		Content:     stringPointer("body"),
		OperationId: stringPointer("op_child"),
	})
	workID, version, changeType, toolName, rootOp := loadAPIWorkVersion(t, doc.GetId())
	if workID == "" || version != 1 || changeType != "created" ||
		toolName != "createDocument" || rootOp != "op_root" {
		t.Fatalf("created work = id=%q v%d %s/%s root=%s", workID, version, changeType, toolName, rootOp)
	}

	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:          doc.GetId(),
		Title:       stringPointer("Run Doc Updated"),
		OperationId: stringPointer("op_child"),
	})
	workID2, version, changeType, toolName, rootOp := loadAPIWorkVersion(t, doc.GetId())
	if workID2 != workID || version != 2 || changeType != "updated" ||
		toolName != "updateDocument" || rootOp != "op_root" {
		t.Fatalf("updated work = id=%q v%d %s/%s root=%s", workID2, version, changeType, toolName, rootOp)
	}

	// Non-running operations do not append a version.
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id:          doc.GetId(),
		Title:       stringPointer("Still No Work"),
		OperationId: stringPointer("op_done"),
	})
	if got := writeCount(t, `SELECT count(*) FROM work_versions WHERE work_id = $1`, workID); got != 2 {
		t.Fatalf("work versions after non-running op = %d, want 2", got)
	}

	// Unknown operations are a no-op and never fail the document write.
	other := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title:       "Missing Op Doc",
		OperationId: stringPointer("op_missing"),
	})
	if got := writeCount(t, `SELECT count(*) FROM works WHERE resource_type = 'document' AND resource_id = $1`,
		other.GetId()); got != 0 {
		t.Fatalf("unknown operation registered %d works", got)
	}
}

func loadAPIWorkVersion(t *testing.T, documentID string) (string, int, string, string, string) {
	t.Helper()
	var (
		workID     string
		version    int
		changeType string
		toolName   string
		rootOp     string
	)
	err := testDB.QueryRowContext(context.Background(), `
		SELECT w.id, v.version, v.change_type, v.tool_name, COALESCE(v.root_operation_id, '')
		FROM works w
		INNER JOIN work_versions v ON v.work_id = w.id
		WHERE w.resource_type = 'document' AND w.resource_id = $1
		ORDER BY v.version DESC
		LIMIT 1`, documentID).Scan(&workID, &version, &changeType, &toolName, &rootOp)
	if err == sql.ErrNoRows {
		return "", 0, "", "", ""
	}
	if err != nil {
		t.Fatalf("load work version for %q: %v", documentID, err)
	}
	return workID, version, changeType, toolName, rootOp
}

type apiEditLockChecker struct {
	mu     sync.Mutex
	allow  bool
	calls  int
	owners []*string
}

func (c *apiEditLockChecker) CanWriteDocument(
	_ context.Context,
	_ app.Actor,
	_ string,
	lockOwnerID *string,
) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.owners = append(c.owners, lockOwnerID)
	return c.allow, nil
}

func (c *apiEditLockChecker) snapshot() (int, []*string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls, append([]*string(nil), c.owners...)
}

func TestUpdateDocumentPGConcurrencyAndEditLock(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	aliceA := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))
	aliceB := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	doc := writeCreate(t, ctx, aliceA.client, &knowledgev1.CreateDocumentRequest{
		Title: "Concurrent",
	})
	base := doc.GetUpdatedAt().AsTime()
	start := make(chan struct{})
	type result struct {
		title string
		err   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for index, server := range []testServer{aliceA, aliceB} {
		wg.Add(1)
		go func(index int, server testServer) {
			defer wg.Done()
			<-start
			title := fmt.Sprintf("Winner %d", index)
			_, err := server.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
				Id:                doc.GetId(),
				Title:             stringPointer(title),
				ExpectedUpdatedAt: timestamppb.New(base),
				Content:           stringPointer(fmt.Sprintf("body %d", index)),
			}))
			results <- result{title: title, err: err}
		}(index, server)
	}
	close(start)
	wg.Wait()
	close(results)

	successes := 0
	conflicts := 0
	winner := ""
	for item := range results {
		if item.err == nil {
			successes++
			winner = item.title
			continue
		}
		connectErr := requireCode(t, item.err, connect.CodeAborted)
		if !strings.Contains(connectErr.Message(), "Document has been updated by another session") {
			t.Fatalf("concurrent conflict message = %q", connectErr.Message())
		}
		conflicts++
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent update success/conflict = %d/%d, want 1/1", successes, conflicts)
	}
	if state := writeLoadDocument(t, doc.GetId()); state.Title.String != winner {
		t.Fatalf("stored title = %q, want winning %q", state.Title.String, winner)
	}

	// Collaborative edit lock guard on a workspace document.
	writeResetDB(t)
	insertUser(t, "alice")
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ('ws_1', 'ws_1', 'ws_1', 'alice')`)
	writeInsertMember(t, "ws_1", "alice", "owner")
	lock := &apiEditLockChecker{allow: false}
	handler := api.NewKnowledgeBaseHandler(
		testDB,
		api.WithKnowledgeBaseWriteOptions(wiring.WithEditLockChecker(lock)),
	)
	wsAlice := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	shared := writeCreate(t, ctx, wsAlice.client, &knowledgev1.CreateDocumentRequest{
		Title:      "Shared",
		Content:    stringPointer("same"),
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	})
	owner := "session-1"
	_, err := wsAlice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id:          shared.GetId(),
		Content:     stringPointer("changed"),
		LockOwnerId: &owner,
	}))
	lockErr := requireCode(t, err, connect.CodeAborted)
	if !strings.Contains(lockErr.Message(), "Document is being edited by another user") {
		t.Fatalf("lock conflict message = %q", lockErr.Message())
	}
	calls, owners := lock.snapshot()
	if calls != 1 || len(owners) != 1 || owners[0] == nil || *owners[0] != owner {
		t.Fatalf("edit lock calls/owners = %d/%v", calls, owners)
	}

	// Metadata-only save skips the body lock.
	writeUpdate(t, ctx, wsAlice.client, &knowledgev1.UpdateDocumentRequest{
		Id:    shared.GetId(),
		Title: stringPointer("Renamed While Locked"),
	})
	if callsAfter, _ := lock.snapshot(); callsAfter != 1 {
		t.Fatalf("metadata-only update consulted edit lock: %d calls", callsAfter)
	}

	// Private workspace documents are creator-only and skip the lock.
	privateDoc := writeCreate(t, ctx, wsAlice.client, &knowledgev1.CreateDocumentRequest{
		Title:      "Private",
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE),
	})
	writeUpdate(t, ctx, wsAlice.client, &knowledgev1.UpdateDocumentRequest{
		Id:      privateDoc.GetId(),
		Content: stringPointer("private changed"),
	})
	if callsAfter, _ := lock.snapshot(); callsAfter != 1 {
		t.Fatalf("private document update consulted edit lock: %d calls", callsAfter)
	}
}
