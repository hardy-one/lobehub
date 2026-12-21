package store_test

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestChannelStoreWorkspaceMemberAndRoleGuards(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertWorkspace(t, "ws1", "alice")
	insertChannelTestWorkspaceMember(t, "ws1", "alice", "owner")
	insertChannelTestWorkspaceMember(t, "ws1", "bob", "member")
	insertChannelTestWorkspaceMember(t, "ws1", "carol", "viewer")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", strRef("ws1"))
	bob := newChannelStoreFor("bob", strRef("ws1"))
	carol := newChannelStoreFor("carol", strRef("ws1"))
	dave := newChannelStoreFor("dave", strRef("ws1"))

	// Non-member workspace caller cannot create channels or sections and sees nothing.
	if _, err := dave.Create(ctx, store.CreateChannelInput{Title: "Nope"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("dave Create channel error = %v", err)
	}
	if _, err := dave.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Nope"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("dave CreateSection error = %v", err)
	}
	if sections, err := dave.QuerySections(ctx); err != nil || len(sections) != 0 {
		t.Fatalf("dave QuerySections = %#v, %v", sections, err)
	}

	ch := mustCreateChannel(t, alice, "Workspace chat")
	if _, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("add workspace member bob: %v", err)
	}
	if _, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("carol"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("add workspace viewer carol: %v", err)
	}
	if _, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("dave"), Role: strRef("member"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("add non-workspace-member dave error = %v", err)
	}

	// Non-member reads are hidden; non-member writes are forbidden by the workspace fence.
	if found, err := dave.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("dave FindByID = %#v, %v", found, err)
	}
	if listed, err := dave.Query(ctx, store.QueryChannelsParams{}); err != nil || listed.Total != 0 {
		t.Fatalf("dave Query = %#v, %v", listed, err)
	}
	if _, err := dave.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "x", RequestKey: "r"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("dave CreateMessage error = %v", err)
	}

	// Workspace member reads/writes channel; workspace viewer can read but not write.
	if found, err := bob.FindByID(ctx, ch.ID); err != nil || found == nil {
		t.Fatalf("bob FindByID = %#v, %v", found, err)
	}
	if _, err := bob.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "hi", RequestKey: "bob-1"}); err != nil {
		t.Fatalf("bob CreateMessage: %v", err)
	}
	if _, err := carol.CreateMessage(ctx, ch.ID, store.CreateChannelMessageInput{Content: "hi", RequestKey: "carol-1"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("carol viewer CreateMessage error = %v", err)
	}
	if _, err := carol.Update(ctx, ch.ID, store.ChannelUpdate{Title: store.SetOptional("hacked")}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("carol viewer Update channel error = %v", err)
	}
	if _, err := carol.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Viewer"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("carol viewer CreateSection error = %v", err)
	}
	if found, err := carol.FindByID(ctx, ch.ID); err != nil || found == nil {
		t.Fatalf("carol viewer read channel = %#v, %v", found, err)
	}
	// Members can manage their own workspace sections.
	if sec, err := bob.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Bob"}); err != nil || sec.WorkspaceID == nil || *sec.WorkspaceID != "ws1" {
		t.Fatalf("bob CreateSection = %#v, %v", sec, err)
	}

	// Removing workspace membership revokes channel access immediately.
	execSQL(t, `UPDATE workspace_members SET deleted_at = now() WHERE workspace_id = 'ws1' AND user_id = 'bob'`)
	if found, err := bob.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("soft-deleted member FindByID = %#v, %v", found, err)
	}
	if sections, err := bob.QuerySections(ctx); err != nil || len(sections) != 0 {
		t.Fatalf("soft-deleted member QuerySections = %#v, %v", sections, err)
	}
	if _, err := bob.CreateSection(ctx, store.CreateChannelSectionInput{Name: "After"}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("soft-deleted member CreateSection error = %v", err)
	}
}

func TestChannelStoreTrashRegistrationRestorePurgeAndPrivateSnapshot(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertChannelTestWorkspaceMember(t, "ws1", "alice", "owner")
	insertChannelTestWorkspaceMember(t, "ws1", "bob", "member")
	insertAgent(t, "agt_private", "alice", strRef("ws1"), "private")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	carol := newChannelStoreFor("carol", nil)

	ch := mustCreateChannel(t, alice, "Chat")
	addOpsUserMember(t, alice, ch.ID, "bob", "member")
	msg := mustOpsMessage(t, alice, ch.ID, "root message")
	thread, err := alice.CreateThread(ctx, ch.ID, store.CreateChannelThreadInput{RootMessageID: msg.ID})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}

	// Non-owner cannot trash through the trash port; non-member is hidden.
	if err := bob.TrashChannel(ctx, ch.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("bob TrashChannel error = %v", err)
	}
	if err := carol.TrashChannel(ctx, ch.ID); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("carol TrashChannel error = %v", err)
	}
	if err := bob.TrashChannelThread(ctx, thread.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("bob TrashChannelThread error = %v", err)
	}

	// SoftDelete registers the channel root + thread child in trash_items.
	deleted, err := alice.SoftDelete(ctx, ch.ID)
	if err != nil || deleted != 1 {
		t.Fatalf("SoftDelete = %d, %v", deleted, err)
	}
	var rootID, rootTitle string
	var rootUser, deletedBy string
	var expiresDeltaSeconds int
	if err := testDB.QueryRowContext(ctx, `
		SELECT id::text, title, user_id, deleted_by_user_id,
			EXTRACT(EPOCH FROM (expires_at - deleted_at))::int
		FROM trash_items WHERE resource_type = 'channel' AND resource_id = $1`, ch.ID).
		Scan(&rootID, &rootTitle, &rootUser, &deletedBy, &expiresDeltaSeconds); err != nil {
		t.Fatalf("query channel trash root: %v", err)
	}
	if rootTitle != "Chat" || rootUser != "alice" || deletedBy != "alice" || expiresDeltaSeconds != 30*24*3600 {
		t.Fatalf("unexpected channel trash root: title=%q user=%q by=%q ttl=%d", rootTitle, rootUser, deletedBy, expiresDeltaSeconds)
	}
	var childCount int
	if err := testDB.QueryRowContext(ctx, `
		SELECT count(*) FROM trash_items
		WHERE root_id = $1::uuid AND resource_type = 'channelThread' AND resource_id = $2`,
		rootID, thread.ID).Scan(&childCount); err != nil || childCount != 1 {
		t.Fatalf("channel thread child registry = %d, %v", childCount, err)
	}
	var threadDeleted bool
	if err := testDB.QueryRowContext(ctx,
		`SELECT is_deleted IS TRUE FROM channel_threads WHERE id = $1`, thread.ID).Scan(&threadDeleted); err != nil || !threadDeleted {
		t.Fatalf("thread not stamped deleted: %v, %v", threadDeleted, err)
	}
	// Idempotent retries converge.
	if n, err := alice.SoftDelete(ctx, ch.ID); err != nil || n != 0 {
		t.Fatalf("second SoftDelete = %d, %v", n, err)
	}
	if err := alice.TrashChannel(ctx, ch.ID); err != nil {
		t.Fatalf("TrashChannel idempotent: %v", err)
	}
	if got := countStoreRows(t, "trash_items", "resource_type = 'channel' AND resource_id = $1", ch.ID); got != 1 {
		t.Fatalf("channel trash root count = %d", got)
	}
	// Unified trash store lists and counts the channel root.
	unified := store.NewTrashStore(testDB, store.TrashStoreOptions{
		UserID:         "alice",
		SupportedTypes: core.UnifiedTrashResourceTypes(),
	})
	list, err := unified.List(ctx, store.TrashListParams{ResourceTypes: []string{core.TrashResourceTypeChannel}})
	if err != nil || list.Total != 1 || len(list.Items) != 1 || list.Items[0].ResourceID != ch.ID {
		t.Fatalf("unified List = %#v, %v", list, err)
	}
	counts, err := unified.CountByType(ctx, []string{core.TrashResourceTypeChannel}, "")
	if err != nil || counts[core.TrashResourceTypeChannel] != 1 {
		t.Fatalf("unified CountByType = %#v, %v", counts, err)
	}

	// Restore clears channel/thread stamps and removes the registry root + child.
	restored, err := alice.Restore(ctx, ch.ID)
	if err != nil || restored == nil || restored.SoftDeleted() {
		t.Fatalf("Restore = %#v, %v", restored, err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT is_deleted IS NOT TRUE AND deleted_at IS NULL FROM channel_threads WHERE id = $1`, thread.ID).
		Scan(&threadDeleted); err != nil || !threadDeleted {
		t.Fatalf("thread not restored: %v, %v", threadDeleted, err)
	}
	if got := countStoreRows(t, "trash_items", "resource_id IN ($1, $2)", ch.ID, thread.ID); got != 0 {
		t.Fatalf("trash rows after restore = %d", got)
	}

	// Re-trash then purge removes source rows and registry rows.
	if n, err := alice.SoftDelete(ctx, ch.ID); err != nil || n != 1 {
		t.Fatalf("re-trash SoftDelete = %d, %v", n, err)
	}
	if n, err := alice.Purge(ctx, ch.ID); err != nil || n != 1 {
		t.Fatalf("Purge = %d, %v", n, err)
	}
	if got := countStoreRows(t, "channels", "id = $1", ch.ID); got != 0 {
		t.Fatalf("channel rows after purge = %d", got)
	}
	if got := countStoreRows(t, "channel_threads", "channel_id = $1", ch.ID); got != 0 {
		t.Fatalf("thread rows after purge = %d", got)
	}
	if got := countStoreRows(t, "trash_items", "resource_id IN ($1, $2)", ch.ID, thread.ID); got != 0 {
		t.Fatalf("trash rows after purge = %d", got)
	}

	// Standalone channel thread trash/restore/purge + parent-trashed guard.
	ch2 := mustCreateChannel(t, alice, "Threads")
	msg2 := mustOpsMessage(t, alice, ch2.ID, "thread root")
	thread2, err := alice.CreateThread(ctx, ch2.ID, store.CreateChannelThreadInput{RootMessageID: msg2.ID})
	if err != nil {
		t.Fatalf("CreateThread 2: %v", err)
	}
	if err := alice.TrashChannelThread(ctx, thread2.ID); err != nil {
		t.Fatalf("TrashChannelThread: %v", err)
	}
	if got := countStoreRows(t, "trash_items", "resource_type = 'channelThread' AND resource_id = $1 AND root_id IS NULL", thread2.ID); got != 1 {
		t.Fatalf("thread trash root = %d", got)
	}
	if found, err := alice.FindThread(ctx, ch2.ID, thread2.ID); err != nil || found != nil {
		t.Fatalf("trashed thread visible = %#v, %v", found, err)
	}
	if err := alice.RestoreChannelThreadFromTrash(ctx, thread2.ID); err != nil {
		t.Fatalf("RestoreChannelThreadFromTrash: %v", err)
	}
	if found, err := alice.FindThread(ctx, ch2.ID, thread2.ID); err != nil || found == nil {
		t.Fatalf("restored thread = %#v, %v", found, err)
	}
	if err := alice.TrashChannelThread(ctx, thread2.ID); err != nil {
		t.Fatalf("re-trash thread: %v", err)
	}
	if err := alice.PurgeChannelThreadFromTrash(ctx, thread2.ID); err != nil {
		t.Fatalf("PurgeChannelThreadFromTrash: %v", err)
	}
	if got := countStoreRows(t, "channel_threads", "id = $1", thread2.ID); got != 0 {
		t.Fatalf("thread rows after purge = %d", got)
	}
	if got := countStoreRows(t, "trash_items", "resource_type = 'channelThread' AND resource_id = $1", thread2.ID); got != 0 {
		t.Fatalf("thread trash rows after purge = %d", got)
	}
	thread3, err := alice.CreateThread(ctx, ch2.ID, store.CreateChannelThreadInput{RootMessageID: msg2.ID})
	if err != nil {
		t.Fatalf("CreateThread 3: %v", err)
	}
	if n, err := alice.SoftDelete(ctx, ch2.ID); err != nil || n != 1 {
		t.Fatalf("SoftDelete ch2 = %d, %v", n, err)
	}
	if err := alice.RestoreChannelThreadFromTrash(ctx, thread3.ID); !errors.Is(err, store.ErrChannelParentTrashed) {
		t.Fatalf("restore thread under trashed channel error = %v", err)
	}

	// Workspace private snapshot for channel roots and workspace RBAC.
	wsAlice := newChannelStoreFor("alice", strRef("ws1"))
	wsPrivate, err := wsAlice.Create(ctx, store.CreateChannelInput{Title: "Secret", Visibility: strRef("private")})
	if err != nil {
		t.Fatalf("create private ws channel: %v", err)
	}
	wsPublic, err := wsAlice.Create(ctx, store.CreateChannelInput{Title: "Shared", Visibility: strRef("public")})
	if err != nil {
		t.Fatalf("create public ws channel: %v", err)
	}
	wsAgent, err := wsAlice.Create(ctx, store.CreateChannelInput{Title: "Agent", AgentID: strRef("agt_private")})
	if err != nil {
		t.Fatalf("create agent ws channel: %v", err)
	}
	for _, id := range []string{wsPrivate.ID, wsPublic.ID, wsAgent.ID} {
		if n, err := wsAlice.SoftDelete(ctx, id); err != nil || n != 1 {
			t.Fatalf("ws SoftDelete %s = %d, %v", id, n, err)
		}
	}
	var privateFlags []bool
	rows, err := testDB.QueryContext(ctx,
		`SELECT (meta->>'private')::boolean FROM trash_items WHERE resource_type = 'channel' AND resource_id IN ($1, $2, $3) ORDER BY resource_id`,
		wsPrivate.ID, wsPublic.ID, wsAgent.ID)
	if err != nil {
		t.Fatalf("query private snapshot: %v", err)
	}
	for rows.Next() {
		var flag bool
		if err := rows.Scan(&flag); err != nil {
			t.Fatalf("scan private flag: %v", err)
		}
		privateFlags = append(privateFlags, flag)
	}
	_ = rows.Close()
	if len(privateFlags) != 3 {
		t.Fatalf("private snapshot count = %d", len(privateFlags))
	}
	// Map by querying individually to avoid relying on id ordering.
	for id, want := range map[string]bool{wsPrivate.ID: true, wsPublic.ID: false, wsAgent.ID: true} {
		var got bool
		if err := testDB.QueryRowContext(ctx,
			`SELECT (meta->>'private')::boolean FROM trash_items WHERE resource_type = 'channel' AND resource_id = $1`, id).
			Scan(&got); err != nil || got != want {
			t.Fatalf("private snapshot %s = %v, want %v (err=%v)", id, got, want, err)
		}
	}
	// Workspace member can list own deletions; viewer/non-member constraints mirror channel RBAC.
	wsBob := newChannelStoreFor("bob", strRef("ws1"))
	if found, err := wsBob.FindByID(ctx, wsPrivate.ID); err != nil || found != nil {
		t.Fatalf("non-member bob reads ws private channel = %#v, %v", found, err)
	}
	// Direct SoftDeleteThread also registers a channelThread root.
	personal2 := mustCreateChannel(t, alice, "RootThread")
	msg4 := mustOpsMessage(t, alice, personal2.ID, "root4")
	thread4, err := alice.CreateThread(ctx, personal2.ID, store.CreateChannelThreadInput{RootMessageID: msg4.ID})
	if err != nil {
		t.Fatalf("CreateThread 4: %v", err)
	}
	if n, err := alice.SoftDeleteThread(ctx, personal2.ID, thread4.ID); err != nil || n != 1 {
		t.Fatalf("SoftDeleteThread = %d, %v", n, err)
	}
	if got := countStoreRows(t, "trash_items", "resource_type = 'channelThread' AND resource_id = $1 AND root_id IS NULL", thread4.ID); got != 1 {
		t.Fatalf("SoftDeleteThread trash root = %d", got)
	}
}
