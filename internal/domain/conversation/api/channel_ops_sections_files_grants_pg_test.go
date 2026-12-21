package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestChannelOpsHandlerSectionsCRUDRightScopesAndReorders(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	ctx := channelOpsTestContext(t)
	alice := startChannelOpsServerForUser(t, testDB, "alice", "")
	bob := startChannelOpsServerForUser(t, testDB, "bob", "")
	wsAlice := startChannelOpsServerForUser(t, testDB, "alice", "ws1")

	created1, err := alice.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{
		Name: " Work ", Sort: int32Ptr(20), Collapsed: boolPtr(true),
	}))
	if err != nil {
		t.Fatalf("CreateChannelSection 1: %v", err)
	}
	s1 := created1.Msg.GetSection()
	if s1.GetId() == "" || s1.GetUserId() != "alice" || s1.WorkspaceId != nil ||
		s1.GetName() != "Work" || s1.Sort == nil || *s1.Sort != 20 || !s1.GetCollapsed() ||
		s1.GetCreatedAt() == nil || s1.GetUpdatedAt() == nil {
		t.Fatalf("unexpected s1: %v", s1)
	}
	created2, err := alice.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{
		Name: "Personal", Sort: int32Ptr(10),
	}))
	if err != nil {
		t.Fatalf("CreateChannelSection 2: %v", err)
	}
	s2 := created2.Msg.GetSection()
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{Name: "Work"}))
		return err
	})
	listed, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{}))
	if err != nil || listed.Msg.GetTotal() != 2 || len(listed.Msg.GetItems()) != 2 ||
		listed.Msg.GetItems()[0].GetId() != s2.GetId() || listed.Msg.GetItems()[1].GetId() != s1.GetId() {
		t.Fatalf("ListChannelSections = %v, %v", listed, err)
	}
	if got, err := alice.GetChannelSection(ctx, connect.NewRequest(&conversationv1.GetChannelSectionRequest{Id: s1.GetId()})); err != nil || got.Msg.GetSection().GetId() != s1.GetId() {
		t.Fatalf("GetChannelSection = %v, %v", got, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetChannelSection(ctx, connect.NewRequest(&conversationv1.GetChannelSectionRequest{Id: s1.GetId()}))
		return err
	}(), connect.CodeNotFound)
	if missing, err := alice.GetChannelSection(ctx, connect.NewRequest(&conversationv1.GetChannelSectionRequest{Id: "00000000-0000-0000-0000-000000000099"})); err == nil || missing != nil {
		t.Fatalf("Get missing section = %v, %v", missing, err)
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	updated, err := alice.UpdateChannelSection(ctx, connect.NewRequest(&conversationv1.UpdateChannelSectionRequest{
		Id: s1.GetId(), Name: strPtr("Work Updated"), Sort: int32Ptr(1), Collapsed: boolPtr(false),
	}))
	if err != nil || updated.Msg.GetSection().GetName() != "Work Updated" ||
		updated.Msg.GetSection().GetSort() != 1 || updated.Msg.GetSection().GetCollapsed() {
		t.Fatalf("UpdateChannelSection = %v, %v", updated, err)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.UpdateChannelSection(ctx, connect.NewRequest(&conversationv1.UpdateChannelSectionRequest{
			Id: s1.GetId(), Name: strPtr("Personal"),
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.UpdateChannelSection(ctx, connect.NewRequest(&conversationv1.UpdateChannelSectionRequest{
			Id: "00000000-0000-0000-0000-000000000099", Name: strPtr("x"),
		}))
		return err
	}(), connect.CodeNotFound)

	reordered, err := alice.ReorderChannelSections(ctx, connect.NewRequest(&conversationv1.ReorderChannelSectionsRequest{
		Ids: []string{s1.GetId(), s2.GetId()},
	}))
	if err != nil || len(reordered.Msg.GetItems()) != 2 {
		t.Fatalf("ReorderChannelSections = %v, %v", reordered, err)
	}
	for i, item := range reordered.Msg.GetItems() {
		if item.GetSort() != int32(i) {
			t.Fatalf("reordered sort[%d] = %d", i, item.GetSort())
		}
	}
	requireCode(t, func() error {
		_, err := alice.ReorderChannelSections(ctx, connect.NewRequest(&conversationv1.ReorderChannelSectionsRequest{
			Ids: []string{s1.GetId()},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ReorderChannelSections(ctx, connect.NewRequest(&conversationv1.ReorderChannelSectionsRequest{
			Ids: []string{s1.GetId(), s1.GetId()},
		}))
		return err
	}(), connect.CodeInvalidArgument)

	wsCreated, err := wsAlice.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{Name: "Work"}))
	if err != nil || wsCreated.Msg.GetSection().GetWorkspaceId() != "ws1" {
		t.Fatalf("wsAlice CreateChannelSection = %v, %v", wsCreated, err)
	}
	wsList, err := wsAlice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{}))
	if err != nil || wsList.Msg.GetTotal() != 1 || wsList.Msg.GetItems()[0].GetId() != wsCreated.Msg.GetSection().GetId() {
		t.Fatalf("wsAlice ListChannelSections = %v, %v", wsList, err)
	}
	personalList, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{}))
	if err != nil || personalList.Msg.GetTotal() != 2 {
		t.Fatalf("alice ListChannelSections after ws create = %v, %v", personalList, err)
	}

	deleted, err := alice.DeleteChannelSection(ctx, connect.NewRequest(&conversationv1.DeleteChannelSectionRequest{Id: s1.GetId()}))
	if err != nil || deleted.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteChannelSection = %v, %v", deleted, err)
	}
	requireCode(t, func() error {
		_, err := alice.DeleteChannelSection(ctx, connect.NewRequest(&conversationv1.DeleteChannelSectionRequest{Id: s1.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := wsAlice.GetChannelSection(ctx, connect.NewRequest(&conversationv1.GetChannelSectionRequest{Id: s1.GetId()}))
		return err
	}(), connect.CodeNotFound)
}

func TestChannelOpsHandlerMessageFilesAttachDetachMetadataAndPermission(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertAgent(t, "agt_ops", "alice", nil, "private")
	insertAPIOpsFile(t, "file_alice", "alice", nil, "spec.pdf")
	insertAPIOpsFile(t, "file_bob", "bob", nil, "notes.txt")
	insertAPIOpsFile(t, "file_deleted", "alice", nil, "deleted.pdf")
	execSQL(t, `UPDATE files SET is_deleted = true WHERE id = 'file_deleted'`)
	ctx := channelOpsTestContext(t)

	chanAlice := startChannelServerForUser(t, testDB, "alice", "")
	chanBob := startChannelServerForUser(t, testDB, "bob", "")
	alice := startChannelOpsServerForUser(t, testDB, "alice", "")
	bob := startChannelOpsServerForUser(t, testDB, "bob", "")
	carol := startChannelOpsServerForUser(t, testDB, "carol", "")
	ch := createChannelForTest(t, chanAlice, &conversationv1.ChannelCreateInput{Title: "Files"})
	addAPIOpsUserMember(t, chanAlice, ch.GetId(), "bob", conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER)
	msgAlice := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "alice msg"})
	msgBob := createChannelMessageForTest(t, chanBob, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "bob msg"})

	attached, err := alice.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
		ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_alice", SortOrder: int32Ptr(3),
	}))
	if err != nil {
		t.Fatalf("AttachChannelMessageFile: %v", err)
	}
	file := attached.Msg.GetFile()
	if file.GetId() == "" || file.GetMessageId() != msgAlice.GetId() || file.GetFileId() != "file_alice" ||
		file.GetSortOrder() != 3 || file.GetFileName() != "spec.pdf" || file.GetFileType() != "application/pdf" ||
		file.GetFileSize() != 2048 || file.GetFileUrl() != "https://files.example.test/file_alice" ||
		file.GetFileMetadata().AsMap()["pages"] != float64(4) {
		t.Fatalf("unexpected attachment: %v", file)
	}
	listed, err := bob.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
		ChannelId: ch.GetId(), MessageId: msgAlice.GetId(),
	}))
	if err != nil || len(listed.Msg.GetItems()) != 1 || listed.Msg.GetItems()[0].GetFileId() != "file_alice" {
		t.Fatalf("ListChannelMessageFiles = %v, %v", listed, err)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_alice",
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := bob.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_bob",
		}))
		return err
	}(), connect.CodePermissionDenied)
	if own, err := bob.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
		ChannelId: ch.GetId(), MessageId: msgBob.GetId(), FileId: "file_bob",
	})); err != nil || own.Msg.GetFile().GetSortOrder() != 0 {
		t.Fatalf("bob attach own file = %v, %v", own, err)
	}
	requireCode(t, func() error {
		_, err := alice.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_deleted",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: "00000000-0000-0000-0000-000000000099", FileId: "file_alice",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := carol.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
			ChannelId: ch.GetId(), MessageId: msgAlice.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	requireCode(t, func() error {
		_, err := bob.DetachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.DetachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_alice",
		}))
		return err
	}(), connect.CodePermissionDenied)
	detached, err := alice.DetachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.DetachChannelMessageFileRequest{
		ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_alice",
	}))
	if err != nil || detached.Msg.GetDeleted() != 1 {
		t.Fatalf("DetachChannelMessageFile = %v, %v", detached, err)
	}
	requireCode(t, func() error {
		_, err := alice.DetachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.DetachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: msgAlice.GetId(), FileId: "file_alice",
		}))
		return err
	}(), connect.CodeNotFound)
	if bobFiles, err := bob.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
		ChannelId: ch.GetId(), MessageId: msgBob.GetId(),
	})); err != nil || len(bobFiles.Msg.GetItems()) != 1 || bobFiles.Msg.GetItems()[0].GetFileId() != "file_bob" {
		t.Fatalf("bob ListChannelMessageFiles = %v, %v", bobFiles, err)
	}
}

func TestChannelOpsHandlerMemberAndAgentGrantsFlow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertAgent(t, "agt_ops", "alice", nil, "private")
	insertAgent(t, "agt_ops2", "alice", nil, "private")
	ctx := channelOpsTestContext(t)
	chanAlice := startChannelServerForUser(t, testDB, "alice", "")
	alice := startChannelOpsServerForUser(t, testDB, "alice", "")
	bob := startChannelOpsServerForUser(t, testDB, "bob", "")
	carol := startChannelOpsServerForUser(t, testDB, "carol", "")
	ch := createChannelForTest(t, chanAlice, &conversationv1.ChannelCreateInput{Title: "Grants"})
	bobMember := addAPIOpsUserMember(t, chanAlice, ch.GetId(), "bob", conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER)
	agentMember := addAPIOpsAgentMember(t, chanAlice, ch.GetId(), "agt_ops", "OpsBot")
	agentMember2 := addAPIOpsAgentMember(t, chanAlice, ch.GetId(), "agt_ops2", "OpsBot2")
	aliceMember := memberByUserForTest(t, chanAlice, ch.GetId(), "alice")
	msg := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "root"})
	threadResp, err := chanAlice.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
		ChannelId: ch.GetId(), Input: &conversationv1.ChannelThreadCreateInput{RootMessageId: msg.GetId()},
	}))
	if err != nil {
		t.Fatalf("CreateChannelThread: %v", err)
	}
	thread := threadResp.Msg.GetThread()

	// ---- member grant ----
	created, err := alice.CreateChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelMemberGrantRequest{
		ChannelId: ch.GetId(), MemberId: agentMember.GetId(), DeviceOwnerId: "alice",
		DeviceId: "dev_1", WorkingDirectory: "/repo/", Metadata: mustStruct(t, map[string]any{"reason": "login"}),
	}))
	if err != nil {
		t.Fatalf("CreateChannelMemberGrant: %v", err)
	}
	g1 := created.Msg.GetGrant()
	if g1.GetId() == "" || g1.GetChannelId() != ch.GetId() || g1.GetMemberId() != agentMember.GetId() ||
		g1.GetDeviceOwnerId() != "alice" || g1.GetDeviceId() != "dev_1" ||
		g1.GetWorkingDirectory() != "/repo" || g1.GetRequestedByMemberId() != aliceMember.GetId() ||
		g1.GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_PENDING ||
		g1.GetMetadata().AsMap()["reason"] != "login" {
		t.Fatalf("unexpected member grant: %v", g1)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelMemberGrantRequest{
			ChannelId: ch.GetId(), MemberId: agentMember.GetId(), DeviceOwnerId: "alice",
			DeviceId: "dev_2", WorkingDirectory: "/repo2",
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.CreateChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelMemberGrantRequest{
			ChannelId: ch.GetId(), MemberId: agentMember.GetId(), DeviceOwnerId: "carol",
			DeviceId: "dev_2", WorkingDirectory: "/repo2",
		}))
		return err
	}(), connect.CodeNotFound)
	bobCreated, err := bob.CreateChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelMemberGrantRequest{
		ChannelId: ch.GetId(), MemberId: agentMember2.GetId(), DeviceOwnerId: "bob",
		DeviceId: "dev_b", WorkingDirectory: "/bob",
	}))
	if err != nil || bobCreated.Msg.GetGrant().GetRequestedByMemberId() != bobMember.GetId() {
		t.Fatalf("bob CreateChannelMemberGrant = %v, %v", bobCreated, err)
	}
	g2 := bobCreated.Msg.GetGrant()
	if got, err := bob.GetChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.GetChannelMemberGrantRequest{
		ChannelId: ch.GetId(), Id: g1.GetId(),
	})); err != nil || got.Msg.GetGrant().GetId() != g1.GetId() {
		t.Fatalf("bob GetChannelMemberGrant = %v, %v", got, err)
	}
	requireCode(t, func() error {
		_, err := carol.GetChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.GetChannelMemberGrantRequest{
			ChannelId: ch.GetId(), Id: g1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.DecideChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelMemberGrantRequest{
			ChannelId: ch.GetId(), Id: g2.GetId(), Approved: true,
		}))
		return err
	}(), connect.CodePermissionDenied)
	decided, err := bob.DecideChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelMemberGrantRequest{
		ChannelId: ch.GetId(), Id: g2.GetId(), Approved: true,
	}))
	if err != nil || decided.Msg.GetGrant().GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_APPROVED ||
		decided.Msg.GetGrant().GetDecidedAt() == nil {
		t.Fatalf("bob DecideChannelMemberGrant = %v, %v", decided, err)
	}
	requireCode(t, func() error {
		_, err := bob.DecideChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelMemberGrantRequest{
			ChannelId: ch.GetId(), Id: g2.GetId(), Approved: false,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	approved, err := alice.DecideChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelMemberGrantRequest{
		ChannelId: ch.GetId(), Id: g1.GetId(), Approved: true,
	}))
	if err != nil || approved.Msg.GetGrant().GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_APPROVED {
		t.Fatalf("alice DecideChannelMemberGrant = %v, %v", approved, err)
	}
	requireCode(t, func() error {
		_, err := bob.RevokeChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelMemberGrantRequest{
			ChannelId: ch.GetId(), Id: g1.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	reason := conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_REVOKED_BY_OWNER
	revoked, err := alice.RevokeChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelMemberGrantRequest{
		ChannelId: ch.GetId(), Id: g1.GetId(), Reason: &reason,
	}))
	if err != nil || revoked.Msg.GetGrant().GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REVOKED ||
		revoked.Msg.GetGrant().GetRevokedAt() == nil ||
		revoked.Msg.GetGrant().GetRevokeReason() != conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_REVOKED_BY_OWNER {
		t.Fatalf("alice RevokeChannelMemberGrant = %v, %v", revoked, err)
	}
	if again, err := alice.RevokeChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelMemberGrantRequest{
		ChannelId: ch.GetId(), Id: g1.GetId(),
	})); err != nil || again.Msg.GetGrant().GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REVOKED {
		t.Fatalf("alice revoke member grant idempotent = %v, %v", again, err)
	}
	statusRevoked := conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REVOKED
	listed, err := bob.ListChannelMemberGrants(ctx, connect.NewRequest(&conversationv1.ListChannelMemberGrantsRequest{
		ChannelId: ch.GetId(), Status: &statusRevoked,
	}))
	if err != nil || listed.Msg.GetTotal() != 1 || listed.Msg.GetItems()[0].GetId() != g1.GetId() {
		t.Fatalf("ListChannelMemberGrants revoked = %v, %v", listed, err)
	}

	// ---- agent grant ----
	agentCreated, err := alice.CreateChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelAgentGrantRequest{
		ChannelId: ch.GetId(), MemberId: agentMember.GetId(), GranteeMemberId: strPtr(bobMember.GetId()),
		ThreadId: strPtr(thread.GetId()), Metadata: mustStruct(t, map[string]any{"cover": true}),
	}))
	if err != nil {
		t.Fatalf("CreateChannelAgentGrant: %v", err)
	}
	ag1 := agentCreated.Msg.GetGrant()
	if ag1.GetId() == "" || ag1.GetOwnerId() != "alice" || ag1.GetMemberId() != agentMember.GetId() ||
		ag1.GetGranteeMemberId() != bobMember.GetId() || ag1.GetThreadId() != thread.GetId() ||
		ag1.GetRequestedByMemberId() != aliceMember.GetId() ||
		ag1.GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_PENDING ||
		ag1.GetMetadata().AsMap()["cover"] != true {
		t.Fatalf("unexpected agent grant: %v", ag1)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelAgentGrantRequest{
			ChannelId: ch.GetId(), MemberId: agentMember.GetId(), GranteeMemberId: strPtr(bobMember.GetId()),
			ThreadId: strPtr(thread.GetId()),
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.CreateChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelAgentGrantRequest{
			ChannelId: ch.GetId(), MemberId: bobMember.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.DecideChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelAgentGrantRequest{
			ChannelId: ch.GetId(), Id: ag1.GetId(), Approved: true,
		}))
		return err
	}(), connect.CodePermissionDenied)
	agentApproved, err := alice.DecideChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelAgentGrantRequest{
		ChannelId: ch.GetId(), Id: ag1.GetId(), Approved: true,
	}))
	if err != nil || agentApproved.Msg.GetGrant().GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_APPROVED {
		t.Fatalf("DecideChannelAgentGrant = %v, %v", agentApproved, err)
	}
	requireCode(t, func() error {
		_, err := alice.DecideChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelAgentGrantRequest{
			ChannelId: ch.GetId(), Id: ag1.GetId(), Approved: false,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := bob.RevokeChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelAgentGrantRequest{
			ChannelId: ch.GetId(), Id: ag1.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	agentReason := conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_OWNER_LEFT
	agentRevoked, err := alice.RevokeChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelAgentGrantRequest{
		ChannelId: ch.GetId(), Id: ag1.GetId(), Reason: &agentReason,
	}))
	if err != nil || agentRevoked.Msg.GetGrant().GetStatus() != conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REVOKED ||
		agentRevoked.Msg.GetGrant().GetRevokedAt() == nil ||
		agentRevoked.Msg.GetGrant().GetRevokeReason() != conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_OWNER_LEFT {
		t.Fatalf("RevokeChannelAgentGrant = %v, %v", agentRevoked, err)
	}
	recreated, err := alice.CreateChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelAgentGrantRequest{
		ChannelId: ch.GetId(), MemberId: agentMember.GetId(), GranteeMemberId: strPtr(bobMember.GetId()),
		ThreadId: strPtr(thread.GetId()),
	}))
	if err != nil || recreated.Msg.GetGrant().GetId() == ag1.GetId() {
		t.Fatalf("recreate agent grant = %v, %v", recreated, err)
	}
	statusPending := conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_PENDING
	agentList, err := bob.ListChannelAgentGrants(ctx, connect.NewRequest(&conversationv1.ListChannelAgentGrantsRequest{
		ChannelId: ch.GetId(), Status: &statusPending,
	}))
	if err != nil || agentList.Msg.GetTotal() != 1 || agentList.Msg.GetItems()[0].GetId() != recreated.Msg.GetGrant().GetId() {
		t.Fatalf("ListChannelAgentGrants pending = %v, %v", agentList, err)
	}
}

func TestChannelOpsHandlerCredentialGrantsResolveRevokeExpiryAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertAgent(t, "agt_ops", "alice", nil, "private")
	insertAgent(t, "agt_ws", "alice", strPtr("ws1"), "public")
	ctx := channelOpsTestContext(t)
	chanAlice := startChannelServerForUser(t, testDB, "alice", "")
	alice := startChannelOpsServerForUser(t, testDB, "alice", "")
	bob := startChannelOpsServerForUser(t, testDB, "bob", "")
	carol := startChannelOpsServerForUser(t, testDB, "carol", "")
	wsAlice := startChannelOpsServerForUser(t, testDB, "alice", "ws1")
	wsBob := startChannelOpsServerForUser(t, testDB, "bob", "ws1")
	ch := createChannelForTest(t, chanAlice, &conversationv1.ChannelCreateInput{Title: "Creds"})
	addAPIOpsUserMember(t, chanAlice, ch.GetId(), "bob", conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER)
	msg := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "card"})

	onceResp, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ops", Key: "OPENAI_API_KEY", CredentialId: 42,
		Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_ONCE,
		ChannelId: strPtr(ch.GetId()), SourceMessageId: strPtr(msg.GetId()), RequesterId: strPtr("bob"),
		ContinueMessageId: strPtr(msg.GetId()),
	}))
	if err != nil {
		t.Fatalf("CreateChannelCredentialGrant once: %v", err)
	}
	once := onceResp.Msg.GetGrant()
	if once.GetId() == "" || once.GetGrantorId() != "alice" || once.WorkspaceId != nil ||
		once.GetAgentId() != "agt_ops" || once.GetKey() != "OPENAI_API_KEY" || once.GetCredentialId() != 42 ||
		once.GetScope() != conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_ONCE ||
		once.GetChannelId() != ch.GetId() || once.GetSourceMessageId() != msg.GetId() ||
		once.GetRequesterId() != "bob" || once.GetContinueMessageId() != msg.GetId() ||
		once.ExpiresAt != nil || once.GetUseCount() != 0 || once.GetExpired() {
		t.Fatalf("unexpected once grant: %v", once)
	}
	expires := time.Now().Add(time.Hour).Truncate(time.Second)
	channelResp, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ops", Key: "ANTHROPIC_API_KEY", CredentialId: 7,
		Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL,
		ChannelId: strPtr(ch.GetId()), ExpiresAt: timestamppb.New(expires),
	}))
	if err != nil {
		t.Fatalf("CreateChannelCredentialGrant channel: %v", err)
	}
	channelGrant := channelResp.Msg.GetGrant()
	if channelGrant.GetScope() != conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL ||
		channelGrant.ExpiresAt == nil || !channelGrant.ExpiresAt.AsTime().Equal(expires) || channelGrant.GetExpired() {
		t.Fatalf("unexpected channel grant: %v", channelGrant)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
			AgentId: "agt_ops", Key: "ANTHROPIC_API_KEY", CredentialId: 7,
			Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL,
			ChannelId: strPtr(ch.GetId()),
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
			AgentId: "agt_ops", Key: "K", CredentialId: 1,
			Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_ONCE,
			ExpiresAt: timestamppb.New(expires),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
			AgentId: "agt_missing", Key: "K", CredentialId: 1,
			Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
		}))
		return err
	}(), connect.CodeNotFound)

	if got, err := alice.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: once.GetId()})); err != nil || got.Msg.GetGrant().GetId() != once.GetId() {
		t.Fatalf("GetChannelCredentialGrant = %v, %v", got, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: once.GetId()}))
		return err
	}(), connect.CodeNotFound)
	resolved, err := alice.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{
		Id: channelGrant.GetId(), OperationId: strPtr("op_1"),
	}))
	if err != nil || resolved.Msg.GetGrant().GetUseCount() != 1 ||
		resolved.Msg.GetGrant().GetLastUsedBy() != "alice" ||
		resolved.Msg.GetGrant().GetLastOperationId() != "op_1" ||
		resolved.Msg.GetGrant().GetLastUsedAt() == nil {
		t.Fatalf("alice ResolveChannelCredentialGrant = %v, %v", resolved, err)
	}
	resolvedBob, err := bob.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{
		Id: channelGrant.GetId(), OperationId: strPtr("op_2"),
	}))
	if err != nil || resolvedBob.Msg.GetGrant().GetUseCount() != 2 ||
		resolvedBob.Msg.GetGrant().GetLastUsedBy() != "bob" ||
		resolvedBob.Msg.GetGrant().GetLastOperationId() != "op_2" {
		t.Fatalf("bob ResolveChannelCredentialGrant = %v, %v", resolvedBob, err)
	}
	requireCode(t, func() error {
		_, err := carol.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{
			Id: channelGrant.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	scopeChannel := conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL
	listed, err := alice.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{
		AgentId: strPtr("agt_ops"), Key: strPtr("ANTHROPIC_API_KEY"), Scope: &scopeChannel, ChannelId: strPtr(ch.GetId()),
	}))
	if err != nil || listed.Msg.GetTotal() != 1 || listed.Msg.GetItems()[0].GetId() != channelGrant.GetId() {
		t.Fatalf("ListChannelCredentialGrants filtered = %v, %v", listed, err)
	}
	if all, err := alice.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{})); err != nil || all.Msg.GetTotal() != 2 {
		t.Fatalf("ListChannelCredentialGrants all = %v, %v", all, err)
	}

	revokeReason := conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_CREDENTIAL_ROTATED
	revoked, err := alice.RevokeChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelCredentialGrantRequest{
		Id: channelGrant.GetId(), Reason: &revokeReason,
	}))
	if err != nil || revoked.Msg.GetGrant().GetRevokedAt() == nil ||
		revoked.Msg.GetGrant().GetRevokeReason() != conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_CREDENTIAL_ROTATED {
		t.Fatalf("RevokeChannelCredentialGrant = %v, %v", revoked, err)
	}
	requireCode(t, func() error {
		_, err := alice.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{
			Id: channelGrant.GetId(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if _, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ops", Key: "ANTHROPIC_API_KEY", CredentialId: 7,
		Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL,
		ChannelId: strPtr(ch.GetId()),
	})); err != nil {
		t.Fatalf("recreate after revoke: %v", err)
	}

	// Expiry through stored expires_at.
	expiringResp, err := alice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ops", Key: "EXPIRING", CredentialId: 9,
		Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL,
		ChannelId: strPtr(ch.GetId()), ExpiresAt: timestamppb.New(expires),
	}))
	if err != nil {
		t.Fatalf("create expiring grant: %v", err)
	}
	expiringID := expiringResp.Msg.GetGrant().GetId()
	execSQL(t, `UPDATE channel_credential_grants SET expires_at = now() - interval '1 minute' WHERE id = $1::uuid`, expiringID)
	expiredGet, err := alice.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: expiringID}))
	if err != nil || !expiredGet.Msg.GetGrant().GetExpired() {
		t.Fatalf("expired Get = %v, %v", expiredGet, err)
	}
	requireCode(t, func() error {
		_, err := alice.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{Id: expiringID}))
		return err
	}(), connect.CodeFailedPrecondition)
	activeList, err := alice.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{
		Key: strPtr("EXPIRING"),
	}))
	if err != nil || activeList.Msg.GetTotal() != 0 {
		t.Fatalf("ListChannelCredentialGrants excludes expired = %v, %v", activeList, err)
	}
	includeExpired := true
	expiredList, err := alice.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{
		Key: strPtr("EXPIRING"), IncludeExpired: &includeExpired,
	}))
	if err != nil || expiredList.Msg.GetTotal() != 1 || !expiredList.Msg.GetItems()[0].GetExpired() {
		t.Fatalf("ListChannelCredentialGrants includeExpired = %v, %v", expiredList, err)
	}

	// Workspace isolation.
	wsResp, err := wsAlice.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ws", Key: "WS_KEY", CredentialId: 11,
		Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
	}))
	if err != nil || wsResp.Msg.GetGrant().GetWorkspaceId() != "ws1" {
		t.Fatalf("wsAlice CreateChannelCredentialGrant = %v, %v", wsResp, err)
	}
	wsID := wsResp.Msg.GetGrant().GetId()
	requireCode(t, func() error {
		_, err := alice.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: wsID}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := wsBob.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: wsID}))
		return err
	}(), connect.CodeNotFound)
	if got, err := wsAlice.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: wsID})); err != nil || got.Msg.GetGrant().GetId() != wsID {
		t.Fatalf("wsAlice Get ws grant = %v, %v", got, err)
	}
}
