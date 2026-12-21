package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func TestFileShareServicePG(t *testing.T) {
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

	socialInsertFile(t, "file_pub", "alice", "ws1", "public", "application/pdf", "report.pdf", 2048, nil, false)
	socialInsertFile(t, "file_priv_bob", "bob", "ws1", "private", "application/pdf", "bob.pdf", 100, nil, false)
	socialInsertFile(t, "file_ws2", "carol", "ws2", "public", "application/pdf", "ws2.pdf", 50, nil, false)
	socialInsertFile(t, "file_personal", "alice", "", "public", "text/plain", "personal.txt", 10, nil, false)
	socialInsertFile(t, "file_trashed", "alice", "ws1", "public", "application/pdf", "trashed.pdf", 20, nil, true)
	socialInsertFile(t, "file_agentshare", "alice", "ws1", "public", "application/pdf", "share.pdf", 30,
		map[string]any{"agentShare": map[string]any{"shareId": "share"}}, false)
	socialInsertFile(t, "file_conflict", "alice", "ws1", "public", "application/pdf", "conflict.pdf", 40, nil, false)
	socialInsertFile(t, "file_cascade", "alice", "ws1", "public", "application/pdf", "cascade.pdf", 41, nil, false)
	socialInsertFile(t, "file_hidden", "alice", "ws1", "public", "application/pdf", "hidden.pdf", 42, nil, false)
	execSQL(t, `INSERT INTO file_shares (id, file_id, user_id, visibility, workspace_id)
		VALUES ('conflict_share_token', 'file_conflict', 'carol', 'link', 'ws2')`)

	now := time.Date(2026, 6, 5, 10, 0, 0, 0, time.UTC)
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

	link := knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_LINK
	priv := knowledgev1.FileShareVisibility_FILE_SHARE_VISIBILITY_PRIVATE

	created, err := aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{
		FileId:     "file_pub",
		Visibility: &link,
		Config:     socialStruct(t, map[string]any{"allowDownload": true}),
		Metadata:   socialStruct(t, map[string]any{"note": "vip", "secret": "private-meta"}),
	}))
	if err != nil {
		t.Fatalf("CreateFileShare: %v", err)
	}
	share := created.Msg.GetShare()
	if !created.Msg.GetCreated() || share == nil || len(share.GetId()) != 22 ||
		share.GetFileId() != "file_pub" || share.GetUserId() != "alice" ||
		share.GetWorkspaceId() != "ws1" || share.GetVisibility() != link ||
		share.GetPageViewCount() != 0 || !share.GetCreatedAt().AsTime().Equal(now) ||
		!share.GetUpdatedAt().AsTime().Equal(now) || !share.GetAccessedAt().AsTime().Equal(now) ||
		share.ExpiresAt == nil || !share.GetExpiresAt().AsTime().Equal(now.Add(time.Hour)) ||
		share.GetExpired() || share.GetConfig().GetFields()["allowDownload"].GetBoolValue() != true ||
		share.GetMetadata().GetFields()["note"].GetStringValue() != "vip" {
		t.Fatalf("created file share = %+v", share)
	}
	shareID := share.GetId()

	dup, err := bobWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{
		FileId: "file_pub", Visibility: &priv,
	}))
	if err != nil || dup.Msg.GetCreated() || dup.Msg.GetShare().GetId() != shareID ||
		dup.Msg.GetShare().GetVisibility() != link || dup.Msg.GetShare().GetUserId() != "alice" ||
		dup.Msg.GetShare().GetConfig().GetFields()["allowDownload"].GetBoolValue() != true {
		t.Fatalf("duplicate CreateFileShare = (%+v, %v)", dup.Msg, err)
	}
	gotSettings, err := bobWS.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_pub"}))
	if err != nil || gotSettings.Msg.GetShare().GetId() != shareID {
		t.Fatalf("GetShareSettings = (%+v, %v)", gotSettings.Msg, err)
	}
	_, err = bobPersonal.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_pub"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")
	_, err = aliceWS.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "missing"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")

	_, err = aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: "file_priv_bob"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file not found")
	privateBob, err := bobWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: "file_priv_bob"}))
	if err != nil || !privateBob.Msg.GetCreated() || privateBob.Msg.GetShare().GetVisibility() != priv ||
		privateBob.Msg.GetShare().GetUserId() != "bob" {
		t.Fatalf("bob private create = (%+v, %v)", privateBob.Msg, err)
	}
	privateShareID := privateBob.Msg.GetShare().GetId()
	if aliceSees, err := aliceWS.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_priv_bob"})); err != nil || aliceSees.Msg.GetShare().GetUserId() != "bob" {
		t.Fatalf("workspace member get bob share = (%+v, %v)", aliceSees.Msg, err)
	}
	for _, fileID := range []string{"file_ws2", "file_trashed", "file_agentshare"} {
		_, err = aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: fileID}))
		requireConnectMessage(t, err, connect.CodeNotFound, "file not found")
	}
	_, err = aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: "file_conflict"}))
	requireConnectMessage(t, err, connect.CodeAlreadyExists, "file share already exists")

	personalShare, err := alicePersonal.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{
		FileId: "file_personal", Visibility: &link,
		Config:   socialStruct(t, map[string]any{"allowDownload": false}),
		Metadata: socialStruct(t, map[string]any{"note": "personal"}),
	}))
	if err != nil || !personalShare.Msg.GetCreated() || personalShare.Msg.GetShare().GetWorkspaceId() != "" ||
		personalShare.Msg.GetShare().GetVisibility() != link {
		t.Fatalf("personal create = (%+v, %v)", personalShare.Msg, err)
	}
	_, err = bobPersonal.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_personal"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")
	_, err = aliceWS.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_personal"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")
	_, err = bobPersonal.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: "file_personal"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file not found")

	// Update settings: workspace member can patch visibility/config/metadata.
	updated, err := bobWS.fileShares.UpdateShareSettings(ctx, connect.NewRequest(&knowledgev1.UpdateShareSettingsRequest{
		FileId:     "file_pub",
		Visibility: &priv,
		Config:     socialStruct(t, map[string]any{"allowDownload": false}),
		Metadata:   socialStruct(t, map[string]any{"note": "updated"}),
	}))
	if err != nil || updated.Msg.GetShare().GetVisibility() != priv ||
		updated.Msg.GetShare().GetConfig().GetFields()["allowDownload"].GetBoolValue() != false ||
		updated.Msg.GetShare().GetMetadata().GetFields()["note"].GetStringValue() != "updated" {
		t.Fatalf("UpdateShareSettings = (%+v, %v)", updated.Msg, err)
	}
	_, err = bobWS.fileShares.UpdateShareSettings(ctx, connect.NewRequest(&knowledgev1.UpdateShareSettingsRequest{FileId: "missing", Visibility: &link}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")

	// Public link resolution: non-owner view increments; owner does not.
	if _, err := bobWS.fileShares.UpdateShareSettings(ctx, connect.NewRequest(&knowledgev1.UpdateShareSettingsRequest{
		FileId: "file_pub", Visibility: &link,
	})); err != nil {
		t.Fatalf("restore link visibility: %v", err)
	}
	shared, err := publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: shareID}))
	if err != nil {
		t.Fatalf("public GetSharedFile: %v", err)
	}
	sharedFile := shared.Msg.GetFile()
	if sharedFile.GetFileId() != "file_pub" || sharedFile.GetName() != "report.pdf" ||
		sharedFile.GetFileType() != "application/pdf" || sharedFile.GetSize() != 2048 ||
		sharedFile.GetVisibility() != link || sharedFile.GetIsOwner() ||
		sharedFile.GetPageViewCount() != 1 || sharedFile.OwnerMeta == nil ||
		sharedFile.GetOwnerMeta().GetAvatar() != "alice.png" ||
		sharedFile.GetOwnerMeta().GetDisplayName() != "Alice" || sharedFile.ExpiresAt == nil ||
		!sharedFile.GetExpiresAt().AsTime().Equal(now.Add(time.Hour)) {
		t.Fatalf("shared file = %+v", sharedFile)
	}
	raw, err := protojson.Marshal(shared.Msg)
	if err != nil {
		t.Fatalf("protojson marshal shared file: %v", err)
	}
	rawText := string(raw)
	for _, forbidden := range []string{"private-meta", "secret", "files/file_pub", shareID, `"alice"`} {
		if strings.Contains(rawText, forbidden) {
			t.Fatalf("public SharedFile response leaked %q: %s", forbidden, rawText)
		}
	}
	anonymousShared, err := anonymous.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: shareID}))
	if err != nil || anonymousShared.Msg.GetFile().GetPageViewCount() != 2 || anonymousShared.Msg.GetFile().GetIsOwner() {
		t.Fatalf("anonymous shared file = (%+v, %v)", anonymousShared.Msg, err)
	}
	ownerView, err := aliceWS.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: shareID}))
	if err != nil || !ownerView.Msg.GetFile().GetIsOwner() || ownerView.Msg.GetFile().GetPageViewCount() != 2 {
		t.Fatalf("owner shared file = (%+v, %v)", ownerView.Msg, err)
	}
	personalPublic, err := publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{
		ShareId: personalShare.Msg.GetShare().GetId(),
	}))
	if err != nil || personalPublic.Msg.GetFile().GetFileId() != "file_personal" ||
		personalPublic.Msg.GetFile().GetName() != "personal.txt" ||
		personalPublic.Msg.GetFile().GetSize() != 10 ||
		personalPublic.Msg.GetFile().GetPageViewCount() != 1 {
		t.Fatalf("personal shared file = (%+v, %v)", personalPublic.Msg, err)
	}
	privateView, err := bobWS.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: privateShareID}))
	if err != nil || !privateView.Msg.GetFile().GetIsOwner() || privateView.Msg.GetFile().GetPageViewCount() != 0 {
		t.Fatalf("private owner view = (%+v, %v)", privateView.Msg, err)
	}
	_, err = aliceWS.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: privateShareID}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "file share is private")
	_, err = bobWS.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: "missing_share"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")

	// Trashed/agentShare files are hidden from public resolution.
	hiddenShare, err := aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{
		FileId: "file_hidden", Visibility: &link,
	}))
	if err != nil {
		t.Fatalf("create hidden share: %v", err)
	}
	execSQL(t, `UPDATE files SET is_deleted = true WHERE id = 'file_hidden'`)
	_, err = publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{
		ShareId: hiddenShare.Msg.GetShare().GetId(),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")

	// TTL expiry blocks public resolution; owner settings report expired.
	now = now.Add(2 * time.Hour)
	_, err = publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: shareID}))
	requireConnectMessage(t, err, connect.CodeFailedPrecondition, "share has expired")
	_, err = bobWS.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: shareID}))
	requireConnectMessage(t, err, connect.CodeFailedPrecondition, "share has expired")
	expiredSettings, err := aliceWS.fileShares.GetShareSettings(ctx, connect.NewRequest(&knowledgev1.GetShareSettingsRequest{FileId: "file_pub"}))
	if err != nil || !expiredSettings.Msg.GetShare().GetExpired() ||
		expiredSettings.Msg.GetShare().ExpiresAt == nil ||
		!expiredSettings.Msg.GetShare().GetExpiresAt().AsTime().Equal(now.Add(-time.Hour)) {
		t.Fatalf("expired file share settings = (%+v, %v)", expiredSettings.Msg, err)
	}

	// Revoke then recreate after expiry succeeds.
	deleted, err := bobWS.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_pub"}))
	if err != nil || deleted.Msg.GetDeleted() != 1 {
		t.Fatalf("delete file share = (%+v, %v)", deleted.Msg, err)
	}
	_, err = publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{ShareId: shareID}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file share not found")
	recreated, err := aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{
		FileId: "file_pub", Visibility: &link,
	}))
	if err != nil || !recreated.Msg.GetCreated() || recreated.Msg.GetShare().GetId() == shareID ||
		recreated.Msg.GetShare().GetExpired() || recreated.Msg.GetShare().GetVisibility() != link {
		t.Fatalf("recreate file share = (%+v, %v)", recreated.Msg, err)
	}
	recreatedView, err := publicServer.fileShares.GetSharedFile(ctx, connect.NewRequest(&knowledgev1.GetSharedFileRequest{
		ShareId: recreated.Msg.GetShare().GetId(),
	}))
	if err != nil || recreatedView.Msg.GetFile().GetPageViewCount() != 1 {
		t.Fatalf("recreated shared file = (%+v, %v)", recreatedView.Msg, err)
	}

	// Delete scopes and cascade.
	if resp, err := carolWS2.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_pub"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("cross-workspace delete = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := bobPersonal.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_personal"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("personal cross delete = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := alicePersonal.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_personal"})); err != nil || resp.Msg.GetDeleted() != 1 {
		t.Fatalf("personal delete = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := bobWS.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_priv_bob"})); err != nil || resp.Msg.GetDeleted() != 1 {
		t.Fatalf("delete file_priv_bob = (%+v, %v)", resp.Msg, err)
	}
	if resp, err := bobWS.fileShares.DeleteFileShare(ctx, connect.NewRequest(&knowledgev1.DeleteFileShareRequest{FileId: "file_priv_bob"})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("second delete file_priv_bob = (%+v, %v)", resp.Msg, err)
	}
	if _, err := aliceWS.fileShares.CreateFileShare(ctx, connect.NewRequest(&knowledgev1.CreateFileShareRequest{FileId: "file_cascade"})); err != nil {
		t.Fatalf("create cascade share: %v", err)
	}
	execSQL(t, `DELETE FROM files WHERE id = 'file_cascade'`)
	if count := socialScalar(t, `SELECT count(*) FROM file_shares WHERE file_id = 'file_cascade'`); count != 0 {
		t.Fatalf("shares after file delete = %d, want 0", count)
	}
}
