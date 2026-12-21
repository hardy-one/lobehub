package store_test

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestEmbeddingStoreCreateBulkQueryDeleteAndVectorRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFile(t, "file_1", "alice", nil)
	chunks, err := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"}).
		BulkCreate(testContext(t), []store.ChunkInput{
			{Text: ptr("chunk-0"), Index: intPtr(0)},
			{Text: ptr("chunk-1"), Index: intPtr(1)},
			{Text: ptr("chunk-2"), Index: intPtr(2)},
		}, "file_1")
	if err != nil {
		t.Fatalf("create chunks: %v", err)
	}

	embeddingStore := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "alice"},
	)
	vectorA := testEmbeddingVector(0.5)
	vectorB := testEmbeddingVector(-1.25)

	id1, err := embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID:    ptr(chunks[0].ID),
		Embeddings: vectorA,
		Model:      ptr("model-a"),
		ClientID:   ptr("client-a"),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := uuid.Parse(id1); err != nil {
		t.Fatalf("Create id %q is not a UUID: %v", id1, err)
	}
	rec1, err := embeddingStore.FindByID(testContext(t), id1)
	if err != nil || rec1 == nil {
		t.Fatalf("FindByID = (%+v, %v)", rec1, err)
	}
	if rec1.ChunkID == nil || *rec1.ChunkID != chunks[0].ID ||
		!reflect.DeepEqual(rec1.Embeddings, vectorA) ||
		rec1.Model == nil || *rec1.Model != "model-a" ||
		rec1.ClientID == nil || *rec1.ClientID != "client-a" ||
		rec1.UserID == nil || *rec1.UserID != "alice" ||
		rec1.WorkspaceID != nil {
		t.Fatalf("FindByID record = %+v", rec1)
	}

	id2, err := embeddingStore.Create(testContext(t), store.EmbeddingInput{})
	if err != nil {
		t.Fatalf("Create NULL embedding: %v", err)
	}
	rec2, err := embeddingStore.FindByID(testContext(t), id2)
	if err != nil || rec2 == nil {
		t.Fatalf("FindByID NULL = (%+v, %v)", rec2, err)
	}
	if rec2.ChunkID != nil || rec2.Embeddings != nil ||
		rec2.Model != nil || rec2.ClientID != nil {
		t.Fatalf("NULL embedding fields = %+v", rec2)
	}

	inserted, err := embeddingStore.BulkCreate(testContext(t), []store.EmbeddingInput{
		{
			ChunkID: ptr(chunks[1].ID), Embeddings: vectorB, Model: ptr("model-b"),
		},
		{
			ChunkID: ptr(chunks[2].ID), Embeddings: vectorA, Model: ptr("model-c"),
		},
		{
			ChunkID: ptr(chunks[0].ID), Embeddings: vectorB, Model: ptr("model-dup"),
		},
	})
	if err != nil {
		t.Fatalf("BulkCreate: %v", err)
	}
	if inserted != 2 {
		t.Fatalf("BulkCreate inserted = %d, want 2", inserted)
	}
	all, err := embeddingStore.Query(testContext(t))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("Query len = %d, want 4", len(all))
	}
	deduped, err := embeddingStore.FindByChunkID(testContext(t), chunks[0].ID)
	if err != nil || deduped == nil {
		t.Fatalf("FindByChunkID duplicate = (%+v, %v)", deduped, err)
	}
	if deduped.Model == nil || *deduped.Model != "model-a" {
		t.Fatalf("ON CONFLICT DO NOTHING overwrote model: %+v", deduped)
	}

	byFile, err := embeddingStore.FindByFileID(testContext(t), "file_1")
	if err != nil {
		t.Fatalf("FindByFileID: %v", err)
	}
	if len(byFile) != 3 {
		t.Fatalf("FindByFileID len = %d, want 3", len(byFile))
	}
	fileChunkIDs := make(map[string]bool, len(byFile))
	for _, rec := range byFile {
		if rec.ChunkID != nil {
			fileChunkIDs[*rec.ChunkID] = true
		}
	}
	for _, chunk := range chunks {
		if !fileChunkIDs[chunk.ID] {
			t.Fatalf("FindByFileID missing chunk %s", chunk.ID)
		}
	}

	count, err := embeddingStore.CountUsage(testContext(t))
	if err != nil || count != 4 {
		t.Fatalf("CountUsage = (%d, %v), want 4", count, err)
	}
	if missing, err := embeddingStore.FindByID(
		testContext(t), uuid.NewString(),
	); err != nil || missing != nil {
		t.Fatalf("missing FindByID = (%+v, %v)", missing, err)
	}
	if _, err := embeddingStore.FindByID(
		testContext(t), "not-a-uuid",
	); err == nil {
		t.Fatal("invalid embedding id lookup returned no error")
	} else if errors.Is(err, store.ErrNotFound) {
		t.Fatalf("invalid id error masqueraded as not-found: %v", err)
	}
	if missing, err := embeddingStore.FindByChunkID(
		testContext(t), uuid.NewString(),
	); err != nil || missing != nil {
		t.Fatalf("missing FindByChunkID = (%+v, %v)", missing, err)
	}

	chunk2Embedding, err := embeddingStore.FindByChunkID(testContext(t), chunks[2].ID)
	if err != nil || chunk2Embedding == nil {
		t.Fatalf("find chunk2 embedding = (%+v, %v)", chunk2Embedding, err)
	}
	if affected, err := embeddingStore.Delete(
		testContext(t), chunk2Embedding.ID,
	); err != nil || affected != 1 {
		t.Fatalf("Delete = (%d, %v), want 1", affected, err)
	}
	if deleted, err := embeddingStore.FindByID(
		testContext(t), chunk2Embedding.ID,
	); err != nil || deleted != nil {
		t.Fatalf("deleted embedding still found: (%+v, %v)", deleted, err)
	}
	if affected, err := embeddingStore.Delete(
		testContext(t), chunk2Embedding.ID,
	); err != nil || affected != 0 {
		t.Fatalf("repeat Delete = (%d, %v), want 0", affected, err)
	}
	if affected, err := embeddingStore.DeleteByChunkID(
		testContext(t), chunks[1].ID,
	); err != nil || affected != 1 {
		t.Fatalf("DeleteByChunkID = (%d, %v), want 1", affected, err)
	}
	if got, err := embeddingStore.FindByChunkID(
		testContext(t), chunks[1].ID,
	); err != nil || got != nil {
		t.Fatalf("DeleteByChunkID left record: (%+v, %v)", got, err)
	}
	if affected, err := embeddingStore.DeleteByFileID(
		testContext(t), "file_1",
	); err != nil || affected != 1 {
		t.Fatalf("DeleteByFileID = (%d, %v), want 1", affected, err)
	}
	if count, err := embeddingStore.CountUsage(
		testContext(t),
	); err != nil || count != 1 {
		t.Fatalf("CountUsage after file delete = (%d, %v), want 1", count, err)
	}
	if nilChunk, err := embeddingStore.FindByID(
		testContext(t), id2,
	); err != nil || nilChunk == nil {
		t.Fatalf("NULL-chunk embedding was removed: (%+v, %v)", nilChunk, err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if inserted, err := embeddingStore.BulkCreate(
		canceled, nil,
	); err != nil || inserted != 0 {
		t.Fatalf("empty BulkCreate queried database: (%d, %v)", inserted, err)
	}
}

func TestEmbeddingStoreScopeIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{ID: "f_ap", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_bp", UserID: "bob"})
	insertFileRow(t, fileFixture{
		ID: "f_aw1", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_bw1", UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_cw2", UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	alicePersonalChunks := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})
	bobPersonalChunks := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "bob"})
	aliceWS1Chunks := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1Chunks := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2Chunks := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	createChunk := func(s *store.ChunkStore, fileID, text string) string {
		t.Helper()
		records, err := s.BulkCreate(testContext(t), []store.ChunkInput{
			{Text: ptr(text)},
		}, fileID)
		if err != nil {
			t.Fatalf("create chunk %s/%s: %v", fileID, text, err)
		}
		return records[0].ID
	}
	chunkAP := createChunk(alicePersonalChunks, "f_ap", "chunk-ap")
	chunkBP := createChunk(bobPersonalChunks, "f_bp", "chunk-bp")
	chunkAW1 := createChunk(aliceWS1Chunks, "f_aw1", "chunk-aw1")
	chunkBW1 := createChunk(bobWS1Chunks, "f_bw1", "chunk-bw1")
	chunkCW2 := createChunk(carolWS2Chunks, "f_cw2", "chunk-cw2")

	alicePersonal := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "alice"},
	)
	bobPersonal := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "bob"},
	)
	aliceWS1 := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1 := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})
	aliceBlank := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})

	createEmbedding := func(
		s *store.EmbeddingStore,
		chunkID string,
		seed float32,
	) string {
		t.Helper()
		id, err := s.Create(testContext(t), store.EmbeddingInput{
			ChunkID: ptr(chunkID), Embeddings: testEmbeddingVector(seed),
		})
		if err != nil {
			t.Fatalf("create embedding for %s: %v", chunkID, err)
		}
		return id
	}
	embeddingAP := createEmbedding(alicePersonal, chunkAP, 0.25)
	embeddingBP := createEmbedding(bobPersonal, chunkBP, 0.5)
	embeddingAW1 := createEmbedding(aliceWS1, chunkAW1, 0.75)
	_ = createEmbedding(bobWS1, chunkBW1, 1)
	embeddingCW2 := createEmbedding(carolWS2, chunkCW2, 1.25)

	assertCount := func(s *store.EmbeddingStore, want int) {
		t.Helper()
		got, err := s.CountUsage(testContext(t))
		if err != nil || got != want {
			t.Fatalf("CountUsage = (%d, %v), want %d", got, err, want)
		}
	}
	assertCount(alicePersonal, 1)
	assertCount(bobPersonal, 1)
	assertCount(aliceWS1, 2)
	assertCount(bobWS1, 2)
	assertCount(carolWS2, 1)
	assertCount(aliceBlank, 1)
	if got, err := alicePersonal.FindByID(
		testContext(t), embeddingAP,
	); err != nil || got == nil {
		t.Fatalf("alice personal embedding missing: (%+v, %v)", got, err)
	}

	assertInvisible := func(s *store.EmbeddingStore, id string) {
		t.Helper()
		rec, err := s.FindByID(testContext(t), id)
		if err != nil || rec != nil {
			t.Fatalf("cross-scope FindByID = (%+v, %v), want nil", rec, err)
		}
	}
	assertInvisible(alicePersonal, embeddingBP)
	assertInvisible(carolWS2, embeddingAW1)
	if got, err := alicePersonal.FindByChunkID(
		testContext(t), chunkAW1,
	); err != nil || got != nil {
		t.Fatalf("personal scope saw ws chunk embedding: (%+v, %v)", got, err)
	}
	if got, err := alicePersonal.FindByFileID(
		testContext(t), "f_aw1",
	); err != nil || len(got) != 0 {
		t.Fatalf("personal scope saw ws file embeddings: (%d, %v)", len(got), err)
	}
	if got, err := aliceWS1.FindByFileID(
		testContext(t), "f_bw1",
	); err != nil || len(got) != 1 {
		t.Fatalf("ws member missed shared file embedding: (%d, %v)", len(got), err)
	}
	if got, err := carolWS2.FindByFileID(
		testContext(t), "f_aw1",
	); err != nil || len(got) != 0 {
		t.Fatalf("ws2 saw ws1 file embeddings: (%d, %v)", len(got), err)
	}

	if affected, err := alicePersonal.Delete(
		testContext(t), embeddingBP,
	); err != nil || affected != 0 {
		t.Fatalf("cross-user Delete = (%d, %v), want 0", affected, err)
	}
	if affected, err := carolWS2.DeleteByChunkID(
		testContext(t), chunkAW1,
	); err != nil || affected != 0 {
		t.Fatalf("cross-workspace DeleteByChunkID = (%d, %v), want 0", affected, err)
	}
	if affected, err := carolWS2.DeleteByFileID(
		testContext(t), "f_aw1",
	); err != nil || affected != 0 {
		t.Fatalf("cross-workspace DeleteByFileID = (%d, %v), want 0", affected, err)
	}
	assertCount(bobPersonal, 1)
	assertCount(carolWS2, 1)
	assertCount(aliceWS1, 2)

	if affected, err := bobWS1.Delete(
		testContext(t), embeddingAW1,
	); err != nil || affected != 1 {
		t.Fatalf("workspace member Delete = (%d, %v), want 1", affected, err)
	}
	if getter, err := carolWS2.FindByID(
		testContext(t), embeddingCW2,
	); err != nil || getter == nil {
		t.Fatalf("carol embedding missing: (%+v, %v)", getter, err)
	}
}

func TestEmbeddingStoreValidationErrorsAndBatching(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFile(t, "file_1", "alice", nil)
	chunks, err := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"}).
		BulkCreate(testContext(t), []store.ChunkInput{
			{Text: ptr("chunk-0")},
			{Text: ptr("chunk-1")},
		}, "file_1")
	if err != nil {
		t.Fatalf("create chunks: %v", err)
	}
	embeddingStore := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "alice"},
	)

	badLengths := [][]float32{
		make([]float32, store.EmbeddingVectorDimensions-1),
		make([]float32, store.EmbeddingVectorDimensions+1),
		{},
	}
	for i, vector := range badLengths {
		_, err := embeddingStore.Create(testContext(t), store.EmbeddingInput{
			ChunkID: ptr(chunks[0].ID), Embeddings: vector,
		})
		requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
		if count := countDBRows(t, `SELECT count(*) FROM embeddings`); count != 0 {
			t.Fatalf("bad length %d inserted %d rows", i, count)
		}
	}
	nanVector := testEmbeddingVector(0)
	nanVector[5] = float32(math.NaN())
	_, err = embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(chunks[0].ID), Embeddings: nanVector,
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	infVector := testEmbeddingVector(0)
	infVector[7] = float32(math.Inf(1))
	_, err = embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(chunks[0].ID), Embeddings: infVector,
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	if _, err := embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(chunks[0].ID), Embeddings: nil,
	}); err != nil {
		t.Fatalf("NULL vector should be allowed: %v", err)
	}

	_, err = embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(uuid.NewString()), Embeddings: testEmbeddingVector(0),
	})
	writeErr := requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if writeErr.Constraint != "embeddings_chunk_id_chunks_id_fk" {
		t.Fatalf("FK constraint = %q", writeErr.Constraint)
	}
	_, err = embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr("not-a-uuid"), Embeddings: testEmbeddingVector(0),
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	if _, err := embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(chunks[1].ID), Embeddings: testEmbeddingVector(0),
	}); err != nil {
		t.Fatalf("create conflict baseline: %v", err)
	}
	_, err = embeddingStore.Create(testContext(t), store.EmbeddingInput{
		ChunkID: ptr(chunks[1].ID), Embeddings: testEmbeddingVector(0),
	})
	conflict := requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if conflict.Constraint != "embeddings_chunk_id_unique" {
		t.Fatalf("unique constraint = %q", conflict.Constraint)
	}

	rollbackInputs := make([]store.EmbeddingInput, store.EmbeddingInsertBatchSize+1)
	for i := range rollbackInputs {
		rollbackInputs[i] = store.EmbeddingInput{Model: ptr("bulk-rollback")}
	}
	rollbackInputs[len(rollbackInputs)-1].ChunkID = ptr("not-a-uuid")
	_, err = embeddingStore.BulkCreate(testContext(t), rollbackInputs)
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	if count := countDBRows(t,
		`SELECT count(*) FROM embeddings WHERE model = 'bulk-rollback'`,
	); count != 0 {
		t.Fatalf("rolled-back embedding rows = %d, want 0", count)
	}
	successInputs := make([]store.EmbeddingInput, store.EmbeddingInsertBatchSize+1)
	for i := range successInputs {
		successInputs[i] = store.EmbeddingInput{Model: ptr("bulk-success")}
	}
	inserted, err := embeddingStore.BulkCreate(testContext(t), successInputs)
	if err != nil || inserted != int64(len(successInputs)) {
		t.Fatalf("multi-batch BulkCreate = (%d, %v), want %d",
			inserted, err, len(successInputs))
	}
	if count := countDBRows(t,
		`SELECT count(*) FROM embeddings WHERE model = 'bulk-success'`,
	); count != len(successInputs) {
		t.Fatalf("bulk-success embedding rows = %d, want %d", count, len(successInputs))
	}

	before := countDBRows(t, `SELECT count(*) FROM embeddings`)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = embeddingStore.Create(canceled, store.EmbeddingInput{
		ChunkID: ptr(chunks[0].ID), Embeddings: testEmbeddingVector(0),
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Create error = %v, want context.Canceled", err)
	}
	if after := countDBRows(t, `SELECT count(*) FROM embeddings`); after != before {
		t.Fatalf("canceled Create wrote rows: %d -> %d", before, after)
	}

	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open closed-DB fixture: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close closed-DB fixture: %v", err)
	}
	closedStore := store.NewEmbeddingStore(
		closedDB, store.EmbeddingStoreOptions{UserID: "alice"},
	)
	if _, err := closedStore.Query(testContext(t)); err == nil {
		t.Fatal("closed DB Query returned no error")
	}
	if _, err := closedStore.FindByID(
		testContext(t), uuid.NewString(),
	); err == nil {
		t.Fatal("closed DB FindByID returned no error")
	}

	nilDB := store.NewEmbeddingStore(nil, store.EmbeddingStoreOptions{UserID: "alice"})
	if _, err := nilDB.Create(
		context.Background(), store.EmbeddingInput{},
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB Create error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.BulkCreate(
		context.Background(), nil,
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB BulkCreate error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.Query(context.Background()); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB Query error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindByID(
		context.Background(), uuid.NewString(),
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB FindByID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.CountUsage(
		context.Background(),
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB CountUsage error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.Delete(context.Background(), uuid.NewString()); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil DB Delete error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindByChunkID(
		context.Background(), uuid.NewString(),
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB FindByChunkID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindByFileID(
		context.Background(), "file_1",
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB FindByFileID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.DeleteByChunkID(
		context.Background(), uuid.NewString(),
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB DeleteByChunkID error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.DeleteByFileID(
		context.Background(), "file_1",
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB DeleteByFileID error = %v, want ErrNilDB", err)
	}
	var nilStore *store.EmbeddingStore
	if _, err := nilStore.Query(context.Background()); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Query error = %v, want ErrNilDB", err)
	}
}

func TestEmbeddingStoreBulkUpsertUpdatesAndIsIdempotent(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertFile(t, "file_upsert", "alice", nil)
	chunks, err := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"}).
		BulkCreate(testContext(t), []store.ChunkInput{
			{Text: ptr("chunk-0")},
			{Text: ptr("chunk-1")},
		}, "file_upsert")
	if err != nil {
		t.Fatalf("create chunks: %v", err)
	}

	alice := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "alice"},
	)
	originalID, err := alice.Create(testContext(t), store.EmbeddingInput{
		ChunkID:    ptr(chunks[0].ID),
		Embeddings: testEmbeddingVector(0),
		Model:      ptr("model-old"),
		ClientID:   ptr("client-keep"),
	})
	if err != nil {
		t.Fatalf("Create %v", err)
	}

	upserted, err := alice.BulkUpsert(testContext(t), []store.EmbeddingInput{
		{
			ChunkID:    ptr(chunks[0].ID),
			Embeddings: testEmbeddingVector(1.5),
			Model:      ptr("model-new"),
		},
		{
			ChunkID:    ptr(chunks[1].ID),
			Embeddings: testEmbeddingVector(-2.5),
			Model:      ptr("model-new"),
		},
	})
	if err != nil {
		t.Fatalf("BulkUpsert: %v", err)
	}
	if upserted != 2 {
		t.Fatalf("BulkUpsert affected = %d, want 2", upserted)
	}
	rows, err := alice.Query(testContext(t))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("embedding rows = %d, want 2", len(rows))
	}
	byChunk := make(map[string]store.EmbeddingRecord, len(rows))
	for _, row := range rows {
		if row.ChunkID != nil {
			byChunk[*row.ChunkID] = row
		}
	}
	first := byChunk[chunks[0].ID]
	if first.ID != originalID {
		t.Fatalf("upsert replaced row id: %q -> %q", originalID, first.ID)
	}
	if !reflect.DeepEqual(first.Embeddings, testEmbeddingVector(1.5)) {
		t.Fatalf("updated vector not stored")
	}
	if first.Model == nil || *first.Model != "model-new" {
		t.Fatalf("updated model = %v, want model-new", first.Model)
	}
	if first.ClientID == nil || *first.ClientID != "client-keep" {
		t.Fatalf("client id not preserved: %v", first.ClientID)
	}
	second := byChunk[chunks[1].ID]
	if !reflect.DeepEqual(second.Embeddings, testEmbeddingVector(-2.5)) ||
		second.Model == nil || *second.Model != "model-new" {
		t.Fatalf("inserted embedding = %+v", second)
	}

	// Repeating the same upsert updates in place and never duplicates rows.
	if _, err := alice.BulkUpsert(testContext(t), []store.EmbeddingInput{
		{
			ChunkID:    ptr(chunks[0].ID),
			Embeddings: testEmbeddingVector(3),
			Model:      ptr("model-newer"),
		},
	}); err != nil {
		t.Fatalf("repeat BulkUpsert: %v", err)
	}
	if count := countDBRows(t, `SELECT count(*) FROM embeddings`); count != 2 {
		t.Fatalf("embedding rows after repeat = %d, want 2", count)
	}
	updated, err := alice.FindByChunkID(testContext(t), chunks[0].ID)
	if err != nil || updated == nil {
		t.Fatalf("FindByChunkID after repeat = (%+v, %v)", updated, err)
	}
	if !reflect.DeepEqual(updated.Embeddings, testEmbeddingVector(3)) ||
		updated.Model == nil || *updated.Model != "model-newer" {
		t.Fatalf("repeat upsert did not update: %+v", updated)
	}

	// Another owner's upsert must not overwrite an out-of-scope existing row.
	bob := store.NewEmbeddingStore(
		testDB, store.EmbeddingStoreOptions{UserID: "bob"},
	)
	affected, err := bob.BulkUpsert(testContext(t), []store.EmbeddingInput{
		{
			ChunkID:    ptr(chunks[0].ID),
			Embeddings: testEmbeddingVector(9),
			Model:      ptr("model-hijack"),
		},
	})
	if err != nil {
		t.Fatalf("bob BulkUpsert: %v", err)
	}
	if affected != 0 {
		t.Fatalf("cross-scope BulkUpsert affected = %d, want 0", affected)
	}
	unchanged, err := alice.FindByChunkID(testContext(t), chunks[0].ID)
	if err != nil || unchanged == nil {
		t.Fatalf("FindByChunkID after cross-scope = (%+v, %v)", unchanged, err)
	}
	if !reflect.DeepEqual(unchanged.Embeddings, testEmbeddingVector(3)) ||
		unchanged.Model == nil || *unchanged.Model != "model-newer" {
		t.Fatalf("cross-scope upsert changed row: %+v", unchanged)
	}

	// Duplicate chunk ids in one upsert are rejected before writing.
	_, err = alice.BulkUpsert(testContext(t), []store.EmbeddingInput{
		{ChunkID: ptr(chunks[0].ID), Embeddings: testEmbeddingVector(4), Model: ptr("dup")},
		{ChunkID: ptr(chunks[0].ID), Embeddings: testEmbeddingVector(5), Model: ptr("dup")},
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	// A later invalid row rolls back earlier batches in the same call.
	rollback := make([]store.EmbeddingInput, store.EmbeddingInsertBatchSize+1)
	for i := range rollback {
		rollback[i] = store.EmbeddingInput{Model: ptr("upsert-rollback")}
	}
	rollback[len(rollback)-1].ChunkID = ptr("not-a-uuid")
	_, err = alice.BulkUpsert(testContext(t), rollback)
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	if count := countDBRows(t,
		`SELECT count(*) FROM embeddings WHERE model = 'upsert-rollback'`,
	); count != 0 {
		t.Fatalf("rolled-back upsert rows = %d, want 0", count)
	}

	nilDB := store.NewEmbeddingStore(nil, store.EmbeddingStoreOptions{UserID: "alice"})
	if _, err := nilDB.BulkUpsert(
		context.Background(), nil,
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB BulkUpsert error = %v, want ErrNilDB", err)
	}
}
