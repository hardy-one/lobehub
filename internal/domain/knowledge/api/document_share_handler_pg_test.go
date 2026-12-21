package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func TestDocumentShareServicePG(t *testing.T) {
	resetSocialDB(t)
	for _, user := range [][4]string{
		{"alice", "alice_u", "Alice", "alice.png"},
		{"bob", "bob_u", "Bob", "bob.png"},
		{"carol", "carol_u", "Carol", "carol.png"},
	} {
		socialInsertUser(t, user[0], user[1], user[2], user[3])
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	socialInsertMember(t, "ws1", "alice", "owner")
	socialInsertMember(t, "ws1", "bob", "member")
	socialInsertMember(t, "ws2", "carol", "owner")

	docUpdatedAt := time.Date(2026, 6, 3, 8, 30, 0, 123456000, time.UTC)
	body := "Shared body"
	desc := "Shared description"
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_pub", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Shared Title", Description: desc, Content: &body,
		Metadata:   map[string]any{"k": "v"},
		EditorData: map[string]any{"root": map[string]any{"type": "root", "children": []any{}}},
		Pages:      []any{map[string]any{"page": 1}}, UpdatedAt: &docUpdatedAt,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_priv_bob", UserID: "bob", WorkspaceID: "ws1", Visibility: "private",
		FileType: "custom/document", Title: "Bob private",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws2", UserID: "carol", WorkspaceID: "ws2", Visibility: "public",
		FileType: "custom/document", Title: "WS2",
	})
	personalBody := "personal body"
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_personal", UserID: "alice", Visibility: "private",
		FileType: "custom/document", Title: "Personal", Content: &personalBody,
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_trashed", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Trashed", IsDeleted: &trashed,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_agentshare", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Agent share",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
		}},
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_owner_noshare", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Owner no share",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_cascade", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Cascade",
	})

	now := time.Date(2026, 6, 4, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	opts := []api.SocialOption{api.WithSocialClock(clock), api.WithSocialShareTTL(time.Hour)}
	aliceWS := startSocialServer(t, testDB, browserActor(t, "alice", "ws1"), opts...)
	bobWS := startSocialServer(t, testDB, browserActor(t, "bob", "ws1"), opts...)
	carolWS2 := startSocialServer(t, testDB, browserActor(t, "carol", "ws2"), opts...)
	alicePersonal := startSocialServer(t, testDB, browserActor(t, "alice", ""), opts...)
	bobPersonal := startSocialServer(t, testDB, browserActor(t, "bob", ""), opts...)
	publicServer := startSocialServer(t, testDB, nil, opts...)
	anonymous := startSocialServer(t, testDB, anonymousActor(t), opts...)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	link := knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_LINK
	priv := knowledgev1.DocumentShareVisibility_DOCUMENT_SHARE_VISIBILITY_PRIVATE
	comment := knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_COMMENT
	edit := knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_EDIT
	read := knowledgev1.DocumentSharePermission_DOCUMENT_SHARE_PERMISSION_READ

	created, err := aliceWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &link, Permission: &comment,
	}))
	if err != nil {
		t.Fatalf("CreateDocumentShare: %v", err)
	}
	share := created.Msg.GetShare()
	if !created.Msg.GetCreated() || share == nil || share.GetId() == "" ||
		share.GetDocumentId() != "doc_pub" || share.GetUserId() != "alice" ||
		share.GetVisibility() != link || share.GetPermission() != comment ||
		share.GetPageViewCount() != 0 || share.GetWorkspaceId() != "ws1" ||
		!share.GetCreatedAt().AsTime().Equal(now) || !share.GetUpdatedAt().AsTime().Equal(now) ||
		!share.GetAccessedAt().AsTime().Equal(now) || share.ExpiresAt == nil ||
		!share.GetExpiresAt().AsTime().Equal(now.Add(time.Hour)) || share.GetExpired() {
		t.Fatalf("created share = %+v", share)
	}
	shareID := share.GetId()

	dup, err := bobWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &priv, Permission: &read,
	}))
	if err != nil || dup.Msg.GetCreated() || dup.Msg.GetShare().GetId() != shareID ||
		dup.Msg.GetShare().GetVisibility() != link || dup.Msg.GetShare().GetPermission() != comment ||
		dup.Msg.GetShare().GetUserId() != "alice" {
		t.Fatalf("duplicate CreateDocumentShare = (%+v, %v)", dup.Msg, err)
	}
	gotShare, err := bobWS.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "doc_pub"}))
	if err != nil || gotShare.Msg.GetShare().GetId() != shareID {
		t.Fatalf("GetDocumentShare = (%+v, %v)", gotShare.Msg, err)
	}
	_, err = alicePersonal.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document share not found")
	_, err = aliceWS.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "missing"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document share not found")

	_, err = aliceWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{DocumentId: "doc_priv_bob", Visibility: &link}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	if resp, err := bobWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{DocumentId: "doc_priv_bob", Visibility: &link})); err != nil || !resp.Msg.GetCreated() {
		t.Fatalf("bob private share create = (%+v, %v)", resp.Msg, err)
	}
	_, err = aliceWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{DocumentId: "doc_ws2", Visibility: &link}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	_, err = bobPersonal.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{DocumentId: "doc_personal", Visibility: &link}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document not found")

	personalShare, err := alicePersonal.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{
		DocumentId: "doc_personal", Visibility: &link, Permission: &edit,
	}))
	if err != nil || !personalShare.Msg.GetCreated() ||
		personalShare.Msg.GetShare().GetWorkspaceId() != "" ||
		personalShare.Msg.GetShare().GetVisibility() != link ||
		personalShare.Msg.GetShare().GetPermission() != edit {
		t.Fatalf("personal create = (%+v, %v)", personalShare.Msg, err)
	}
	_, err = bobPersonal.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "doc_personal"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document share not found")
	_, err = aliceWS.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "doc_personal"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document share not found")

	updated, err := bobWS.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &priv, Permission: &read,
	}))
	if err != nil || updated.Msg.GetShare().GetVisibility() != priv ||
		updated.Msg.GetShare().GetPermission() != read {
		t.Fatalf("update document share = (%+v, %v)", updated.Msg, err)
	}
	_, err = bobWS.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
		DocumentId: "missing", Visibility: &link,
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document share not found")

	// Public resolution: non-owner link view increments, owner does not.
	if _, err := bobWS.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &link, Permission: &comment,
	})); err != nil {
		t.Fatalf("restore doc_pub link: %v", err)
	}
	shared, err := publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	if err != nil {
		t.Fatalf("public GetSharedDocument: %v", err)
	}
	sharedDoc := shared.Msg.GetDocument()
	if sharedDoc.GetDocumentId() != "doc_pub" || sharedDoc.GetIsOwner() ||
		sharedDoc.GetTitle() != "Shared Title" || sharedDoc.GetDescription() != "Shared description" ||
		sharedDoc.GetContent() != "Shared body" || sharedDoc.GetEditorData() == nil ||
		sharedDoc.GetEditorData().GetStructValue() == nil ||
		sharedDoc.GetMetadata().GetFields()["k"].GetStringValue() != "v" ||
		sharedDoc.GetPages().GetListValue() == nil || len(sharedDoc.GetPages().GetListValue().GetValues()) != 1 ||
		sharedDoc.GetFileType() != "custom/document" ||
		sharedDoc.GetVisibility() != link || sharedDoc.GetPermission() != comment ||
		sharedDoc.GetPageViewCount() != 1 || sharedDoc.OwnerMeta == nil ||
		sharedDoc.GetOwnerMeta().GetAvatar() != "alice.png" ||
		sharedDoc.GetOwnerMeta().GetDisplayName() != "Alice" ||
		!sharedDoc.GetUpdatedAt().AsTime().Equal(docUpdatedAt) || sharedDoc.ExpiresAt == nil ||
		!sharedDoc.GetExpiresAt().AsTime().Equal(now.Add(time.Hour)) {
		t.Fatalf("shared document = %+v", sharedDoc)
	}
	anonymousShared, err := anonymous.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	if err != nil || anonymousShared.Msg.GetDocument().GetPageViewCount() != 2 || anonymousShared.Msg.GetDocument().GetIsOwner() {
		t.Fatalf("anonymous shared doc = (%+v, %v)", anonymousShared.Msg, err)
	}
	ownerView, err := aliceWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	if err != nil || !ownerView.Msg.GetDocument().GetIsOwner() || ownerView.Msg.GetDocument().GetPageViewCount() != 2 {
		t.Fatalf("owner shared doc = (%+v, %v)", ownerView.Msg, err)
	}
	personalView, err := publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_personal"}))
	if err != nil || personalView.Msg.GetDocument().GetContent() != "personal body" ||
		personalView.Msg.GetDocument().GetIsOwner() || personalView.Msg.GetDocument().GetVisibility() != link ||
		personalView.Msg.GetDocument().GetPermission() != edit || personalView.Msg.GetDocument().GetPageViewCount() != 1 {
		t.Fatalf("personal shared doc = (%+v, %v)", personalView.Msg, err)
	}
	personalOwner, err := alicePersonal.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_personal"}))
	if err != nil || !personalOwner.Msg.GetDocument().GetIsOwner() || personalOwner.Msg.GetDocument().GetPageViewCount() != 1 {
		t.Fatalf("personal owner shared doc = (%+v, %v)", personalOwner.Msg, err)
	}
	noShareOwner, err := aliceWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_owner_noshare"}))
	if err != nil || !noShareOwner.Msg.GetDocument().GetIsOwner() ||
		noShareOwner.Msg.GetDocument().GetVisibility() != priv ||
		noShareOwner.Msg.GetDocument().GetPermission() != read ||
		noShareOwner.Msg.GetDocument().GetPageViewCount() != 0 ||
		noShareOwner.Msg.GetDocument().ExpiresAt != nil {
		t.Fatalf("owner without share = (%+v, %v)", noShareOwner.Msg, err)
	}
	_, err = publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_owner_noshare"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "document share is private")
	_, err = bobWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_owner_noshare"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "document share is private")
	for _, docID := range []string{"missing", "doc_trashed", "doc_agentshare"} {
		_, err = publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: docID}))
		requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	}

	// Private visibility hides link access for non-owners, owner remains.
	if _, err := bobWS.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &priv,
	})); err != nil {
		t.Fatalf("set doc_pub private: %v", err)
	}
	_, err = bobWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "document share is private")
	_, err = publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "document share is private")
	if resp, err := aliceWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"})); err != nil || !resp.Msg.GetDocument().GetIsOwner() {
		t.Fatalf("owner private shared doc = (%+v, %v)", resp.Msg, err)
	}
	if _, err := bobWS.docShares.UpdateDocumentShare(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &link,
	})); err != nil {
		t.Fatalf("set doc_pub link: %v", err)
	}

	// TTL expiry blocks public resolution; owner settings report expired.
	now = now.Add(2 * time.Hour)
	_, err = publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodeFailedPrecondition, "share has expired")
	_, err = bobWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodeFailedPrecondition, "share has expired")
	_, err = aliceWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodeFailedPrecondition, "share has expired")
	expiredShare, err := aliceWS.docShares.GetDocumentShare(ctx, connect.NewRequest(&knowledgev1.GetDocumentShareRequest{DocumentId: "doc_pub"}))
	if err != nil || !expiredShare.Msg.GetShare().GetExpired() ||
		expiredShare.Msg.GetShare().ExpiresAt == nil ||
		!expiredShare.Msg.GetShare().GetExpiresAt().AsTime().Equal(now.Add(-time.Hour)) {
		t.Fatalf("expired share settings = (%+v, %v)", expiredShare.Msg, err)
	}

	// Revoke then recreate after expiry succeeds at the new clock.
	deleted, err := bobWS.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_pub"}))
	if err != nil || deleted.Msg.GetDeleted() != 1 {
		t.Fatalf("delete expired share = (%+v, %v)", deleted.Msg, err)
	}
	recreated, err := aliceWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{
		DocumentId: "doc_pub", Visibility: &link, Permission: &read,
	}))
	if err != nil || !recreated.Msg.GetCreated() || recreated.Msg.GetShare().GetId() == shareID ||
		recreated.Msg.GetShare().GetExpired() || recreated.Msg.GetShare().GetVisibility() != link {
		t.Fatalf("recreate share = (%+v, %v)", recreated.Msg, err)
	}
	recreatedView, err := publicServer.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	if err != nil || recreatedView.Msg.GetDocument().GetPageViewCount() != 1 || recreatedView.Msg.GetDocument().GetIsOwner() {
		t.Fatalf("recreated shared view = (%+v, %v)", recreatedView.Msg, err)
	}
	_, err = aliceWS.docShares.GetSharedDocument(ctx, connect.NewRequest(&knowledgev1.GetSharedDocumentRequest{DocumentId: "doc_pub"}))
	if err != nil {
		t.Fatalf("owner recreated shared view: %v", err)
	}

	// Delete scopes and cascades.
	if resp, err := bobPersonal.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_personal"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("cross-scope delete personal = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := aliceWS.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_personal"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("workspace delete personal = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := alicePersonal.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_personal"})); err != nil || resp.Msg.GetDeleted() != 1 {
		t.Fatalf("personal delete = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := bobWS.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_priv_bob"})); err != nil || resp.Msg.GetDeleted() != 1 {
		t.Fatalf("workspace delete doc_priv_bob = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := bobWS.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_priv_bob"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("second delete doc_priv_bob = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := carolWS2.docShares.DeleteDocumentShare(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentShareRequest{DocumentId: "doc_pub"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("cross-workspace delete doc_pub = (%+v, %v)", resp.Msg, err)
	}
	if _, err := aliceWS.docShares.CreateDocumentShare(ctx, connect.NewRequest(&knowledgev1.CreateDocumentShareRequest{DocumentId: "doc_cascade"})); err != nil {
		t.Fatalf("create cascade share: %v", err)
	}
	execSQL(t, `DELETE FROM documents WHERE id = 'doc_cascade'`)
	if count := socialScalar(t, `SELECT count(*) FROM document_shares WHERE document_id = 'doc_cascade'`); count != 0 {
		t.Fatalf("shares after document delete = %d, want 0", count)
	}
}

func socialScalar(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	var value int64
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("scalar query failed: %v\nquery: %s", err, query)
	}
	return value
}
