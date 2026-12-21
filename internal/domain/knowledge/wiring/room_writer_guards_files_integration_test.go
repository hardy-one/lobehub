package wiring_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type fakeEditLockChecker struct {
	mu        sync.Mutex
	allow     bool
	err       error
	calls     int
	documents []string
	actors    []app.Actor
	owners    []*string
}

func (f *fakeEditLockChecker) CanWriteDocument(
	_ context.Context,
	actor app.Actor,
	documentID string,
	lockOwnerID *string,
) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.documents = append(f.documents, documentID)
	f.actors = append(f.actors, actor)
	f.owners = append(f.owners, lockOwnerID)
	if f.err != nil {
		return false, f.err
	}
	return f.allow, nil
}

func (f *fakeEditLockChecker) snapshot() (int, []*string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, append([]*string(nil), f.owners...)
}

func insertWiringFile(
	t *testing.T,
	id, userID, workspaceID, name, parentID, visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, metadata, parent_id, workspace_id, visibility)
		VALUES ($1, $2, 'custom/document', $3, 5, 'internal://document/placeholder',
			'{}'::jsonb, $4, $5, $6)`,
		id,
		userID,
		name,
		nullableStringArg(parentID),
		nullableStringArg(workspaceID),
		visibility,
	)
}

type wiringFileRow struct {
	ID         string
	UserID     string
	FileType   string
	Name       string
	Size       int
	URL        string
	Metadata   []byte
	ParentID   sql.NullString
	Workspace  sql.NullString
	Visibility string
	UpdatedAt  time.Time
}

func loadWiringFileRow(t *testing.T, id string) *wiringFileRow {
	t.Helper()
	var row wiringFileRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id, user_id, file_type, name, size, url, metadata,
		       parent_id, workspace_id, visibility, updated_at
		FROM files WHERE id = $1`, id).Scan(
		&row.ID, &row.UserID, &row.FileType, &row.Name, &row.Size, &row.URL,
		&row.Metadata, &row.ParentID, &row.Workspace, &row.Visibility, &row.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatalf("load file %q: %v", id, err)
	}
	return &row
}

func countWiringOutboxFor(t *testing.T, entity, documentID string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT count(*) FROM fts_search_sync_outbox
		WHERE entity = $1 AND document_id = $2`, entity, documentID,
	).Scan(&count); err != nil {
		t.Fatalf("count outbox rows: %v", err)
	}
	return count
}

func TestRoomWriterEditLockAndExpectedUpdatedAtGuards(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{
		ID:          "docs_ws_guard",
		UserID:      "alice",
		WorkspaceID: "ws_1",
		FileType:    core.CustomDocumentFileType,
		Title:       "Shared",
		Content:     ptr("same body"),
		Visibility:  "public",
		EditorData:  editorDataWithText("v1"),
	})
	insertDocument(t, documentFixture{
		ID:          "docs_ws_private",
		UserID:      "alice",
		WorkspaceID: "ws_1",
		FileType:    core.CustomDocumentFileType,
		Title:       "Private",
		Content:     ptr("private body"),
		Visibility:  "private",
	})

	actor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	lock := &fakeEditLockChecker{}
	writer := wiring.NewRoomWriterWithOptions(
		testDB,
		actor,
		wiring.WithRoomWriterEditLockChecker(lock),
	)
	ctx := testContext(t)

	t.Run("locked collaborative body change is rejected", func(t *testing.T) {
		lock.mu.Lock()
		lock.allow = false
		lock.mu.Unlock()
		before := loadDocumentRow(t, "docs_ws_guard")

		_, err := writer.UpdateDocumentThroughRoom(ctx, "docs_ws_guard", app.UpdateDocumentParams{
			Content:     ptr("changed body"),
			LockOwnerID: ptr("session-1"),
		}, actor)
		appErr := requireAppErrorKind(t, err, app.ErrorKindConflict,
			"Document is being edited by another user")
		calls, owners := lock.snapshot()
		if calls != 1 || len(owners) != 1 || owners[0] == nil || *owners[0] != "session-1" {
			t.Fatalf("edit lock calls/owners = %d/%v", calls, owners)
		}
		if appErr.Message() != "Document is being edited by another user" {
			t.Fatalf("conflict message = %q", appErr.Message())
		}
		after := loadDocumentRow(t, "docs_ws_guard")
		requireStringValue(t, after.Content, before.Content.String)
		if !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("locked update changed updated_at")
		}
	})

	t.Run("metadata-only save bypasses the body lock", func(t *testing.T) {
		lock.mu.Lock()
		lock.allow = false
		lock.mu.Unlock()
		beforeCalls, _ := lock.snapshot()
		newTitle := "Renamed"
		result, err := writer.UpdateDocumentThroughRoom(ctx, "docs_ws_guard", app.UpdateDocumentParams{
			Content: ptr("same body"),
			Title:   &newTitle,
		}, actor)
		requireNoError(t, err)
		if result.HistoryAppended || result.SavedAt != nil || !result.Changed {
			t.Fatalf("metadata update result = %+v", result)
		}
		afterCalls, _ := lock.snapshot()
		if afterCalls != beforeCalls {
			t.Fatalf("edit lock called for unchanged body: %d -> %d", beforeCalls, afterCalls)
		}
		requireStringValue(t, loadDocumentRow(t, "docs_ws_guard").Title, "Renamed")
	})

	t.Run("private workspace document never consults the collaborative lock", func(t *testing.T) {
		lock.mu.Lock()
		lock.allow = false
		lock.mu.Unlock()
		beforeCalls, _ := lock.snapshot()
		result, err := writer.UpdateDocumentThroughRoom(ctx, "docs_ws_private", app.UpdateDocumentParams{
			Content: ptr("private changed"),
		}, actor)
		requireNoError(t, err)
		if !result.Changed {
			t.Fatalf("private update = %+v", result)
		}
		afterCalls, _ := lock.snapshot()
		if afterCalls != beforeCalls {
			t.Fatalf("edit lock called for private document")
		}
	})

	t.Run("stale and matching expectedUpdatedAt inside the transaction", func(t *testing.T) {
		lock.mu.Lock()
		lock.allow = true
		lock.mu.Unlock()
		before := loadDocumentRow(t, "docs_ws_guard")
		stale := before.UpdatedAt.Add(-time.Hour)
		_, err := writer.UpdateDocumentThroughRoom(ctx, "docs_ws_guard", app.UpdateDocumentParams{
			Title:             ptr("Stale"),
			ExpectedUpdatedAt: &stale,
		}, actor)
		requireAppErrorKind(t, err, app.ErrorKindConflict,
			"Document has been updated by another session")
		requireStringValue(t, loadDocumentRow(t, "docs_ws_guard").Title, "Renamed")

		current := before.UpdatedAt
		result, err := writer.UpdateDocumentThroughRoom(ctx, "docs_ws_guard", app.UpdateDocumentParams{
			Title:             ptr("Matched"),
			ExpectedUpdatedAt: &current,
		}, actor)
		requireNoError(t, err)
		if !result.UpdatedAt.After(before.UpdatedAt) {
			t.Fatalf("updatedAt = %v, want after %v", result.UpdatedAt, before.UpdatedAt)
		}
		requireStringValue(t, loadDocumentRow(t, "docs_ws_guard").Title, "Matched")
	})
}

func TestRoomWriterConcurrentExpectedUpdatedAtAllowsOneWinner(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{
		ID:         "docs_concurrent",
		UserID:     "alice",
		FileType:   core.CustomDocumentFileType,
		Title:      "Initial",
		Content:    ptr("initial"),
		Visibility: "public",
	})
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewRoomWriterWithOptions(
		testDB,
		actor,
		wiring.WithRoomWriterEditLockChecker(wiring.AllowAllDocumentEditLock{}),
	)
	ctx := testContext(t)
	base := loadDocumentRow(t, "docs_concurrent").UpdatedAt

	start := make(chan struct{})
	type outcome struct {
		title  string
		result app.UpdateDocumentResult
		err    error
	}
	outcomes := make(chan outcome, 2)
	var wg sync.WaitGroup
	for _, title := range []string{"Winner A", "Winner B"} {
		wg.Add(1)
		go func(title string) {
			defer wg.Done()
			<-start
			titleCopy := title
			result, err := writer.UpdateDocumentThroughRoom(ctx, "docs_concurrent", app.UpdateDocumentParams{
				Title:             &titleCopy,
				Content:           ptr("body " + title),
				ExpectedUpdatedAt: &base,
			}, actor)
			outcomes <- outcome{title: title, result: result, err: err}
		}(title)
	}
	close(start)
	wg.Wait()
	close(outcomes)

	var (
		successCount  int
		conflictCount int
		winnerTitle   string
		winnerResult  app.UpdateDocumentResult
	)
	for item := range outcomes {
		if item.err == nil {
			successCount++
			winnerTitle = item.title
			winnerResult = item.result
			continue
		}
		requireAppErrorKind(t, item.err, app.ErrorKindConflict,
			"Document has been updated by another session")
		conflictCount++
	}
	if successCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent outcomes success/conflict = %d/%d, want 1/1", successCount, conflictCount)
	}
	row := loadDocumentRow(t, "docs_concurrent")
	requireStringValue(t, row.Title, winnerTitle)
	if !row.UpdatedAt.Equal(winnerResult.UpdatedAt) {
		t.Fatalf("stored updated_at = %v, winner = %v", row.UpdatedAt, winnerResult.UpdatedAt)
	}
}

func TestRoomWriterSyncsBackingFileRow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFolder(t, "folder_old", "alice", "", "", "", "public", "")
	insertFolder(t, "folder_new", "alice", "", "", "", "public", "")
	insertWiringFile(t, "file_mirror", "alice", "", "Old Name", "folder_old", "public")
	insertDocument(t, documentFixture{
		ID:         "docs_with_file",
		UserID:     "alice",
		FileID:     "file_mirror",
		ParentID:   "folder_old",
		FileType:   core.CustomDocumentFileType,
		Title:      "Old Name",
		Content:    ptr("body"),
		Visibility: "public",
	})
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewRoomWriterWithOptions(
		testDB,
		actor,
		wiring.WithRoomWriterEditLockChecker(wiring.AllowAllDocumentEditLock{}),
	)
	ctx := testContext(t)
	before := loadWiringFileRow(t, "file_mirror")

	result, err := writer.UpdateDocumentThroughRoom(ctx, "docs_with_file", app.UpdateDocumentParams{
		Title:    ptr("New Name"),
		ParentID: app.StringValue("folder_new"),
	}, actor)
	requireNoError(t, err)
	if !result.Changed || result.HistoryAppended || result.SavedAt != nil {
		t.Fatalf("file sync update result = %+v", result)
	}
	after := loadWiringFileRow(t, "file_mirror")
	if after == nil {
		t.Fatal("backing file row disappeared")
	}
	if after.Name != "New Name" || !after.ParentID.Valid ||
		after.ParentID.String != "folder_new" {
		t.Fatalf("backing file after sync = %+v", after)
	}
	if !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("file updated_at = %v, want after %v", after.UpdatedAt, before.UpdatedAt)
	}
	if got := countWiringOutboxFor(t, "files", "file_mirror"); got != 1 {
		t.Fatalf("file outbox rows = %d, want 1", got)
	}

	_, err = writer.UpdateDocumentThroughRoom(ctx, "docs_with_file", app.UpdateDocumentParams{
		ParentID: app.NullString(),
	}, actor)
	requireNoError(t, err)
	detached := loadWiringFileRow(t, "file_mirror")
	if detached == nil || detached.ParentID.Valid {
		t.Fatalf("detached backing file = %+v, want NULL parent_id", detached)
	}
}

func TestDocumentWriterCreatesKnowledgeBaseMirrorFile(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_mirror", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertFolder(t, "docs_folder", "alice", "ws_1", "kb_mirror", "", "private", "")

	actor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	writer := wiring.NewDocumentWriter(testDB, actor)
	ctx := testContext(t)
	content := "hello mirror"
	created, err := writer.CreateDocument(ctx, app.CreateDocumentParams{
		Content:         &content,
		FileType:        ptr(core.CustomDocumentFileType),
		KnowledgeBaseID: "kb_mirror",
		Metadata: map[string]any{
			"agentShare": map[string]any{"shareId": "forged"},
			"tag":        "mirror",
		},
		ParentID:   "docs_folder",
		Title:      "Mirror Doc",
		Visibility: ptr("public"),
	})
	requireNoError(t, err)
	if created.FileID == "" {
		t.Fatal("created.FileID is empty, want mirror file id")
	}
	if created.Visibility != "private" {
		t.Fatalf("created visibility = %q, want inherited private", created.Visibility)
	}
	fileRow := loadWiringFileRow(t, created.FileID)
	if fileRow == nil {
		t.Fatalf("mirror file %q not found", created.FileID)
	}
	if fileRow.UserID != "alice" || fileRow.FileType != core.CustomDocumentFileType ||
		fileRow.Name != "Mirror Doc" || fileRow.Size != len(content) ||
		fileRow.URL != "internal://document/placeholder" ||
		!fileRow.ParentID.Valid || fileRow.ParentID.String != "docs_folder" ||
		!fileRow.Workspace.Valid || fileRow.Workspace.String != "ws_1" ||
		fileRow.Visibility != "private" {
		t.Fatalf("mirror file row = %+v", fileRow)
	}
	metadata := decodeJSONObject(t, fileRow.Metadata)
	if _, ok := metadata["agentShare"]; ok || metadata["tag"] != "mirror" {
		t.Fatalf("mirror file metadata = %#v", metadata)
	}
	if got := countWiringOutboxFor(t, "files", created.FileID); got != 1 {
		t.Fatalf("mirror file outbox rows = %d, want 1", got)
	}
	if got := countWiringOutboxFor(t, "documents", created.ID); got != 1 {
		t.Fatalf("document outbox rows = %d, want 1", got)
	}
	var linkCount int
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT count(*) FROM knowledge_base_files
		WHERE knowledge_base_id = 'kb_mirror' AND file_id = $1`, created.FileID,
	).Scan(&linkCount); err != nil {
		t.Fatalf("count knowledge_base_files: %v", err)
	}
	if linkCount != 1 {
		t.Fatalf("knowledge_base_files links = %d, want 1", linkCount)
	}

	beforeFiles := countWiringFiles(t)
	folder, err := writer.CreateDocument(ctx, app.CreateDocumentParams{
		FileType:        ptr(core.CustomFolderFileType),
		KnowledgeBaseID: "kb_mirror",
		Metadata:        map[string]any{"tag": "folder"},
		Title:           "Folder In KB",
	})
	requireNoError(t, err)
	if folder.FileID != "" {
		t.Fatalf("folder FileID = %q, want empty", folder.FileID)
	}
	if got := countWiringFiles(t); got != beforeFiles {
		t.Fatalf("folder creation changed file rows: %d -> %d", beforeFiles, got)
	}
	folderMetadata := folder.Metadata
	if folderMetadata["knowledgeBaseId"] != "kb_mirror" || folderMetadata["tag"] != "folder" {
		t.Fatalf("folder metadata = %#v", folderMetadata)
	}
}

func countWiringFiles(t *testing.T) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM files`).Scan(&count); err != nil {
		t.Fatalf("count files: %v", err)
	}
	return count
}
