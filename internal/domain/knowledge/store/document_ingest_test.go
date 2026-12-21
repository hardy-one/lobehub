package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func ingestDocumentInput(fileID, title string) store.CreateDocumentRecord {
	file := fileID
	docTitle := title
	return store.CreateDocumentRecord{
		FileID:     &file,
		FileType:   core.CustomDocumentFileType,
		Title:      &docTitle,
		Filename:   &docTitle,
		Source:     "files/" + fileID + ".pdf",
		SourceType: "file",
		Metadata:   map[string]any{"mimeType": "application/pdf"},
	}
}

func TestDocumentStoreFindOrCreateByFileIDIdempotent(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertFileRow(t, fileFixture{
		ID: "file_new", UserID: "alice", Name: "report.pdf", URL: "files/alice/report.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "file_existing", UserID: "alice", Name: "existing.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "file_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Name: "shared.pdf",
	})
	insertDocument(t, documentFixture{
		ID: "existing_doc", UserID: "alice", FileID: "file_existing",
		FileType: core.CustomDocumentFileType, Title: "Existing",
		Filename: "Existing", Source: "files/existing.pdf", SourceType: "file",
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	created, wasCreated, err := alice.FindOrCreateByFileID(
		ctx, ingestDocumentInput("file_new", "Report"),
	)
	if err != nil {
		t.Fatalf("FindOrCreateByFileID(new) error: %v", err)
	}
	if !wasCreated || created == nil {
		t.Fatalf("FindOrCreateByFileID(new) = (%+v, %v), want created", created, wasCreated)
	}
	if created.ID == "" || created.FileID != "file_new" ||
		created.FileType != core.CustomDocumentFileType ||
		created.Title != "Report" || created.Filename != "Report" ||
		created.Source != "files/file_new.pdf" || created.SourceType != "file" ||
		created.UserID != "alice" || created.WorkspaceID != "" {
		t.Fatalf("created document = %+v", created)
	}
	requireJSONEqual(t, "created metadata", created.Metadata, map[string]any{
		"mimeType": "application/pdf",
	})
	if got := countRows(t, "documents", "file_id = $1", "file_new"); got != 1 {
		t.Fatalf("documents for file_new = %d, want 1", got)
	}
	if got := countRows(
		t, "fts_search_sync_outbox", "entity = 'documents' AND document_id = $1", created.ID,
	); got != 1 {
		t.Fatalf("document outbox rows = %d, want 1", got)
	}

	again, wasCreated, err := alice.FindOrCreateByFileID(
		ctx, ingestDocumentInput("file_new", "Changed Title"),
	)
	if err != nil {
		t.Fatalf("FindOrCreateByFileID(replay) error: %v", err)
	}
	if wasCreated || again == nil || again.ID != created.ID || again.Title != "Report" {
		t.Fatalf("FindOrCreateByFileID(replay) = (%+v, %v), want existing %s", again, wasCreated, created.ID)
	}
	if got := countRows(t, "documents", "file_id = $1", "file_new"); got != 1 {
		t.Fatalf("documents after replay = %d, want 1", got)
	}
	if got := countRows(
		t, "fts_search_sync_outbox", "entity = 'documents' AND document_id = $1", created.ID,
	); got != 1 {
		t.Fatalf("outbox rows after replay = %d, want 1", got)
	}

	existing, wasCreated, err := alice.FindOrCreateByFileID(
		ctx, ingestDocumentInput("file_existing", "Replacement"),
	)
	if err != nil {
		t.Fatalf("FindOrCreateByFileID(existing) error: %v", err)
	}
	if wasCreated || existing == nil || existing.ID != "existing_doc" ||
		existing.Title != "Existing" {
		t.Fatalf("FindOrCreateByFileID(existing) = (%+v, %v)", existing, wasCreated)
	}
	if got := countRows(t, "documents", "file_id = $1", "file_existing"); got != 1 {
		t.Fatalf("documents for file_existing = %d, want 1", got)
	}

	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	wsDoc, wasCreated, err := aliceWS.FindOrCreateByFileID(
		ctx, ingestDocumentInput("file_ws", "Shared"),
	)
	if err != nil || !wasCreated || wsDoc == nil || wsDoc.WorkspaceID != "ws_1" {
		t.Fatalf("alice workspace FindOrCreateByFileID = (%+v, %v, %v)", wsDoc, wasCreated, err)
	}
	sameDoc, wasCreated, err := bobWS.FindOrCreateByFileID(
		ctx, ingestDocumentInput("file_ws", "Bob copy"),
	)
	if err != nil || wasCreated || sameDoc == nil || sameDoc.ID != wsDoc.ID {
		t.Fatalf("bob workspace FindOrCreateByFileID = (%+v, %v, %v)", sameDoc, wasCreated, err)
	}
}

func TestDocumentStoreFindOrCreateByFileIDConcurrent(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFileRow(t, fileFixture{ID: "file_race", UserID: "alice", Name: "race.pdf"})

	ctx := testContext(t)
	const callers = 4
	start := make(chan struct{})
	results := make([]*store.DocumentRecord, callers)
	createdFlags := make([]bool, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			docStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
				UserID: "alice",
			})
			results[index], createdFlags[index], errs[index] = docStore.FindOrCreateByFileID(
				ctx, ingestDocumentInput("file_race", "Race"),
			)
		}(i)
	}
	close(start)
	wg.Wait()

	createdCount := 0
	var documentID string
	for i := 0; i < callers; i++ {
		if errs[i] != nil {
			t.Fatalf("caller %d error: %v", i, errs[i])
		}
		if results[i] == nil || results[i].ID == "" {
			t.Fatalf("caller %d result = %+v", i, results[i])
		}
		if documentID == "" {
			documentID = results[i].ID
		} else if results[i].ID != documentID {
			t.Fatalf("caller %d document id = %s, want %s", i, results[i].ID, documentID)
		}
		if createdFlags[i] {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("created count = %d, want exactly 1", createdCount)
	}
	if got := countRows(t, "documents", "file_id = $1", "file_race"); got != 1 {
		t.Fatalf("documents for file_race = %d, want 1", got)
	}
}

func TestDocumentStoreFindOrCreateByFileIDValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	for _, input := range []store.CreateDocumentRecord{
		{FileType: core.CustomDocumentFileType},
		{FileID: ptr("   "), FileType: core.CustomDocumentFileType},
	} {
		_, _, err := alice.FindOrCreateByFileID(ctx, input)
		requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	}

	nilDB := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"})
	if _, _, err := nilDB.FindOrCreateByFileID(
		ctx, ingestDocumentInput("file_x", "x"),
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := alice.FindOrCreateByFileID(
		canceled, ingestDocumentInput("file_x", "x"),
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v, want context.Canceled", err)
	}
}
