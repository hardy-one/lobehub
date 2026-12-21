package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestChunkStoreBulkCreateRoundTripAndFileQueries(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFile(t, "file_1", "alice", nil)

	now := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	alice := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return now },
	})
	explicitID := uuid.NewString()
	explicitType := "DocumentChunk"
	inputs := []store.ChunkInput{
		{
			ID:       explicitID,
			Text:     ptr("first"),
			Abstract: ptr("abstract"),
			Metadata: map[string]any{
				"pageNumber": float64(3),
				"nested":     map[string]any{"x": "y"},
				"tags":       []any{"a", float64(2)},
			},
			Index:    intPtr(2),
			Type:     &explicitType,
			ClientID: ptr("client-1"),
		},
		{Index: intPtr(0)},
		{
			Text:     ptr(""),
			Abstract: ptr(""),
			Metadata: map[string]any{},
			Index:    intPtr(1),
			Type:     ptr(""),
			ClientID: ptr(""),
		},
		{
			Text:     ptr("Table text"),
			Metadata: map[string]any{"text_as_html": "<table><tr><td>1</td></tr></table>"},
			Index:    intPtr(3),
			Type:     ptr("Table"),
		},
	}

	got, err := alice.BulkCreate(testContext(t), inputs, "file_1")
	if err != nil {
		t.Fatalf("BulkCreate: %v", err)
	}
	if len(got) != len(inputs) {
		t.Fatalf("len(BulkCreate) = %d, want %d", len(got), len(inputs))
	}
	if got[0].ID != explicitID {
		t.Fatalf("returned first id = %q, want explicit %q", got[0].ID, explicitID)
	}
	for i := 1; i < len(got); i++ {
		if _, err := uuid.Parse(got[i].ID); err != nil {
			t.Fatalf("generated chunk id %q is not a UUID: %v", got[i].ID, err)
		}
	}
	if got[0].UserID == nil || *got[0].UserID != "alice" || got[0].WorkspaceID != nil {
		t.Fatalf("scope columns = user %v workspace %v", got[0].UserID, got[0].WorkspaceID)
	}
	if !got[0].AccessedAt.Equal(now) || !got[0].CreatedAt.Equal(now) ||
		!got[0].UpdatedAt.Equal(now) {
		t.Fatalf("timestamps = %v/%v/%v, want %v",
			got[0].AccessedAt, got[0].CreatedAt, got[0].UpdatedAt, now)
	}
	if got[0].Metadata["pageNumber"] != float64(3) {
		t.Fatalf("metadata pageNumber = %#v", got[0].Metadata["pageNumber"])
	}
	nested, ok := got[0].Metadata["nested"].(map[string]any)
	if !ok || nested["x"] != "y" {
		t.Fatalf("metadata nested = %#v", got[0].Metadata["nested"])
	}
	if got[1].Text != nil || got[1].Abstract != nil || got[1].Metadata != nil ||
		got[1].Type != nil || got[1].ClientID != nil {
		t.Fatalf("NULL chunk fields were not preserved: %+v", got[1])
	}
	if got[1].Index == nil || *got[1].Index != 0 {
		t.Fatalf("NULL-vs-zero index = %v", got[1].Index)
	}
	if got[2].Text == nil || *got[2].Text != "" ||
		got[2].Abstract == nil || *got[2].Abstract != "" ||
		got[2].Metadata == nil || len(got[2].Metadata) != 0 ||
		got[2].ClientID == nil || *got[2].ClientID != "" {
		t.Fatalf("empty-string/empty-json values were not preserved: %+v", got[2])
	}

	if links := countDBRows(t,
		`SELECT count(*) FROM file_chunks WHERE file_id = $1 AND user_id = $2
			AND workspace_id IS NULL`, "file_1", "alice"); links != len(inputs) {
		t.Fatalf("file_chunks count = %d, want %d", links, len(inputs))
	}

	byID, err := alice.FindByID(testContext(t), explicitID)
	if err != nil || byID == nil {
		t.Fatalf("FindByID = (%+v, %v)", byID, err)
	}
	if byID.Text == nil || *byID.Text != "first" || byID.Type == nil ||
		*byID.Type != "DocumentChunk" {
		t.Fatalf("FindByID fields = %+v", byID)
	}

	fileChunks, err := alice.FindByFileID(testContext(t), "file_1", 0)
	if err != nil {
		t.Fatalf("FindByFileID: %v", err)
	}
	if len(fileChunks) != 4 {
		t.Fatalf("FindByFileID len = %d, want 4", len(fileChunks))
	}
	wantOrder := []int{0, 1, 2, 3}
	for i, want := range wantOrder {
		if fileChunks[i].Index == nil || *fileChunks[i].Index != want {
			t.Fatalf("FindByFileID[%d].Index = %v, want %d",
				i, fileChunks[i].Index, want)
		}
	}
	if fileChunks[2].PageNumber != float64(3) {
		t.Fatalf("pageNumber = %#v, want 3", fileChunks[2].PageNumber)
	}
	if fileChunks[0].PageNumber != nil {
		t.Fatalf("nil-metadata pageNumber = %#v, want nil", fileChunks[0].PageNumber)
	}

	texts, err := alice.GetChunksTextByFileID(testContext(t), "file_1")
	if err != nil {
		t.Fatalf("GetChunksTextByFileID: %v", err)
	}
	if len(texts) != 2 {
		t.Fatalf("GetChunksTextByFileID len = %d, want 2: %#v", len(texts), texts)
	}
	if texts[0].ID != explicitID || texts[0].Text != "first" {
		t.Fatalf("texts[0] = %+v", texts[0])
	}
	wantTable := "Table text\n\ncontent in Table html is below:\n" +
		"<table><tr><td>1</td></tr></table>\n"
	if texts[1].Text != wantTable {
		t.Fatalf("table text = %q, want %q", texts[1].Text, wantTable)
	}

	count, err := alice.CountByFileID(testContext(t), "file_1")
	if err != nil || count != 4 {
		t.Fatalf("CountByFileID = (%d, %v), want 4", count, err)
	}
	counts, err := alice.CountByFileIDs(
		testContext(t), []string{"file_1", "missing", "file_1"},
	)
	if err != nil {
		t.Fatalf("CountByFileIDs: %v", err)
	}
	if len(counts) != 1 || counts[0].ID != "file_1" || counts[0].Count != 4 {
		t.Fatalf("CountByFileIDs = %+v", counts)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.BulkCreate(canceled, nil, "file_1"); err != nil {
		t.Fatalf("empty BulkCreate queried the database: %v", err)
	}
	if _, err := alice.CountByFileIDs(canceled, nil); err != nil {
		t.Fatalf("empty CountByFileIDs queried the database: %v", err)
	}
}

func TestChunkStoreFilePaginationAndTableFallback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFile(t, "file_pages", "alice", nil)
	alice := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})

	inputs := make([]store.ChunkInput, 25)
	for i := range inputs {
		inputs[i] = store.ChunkInput{
			Text:  ptr(fmt.Sprintf("chunk-%d", i)),
			Index: intPtr(i),
		}
	}
	if _, err := alice.BulkCreate(testContext(t), inputs, "file_pages"); err != nil {
		t.Fatalf("BulkCreate: %v", err)
	}

	page0, err := alice.FindByFileID(testContext(t), "file_pages", 0)
	if err != nil || len(page0) != 20 {
		t.Fatalf("page 0 = (len %d, %v)", len(page0), err)
	}
	page1, err := alice.FindByFileID(testContext(t), "file_pages", 1)
	if err != nil || len(page1) != 5 {
		t.Fatalf("page 1 = (len %d, %v)", len(page1), err)
	}
	for i, rec := range page1 {
		if rec.Index == nil || *rec.Index != 20+i {
			t.Fatalf("page1[%d].Index = %v, want %d", i, rec.Index, 20+i)
		}
	}
	page2, err := alice.FindByFileID(testContext(t), "file_pages", 2)
	if err != nil || len(page2) != 0 {
		t.Fatalf("page 2 = (len %d, %v)", len(page2), err)
	}
	if _, err := alice.FindByFileID(testContext(t), "file_pages", -1); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("negative page error = %v, want ErrInvalidInput", err)
	}

	got, err := alice.BulkCreate(testContext(t), []store.ChunkInput{{
		Text:  ptr("table without html"),
		Index: intPtr(100),
		Type:  ptr("Table"),
	}}, "file_pages")
	if err != nil {
		t.Fatalf("BulkCreate table chunk: %v", err)
	}
	tableTexts, err := alice.GetChunksTextByFileID(testContext(t), "file_pages")
	if err != nil {
		t.Fatalf("GetChunksTextByFileID table fallback: %v", err)
	}
	want := "table without html\n\ncontent in Table html is below:\nundefined\n"
	found := false
	for _, item := range tableTexts {
		if item.ID == got[0].ID {
			found = true
			if item.Text != want {
				t.Fatalf("table fallback text = %q, want %q", item.Text, want)
			}
		}
	}
	if !found {
		t.Fatalf("table chunk %s not returned", got[0].ID)
	}
}

func TestChunkStoreBulkCreateBatchingAndRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFile(t, "file_batch", "alice", nil)
	alice := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})

	total := store.ChunkInsertBatchSize*2 + 7
	inputs := make([]store.ChunkInput, total)
	for i := range inputs {
		inputs[i] = store.ChunkInput{
			Text:  ptr(fmt.Sprintf("chunk-%d", i)),
			Index: intPtr(i),
		}
	}
	created, err := alice.BulkCreate(testContext(t), inputs, "file_batch")
	if err != nil {
		t.Fatalf("BulkCreate %d rows: %v", total, err)
	}
	if len(created) != total {
		t.Fatalf("len(created) = %d, want %d", len(created), total)
	}
	for i, rec := range created {
		if rec.Index == nil || *rec.Index != i {
			t.Fatalf("created[%d].Index = %v, want %d", i, rec.Index, i)
		}
	}
	if rows := countDBRows(t,
		`SELECT count(*) FROM chunks WHERE user_id = 'alice' AND workspace_id IS NULL`,
	); rows != total {
		t.Fatalf("chunks count = %d, want %d", rows, total)
	}
	if links := countDBRows(t,
		`SELECT count(*) FROM file_chunks WHERE file_id = 'file_batch'`,
	); links != total {
		t.Fatalf("file_chunks count = %d, want %d", links, total)
	}
	lastPage, err := alice.FindByFileID(
		testContext(t), "file_batch", (total-1)/store.ChunkFilePageSize,
	)
	if err != nil || len(lastPage) == 0 || *lastPage[len(lastPage)-1].Index != total-1 {
		t.Fatalf("last page = (len %d, %v)", len(lastPage), err)
	}

	insertFile(t, "file_rollback", "alice", nil)
	rollbackInputs := make([]store.ChunkInput, store.ChunkInsertBatchSize+2)
	for i := range rollbackInputs {
		rollbackInputs[i] = store.ChunkInput{
			Text:  ptr(fmt.Sprintf("rollback-%d", i)),
			Index: intPtr(i),
		}
	}
	rollbackInputs[len(rollbackInputs)-1].ID = "not-a-uuid"
	_, err = alice.BulkCreate(testContext(t), rollbackInputs, "file_rollback")
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	if rows := countDBRows(t,
		`SELECT count(*) FROM chunks WHERE text LIKE 'rollback-%'`,
	); rows != 0 {
		t.Fatalf("rolled-back chunk rows = %d, want 0", rows)
	}
	if links := countDBRows(t,
		`SELECT count(*) FROM file_chunks WHERE file_id = 'file_rollback'`,
	); links != 0 {
		t.Fatalf("rolled-back file_chunks = %d, want 0", links)
	}
	if rows := countDBRows(t,
		`SELECT count(*) FROM chunks WHERE user_id = 'alice' AND workspace_id IS NULL`,
	); rows != total {
		t.Fatalf("existing chunks after rollback = %d, want %d", rows, total)
	}
}

func TestChunkStoreGetChunksTextByDocumentID(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertDocument(t, documentFixture{ID: "docs_live", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "docs_deleted", UserID: "alice", IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{ID: "docs_bob", UserID: "bob"})

	alice := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})
	tableMetadata := map[string]any{
		"text_as_html": "<table><tr><td>1</td></tr></table>",
	}
	created, err := alice.ReplaceByDocumentID(testContext(t), "docs_live", []store.DocumentChunkInput{
		{Chunk: store.ChunkInput{Text: ptr("second"), Index: intPtr(2)}},
		{Chunk: store.ChunkInput{Text: ptr(""), Index: intPtr(1)}},
		{Chunk: store.ChunkInput{Text: ptr("first"), Index: intPtr(0)}},
		{Chunk: store.ChunkInput{
			Text:     ptr("Table text"),
			Metadata: tableMetadata,
			Index:    intPtr(3),
			Type:     ptr("Table"),
		}},
	})
	if err != nil {
		t.Fatalf("ReplaceByDocumentID: %v", err)
	}
	if len(created) != 4 {
		t.Fatalf("created chunks = %d, want 4", len(created))
	}

	if _, err := alice.ReplaceByDocumentID(
		testContext(t), "docs_deleted",
		[]store.DocumentChunkInput{{Chunk: store.ChunkInput{Text: ptr("gone")}}},
	); err != nil {
		t.Fatalf("ReplaceByDocumentID deleted: %v", err)
	}

	texts, err := alice.GetChunksTextByDocumentID(testContext(t), "docs_live")
	if err != nil {
		t.Fatalf("GetChunksTextByDocumentID: %v", err)
	}
	want := []string{
		"first",
		"second",
		"Table text\n\ncontent in Table html is below:\n<table><tr><td>1</td></tr></table>\n",
	}
	if len(texts) != len(want) {
		t.Fatalf("chunk texts = %#v, want %d items", texts, len(want))
	}
	for index, text := range want {
		if texts[index].Text != text {
			t.Fatalf("chunk text[%d] = %q, want %q", index, texts[index].Text, text)
		}
	}

	if deleted, err := alice.GetChunksTextByDocumentID(
		testContext(t), "docs_deleted",
	); err != nil || len(deleted) != 0 {
		t.Fatalf("deleted document chunks = (%#v, %v), want empty", deleted, err)
	}
	bob := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "bob"})
	if crossUser, err := bob.GetChunksTextByDocumentID(
		testContext(t), "docs_live",
	); err != nil || len(crossUser) != 0 {
		t.Fatalf("cross-user document chunks = (%#v, %v), want empty", crossUser, err)
	}
	if bobChunks, err := bob.GetChunksTextByDocumentID(
		testContext(t), "docs_bob",
	); err != nil || len(bobChunks) != 0 {
		t.Fatalf("bob empty document chunks = (%#v, %v), want empty", bobChunks, err)
	}

	nilDB := store.NewChunkStore(nil, store.ChunkStoreOptions{UserID: "alice"})
	if _, err := nilDB.GetChunksTextByDocumentID(
		context.Background(), "docs_live",
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB GetChunksTextByDocumentID error = %v, want ErrNilDB", err)
	}
}

func TestChunkStoreScopeIsolationConstraintsAndErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{ID: "f_ap", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_bp", UserID: "bob"})
	insertFileRow(t, fileFixture{ID: "f_aw1", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertFileRow(t, fileFixture{ID: "f_bw1", UserID: "bob", WorkspaceID: ptr("ws_1")})
	insertFileRow(t, fileFixture{ID: "f_cw2", UserID: "carol", WorkspaceID: ptr("ws_2")})

	alicePersonal := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})
	bobPersonal := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "bob"})
	aliceWS1 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})
	aliceBlank := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})

	createOne := func(s *store.ChunkStore, fileID, text string) store.ChunkRecord {
		t.Helper()
		records, err := s.BulkCreate(testContext(t), []store.ChunkInput{
			{Text: ptr(text)},
		}, fileID)
		if err != nil {
			t.Fatalf("BulkCreate %s/%s: %v", fileID, text, err)
		}
		return records[0]
	}
	ap := createOne(alicePersonal, "f_ap", "alice personal")
	bp := createOne(bobPersonal, "f_bp", "bob personal")
	aw1 := createOne(aliceWS1, "f_aw1", "alice ws1")
	bw1 := createOne(bobWS1, "f_bw1", "bob ws1")
	cw2 := createOne(carolWS2, "f_cw2", "carol ws2")

	assertVisible := func(s *store.ChunkStore, id string, visible bool) {
		t.Helper()
		rec, err := s.FindByID(testContext(t), id)
		if err != nil {
			t.Fatalf("FindByID(%s): %v", id, err)
		}
		if visible != (rec != nil) {
			t.Fatalf("FindByID(%s) visible = %v, want %v", id, rec != nil, visible)
		}
	}
	assertVisible(alicePersonal, ap.ID, true)
	assertVisible(alicePersonal, bp.ID, false)
	assertVisible(alicePersonal, aw1.ID, false)
	assertVisible(alicePersonal, bw1.ID, false)
	assertVisible(bobPersonal, ap.ID, false)
	assertVisible(aliceWS1, aw1.ID, true)
	assertVisible(aliceWS1, bw1.ID, true)
	assertVisible(aliceWS1, ap.ID, false)
	assertVisible(aliceWS1, cw2.ID, false)
	assertVisible(bobWS1, aw1.ID, true)
	assertVisible(carolWS2, aw1.ID, false)
	assertVisible(carolWS2, cw2.ID, true)
	assertVisible(aliceBlank, ap.ID, true)
	assertVisible(aliceBlank, aw1.ID, false)

	if got, err := aliceBlank.FindByFileID(
		testContext(t), "f_aw1", 0,
	); err != nil || len(got) != 0 {
		t.Fatalf("blank workspace saw workspace chunks: len=%d err=%v", len(got), err)
	}
	if got, err := alicePersonal.FindByFileID(
		testContext(t), "f_bp", 0,
	); err != nil || len(got) != 0 {
		t.Fatalf("personal scope saw bob file chunks: len=%d err=%v", len(got), err)
	}
	if got, err := aliceWS1.FindByFileID(
		testContext(t), "f_bw1", 0,
	); err != nil || len(got) != 1 {
		t.Fatalf("workspace member saw shared file chunks: len=%d err=%v", len(got), err)
	}
	if got, err := carolWS2.FindByFileID(
		testContext(t), "f_aw1", 0,
	); err != nil || len(got) != 0 {
		t.Fatalf("other workspace saw ws1 chunks: len=%d err=%v", len(got), err)
	}

	if affected, err := alicePersonal.Delete(testContext(t), bp.ID); err != nil || affected != 0 {
		t.Fatalf("cross-user Delete = (%d, %v), want 0", affected, err)
	}
	if affected, err := carolWS2.Delete(testContext(t), aw1.ID); err != nil || affected != 0 {
		t.Fatalf("cross-workspace Delete = (%d, %v), want 0", affected, err)
	}
	assertVisible(bobPersonal, bp.ID, true)
	assertVisible(aliceWS1, aw1.ID, true)

	before := countDBRows(t, `SELECT count(*) FROM chunks`)
	_, err := alicePersonal.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("missing file")},
	}, "missing-file")
	requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if after := countDBRows(t, `SELECT count(*) FROM chunks`); after != before {
		t.Fatalf("failed file link changed chunk count: %d -> %d", before, after)
	}

	_, err = alicePersonal.BulkCreate(testContext(t), []store.ChunkInput{
		{ID: "not-a-uuid", Text: ptr("bad id")},
	}, "f_ap")
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	_, err = alicePersonal.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("dup one"), ClientID: ptr("dup-client")},
	}, "f_ap")
	if err != nil {
		t.Fatalf("create first duplicate client chunk: %v", err)
	}
	_, err = alicePersonal.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("dup two"), ClientID: ptr("dup-client")},
	}, "f_ap")
	writeErr := requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if writeErr.Constraint != "chunks_client_id_user_id_unique" {
		t.Fatalf("conflict constraint = %q", writeErr.Constraint)
	}

	if _, err := alicePersonal.FindByID(testContext(t), "not-a-uuid"); err == nil {
		t.Fatal("invalid chunk id lookup returned no error")
	} else if errors.Is(err, store.ErrNotFound) {
		t.Fatalf("invalid chunk id error masqueraded as not-found: %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alicePersonal.FindByID(canceled, ap.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByID error = %v, want context.Canceled", err)
	}
	_, err = alicePersonal.BulkCreate(canceled, []store.ChunkInput{
		{Text: ptr("canceled write")},
	}, "f_ap")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled BulkCreate error = %v, want context.Canceled", err)
	}

	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open closed-DB fixture: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close closed-DB fixture: %v", err)
	}
	closedStore := store.NewChunkStore(closedDB, store.ChunkStoreOptions{UserID: "alice"})
	if _, err := closedStore.FindByID(testContext(t), ap.ID); err == nil {
		t.Fatal("closed DB FindByID returned no error")
	}
	if _, err := closedStore.Delete(testContext(t), ap.ID); err == nil {
		t.Fatal("closed DB Delete returned no error")
	}

	nilDB := store.NewChunkStore(nil, store.ChunkStoreOptions{UserID: "alice"})
	if _, err := nilDB.BulkCreate(context.Background(), nil, "f_ap"); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil DB BulkCreate error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindByID(context.Background(), ap.ID); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil DB FindByID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindByFileID(context.Background(), "f_ap", 0); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil DB FindByFileID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.Delete(context.Background(), ap.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB Delete error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.DeleteOrphanChunks(context.Background()); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil DB DeleteOrphanChunks error = %v, want ErrNilDB", err)
	}
	var nilStore *store.ChunkStore
	if _, err := nilStore.CountByFileID(context.Background(), "f_ap"); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil store CountByFileID error = %v, want ErrNilDB", err)
	}
}
