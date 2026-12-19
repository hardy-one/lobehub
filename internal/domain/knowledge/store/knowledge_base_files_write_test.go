package store_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func knowledgeBaseLinkFileIDs(t *testing.T, knowledgeBaseID string) []string {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(),
		`SELECT file_id FROM knowledge_base_files WHERE knowledge_base_id = $1`,
		knowledgeBaseID)
	if err != nil {
		t.Fatalf("query links for %q: %v", knowledgeBaseID, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			t.Fatalf("scan link: %v", scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate links: %v", err)
	}
	slices.Sort(ids)
	return ids
}

func documentKnowledgeBaseID(t *testing.T, documentID string) sql.NullString {
	t.Helper()
	var value sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT knowledge_base_id FROM documents WHERE id = $1`, documentID,
	).Scan(&value); err != nil {
		t.Fatalf("query document %q knowledge_base_id: %v", documentID, err)
	}
	return value
}

func fileVisibilityAndUpdatedAt(t *testing.T, fileID string) (string, time.Time) {
	t.Helper()
	var (
		visibility string
		updatedAt  time.Time
	)
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT visibility, updated_at FROM files WHERE id = $1`, fileID,
	).Scan(&visibility, &updatedAt); err != nil {
		t.Fatalf("query file %q visibility: %v", fileID, err)
	}
	return visibility, updatedAt
}

func documentVisibility(t *testing.T, documentID string) string {
	t.Helper()
	var visibility string
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT visibility FROM documents WHERE id = $1`, documentID,
	).Scan(&visibility); err != nil {
		t.Fatalf("query document %q visibility: %v", documentID, err)
	}
	return visibility
}

func TestKnowledgeBaseStoreAddFilesToKnowledgeBase(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})

	insertFileRow(t, fileFixture{ID: "f_1", UserID: "alice", Size: 100})
	insertFileRow(t, fileFixture{ID: "f_2", UserID: "alice", Size: 50})
	insertFileRow(t, fileFixture{ID: "f_3", UserID: "alice", Size: 25})
	insertFileRow(t, fileFixture{ID: "f_bob", UserID: "bob", Size: 10})
	insertFileRow(t, fileFixture{ID: "f_ws2", UserID: "bob", WorkspaceID: ptr("ws_2"), Size: 7})

	insertDocument(t, documentFixture{
		ID: "docs_doc1", UserID: "alice", FileID: "f_1", Title: "Doc 1",
	})
	insertDocument(t, documentFixture{
		ID: "docs_doc_null", UserID: "alice", Title: "Doc Null",
	})
	insertDocument(t, documentFixture{
		ID: "docs_doc2", UserID: "alice", FileID: "f_3", Title: "Doc 2",
	})
	insertDocument(t, documentFixture{
		ID: "docs_bob", UserID: "bob", FileID: "f_bob", Title: "Bob Doc",
	})
	insertDocument(t, documentFixture{
		ID: "docs_trashed", UserID: "alice", FileID: "f_2", Title: "Trashed Doc",
		IsDeleted: boolPtr(true), DeletedAt: timePtr(-time.Hour),
	})

	kbDirect, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Direct"})
	if err != nil {
		t.Fatalf("create direct KB: %v", err)
	}
	links, err := alice.AddFilesToKnowledgeBase(ctx, kbDirect.ID, []string{"f_1", "f_2"})
	if err != nil {
		t.Fatalf("AddFiles direct: %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("AddFiles direct returned %d links, want 2", len(links))
	}
	byFile := map[string]store.KnowledgeBaseFileRecord{}
	for _, link := range links {
		byFile[link.FileID] = link
		if link.KnowledgeBaseID != kbDirect.ID || link.UserID != "alice" ||
			link.WorkspaceID != "" || link.CreatedAt.IsZero() {
			t.Fatalf("direct link fields = %+v", link)
		}
	}
	if _, ok := byFile["f_1"]; !ok {
		t.Fatalf("direct links missing f_1: %+v", links)
	}
	if _, ok := byFile["f_2"]; !ok {
		t.Fatalf("direct links missing f_2: %+v", links)
	}
	if got := knowledgeBaseLinkFileIDs(t, kbDirect.ID); !slices.Equal(got, []string{"f_1", "f_2"}) {
		t.Fatalf("stored direct links = %v", got)
	}
	var nullCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM knowledge_base_files
		 WHERE knowledge_base_id = $1 AND workspace_id IS NULL AND user_id = 'alice'`,
		kbDirect.ID,
	).Scan(&nullCount); err != nil || nullCount != 2 {
		t.Fatalf("personal link workspace_id NULL count = %d, err=%v", nullCount, err)
	}

	kbDoc, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Docs"})
	if err != nil {
		t.Fatalf("create doc KB: %v", err)
	}
	docLinks, err := alice.AddFilesToKnowledgeBase(ctx, kbDoc.ID, []string{"docs_doc1"})
	if err != nil {
		t.Fatalf("AddFiles doc: %v", err)
	}
	if len(docLinks) != 1 || docLinks[0].FileID != "f_1" ||
		docLinks[0].KnowledgeBaseID != kbDoc.ID {
		t.Fatalf("document resolved links = %+v", docLinks)
	}
	if kbID := documentKnowledgeBaseID(t, "docs_doc1"); !kbID.Valid || kbID.String != kbDoc.ID {
		t.Fatalf("docs_doc1 knowledge_base_id = %+v, want %q", kbID, kbDoc.ID)
	}

	kbDocNull, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Doc Null"})
	if err != nil {
		t.Fatalf("create doc-null KB: %v", err)
	}
	nullLinks, err := alice.AddFilesToKnowledgeBase(ctx, kbDocNull.ID, []string{"docs_doc_null"})
	if err != nil {
		t.Fatalf("AddFiles null doc: %v", err)
	}
	if len(nullLinks) != 0 {
		t.Fatalf("null doc links = %+v, want empty", nullLinks)
	}
	if kbID := documentKnowledgeBaseID(t, "docs_doc_null"); !kbID.Valid || kbID.String != kbDocNull.ID {
		t.Fatalf("docs_doc_null knowledge_base_id = %+v, want %q (baseline updates before early return)",
			kbID, kbDocNull.ID)
	}
	if got := knowledgeBaseLinkFileIDs(t, kbDocNull.ID); len(got) != 0 {
		t.Fatalf("null doc links stored = %v, want none", got)
	}

	kbMixed, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Mixed"})
	if err != nil {
		t.Fatalf("create mixed KB: %v", err)
	}
	mixedLinks, err := alice.AddFilesToKnowledgeBase(ctx, kbMixed.ID, []string{"docs_doc2", "f_2"})
	if err != nil {
		t.Fatalf("AddFiles mixed: %v", err)
	}
	if len(mixedLinks) != 2 {
		t.Fatalf("mixed links = %+v, want 2", mixedLinks)
	}
	if got := knowledgeBaseLinkFileIDs(t, kbMixed.ID); !slices.Equal(got, []string{"f_2", "f_3"}) {
		t.Fatalf("mixed stored links = %v", got)
	}
	if kbID := documentKnowledgeBaseID(t, "docs_doc2"); !kbID.Valid || kbID.String != kbMixed.ID {
		t.Fatalf("docs_doc2 knowledge_base_id = %+v, want %q", kbID, kbMixed.ID)
	}

	kbEmpty, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Empty"})
	if err != nil {
		t.Fatalf("create empty KB: %v", err)
	}
	emptyLinks, err := alice.AddFilesToKnowledgeBase(ctx, kbEmpty.ID, nil)
	if err != nil || len(emptyLinks) != 0 {
		t.Fatalf("AddFiles empty = (%+v, %v), want empty/nil", emptyLinks, err)
	}

	_, err = alice.AddFilesToKnowledgeBase(ctx, kbDirect.ID, []string{"f_1"})
	writeErr := requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if writeErr.SQLState != "23505" ||
		writeErr.Constraint != "knowledge_base_files_knowledge_base_id_file_id_pk" {
		t.Fatalf("existing link conflict = %+v", writeErr)
	}
	if got := knowledgeBaseLinkFileIDs(t, kbDirect.ID); !slices.Equal(got, []string{"f_1", "f_2"}) {
		t.Fatalf("conflict changed stored links: %v", got)
	}

	kbDuplicate, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Duplicate IDs"})
	if err != nil {
		t.Fatalf("create duplicate-id KB: %v", err)
	}
	_, err = alice.AddFilesToKnowledgeBase(ctx, kbDuplicate.ID, []string{"f_1", "f_1"})
	requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if got := knowledgeBaseLinkFileIDs(t, kbDuplicate.ID); len(got) != 0 {
		t.Fatalf("duplicate-id insert left links %v, want none", got)
	}

	_, err = alice.AddFilesToKnowledgeBase(ctx, kbEmpty.ID, []string{"f_missing"})
	writeErr = requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if writeErr.SQLState != "23503" ||
		writeErr.Constraint != "knowledge_base_files_file_id_files_id_fk" {
		t.Fatalf("missing file FK error = %+v", writeErr)
	}

	crossDocLinks, err := alice.AddFilesToKnowledgeBase(ctx, kbEmpty.ID, []string{"docs_bob", "docs_trashed"})
	if err != nil || len(crossDocLinks) != 0 {
		t.Fatalf("cross-scope doc add = (%+v, %v), want empty/nil", crossDocLinks, err)
	}
	if kbID := documentKnowledgeBaseID(t, "docs_bob"); kbID.Valid {
		t.Fatalf("bob doc knowledge_base_id changed to %q", kbID.String)
	}
	if kbID := documentKnowledgeBaseID(t, "docs_trashed"); kbID.Valid {
		t.Fatalf("trashed doc knowledge_base_id changed to %q", kbID.String)
	}

	// Baseline addFilesToKnowledgeBase does not scope-validate direct file ids;
	// it inserts links for any existing file while the KB itself is in scope.
	kbOutOfScopeFile, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Cross File"})
	if err != nil {
		t.Fatalf("create cross-file KB: %v", err)
	}
	crossFileLinks, err := alice.AddFilesToKnowledgeBase(ctx, kbOutOfScopeFile.ID, []string{"f_bob", "f_ws2"})
	if err != nil || len(crossFileLinks) != 2 {
		t.Fatalf("direct out-of-scope files = (%+v, %v), want 2 links", crossFileLinks, err)
	}
	for _, link := range crossFileLinks {
		if link.UserID != "alice" || link.WorkspaceID != "" {
			t.Fatalf("cross-file link ownership = %+v", link)
		}
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_bob_owned", UserID: "bob",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_trashed", UserID: "alice", IsDeleted: boolPtr(true),
		DeletedAt: timePtr(-time.Hour),
	})
	for _, target := range []string{"kb_bob_owned", "kb_trashed", "kb_missing", "' OR '1'='1"} {
		got, addErr := alice.AddFilesToKnowledgeBase(ctx, target, []string{"f_1"})
		if addErr != nil || len(got) != 0 {
			t.Fatalf("AddFiles to %q = (%+v, %v), want empty/nil", target, got, addErr)
		}
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_bob_owned"); len(got) != 0 {
		t.Fatalf("bob KB gained links %v", got)
	}

	bobLinks, err := bob.AddFilesToKnowledgeBase(ctx, "kb_bob_owned", []string{"f_bob"})
	if err != nil || len(bobLinks) != 1 || bobLinks[0].UserID != "bob" {
		t.Fatalf("bob own add = (%+v, %v)", bobLinks, err)
	}

	var nilStore *store.KnowledgeBaseStore
	if got, nilErr := nilStore.AddFilesToKnowledgeBase(ctx, "x", []string{"f_1"}); !errors.Is(nilErr, store.ErrNilDB) || got != nil {
		t.Fatalf("nil store AddFiles = (%+v, %v), want ErrNilDB", got, nilErr)
	}
	nilDB := store.NewKnowledgeBaseStore(nil, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	if got, nilErr := nilDB.AddFilesToKnowledgeBase(ctx, "x", []string{"f_1"}); !errors.Is(nilErr, store.ErrNilDB) || got != nil {
		t.Fatalf("nil db AddFiles = (%+v, %v), want ErrNilDB", got, nilErr)
	}
}

func TestKnowledgeBaseStoreAddFilesWorkspaceVisibility(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	aliceWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})
	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice",
	})

	insertFileRow(t, fileFixture{
		ID: "f_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", Size: 11,
	})
	insertFileRow(t, fileFixture{
		ID: "f_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", Size: 12,
	})
	insertFileRow(t, fileFixture{
		ID: "f_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "private", Size: 13,
	})
	insertFileRow(t, fileFixture{
		ID: "f_bob_extra", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "private", Size: 18,
	})
	insertFileRow(t, fileFixture{
		ID: "f_alice_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", IsDeleted: boolPtr(true), Size: 14,
	})
	insertFileRow(t, fileFixture{
		ID: "f_alice_doc", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", Size: 15,
	})
	insertFileRow(t, fileFixture{
		ID: "f_alice_extra", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", Size: 19,
	})
	insertFileRow(t, fileFixture{
		ID: "f_bob_doc", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "private", Size: 16,
	})
	insertFileRow(t, fileFixture{
		ID: "f_alice_unrelated", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", Size: 17,
	})

	insertDocument(t, documentFixture{
		ID: "docs_alice_doc", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", FileID: "f_alice_doc",
	})
	insertDocument(t, documentFixture{
		ID: "docs_bob_doc", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "public", FileID: "f_bob_doc",
	})
	insertDocument(t, documentFixture{
		ID: "docs_alice_extra", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", FileID: "f_alice_extra",
	})
	insertDocument(t, documentFixture{
		ID: "docs_alice_unrelated", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", FileID: "f_alice_unrelated",
	})

	pubKB, err := aliceWS.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: "Public KB", Visibility: ptr("public"),
	})
	if err != nil {
		t.Fatalf("create public KB: %v", err)
	}
	_, beforeUpdatedAt := fileVisibilityAndUpdatedAt(t, "f_alice_private")
	time.Sleep(5 * time.Millisecond)
	links, err := aliceWS.AddFilesToKnowledgeBase(ctx, pubKB.ID,
		[]string{"f_alice_private", "f_bob_private", "f_alice_trashed"})
	if err != nil || len(links) != 3 {
		t.Fatalf("workspace AddFiles = (%+v, %v)", links, err)
	}
	for _, link := range links {
		if link.KnowledgeBaseID != pubKB.ID || link.UserID != "alice" ||
			link.WorkspaceID != "ws_1" {
			t.Fatalf("workspace link fields = %+v", link)
		}
	}
	vis, afterUpdatedAt := fileVisibilityAndUpdatedAt(t, "f_alice_private")
	if vis != "public" || !afterUpdatedAt.After(beforeUpdatedAt) {
		t.Fatalf("alice private file after workspace add = visibility %q updatedAt %s (before %s)",
			vis, afterUpdatedAt, beforeUpdatedAt)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_bob_private"); vis != "private" {
		t.Fatalf("bob file visibility rewritten to %q", vis)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_alice_trashed"); vis != "private" {
		t.Fatalf("trashed alice file visibility rewritten to %q", vis)
	}

	privKB, err := aliceWS.Create(ctx, store.CreateKnowledgeBaseInput{
		Name: "Private KB", Visibility: ptr("private"),
	})
	if err != nil {
		t.Fatalf("create private KB: %v", err)
	}
	docLinks, err := aliceWS.AddFilesToKnowledgeBase(ctx, privKB.ID,
		[]string{"docs_alice_doc", "docs_bob_doc", "f_alice_extra"})
	if err != nil {
		t.Fatalf("workspace AddFiles docs: %v", err)
	}
	if len(docLinks) != 3 {
		t.Fatalf("workspace doc links = %+v, want 3", docLinks)
	}
	if got := documentKnowledgeBaseID(t, "docs_alice_doc"); !got.Valid || got.String != privKB.ID {
		t.Fatalf("docs_alice_doc knowledge_base_id = %+v", got)
	}
	if got := documentKnowledgeBaseID(t, "docs_alice_extra"); got.Valid {
		t.Fatalf("docs_alice_extra knowledge_base_id = %q, want NULL (direct file input only)",
			got.String)
	}
	if got := documentKnowledgeBaseID(t, "docs_bob_doc"); !got.Valid || got.String != privKB.ID {
		t.Fatalf("docs_bob_doc knowledge_base_id = %+v (baseline workspace visible docs)",
			got)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_alice_doc"); vis != "private" {
		t.Fatalf("f_alice_doc visibility = %q, want private", vis)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_alice_extra"); vis != "private" {
		t.Fatalf("f_alice_extra visibility = %q, want private", vis)
	}
	if vis := documentVisibility(t, "docs_alice_doc"); vis != "private" {
		t.Fatalf("docs_alice_doc visibility = %q, want private", vis)
	}
	if vis := documentVisibility(t, "docs_alice_extra"); vis != "private" {
		t.Fatalf("docs_alice_extra visibility = %q, want private (file_id link clause)", vis)
	}
	if vis := documentVisibility(t, "docs_bob_doc"); vis != "public" {
		t.Fatalf("bob document visibility = %q, want untouched public", vis)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_bob_doc"); vis != "private" {
		t.Fatalf("bob file visibility = %q, want untouched private", vis)
	}
	if vis := documentVisibility(t, "docs_alice_unrelated"); vis != "public" {
		t.Fatalf("unrelated document visibility = %q, want public", vis)
	}

	bobAdded, err := bobWS.AddFilesToKnowledgeBase(ctx, pubKB.ID, []string{"f_bob_extra"})
	if err != nil || len(bobAdded) != 1 || bobAdded[0].UserID != "bob" ||
		bobAdded[0].WorkspaceID != "ws_1" {
		t.Fatalf("bob add to alice public KB = (%+v, %v)", bobAdded, err)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_bob_extra"); vis != "public" {
		t.Fatalf("bob-owned file added to public KB visibility = %q, want public", vis)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws2", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})
	if got, err := aliceWS.AddFilesToKnowledgeBase(ctx, "kb_ws2", []string{"f_alice_public"}); err != nil || len(got) != 0 {
		t.Fatalf("cross-workspace AddFiles = (%+v, %v), want empty/nil", got, err)
	}
	if got, err := alicePersonal.AddFilesToKnowledgeBase(ctx, pubKB.ID, []string{"f_alice_public"}); err != nil || len(got) != 0 {
		t.Fatalf("personal store AddFiles to workspace KB = (%+v, %v), want empty/nil", got, err)
	}
	if got, err := carolWS2.AddFilesToKnowledgeBase(ctx, "kb_ws2", []string{"f_alice_public"}); err != nil || len(got) != 1 {
		t.Fatalf("carol ws2 AddFiles = (%+v, %v)", got, err)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_bob_private_add", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "private",
	})
	if got, err := aliceWS.AddFilesToKnowledgeBase(ctx, "kb_ws1_bob_private_add",
		[]string{"f_alice_public"}); err != nil || len(got) != 0 {
		t.Fatalf("add to another member private KB = (%+v, %v), want empty/nil", got, err)
	}
	if got, err := bobWS.AddFilesToKnowledgeBase(ctx, "kb_ws1_bob_private_add",
		[]string{"f_bob_extra"}); err != nil || len(got) != 1 {
		t.Fatalf("owner add to private workspace KB = (%+v, %v), want one link", got, err)
	}
}

func TestKnowledgeBaseStoreRemoveFilesFromKnowledgeBase(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	bobPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})
	aliceWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	carolWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	insertFileRow(t, fileFixture{ID: "f_1", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_2", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_3", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_doc_other", UserID: "alice"})

	kb, err := alicePersonal.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Remove KB"})
	if err != nil {
		t.Fatalf("create KB: %v", err)
	}
	if _, err := alicePersonal.AddFilesToKnowledgeBase(ctx, kb.ID, []string{"f_1", "f_2"}); err != nil {
		t.Fatalf("seed links: %v", err)
	}

	affected, err := alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"f_1"})
	if err != nil || affected != 1 {
		t.Fatalf("Remove f_1 = (%d, %v), want (1, nil)", affected, err)
	}
	if got := knowledgeBaseLinkFileIDs(t, kb.ID); !slices.Equal(got, []string{"f_2"}) {
		t.Fatalf("links after remove = %v, want [f_2]", got)
	}

	insertDocument(t, documentFixture{
		ID: "docs_remove", UserID: "alice", FileID: "f_3", KnowledgeBaseID: kb.ID,
	})
	insertKnowledgeBaseFile(t, kb.ID, "f_3", "alice", nil)
	affected, err = alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"docs_remove"})
	if err != nil || affected != 1 {
		t.Fatalf("Remove doc = (%d, %v), want (1, nil)", affected, err)
	}
	if got := documentKnowledgeBaseID(t, "docs_remove"); got.Valid {
		t.Fatalf("docs_remove knowledge_base_id = %q, want NULL", got.String)
	}
	if got := knowledgeBaseLinkFileIDs(t, kb.ID); !slices.Equal(got, []string{"f_2"}) {
		t.Fatalf("links after doc remove = %v, want [f_2]", got)
	}

	insertDocument(t, documentFixture{
		ID: "docs_remove_null", UserID: "alice", KnowledgeBaseID: kb.ID,
	})
	affected, err = alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"docs_remove_null"})
	if err != nil || affected != 0 {
		t.Fatalf("Remove null-file doc = (%d, %v), want (0, nil)", affected, err)
	}
	if got := documentKnowledgeBaseID(t, "docs_remove_null"); got.Valid {
		t.Fatalf("docs_remove_null knowledge_base_id = %q, want NULL", got.String)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_other", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "docs_other_kb", UserID: "alice", FileID: "f_doc_other",
		KnowledgeBaseID: "kb_other",
	})
	insertKnowledgeBaseFile(t, kb.ID, "f_doc_other", "alice", nil)
	affected, err = alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"docs_other_kb"})
	if err != nil || affected != 1 {
		t.Fatalf("Remove doc belonging to other KB = (%d, %v), want (1, nil)", affected, err)
	}
	if got := documentKnowledgeBaseID(t, "docs_other_kb"); !got.Valid || got.String != "kb_other" {
		t.Fatalf("docs_other_kb knowledge_base_id = %+v, want kb_other (KB filter)", got)
	}

	if affected, err := alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID, nil); err != nil || affected != 0 {
		t.Fatalf("Remove empty = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"f_missing", "kb ?"}); err != nil || affected != 0 {
		t.Fatalf("Remove missing = (%d, %v), want (0, nil)", affected, err)
	}
	if got := knowledgeBaseLinkFileIDs(t, kb.ID); !slices.Equal(got, []string{"f_2"}) {
		t.Fatalf("links after no-op removes = %v, want [f_2]", got)
	}
	if affected, err := alicePersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID,
		[]string{"f_2", "f_2"}); err != nil || affected != 1 {
		t.Fatalf("Remove duplicate ids = (%d, %v), want (1, nil)", affected, err)
	}

	insertKnowledgeBaseFile(t, kb.ID, "f_1", "alice", nil)
	if affected, err := bobPersonal.RemoveFilesFromKnowledgeBase(ctx, kb.ID,
		[]string{"f_1"}); err != nil || affected != 0 {
		t.Fatalf("cross-user personal remove = (%d, %v), want (0, nil)", affected, err)
	}
	if got := knowledgeBaseLinkFileIDs(t, kb.ID); !slices.Equal(got, []string{"f_1"}) {
		t.Fatalf("cross-user remove changed links: %v", got)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "f_ws1", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseFile(t, "kb_ws1", "f_ws1", "alice", ptr("ws_1"))
	insertDocument(t, documentFixture{
		ID: "docs_ws1_public", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", FileID: "f_ws1", KnowledgeBaseID: "kb_ws1",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws1_private", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", FileID: "f_ws1", KnowledgeBaseID: "kb_ws1",
	})

	if affected, err := carolWS2.RemoveFilesFromKnowledgeBase(ctx, "kb_ws1",
		[]string{"f_ws1"}); err != nil || affected != 0 {
		t.Fatalf("cross-workspace remove = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err := bobWS.RemoveFilesFromKnowledgeBase(ctx, "kb_ws1",
		[]string{"docs_ws1_private"}); err != nil || affected != 0 {
		t.Fatalf("workspace member remove of private doc = (%d, %v), want (0, nil)", affected, err)
	}
	if got := documentKnowledgeBaseID(t, "docs_ws1_private"); !got.Valid || got.String != "kb_ws1" {
		t.Fatalf("private doc knowledge_base_id = %+v, want kb_ws1", got)
	}
	if affected, err := bobWS.RemoveFilesFromKnowledgeBase(ctx, "kb_ws1",
		[]string{"docs_ws1_public", "f_ws1"}); err != nil || affected != 1 {
		t.Fatalf("workspace member remove public doc + link = (%d, %v), want (1, nil)", affected, err)
	}
	if got := documentKnowledgeBaseID(t, "docs_ws1_public"); got.Valid {
		t.Fatalf("public doc knowledge_base_id = %q, want NULL", got.String)
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_ws1"); len(got) != 0 {
		t.Fatalf("workspace links after remove = %v, want none", got)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_b", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseFile(t, "kb_ws1_b", "f_ws1", "alice", ptr("ws_1"))
	if affected, err := alicePersonal.RemoveFilesFromKnowledgeBase(ctx, "kb_ws1_b",
		[]string{"f_ws1"}); err != nil || affected != 0 {
		t.Fatalf("personal remove of workspace link = (%d, %v), want (0, nil)", affected, err)
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_ws1_b"); !slices.Equal(got, []string{"f_ws1"}) {
		t.Fatalf("personal remove changed workspace links: %v", got)
	}
	if affected, err := aliceWS.RemoveFilesFromKnowledgeBase(ctx, "kb_ws1_b",
		[]string{"f_ws1", "f_ws1"}); err != nil || affected != 1 {
		t.Fatalf("workspace duplicate remove = (%d, %v), want (1, nil)", affected, err)
	}

	var nilStore *store.KnowledgeBaseStore
	if affected, nilErr := nilStore.RemoveFilesFromKnowledgeBase(ctx, "x", []string{"f_1"}); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil store remove = (%d, %v), want ErrNilDB", affected, nilErr)
	}
	nilDB := store.NewKnowledgeBaseStore(nil, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	if affected, nilErr := nilDB.RemoveFilesFromKnowledgeBase(ctx, "x", []string{"f_1"}); !errors.Is(nilErr, store.ErrNilDB) || affected != 0 {
		t.Fatalf("nil db remove = (%d, %v), want ErrNilDB", affected, nilErr)
	}
}

func TestKnowledgeBaseStoreFilesSharedReadModelRegression(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	insertFileRow(t, fileFixture{ID: "f_shared", UserID: "alice", Size: 40})
	insertFileRow(t, fileFixture{ID: "f_unique_a", UserID: "alice", Size: 60})
	insertFileRow(t, fileFixture{ID: "f_unique_b", UserID: "alice", Size: 80})

	kbA, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "KB A"})
	if err != nil {
		t.Fatalf("create kbA: %v", err)
	}
	kbB, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{Name: "KB B"})
	if err != nil {
		t.Fatalf("create kbB: %v", err)
	}
	if _, err := alice.AddFilesToKnowledgeBase(ctx, kbA.ID,
		[]string{"f_shared", "f_unique_a"}); err != nil {
		t.Fatalf("add kbA: %v", err)
	}
	if _, err := alice.AddFilesToKnowledgeBase(ctx, kbB.ID,
		[]string{"f_shared", "f_unique_b"}); err != nil {
		t.Fatalf("add kbB: %v", err)
	}

	exclusiveA, err := alice.FindExclusiveFileIDs(ctx, kbA.ID)
	if err != nil || !slices.Equal(sortedStrings(exclusiveA), []string{"f_unique_a"}) {
		t.Fatalf("kbA exclusive = (%v, %v), want [f_unique_a]", exclusiveA, err)
	}
	exclusiveB, err := alice.FindExclusiveFileIDs(ctx, kbB.ID)
	if err != nil || !slices.Equal(sortedStrings(exclusiveB), []string{"f_unique_b"}) {
		t.Fatalf("kbB exclusive = (%v, %v), want [f_unique_b]", exclusiveB, err)
	}
	requireFileUsage(t, alice, kbA.ID, 100)
	requireFileUsage(t, alice, kbB.ID, 120)

	if affected, err := alice.RemoveFilesFromKnowledgeBase(ctx, kbA.ID,
		[]string{"f_shared"}); err != nil || affected != 1 {
		t.Fatalf("remove shared from kbA = (%d, %v)", affected, err)
	}
	exclusiveB, err = alice.FindExclusiveFileIDs(ctx, kbB.ID)
	if err != nil || !slices.Equal(sortedStrings(exclusiveB), []string{"f_shared", "f_unique_b"}) {
		t.Fatalf("kbB exclusive after kbA removal = (%v, %v), want [f_shared f_unique_b]",
			exclusiveB, err)
	}
	requireFileUsage(t, alice, kbA.ID, 60)
	requireFileUsage(t, alice, kbB.ID, 120)
}

func TestKnowledgeBaseStoreWriteSQLInjectionAndSpecialCharacters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_safe", UserID: "alice", Name: "Safe"})
	insertFileRow(t, fileFixture{ID: "f_safe", UserID: "alice", Size: 3})
	insertKnowledgeBaseFile(t, "kb_safe", "f_safe", "alice", nil)

	ctx := testContext(t)
	s := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	injections := []string{
		`kb_safe' OR '1'='1`,
		`kb_safe"; DROP TABLE knowledge_bases; --`,
		"' OR 1=1 --",
		"$1",
		"kb_safe\nOR true",
	}
	for _, id := range injections {
		if affected, err := s.Update(ctx, id, store.KnowledgeBaseUpdate{
			Name: store.SetOptional("hijacked"),
		}); err != nil || affected != 0 {
			t.Fatalf("Update(%q) = (%d, %v), want (0, nil)", id, affected, err)
		}
		if affected, err := s.Delete(ctx, id); err != nil || affected != 0 {
			t.Fatalf("Delete(%q) = (%d, %v), want (0, nil)", id, affected, err)
		}
		if links, err := s.AddFilesToKnowledgeBase(ctx, id, []string{"f_safe"}); err != nil || len(links) != 0 {
			t.Fatalf("AddFiles(%q) = (%+v, %v), want empty/nil", id, links, err)
		}
		if links, err := s.AddFilesToKnowledgeBase(ctx, "kb_safe", []string{id}); err == nil || len(links) != 0 {
			t.Fatalf("AddFiles odd file id %q = (%+v, %v), want typed error", id, links, err)
		}
		if affected, err := s.RemoveFilesFromKnowledgeBase(ctx, "kb_safe", []string{id}); err != nil || affected != 0 {
			t.Fatalf("RemoveFiles(%q) = (%d, %v), want (0, nil)", id, affected, err)
		}
	}

	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases`); got != 1 {
		t.Fatalf("knowledge_bases count = %d, want 1 (table intact)", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_base_files`); got != 1 {
		t.Fatalf("knowledge_base_files count = %d, want 1 (links intact)", got)
	}
	if links := knowledgeBaseLinkFileIDs(t, "kb_safe"); !slices.Equal(links, []string{"f_safe"}) {
		t.Fatalf("links after injection attempts = %v", links)
	}
	rec := requireKnowledgeBase(t, s, "kb_safe")
	if rec.Name != "Safe" {
		t.Fatalf("kb_safe name = %q, want Safe", rec.Name)
	}

	specialName := "Robert'); DROP TABLE knowledge_bases; -- $1 % _ ✓"
	if affected, err := s.Update(ctx, "kb_safe", store.KnowledgeBaseUpdate{
		Name: store.SetOptional(specialName),
	}); err != nil || affected != 1 {
		t.Fatalf("Update special name = (%d, %v), want (1, nil)", affected, err)
	}
	if rec := requireKnowledgeBase(t, s, "kb_safe"); rec.Name != specialName {
		t.Fatalf("special name stored as %q, want %q", rec.Name, specialName)
	}
}
