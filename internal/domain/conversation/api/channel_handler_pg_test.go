package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
)

func mustChannelMemberRole(value conversationv1.ChannelMemberRole) *conversationv1.ChannelMemberRole {
	return &value
}

func mustActorType(value conversationv1.ChannelMemberActorType) *conversationv1.ChannelMemberActorType {
	return &value
}

func listChannelMembersForTest(t *testing.T, client conversationv1connect.ChannelServiceClient, channelID string) []*conversationv1.ChannelMember {
	t.Helper()
	resp, err := client.ListChannelMembers(channelTestContext(t), connect.NewRequest(&conversationv1.ListChannelMembersRequest{ChannelId: channelID}))
	if err != nil {
		t.Fatalf("ListChannelMembers: %v", err)
	}
	return resp.Msg.GetItems()
}

func memberByUserForTest(t *testing.T, client conversationv1connect.ChannelServiceClient, channelID, userID string) *conversationv1.ChannelMember {
	t.Helper()
	for _, item := range listChannelMembersForTest(t, client, channelID) {
		if item.GetUserId() == userID {
			return item
		}
	}
	t.Fatalf("member for user %s not found", userID)
	return nil
}

func createChannelMessageForTest(
	t *testing.T,
	client conversationv1connect.ChannelServiceClient,
	channelID string,
	input *conversationv1.ChannelMessageCreateInput,
) *conversationv1.ChannelMessage {
	t.Helper()
	resp, err := client.CreateChannelMessage(channelTestContext(t), connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
		ChannelId: channelID, Input: input,
	}))
	if err != nil {
		t.Fatalf("CreateChannelMessage: %v", err)
	}
	if resp.Msg.Message == nil {
		t.Fatal("CreateChannelMessage returned nil message")
	}
	return resp.Msg.Message
}

func TestChannelHandlerCRUDMembersScopeAndForbiddenHeaders(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertWorkspaceMember(t, "ws2", "alice", "owner")
	insertAgent(t, "agt_personal", "alice", nil, "private")
	ctx := channelTestContext(t)

	alice := startChannelServerForUser(t, testDB, "alice", "")
	bob := startChannelServerForUser(t, testDB, "bob", "")
	carol := startChannelServerForUser(t, testDB, "carol", "")
	wsAlice := startChannelServerForUser(t, testDB, "alice", "ws1")
	ws2Alice := startChannelServerForUser(t, testDB, "alice", "ws2")
	wsBob := startChannelServerForUser(t, testDB, "bob", "ws1")

	ch := createChannelForTest(t, alice, &conversationv1.ChannelCreateInput{
		Title:      " General ",
		Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC),
		Metadata:   mustStruct(t, map[string]any{"topic": "ops"}),
		Config:     mustStruct(t, map[string]any{"wake": map[string]any{"mode": "auto"}}),
		Avatar:     strPtr("https://example.test/avatar.png"),
	})
	if !strings.HasPrefix(ch.GetId(), "chn_") || ch.GetTitle() != "General" ||
		ch.GetStatus() != conversationv1.ChannelStatus_CHANNEL_STATUS_ACTIVE ||
		ch.GetVisibility() != conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC ||
		ch.GetUserId() != "alice" || ch.GetWorkspaceId() != "" || ch.GetSequence() != 0 ||
		ch.GetVersion() != 0 || ch.GetMetadata().AsMap()["topic"] != "ops" ||
		ch.GetConfig() == nil || ch.GetAvatar() == "" {
		t.Fatalf("unexpected created channel: %v", ch)
	}
	owner := memberByUserForTest(t, alice, ch.GetId(), "alice")
	if owner.GetRole() != conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_OWNER ||
		owner.GetActorType() != conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER ||
		owner.GetStatus() != conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_ACTIVE {
		t.Fatalf("unexpected owner member: %v", owner)
	}

	// Non-members cannot see the channel, even with forged identity headers.
	requireCode(t, func() error {
		_, err := bob.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	forgedCarol := startChannelServerForUser(t, testDB, "carol", "",
		withRequestHeaders(map[string]string{"X-User-Id": "alice", "X-Workspace-Id": "ws1"}))
	requireCode(t, func() error {
		_, err := forgedCarol.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	forgedList, err := forgedCarol.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{}))
	if err != nil || forgedList.Msg.GetTotal() != 0 {
		t.Fatalf("forged headers list channels = %v, %v", forgedList, err)
	}
	// Bob gets NotFound on member-list and message mutations before joining.
	requireCode(t, func() error {
		_, err := bob.ListChannelMembers(ctx, connect.NewRequest(&conversationv1.ListChannelMembersRequest{ChannelId: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
			ChannelId: ch.GetId(), Input: &conversationv1.ChannelMessageCreateInput{Content: "x"},
		}))
		return err
	}(), connect.CodeNotFound)

	// Add Bob as member; duplicate conflicts; Carol added as owner then leaves.
	addResp, err := alice.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("bob"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	if err != nil || addResp.Msg.Member.GetUserId() != "bob" || addResp.Msg.Member.GetRole() != conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER {
		t.Fatalf("AddChannelMember bob = %v, %v", addResp, err)
	}
	bobMemberID := addResp.Msg.Member.GetId()
	requireAlreadyExists(t, func() error {
		_, err := alice.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
			ChannelId: ch.GetId(),
			ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
			UserId:    strPtr("bob"),
			Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
		}))
		return err
	})
	gotMember, err := bob.GetChannelMember(ctx, connect.NewRequest(&conversationv1.GetChannelMemberRequest{
		ChannelId: ch.GetId(), MemberId: bobMemberID,
	}))
	if err != nil || gotMember.Msg.Member.GetId() != bobMemberID {
		t.Fatalf("GetChannelMember = %v, %v", gotMember, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetChannelMember(ctx, connect.NewRequest(&conversationv1.GetChannelMemberRequest{
			ChannelId: ch.GetId(), MemberId: "00000000-0000-0000-0000-000000000000",
		}))
		return err
	}(), connect.CodeNotFound)
	// Owner can let Carol join as a second owner and Bob cannot remove her.
	carolOwnerResp, err := alice.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("carol"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_OWNER),
	}))
	if err != nil || carolOwnerResp.Msg.Member.GetRole() != conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_OWNER {
		t.Fatalf("add carol owner = %v, %v", carolOwnerResp, err)
	}
	carolMemberID := carolOwnerResp.Msg.Member.GetId()

	// Member self-service fields vs admin-only fields.
	bobNick := "Bobby"
	selfResp, err := bob.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
		ChannelId: ch.GetId(), MemberId: bobMemberID,
		Value: &conversationv1.ChannelMemberUpdateValue{
			Nickname: &conversationv1.NullableString{Value: &bobNick},
			Pinned:   &conversationv1.NullableBool{Value: boolPtr(true)},
			Hidden:   &conversationv1.NullableBool{Value: boolPtr(false)},
			LastReadSequence: &conversationv1.NullableInt32{
				Value: int32Ptr(4),
			},
			Metadata: nullableStructValue(t, map[string]any{"notificationsMuted": true}),
		},
	}))
	if err != nil || selfResp.Msg.Member.GetNickname() != "Bobby" || !selfResp.Msg.Member.GetPinned() ||
		selfResp.Msg.Member.GetLastReadSequence() != 4 || selfResp.Msg.Member.GetMetadata().AsMap()["notificationsMuted"] != true {
		t.Fatalf("UpdateChannelMember self = %v, %v", selfResp, err)
	}
	requireCode(t, func() error {
		_, err := bob.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
			Id: ch.GetId(), Value: &conversationv1.ChannelUpdateValue{Title: strPtr("Hacked")},
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := bob.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
			ChannelId: ch.GetId(), MemberId: bobMemberID,
			Value: &conversationv1.ChannelMemberUpdateValue{
				Role: &conversationv1.NullableChannelMemberRole{Value: mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_ADMIN)},
			},
		}))
		return err
	}(), connect.CodePermissionDenied)
	// Alice promotes Bob to admin; Bob may update the channel but not touch owners.
	_, err = alice.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
		ChannelId: ch.GetId(), MemberId: bobMemberID,
		Value: &conversationv1.ChannelMemberUpdateValue{
			Role: &conversationv1.NullableChannelMemberRole{Value: mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_ADMIN)},
		},
	}))
	if err != nil {
		t.Fatalf("promote bob admin: %v", err)
	}
	renameResp, err := bob.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
		Id: ch.GetId(),
		Value: &conversationv1.ChannelUpdateValue{
			Title:    strPtr("Renamed"),
			Metadata: nullableStructValue(t, map[string]any{"renamed": true}),
			Avatar:   &conversationv1.NullableString{},
		},
	}))
	if err != nil || renameResp.Msg.Channel.GetTitle() != "Renamed" || renameResp.Msg.Channel.GetAvatar() != "" ||
		renameResp.Msg.Channel.GetMetadata().AsMap()["renamed"] != true {
		t.Fatalf("admin UpdateChannel = %v, %v", renameResp, err)
	}
	requireCode(t, func() error {
		_, err := bob.RemoveChannelMember(ctx, connect.NewRequest(&conversationv1.RemoveChannelMemberRequest{
			ChannelId: ch.GetId(), MemberId: carolMemberID,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := bob.RemoveChannelMember(ctx, connect.NewRequest(&conversationv1.RemoveChannelMemberRequest{
			ChannelId: ch.GetId(), MemberId: owner.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)

	// Carol (owner) may leave because another active owner remains; re-add
	// reactivates the same row.
	leftResp, err := carol.RemoveChannelMember(ctx, connect.NewRequest(&conversationv1.RemoveChannelMemberRequest{
		ChannelId: ch.GetId(), MemberId: carolMemberID,
	}))
	if err != nil || leftResp.Msg.GetRemoved() != 1 {
		t.Fatalf("carol leave = %v, %v", leftResp, err)
	}
	requireCode(t, func() error {
		_, err := carol.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	reAdd, err := alice.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("carol"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	if err != nil || reAdd.Msg.Member.GetId() != carolMemberID ||
		reAdd.Msg.Member.GetStatus() != conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_ACTIVE {
		t.Fatalf("reactivate carol = %v, %v", reAdd, err)
	}
	memberFilters, err := bob.ListChannelMembers(ctx, connect.NewRequest(&conversationv1.ListChannelMembersRequest{
		ChannelId: ch.GetId(),
		ActorType: mustActorType(conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_ADMIN),
		Status:    statusPtr(conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_ACTIVE),
	}))
	if err != nil || memberFilters.Msg.GetTotal() != 1 || memberFilters.Msg.Items[0].GetId() != bobMemberID {
		t.Fatalf("filtered members = %v, %v", memberFilters, err)
	}

	// Direct channel constraints and missing references.
	direct := createChannelForTest(t, alice, &conversationv1.ChannelCreateInput{
		Title:      "Direct",
		AgentId:    strPtr("agt_personal"),
		Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PRIVATE),
	})
	if direct.GetAgentId() != "agt_personal" {
		t.Fatalf("direct channel: %v", direct)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
			Input: &conversationv1.ChannelCreateInput{
				Title: "Direct 2", AgentId: strPtr("agt_personal"),
			},
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
			Input: &conversationv1.ChannelCreateInput{
				Title: "Direct public", AgentId: strPtr("agt_personal"),
				Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC),
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
			Input: &conversationv1.ChannelCreateInput{
				Title: "Direct missing", AgentId: strPtr("agt_missing"),
			},
		}))
		return err
	}(), connect.CodeNotFound)
	publicCh := createChannelForTest(t, alice, &conversationv1.ChannelCreateInput{
		Title:      "Public",
		Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC),
	})
	requireCode(t, func() error {
		_, err := alice.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
			Id: publicCh.GetId(),
			Value: &conversationv1.ChannelUpdateValue{
				AgentId: &conversationv1.NullableString{Value: strPtr("agt_personal")},
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Filters, pagination and archive state.
	listResp, err := alice.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{
		Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC),
		Status:     mustStatus(conversationv1.ChannelStatus_CHANNEL_STATUS_ACTIVE),
		MemberRole: mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_OWNER),
	}))
	if err != nil || listResp.Msg.GetTotal() != 2 {
		t.Fatalf("ListChannels filtered = %v, %v", listResp, err)
	}
	seenCh := false
	for _, item := range listResp.Msg.Items {
		if item.GetId() == ch.GetId() {
			seenCh = true
		}
	}
	if !seenCh {
		t.Fatalf("ListChannels filtered missing channel %s", ch.GetId())
	}
	allResp, err := alice.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{}))
	if err != nil || allResp.Msg.GetTotal() < 3 {
		t.Fatalf("ListChannels all = %v, %v", allResp, err)
	}
	pageResp, err := alice.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{
		Current: int32Ptr(1), PageSize: int32Ptr(1),
	}))
	if err != nil || len(pageResp.Msg.Items) != 1 || pageResp.Msg.GetTotal() != allResp.Msg.GetTotal() {
		t.Fatalf("ListChannels page = %v, %v", pageResp, err)
	}
	archiveResp, err := alice.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
		Id: ch.GetId(), Value: &conversationv1.ChannelUpdateValue{Status: nullableChannelStatusPtr(channelStatusArchived())},
	}))
	if err != nil || archiveResp.Msg.Channel.GetStatus() != conversationv1.ChannelStatus_CHANNEL_STATUS_ARCHIVED {
		t.Fatalf("archive channel = %v, %v", archiveResp, err)
	}
	requireCode(t, func() error {
		_, err := alice.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
			ChannelId: ch.GetId(), Input: &conversationv1.ChannelMessageCreateInput{Content: "blocked"},
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	_, err = alice.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
		Id: ch.GetId(), Value: &conversationv1.ChannelUpdateValue{Status: nullableChannelStatusPtr(channelStatusActive())},
	}))
	if err != nil {
		t.Fatalf("unarchive channel: %v", err)
	}

	// Soft delete, restore and owner-only purge.
	requireCode(t, func() error {
		_, err := bob.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodePermissionDenied)
	delResp, err := alice.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{Id: ch.GetId()}))
	if err != nil || delResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteChannel = %v, %v", delResp, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.RestoreChannel(ctx, connect.NewRequest(&conversationv1.RestoreChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodePermissionDenied)
	restored, err := alice.RestoreChannel(ctx, connect.NewRequest(&conversationv1.RestoreChannelRequest{Id: ch.GetId()}))
	if err != nil || restored.Msg.Channel.GetId() != ch.GetId() || restored.Msg.Channel.GetDeletedAt() != nil {
		t.Fatalf("RestoreChannel = %v, %v", restored, err)
	}
	requireCode(t, func() error {
		_, err := bob.PurgeChannel(ctx, connect.NewRequest(&conversationv1.PurgeChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodePermissionDenied)
	purgeResp, err := alice.PurgeChannel(ctx, connect.NewRequest(&conversationv1.PurgeChannelRequest{Id: ch.GetId()}))
	if err != nil || purgeResp.Msg.GetDeleted() != 1 {
		t.Fatalf("PurgeChannel = %v, %v", purgeResp, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)

	// Workspace scope isolation.
	wsChannel := createChannelForTest(t, wsAlice, &conversationv1.ChannelCreateInput{Title: "WS"})
	if wsChannel.GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace channel: %v", wsChannel)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: wsChannel.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := ws2Alice.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: wsChannel.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := wsBob.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: wsChannel.GetId()}))
		return err
	}(), connect.CodeNotFound)
	wsList, err := wsAlice.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{}))
	if err != nil || wsList.Msg.GetTotal() != 1 || wsList.Msg.Items[0].GetId() != wsChannel.GetId() {
		t.Fatalf("ws ListChannels = %v, %v", wsList, err)
	}
	_, err = wsAlice.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: wsChannel.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("bob"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	if err != nil {
		t.Fatalf("ws add bob: %v", err)
	}
	if _, err := wsBob.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: wsChannel.GetId()})); err != nil {
		t.Fatalf("ws bob GetChannel: %v", err)
	}
	requireCode(t, func() error {
		_, err := bob.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: wsChannel.GetId()}))
		return err
	}(), connect.CodeNotFound)
}

func mustVisibility(value conversationv1.ChannelVisibility) *conversationv1.ChannelVisibility {
	return &value
}

func mustStatus(value conversationv1.ChannelStatus) *conversationv1.ChannelStatus {
	return &value
}

func channelStatusActive() conversationv1.ChannelStatus {
	return conversationv1.ChannelStatus_CHANNEL_STATUS_ACTIVE
}

func channelStatusArchived() conversationv1.ChannelStatus {
	return conversationv1.ChannelStatus_CHANNEL_STATUS_ARCHIVED
}

func statusPtr(value conversationv1.ChannelMemberStatus) *conversationv1.ChannelMemberStatus {
	return &value
}

func nullableChannelStatusPtr(value conversationv1.ChannelStatus) *conversationv1.NullableChannelStatus {
	return &conversationv1.NullableChannelStatus{Value: &value}
}

func requireAlreadyExists(t *testing.T, call func() error) {
	t.Helper()
	requireCode(t, call(), connect.CodeAlreadyExists)
}

func TestChannelHandlerMessagesThreadsReactionsPinsFavoritesCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := channelTestContext(t)
	alice := startChannelServerForUser(t, testDB, "alice", "")
	bob := startChannelServerForUser(t, testDB, "bob", "")

	ch := createChannelForTest(t, alice, &conversationv1.ChannelCreateInput{Title: "Chat"})
	_, err := alice.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: ch.GetId(),
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr("bob"),
		Role:      mustChannelMemberRole(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
	}))
	if err != nil {
		t.Fatalf("AddChannelMember: %v", err)
	}
	aliceMember := memberByUserForTest(t, alice, ch.GetId(), "alice")
	bobMember := memberByUserForTest(t, alice, ch.GetId(), "bob")

	m1 := createChannelMessageForTest(t, alice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{
		Content:            "hello",
		Mentions:           []string{bobMember.GetId()},
		RequestKey:         strPtr("rk-1"),
		RoutingStatus:      routingStatusPtr(conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_DIRECTED),
		RecipientMemberIds: []string{bobMember.GetId()},
		Metadata:           mustStruct(t, map[string]any{"card": "welcome"}),
	})
	if m1.GetSequence() != 1 || m1.GetUserId() != "alice" || m1.GetKind() != conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_TEXT ||
		m1.GetRoutingStatus() != conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_DIRECTED ||
		m1.GetRequestKey() != "rk-1" || len(m1.GetMentions()) != 1 || m1.GetVersion() <= 0 ||
		m1.GetMetadata().AsMap()["card"] != "welcome" {
		t.Fatalf("unexpected m1: %v", m1)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
			ChannelId: ch.GetId(), Input: &conversationv1.ChannelMessageCreateInput{Content: "dup", RequestKey: strPtr("rk-1")},
		}))
		return err
	})
	m2 := createChannelMessageForTest(t, bob, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "second"})
	if m2.GetSequence() != 2 || m2.GetUserId() != "bob" || m2.GetRequestKey() == "" || m2.GetRoutingStatus() != conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_PENDING {
		t.Fatalf("unexpected m2: %v", m2)
	}

	// Ownership: author or channel owner/admin only.
	requireCode(t, func() error {
		_, err := bob.UpdateChannelMessage(ctx, connect.NewRequest(&conversationv1.UpdateChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
			Value: &conversationv1.ChannelMessageUpdateValue{
				Content: &conversationv1.NullableString{Value: strPtr("hacked")},
			},
		}))
		return err
	}(), connect.CodePermissionDenied)
	bobEdit, err := bob.UpdateChannelMessage(ctx, connect.NewRequest(&conversationv1.UpdateChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m2.GetId(),
		Value: &conversationv1.ChannelMessageUpdateValue{
			Content: &conversationv1.NullableString{Value: strPtr("second edited")},
		},
	}))
	if err != nil || bobEdit.Msg.Message.GetContent() != "second edited" {
		t.Fatalf("bob edit own = %v, %v", bobEdit, err)
	}
	moderated, err := alice.UpdateChannelMessage(ctx, connect.NewRequest(&conversationv1.UpdateChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m2.GetId(),
		Value: &conversationv1.ChannelMessageUpdateValue{
			Content: &conversationv1.NullableString{Value: strPtr("moderated")},
			Kind:    &conversationv1.NullableChannelMessageKind{Value: kindPtr(conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_ASK)},
		},
	}))
	if err != nil || moderated.Msg.Message.GetKind() != conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_ASK {
		t.Fatalf("owner edit = %v, %v", moderated, err)
	}
	gotMsg, err := bob.GetChannelMessage(ctx, connect.NewRequest(&conversationv1.GetChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	}))
	if err != nil || gotMsg.Msg.Message.GetId() != m1.GetId() {
		t.Fatalf("GetChannelMessage = %v, %v", gotMsg, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetChannelMessage(ctx, connect.NewRequest(&conversationv1.GetChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: "00000000-0000-0000-0000-000000000000",
		}))
		return err
	}(), connect.CodeNotFound)

	listResp, err := alice.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
		ChannelId: ch.GetId(), ThreadId: strPtr(""),
	}))
	if err != nil || listResp.Msg.GetTotal() != 2 || len(listResp.Msg.Items) != 2 ||
		listResp.Msg.Items[0].GetId() != m2.GetId() || listResp.Msg.Items[1].GetId() != m1.GetId() {
		t.Fatalf("ListChannelMessages = %v, %v", listResp, err)
	}
	beforeResp, err := alice.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
		ChannelId: ch.GetId(), BeforeSequence: int32Ptr(2),
	}))
	if err != nil || beforeResp.Msg.GetTotal() != 1 || beforeResp.Msg.Items[0].GetId() != m1.GetId() {
		t.Fatalf("ListChannelMessages before = %v, %v", beforeResp, err)
	}
	limitResp, err := alice.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
		ChannelId: ch.GetId(), Limit: int32Ptr(1),
	}))
	if err != nil || limitResp.Msg.GetTotal() != 2 || len(limitResp.Msg.Items) != 1 {
		t.Fatalf("ListChannelMessages limit = %v, %v", limitResp, err)
	}
	userResp, err := alice.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
		ChannelId: ch.GetId(), UserId: strPtr("bob"),
	}))
	if err != nil || userResp.Msg.GetTotal() != 1 || userResp.Msg.Items[0].GetId() != m2.GetId() {
		t.Fatalf("ListChannelMessages user = %v, %v", userResp, err)
	}
	requireCode(t, func() error {
		_, err := alice.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
			ChannelId: ch.GetId(), Limit: int32Ptr(201),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Threads.
	threadResp, err := alice.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
		ChannelId: ch.GetId(),
		Input: &conversationv1.ChannelThreadCreateInput{
			RootMessageId:     m1.GetId(),
			FollowerMemberIds: []string{bobMember.GetId()},
			Metadata:          mustStruct(t, map[string]any{"title": "topic"}),
		},
	}))
	if err != nil {
		t.Fatalf("CreateChannelThread: %v", err)
	}
	thread := threadResp.Msg.Thread
	if !strings.HasPrefix(thread.GetId(), "cht_") || thread.GetRootSequence() != 1 ||
		thread.GetStatus() != conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ACTIVE ||
		thread.GetCreatedByUserId() != "alice" || len(thread.GetFollowerMemberIds()) != 1 {
		t.Fatalf("unexpected thread: %v", thread)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
			ChannelId: ch.GetId(), Input: &conversationv1.ChannelThreadCreateInput{RootMessageId: m1.GetId()},
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
			ChannelId: ch.GetId(), Input: &conversationv1.ChannelThreadCreateInput{RootMessageId: "00000000-0000-0000-0000-000000000000"},
		}))
		return err
	}(), connect.CodeNotFound)
	threadMsg := createChannelMessageForTest(t, alice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{
		ThreadId: strPtr(thread.GetId()), Content: "thread reply",
	})
	if threadMsg.GetSequence() != 3 || threadMsg.GetThreadId() != thread.GetId() {
		t.Fatalf("thread message: %v", threadMsg)
	}
	requireCode(t, func() error {
		_, err := bob.UpdateChannelThread(ctx, connect.NewRequest(&conversationv1.UpdateChannelThreadRequest{
			ChannelId: ch.GetId(), ThreadId: thread.GetId(),
			Value: &conversationv1.ChannelThreadUpdateValue{
				Status: &conversationv1.NullableChannelThreadStatus{Value: channelThreadStatusPtr(conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ARCHIVED)},
			},
		}))
		return err
	}(), connect.CodePermissionDenied)
	_, err = alice.UpdateChannelThread(ctx, connect.NewRequest(&conversationv1.UpdateChannelThreadRequest{
		ChannelId: ch.GetId(), ThreadId: thread.GetId(),
		Value: &conversationv1.ChannelThreadUpdateValue{
			Status: &conversationv1.NullableChannelThreadStatus{Value: channelThreadStatusPtr(conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ARCHIVED)},
		},
	}))
	if err != nil {
		t.Fatalf("archive thread: %v", err)
	}
	requireCode(t, func() error {
		_, err := alice.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
			ChannelId: ch.GetId(),
			Input:     &conversationv1.ChannelMessageCreateInput{ThreadId: strPtr(thread.GetId()), Content: "archived"},
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	_, err = alice.UpdateChannelThread(ctx, connect.NewRequest(&conversationv1.UpdateChannelThreadRequest{
		ChannelId: ch.GetId(), ThreadId: thread.GetId(),
		Value: &conversationv1.ChannelThreadUpdateValue{
			Status: &conversationv1.NullableChannelThreadStatus{Value: channelThreadStatusPtr(conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ACTIVE)},
		},
	}))
	if err != nil {
		t.Fatalf("unarchive thread: %v", err)
	}
	threadList, err := alice.ListChannelThreads(ctx, connect.NewRequest(&conversationv1.ListChannelThreadsRequest{ChannelId: ch.GetId()}))
	if err != nil || threadList.Msg.GetTotal() != 1 || threadList.Msg.Items[0].GetId() != thread.GetId() {
		t.Fatalf("ListChannelThreads = %v, %v", threadList, err)
	}
	requireCode(t, func() error {
		_, err := bob.DeleteChannelThread(ctx, connect.NewRequest(&conversationv1.DeleteChannelThreadRequest{
			ChannelId: ch.GetId(), ThreadId: thread.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	delThread, err := alice.DeleteChannelThread(ctx, connect.NewRequest(&conversationv1.DeleteChannelThreadRequest{
		ChannelId: ch.GetId(), ThreadId: thread.GetId(),
	}))
	if err != nil || delThread.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteChannelThread = %v, %v", delThread, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannelThread(ctx, connect.NewRequest(&conversationv1.GetChannelThreadRequest{
			ChannelId: ch.GetId(), ThreadId: thread.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	// Reactions.
	reaction, err := alice.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(), Emoji: "👍",
	}))
	if err != nil || reaction.Msg.Reaction.GetMemberId() != aliceMember.GetId() || reaction.Msg.Reaction.GetEmoji() != "👍" {
		t.Fatalf("AddChannelMessageReaction = %v, %v", reaction, err)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(), Emoji: "👍",
		}))
		return err
	})
	if _, err := bob.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(), Emoji: "❤️",
	})); err != nil {
		t.Fatalf("bob reaction: %v", err)
	}
	reactions, err := alice.ListChannelMessageReactions(ctx, connect.NewRequest(&conversationv1.ListChannelMessageReactionsRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	}))
	if err != nil || len(reactions.Msg.GetItems()) != 2 {
		t.Fatalf("ListChannelMessageReactions = %v, %v", reactions, err)
	}
	removedReaction, err := alice.RemoveChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.RemoveChannelMessageReactionRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(), Emoji: "👍",
	}))
	if err != nil || removedReaction.Msg.GetDeleted() != 1 {
		t.Fatalf("RemoveChannelMessageReaction = %v, %v", removedReaction, err)
	}
	requireCode(t, func() error {
		_, err := alice.RemoveChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.RemoveChannelMessageReactionRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(), Emoji: "👍",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
			ChannelId: ch.GetId(), MessageId: "00000000-0000-0000-0000-000000000000", Emoji: "👍",
		}))
		return err
	}(), connect.CodeNotFound)

	// Pins: limit 5, one per main-timeline message, duplicate conflict.
	mainMsgs := []*conversationv1.ChannelMessage{m1}
	for i := 0; i < 4; i++ {
		mainMsgs = append(mainMsgs, createChannelMessageForTest(t, alice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{
			Content: "main", RequestKey: strPtr("main-" + string(rune('a'+i))),
		}))
	}
	for _, msg := range mainMsgs {
		pin, pinErr := alice.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: msg.GetId(),
		}))
		if pinErr != nil || pin.Msg.Pin.GetMessageId() != msg.GetId() || pin.Msg.Pin.GetPinnedByMemberId() != aliceMember.GetId() {
			t.Fatalf("PinChannelMessage %s = %v, %v", msg.GetId(), pin, pinErr)
		}
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: threadMsg.GetId(),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	extra := createChannelMessageForTest(t, alice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "extra"})
	requireCode(t, func() error {
		_, err := alice.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: extra.GetId(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	pinsResp, err := alice.ListChannelMessagePins(ctx, connect.NewRequest(&conversationv1.ListChannelMessagePinsRequest{ChannelId: ch.GetId()}))
	if err != nil || len(pinsResp.Msg.GetItems()) != 5 {
		t.Fatalf("ListChannelMessagePins = %v, %v", pinsResp, err)
	}
	unpinResp, err := alice.UnpinChannelMessage(ctx, connect.NewRequest(&conversationv1.UnpinChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	}))
	if err != nil || unpinResp.Msg.GetDeleted() != 1 {
		t.Fatalf("UnpinChannelMessage = %v, %v", unpinResp, err)
	}
	requireCode(t, func() error {
		_, err := alice.UnpinChannelMessage(ctx, connect.NewRequest(&conversationv1.UnpinChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	// Favorites are user-scoped and survive channel/message purge.
	favResp, err := alice.FavoriteChannelMessage(ctx, connect.NewRequest(&conversationv1.FavoriteChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	}))
	if err != nil || favResp.Msg.Favorite.GetUserId() != "alice" ||
		favResp.Msg.Favorite.GetMessageId() != m1.GetId() ||
		favResp.Msg.Favorite.Snapshot.AsMap()["channelTitle"] != "Chat" ||
		favResp.Msg.Favorite.Snapshot.AsMap()["content"] != "hello" {
		t.Fatalf("FavoriteChannelMessage = %v, %v", favResp, err)
	}
	favID := favResp.Msg.Favorite.GetId()
	requireAlreadyExists(t, func() error {
		_, err := alice.FavoriteChannelMessage(ctx, connect.NewRequest(&conversationv1.FavoriteChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
		}))
		return err
	})
	favList, err := alice.ListChannelMessageFavorites(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFavoritesRequest{
		ChannelId: strPtr(ch.GetId()),
	}))
	if err != nil || favList.Msg.GetTotal() != 1 || favList.Msg.Items[0].GetId() != favID {
		t.Fatalf("ListChannelMessageFavorites = %v, %v", favList, err)
	}
	requireCode(t, func() error {
		_, err := bob.DeleteChannelMessageFavorite(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageFavoriteRequest{Id: favID}))
		return err
	}(), connect.CodeNotFound)
	if _, err := alice.DeleteChannelMessageFavorite(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageFavoriteRequest{Id: favID})); err != nil {
		t.Fatalf("delete favorite: %v", err)
	}
	requireCode(t, func() error {
		_, err := alice.DeleteChannelMessageFavorite(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageFavoriteRequest{Id: favID}))
		return err
	}(), connect.CodeNotFound)

	// Cascade: deleting the root message removes threads/thread messages,
	// reactions and pins; favorites retain snapshots with NULL refs.
	favResp, err = alice.FavoriteChannelMessage(ctx, connect.NewRequest(&conversationv1.FavoriteChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	}))
	if err != nil {
		t.Fatalf("re-favorite m1: %v", err)
	}
	favID = favResp.Msg.Favorite.GetId()
	if _, err := alice.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(), Emoji: "✅",
	})); err != nil {
		t.Fatalf("reaction m1: %v", err)
	}
	if _, err := alice.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	})); err != nil {
		t.Fatalf("pin m1: %v", err)
	}
	liveThreadResp, err := alice.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
		ChannelId: ch.GetId(), Input: &conversationv1.ChannelThreadCreateInput{RootMessageId: m1.GetId()},
	}))
	if err != nil {
		t.Fatalf("create live thread: %v", err)
	}
	liveThreadID := liveThreadResp.Msg.Thread.GetId()
	if _, err := alice.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
		ChannelId: ch.GetId(),
		Input:     &conversationv1.ChannelMessageCreateInput{ThreadId: strPtr(liveThreadID), Content: "live reply"},
	})); err != nil {
		t.Fatalf("live thread message: %v", err)
	}
	requireCode(t, func() error {
		_, err := bob.DeleteChannelMessage(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	delMsg, err := alice.DeleteChannelMessage(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageRequest{
		ChannelId: ch.GetId(), MessageId: m1.GetId(),
	}))
	if err != nil || delMsg.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteChannelMessage = %v, %v", delMsg, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannelMessage(ctx, connect.NewRequest(&conversationv1.GetChannelMessageRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.GetChannelThread(ctx, connect.NewRequest(&conversationv1.GetChannelThreadRequest{
			ChannelId: ch.GetId(), ThreadId: liveThreadID,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.ListChannelMessageReactions(ctx, connect.NewRequest(&conversationv1.ListChannelMessageReactionsRequest{
			ChannelId: ch.GetId(), MessageId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	favList, err = alice.ListChannelMessageFavorites(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFavoritesRequest{}))
	if err != nil || favList.Msg.GetTotal() != 1 || favList.Msg.Items[0].GetMessageId() != "" ||
		favList.Msg.Items[0].GetChannelId() != ch.GetId() {
		t.Fatalf("favorites after message delete = %v, %v", favList, err)
	}

	// Purge channel; favorites remain readable with NULL references.
	if _, err := alice.PurgeChannel(ctx, connect.NewRequest(&conversationv1.PurgeChannelRequest{Id: ch.GetId()})); err != nil {
		t.Fatalf("PurgeChannel: %v", err)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	favList, err = alice.ListChannelMessageFavorites(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFavoritesRequest{}))
	if err != nil || favList.Msg.GetTotal() != 1 || favList.Msg.Items[0].GetChannelId() != "" ||
		favList.Msg.Items[0].GetMessageId() != "" || favList.Msg.Items[0].Snapshot.AsMap()["channelTitle"] != "Chat" {
		t.Fatalf("favorites after purge = %v, %v", favList, err)
	}
}

func routingStatusPtr(value conversationv1.ChannelMessageRoutingStatus) *conversationv1.ChannelMessageRoutingStatus {
	return &value
}

func kindPtr(value conversationv1.ChannelMessageKind) *conversationv1.ChannelMessageKind {
	return &value
}

func channelThreadStatusPtr(value conversationv1.ChannelThreadStatus) *conversationv1.ChannelThreadStatus {
	return &value
}
