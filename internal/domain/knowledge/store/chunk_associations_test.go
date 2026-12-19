package store_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestChunkStoreDocumentAndKnowledgeBaseAssociations(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertFileRow(t, fileFixture{ID: "f_ap", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "f_aw1", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_bw1", UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_deleted_ws1", UserID: "alice", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true),
	})
	insertFileRow(t, fileFixture{
		ID: "f_cw2", UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	insertKnowledgeBase(t, "kb_personal", "alice", nil)
	insertKnowledgeBase(t, "kb_ws1", "alice", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_personal", "f_ap", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_ws1", "f_aw1", "alice", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws1", "f_bw1", "bob", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws1", "f_deleted_ws1", "alice", ptr("ws_1"))

	insertDocument(t, documentFixture{
		ID: "d_ws1_public", UserID: "alice", WorkspaceID: ptr("ws_1"),
		KnowledgeBaseID: "kb_ws1", Visibility: "public", Title: "public",
	})
	insertDocument(t, documentFixture{
		ID: "d_ws1_private", UserID: "bob", WorkspaceID: ptr("ws_1"),
		KnowledgeBaseID: "kb_ws1", Visibility: "private", Title: "private",
	})
	insertDocument(t, documentFixture{
		ID: "d_ws1_deleted", UserID: "alice", WorkspaceID: ptr("ws_1"),
		KnowledgeBaseID: "kb_ws1", Visibility: "public", Title: "deleted",
		IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "d_personal", UserID: "alice", KnowledgeBaseID: "kb_personal",
		Visibility: "public", Title: "personal",
	})

	alicePersonal := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})
	aliceWS1 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	if _, err := alicePersonal.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("personal-file")},
	}, "f_ap"); err != nil {
		t.Fatalf("create personal file chunk: %v", err)
	}
	if _, err := aliceWS1.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("ws1-alice-file-a"), Index: intPtr(0)},
		{Text: ptr("ws1-alice-file-b"), Index: intPtr(1)},
	}, "f_aw1"); err != nil {
		t.Fatalf("create ws1 alice file chunks: %v", err)
	}
	if _, err := bobWS1.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("ws1-bob-file")},
	}, "f_bw1"); err != nil {
		t.Fatalf("create ws1 bob file chunk: %v", err)
	}
	if _, err := aliceWS1.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("deleted-file")},
	}, "f_deleted_ws1"); err != nil {
		t.Fatalf("create deleted-file chunk: %v", err)
	}
	if _, err := carolWS2.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("ws2-carol-file")},
	}, "f_cw2"); err != nil {
		t.Fatalf("create ws2 file chunk: %v", err)
	}

	docChunks, err := aliceWS1.BulkCreateDocumentChunks(
		testContext(t),
		"d_ws1_public",
		[]store.DocumentChunkInput{
			{
				Chunk:     store.ChunkInput{Text: ptr("doc-public-index-1"), Index: intPtr(1)},
				PageIndex: intPtr(2),
			},
			{
				Chunk:     store.ChunkInput{Text: ptr("doc-public-index-0"), Index: intPtr(0)},
				PageIndex: intPtr(1),
			},
		},
	)
	if err != nil {
		t.Fatalf("BulkCreateDocumentChunks public: %v", err)
	}
	if len(docChunks) != 2 {
		t.Fatalf("document chunk count = %d, want 2", len(docChunks))
	}
	if rows := countDBRows(t,
		`SELECT count(*) FROM document_chunks
		 WHERE document_id = 'd_ws1_public' AND user_id = 'alice'
			AND workspace_id = 'ws_1'`,
	); rows != 2 {
		t.Fatalf("document_chunks public rows = %d, want 2", rows)
	}
	beforeMissingDoc := countDBRows(t, `SELECT count(*) FROM chunks`)
	_, err = alicePersonal.BulkCreateDocumentChunks(
		testContext(t), "missing-document", []store.DocumentChunkInput{{
			Chunk: store.ChunkInput{Text: ptr("missing document chunk")},
		}},
	)
	requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if after := countDBRows(t, `SELECT count(*) FROM chunks`); after != beforeMissingDoc {
		t.Fatalf("failed document link changed chunk count: %d -> %d", beforeMissingDoc, after)
	}

	if _, err := bobWS1.BulkCreateDocumentChunks(
		testContext(t), "d_ws1_private", []store.DocumentChunkInput{{
			Chunk: store.ChunkInput{Text: ptr("ws1-bob-private-doc"), Index: intPtr(0)},
		}},
	); err != nil {
		t.Fatalf("BulkCreateDocumentChunks private: %v", err)
	}
	if _, err := aliceWS1.BulkCreateDocumentChunks(
		testContext(t), "d_ws1_deleted", []store.DocumentChunkInput{{
			Chunk: store.ChunkInput{Text: ptr("deleted-doc-chunk")},
		}},
	); err != nil {
		t.Fatalf("BulkCreateDocumentChunks deleted: %v", err)
	}
	if _, err := alicePersonal.BulkCreateDocumentChunks(
		testContext(t), "d_personal", []store.DocumentChunkInput{{
			Chunk:     store.ChunkInput{Text: ptr("personal-doc"), Index: intPtr(0)},
			PageIndex: intPtr(4),
		}},
	); err != nil {
		t.Fatalf("BulkCreateDocumentChunks personal: %v", err)
	}

	publicByID, err := aliceWS1.FindByDocumentID(testContext(t), "d_ws1_public")
	if err != nil {
		t.Fatalf("FindByDocumentID public: %v", err)
	}
	if len(publicByID) != 2 || publicByID[0].Text == nil ||
		*publicByID[0].Text != "doc-public-index-0" ||
		publicByID[0].PageIndex == nil || *publicByID[0].PageIndex != 1 ||
		publicByID[1].Text == nil || *publicByID[1].Text != "doc-public-index-1" ||
		publicByID[1].PageIndex == nil || *publicByID[1].PageIndex != 2 {
		t.Fatalf("FindByDocumentID order/pageIndex = %+v", publicByID)
	}
	if got, err := aliceWS1.FindByDocumentID(
		testContext(t), "d_ws1_private",
	); err != nil || len(got) != 0 {
		t.Fatalf("alice saw bob private doc: len=%d err=%v", len(got), err)
	}
	if got, err := bobWS1.FindByDocumentID(
		testContext(t), "d_ws1_private",
	); err != nil || len(got) != 1 {
		t.Fatalf("bob missed own private doc: len=%d err=%v", len(got), err)
	}
	if got, err := aliceWS1.FindByDocumentID(
		testContext(t), "d_ws1_deleted",
	); err != nil || len(got) != 0 {
		t.Fatalf("soft-deleted document returned chunks: len=%d err=%v", len(got), err)
	}
	if got, err := carolWS2.FindByDocumentID(
		testContext(t), "d_ws1_public",
	); err != nil || len(got) != 0 {
		t.Fatalf("carol saw ws1 document chunks: len=%d err=%v", len(got), err)
	}

	aliceKBChunks, err := aliceWS1.FindByKnowledgeBaseID(testContext(t), "kb_ws1")
	if err != nil {
		t.Fatalf("FindByKnowledgeBaseID alice: %v", err)
	}
	requireChunkTexts(t, aliceKBChunks, []string{
		"ws1-alice-file-a",
		"ws1-alice-file-b",
		"ws1-bob-file",
		"doc-public-index-0",
		"doc-public-index-1",
	})

	bobKBChunks, err := bobWS1.FindByKnowledgeBaseID(testContext(t), "kb_ws1")
	if err != nil {
		t.Fatalf("FindByKnowledgeBaseID bob: %v", err)
	}
	requireChunkTexts(t, bobKBChunks, []string{
		"ws1-alice-file-a",
		"ws1-alice-file-b",
		"ws1-bob-file",
		"doc-public-index-0",
		"doc-public-index-1",
		"ws1-bob-private-doc",
	})

	if got, err := carolWS2.FindByKnowledgeBaseID(
		testContext(t), "kb_ws1",
	); err != nil || len(got) != 0 {
		t.Fatalf("cross-workspace KB query = (len %d, %v)", len(got), err)
	}
	personalKBChunks, err := alicePersonal.FindByKnowledgeBaseID(
		testContext(t), "kb_personal",
	)
	if err != nil {
		t.Fatalf("FindByKnowledgeBaseID personal: %v", err)
	}
	requireChunkTexts(t, personalKBChunks, []string{"personal-file", "personal-doc"})
	if got, err := alicePersonal.FindByKnowledgeBaseID(
		testContext(t), "kb_ws1",
	); err != nil || len(got) != 0 {
		t.Fatalf("personal scope saw ws1 KB: len=%d err=%v", len(got), err)
	}
	if got, err := alicePersonal.FindByKnowledgeBaseID(
		testContext(t), "kb_missing",
	); err != nil || len(got) != 0 {
		t.Fatalf("missing KB query = (len %d, %v)", len(got), err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := alicePersonal.BulkCreateDocumentChunks(
		canceled, "d_personal", nil,
	); err != nil || len(got) != 0 {
		t.Fatalf("empty document chunk create = (len %d, %v)", len(got), err)
	}

	embeddingStore := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	oldFileChunks, err := aliceWS1.FindByFileID(testContext(t), "f_aw1", 0)
	if err != nil || len(oldFileChunks) != 2 {
		t.Fatalf("load old f_aw1 chunks = (len %d, %v)", len(oldFileChunks), err)
	}
	for _, rec := range oldFileChunks {
		if _, err := embeddingStore.Create(testContext(t), store.EmbeddingInput{
			ChunkID: ptr(rec.ID), Embeddings: testEmbeddingVector(0.5),
		}); err != nil {
			t.Fatalf("create old file embedding: %v", err)
		}
	}
	replacement, err := aliceWS1.ReplaceByFileID(
		testContext(t),
		"f_aw1",
		[]store.ChunkInput{
			{Text: ptr("replacement-a"), Index: intPtr(0)},
			{Text: ptr("replacement-b"), Index: intPtr(1)},
		},
	)
	if err != nil {
		t.Fatalf("ReplaceByFileID: %v", err)
	}
	if len(replacement) != 2 {
		t.Fatalf("replacement count = %d, want 2", len(replacement))
	}
	for _, old := range oldFileChunks {
		if count := countDBRows(t, `SELECT count(*) FROM chunks WHERE id = $1`, old.ID); count != 0 {
			t.Fatalf("old chunk %s survived replace", old.ID)
		}
		if count := countDBRows(t,
			`SELECT count(*) FROM embeddings WHERE chunk_id = $1`, old.ID,
		); count != 0 {
			t.Fatalf("old embedding for chunk %s survived replace", old.ID)
		}
	}
	newFileChunks, err := aliceWS1.FindByFileID(testContext(t), "f_aw1", 0)
	if err != nil || len(newFileChunks) != 2 {
		t.Fatalf("replaced f_aw1 chunks = (len %d, %v)", len(newFileChunks), err)
	}
	if *newFileChunks[0].Text != "replacement-a" || *newFileChunks[1].Text != "replacement-b" {
		t.Fatalf("replacement texts = %q/%q",
			*newFileChunks[0].Text, *newFileChunks[1].Text)
	}

	_, err = aliceWS1.ReplaceByFileID(testContext(t), "f_aw1", []store.ChunkInput{{
		ID: "not-a-uuid", Text: ptr("bad replacement"),
	}})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	afterFailedReplace, err := aliceWS1.FindByFileID(testContext(t), "f_aw1", 0)
	if err != nil || len(afterFailedReplace) != 2 ||
		*afterFailedReplace[0].Text != "replacement-a" {
		t.Fatalf("failed ReplaceByFileID did not roll back: len=%d err=%v",
			len(afterFailedReplace), err)
	}

	if records, err := bobWS1.ReplaceByFileID(
		testContext(t), "f_bw1", nil,
	); err != nil || len(records) != 0 {
		t.Fatalf("empty ReplaceByFileID = (len %d, %v)", len(records), err)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM file_chunks WHERE file_id = 'f_bw1'`,
	); count != 0 {
		t.Fatalf("empty ReplaceByFileID left %d links", count)
	}

	oldPersonalDoc, err := alicePersonal.FindByDocumentID(testContext(t), "d_personal")
	if err != nil || len(oldPersonalDoc) != 1 {
		t.Fatalf("load old personal doc chunk = (len %d, %v)", len(oldPersonalDoc), err)
	}
	personalEmbedding := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "alice"},
	)
	if _, err := personalEmbedding.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(oldPersonalDoc[0].ID), Embeddings: testEmbeddingVector(-1),
	}); err != nil {
		t.Fatalf("create personal doc embedding: %v", err)
	}
	if _, err := alicePersonal.ReplaceByDocumentID(
		testContext(t),
		"d_personal",
		[]store.DocumentChunkInput{{
			Chunk:     store.ChunkInput{Text: ptr("personal-doc-new"), Index: intPtr(0)},
			PageIndex: intPtr(5),
		}},
	); err != nil {
		t.Fatalf("ReplaceByDocumentID: %v", err)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM embeddings WHERE chunk_id = $1`, oldPersonalDoc[0].ID,
	); count != 0 {
		t.Fatalf("old doc embedding survived replace: %d", count)
	}
	newPersonalDoc, err := alicePersonal.FindByDocumentID(testContext(t), "d_personal")
	if err != nil || len(newPersonalDoc) != 1 ||
		newPersonalDoc[0].PageIndex == nil || *newPersonalDoc[0].PageIndex != 5 {
		t.Fatalf("replaced personal document chunks = (%+v, %v)", newPersonalDoc, err)
	}
	_, err = alicePersonal.ReplaceByDocumentID(
		testContext(t),
		"d_personal",
		[]store.DocumentChunkInput{{
			Chunk: store.ChunkInput{ID: "not-a-uuid", Text: ptr("bad doc")},
		}},
	)
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	afterFailedDocReplace, err := alicePersonal.FindByDocumentID(
		testContext(t), "d_personal",
	)
	if err != nil || len(afterFailedDocReplace) != 1 ||
		*afterFailedDocReplace[0].Text != "personal-doc-new" {
		t.Fatalf("failed ReplaceByDocumentID did not roll back: len=%d err=%v",
			len(afterFailedDocReplace), err)
	}

	if affected, err := aliceWS1.DeleteByFileID(
		testContext(t), "f_cw2",
	); err != nil || affected != 0 {
		t.Fatalf("cross-workspace DeleteByFileID = (%d, %v), want 0", affected, err)
	}
	if affected, err := carolWS2.DeleteByFileID(
		testContext(t), "f_cw2",
	); err != nil || affected != 1 {
		t.Fatalf("carol DeleteByFileID = (%d, %v), want 1", affected, err)
	}
	if affected, err := aliceWS1.DeleteByDocumentID(
		testContext(t), "d_ws1_public",
	); err != nil || affected != 2 {
		t.Fatalf("DeleteByDocumentID public = (%d, %v), want 2", affected, err)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM document_chunks WHERE document_id = 'd_ws1_public'`,
	); count != 0 {
		t.Fatalf("DeleteByDocumentID left %d links", count)
	}
	if affected, err := alicePersonal.DeleteByFileID(
		testContext(t), "f_ap",
	); err != nil || affected != 1 {
		t.Fatalf("DeleteByFileID f_ap = (%d, %v), want 1", affected, err)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM file_chunks WHERE file_id = 'f_ap'`,
	); count != 0 {
		t.Fatalf("DeleteByFileID left %d file links", count)
	}

	orphanAlicePersonal := insertRawChunk(t, "orphan-alice-personal", "alice", nil)
	orphanBobPersonal := insertRawChunk(t, "orphan-bob-personal", "bob", nil)
	orphanAliceWS1 := insertRawChunk(t, "orphan-alice-ws1", "alice", ptr("ws_1"))

	if affected, err := alicePersonal.DeleteOrphanChunks(
		testContext(t),
	); err != nil || affected != 1 {
		t.Fatalf("personal DeleteOrphanChunks = (%d, %v), want 1", affected, err)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM chunks WHERE id = $1`, orphanAlicePersonal,
	); count != 0 {
		t.Fatalf("personal orphan survived: %d", count)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM chunks WHERE id IN ($1, $2)`,
		orphanBobPersonal, orphanAliceWS1,
	); count != 2 {
		t.Fatalf("scoped orphan cleanup removed other rows: remaining %d, want 2", count)
	}
	if affected, err := aliceWS1.DeleteOrphanChunks(
		testContext(t),
	); err != nil || affected != 1 {
		t.Fatalf("workspace DeleteOrphanChunks = (%d, %v), want 1", affected, err)
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM chunks WHERE id IN ($1, $2)`,
		orphanBobPersonal, afterFailedDocReplace[0].ID,
	); count != 2 {
		t.Fatalf("workspace orphan cleanup removed linked/other rows: remaining %d, want 2", count)
	}

}

func insertRawChunk(
	t *testing.T,
	text string,
	userID string,
	workspaceID *string,
) string {
	t.Helper()
	var id string
	if err := testDB.QueryRowContext(
		context.Background(),
		`INSERT INTO chunks (text, user_id, workspace_id)
		 VALUES ($1, $2, $3) RETURNING id`,
		text, userID, nullStringPtr(workspaceID),
	).Scan(&id); err != nil {
		t.Fatalf("insert raw chunk: %v", err)
	}
	return id
}
