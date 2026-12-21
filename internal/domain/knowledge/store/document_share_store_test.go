package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentShareStoreLifecycleVisibilityExpiryScope(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `INSERT INTO users (id, username, full_name, avatar) VALUES
		('alice', 'alice_u', 'Alice', 'alice.png'),
		('bob', 'bob_u', 'Bob', 'bob.png'),
		('carol', 'carol_u', 'Carol', 'carol.png')`)
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	docUpdatedAt := time.Date(2026, 4, 1, 8, 30, 0, 123456000, time.UTC)
	insertDocument(t, documentFixture{
		ID: "doc_pub", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		FileType: "custom/document", Title: "Shared Title", Description: "Shared description",
		Content: ptr("Shared body"), Metadata: map[string]any{"k": "v"},
		EditorData: map[string]any{"root": map[string]any{"type": "root", "children": []any{}}},
		Pages:      []any{map[string]any{"page": 1}}, UpdatedAt: &docUpdatedAt,
	})
	insertDocument(t, documentFixture{
		ID: "doc_priv_bob", UserID: "bob", WorkspaceID: ptr("ws1"), Visibility: "private",
		Title: "Bob private",
	})
	insertDocument(t, documentFixture{
		ID: "doc_owner_noshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Title: "No share",
	})
	insertDocument(t, documentFixture{
		ID: "doc_ws2", UserID: "carol", WorkspaceID: ptr("ws2"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "doc_personal", UserID: "alice", Visibility: "private", Title: "Personal",
		Content: ptr("personal body"),
	})
	insertDocument(t, documentFixture{
		ID: "doc_trashed", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "doc_agentshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share"}},
	})
	insertDocument(t, documentFixture{
		ID: "doc_conflict", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "doc_cascade", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
	})
	execSQL(t, `INSERT INTO document_shares (document_id, user_id, visibility, permission, workspace_id)
		VALUES ('doc_conflict', 'carol', 'link', 'read', 'ws2')`)

	now := time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	options := func(userID string, workspaceID *string, ttl time.Duration) store.DocumentShareStoreOptions {
		return store.DocumentShareStoreOptions{
			UserID: userID, WorkspaceID: workspaceID, Clock: clock, ShareTTL: ttl,
		}
	}
	aliceWS := store.NewDocumentShareStore(testDB, options("alice", ptr("ws1"), time.Hour))
	bobWS := store.NewDocumentShareStore(testDB, options("bob", ptr("ws1"), time.Hour))
	carolWS2 := store.NewDocumentShareStore(testDB, options("carol", ptr("ws2"), time.Hour))
	alicePersonal := store.NewDocumentShareStore(testDB, options("alice", nil, time.Hour))
	bobPersonal := store.NewDocumentShareStore(testDB, options("bob", nil, time.Hour))
	aliceNoTTL := store.NewDocumentShareStore(testDB, options("alice", ptr("ws1"), 0))

	if _, err := store.NewDocumentShareStore(nil, options("alice", ptr("ws1"), time.Hour)).GetByDocumentID(ctx, "doc_pub"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentShareStore(testDB, store.DocumentShareStoreOptions{}).CreateShare(ctx, "doc_pub", "private", "read"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing user error = %v, want ErrInvalidInput", err)
	}

	created, err := aliceWS.CreateShare(ctx, "doc_pub", "link", "comment")
	if err != nil {
		t.Fatalf("CreateShare doc_pub: %v", err)
	}
	if !created.Created || created.Share == nil || created.Share.ID == "" ||
		created.Share.DocumentID != "doc_pub" || created.Share.UserID != "alice" ||
		created.Share.Visibility != "link" || created.Share.Permission != "comment" ||
		created.Share.PageViewCount != 0 || created.Share.WorkspaceID == nil ||
		*created.Share.WorkspaceID != "ws1" || !created.Share.CreatedAt.Equal(now) ||
		!created.Share.UpdatedAt.Equal(now) || !created.Share.AccessedAt.Equal(now) ||
		created.Share.ExpiresAt == nil || !created.Share.ExpiresAt.Equal(now.Add(time.Hour)) ||
		created.Share.Expired {
		t.Fatalf("created share = %#v", created)
	}
	shareID := created.Share.ID

	duplicate, err := bobWS.CreateShare(ctx, "doc_pub", "private", "read")
	if err != nil || duplicate.Created || duplicate.Share == nil || duplicate.Share.ID != shareID ||
		duplicate.Share.Visibility != "link" || duplicate.Share.Permission != "comment" ||
		duplicate.Share.UserID != "alice" {
		t.Fatalf("duplicate CreateShare = (%#v, %v)", duplicate, err)
	}
	if _, err := aliceWS.CreateShare(ctx, "doc_priv_bob", "link", "read"); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("private doc create error = %v, want ErrDocumentNotFound", err)
	}
	bobPrivateShare, err := bobWS.CreateShare(ctx, "doc_priv_bob", "link", "read")
	if err != nil || !bobPrivateShare.Created || bobPrivateShare.Share.Visibility != "link" {
		t.Fatalf("bob private create = (%#v, %v)", bobPrivateShare, err)
	}
	// Workspace ownership reaches every member's share row in the workspace.
	aliceSeesBobShare, err := aliceWS.GetByDocumentID(ctx, "doc_priv_bob")
	if err != nil || aliceSeesBobShare == nil || aliceSeesBobShare.UserID != "bob" {
		t.Fatalf("alice get bob private share = (%#v, %v)", aliceSeesBobShare, err)
	}
	for _, docID := range []string{"missing", "doc_ws2", "doc_trashed", "doc_agentshare", "doc_personal"} {
		if _, err := aliceWS.CreateShare(ctx, docID, "link", "read"); !errors.Is(err, store.ErrDocumentNotFound) {
			t.Fatalf("CreateShare(%s) error = %v, want ErrDocumentNotFound", docID, err)
		}
	}
	if _, err := aliceWS.CreateShare(ctx, "doc_conflict", "link", "read"); !errors.Is(err, store.ErrDocumentShareConflict) {
		t.Fatalf("conflict error = %v, want ErrDocumentShareConflict", err)
	}
	if _, err := aliceWS.CreateShare(ctx, "doc_pub", "public", "read"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v, want ErrInvalidInput", err)
	}
	if _, err := aliceWS.CreateShare(ctx, "doc_pub", "link", "owner"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid permission error = %v, want ErrInvalidInput", err)
	}

	// Personal scope isolation.
	personalShare, err := alicePersonal.CreateShare(ctx, "doc_personal", "link", "edit")
	if err != nil || !personalShare.Created || personalShare.Share.WorkspaceID != nil ||
		personalShare.Share.Visibility != "link" || personalShare.Share.Permission != "edit" {
		t.Fatalf("personal create = (%#v, %v)", personalShare, err)
	}
	personalDup, err := alicePersonal.CreateShare(ctx, "doc_personal", "private", "read")
	if err != nil || personalDup.Created || personalDup.Share.ID != personalShare.Share.ID ||
		personalDup.Share.Visibility != "link" || personalDup.Share.Permission != "edit" {
		t.Fatalf("personal duplicate = (%#v, %v)", personalDup, err)
	}
	if _, err := bobPersonal.CreateShare(ctx, "doc_personal", "link", "read"); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("bob personal create alice doc error = %v, want ErrDocumentNotFound", err)
	}
	if rec, err := bobPersonal.GetByDocumentID(ctx, "doc_personal"); err != nil || rec != nil {
		t.Fatalf("bob personal get alice share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := aliceWS.GetByDocumentID(ctx, "doc_personal"); err != nil || rec != nil {
		t.Fatalf("workspace get personal share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := alicePersonal.GetByDocumentID(ctx, "doc_pub"); err != nil || rec != nil {
		t.Fatalf("personal get workspace share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := alicePersonal.GetByDocumentID(ctx, "doc_personal"); err != nil || rec == nil || rec.WorkspaceID != nil {
		t.Fatalf("personal get own share = (%#v, %v)", rec, err)
	}

	// Update lifecycle and validation.
	updated, err := bobWS.UpdateShare(ctx, "doc_priv_bob", store.DocumentShareUpdate{
		Visibility: ptr("private"), Permission: ptr("read"),
	})
	if err != nil || updated == nil || updated.Visibility != "private" || updated.Permission != "read" ||
		!updated.UpdatedAt.Equal(now) {
		t.Fatalf("update share = (%#v, %v)", updated, err)
	}
	updatedPublic, err := aliceWS.UpdateShare(ctx, "doc_pub", store.DocumentShareUpdate{
		Permission: ptr("edit"),
	})
	if err != nil || updatedPublic.Permission != "edit" || updatedPublic.Visibility != "link" {
		t.Fatalf("update doc_pub permission = (%#v, %v)", updatedPublic, err)
	}
	if _, err := aliceWS.UpdateShare(ctx, "doc_pub", store.DocumentShareUpdate{
		Visibility: ptr("public"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update invalid visibility error = %v, want ErrInvalidInput", err)
	}
	if _, err := aliceWS.UpdateShare(ctx, "doc_pub", store.DocumentShareUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update empty patch error = %v, want ErrInvalidInput", err)
	}
	if rec, err := aliceWS.UpdateShare(ctx, "missing", store.DocumentShareUpdate{Visibility: ptr("link")}); err != nil || rec != nil {
		t.Fatalf("update missing share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := aliceWS.UpdateShare(ctx, "doc_personal", store.DocumentShareUpdate{Visibility: ptr("link")}); err != nil || rec != nil {
		t.Fatalf("update cross-scope share = (%#v, %v), want nil", rec, err)
	}

	// Public resolution: non-owner link increments views, owner does not.
	shared, err := bobWS.GetSharedDocument(ctx, "doc_pub", "bob")
	if err != nil {
		t.Fatalf("GetSharedDocument bob: %v", err)
	}
	if shared.DocumentID != "doc_pub" || shared.DocumentUserID != "alice" ||
		shared.IsOwner || shared.Visibility != "link" || shared.Permission != "edit" ||
		shared.PageViewCount != 1 || shared.Title == nil || *shared.Title != "Shared Title" ||
		shared.Description == nil || *shared.Description != "Shared description" ||
		shared.Content == nil || *shared.Content != "Shared body" ||
		shared.FileType != "custom/document" || shared.OwnerAvatar == nil ||
		*shared.OwnerAvatar != "alice.png" || shared.OwnerDisplayName == nil ||
		*shared.OwnerDisplayName != "Alice" || shared.EditorData == nil ||
		len(shared.Pages.([]any)) != 1 || shared.Metadata["k"] != "v" ||
		!shared.UpdatedAt.Equal(docUpdatedAt) || shared.ExpiresAt == nil ||
		!shared.ExpiresAt.Equal(now.Add(time.Hour)) || shared.Expired {
		t.Fatalf("shared document = %#v", shared)
	}
	sharedAgain, err := carolWS2.GetSharedDocument(ctx, "doc_pub", "carol")
	if err != nil || sharedAgain.PageViewCount != 2 || sharedAgain.IsOwner {
		t.Fatalf("second shared view = (%#v, %v)", sharedAgain, err)
	}
	ownerView, err := aliceWS.GetSharedDocument(ctx, "doc_pub", "alice")
	if err != nil || !ownerView.IsOwner || ownerView.PageViewCount != 2 {
		t.Fatalf("owner shared view = (%#v, %v)", ownerView, err)
	}
	noShareOwner, err := aliceWS.GetSharedDocument(ctx, "doc_owner_noshare", "alice")
	if err != nil || !noShareOwner.IsOwner || noShareOwner.Visibility != "private" ||
		noShareOwner.Permission != "read" || noShareOwner.PageViewCount != 0 ||
		noShareOwner.ExpiresAt != nil {
		t.Fatalf("owner without share = (%#v, %v)", noShareOwner, err)
	}
	if _, err := bobWS.GetSharedDocument(ctx, "doc_owner_noshare", "bob"); !errors.Is(err, store.ErrDocumentShareForbidden) {
		t.Fatalf("no share non-owner error = %v, want ErrDocumentShareForbidden", err)
	}
	if _, err := bobWS.GetSharedDocument(ctx, "doc_priv_bob", "bob"); err != nil {
		// bob is the document owner and can still view a private share.
		t.Fatalf("owner private shared document: %v", err)
	}
	if _, err := aliceWS.GetSharedDocument(ctx, "doc_priv_bob", "alice"); !errors.Is(err, store.ErrDocumentShareForbidden) {
		t.Fatalf("private share non-owner error = %v, want ErrDocumentShareForbidden", err)
	}
	for _, docID := range []string{"missing", "doc_trashed", "doc_agentshare"} {
		if _, err := bobWS.GetSharedDocument(ctx, docID, "bob"); !errors.Is(err, store.ErrDocumentNotFound) {
			t.Fatalf("GetSharedDocument(%s) error = %v, want ErrDocumentNotFound", docID, err)
		}
	}

	// Visibility switch to private hides public link access; owner remains.
	now = now.Add(10 * time.Minute)
	if _, err := aliceWS.UpdateShare(ctx, "doc_pub", store.DocumentShareUpdate{Visibility: ptr("private")}); err != nil {
		t.Fatalf("switch doc_pub private: %v", err)
	}
	if _, err := bobWS.GetSharedDocument(ctx, "doc_pub", "bob"); !errors.Is(err, store.ErrDocumentShareForbidden) {
		t.Fatalf("private link non-owner error = %v, want ErrDocumentShareForbidden", err)
	}
	if ownerPrivate, err := aliceWS.GetSharedDocument(ctx, "doc_pub", "alice"); err != nil || !ownerPrivate.IsOwner {
		t.Fatalf("owner private view = (%#v, %v)", ownerPrivate, err)
	}
	if _, err := aliceWS.UpdateShare(ctx, "doc_pub", store.DocumentShareUpdate{Visibility: ptr("link")}); err != nil {
		t.Fatalf("switch doc_pub link: %v", err)
	}

	// Expiry after TTL: public resolution fails, owner settings report expired.
	now = now.Add(2 * time.Hour)
	if _, err := bobWS.GetSharedDocument(ctx, "doc_pub", "bob"); !errors.Is(err, store.ErrShareExpired) {
		t.Fatalf("expired public view error = %v, want ErrShareExpired", err)
	}
	if _, err := aliceWS.GetSharedDocument(ctx, "doc_pub", "alice"); !errors.Is(err, store.ErrShareExpired) {
		t.Fatalf("expired owner view error = %v, want ErrShareExpired", err)
	}
	expiredRecord, err := aliceWS.GetByDocumentID(ctx, "doc_pub")
	if err != nil || expiredRecord == nil || !expiredRecord.Expired || expiredRecord.ExpiresAt == nil {
		t.Fatalf("expired record = (%#v, %v)", expiredRecord, err)
	}
	noTTLShare, err := aliceNoTTL.CreateShare(ctx, "doc_owner_noshare", "link", "read")
	if err != nil || !noTTLShare.Created || noTTLShare.Share.ExpiresAt != nil || noTTLShare.Share.Expired {
		t.Fatalf("no-ttl create = (%#v, %v)", noTTLShare, err)
	}
	noTTLAccess, err := aliceNoTTL.GetSharedDocument(ctx, "doc_owner_noshare", "bob")
	if err != nil || noTTLAccess.ExpiresAt != nil || noTTLAccess.PageViewCount != 1 {
		t.Fatalf("no-ttl access = (%#v, %v)", noTTLAccess, err)
	}

	// Delete/revoke in workspace affects every member; personal deletion isolated.
	if deleted, err := bobWS.DeleteShare(ctx, "doc_priv_bob"); err != nil || deleted != 1 {
		t.Fatalf("delete doc_priv_bob = (%d, %v)", deleted, err)
	}
	if rec, err := bobWS.GetByDocumentID(ctx, "doc_priv_bob"); err != nil || rec != nil {
		t.Fatalf("get after delete = (%#v, %v)", rec, err)
	}
	if deleted, err := bobWS.DeleteShare(ctx, "doc_pub"); err != nil || deleted != 1 {
		t.Fatalf("delete doc_pub = (%d, %v)", deleted, err)
	}
	if deleted, err := bobWS.DeleteShare(ctx, "doc_pub"); err != nil || deleted != 0 {
		t.Fatalf("delete doc_pub again = (%d, %v)", deleted, err)
	}
	if _, err := bobWS.GetSharedDocument(ctx, "doc_pub", "bob"); !errors.Is(err, store.ErrDocumentShareForbidden) {
		t.Fatalf("deleted share public access error = %v, want ErrDocumentShareForbidden", err)
	}
	if ownerAfterDelete, err := aliceWS.GetSharedDocument(ctx, "doc_pub", "alice"); err != nil || !ownerAfterDelete.IsOwner {
		t.Fatalf("owner after delete = (%#v, %v)", ownerAfterDelete, err)
	}
	recreated, err := aliceWS.CreateShare(ctx, "doc_pub", "link", "read")
	if err != nil || !recreated.Created || recreated.Share.ID == shareID {
		t.Fatalf("recreate share = (%#v, %v)", recreated, err)
	}
	if deleted, err := bobWS.DeleteShare(ctx, "doc_personal"); err != nil || deleted != 0 {
		t.Fatalf("cross-scope personal delete = (%d, %v)", deleted, err)
	}
	if deleted, err := alicePersonal.DeleteShare(ctx, "doc_personal"); err != nil || deleted != 1 {
		t.Fatalf("personal delete = (%d, %v)", deleted, err)
	}
	if rec, err := alicePersonal.GetByDocumentID(ctx, "doc_personal"); err != nil || rec != nil {
		t.Fatalf("personal after delete = (%#v, %v)", rec, err)
	}

	if _, err := aliceWS.CreateShare(ctx, "doc_cascade", "link", "read"); err != nil {
		t.Fatalf("create cascade share: %v", err)
	}
	execSQL(t, `DELETE FROM documents WHERE id = 'doc_cascade'`)
	if count := socialCount(t, `SELECT count(*) FROM document_shares WHERE document_id = 'doc_cascade'`); count != 0 {
		t.Fatalf("shares after document delete = %d, want 0", count)
	}
}
