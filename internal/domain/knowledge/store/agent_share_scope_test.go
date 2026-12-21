package store_test

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireStoreDocument(t *testing.T, s *store.DocumentStore, id string) *store.DocumentRecord {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q): %v", id, err)
	}
	if rec == nil {
		t.Fatalf("FindByID(%q) = nil, want document", id)
	}
	return rec
}

func requireNoStoreDocument(t *testing.T, s *store.DocumentStore, id string) {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q): %v", id, err)
	}
	if rec != nil {
		t.Fatalf("FindByID(%q) = %+v, want nil", id, rec)
	}
}

func TestDocumentStoreAgentShareScopeAndProvenance(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	ctx := testContext(t)
	shareA := core.AgentShareDocumentAccessScope("share-a", "topic-a", "visitor-a")
	wrongShare := core.AgentShareDocumentAccessScope("share-b", "topic-a", "visitor-a")
	wrongTopic := core.AgentShareDocumentAccessScope("share-a", "topic-b", "visitor-a")
	wrongVisitor := core.AgentShareDocumentAccessScope("share-a", "topic-a", "visitor-b")

	ordinaryAlice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	shareAlice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", DocumentAccessScope: shareA,
	})
	shareAliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), DocumentAccessScope: shareA,
	})
	wrongShareStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", DocumentAccessScope: wrongShare,
	})
	wrongTopicStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", DocumentAccessScope: wrongTopic,
	})
	wrongVisitorStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", DocumentAccessScope: wrongVisitor,
	})
	shareBob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", DocumentAccessScope: shareA,
	})

	// Create through the agentShare scope stores server-owned provenance and
	// strips caller-supplied agentShare (even when it differs).
	created, err := shareAlice.Create(ctx, store.CreateDocumentRecord{
		FileType:   core.CustomDocumentFileType,
		Title:      ptr("Visitor note"),
		Filename:   ptr("visitor.md"),
		Content:    ptr("visitor content"),
		Source:     "agent-document://agent-a/visitor.md",
		SourceType: "agent",
		Metadata: map[string]any{
			"purpose": "visitor",
			"agentShare": map[string]any{
				"shareId": "forged-share", "topicId": "forged-topic", "visitorUserId": "forged",
			},
		},
		Slug: store.SetOptional(ptr("visitor-note")),
	})
	if err != nil {
		t.Fatalf("agentShare Create: %v", err)
	}
	expectedProvenance := map[string]any{
		"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
	}
	if created.Metadata["purpose"] != "visitor" {
		t.Fatalf("created metadata = %#v", created.Metadata)
	}
	provenance, ok := created.Metadata["agentShare"].(map[string]any)
	if !ok || provenance["shareId"] != "share-a" || provenance["topicId"] != "topic-a" ||
		provenance["visitorUserId"] != "visitor-a" {
		t.Fatalf("created provenance = %#v", created.Metadata["agentShare"])
	}
	requireJSONEqual(t, "share provenance", map[string]any(provenance), expectedProvenance)

	// Nil metadata in agentShare scope still receives provenance.
	nilMeta, err := shareAliceWS.Create(ctx, store.CreateDocumentRecord{
		FileType: core.CustomDocumentFileType, Title: ptr("WS visitor"), Source: "agent",
		SourceType: "agent", Metadata: nil,
	})
	if err != nil {
		t.Fatalf("agentShare workspace Create(nil metadata): %v", err)
	}
	if nilMeta.Metadata["agentShare"] == nil {
		t.Fatalf("nil metadata lost provenance: %#v", nilMeta.Metadata)
	}

	// Matching scope reads the row; ordinary and other provenance scopes do not.
	requireStoreDocument(t, shareAlice, created.ID)
	requireStoreDocument(t, shareAliceWS, nilMeta.ID)
	if _, err := shareAlice.FindByIDFull(ctx, created.ID); err != nil {
		t.Fatalf("FindByIDFull agentShare: %v", err)
	}
	full, err := shareAlice.FindByIDFull(ctx, created.ID)
	if err != nil || full == nil || full.Metadata["purpose"] != "visitor" {
		t.Fatalf("FindByIDFull agentShare = (%+v, %v)", full, err)
	}
	if ids, err := shareAlice.FindByIDs(ctx, []string{created.ID, nilMeta.ID}); err != nil ||
		len(ids) != 1 || ids[0].ID != created.ID {
		t.Fatalf("FindByIDs agentShare = (%d, %v), want only personal doc", len(ids), err)
	}
	if rec, err := shareAlice.FindBySlug(ctx, "visitor-note"); err != nil || rec == nil || rec.ID != created.ID {
		t.Fatalf("FindBySlug agentShare = (%+v, %v)", rec, err)
	}
	if rec, err := shareAlice.FindBySource(ctx, "agent-document://agent-a/visitor.md", "agent"); err != nil ||
		rec == nil || rec.ID != created.ID {
		t.Fatalf("FindBySource agentShare = (%+v, %v)", rec, err)
	}
	query, err := shareAlice.QueryDocuments(ctx, store.QueryDocumentsParams{
		SourceTypes: []string{"agent"},
	})
	if err != nil || len(query.Items) != 1 || query.Items[0].ID != created.ID {
		t.Fatalf("QueryDocuments agentShare = (%+v, %v)", query, err)
	}

	for name, s := range map[string]*store.DocumentStore{
		"ordinary":      ordinaryAlice,
		"wrong share":   wrongShareStore,
		"wrong topic":   wrongTopicStore,
		"wrong visitor": wrongVisitorStore,
		"other user":    shareBob,
		"workspace ordinary": store.NewDocumentStore(testDB, store.DocumentStoreOptions{
			UserID: "alice", WorkspaceID: ptr("ws_1"),
		}),
	} {
		requireNoStoreDocument(t, s, created.ID)
		if rec, err := s.FindBySlug(ctx, "visitor-note"); err != nil || rec != nil {
			t.Fatalf("%s FindBySlug = (%+v, %v), want nil", name, rec, err)
		}
		if rec, err := s.FindBySource(ctx, "agent-document://agent-a/visitor.md", "agent"); err != nil || rec != nil {
			t.Fatalf("%s FindBySource = (%+v, %v), want nil", name, rec, err)
		}
		if q, err := s.QueryDocuments(ctx, store.QueryDocumentsParams{
			SourceTypes: []string{"agent"},
		}); err != nil || len(q.Items) != 0 {
			t.Fatalf("%s QueryDocuments = (%d items, %v), want empty", name, len(q.Items), err)
		}
	}
	// Workspace public agentShare document is visible in workspace scope only
	// with matching provenance.
	ordinaryBobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	requireNoStoreDocument(t, ordinaryBobWS, nilMeta.ID)
	shareBobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"), DocumentAccessScope: shareA,
	})
	requireStoreDocument(t, shareBobWS, nilMeta.ID)
	if rec, err := shareBobWS.FindByIDFull(ctx, nilMeta.ID); err != nil || rec == nil ||
		rec.WorkspaceID != "ws_1" {
		t.Fatalf("shareBobWS FindByIDFull = (%+v, %v)", rec, err)
	}

	// Update scopes: matching scope can update and its metadata patch is forced
	// to the store's provenance; other scopes match zero rows.
	if updated, err := wrongVisitorStore.Update(ctx, created.ID, store.DocumentUpdate{
		Title: store.SetOptional(ptr("forged")),
	}); err != nil || updated != nil {
		t.Fatalf("wrong visitor Update = (%v, %v), want nil/nil", updated, err)
	}
	if updated, err := ordinaryAlice.Update(ctx, created.ID, store.DocumentUpdate{
		Title: store.SetOptional(ptr("forged")),
	}); err != nil || updated != nil {
		t.Fatalf("ordinary Update = (%v, %v), want nil/nil", updated, err)
	}
	if _, err := shareAlice.Update(ctx, created.ID, store.DocumentUpdate{
		Title: store.SetOptional(ptr("Updated visitor")),
		Metadata: store.SetOptional(map[string]any{
			"purpose": "updated",
			"agentShare": map[string]any{
				"shareId": "forged", "topicId": "forged", "visitorUserId": "forged",
			},
		}),
	}); err != nil {
		t.Fatalf("share Update: %v", err)
	}
	updatedRec, err := shareAlice.FindByIDFull(ctx, created.ID)
	if err != nil || updatedRec == nil || updatedRec.Title != "Updated visitor" ||
		updatedRec.Metadata["purpose"] != "updated" {
		t.Fatalf("updated record = (%+v, %v)", updatedRec, err)
	}
	updatedProvenance, ok := updatedRec.Metadata["agentShare"].(map[string]any)
	if !ok || updatedProvenance["shareId"] != "share-a" ||
		updatedProvenance["topicId"] != "topic-a" ||
		updatedProvenance["visitorUserId"] != "visitor-a" {
		t.Fatalf("updated provenance = %#v", updatedRec.Metadata["agentShare"])
	}

	// Folder lookup/creation and breadcrumb follow the same scope.
	folder, err := shareAlice.FindOrCreateFolder(ctx, "Visitor folder", nil)
	if err != nil {
		t.Fatalf("FindOrCreateFolder agentShare: %v", err)
	}
	if folder.Metadata["agentShare"] == nil {
		t.Fatalf("folder metadata missing provenance: %#v", folder.Metadata)
	}
	if _, err := ordinaryAlice.FindOrCreateFolder(ctx, "Visitor folder", nil); err != nil {
		t.Fatalf("ordinary FindOrCreateFolder: %v", err)
	}
	chain, err := shareAlice.FolderBreadcrumb(ctx, folder.ID)
	if err != nil || len(chain) != 1 || chain[0].ID != folder.ID {
		t.Fatalf("agentShare breadcrumb = (%+v, %v)", chain, err)
	}
	if chain, err := ordinaryAlice.FolderBreadcrumb(ctx, folder.ID); err != nil || len(chain) != 0 {
		t.Fatalf("ordinary breadcrumb = (%+v, %v), want empty", chain, err)
	}

	// Delete scopes: wrong scope deletes nothing; matching scope deletes.
	if affected, err := wrongShareStore.Delete(ctx, created.ID); err != nil || affected != 0 {
		t.Fatalf("wrong share Delete = (%d, %v), want 0", affected, err)
	}
	if affected, err := shareAlice.Delete(ctx, created.ID); err != nil || affected != 1 {
		t.Fatalf("share Delete = (%d, %v), want 1", affected, err)
	}
	requireNoStoreDocument(t, shareAlice, created.ID)

	// File reference provenance: FindByFileID takes a FileAccessScope.
	shareFile := core.AgentShareFileAccessScope("share-a", "visitor-a")
	insertFileRow(t, fileFixture{
		ID: "file_share_scope", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "visitorUserId": "visitor-a",
		}},
	})
	insertFileRow(t, fileFixture{ID: "file_plain_scope", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "docs_file_share_scope", UserID: "alice", FileID: "file_share_scope",
		FileType: core.CustomDocumentFileType, Title: "Share file doc",
		Source: "agent", SourceType: "agent",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
		}},
	})
	insertDocument(t, documentFixture{
		ID: "docs_file_plain_scope", UserID: "alice", FileID: "file_plain_scope",
		FileType: core.CustomDocumentFileType, Title: "Plain file doc",
		Source: "document", SourceType: "api",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
		}},
	})

	if rec, err := ordinaryAlice.FindByFileID(ctx, "file_share_scope"); err != nil || rec != nil {
		t.Fatalf("ordinary FindByFileID(share file) = (%+v, %v), want nil", rec, err)
	}
	if rec, err := shareAlice.FindByFileID(ctx, "file_share_scope", shareFile); err != nil ||
		rec == nil || rec.ID != "docs_file_share_scope" {
		t.Fatalf("agentShare FindByFileID(share file) = (%+v, %v)", rec, err)
	}
	if rec, err := shareAlice.FindByFileID(
		ctx, "file_share_scope", core.AgentShareFileAccessScope("share-a", "visitor-b"),
	); err != nil || rec != nil {
		t.Fatalf("wrong visitor FindByFileID = (%+v, %v), want nil", rec, err)
	}
	// Baseline asymmetry: FindByFileID does not apply the document-metadata
	// agentShare exclusion, so the owner-visible doc still resolves by id.
	if rec, err := ordinaryAlice.FindByFileID(ctx, "file_plain_scope"); err != nil ||
		rec == nil || rec.ID != "docs_file_plain_scope" {
		t.Fatalf("ordinary FindByFileID(plain file) = (%+v, %v)", rec, err)
	}
	// Read scope always excludes documents backed by an agentShare file, even
	// for an agentShare document scope (baseline notAgentShareFileReference).
	requireNoStoreDocument(t, shareAlice, "docs_file_share_scope")
	requireStoreDocument(t, shareAlice, "docs_file_plain_scope")

	// Invalid configured scopes fail before touching the query path.
	invalidDocStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", DocumentAccessScope: core.DocumentAccessScope{
			Type: core.DocumentAccessScopeTypeAgentShare, ShareID: "share-a",
		},
	})
	if _, err := invalidDocStore.FindByID(ctx, created.ID); !errors.Is(
		err, core.ErrInvalidDocumentAccessScope,
	) {
		t.Fatalf("invalid document scope FindByID error = %v", err)
	}
	if _, err := invalidDocStore.Create(ctx, store.CreateDocumentRecord{
		FileType: core.CustomDocumentFileType, Source: "x", SourceType: "api",
	}); !errors.Is(err, core.ErrInvalidDocumentAccessScope) {
		t.Fatalf("invalid document scope Create error = %v", err)
	}
	if _, err := invalidDocStore.QueryDocuments(ctx, store.QueryDocumentsParams{}); !errors.Is(
		err, core.ErrInvalidDocumentAccessScope,
	) {
		t.Fatalf("invalid document scope QueryDocuments error = %v", err)
	}
	if _, err := ordinaryAlice.FindByFileID(ctx, "file_plain_scope", core.FileAccessScope{
		Type: core.FileAccessScopeTypeAgentShare,
	}); !errors.Is(err, core.ErrInvalidFileAccessScope) {
		t.Fatalf("invalid file scope FindByFileID error = %v", err)
	}
}

func TestFileStoreAndWriteStoreAgentShareScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	ctx := testContext(t)
	insertFileRow(t, fileFixture{ID: "f_ordinary", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "f_share_a", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "visitorUserId": "visitor-a",
		}},
	})
	insertFileRow(t, fileFixture{
		ID: "f_share_b", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "visitorUserId": "visitor-b",
		}},
	})
	insertFileRow(t, fileFixture{
		ID: "f_share_null", UserID: "alice", Metadata: map[string]any{"agentShare": nil},
	})
	insertFileRow(t, fileFixture{
		ID: "f_ws_share", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "visitorUserId": "visitor-a",
		}},
	})
	insertFileRow(t, fileFixture{
		ID: "f_bob_share", UserID: "bob",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "visitorUserId": "visitor-a",
		}},
	})

	alice := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	aliceWS := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bob := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "bob"})
	shareA := core.AgentShareFileAccessScope("share-a", "visitor-a")
	shareB := core.AgentShareFileAccessScope("share-a", "visitor-b")
	wrongShare := core.AgentShareFileAccessScope("share-b", "visitor-a")
	ordinary := core.OrdinaryFileAccessScope()

	// Ordinary reads hide every agentShare row.
	if rec, err := alice.FindByID(ctx, "f_share_a"); err != nil || rec != nil {
		t.Fatalf("ordinary FindByID(agentShare) = (%+v, %v)", rec, err)
	}
	ordinaryList, err := alice.FindByIDs(ctx, []string{"f_ordinary", "f_share_a", "f_share_null"})
	if err != nil || len(ordinaryList) != 1 || ordinaryList[0].ID != "f_ordinary" {
		t.Fatalf("ordinary FindByIDs = (%+v, %v)", ordinaryList, err)
	}

	// Matching agentShare scope returns exactly its provenance rows.
	rec, err := alice.FindByID(ctx, "f_share_a", shareA)
	if err != nil || rec == nil || rec.ID != "f_share_a" {
		t.Fatalf("agentShare FindByID = (%+v, %v)", rec, err)
	}
	if rec, err := alice.FindByID(ctx, "f_share_b", shareA); err != nil || rec != nil {
		t.Fatalf("agentShare share-a/visitor-a read visitor-b row = (%+v, %v)", rec, err)
	}
	if rec, err := alice.FindByID(ctx, "f_share_a", shareB); err != nil || rec != nil {
		t.Fatalf("visitor-b scope read visitor-a row = (%+v, %v), want nil", rec, err)
	}
	if rec, err := alice.FindByID(ctx, "f_share_a", wrongShare); err != nil || rec != nil {
		t.Fatalf("wrong share FindByID = (%+v, %v)", rec, err)
	}
	if rec, err := alice.FindByID(ctx, "f_share_null", shareA); err != nil || rec != nil {
		t.Fatalf("null provenance FindByID = (%+v, %v)", rec, err)
	}
	if rec, err := alice.FindByID(ctx, "f_ordinary", shareA); err != nil || rec != nil {
		t.Fatalf("ordinary row matched by agentShare scope = (%+v, %v)", rec, err)
	}
	shareList, err := alice.FindByIDs(ctx, []string{
		"f_ordinary", "f_share_a", "f_share_b", "f_share_a", "f_share_null",
	}, shareA)
	if err != nil || len(shareList) != 1 || shareList[0].ID != "f_share_a" {
		t.Fatalf("agentShare FindByIDs = (%+v, %v), want only f_share_a", shareList, err)
	}
	shareBList, err := alice.FindByIDs(ctx, []string{"f_share_a", "f_share_b"}, shareB)
	if err != nil || len(shareBList) != 1 || shareBList[0].ID != "f_share_b" {
		t.Fatalf("visitor-b FindByIDs = (%+v, %v), want only f_share_b", shareBList, err)
	}
	if rec, err := alice.FindByID(ctx, "f_share_b", shareB); err != nil || rec == nil || rec.ID != "f_share_b" {
		t.Fatalf("visitor-b scope FindByID = (%+v, %v)", rec, err)
	}
	if rec, err := bob.FindByID(ctx, "f_share_a", shareA); err != nil || rec != nil {
		t.Fatalf("bob read alice share file = (%+v, %v)", rec, err)
	}
	if rec, err := bob.FindByID(ctx, "f_bob_share", shareA); err != nil || rec == nil || rec.ID != "f_bob_share" {
		t.Fatalf("bob read own share file = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindByID(ctx, "f_ws_share", shareA); err != nil || rec == nil || rec.ID != "f_ws_share" {
		t.Fatalf("workspace agentShare FindByID = (%+v, %v)", rec, err)
	}
	if rec, err := aliceWS.FindByID(ctx, "f_share_a", shareA); err != nil || rec != nil {
		t.Fatalf("workspace read personal share file = (%+v, %v)", rec, err)
	}
	// Topic on the scope is accepted but not part of file provenance.
	if rec, err := alice.FindByID(
		ctx, "f_share_a", core.AgentShareFileAccessScopeWithTopic("share-a", "visitor-a", "topic-a"),
	); err != nil || rec == nil || rec.ID != "f_share_a" {
		t.Fatalf("agentShare+topic FindByID = (%+v, %v)", rec, err)
	}

	// Invalid scopes and nil DB.
	if _, err := alice.FindByID(ctx, "f_share_a", core.FileAccessScope{
		Type: core.FileAccessScopeTypeAgentShare,
	}); !errors.Is(err, core.ErrInvalidFileAccessScope) {
		t.Fatalf("invalid scope FindByID error = %v", err)
	}
	if _, err := alice.FindByIDs(ctx, []string{"f_share_a"}, core.FileAccessScope{Type: "other"}); !errors.Is(
		err, core.ErrInvalidFileAccessScope,
	) {
		t.Fatalf("invalid scope FindByIDs error = %v", err)
	}
	if _, err := store.NewFileStore(nil, store.FileStoreOptions{UserID: "alice"}).
		FindByID(ctx, "f_share_a", shareA); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByID error = %v", err)
	}

	// Attachment lookup supports agentShare and validates scopes.
	lookup := store.NewFileStoreAttachmentLookup(alice)
	attachments, err := lookup.FindByIDs(ctx, []string{"f_ordinary", "f_share_a", "f_share_b"}, shareA)
	if err != nil || len(attachments) != 1 || attachments[0].ID != "f_share_a" {
		t.Fatalf("attachment lookup agentShare = (%+v, %v)", attachments, err)
	}
	if _, err := lookup.FindByIDs(ctx, []string{"f_share_a"}, core.FileAccessScope{
		Type: core.FileAccessScopeTypeOrdinary, ShareID: "x",
	}); !errors.Is(err, core.ErrInvalidFileAccessScope) {
		t.Fatalf("attachment invalid scope error = %v", err)
	}

	// FileWriteStore with an agentShare scope injects provenance on create and
	// update, scopes updates/deletes to that provenance, and keeps QueryFiles
	// on the baseline ordinary listing predicate.
	writeShare := store.NewFileWriteStore(testDB, store.FileWriteStoreOptions{
		UserID: "alice", AccessScope: shareA,
	})
	created, err := writeShare.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "visitor.txt", Size: 12, URL: "https://files.test/visitor.txt",
		Metadata: map[string]any{
			"purpose": "upload",
			"agentShare": map[string]any{
				"shareId": "forged", "visitorUserId": "forged",
			},
		},
	})
	if err != nil {
		t.Fatalf("agentShare CreateFile: %v", err)
	}
	provenance, ok := created.Metadata["agentShare"].(map[string]any)
	if !ok || provenance["shareId"] != "share-a" || provenance["visitorUserId"] != "visitor-a" ||
		created.Metadata["purpose"] != "upload" {
		t.Fatalf("created file metadata = %#v", created.Metadata)
	}
	if rec, err := alice.FindByID(ctx, created.ID); err != nil || rec != nil {
		t.Fatalf("ordinary read of agentShare file = (%+v, %v)", rec, err)
	}
	if rec, err := alice.FindByID(ctx, created.ID, shareA); err != nil || rec == nil || rec.ID != created.ID {
		t.Fatalf("agentShare read of created file = (%+v, %v)", rec, err)
	}

	nilCreated, err := writeShare.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "visitor-nil.txt", Size: 1, URL: "https://files.test/vn.txt",
		Metadata: nil,
	})
	if err != nil {
		t.Fatalf("agentShare CreateFile(nil metadata): %v", err)
	}
	if nilCreated.Metadata["agentShare"] == nil {
		t.Fatalf("nil metadata file lost provenance: %#v", nilCreated.Metadata)
	}

	if rec, err := writeShare.UpdateFile(ctx, created.ID, store.FileUpdate{
		Name: store.SetOptional("visitor-renamed.txt"),
		Metadata: store.SetOptional[any](map[string]any{
			"purpose": "renamed",
			"agentShare": map[string]any{
				"shareId": "forged", "visitorUserId": "forged",
			},
		}),
	}); err != nil || rec == nil {
		t.Fatalf("agentShare UpdateFile = (%+v, %v)", rec, err)
	} else if rec.Metadata["purpose"] != "renamed" ||
		rec.Metadata["agentShare"].(map[string]any)["shareId"] != "share-a" {
		t.Fatalf("updated file metadata = %#v", rec.Metadata)
	}
	ordinaryWrite := store.NewFileWriteStore(testDB, store.FileWriteStoreOptions{UserID: "alice"})
	if rec, err := ordinaryWrite.UpdateFile(ctx, created.ID, store.FileUpdate{
		Name: store.SetOptional("forged"),
	}); err != nil || rec != nil {
		t.Fatalf("ordinary UpdateFile on agentShare row = (%+v, %v)", rec, err)
	}
	if affected, err := ordinaryWrite.DeleteFile(ctx, created.ID); err != nil || affected != 0 {
		t.Fatalf("ordinary DeleteFile on agentShare row = (%d, %v)", affected, err)
	}
	if affected, err := writeShare.DeleteFile(ctx, created.ID, store.FileDeleteOptions{
		AccessScope: &ordinary,
	}); err != nil || affected != 0 {
		t.Fatalf("override ordinary DeleteFile = (%d, %v)", affected, err)
	}
	if affected, err := writeShare.DeleteFile(ctx, created.ID); err != nil || affected != 1 {
		t.Fatalf("agentShare DeleteFile = (%d, %v)", affected, err)
	}
	if affected, err := writeShare.DeleteFiles(
		ctx, []string{nilCreated.ID}, store.FileDeleteOptions{AccessScope: &ordinary},
	); err != nil || affected != 0 {
		t.Fatalf("override ordinary DeleteFiles = (%d, %v)", affected, err)
	}
	if affected, err := writeShare.DeleteFiles(
		ctx, []string{nilCreated.ID}, store.FileDeleteOptions{AccessScope: &shareA},
	); err != nil || affected != 1 {
		t.Fatalf("agentShare DeleteFiles = (%d, %v)", affected, err)
	}

	ordinaryCreated, err := ordinaryWrite.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "ordinary.txt", Size: 1, URL: "https://files.test/o.txt",
	})
	if err != nil {
		t.Fatalf("ordinary CreateFile: %v", err)
	}
	query, err := writeShare.QueryFiles(ctx, store.QueryFilesParams{})
	if err != nil || len(query.Items) != 2 {
		t.Fatalf("agentShare store QueryFiles = (%+v, %v), want 2 ordinary rows", query, err)
	}
	queryIDs := map[string]bool{}
	for _, item := range query.Items {
		queryIDs[item.ID] = true
	}
	if !queryIDs["f_ordinary"] || !queryIDs[ordinaryCreated.ID] || queryIDs[created.ID] {
		t.Fatalf("agentShare store QueryFiles ids = %v, want ordinary rows only", queryIDs)
	}

	invalidWrite := store.NewFileWriteStore(testDB, store.FileWriteStoreOptions{
		UserID: "alice", AccessScope: core.FileAccessScope{Type: "bogus"},
	})
	if _, err := invalidWrite.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "bad.txt", Size: 1, URL: "https://files.test/bad.txt",
	}); !errors.Is(err, core.ErrInvalidFileAccessScope) {
		t.Fatalf("invalid write AccessScope error = %v", err)
	}
	if _, err := writeShare.DeleteFile(ctx, ordinaryCreated.ID, store.FileDeleteOptions{
		AccessScope: &core.FileAccessScope{Type: core.FileAccessScopeTypeAgentShare},
	}); !errors.Is(err, core.ErrInvalidFileAccessScope) {
		t.Fatalf("invalid delete AccessScope error = %v", err)
	}
}
