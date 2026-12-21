package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestFileShareStoreLifecycleConfigMetadataExpiryScope(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `INSERT INTO users (id, username, full_name, avatar) VALUES
		('alice', 'alice_u', 'Alice', 'alice.png'),
		('bob', 'bob_u', 'Bob', 'bob.png'),
		('carol', 'carol_u', 'Carol', 'carol.png')`)
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertFileRow(t, fileFixture{
		ID: "file_pub", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		FileType: "application/pdf", Name: "report.pdf", Size: 2048, URL: "files/report.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "file_priv_bob", UserID: "bob", WorkspaceID: ptr("ws1"), Visibility: "private",
		FileType: "application/pdf", Name: "bob.pdf", Size: 100,
	})
	insertFileRow(t, fileFixture{
		ID: "file_ws2", UserID: "carol", WorkspaceID: ptr("ws2"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "file_personal", UserID: "alice", Visibility: "public",
		FileType: "text/plain", Name: "personal.txt", Size: 10,
	})
	insertFileRow(t, fileFixture{
		ID: "file_trashed", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		IsDeleted: boolPtr(true),
	})
	insertFileRow(t, fileFixture{
		ID: "file_agentshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share"}},
	})
	insertFileRow(t, fileFixture{
		ID: "file_conflict", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "file_cascade", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "file_no_ttl", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
	})
	execSQL(t, `INSERT INTO file_shares (id, file_id, user_id, visibility, workspace_id)
		VALUES ('conflict_share_token', 'file_conflict', 'carol', 'link', 'ws2')`)

	now := time.Date(2026, 5, 3, 11, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	options := func(userID string, workspaceID *string, ttl time.Duration) store.FileShareStoreOptions {
		return store.FileShareStoreOptions{
			UserID: userID, WorkspaceID: workspaceID, Clock: clock, ShareTTL: ttl,
		}
	}
	aliceWS := store.NewFileShareStore(testDB, options("alice", ptr("ws1"), time.Hour))
	bobWS := store.NewFileShareStore(testDB, options("bob", ptr("ws1"), time.Hour))
	carolWS2 := store.NewFileShareStore(testDB, options("carol", ptr("ws2"), time.Hour))
	alicePersonal := store.NewFileShareStore(testDB, options("alice", nil, time.Hour))
	bobPersonal := store.NewFileShareStore(testDB, options("bob", nil, time.Hour))
	aliceNoTTL := store.NewFileShareStore(testDB, options("alice", ptr("ws1"), 0))

	if _, err := store.NewFileShareStore(nil, options("alice", ptr("ws1"), time.Hour)).GetByFileID(ctx, "file_pub"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewFileShareStore(testDB, store.FileShareStoreOptions{}).CreateShare(ctx, "file_pub", "private", nil, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing user error = %v, want ErrInvalidInput", err)
	}

	created, err := aliceWS.CreateShare(ctx, "file_pub", "link", map[string]any{"allowDownload": true}, map[string]any{"note": "secret-meta"})
	if err != nil {
		t.Fatalf("CreateShare file_pub: %v", err)
	}
	if !created.Created || created.Share == nil || len(created.Share.ID) != 22 ||
		created.Share.FileID != "file_pub" || created.Share.UserID != "alice" ||
		created.Share.WorkspaceID == nil || *created.Share.WorkspaceID != "ws1" ||
		created.Share.Visibility != "link" || created.Share.PageViewCount != 0 ||
		created.Share.Config["allowDownload"] != true || created.Share.Metadata["note"] != "secret-meta" ||
		!created.Share.CreatedAt.Equal(now) || !created.Share.UpdatedAt.Equal(now) ||
		!created.Share.AccessedAt.Equal(now) || created.Share.ExpiresAt == nil ||
		!created.Share.ExpiresAt.Equal(now.Add(time.Hour)) || created.Share.Expired {
		t.Fatalf("created file share = %#v", created)
	}
	shareID := created.Share.ID
	for _, r := range shareID {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			t.Fatalf("share token contains invalid character %q: %q", r, shareID)
		}
	}

	duplicate, err := bobWS.CreateShare(ctx, "file_pub", "private", nil, nil)
	if err != nil || duplicate.Created || duplicate.Share == nil || duplicate.Share.ID != shareID ||
		duplicate.Share.Visibility != "link" || duplicate.Share.UserID != "alice" ||
		duplicate.Share.Config["allowDownload"] != true || duplicate.Share.Metadata["note"] != "secret-meta" {
		t.Fatalf("duplicate CreateShare = (%#v, %v)", duplicate, err)
	}
	for _, fileID := range []string{"missing", "file_ws2", "file_trashed", "file_agentshare"} {
		if _, err := aliceWS.CreateShare(ctx, fileID, "link", nil, nil); !errors.Is(err, store.ErrFileNotFound) {
			t.Fatalf("CreateShare(%s) error = %v, want ErrFileNotFound", fileID, err)
		}
	}
	if _, err := aliceWS.CreateShare(ctx, "file_priv_bob", "link", nil, nil); !errors.Is(err, store.ErrFileNotFound) {
		t.Fatalf("private file create error = %v, want ErrFileNotFound", err)
	}
	bobPrivate, err := bobWS.CreateShare(ctx, "file_priv_bob", "private", nil, nil)
	if err != nil || !bobPrivate.Created || bobPrivate.Share.UserID != "bob" || bobPrivate.Share.Visibility != "private" {
		t.Fatalf("bob private share = (%#v, %v)", bobPrivate, err)
	}
	if aliceSees, err := aliceWS.GetByFileID(ctx, "file_priv_bob"); err != nil || aliceSees == nil || aliceSees.UserID != "bob" {
		t.Fatalf("workspace get bob share = (%#v, %v)", aliceSees, err)
	}
	if _, err := aliceWS.CreateShare(ctx, "file_conflict", "link", nil, nil); !errors.Is(err, store.ErrFileShareConflict) {
		t.Fatalf("conflict error = %v, want ErrFileShareConflict", err)
	}
	if _, err := aliceWS.CreateShare(ctx, "file_pub", "public", nil, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v, want ErrInvalidInput", err)
	}

	// Personal scope isolation.
	personal, err := alicePersonal.CreateShare(ctx, "file_personal", "link", nil, nil)
	if err != nil || !personal.Created || personal.Share.WorkspaceID != nil || personal.Share.UserID != "alice" {
		t.Fatalf("personal create = (%#v, %v)", personal, err)
	}
	if dup, err := alicePersonal.CreateShare(ctx, "file_personal", "private", nil, nil); err != nil || dup.Created || dup.Share.ID != personal.Share.ID {
		t.Fatalf("personal duplicate = (%#v, %v)", dup, err)
	}
	if _, err := bobPersonal.CreateShare(ctx, "file_personal", "link", nil, nil); !errors.Is(err, store.ErrFileNotFound) {
		t.Fatalf("bob personal create alice file error = %v, want ErrFileNotFound", err)
	}
	if rec, err := bobPersonal.GetByFileID(ctx, "file_personal"); err != nil || rec != nil {
		t.Fatalf("bob personal get alice share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := aliceWS.GetByFileID(ctx, "file_personal"); err != nil || rec != nil {
		t.Fatalf("workspace get personal share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := alicePersonal.GetByFileID(ctx, "file_pub"); err != nil || rec != nil {
		t.Fatalf("personal get workspace share = (%#v, %v), want nil", rec, err)
	}

	// Update lifecycle and validation.
	updated, err := bobWS.UpdateShare(ctx, "file_pub", store.FileShareUpdate{
		Visibility: ptr("private"),
		Config:     store.SetOptional(map[string]any{"allowDownload": false}),
	})
	if err != nil || updated == nil || updated.Visibility != "private" ||
		updated.Config["allowDownload"] != false || updated.Metadata["note"] != "secret-meta" ||
		!updated.UpdatedAt.Equal(now) {
		t.Fatalf("update file share = (%#v, %v)", updated, err)
	}
	cleared, err := bobWS.UpdateShare(ctx, "file_pub", store.FileShareUpdate{
		Metadata: store.SetOptional[map[string]any](nil),
	})
	if err != nil || cleared == nil || cleared.Metadata != nil || cleared.Config["allowDownload"] != false {
		t.Fatalf("clear metadata = (%#v, %v)", cleared, err)
	}
	restored, err := bobWS.UpdateShare(ctx, "file_pub", store.FileShareUpdate{
		Visibility: ptr("link"),
		Metadata:   store.SetOptional(map[string]any{"note": "again"}),
	})
	if err != nil || restored == nil || restored.Visibility != "link" || restored.Metadata["note"] != "again" {
		t.Fatalf("restore file share = (%#v, %v)", restored, err)
	}
	if _, err := bobWS.UpdateShare(ctx, "file_pub", store.FileShareUpdate{
		Visibility: ptr("public"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update invalid visibility error = %v, want ErrInvalidInput", err)
	}
	if _, err := bobWS.UpdateShare(ctx, "file_pub", store.FileShareUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update empty patch error = %v, want ErrInvalidInput", err)
	}
	if rec, err := bobWS.UpdateShare(ctx, "missing", store.FileShareUpdate{Visibility: ptr("link")}); err != nil || rec != nil {
		t.Fatalf("update missing share = (%#v, %v), want nil", rec, err)
	}
	if rec, err := bobWS.UpdateShare(ctx, "file_personal", store.FileShareUpdate{Visibility: ptr("link")}); err != nil || rec != nil {
		t.Fatalf("update cross-scope share = (%#v, %v), want nil", rec, err)
	}

	// Public resolution: non-owner link increments views; owner does not.
	shared, err := bobWS.GetSharedFile(ctx, shareID, "bob")
	if err != nil {
		t.Fatalf("GetSharedFile bob: %v", err)
	}
	if shared.FileID != "file_pub" || shared.Name != "report.pdf" ||
		shared.FileType != "application/pdf" || shared.Size != 2048 ||
		shared.Visibility != "link" || shared.IsOwner || shared.PageViewCount != 1 ||
		shared.OwnerAvatar == nil || *shared.OwnerAvatar != "alice.png" ||
		shared.OwnerDisplayName == nil || *shared.OwnerDisplayName != "Alice" ||
		shared.ExpiresAt == nil || !shared.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("shared file = %#v", shared)
	}
	sharedAgain, err := carolWS2.GetSharedFile(ctx, shareID, "carol")
	if err != nil || sharedAgain.IsOwner || sharedAgain.PageViewCount != 2 {
		t.Fatalf("second shared view = (%#v, %v)", sharedAgain, err)
	}
	ownerView, err := aliceWS.GetSharedFile(ctx, shareID, "alice")
	if err != nil || !ownerView.IsOwner || ownerView.PageViewCount != 2 {
		t.Fatalf("owner shared view = (%#v, %v)", ownerView, err)
	}
	privateShareID := bobPrivate.Share.ID
	if _, err := aliceWS.GetSharedFile(ctx, privateShareID, "alice"); !errors.Is(err, store.ErrFileShareForbidden) {
		t.Fatalf("private share non-owner error = %v, want ErrFileShareForbidden", err)
	}
	if ownerPrivate, err := bobWS.GetSharedFile(ctx, privateShareID, "bob"); err != nil || !ownerPrivate.IsOwner ||
		ownerPrivate.PageViewCount != 0 {
		t.Fatalf("private share owner = (%#v, %v)", ownerPrivate, err)
	}
	if _, err := bobWS.GetSharedFile(ctx, "missing_share", "bob"); !errors.Is(err, store.ErrFileShareNotFound) {
		t.Fatalf("missing share error = %v, want ErrFileShareNotFound", err)
	}

	// Trash/agentShare hide the shared file; expiry fails after TTL.
	now = now.Add(10 * time.Minute)
	execSQL(t, `UPDATE files SET is_deleted = true WHERE id = 'file_trashed'`)
	trashedShare, err := aliceWS.CreateShare(ctx, "file_trashed", "link", nil, nil)
	if !errors.Is(err, store.ErrFileNotFound) || trashedShare != nil {
		t.Fatalf("trashed create = (%#v, %v), want ErrFileNotFound", trashedShare, err)
	}
	now = now.Add(2 * time.Hour)
	if _, err := bobWS.GetSharedFile(ctx, shareID, "bob"); !errors.Is(err, store.ErrShareExpired) {
		t.Fatalf("expired public view error = %v, want ErrShareExpired", err)
	}
	if _, err := aliceWS.GetSharedFile(ctx, shareID, "alice"); !errors.Is(err, store.ErrShareExpired) {
		t.Fatalf("expired owner view error = %v, want ErrShareExpired", err)
	}
	expiredRecord, err := aliceWS.GetByFileID(ctx, "file_pub")
	if err != nil || expiredRecord == nil || !expiredRecord.Expired || expiredRecord.ExpiresAt == nil {
		t.Fatalf("expired file share record = (%#v, %v)", expiredRecord, err)
	}
	noTTLShare, err := aliceNoTTL.CreateShare(ctx, "file_no_ttl", "link", nil, nil)
	if err != nil || !noTTLShare.Created || noTTLShare.Share.ExpiresAt != nil || noTTLShare.Share.Expired ||
		noTTLShare.Share.ID == shareID {
		t.Fatalf("no-ttl create = (%#v, %v)", noTTLShare, err)
	}
	noTTLAccess, err := aliceNoTTL.GetSharedFile(ctx, noTTLShare.Share.ID, "bob")
	if err != nil || noTTLAccess.ExpiresAt != nil || noTTLAccess.PageViewCount != 1 {
		t.Fatalf("no-ttl access = (%#v, %v)", noTTLAccess, err)
	}

	// agentShare metadata hides the file from public share resolution.
	execSQL(t, `UPDATE files SET metadata = '{"agentShare":{"shareId":"share"}}'::jsonb WHERE id = 'file_no_ttl'`)
	if _, err := aliceNoTTL.GetSharedFile(ctx, noTTLShare.Share.ID, "bob"); !errors.Is(err, store.ErrFileShareNotFound) {
		t.Fatalf("agentShare public access error = %v, want ErrFileShareNotFound", err)
	}

	// Delete/revoke in workspace affects every member; personal deletion isolated.
	if deleted, err := bobWS.DeleteShare(ctx, "file_priv_bob"); err != nil || deleted != 1 {
		t.Fatalf("delete file_priv_bob = (%d, %v)", deleted, err)
	}
	if rec, err := bobWS.GetByFileID(ctx, "file_priv_bob"); err != nil || rec != nil {
		t.Fatalf("get after delete = (%#v, %v)", rec, err)
	}
	if deleted, err := carolWS2.DeleteShare(ctx, "file_pub"); err != nil || deleted != 0 {
		t.Fatalf("cross-workspace delete = (%d, %v)", deleted, err)
	}
	if deleted, err := bobWS.DeleteShare(ctx, "file_pub"); err != nil || deleted != 1 {
		t.Fatalf("delete file_pub = (%d, %v)", deleted, err)
	}
	if deleted, err := bobWS.DeleteShare(ctx, "file_pub"); err != nil || deleted != 0 {
		t.Fatalf("delete file_pub again = (%d, %v)", deleted, err)
	}
	if _, err := bobWS.GetSharedFile(ctx, shareID, "bob"); !errors.Is(err, store.ErrFileShareNotFound) {
		t.Fatalf("deleted share public access error = %v, want ErrFileShareNotFound", err)
	}
	if deleted, err := alicePersonal.DeleteShare(ctx, "file_personal"); err != nil || deleted != 1 {
		t.Fatalf("personal delete = (%d, %v)", deleted, err)
	}
	if rec, err := alicePersonal.GetByFileID(ctx, "file_personal"); err != nil || rec != nil {
		t.Fatalf("personal after delete = (%#v, %v)", rec, err)
	}

	if _, err := aliceWS.CreateShare(ctx, "file_cascade", "link", nil, nil); err != nil {
		t.Fatalf("create cascade share: %v", err)
	}
	execSQL(t, `DELETE FROM files WHERE id = 'file_cascade'`)
	if count := socialCount(t, `SELECT count(*) FROM file_shares WHERE file_id = 'file_cascade'`); count != 0 {
		t.Fatalf("shares after file delete = %d, want 0", count)
	}
}
