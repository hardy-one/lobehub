package store_test

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return count
}

func sortedStrings(values []string) []string {
	sorted := append([]string(nil), values...)
	sort.Strings(sorted)
	return sorted
}

func TestTopicStoreDeleteBatchDeleteAndCascade(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	at := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)
	deletedAt := at.Add(time.Hour)
	rows := []topicFixture{
		{ID: "alice_p1", UserID: "alice", Title: ptr("alice p1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_p2", UserID: "alice", Title: ptr("alice p2"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_p1", UserID: "bob", Title: ptr("bob p1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_trashed", UserID: "alice", Title: ptr("alice trashed"), Favorite: boolPtr(false), CreatedAt: at, IsDeleted: boolPtr(true), DeletedAt: &deletedAt},
		{ID: "alice_visitor", UserID: "alice", Title: ptr("alice visitor"), Favorite: boolPtr(false), CreatedAt: at, SenderID: ptr("visitor")},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}
	insertMessageForTopic(t, "msg_1", "alice_p1", "alice")
	insertThreadForTopic(t, "thread_1", "alice_p1", "alice")
	insertMessageForTopic(t, "msg_2", "alice_p2", "alice")

	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
	aliceVisitor := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", IncludeShareVisitor: true,
	})

	if affected, err := bob.Delete(ctx, "alice_p1"); err != nil || affected != 0 {
		t.Fatalf("bob Delete alice row = %d, %v; want 0, nil", affected, err)
	}
	if affected, err := alice.Delete(ctx, "alice_visitor"); err != nil || affected != 0 {
		t.Fatalf("alice Delete visitor = %d, %v; want 0, nil", affected, err)
	}
	if affected, err := alice.Delete(ctx, "alice_trashed"); err != nil || affected != 0 {
		t.Fatalf("alice Delete trashed = %d, %v; want 0, nil", affected, err)
	}
	if affected, err := alice.Delete(ctx, "alice_p1"); err != nil || affected != 1 {
		t.Fatalf("alice Delete p1 = %d, %v; want 1, nil", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = $1`, "msg_1") != 0 ||
		countRows(t, `SELECT count(*) FROM threads WHERE id = $1`, "thread_1") != 0 {
		t.Fatal("hard delete did not cascade to messages/threads")
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = $1`, "msg_2") != 1 {
		t.Fatal("unrelated message row was removed")
	}
	if rec, err := alice.FindByID(ctx, "alice_p1"); err != nil || rec != nil {
		t.Fatalf("deleted row still visible = %#v, %v", rec, err)
	}
	if affected, err := alice.Delete(ctx, "alice_p1"); err != nil || affected != 0 {
		t.Fatalf("repeat Delete = %d, %v; want 0, nil", affected, err)
	}
	if affected, err := alice.Delete(ctx, ""); err != nil || affected != 0 {
		t.Fatalf("Delete empty id = %d, %v; want 0, nil", affected, err)
	}
	if rec, err := alice.FindByID(ctx, "alice_trashed"); err != nil || rec != nil {
		t.Fatalf("trashed row visible = %#v, %v", rec, err)
	}
	// Opt-in visitor scope can delete visitor rows (baseline includeShareVisitor).
	if affected, err := aliceVisitor.Delete(ctx, "alice_visitor"); err != nil || affected != 1 {
		t.Fatalf("visitor-inclusive Delete = %d, %v; want 1, nil", affected, err)
	}

	if affected, err := alice.BatchDelete(ctx, nil); err != nil || affected != 0 {
		t.Fatalf("BatchDelete empty = %d, %v", affected, err)
	}
	insertTopicRow(t, topicFixture{ID: "alice_p1b", UserID: "alice", Title: ptr("p1b"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "alice_p3", UserID: "alice", Title: ptr("p3"), Favorite: boolPtr(false), CreatedAt: at})
	affected, err := alice.BatchDelete(ctx, []string{
		"alice_p1b", "alice_p3", "bob_p1", "alice_trashed", "missing",
	})
	if err != nil || affected != 2 {
		t.Fatalf("BatchDelete = %d, %v; want 2, nil", affected, err)
	}

	// DeleteAll only clears the caller's own live rows; bob's row survives.
	insertTopicRow(t, topicFixture{ID: "alice_p4", UserID: "alice", Title: ptr("p4"), Favorite: boolPtr(false), CreatedAt: at})
	affected, err = alice.DeleteAll(ctx)
	if err != nil || affected != 2 { // alice_p2 and alice_p4
		t.Fatalf("DeleteAll = %d, %v; want 2, nil", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_p1'`) != 1 {
		t.Fatal("DeleteAll removed another user's row")
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'alice_trashed'`) != 1 {
		t.Fatal("DeleteAll removed an already-trashed row")
	}
}

func TestTopicStoreWorkspaceDeleteAndBatchDeleteScopes(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	ws1 := ptr("ws1")
	ws2 := ptr("ws2")
	at := time.Date(2026, 7, 2, 9, 0, 0, 0, time.UTC)
	rows := []topicFixture{
		{ID: "alice_w_public", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_w_private", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("private"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_w_public", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_w_private", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("private"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_w_visitor", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at, SenderID: ptr("visitor")},
		{ID: "carol_ws2", UserID: "carol", WorkspaceID: ws2, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_personal", UserID: "alice", Favorite: boolPtr(false), CreatedAt: at},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}

	ctx := testContext(t)
	aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws1})

	if affected, err := aliceWS.Delete(ctx, "bob_w_private"); err != nil || affected != 0 {
		t.Fatalf("ws Delete teammate private = %d, %v; want 0", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "carol_ws2"); err != nil || affected != 0 {
		t.Fatalf("ws Delete other workspace = %d, %v; want 0", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "alice_personal"); err != nil || affected != 0 {
		t.Fatalf("ws Delete personal row = %d, %v; want 0", affected, err)
	}
	if affected, err := aliceWS.Delete(ctx, "alice_w_visitor"); err != nil || affected != 0 {
		t.Fatalf("ws Delete visitor = %d, %v; want 0", affected, err)
	}
	// Baseline TopicModel.delete uses ownership(): a visible teammate public
	// row is deletable at the model layer (router role check is elsewhere).
	if affected, err := aliceWS.Delete(ctx, "bob_w_public"); err != nil || affected != 1 {
		t.Fatalf("ws Delete teammate public = %d, %v; want 1", affected, err)
	}

	affected, err := aliceWS.BatchDelete(ctx, []string{
		"alice_w_public", "alice_w_private", "bob_w_private",
		"alice_w_visitor", "carol_ws2", "alice_personal", "missing",
	})
	if err != nil || affected != 2 {
		t.Fatalf("ws BatchDelete = %d, %v; want 2, nil", affected, err)
	}
	// DeleteAll in workspace only removes the caller's own live rows.
	insertTopicRow(t, topicFixture{ID: "bob_w_public2", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "alice_w_public2", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at})
	affected, err = aliceWS.DeleteAll(ctx)
	if err != nil || affected != 1 {
		t.Fatalf("ws DeleteAll = %d, %v; want 1, nil", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_w_public2'`) != 1 {
		t.Fatal("ws DeleteAll removed teammate public row")
	}
}

func TestTopicStoreBatchDeleteByParent(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	ws1 := ptr("ws1")
	insertSession(t, "ses_1", "bob", ws1)
	insertChatGroup(t, "grp_1", "bob", ws1, "public")
	insertAgent(t, "agt_1", "bob", ws1, "public")
	at := time.Date(2026, 7, 3, 9, 0, 0, 0, time.UTC)
	rows := []topicFixture{
		{ID: "alice_s1", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), SessionID: ptr("ses_1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_s1", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), SessionID: ptr("ses_1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_g1", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), GroupID: ptr("grp_1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_g1", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), GroupID: ptr("grp_1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_a1", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), AgentID: ptr("agt_1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_a1", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), AgentID: ptr("agt_1"), Favorite: boolPtr(false), CreatedAt: at},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}
	ctx := testContext(t)
	aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws1})

	if affected, err := aliceWS.BatchDeleteBySessionID(ctx, ptr("ses_1"), true); err != nil || affected != 1 {
		t.Fatalf("delete by session restrict = %d, %v; want 1", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_s1'`) != 1 {
		t.Fatal("restrict session delete removed teammate row")
	}
	if affected, err := aliceWS.BatchDeleteBySessionID(ctx, ptr("ses_1"), false); err != nil || affected != 1 {
		t.Fatalf("delete by session all = %d, %v; want 1", affected, err)
	}
	if affected, err := aliceWS.BatchDeleteByGroupID(ctx, ptr("grp_1"), true); err != nil || affected != 1 {
		t.Fatalf("delete by group restrict = %d, %v; want 1", affected, err)
	}
	if affected, err := aliceWS.BatchDeleteByGroupID(ctx, ptr("grp_1"), false); err != nil || affected != 1 {
		t.Fatalf("delete by group all = %d, %v; want 1", affected, err)
	}
	if affected, err := aliceWS.BatchDeleteByAgentID(ctx, "agt_1", true); err != nil || affected != 1 {
		t.Fatalf("delete by agent restrict = %d, %v; want 1", affected, err)
	}
	if affected, err := aliceWS.BatchDeleteByAgentID(ctx, "agt_1", false); err != nil || affected != 1 {
		t.Fatalf("delete by agent all = %d, %v; want 1", affected, err)
	}

	// Nil session matches the NULL-session branch only.
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertSession(t, "ses_other", "alice", nil)
	insertTopicRow(t, topicFixture{ID: "alice_null_ses", UserID: "alice", Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "alice_ses", UserID: "alice", SessionID: ptr("ses_other"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "bob_null_ses", UserID: "bob", Favorite: boolPtr(false), CreatedAt: at})
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	if affected, err := alice.BatchDeleteBySessionID(ctx, nil, false); err != nil || affected != 1 {
		t.Fatalf("delete nil session = %d, %v; want 1", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_null_ses'`) != 1 {
		t.Fatal("nil session delete removed bob's row")
	}
}

func TestTopicStoreSoftDeleteRestoreFindTrashedAndPurge(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	at := time.Date(2026, 7, 4, 9, 0, 0, 0, time.UTC)
	oldTrashAt := at.Add(-2 * time.Hour)
	rows := []topicFixture{
		{ID: "alice_p1", UserID: "alice", Title: ptr("alice p1"), Favorite: boolPtr(true), CreatedAt: at},
		{ID: "alice_p2", UserID: "alice", Title: ptr("alice p2"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_trashed", UserID: "alice", Title: ptr("alice trashed"), Favorite: boolPtr(false), CreatedAt: at, IsDeleted: boolPtr(true), DeletedAt: &oldTrashAt},
		{ID: "bob_p1", UserID: "bob", Title: ptr("bob p1"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_visitor", UserID: "alice", Title: ptr("alice visitor"), Favorite: boolPtr(false), CreatedAt: at, SenderID: ptr("visitor")},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}
	insertMessageForTopic(t, "msg_soft_1", "alice_p1", "alice")
	insertThreadForTopic(t, "thread_soft_1", "alice_p1", "alice")
	insertMessageForTopic(t, "msg_purge", "alice_p2", "alice")

	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	tDel := at.Add(5 * time.Hour)

	if records, err := alice.SoftDelete(ctx, nil, store.SoftDeleteOptions{DeletedAt: tDel}); err != nil || len(records) != 0 {
		t.Fatalf("SoftDelete empty = %#v, %v", records, err)
	}
	soft, err := alice.SoftDelete(ctx, []string{
		"alice_p1", "alice_trashed", "bob_p1", "alice_visitor", "missing",
	}, store.SoftDeleteOptions{DeletedAt: tDel})
	if err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	requireOrderedIDs(t, "soft deleted", topicIDs(soft), "alice_p1")
	if soft[0].DeletedAt == nil || !soft[0].DeletedAt.Equal(tDel) ||
		soft[0].IsDeleted == nil || !*soft[0].IsDeleted || !soft[0].SoftDeleted() {
		t.Fatalf("soft delete stamps wrong: %#v", soft[0])
	}
	if soft[0].Title == nil || *soft[0].Title != "alice p1" || soft[0].Favorite == nil || !*soft[0].Favorite {
		t.Fatalf("soft delete lost row fields: %#v", soft[0])
	}
	if rec, err := alice.FindByID(ctx, "alice_p1"); err != nil || rec != nil {
		t.Fatalf("soft-deleted row still visible = %#v, %v", rec, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'alice_p1'`) != 1 {
		t.Fatal("soft delete removed the row")
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = 'msg_soft_1'`) != 1 ||
		countRows(t, `SELECT count(*) FROM threads WHERE id = 'thread_soft_1'`) != 1 {
		t.Fatal("soft delete removed child rows")
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = 'msg_purge'`) != 1 {
		t.Fatal("unrelated child row removed by soft delete")
	}

	// Repeating soft delete with a different stamp leaves the row untouched.
	repeated, err := alice.SoftDelete(ctx, []string{"alice_p1"}, store.SoftDeleteOptions{
		DeletedAt: tDel.Add(time.Hour),
	})
	if err != nil || len(repeated) != 0 {
		t.Fatalf("repeat SoftDelete = %#v, %v; want empty", repeated, err)
	}
	trashed, err := alice.FindTrashedByIDs(ctx, []string{
		"alice_trashed", "alice_p1", "bob_p1", "alice_visitor", "alice_p1", "missing",
	})
	if err != nil {
		t.Fatalf("FindTrashedByIDs: %v", err)
	}
	requireOrderedIDs(t, "trashed rows", topicIDs(trashed), "alice_trashed", "alice_p1")
	if trashed[0].DeletedAt == nil || !trashed[0].DeletedAt.Equal(oldTrashAt) ||
		trashed[1].DeletedAt == nil || !trashed[1].DeletedAt.Equal(tDel) {
		t.Fatalf("trashed timestamps = %v / %v", trashed[0].DeletedAt, trashed[1].DeletedAt)
	}
	if recs, err := alice.FindTrashedByIDs(ctx, nil); err != nil || len(recs) != 0 {
		t.Fatalf("FindTrashedByIDs empty = %#v, %v", recs, err)
	}

	restored, err := alice.Restore(ctx, []string{
		"alice_p1", "alice_trashed", "bob_p1", "alice_visitor", "missing",
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := sortedStrings(topicIDs(restored)); !reflect.DeepEqual(got, []string{"alice_p1", "alice_trashed"}) {
		t.Fatalf("Restore ids = %v", got)
	}
	for _, rec := range restored {
		if rec.DeletedAt != nil || rec.IsDeleted != nil || rec.SoftDeleted() {
			t.Fatalf("restored row retains soft-delete stamp: %#v", rec)
		}
	}
	if rec, err := alice.FindByID(ctx, "alice_p1"); err != nil || rec == nil ||
		rec.Title == nil || *rec.Title != "alice p1" {
		t.Fatalf("restored row lookup = %#v, %v", rec, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'alice_p1' AND deleted_at IS NULL AND is_deleted IS NULL`) != 1 {
		t.Fatal("restored row columns are not NULL")
	}
	if recs, err := alice.Restore(ctx, nil); err != nil || len(recs) != 0 {
		t.Fatalf("Restore empty = %#v, %v", recs, err)
	}
	// Restoring a live row is a no-op.
	if live, err := alice.Restore(ctx, []string{"bob_p1"}); err != nil || len(live) != 0 {
		t.Fatalf("Restore live row = %#v, %v", live, err)
	}

	// Purge only removes trashed rows in scope and cascades child rows.
	if _, err := alice.SoftDelete(ctx, []string{"alice_p2"}, store.SoftDeleteOptions{DeletedAt: tDel}); err != nil {
		t.Fatalf("soft delete p2: %v", err)
	}
	removed, err := alice.Purge(ctx, []string{"alice_p2", "alice_p1", "bob_p1", "alice_visitor", "missing"})
	if err != nil {
		t.Fatalf("Purge: %v", err)
	}
	requireOrderedIDs(t, "purged ids", removed, "alice_p2")
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'alice_p2'`) != 0 {
		t.Fatal("purged row still present")
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = 'msg_purge'`) != 0 {
		t.Fatal("purge did not cascade to messages")
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'alice_p1'`) != 1 {
		t.Fatal("purge removed a live row")
	}
	if purged, err := alice.Purge(ctx, nil); err != nil || len(purged) != 0 {
		t.Fatalf("Purge empty = %v, %v", purged, err)
	}
	if recs, err := alice.FindTrashedByIDs(ctx, []string{"alice_p2"}); err != nil || len(recs) != 0 {
		t.Fatalf("FindTrashedByIDs after purge = %#v, %v", recs, err)
	}
}

func TestTopicStoreBulkSoftDeleteRestrictAndVisibility(t *testing.T) {
	seed := func(t *testing.T) (store.SoftDeleteOptions, []string) {
		t.Helper()
		resetDatabase(t)
		for _, id := range []string{"alice", "bob", "carol"} {
			insertUser(t, id)
		}
		insertWorkspace(t, "ws1", "alice")
		insertWorkspace(t, "ws2", "carol")
		ws1 := ptr("ws1")
		ws2 := ptr("ws2")
		at := time.Date(2026, 7, 5, 9, 0, 0, 0, time.UTC)
		rows := []topicFixture{
			{ID: "alice_public", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "alice_private", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("private"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "bob_public", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "bob_private", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("private"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "alice_visitor", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at, SenderID: ptr("visitor")},
			{ID: "carol_ws2", UserID: "carol", WorkspaceID: ws2, Visibility: ptr("public"), Favorite: boolPtr(false), CreatedAt: at},
		}
		for _, row := range rows {
			insertTopicRow(t, row)
		}
		return store.SoftDeleteOptions{DeletedAt: at.Add(time.Hour)}, []string{
			"alice_public", "alice_private", "bob_public", "bob_private",
			"alice_visitor", "carol_ws2",
		}
	}

	t.Run("restrictToCreator", func(t *testing.T) {
		opts, ids := seed(t)
		ctx := testContext(t)
		aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{
			UserID: "alice", WorkspaceID: ptr("ws1"),
		})
		opts.RestrictToCreator = true
		trashed, err := aliceWS.SoftDelete(ctx, ids, opts)
		if err != nil {
			t.Fatalf("restricted SoftDelete: %v", err)
		}
		requireIDSet(t, "restricted soft delete", topicIDs(trashed), "alice_public", "alice_private")
		if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_public' AND is_deleted IS NOT TRUE`) != 1 {
			t.Fatal("restricted soft delete trashed teammate public row")
		}
		// Restore brings both back.
		restored, err := aliceWS.Restore(ctx, []string{"alice_public", "alice_private"})
		if err != nil || len(restored) != 2 {
			t.Fatalf("restore = %#v, %v", topicIDs(restored), err)
		}
		// SoftDeleteAll mirrors mine() + notShareVisitor: only the caller's live rows.
		all, err := aliceWS.SoftDeleteAll(ctx, opts)
		if err != nil {
			t.Fatalf("SoftDeleteAll: %v", err)
		}
		requireIDSet(t, "SoftDeleteAll workspace", topicIDs(all), "alice_public", "alice_private")
		if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_public' AND is_deleted IS NOT TRUE`) != 1 {
			t.Fatal("SoftDeleteAll trashed teammate row")
		}
	})

	t.Run("ownershipAndRestoreScope", func(t *testing.T) {
		opts, ids := seed(t)
		ctx := testContext(t)
		aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{
			UserID: "alice", WorkspaceID: ptr("ws1"),
		})
		trashed, err := aliceWS.SoftDelete(ctx, ids, opts)
		if err != nil {
			t.Fatalf("workspace SoftDelete: %v", err)
		}
		// ownership() in workspace covers visible public rows of teammates,
		// private rows of other members, the visitor row and other workspaces
		// are excluded.
		requireIDSet(t, "workspace ownership soft delete", topicIDs(trashed),
			"alice_public", "alice_private", "bob_public")
		if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_private' AND is_deleted IS NOT TRUE`) != 1 {
			t.Fatal("workspace soft delete trashed teammate private row")
		}
		if countRows(t, `SELECT count(*) FROM topics WHERE id = 'carol_ws2' AND is_deleted IS NOT TRUE`) != 1 {
			t.Fatal("workspace soft delete trashed other workspace row")
		}
		if countRows(t, `SELECT count(*) FROM topics WHERE id = 'alice_visitor' AND is_deleted IS NOT TRUE`) != 1 {
			t.Fatal("workspace soft delete trashed visitor row")
		}
		// Restore is trashScope (visibility/workspace/visitor), not creator
		// restricted: bob can restore alice's public row but not her private
		// row or another workspace's row.
		bobWS := store.NewTopicStore(testDB, store.TopicStoreOptions{
			UserID: "bob", WorkspaceID: ptr("ws1"),
		})
		restored, err := bobWS.Restore(ctx,
			[]string{"alice_public", "alice_private", "carol_ws2"})
		if err != nil {
			t.Fatalf("bob restore: %v", err)
		}
		requireOrderedIDs(t, "bob restore visible", topicIDs(restored), "alice_public")
	})

	t.Run("softDeleteByParentAndPersonal", func(t *testing.T) {
		resetDatabase(t)
		insertUser(t, "alice")
		insertUser(t, "bob")
		insertSession(t, "ses_1", "alice", nil)
		insertChatGroup(t, "grp_1", "alice", nil, "public")
		at := time.Date(2026, 7, 6, 9, 0, 0, 0, time.UTC)
		rows := []topicFixture{
			{ID: "alice_ses", UserID: "alice", SessionID: ptr("ses_1"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "bob_ses", UserID: "bob", SessionID: ptr("ses_1"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "alice_null_ses", UserID: "alice", Favorite: boolPtr(false), CreatedAt: at},
			{ID: "alice_grp", UserID: "alice", GroupID: ptr("grp_1"), Favorite: boolPtr(false), CreatedAt: at},
			{ID: "alice_other", UserID: "alice", Favorite: boolPtr(false), CreatedAt: at},
		}
		for _, row := range rows {
			insertTopicRow(t, row)
		}
		ctx := testContext(t)
		alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
		opts := store.SoftDeleteOptions{DeletedAt: at.Add(time.Hour)}
		bySession, err := alice.SoftDeleteBySessionID(ctx, ptr("ses_1"), opts)
		if err != nil {
			t.Fatalf("SoftDeleteBySessionID: %v", err)
		}
		requireOrderedIDs(t, "soft delete by session", topicIDs(bySession), "alice_ses")
		nullSession, err := alice.SoftDeleteBySessionID(ctx, nil, opts)
		if err != nil {
			t.Fatalf("SoftDeleteBySessionID nil: %v", err)
		}
		// matchSession(nil) checks session_id IS NULL only (session_id-null rows
		// also include the group-only and plain rows).
		requireIDSet(t, "soft delete nil session", topicIDs(nullSession),
			"alice_null_ses", "alice_grp", "alice_other")
		byGroup, err := alice.SoftDeleteByGroupID(ctx, ptr("grp_1"), opts)
		if err != nil {
			t.Fatalf("SoftDeleteByGroupID: %v", err)
		}
		if len(byGroup) != 0 {
			t.Fatalf("SoftDeleteByGroupID after nil-session sweep = %v, want empty", topicIDs(byGroup))
		}
		if countRows(t, `SELECT count(*) FROM topics WHERE id = 'bob_ses' AND is_deleted IS NOT TRUE`) != 1 {
			t.Fatal("soft delete by session trashed bob's row")
		}
		// SoftDeleteAll on personal scope trashes remaining caller rows.
		all, err := alice.SoftDeleteAll(ctx, opts)
		if err != nil || len(all) != 0 {
			t.Fatalf("SoftDeleteAll personal after sweeps = %v, %v", topicIDs(all), err)
		}
		// Cross-user Purge does nothing; alice can still purge her trashed rows.
		bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
		if purged, err := bob.Purge(ctx, []string{"alice_ses"}); err != nil || len(purged) != 0 {
			t.Fatalf("cross-user purge = %v, %v", purged, err)
		}
	})
}
