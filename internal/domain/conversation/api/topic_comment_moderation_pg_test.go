package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func apiQueryString(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query string %q: %v", query, err)
	}
	return value
}

func grantGlobalTopicCommentPermission(t *testing.T, userID, suffix string, codes ...string) {
	t.Helper()
	roleID := "role_mod_" + suffix
	execSQL(t, `INSERT INTO rbac_roles (id, name, display_name, is_active, workspace_id)
		VALUES ($1, $1, $1, true, NULL)`, roleID)
	for i, code := range codes {
		permID := "perm_" + suffix + "_" + string(rune('a'+i))
		execSQL(t, `INSERT INTO rbac_permissions (id, code, name, category, is_active)
			VALUES ($1, $2, $2, 'test', true)`, permID, code)
		execSQL(t, `INSERT INTO rbac_role_permissions (role_id, permission_id)
			VALUES ($1, $2)`, roleID, permID)
	}
	execSQL(t, `INSERT INTO rbac_user_roles (user_id, role_id, workspace_id)
		VALUES ($1, $2, NULL)`, userID, roleID)
}

func TestTopicCommentModerationRBACAndRestore(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertWorkspaceMember(t, "ws1", "carol", "member")
	insertWorkspaceMember(t, "ws1", "dave", "member")
	// carol is a member delegated both moderation capabilities through RBAC.
	grantGlobalTopicCommentPermission(t, "carol", "carol",
		"topic_comment:delete:all", "topic_comment:restore:all")
	insertRawTopic(t, "tpc_pub", "alice", "ws1", "public", "", "Public topic")

	ctx := topicTestContext(t)
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	carolWS := startTopicServer(t, testDB, testActor(t, "carol", "ws1"))
	daveWS := startTopicServer(t, testDB, testActor(t, "dave", "ws1"))

	createComment := func(server topicTestServer, clientID, content string) *conversationv1.TopicComment {
		t.Helper()
		resp, err := server.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
			TopicId: "tpc_pub", ClientId: clientID, Content: content,
		}))
		if err != nil {
			t.Fatalf("create comment %s: %v", clientID, err)
		}
		return resp.Msg.GetComment()
	}

	daveComment := createComment(daveWS, "dave-1", "dave text")
	bobComment := createComment(bobWS, "bob-1", "bob text")

	// A plain member cannot moderate another author's comment.
	_, err := bobWS.client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{
		Id: daveComment.GetId(),
	}))
	connectErr := requireCode(t, err, connect.CodePermissionDenied)
	if connectErr.Message() != "insufficient topic comment permission" {
		t.Fatalf("moderate permission message = %q", connectErr.Message())
	}
	// A global RBAC grant of topic_comment:delete:all is enough.
	modResp, err := carolWS.client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{
		Id: daveComment.GetId(),
	}))
	if err != nil {
		t.Fatalf("carol ModerateRemoveTopicComment: %v", err)
	}
	moderated := modResp.Msg.GetComment()
	if moderated.GetId() != daveComment.GetId() || moderated.ModeratedAt == nil ||
		modResp.Msg.GetModerationExpiresAt() == nil || moderated.GetContent() != "" ||
		moderated.GetModeratedAt().AsTime().Add(30*24*time.Hour).Sub(modResp.Msg.GetModerationExpiresAt().AsTime()) > time.Second {
		t.Fatalf("moderated comment = %#v expires=%v", moderated, modResp.Msg.GetModerationExpiresAt())
	}
	var (
		moderatorID string
		createdAt   time.Time
		updatedAt   time.Time
	)
	if err := testDB.QueryRowContext(ctx, `
		SELECT moderated_by_user_id, created_at, updated_at
		FROM topic_comments WHERE id = $1`, daveComment.GetId()).Scan(&moderatorID, &createdAt, &updatedAt); err != nil {
		t.Fatalf("load moderated row: %v", err)
	}
	if moderatorID != "carol" || !updatedAt.Equal(createdAt) {
		t.Fatalf("moderation metadata moderator=%s updated=%v created=%v", moderatorID, updatedAt, createdAt)
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'topicComment' AND resource_id = $1`, daveComment.GetId()); got != 1 {
		t.Fatalf("moderation trash rows = %d", got)
	}
	// Already-moderated and self-authored rows are not removable again.
	_, err = carolWS.client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{
		Id: daveComment.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	carolOwn := createComment(carolWS, "carol-1", "carol own")
	_, err = carolWS.client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{
		Id: carolOwn.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Restore: member without restore:all is denied; workspace owner and
	// RBAC restore:all restore another moderator's removal; the recorded
	// moderator keeps their existing restore ability.
	_, err = daveWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{Id: daveComment.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	restoredByOwner, err := aliceWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{
		Id: daveComment.GetId(),
	}))
	if err != nil || restoredByOwner.Msg.GetComment().GetContent() != "dave text" ||
		restoredByOwner.Msg.GetComment().ModeratedAt != nil {
		t.Fatalf("owner restore another moderator = %#v, %v", restoredByOwner, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'topicComment' AND resource_id = $1`, daveComment.GetId()); got != 0 {
		t.Fatalf("restore left trash rows: %d", got)
	}
	// Recorded moderator restores their own moderation without other RBAC users.
	if _, err := carolWS.client.ModerateRemoveTopicComment(ctx, connect.NewRequest(&conversationv1.ModerateRemoveTopicCommentRequest{
		Id: daveComment.GetId(),
	})); err != nil {
		t.Fatalf("second carol moderation: %v", err)
	}
	restoredByModerator, err := carolWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{
		Id: daveComment.GetId(),
	}))
	if err != nil || restoredByModerator.Msg.GetComment().GetContent() != "dave text" {
		t.Fatalf("moderator restore = %#v, %v", restoredByModerator, err)
	}

	// Expired windows still reject even for restore:all.
	expired := time.Now().Add(-time.Hour).UTC()
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "tcm_expired_override", TopicID: "tpc_pub", AuthorUserID: strPtr("dave"),
		WorkspaceID: "ws1", Content: "expired", ClientID: "expired-1",
		ModeratedAt: &expired, ModeratedByUserID: strPtr("carol"), ModerationExpiresAt: &expired,
	})
	_, err = aliceWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{
		Id: "tcm_expired_override",
	}))
	connectErr = requireCode(t, err, connect.CodeInvalidArgument)
	if connectErr.Message() != "topic comment moderation window has expired" {
		t.Fatalf("expired override message = %q", connectErr.Message())
	}

	// DeleteTopicComment applies the baseline owner moderation branch.
	ownerModResp, err := aliceWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{
		Id: bobComment.GetId(),
	}))
	if err != nil || ownerModResp.Msg.GetMode() != conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_MODERATED ||
		ownerModResp.Msg.GetComment() == nil || ownerModResp.Msg.GetComment().ModeratedAt == nil ||
		ownerModResp.Msg.GetComment().GetContent() != "" {
		t.Fatalf("owner DeleteTopicComment moderation = %#v, %v", ownerModResp, err)
	}
	if got := apiQueryString(t, `SELECT moderated_by_user_id FROM topic_comments WHERE id = $1`, bobComment.GetId()); got != "alice" {
		t.Fatalf("owner moderation moderator = %q", got)
	}
	// A plain member still cannot delete another author's active comment.
	bobSecond := createComment(bobWS, "bob-2", "bob second")
	_, err = daveWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{
		Id: bobSecond.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	// Authors keep hard/soft delete semantics, including the owner deleting
	// their own comment.
	selfHard, err := aliceWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{
		Id: createComment(aliceWS, "alice-1", "alice self").GetId(),
	}))
	if err != nil || selfHard.Msg.GetMode() != conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_HARD {
		t.Fatalf("owner self delete = %#v, %v", selfHard, err)
	}
	bobHard, err := bobWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{
		Id: bobSecond.GetId(),
	}))
	if err != nil || bobHard.Msg.GetMode() != conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_HARD {
		t.Fatalf("author delete = %#v, %v", bobHard, err)
	}
}
