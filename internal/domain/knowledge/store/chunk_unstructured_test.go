package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestChunkStoreBulkCreateUnstructuredChunks(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertFileRow(t, fileFixture{ID: "f_ap", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "f_aw1", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	alicePersonal := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})
	base, err := alicePersonal.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("base")},
	}, "f_ap")
	if err != nil {
		t.Fatalf("create base chunk: %v", err)
	}

	records, err := alicePersonal.BulkCreateUnstructuredChunks(
		testContext(t),
		[]store.UnstructuredChunkInput{
			{
				Text:        ptr("u1"),
				Metadata:    map[string]any{"k": "v", "n": float64(1)},
				Index:       intPtr(0),
				Type:        ptr("Table"),
				ParentID:    ptr("p1"),
				CompositeID: ptr(base[0].ID),
				ClientID:    ptr("uc1"),
				FileID:      ptr("f_ap"),
			},
			{},
		},
	)
	if err != nil {
		t.Fatalf("BulkCreateUnstructuredChunks: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("unstructured count = %d, want 2", len(records))
	}
	if records[0].Text == nil || *records[0].Text != "u1" ||
		records[0].Metadata["k"] != "v" ||
		records[0].CompositeID == nil || *records[0].CompositeID != base[0].ID ||
		records[0].UserID == nil || *records[0].UserID != "alice" ||
		records[0].WorkspaceID != nil {
		t.Fatalf("unstructured record = %+v", records[0])
	}
	if records[1].Text != nil || records[1].Metadata != nil || records[1].Type != nil ||
		records[1].CompositeID != nil || records[1].FileID != nil {
		t.Fatalf("unstructured NULL fields = %+v", records[1])
	}
	if rows := countDBRows(t,
		`SELECT count(*) FROM unstructured_chunks
		 WHERE user_id = 'alice' AND workspace_id IS NULL`,
	); rows != 2 {
		t.Fatalf("personal unstructured rows = %d, want 2", rows)
	}

	aliceWS1 := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	wsBase, err := aliceWS1.BulkCreate(testContext(t), []store.ChunkInput{
		{Text: ptr("ws base")},
	}, "f_aw1")
	if err != nil {
		t.Fatalf("create ws base chunk: %v", err)
	}
	wsRecords, err := aliceWS1.BulkCreateUnstructuredChunks(
		testContext(t),
		[]store.UnstructuredChunkInput{{
			Text: ptr("ws u1"), CompositeID: ptr(wsBase[0].ID),
		}},
	)
	if err != nil {
		t.Fatalf("workspace BulkCreateUnstructuredChunks: %v", err)
	}
	if wsRecords[0].WorkspaceID == nil || *wsRecords[0].WorkspaceID != "ws_1" {
		t.Fatalf("workspace unstructured scope = %v", wsRecords[0].WorkspaceID)
	}
	if rows := countDBRows(t,
		`SELECT count(*) FROM unstructured_chunks
		 WHERE user_id = 'alice' AND workspace_id = 'ws_1'`,
	); rows != 1 {
		t.Fatalf("workspace unstructured rows = %d, want 1", rows)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := alicePersonal.BulkCreateUnstructuredChunks(
		canceled, nil,
	); err != nil || len(got) != 0 {
		t.Fatalf("empty unstructured create = (len %d, %v)", len(got), err)
	}

	_, err = alicePersonal.BulkCreateUnstructuredChunks(
		testContext(t),
		[]store.UnstructuredChunkInput{{
			Text: ptr("bad composite"), CompositeID: ptr("not-a-uuid"),
		}},
	)
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)
	_, err = alicePersonal.BulkCreateUnstructuredChunks(
		testContext(t),
		[]store.UnstructuredChunkInput{{
			Text: ptr("missing file"), CompositeID: ptr(base[0].ID),
			FileID: ptr("missing-file"),
		}},
	)
	requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)

	nilDB := store.NewChunkStore(nil, store.ChunkStoreOptions{UserID: "alice"})
	if _, err := nilDB.BulkCreateUnstructuredChunks(
		context.Background(), []store.UnstructuredChunkInput{{Text: ptr("x")}},
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB unstructured create error = %v, want ErrNilDB", err)
	}
}
