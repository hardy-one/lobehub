package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type channelTrashTestServer struct {
	trash   conversationv1connect.TrashServiceClient
	channel conversationv1connect.ChannelServiceClient
}

func startChannelTrashServer(t *testing.T, actor *kernel.ActorContext) channelTrashTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewTrashHandler(testDB,
		api.WithTrashPortFactory(conversationwiring.NewChannelTrashPortFactory(testDB)),
	).Mount(mux)
	api.NewChannelHandler(testDB).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTrashH2CClient(t)
	return channelTrashTestServer{
		trash:   conversationv1connect.NewTrashServiceClient(httpClient, server.URL),
		channel: conversationv1connect.NewChannelServiceClient(httpClient, server.URL),
	}
}

func TestUnifiedTrashChannelAndThreadLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	ctx := channelTestContext(t)
	alice := startChannelTrashServer(t, testActor(t, "alice", ""))
	bob := startChannelTrashServer(t, testActor(t, "bob", ""))
	carol := startChannelTrashServer(t, testActor(t, "carol", ""))

	ch := createChannelForTest(t, alice.channel, &conversationv1.ChannelCreateInput{Title: "Trash Channel"})
	addAPIOpsUserMember(t, alice.channel, ch.GetId(), "bob", conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER)
	msg := createChannelMessageForTest(t, alice.channel, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "root"})
	threadResp, err := alice.channel.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
		ChannelId: ch.GetId(), Input: &conversationv1.ChannelThreadCreateInput{RootMessageId: msg.GetId()},
	}))
	if err != nil {
		t.Fatalf("CreateChannelThread: %v", err)
	}
	thread := threadResp.Msg.GetThread()

	// ChannelService.DeleteChannel (soft delete) registers a unified trash root.
	if _, err := alice.channel.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{Id: ch.GetId()})); err != nil {
		t.Fatalf("DeleteChannel: %v", err)
	}
	channelType := conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_CHANNEL
	listed, err := alice.trash.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		ResourceTypes: []conversationv1.TrashResourceType{channelType},
	}))
	if err != nil || listed.Msg.GetTotal() != 1 || len(listed.Msg.GetItems()) != 1 {
		t.Fatalf("ListTrashItems channel = %v, %v", listed, err)
	}
	rootItem := listed.Msg.GetItems()[0]
	if rootItem.GetResourceType() != channelType || rootItem.GetResourceId() != ch.GetId() ||
		rootItem.GetTitle() != "Trash Channel" || rootItem.GetUserId() != "alice" ||
		rootItem.GetDeletedByUserId() != "alice" {
		t.Fatalf("unexpected channel trash item: %v", rootItem)
	}
	// Non-owner member cannot trash the live channel (after restore below), and
	// cannot restore/delete alice's public root? personal scoped root -> NotFound in bob scope.
	_, err = bob.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{rootItem.GetId()},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{rootItem.GetId()},
	})); err != nil {
		t.Fatalf("RestoreTrashItems channel: %v", err)
	}
	if got, err := alice.channel.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()})); err != nil || got.Msg.GetChannel().GetId() != ch.GetId() {
		t.Fatalf("restored channel GetChannel = %v, %v", got, err)
	}
	if got, err := alice.channel.GetChannelThread(ctx, connect.NewRequest(&conversationv1.GetChannelThreadRequest{
		ChannelId: ch.GetId(), ThreadId: thread.GetId(),
	})); err != nil || got.Msg.GetThread().GetId() != thread.GetId() {
		t.Fatalf("restored thread GetChannelThread = %v, %v", got, err)
	}

	// Non-owner member cannot TrashResources a channel.
	_, err = bob.trash.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: channelType, ResourceId: ch.GetId(),
		}},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_ = carol

	// Trash channel through TrashResources; purge removes channel, threads and registry.
	trashed, err := alice.trash.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: channelType, ResourceId: ch.GetId(),
		}},
	}))
	if err != nil || len(trashed.Msg.GetItems()) != 1 || trashed.Msg.GetItems()[0].GetResourceId() != ch.GetId() {
		t.Fatalf("TrashResources channel = %v, %v", trashed, err)
	}
	// Idempotent re-trash returns same root.
	trashedAgain, err := alice.trash.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: channelType, ResourceId: ch.GetId(),
		}},
	}))
	if err != nil || len(trashedAgain.Msg.GetItems()) != 1 || trashedAgain.Msg.GetItems()[0].GetId() != trashed.Msg.GetItems()[0].GetId() {
		t.Fatalf("idempotent TrashResources = %v, %v", trashedAgain, err)
	}
	purged, err := alice.trash.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{trashed.Msg.GetItems()[0].GetId()},
	}))
	if err != nil || len(purged.Msg.GetRemovedItemIds()) != 1 || len(purged.Msg.GetRemovedResourceIds()) != 1 {
		t.Fatalf("PurgeTrashItems channel = %v, %v", purged, err)
	}
	_, err = alice.channel.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: ch.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if got := countRowsForTest(t, "channel_threads", "channel_id = $1", ch.GetId()); got != 0 {
		t.Fatalf("channel threads after purge = %d", got)
	}
	if got := countRowsForTest(t, "trash_items", "resource_id = $1", ch.GetId()); got != 0 {
		t.Fatalf("channel trash rows after purge = %d", got)
	}

	// Standalone channelThread trash/restore/purge via unified service.
	ch2 := createChannelForTest(t, alice.channel, &conversationv1.ChannelCreateInput{Title: "Threads"})
	msg2 := createChannelMessageForTest(t, alice.channel, ch2.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "root2"})
	thread2Resp, err := alice.channel.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
		ChannelId: ch2.GetId(), Input: &conversationv1.ChannelThreadCreateInput{RootMessageId: msg2.GetId()},
	}))
	if err != nil {
		t.Fatalf("CreateChannelThread 2: %v", err)
	}
	thread2 := thread2Resp.Msg.GetThread()
	threadType := conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_CHANNEL_THREAD
	threadTrashed, err := alice.trash.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: threadType, ResourceId: thread2.GetId(),
		}},
	}))
	if err != nil || len(threadTrashed.Msg.GetItems()) != 1 || threadTrashed.Msg.GetItems()[0].GetResourceType() != threadType {
		t.Fatalf("TrashResources thread = %v, %v", threadTrashed, err)
	}
	threadRootID := threadTrashed.Msg.GetItems()[0].GetId()
	// Parent channel trashed blocks child restore.
	if _, err := alice.channel.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{Id: ch2.GetId()})); err != nil {
		t.Fatalf("DeleteChannel ch2: %v", err)
	}
	_, err = alice.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{threadRootID},
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	// Restore channel, then restore the thread root.
	ch2List, err := alice.trash.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		ResourceTypes: []conversationv1.TrashResourceType{channelType},
	}))
	if err != nil || len(ch2List.Msg.GetItems()) != 1 {
		t.Fatalf("ListTrashItems ch2 = %v, %v", ch2List, err)
	}
	ch2RootID := ch2List.Msg.GetItems()[0].GetId()
	if _, err := alice.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{ch2RootID},
	})); err != nil {
		t.Fatalf("RestoreTrashItems ch2: %v", err)
	}
	if _, err := alice.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{threadRootID},
	})); err != nil {
		t.Fatalf("RestoreTrashItems thread after channel restore: %v", err)
	}
	if got, err := alice.channel.GetChannelThread(ctx, connect.NewRequest(&conversationv1.GetChannelThreadRequest{
		ChannelId: ch2.GetId(), ThreadId: thread2.GetId(),
	})); err != nil || got.Msg.GetThread().GetId() != thread2.GetId() {
		t.Fatalf("restored thread2 = %v, %v", got, err)
	}
	// Purge thread root after re-trashing.
	threadTrashed2, err := alice.trash.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: threadType, ResourceId: thread2.GetId(),
		}},
	}))
	if err != nil || len(threadTrashed2.Msg.GetItems()) != 1 {
		t.Fatalf("re-trash thread2 = %v, %v", threadTrashed2, err)
	}
	if _, err := alice.trash.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{threadTrashed2.Msg.GetItems()[0].GetId()},
	})); err != nil {
		t.Fatalf("PurgeTrashItems thread2: %v", err)
	}
	if got := countRowsForTest(t, "channel_threads", "id = $1", thread2.GetId()); got != 0 {
		t.Fatalf("thread2 rows after purge = %d", got)
	}
	// Purge the live channel root for cleanup.
	ch2Deleted, err := alice.trash.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{ResourceType: channelType, ResourceId: ch2.GetId()}},
	}))
	if err != nil || len(ch2Deleted.Msg.GetItems()) != 1 {
		t.Fatalf("trash ch2 = %v, %v", ch2Deleted, err)
	}
	if _, err := alice.trash.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{ch2Deleted.Msg.GetItems()[0].GetId()},
	})); err != nil {
		t.Fatalf("purge ch2: %v", err)
	}
}

func TestUnifiedTrashChannelWorkspaceSidesAndRBAC(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	ctx := channelTestContext(t)
	alice := startChannelTrashServer(t, testActor(t, "alice", "ws1"))
	bob := startChannelTrashServer(t, testActor(t, "bob", "ws1"))

	priv := createChannelForTest(t, alice.channel, &conversationv1.ChannelCreateInput{
		Title: "Private", Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PRIVATE),
	})
	pub := createChannelForTest(t, alice.channel, &conversationv1.ChannelCreateInput{
		Title: "Public", Visibility: mustVisibility(conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC),
	})
	for _, id := range []string{priv.GetId(), pub.GetId()} {
		if _, err := alice.channel.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{Id: id})); err != nil {
			t.Fatalf("DeleteChannel %s: %v", id, err)
		}
	}
	channelType := conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_CHANNEL
	publicVis := conversationv1.TrashVisibility_TRASH_VISIBILITY_PUBLIC
	privateVis := conversationv1.TrashVisibility_TRASH_VISIBILITY_PRIVATE
	listFor := func(client conversationv1connect.TrashServiceClient, vis *conversationv1.TrashVisibility) []*conversationv1.TrashItem {
		resp, err := client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
			ResourceTypes: []conversationv1.TrashResourceType{channelType},
			Visibility:    vis,
		}))
		if err != nil {
			t.Fatalf("ListTrashItems: %v", err)
		}
		return resp.Msg.GetItems()
	}
	bobPublic := listFor(bob.trash, &publicVis)
	bobPrivate := listFor(bob.trash, &privateVis)
	bobDefault := listFor(bob.trash, nil)
	if len(bobPublic) != 1 || bobPublic[0].GetResourceId() != pub.GetId() ||
		len(bobPrivate) != 0 || len(bobDefault) != 0 {
		t.Fatalf("bob workspace sides: public=%v private=%v default=%v", bobPublic, bobPrivate, bobDefault)
	}
	alicePublic := listFor(alice.trash, &publicVis)
	alicePrivate := listFor(alice.trash, &privateVis)
	aliceDefault := listFor(alice.trash, nil)
	if len(alicePublic) != 1 || alicePublic[0].GetResourceId() != pub.GetId() ||
		len(alicePrivate) != 1 || alicePrivate[0].GetResourceId() != priv.GetId() ||
		len(aliceDefault) != 2 {
		t.Fatalf("alice workspace sides: public=%v private=%v default=%v", alicePublic, alicePrivate, aliceDefault)
	}
	// Member bob cannot restore alice's private root; owner alice can.
	_, err := bob.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{alicePrivate[0].GetId()},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := alice.trash.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{alicePrivate[0].GetId()},
	})); err != nil {
		t.Fatalf("alice restore private channel: %v", err)
	}
	if got, err := alice.channel.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: priv.GetId()})); err != nil || got.Msg.GetChannel().GetId() != priv.GetId() {
		t.Fatalf("restored private channel = %v, %v", got, err)
	}
	// Member bob cannot purge alice's public root; owner alice can.
	_, err = bob.trash.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{alicePublic[0].GetId()},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := alice.trash.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{alicePublic[0].GetId()},
	})); err != nil {
		t.Fatalf("alice purge public channel: %v", err)
	}
	// Repeated purge NotFound.
	_, err = alice.trash.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{alicePublic[0].GetId()},
	}))
	requireCode(t, err, connect.CodeNotFound)
}
