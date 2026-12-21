package api_test

import (
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

var apiShareTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func TestTopicShareHandlerCRUDVisibilityAndAccess(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertRawTopic(t, "tpc_alice", "alice", "", "", "", "Alice share topic")
	execSQL(t, `UPDATE topics SET agent_id = 'agt_a', group_id = 'grp_a' WHERE id = 'tpc_alice'`)
	insertRawTopic(t, "tpc_alice_priv", "alice", "", "", "", "Private share topic")
	insertRawTopic(t, "tpc_ws_alice", "alice", "ws1", "public", "", "WS alice")
	insertRawTopic(t, "tpc_ws_bob", "bob", "ws1", "public", "", "WS bob")
	insertRawTopic(t, "tpc_ws_alice_priv", "alice", "ws1", "private", "", "WS alice private")
	insertRawTopic(t, "tpc_visitor", "alice", "ws1", "public", "visitor-1", "Visitor")
	insertRawTopic(t, "tpc_to_trash", "alice", "", "", "", "To trash")

	ctx := topicTestContext(t)
	alicePersonal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobPersonal := startTopicServer(t, testDB, testActor(t, "bob", ""))
	aliceWS1 := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS1 := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	forgedBob := startTopicServer(t, testDB, testActor(t, "bob", ""), withRequestHeaders(map[string]string{
		"X-User-Id":      "alice",
		"X-Workspace-Id": "ws1",
	}))
	requireNotFound := func(t *testing.T, err error) {
		t.Helper()
		requireCode(t, err, connect.CodeNotFound)
	}

	enableResp, err := alicePersonal.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId: "tpc_alice",
	}))
	if err != nil {
		t.Fatalf("EnableTopicShare: %v", err)
	}
	aliceShare := enableResp.Msg.GetShare()
	if !apiShareTokenPattern.MatchString(aliceShare.GetId()) {
		t.Fatalf("share id = %q, want 22-char base64url token", aliceShare.GetId())
	}
	if aliceShare.GetTopicId() != "tpc_alice" || aliceShare.GetUserId() != "alice" ||
		aliceShare.GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE ||
		aliceShare.GetPageViewCount() != 0 || aliceShare.WorkspaceId != nil ||
		aliceShare.GetAccessedAt() == nil || aliceShare.GetCreatedAt() == nil || aliceShare.GetUpdatedAt() == nil {
		t.Fatalf("default share = %#v", aliceShare)
	}

	// Enabling again returns the existing share unchanged.
	againResp, err := alicePersonal.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId:    "tpc_alice",
		Visibility: topicShareVisibilityPtr(conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK),
	}))
	if err != nil {
		t.Fatalf("EnableTopicShare existing: %v", err)
	}
	if againResp.Msg.GetShare().GetId() != aliceShare.GetId() ||
		againResp.Msg.GetShare().GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE {
		t.Fatalf("existing share = %#v, want same private share %q", againResp.Msg.GetShare(), aliceShare.GetId())
	}

	privResp, err := alicePersonal.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId: "tpc_alice_priv",
	}))
	if err != nil {
		t.Fatalf("Enable private share: %v", err)
	}
	privateShare := privResp.Msg.GetShare()

	wsLinkResp, err := aliceWS1.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId:    "tpc_ws_alice",
		Visibility: topicShareVisibilityPtr(conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK),
	}))
	if err != nil {
		t.Fatalf("Enable workspace link share: %v", err)
	}
	wsLinkShare := wsLinkResp.Msg.GetShare()
	if wsLinkShare.WorkspaceId == nil || wsLinkShare.GetWorkspaceId() != "ws1" ||
		wsLinkShare.GetUserId() != "alice" ||
		wsLinkShare.GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK {
		t.Fatalf("workspace link share = %#v", wsLinkShare)
	}

	// Workspace admin enables a teammate's public topic; owner stays the creator.
	wsBobResp, err := aliceWS1.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId: "tpc_ws_bob",
	}))
	if err != nil {
		t.Fatalf("Enable teammate topic: %v", err)
	}
	wsBobShare := wsBobResp.Msg.GetShare()
	if wsBobShare.GetUserId() != "bob" || wsBobShare.GetWorkspaceId() != "ws1" ||
		wsBobShare.GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE {
		t.Fatalf("teammate share = %#v, want owner bob in ws1", wsBobShare)
	}

	wsPrivResp, err := aliceWS1.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId: "tpc_ws_alice_priv",
	}))
	if err != nil {
		t.Fatalf("Enable own private workspace topic: %v", err)
	}
	wsPrivShare := wsPrivResp.Msg.GetShare()

	// Enable errors.
	notFoundEnable := []struct {
		name   string
		server topicTestServer
		topic  string
		want   string
	}{
		{"missing topic", alicePersonal, "tpc_missing", "topic not found"},
		{"cross-user topic", bobPersonal, "tpc_alice", "topic not found"},
		{"cross-workspace topic", aliceWS1, "tpc_alice", "topic not found"},
		{"visitor topic", alicePersonal, "tpc_visitor", "topic not found"},
		{"workspace visitor topic", aliceWS1, "tpc_visitor", "topic not found"},
	}
	for _, tc := range notFoundEnable {
		t.Run("enable "+tc.name, func(t *testing.T) {
			_, err := tc.server.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
				TopicId: tc.topic,
			}))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != tc.want {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.want)
			}
		})
	}
	_, err = alicePersonal.client.EnableTopicShare(ctx, connect.NewRequest(&conversationv1.EnableTopicShareRequest{
		TopicId:    "tpc_alice_priv",
		Visibility: topicShareVisibilityPtr(conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_UNSPECIFIED),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Get is scoped to caller user/workspace and visible live topics.
	getShare := func(t *testing.T, server topicTestServer, topicID string) *conversationv1.TopicShare {
		t.Helper()
		resp, err := server.client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{
			TopicId: topicID,
		}))
		if err != nil {
			t.Fatalf("GetTopicShare(%s): %v", topicID, err)
		}
		return resp.Msg.GetShare()
	}
	if got := getShare(t, alicePersonal, "tpc_alice"); got.GetId() != aliceShare.GetId() ||
		got.GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE {
		t.Fatalf("alice personal GetTopicShare = %#v", got)
	}
	if got := getShare(t, bobWS1, "tpc_ws_bob"); got.GetId() != wsBobShare.GetId() {
		t.Fatalf("bob workspace GetTopicShare = %#v", got)
	}
	if got := getShare(t, aliceWS1, "tpc_ws_bob"); got.GetId() != wsBobShare.GetId() {
		t.Fatalf("alice workspace GetTopicShare teammate = %#v", got)
	}
	if got := getShare(t, aliceWS1, "tpc_ws_alice_priv"); got.GetId() != wsPrivShare.GetId() {
		t.Fatalf("alice workspace GetTopicShare private = %#v", got)
	}
	for _, tc := range []struct {
		name   string
		server topicTestServer
		topic  string
	}{
		{"bob personal alice topic", bobPersonal, "tpc_alice"},
		{"forged headers", forgedBob, "tpc_alice"},
		{"bob personal workspace topic", bobPersonal, "tpc_ws_bob"},
		{"alice personal workspace topic", alicePersonal, "tpc_ws_bob"},
		{"bob workspace private topic", bobWS1, "tpc_ws_alice_priv"},
		{"missing topic", alicePersonal, "tpc_missing"},
	} {
		t.Run("get "+tc.name, func(t *testing.T) {
			_, err := tc.server.client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{
				TopicId: tc.topic,
			}))
			requireCode(t, err, connect.CodeNotFound)
		})
	}

	// Visibility updates.
	updatedResp, err := alicePersonal.client.UpdateTopicShareVisibility(ctx, connect.NewRequest(
		&conversationv1.UpdateTopicShareVisibilityRequest{
			TopicId:    "tpc_alice",
			Visibility: conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK,
		},
	))
	if err != nil || updatedResp.Msg.GetShare().GetVisibility() !=
		conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK {
		t.Fatalf("UpdateTopicShareVisibility = %#v, %v", updatedResp, err)
	}
	wsUpdated, err := aliceWS1.client.UpdateTopicShareVisibility(ctx, connect.NewRequest(
		&conversationv1.UpdateTopicShareVisibilityRequest{
			TopicId:    "tpc_ws_bob",
			Visibility: conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK,
		},
	))
	if err != nil || wsUpdated.Msg.GetShare().GetVisibility() !=
		conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK {
		t.Fatalf("UpdateTopicShareVisibility teammate = %#v, %v", wsUpdated, err)
	}
	for _, tc := range []struct {
		name   string
		server topicTestServer
		topic  string
	}{
		{"bob personal", bobPersonal, "tpc_alice"},
		{"forged headers", forgedBob, "tpc_alice"},
		{"missing topic", alicePersonal, "tpc_missing"},
		{"bob workspace private topic", bobWS1, "tpc_ws_alice_priv"},
	} {
		t.Run("update visibility "+tc.name, func(t *testing.T) {
			_, err := tc.server.client.UpdateTopicShareVisibility(ctx, connect.NewRequest(
				&conversationv1.UpdateTopicShareVisibilityRequest{
					TopicId:    tc.topic,
					Visibility: conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE,
				},
			))
			requireCode(t, err, connect.CodeNotFound)
		})
	}

	// Public-link access metadata and visibility checks.
	aliceLinkID := aliceShare.GetId()
	accessResp, err := alicePersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: aliceLinkID},
	))
	if err != nil {
		t.Fatalf("GetTopicShareAccess owner link: %v", err)
	}
	meta := accessResp.Msg.GetMetadata()
	if meta.GetShareId() != aliceLinkID || meta.GetTopicId() != "tpc_alice" ||
		meta.GetOwnerId() != "alice" ||
		meta.GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK ||
		meta.GetTitle() != "Alice share topic" || meta.GetAgentId() != "agt_a" ||
		meta.GetGroupId() != "grp_a" || meta.WorkspaceId != nil || meta.GetPageViewCount() != 0 {
		t.Fatalf("link access metadata = %#v", meta)
	}
	bobAccess, err := bobPersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: aliceLinkID},
	))
	if err != nil || bobAccess.Msg.GetMetadata().GetShareId() != aliceLinkID ||
		bobAccess.Msg.GetMetadata().GetVisibility() != conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK {
		t.Fatalf("bob link access = %#v, %v", bobAccess, err)
	}
	wsAccess, err := bobWS1.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: wsLinkShare.GetId()},
	))
	if err != nil || wsAccess.Msg.GetMetadata().WorkspaceId == nil ||
		wsAccess.Msg.GetMetadata().GetWorkspaceId() != "ws1" ||
		wsAccess.Msg.GetMetadata().GetTitle() != "WS alice" {
		t.Fatalf("workspace share access = %#v, %v", wsAccess, err)
	}

	privateID := privateShare.GetId()
	privateAccess, err := alicePersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: privateID},
	))
	if err != nil || privateAccess.Msg.GetMetadata().GetVisibility() !=
		conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE {
		t.Fatalf("owner private access = %#v, %v", privateAccess, err)
	}
	privateDenied, err := bobPersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: privateID},
	))
	connectErr := requireCode(t, err, connect.CodePermissionDenied)
	if privateDenied != nil || connectErr.Message() != "topic share is private" {
		t.Fatalf("private access denied = %#v / %q", privateDenied, connectErr.Message())
	}
	_, err = alicePersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: "missing"},
	))
	requireCode(t, err, connect.CodeNotFound)

	// Page view increments after visibility access passes.
	viewResp, err := bobPersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: aliceLinkID},
	))
	if err != nil || viewResp.Msg.GetShare().GetPageViewCount() != 1 {
		t.Fatalf("first RecordTopicShareView = %#v, %v", viewResp, err)
	}
	viewResp, err = bobPersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: aliceLinkID},
	))
	if err != nil || viewResp.Msg.GetShare().GetPageViewCount() != 2 {
		t.Fatalf("second RecordTopicShareView = %#v, %v", viewResp, err)
	}
	viewResp, err = alicePersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: aliceLinkID},
	))
	if err != nil || viewResp.Msg.GetShare().GetPageViewCount() != 3 {
		t.Fatalf("owner RecordTopicShareView = %#v, %v", viewResp, err)
	}
	_, err = bobPersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: privateID},
	))
	connectErr = requireCode(t, err, connect.CodePermissionDenied)
	if connectErr.Message() != "topic share is private" {
		t.Fatalf("private RecordTopicShareView message = %q", connectErr.Message())
	}
	ownerView, err := alicePersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: privateID},
	))
	if err != nil || ownerView.Msg.GetShare().GetPageViewCount() != 1 {
		t.Fatalf("owner private RecordTopicShareView = %#v, %v", ownerView, err)
	}
	_, err = bobPersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: "missing"},
	))
	requireCode(t, err, connect.CodeNotFound)

	// A trashed topic hides its share from management and access metadata.
	trashShareResp, err := alicePersonal.client.EnableTopicShare(ctx, connect.NewRequest(
		&conversationv1.EnableTopicShareRequest{TopicId: "tpc_to_trash"},
	))
	if err != nil {
		t.Fatalf("Enable topic before trash: %v", err)
	}
	trashShareID := trashShareResp.Msg.GetShare().GetId()
	execSQL(t, `UPDATE topics SET is_deleted = TRUE WHERE id = 'tpc_to_trash'`)
	_, err = alicePersonal.client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{
		TopicId: "tpc_to_trash",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobPersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: trashShareID},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobPersonal.client.RecordTopicShareView(ctx, connect.NewRequest(
		&conversationv1.RecordTopicShareViewRequest{ShareId: trashShareID},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alicePersonal.client.DisableTopicShare(ctx, connect.NewRequest(&conversationv1.DisableTopicShareRequest{
		TopicId: "tpc_to_trash",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Disable deletes the share row and is idempotent for a visible topic.
	disableResp, err := alicePersonal.client.DisableTopicShare(ctx, connect.NewRequest(
		&conversationv1.DisableTopicShareRequest{TopicId: "tpc_alice"},
	))
	if err != nil || disableResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DisableTopicShare = %#v, %v", disableResp, err)
	}
	_, err = alicePersonal.client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{
		TopicId: "tpc_alice",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobPersonal.client.GetTopicShareAccess(ctx, connect.NewRequest(
		&conversationv1.GetTopicShareAccessRequest{ShareId: aliceLinkID},
	))
	requireCode(t, err, connect.CodeNotFound)
	disableResp, err = alicePersonal.client.DisableTopicShare(ctx, connect.NewRequest(
		&conversationv1.DisableTopicShareRequest{TopicId: "tpc_alice"},
	))
	if err != nil || disableResp.Msg.GetDeleted() != 0 {
		t.Fatalf("DisableTopicShare already disabled = %#v, %v", disableResp, err)
	}
	for _, tc := range []struct {
		name   string
		server topicTestServer
		topic  string
	}{
		{"bob personal alice topic", bobPersonal, "tpc_alice_priv"},
		{"forged headers", forgedBob, "tpc_alice_priv"},
		{"missing topic", alicePersonal, "tpc_missing"},
		{"visitor topic", alicePersonal, "tpc_visitor"},
		{"workspace private topic from bob", bobWS1, "tpc_ws_alice_priv"},
	} {
		t.Run("disable "+tc.name, func(t *testing.T) {
			_, err := tc.server.client.DisableTopicShare(ctx, connect.NewRequest(
				&conversationv1.DisableTopicShareRequest{TopicId: tc.topic},
			))
			requireCode(t, err, connect.CodeNotFound)
		})
	}
	wsDisable, err := bobWS1.client.DisableTopicShare(ctx, connect.NewRequest(
		&conversationv1.DisableTopicShareRequest{TopicId: "tpc_ws_bob"},
	))
	if err != nil || wsDisable.Msg.GetDeleted() != 1 {
		t.Fatalf("workspace DisableTopicShare = %#v, %v", wsDisable, err)
	}
	_, err = bobWS1.client.GetTopicShare(ctx, connect.NewRequest(&conversationv1.GetTopicShareRequest{
		TopicId: "tpc_ws_bob",
	}))
	requireNotFound(t, err)
	if strings.Contains(err.Error(), "SELECT") {
		t.Fatalf("not found error leaked SQL: %v", err)
	}
}
