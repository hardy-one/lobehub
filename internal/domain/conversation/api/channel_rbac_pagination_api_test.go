package api_test

import (
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
)

func TestChannelHandlersWorkspaceMemberRoleGuards(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertWorkspaceMember(t, "ws1", "carol", "viewer")
	insertAgent(t, "agt_ws", "alice", strPtr("ws1"), "public")
	ctx := channelTestContext(t)

	aliceWS := startChannelServerForUser(t, testDB, "alice", "ws1")
	bobWS := startChannelServerForUser(t, testDB, "bob", "ws1")
	carolWS := startChannelServerForUser(t, testDB, "carol", "ws1")
	daveWS := startChannelServerForUser(t, testDB, "dave", "ws1")
	aliceOpsWS := startChannelOpsServerForUser(t, testDB, "alice", "ws1")
	carolOpsWS := startChannelOpsServerForUser(t, testDB, "carol", "ws1")
	daveOpsWS := startChannelOpsServerForUser(t, testDB, "dave", "ws1")

	// Non-workspace-member cannot create channels or sections and sees nothing.
	_, err := daveWS.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
		Input: &conversationv1.ChannelCreateInput{Title: "Nope"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if list, err := daveWS.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{})); err != nil || list.Msg.GetTotal() != 0 {
		t.Fatalf("dave ListChannels = %v, %v", list, err)
	}
	_, err = daveOpsWS.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{Name: "Nope"}))
	requireCode(t, err, connect.CodePermissionDenied)
	if sections, err := daveOpsWS.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{})); err != nil || sections.Msg.GetTotal() != 0 {
		t.Fatalf("dave ListChannelSections = %v, %v", sections, err)
	}

	ch := createChannelForTest(t, aliceWS, &conversationv1.ChannelCreateInput{Title: "Workspace"})
	_, err = aliceWS.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("bob"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	if err != nil {
		t.Fatalf("add bob: %v", err)
	}
	_, err = aliceWS.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("carol"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	if err != nil {
		t.Fatalf("add carol: %v", err)
	}
	_, err = aliceWS.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("dave"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace viewer can read but cannot write; member can write; non-member
	// is hidden for reads and denied for writes.
	if got, err := carolWS.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()})); err != nil || got.Msg.GetChannel().GetId() != ch.GetId() {
		t.Fatalf("carol viewer GetChannel = %v, %v", got, err)
	}
	_, err = carolWS.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
		ChannelId: ch.GetId(), Input: &conversationv1.ChannelMessageCreateInput{Content: "nope"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
		Id: ch.GetId(), Value: &conversationv1.ChannelUpdateValue{Title: strPtr("hacked")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolOpsWS.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{Name: "Viewer"}))
	requireCode(t, err, connect.CodePermissionDenied)

	if _, err := bobWS.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
		ChannelId: ch.GetId(), Input: &conversationv1.ChannelMessageCreateInput{Content: "hello"},
	})); err != nil {
		t.Fatalf("bob member CreateChannelMessage: %v", err)
	}
	_, err = daveWS.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = daveWS.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
		ChannelId: ch.GetId(), Input: &conversationv1.ChannelMessageCreateInput{Content: "nope"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Credential grant workspace RBAC/fence.
	grantResp, err := aliceOpsWS.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ws", Key: "WS_KEY", CredentialId: 1,
		Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
	}))
	if err != nil || grantResp.Msg.GetGrant().GetWorkspaceId() != "ws1" {
		t.Fatalf("alice CreateChannelCredentialGrant = %v, %v", grantResp, err)
	}
	_, err = carolOpsWS.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ws", Key: "VIEWER_KEY", CredentialId: 2,
		Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveOpsWS.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
		AgentId: "agt_ws", Key: "OUTSIDER", CredentialId: 3,
		Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	list, err := carolOpsWS.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{}))
	if err != nil || list.Msg.GetTotal() != 0 {
		t.Fatalf("carol ListChannelCredentialGrants = %v, %v", list, err)
	}
	list, err = daveOpsWS.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{}))
	if err != nil || list.Msg.GetTotal() != 0 {
		t.Fatalf("dave ListChannelCredentialGrants = %v, %v", list, err)
	}
}

func TestChannelOpsHandlersSectionsAndMessageFilesPagination(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	for _, id := range []string{"page_f1", "page_f2", "page_f3"} {
		insertAPIOpsFile(t, id, "alice", nil, id+".pdf")
	}
	ctx := channelOpsTestContext(t)
	chanAlice := startChannelServerForUser(t, testDB, "alice", "")
	alice := startChannelOpsServerForUser(t, testDB, "alice", "")
	bob := startChannelOpsServerForUser(t, testDB, "bob", "")
	carol := startChannelOpsServerForUser(t, testDB, "carol", "")
	ch := createChannelForTest(t, chanAlice, &conversationv1.ChannelCreateInput{Title: "Paging"})
	addAPIOpsUserMember(t, chanAlice, ch.GetId(), "bob", conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER)
	msg := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "paged"})

	// Sections: create 3, paginate, validate params.
	var sectionIDs []string
	for _, name := range []string{"One", "Two", "Three"} {
		resp, err := alice.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{
			Name: name, Sort: int32Ptr(int32(len(sectionIDs))),
		}))
		if err != nil {
			t.Fatalf("CreateChannelSection %s: %v", name, err)
		}
		sectionIDs = append(sectionIDs, resp.Msg.GetSection().GetId())
	}
	page0, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{
		Current: int32Ptr(0), PageSize: int32Ptr(2),
	}))
	if err != nil || page0.Msg.GetTotal() != 3 || len(page0.Msg.GetItems()) != 2 ||
		page0.Msg.GetItems()[0].GetId() != sectionIDs[0] || page0.Msg.GetItems()[1].GetId() != sectionIDs[1] {
		t.Fatalf("ListChannelSections page 0 = %v, %v", page0, err)
	}
	page1, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{
		Current: int32Ptr(1), PageSize: int32Ptr(2),
	}))
	if err != nil || page1.Msg.GetTotal() != 3 || len(page1.Msg.GetItems()) != 1 || page1.Msg.GetItems()[0].GetId() != sectionIDs[2] {
		t.Fatalf("ListChannelSections page 1 = %v, %v", page1, err)
	}
	requireCode(t, func() error {
		_, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{PageSize: int32Ptr(0)}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{Current: int32Ptr(-1)}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{PageSize: int32Ptr(101)}))
		return err
	}(), connect.CodeInvalidArgument)

	// Message files: attach 3, paginate, validate params and non-member isolation.
	for i, fileID := range []string{"page_f1", "page_f2", "page_f3"} {
		if _, err := alice.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
			ChannelId: ch.GetId(), MessageId: msg.GetId(), FileId: fileID, SortOrder: int32Ptr(int32(i)),
		})); err != nil {
			t.Fatalf("attach %s: %v", fileID, err)
		}
	}
	filesPage0, err := bob.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
		ChannelId: ch.GetId(), MessageId: msg.GetId(), Current: int32Ptr(0), PageSize: int32Ptr(2),
	}))
	if err != nil || filesPage0.Msg.GetTotal() != 3 || len(filesPage0.Msg.GetItems()) != 2 ||
		filesPage0.Msg.GetItems()[0].GetFileId() != "page_f1" || filesPage0.Msg.GetItems()[1].GetFileId() != "page_f2" {
		t.Fatalf("ListChannelMessageFiles page 0 = %v, %v", filesPage0, err)
	}
	filesPage1, err := bob.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
		ChannelId: ch.GetId(), MessageId: msg.GetId(), Current: int32Ptr(1), PageSize: int32Ptr(2),
	}))
	if err != nil || filesPage1.Msg.GetTotal() != 3 || len(filesPage1.Msg.GetItems()) != 1 || filesPage1.Msg.GetItems()[0].GetFileId() != "page_f3" {
		t.Fatalf("ListChannelMessageFiles page 1 = %v, %v", filesPage1, err)
	}
	defaultPage, err := bob.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
		ChannelId: ch.GetId(), MessageId: msg.GetId(),
	}))
	if err != nil || defaultPage.Msg.GetTotal() != 3 || len(defaultPage.Msg.GetItems()) != 3 {
		t.Fatalf("ListChannelMessageFiles default = %v, %v", defaultPage, err)
	}
	requireCode(t, func() error {
		_, err := bob.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
			ChannelId: ch.GetId(), MessageId: msg.GetId(), PageSize: int32Ptr(0),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := carol.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
			ChannelId: ch.GetId(), MessageId: msg.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	var _ conversationv1connect.ChannelOpsServiceClient = alice
}
