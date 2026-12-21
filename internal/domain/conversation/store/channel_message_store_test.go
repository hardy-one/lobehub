package store_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func memberIDForUser(t *testing.T, s *store.ChannelStore, channelID, userID string) string {
	t.Helper()
	result, err := s.QueryMembers(testContext(t), store.QueryChannelMembersParams{ChannelID: channelID})
	if err != nil {
		t.Fatalf("QueryMembers: %v", err)
	}
	for _, item := range result.Items {
		if item.UserID != nil && *item.UserID == userID {
			return item.ID
		}
	}
	t.Fatalf("no member for user %s in channel %s", userID, channelID)
	return ""
}

func TestChannelStoreMessagesThreadsReactionsPinsCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	ctx := testContext(t)

	ch := mustCreateChannel(t, alice, "Chat")
	if _, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("AddMember bob: %v", err)
	}
	aliceMemberID := memberIDForUser(t, alice, ch.ID, "alice")
	bobMemberID := memberIDForUser(t, alice, ch.ID, "bob")

	m1, err := alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
		Content:       "hello",
		Kind:          strRef("text"),
		Mentions:      []string{bobMemberID},
		RequestKey:    "rk-1",
		Metadata:      map[string]any{"x": float64(1)},
		RoutingStatus: strRef("directed"),
	})
	if err != nil {
		t.Fatalf("CreateMessage m1: %v", err)
	}
	if m1.Sequence != 1 || m1.Version <= 0 || m1.UserID == nil || *m1.UserID != "alice" ||
		m1.RequestKey != "rk-1" || m1.Kind != "text" || m1.RoutingStatus != "directed" ||
		len(m1.Mentions) != 1 || m1.Mentions[0] != bobMemberID ||
		m1.Metadata["x"] != float64(1) || m1.ThreadID != nil || m1.AgentID != nil {
		t.Fatalf("unexpected m1: %#v", m1)
	}
	_, err = alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "dup key", RequestKey: "rk-1"})
	requireChannelError(t, err, store.ErrChannelMessageRequestKeyConflict)
	_, err = alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{ID: m1.ID, Content: "dup id", RequestKey: "rk-id"})
	requireChannelError(t, err, store.ErrChannelMessageIDConflict)
	_, err = alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "bad mention", RequestKey: "rk-bad", Mentions: []string{"not-a-member"}})
	requireChannelError(t, err, store.ErrReferenceViolation)
	_, err = alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "reply status", RequestKey: "rk-reply", RoutingStatus: strRef("reply")})
	if !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("reply routing error = %v", err)
	}
	_, err = alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "  ", RequestKey: "rk-empty"})
	if !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty content error = %v", err)
	}

	m2, err := bob.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
		Content: "second", RequestKey: "rk-2", Mentions: []string{aliceMemberID}, RecipientMemberIDs: []string{bobMemberID},
	})
	if err != nil || m2.Sequence != 2 || m2.UserID == nil || *m2.UserID != "bob" || m2.RoutingStatus != "pending" {
		t.Fatalf("m2 = %#v, %v", m2, err)
	}
	if m2.Kind != "text" || len(m2.RecipientMemberIDs) != 1 || m2.RecipientMemberIDs[0] != bobMemberID {
		t.Fatalf("m2 defaults: %#v", m2)
	}

	found, err := bob.FindMessage(ctx, ch.ID, m1.ID)
	if err != nil || found == nil || found.ID != m1.ID {
		t.Fatalf("FindMessage: %#v, %v", found, err)
	}
	if found, err := bob.FindMessage(ctx, "chn_missing", m1.ID); err != nil || found != nil {
		t.Fatalf("FindMessage wrong channel = %#v, %v", found, err)
	}

	query, err := alice.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: ch.ID})
	if err != nil || query.Total != 2 || len(query.Items) != 2 || query.Items[0].ID != m2.ID || query.Items[1].ID != m1.ID {
		t.Fatalf("QueryMessages all = %#v, %v", query, err)
	}
	byUser, err := alice.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: ch.ID, UserID: strRef("bob")})
	if err != nil || byUser.Total != 1 || byUser.Items[0].ID != m2.ID {
		t.Fatalf("QueryMessages user = %#v, %v", byUser, err)
	}
	before, err := alice.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: ch.ID, BeforeSequence: intRef(2)})
	if err != nil || before.Total != 1 || before.Items[0].ID != m1.ID {
		t.Fatalf("QueryMessages before = %#v, %v", before, err)
	}
	limited, err := alice.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: ch.ID, Limit: 1})
	if err != nil || len(limited.Items) != 1 || limited.Total != 2 || limited.Items[0].ID != m2.ID {
		t.Fatalf("QueryMessages limit = %#v, %v", limited, err)
	}
	if _, err := bob.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: ch.ID}); err != nil {
		t.Fatalf("member query messages: %v", err)
	}
	if _, err := alice.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: "chn_missing"}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("query missing channel error = %v", err)
	}

	// Update ownership: bob cannot edit alice's message, alice (owner) can
	// edit bob's message; authors can edit their own.
	_, err = bob.UpdateMessage(ctx, ch.ID, m1.ID, store.ChannelMessageUpdate{Content: store.SetOptional(strRef("hacked"))})
	requireChannelError(t, err, store.ErrChannelForbidden)
	edited, err := alice.UpdateMessage(ctx, ch.ID, m1.ID, store.ChannelMessageUpdate{
		Content:  store.SetOptional(strRef("hello edited")),
		Kind:     store.SetOptional("ask"),
		Mentions: store.SetOptional([]string{}),
		Metadata: store.SetOptional(map[string]any{"edited": true}),
	})
	if err != nil {
		t.Fatalf("UpdateMessage m1: %v", err)
	}
	if edited.Content != "hello edited" || edited.Kind != "ask" || len(edited.Mentions) != 0 || edited.Metadata["edited"] != true || edited.Version <= m1.Version {
		t.Fatalf("edited m1: %#v", edited)
	}
	editedByOwner, err := alice.UpdateMessage(ctx, ch.ID, m2.ID, store.ChannelMessageUpdate{Content: store.SetOptional(strRef("moderated"))})
	if err != nil || editedByOwner.Content != "moderated" {
		t.Fatalf("owner update m2 = %#v, %v", editedByOwner, err)
	}
	if _, err := alice.UpdateMessage(ctx, ch.ID, m1.ID, store.ChannelMessageUpdate{Content: store.SetOptional(strRef(" "))}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update empty content error = %v", err)
	}
	_, err = bob.DeleteMessage(ctx, ch.ID, m1.ID)
	requireChannelError(t, err, store.ErrChannelForbidden)
	if n, err := bob.DeleteMessage(ctx, ch.ID, m2.ID); err != nil || n != 1 {
		t.Fatalf("bob delete own message = %d, %v", n, err)
	}
	if found, err := bob.FindMessage(ctx, ch.ID, m2.ID); err != nil || found != nil {
		t.Fatalf("deleted m2 find = %#v, %v", found, err)
	}

	// Threads: create rooted at m1, duplicate conflict, message in thread.
	thread, err := bob.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{
		RootMessageID:     m1.ID,
		FollowerMemberIDs: []string{aliceMemberID, bobMemberID},
		Metadata:          map[string]any{"title": "topic"},
	})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if thread.RootSequence != m1.Sequence || thread.Status != "active" || thread.Version <= 0 ||
		thread.CreatedByUserID == nil || *thread.CreatedByUserID != "bob" || len(thread.FollowerMemberIDs) != 2 {
		t.Fatalf("unexpected thread: %#v", thread)
	}
	_, err = alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{RootMessageID: m1.ID})
	requireChannelError(t, err, store.ErrChannelThreadRootConflict)
	_, err = alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{RootMessageID: "00000000-0000-0000-0000-000000000000"})
	requireChannelError(t, err, store.ErrReferenceViolation)
	_, err = alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{RootMessageID: m1.ID, FollowerMemberIDs: []string{"bogus"}})
	requireChannelError(t, err, store.ErrReferenceViolation)

	tm1, err := bob.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
		ThreadID: &thread.ID, Content: "thread reply", RequestKey: "rk-thread-1",
	})
	if err != nil || tm1.Sequence != 3 || tm1.ThreadID == nil || *tm1.ThreadID != thread.ID {
		t.Fatalf("thread message = %#v, %v", tm1, err)
	}
	if _, err := alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
		ThreadID: strRef("thd_missing"), Content: "missing thread", RequestKey: "rk-thread-missing",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing thread error = %v", err)
	}
	threadQuery, err := alice.QueryThreads(ctx, store.QueryChannelThreadsParams{ChannelID: ch.ID})
	if err != nil || threadQuery.Total != 1 || threadQuery.Items[0].ID != thread.ID {
		t.Fatalf("QueryThreads = %#v, %v", threadQuery, err)
	}
	byCreator, err := alice.QueryThreads(ctx, store.QueryChannelThreadsParams{ChannelID: ch.ID, CreatedByUserID: strRef("bob")})
	if err != nil || byCreator.Total != 1 {
		t.Fatalf("QueryThreads creator = %#v, %v", byCreator, err)
	}
	_, err = bob.UpdateThread(ctx, ch.ID, thread.ID, store.ChannelThreadUpdate{Status: store.SetOptional("archived")})
	if err != nil {
		t.Fatalf("UpdateThread archive: %v", err)
	}
	_, err = bob.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
		ThreadID: &thread.ID, Content: "archived reply", RequestKey: "rk-thread-2",
	})
	requireChannelError(t, err, store.ErrChannelThreadArchived)
	if n, err := bob.SoftDeleteThread(ctx, ch.ID, thread.ID); err != nil || n != 1 {
		t.Fatalf("SoftDeleteThread = %d, %v", n, err)
	}
	if found, err := bob.FindThread(ctx, ch.ID, thread.ID); err != nil || found != nil {
		t.Fatalf("deleted thread find = %#v, %v", found, err)
	}
	threadQuery, err = alice.QueryThreads(ctx, store.QueryChannelThreadsParams{ChannelID: ch.ID})
	if err != nil || threadQuery.Total != 0 {
		t.Fatalf("QueryThreads after delete = %#v, %v", threadQuery, err)
	}
	liveThread, err := alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{RootMessageID: m1.ID})
	if err != nil || liveThread.ID == thread.ID {
		t.Fatalf("recreate thread after soft delete = %#v, %v", liveThread, err)
	}

	// Reactions ownership and uniqueness.
	r1, err := alice.AddReaction(ctx, ch.ID, m1.ID, "👍")
	if err != nil || r1.MemberID != aliceMemberID || r1.Emoji != "👍" {
		t.Fatalf("AddReaction alice = %#v, %v", r1, err)
	}
	_, err = alice.AddReaction(ctx, ch.ID, m1.ID, "👍")
	requireChannelError(t, err, store.ErrChannelReactionConflict)
	if _, err := bob.AddReaction(ctx, ch.ID, m1.ID, "❤️"); err != nil {
		t.Fatalf("AddReaction bob: %v", err)
	}
	if _, err := bob.AddReaction(ctx, ch.ID, "00000000-0000-0000-0000-000000000000", "👍"); !errors.Is(err, store.ErrChannelMessageNotFound) {
		t.Fatalf("reaction on missing message error = %v", err)
	}
	reactions, err := alice.QueryReactions(ctx, ch.ID, m1.ID)
	if err != nil || len(reactions) != 2 {
		t.Fatalf("QueryReactions = %#v, %v", reactions, err)
	}
	if n, err := alice.RemoveReaction(ctx, ch.ID, m1.ID, "👍"); err != nil || n != 1 {
		t.Fatalf("RemoveReaction = %d, %v", n, err)
	}
	if n, err := alice.RemoveReaction(ctx, ch.ID, m1.ID, "👍"); err != nil || n != 0 {
		t.Fatalf("RemoveReaction twice = %d, %v", n, err)
	}
	if _, err := alice.QueryReactions(ctx, ch.ID, m2.ID); !errors.Is(err, store.ErrChannelMessageNotFound) {
		t.Fatalf("reactions on deleted message error = %v", err)
	}

	// Pins: limit 5, one per message, main timeline only.
	mainMessages := []*store.ChannelMessageRecord{m1}
	for i := 0; i < 4; i++ {
		_, err := alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
			Content: "main", RequestKey: "main-" + string(rune('a'+i)),
		})
		if err != nil {
			t.Fatalf("create main %d: %v", i, err)
		}
	}
	allMain, err := alice.QueryMessages(ctx, store.QueryChannelMessagesParams{ChannelID: ch.ID, ThreadID: strRef("")})
	if err != nil {
		t.Fatalf("QueryMessages main: %v", err)
	}
	if allMain.Total != 5 {
		t.Fatalf("main timeline total = %d", allMain.Total)
	}
	for i, msg := range allMain.Items {
		if _, err := alice.PinMessage(ctx, ch.ID, msg.ID); err != nil {
			t.Fatalf("pin %d (%s): %v", i, msg.ID, err)
		}
	}
	mainMessages = append(mainMessages, allMain.Items...)
	if _, err := alice.PinMessage(ctx, ch.ID, allMain.Items[0].ID); !errors.Is(err, store.ErrChannelPinConflict) {
		t.Fatalf("duplicate pin error = %v", err)
	}
	if _, err := alice.PinMessage(ctx, ch.ID, tm1.ID); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("pin thread message error = %v", err)
	}
	extra, err := alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "extra", RequestKey: "main-extra"})
	if err != nil {
		t.Fatalf("create extra: %v", err)
	}
	if _, err := alice.PinMessage(ctx, ch.ID, extra.ID); !errors.Is(err, store.ErrChannelPinLimitReached) {
		t.Fatalf("pin limit error = %v", err)
	}
	pins, err := alice.QueryPins(ctx, ch.ID)
	if err != nil || len(pins) != 5 {
		t.Fatalf("QueryPins = %#v, %v", pins, err)
	}
	if n, err := alice.UnpinMessage(ctx, ch.ID, allMain.Items[0].ID); err != nil || n != 1 {
		t.Fatalf("UnpinMessage = %d, %v", n, err)
	}
	if n, err := alice.UnpinMessage(ctx, ch.ID, allMain.Items[0].ID); err != nil || n != 0 {
		t.Fatalf("UnpinMessage twice = %d, %v", n, err)
	}
	if _, err := alice.PinMessage(ctx, ch.ID, extra.ID); err != nil {
		t.Fatalf("pin after unpin: %v", err)
	}

	// Favorites: unique per user/message, private to owner, snapshot survives.
	targetMessage := allMain.Items[0]
	fav, err := alice.FavoriteChannelMessage(ctx, ch.ID, targetMessage.ID)
	if err != nil {
		t.Fatalf("FavoriteChannelMessage: %v", err)
	}
	if fav.UserID != "alice" || fav.MessageID == nil || *fav.MessageID != targetMessage.ID ||
		fav.ChannelID == nil || *fav.ChannelID != ch.ID || fav.Snapshot["content"] == nil ||
		fav.Snapshot["channelTitle"] != "Chat" {
		t.Fatalf("unexpected favorite: %#v", fav)
	}
	_, err = alice.FavoriteChannelMessage(ctx, ch.ID, targetMessage.ID)
	requireChannelError(t, err, store.ErrChannelFavoriteConflict)
	bobFav, err := bob.FavoriteChannelMessage(ctx, ch.ID, targetMessage.ID)
	if err != nil || bobFav.UserID != "bob" {
		t.Fatalf("bob favorite = %#v, %v", bobFav, err)
	}
	aliceFavs, err := alice.QueryFavorites(ctx, store.QueryChannelFavoritesParams{})
	if err != nil || aliceFavs.Total != 1 || aliceFavs.Items[0].ID != fav.ID {
		t.Fatalf("alice favorites = %#v, %v", aliceFavs, err)
	}
	filteredFavs, err := alice.QueryFavorites(ctx, store.QueryChannelFavoritesParams{ChannelID: strRef(ch.ID)})
	if err != nil || filteredFavs.Total != 1 {
		t.Fatalf("filtered favorites = %#v, %v", filteredFavs, err)
	}
	if n, err := bob.DeleteFavorite(ctx, fav.ID); err != nil || n != 0 {
		t.Fatalf("bob delete alice favorite = %d, %v", n, err)
	}
	if n, err := alice.DeleteFavorite(ctx, fav.ID); err != nil || n != 1 {
		t.Fatalf("alice delete favorite = %d, %v", n, err)
	}
	if n, err := alice.DeleteFavorite(ctx, fav.ID); err != nil || n != 0 {
		t.Fatalf("alice delete favorite twice = %d, %v", n, err)
	}

	// Recreate favorites, reactions, pins and a live thread on m1, then delete
	// m1 and assert cascade + favorite SET NULL behavior.
	fav, err = alice.FavoriteChannelMessage(ctx, ch.ID, m1.ID)
	if err != nil {
		t.Fatalf("re-favorite m1: %v", err)
	}
	if _, err := alice.AddReaction(ctx, ch.ID, m1.ID, "✅"); err != nil {
		t.Fatalf("reaction m1: %v", err)
	}
	// m1 may still be pinned from the limit exercise; unpin before re-pin.
	_, _ = alice.UnpinMessage(ctx, ch.ID, m1.ID)
	if _, err := alice.PinMessage(ctx, ch.ID, m1.ID); err != nil {
		t.Fatalf("pin m1: %v", err)
	}
	if _, err := alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{
		ThreadID: &liveThread.ID, Content: "live thread reply", RequestKey: "rk-live-thread",
	}); err != nil {
		t.Fatalf("create live thread message: %v", err)
	}
	if n, err := alice.DeleteMessage(ctx, ch.ID, m1.ID); err != nil || n != 1 {
		t.Fatalf("delete root message = %d, %v", n, err)
	}
	countRows := func(query string, args ...any) int {
		t.Helper()
		var count int
		if err := testDB.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
			t.Fatalf("count rows: %v", err)
		}
		return count
	}
	if got := countRows(`SELECT count(*) FROM channel_threads WHERE channel_id = $1 AND root_message_id::text = $2`, ch.ID, m1.ID); got != 0 {
		t.Fatalf("threads rooted at deleted message = %d", got)
	}
	if got := countRows(`SELECT count(*) FROM channel_messages WHERE channel_id = $1 AND thread_id = $2`, ch.ID, liveThread.ID); got != 0 {
		t.Fatalf("thread messages after root delete = %d", got)
	}
	if got := countRows(`SELECT count(*) FROM channel_message_reactions WHERE channel_id = $1 AND message_id::text = $2`, ch.ID, m1.ID); got != 0 {
		t.Fatalf("reactions after message delete = %d", got)
	}
	if got := countRows(`SELECT count(*) FROM channel_message_pins WHERE channel_id = $1 AND message_id::text = $2`, ch.ID, m1.ID); got != 0 {
		t.Fatalf("pins after message delete = %d", got)
	}
	var favMessageID sql.NullString
	var favChannelID sql.NullString
	if err := testDB.QueryRowContext(ctx, `SELECT message_id::text, channel_id, snapshot FROM channel_message_favorites WHERE id::text = $1`, fav.ID).Scan(&favMessageID, &favChannelID, new([]byte)); err != nil {
		t.Fatalf("favorite after message delete: %v", err)
	}
	if favMessageID.Valid || !favChannelID.Valid || favChannelID.String != ch.ID {
		t.Fatalf("favorite refs after delete = %v/%v", favMessageID, favChannelID)
	}

	// Purge channel as owner cascades remaining messages/members/threads and
	// leaves favorites with NULL channel references.
	if _, err := bob.Purge(ctx, ch.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("non-owner purge error = %v", err)
	}
	if n, err := alice.Purge(ctx, ch.ID); err != nil || n != 1 {
		t.Fatalf("owner purge = %d, %v", n, err)
	}
	if n, err := alice.Purge(ctx, ch.ID); err != nil || n != 0 {
		t.Fatalf("purge twice = %d, %v", n, err)
	}
	if got := countRows(`SELECT count(*) FROM channels WHERE id = $1`, ch.ID); got != 0 {
		t.Fatalf("channels after purge = %d", got)
	}
	if got := countRows(`SELECT count(*) FROM channel_members WHERE channel_id = $1`, ch.ID); got != 0 {
		t.Fatalf("members after purge = %d", got)
	}
	if got := countRows(`SELECT count(*) FROM channel_messages WHERE channel_id = $1`, ch.ID); got != 0 {
		t.Fatalf("messages after purge = %d", got)
	}
	if got := countRows(`SELECT count(*) FROM channel_threads WHERE channel_id = $1`, ch.ID); got != 0 {
		t.Fatalf("threads after purge = %d", got)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT message_id::text, channel_id FROM channel_message_favorites WHERE id::text = $1`, fav.ID).Scan(&favMessageID, &favChannelID); err != nil {
		t.Fatalf("favorite after purge: %v", err)
	}
	if favMessageID.Valid || favChannelID.Valid {
		t.Fatalf("favorite refs after purge = %v/%v", favMessageID, favChannelID)
	}
	remainingFavs, err := alice.QueryFavorites(ctx, store.QueryChannelFavoritesParams{})
	if err != nil || remainingFavs.Total != 1 || remainingFavs.Items[0].Snapshot["channelTitle"] != "Chat" {
		t.Fatalf("favorites after purge = %#v, %v", remainingFavs, err)
	}
}

func TestChannelStoreArchivedChannelAndCrossWorkspaceScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")
	insertChannelTestWorkspaceMember(t, "ws1", "alice", "owner")
	insertChannelTestWorkspaceMember(t, "ws1", "bob", "member")
	insertChannelTestWorkspaceMember(t, "ws2", "alice", "owner")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", strRef("ws1"))
	bob := newChannelStoreFor("bob", strRef("ws1"))
	other := newChannelStoreFor("alice", strRef("ws2"))
	ch := mustCreateChannel(t, alice, "WS Channel")
	if _, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("AddMember ws bob: %v", err)
	}
	if found, err := other.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("other workspace FindByID = %#v, %v", found, err)
	}
	if _, err := other.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "x", RequestKey: "r"}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("other workspace CreateMessage error = %v", err)
	}
	m, err := alice.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "ws msg", RequestKey: "ws-rk"})
	if err != nil {
		t.Fatalf("CreateMessage ws: %v", err)
	}
	updated, err := other.UpdateMessage(ctx, ch.ID, m.ID, store.ChannelMessageUpdate{Content: store.SetOptional(strRef("x"))})
	if err != nil || updated != nil {
		t.Fatalf("other workspace UpdateMessage = %#v, %v", updated, err)
	}
	if found, err := bob.FindMessage(ctx, ch.ID, m.ID); err != nil || found == nil {
		t.Fatalf("member ws FindMessage = %#v, %v", found, err)
	}
	if _, err := alice.Update(ctx, ch.ID, store.ChannelUpdate{Status: store.SetOptional("archived")}); err != nil {
		t.Fatalf("archive channel: %v", err)
	}
	if _, err := bob.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "blocked", RequestKey: "blocked"}); !errors.Is(err, store.ErrChannelArchived) {
		t.Fatalf("archived channel send error = %v", err)
	}
	// Reads still work in archived channels.
	if found, err := bob.FindMessage(ctx, ch.ID, m.ID); err != nil || found == nil {
		t.Fatalf("archived FindMessage = %#v, %v", found, err)
	}
	if _, err := alice.Update(ctx, ch.ID, store.ChannelUpdate{Status: store.SetOptional("active")}); err != nil {
		t.Fatalf("unarchive channel: %v", err)
	}
	if _, err := bob.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "ok", RequestKey: "ok"}); err != nil {
		t.Fatalf("send after unarchive: %v", err)
	}
}
