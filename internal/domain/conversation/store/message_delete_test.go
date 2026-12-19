package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestMessageStoreDeleteSingleAndBatch(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_del", UserID: "alice"})
	insertMessageFixture(t, messageFixture{ID: "p", UserID: "alice", TopicID: ptr("tpc_del"), CreatedAt: messageTime(0)})
	insertMessageFixture(t, messageFixture{
		ID: "r", UserID: "alice", TopicID: ptr("tpc_del"), ParentID: ptr("p"),
		Tools:     []any{map[string]any{"id": "call_1", "identifier": "search"}},
		CreatedAt: messageTime(time.Minute),
	})
	insertMessageFixture(t, messageFixture{
		ID: "c", UserID: "alice", TopicID: ptr("tpc_del"), ParentID: ptr("r"),
		CreatedAt: messageTime(2 * time.Minute),
	})
	insertMessageFixture(t, messageFixture{
		ID: "tc", UserID: "alice", Role: "tool", CreatedAt: messageTime(3 * time.Minute),
	})
	insertMessagePluginFixture(t, "tc", "call_1", "alice", nil)
	insertMessageFixture(t, messageFixture{ID: "bob_msg", UserID: "bob", CreatedAt: messageTime(4 * time.Minute)})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	deleted, err := s.Delete(ctx, "r")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("Delete affected = %d, want 2 (target + companion)", deleted)
	}
	if queryMessageExists(t, "r") || queryMessageExists(t, "tc") {
		t.Fatal("target or companion still exists after Delete")
	}
	if parent := queryMessageParent(t, "c"); parent == nil || *parent != "p" {
		t.Fatalf("child parent after Delete = %v, want p", parent)
	}
	var pluginCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM message_plugins WHERE id = 'tc'`).Scan(&pluginCount); err != nil {
		t.Fatalf("count plugins: %v", err)
	}
	if pluginCount != 0 {
		t.Fatalf("companion plugin rows = %d, want cascade 0", pluginCount)
	}
	if !queryMessageExists(t, "p") || !queryMessageExists(t, "bob_msg") {
		t.Fatal("unrelated rows were removed")
	}
	if again, err := s.Delete(ctx, "r"); err != nil || again != 0 {
		t.Fatalf("delete absent = %d, %v", again, err)
	}
	if cross, err := s.Delete(ctx, "bob_msg"); err != nil || cross != 0 {
		t.Fatalf("delete cross-user = %d, %v", cross, err)
	}

	// Batch delete re-parents children of deleted nodes to the nearest
	// surviving ancestor, collapsing chains of deleted nodes.
	insertMessageFixture(t, messageFixture{ID: "a", UserID: "alice", TopicID: ptr("tpc_del"), ParentID: ptr("p"), CreatedAt: messageTime(5 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "b", UserID: "alice", TopicID: ptr("tpc_del"), ParentID: ptr("a"), CreatedAt: messageTime(6 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "d", UserID: "alice", TopicID: ptr("tpc_del"), ParentID: ptr("b"), CreatedAt: messageTime(7 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "e", UserID: "alice", TopicID: ptr("tpc_del"), ParentID: ptr("d"), CreatedAt: messageTime(8 * time.Minute)})
	batchDeleted, err := s.DeleteMany(ctx, []string{"a", "b", "bob_msg", "missing"})
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}
	if batchDeleted != 2 {
		t.Fatalf("DeleteMany affected = %d, want 2", batchDeleted)
	}
	if queryMessageExists(t, "a") || queryMessageExists(t, "b") {
		t.Fatal("batch deleted rows still exist")
	}
	if parent := queryMessageParent(t, "d"); parent == nil || *parent != "p" {
		t.Fatalf("d parent after batch = %v, want p", parent)
	}
	if parent := queryMessageParent(t, "e"); parent == nil || *parent != "d" {
		t.Fatalf("e parent after batch = %v, want d", parent)
	}
	if cross, err := s.DeleteMany(ctx, []string{"bob_msg"}); err != nil || cross != 0 {
		t.Fatalf("DeleteMany cross-user = %d, %v", cross, err)
	}
	if empty, err := s.DeleteMany(ctx, nil); err != nil || empty != 0 {
		t.Fatalf("DeleteMany empty = %d, %v", empty, err)
	}
}

func TestMessageStoreDeleteAll(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_visitor", UserID: "alice", SenderID: ptr("visitor"), WorkspaceID: ptr("ws1")})

	insertMessageFixture(t, messageFixture{ID: "a1", UserID: "alice"})
	insertMessageFixture(t, messageFixture{ID: "a2", UserID: "alice"})
	insertMessageFixture(t, messageFixture{ID: "a_ws", UserID: "alice", WorkspaceID: ptr("ws1")})
	insertMessageFixture(t, messageFixture{ID: "bob_personal", UserID: "bob"})
	insertMessageFixture(t, messageFixture{ID: "bob_ws", UserID: "bob", WorkspaceID: ptr("ws1")})
	insertMessageFixture(t, messageFixture{
		ID: "visitor_msg", UserID: "alice", WorkspaceID: ptr("ws1"), TopicID: ptr("tpc_visitor"),
	})

	ctx := testContext(t)
	personal := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})
	deleted, err := personal.DeleteAll(ctx)
	if err != nil {
		t.Fatalf("DeleteAll personal: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("personal DeleteAll = %d, want 2", deleted)
	}
	if !queryMessageExists(t, "a_ws") || !queryMessageExists(t, "bob_personal") ||
		!queryMessageExists(t, "bob_ws") || !queryMessageExists(t, "visitor_msg") {
		t.Fatal("personal DeleteAll touched out-of-scope rows")
	}

	workspaceStore := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"),
	})
	deleted, err = workspaceStore.DeleteAll(ctx)
	if err != nil {
		t.Fatalf("DeleteAll workspace: %v", err)
	}
	// Workspace ownership spans workspace rows (including bob_ws) but excludes
	// the agent-share visitor topic message.
	if deleted != 2 {
		t.Fatalf("workspace DeleteAll = %d, want 2", deleted)
	}
	if queryMessageExists(t, "a_ws") || queryMessageExists(t, "bob_ws") {
		t.Fatal("workspace DeleteAll left workspace rows")
	}
	if !queryMessageExists(t, "bob_personal") || !queryMessageExists(t, "visitor_msg") {
		t.Fatal("workspace DeleteAll touched out-of-scope rows")
	}
}

func TestMessageStoreSoftDeleteRestoreAndPurge(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertProject(t, "prj_proj", "alice", nil)
	insertTopicRow(t, topicFixture{ID: "tpc_proj", UserID: "alice", ProjectID: ptr("prj_proj")})
	insertMessageFixture(t, messageFixture{ID: "p", UserID: "alice", TopicID: ptr("tpc_proj"), CreatedAt: messageTime(0)})
	insertMessageFixture(t, messageFixture{
		ID: "r", UserID: "alice", TopicID: ptr("tpc_proj"), ParentID: ptr("p"),
		Tools:     []any{map[string]any{"id": "call_1"}},
		CreatedAt: messageTime(time.Minute),
	})
	insertMessageFixture(t, messageFixture{
		ID: "c", UserID: "alice", TopicID: ptr("tpc_proj"), ParentID: ptr("r"),
		CreatedAt: messageTime(2 * time.Minute),
	})
	insertMessageFixture(t, messageFixture{
		ID: "tc", UserID: "alice", Role: "tool", Content: ptr("result"), CreatedAt: messageTime(3 * time.Minute),
	})
	insertMessagePluginFixture(t, "tc", "call_1", "alice", nil)
	insertMessageFixture(t, messageFixture{ID: "u", UserID: "alice", CreatedAt: messageTime(4 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "bob_msg", UserID: "bob", CreatedAt: messageTime(5 * time.Minute)})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})
	stamp := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)

	entries, err := s.SoftDelete(ctx, []string{"r"}, store.MessageSoftDeleteOptions{DeletedAt: stamp})
	if err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("SoftDelete entries = %d, want 2: %#v", len(entries), entries)
	}
	var requested, companion *store.SoftDeletedMessage
	for _, entry := range entries {
		if entry.ID == "r" {
			requested = entry
		}
		if entry.ID == "tc" {
			companion = entry
		}
	}
	if requested == nil || companion == nil {
		t.Fatalf("SoftDelete entries missing r/tc: %#v, %#v", requested, companion)
	}
	if requested.IsCompanion || len(requested.ChildIDs) != 1 || requested.ChildIDs[0] != "c" {
		t.Fatalf("requested entry = %#v", requested)
	}
	if requested.ProjectID == nil || *requested.ProjectID != "prj_proj" ||
		requested.TopicID == nil || *requested.TopicID != "tpc_proj" ||
		requested.ParentID == nil || *requested.ParentID != "p" {
		t.Fatalf("requested entry refs = %#v", requested)
	}
	if !companion.IsCompanion || companion.OwnerID == nil || *companion.OwnerID != "r" {
		t.Fatalf("companion entry = %#v", companion)
	}
	deletedAt, isDeleted := queryMessageDeleted(t, "r")
	if !deletedAt.Valid || !deletedAt.Time.Equal(stamp) || !isDeleted.Valid || !isDeleted.Bool {
		t.Fatalf("r deleted columns = %v/%v", deletedAt, isDeleted)
	}
	deletedAt, isDeleted = queryMessageDeleted(t, "tc")
	if !deletedAt.Valid || !deletedAt.Time.Equal(stamp) || !isDeleted.Valid || !isDeleted.Bool {
		t.Fatalf("tc deleted columns = %v/%v", deletedAt, isDeleted)
	}
	if parent := queryMessageParent(t, "c"); parent == nil || *parent != "p" {
		t.Fatalf("c parent after soft delete = %v, want p", parent)
	}
	if _, isDeleted := queryMessageDeleted(t, "u"); isDeleted.Valid {
		t.Fatalf("unrelated row stamped: %v", isDeleted)
	}

	again, err := s.SoftDelete(ctx, []string{"r"}, store.MessageSoftDeleteOptions{DeletedAt: stamp.Add(time.Hour)})
	if err != nil || len(again) != 0 {
		t.Fatalf("repeated SoftDelete = %#v, %v", again, err)
	}
	cross, err := s.SoftDelete(ctx, []string{"bob_msg"}, store.MessageSoftDeleteOptions{})
	if err != nil || len(cross) != 0 {
		t.Fatalf("cross-user SoftDelete = %#v, %v", cross, err)
	}

	trashed, err := s.FindTrashedByIDs(ctx, []string{"tc", "r", "r", "u", "missing"})
	if err != nil {
		t.Fatalf("FindTrashedByIDs: %v", err)
	}
	if got := messageIDs(trashed); len(got) != 2 || got[0] != "tc" || got[1] != "r" {
		t.Fatalf("FindTrashedByIDs = %v", got)
	}
	trashedCross, err := s.FindTrashedByIDs(ctx, []string{"r"})
	if err != nil || len(trashedCross) != 1 {
		t.Fatalf("FindTrashedByIDs own = %#v, %v", trashedCross, err)
	}
	bobStore := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "bob"})
	if bobTrashed, err := bobStore.FindTrashedByIDs(ctx, []string{"r"}); err != nil || len(bobTrashed) != 0 {
		t.Fatalf("bob FindTrashedByIDs = %#v, %v", bobTrashed, err)
	}

	restored, err := s.Restore(ctx, []store.RestoreMessageEntry{
		{ID: "r", ChildIDs: []string{"c"}},
		{ID: "tc"},
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := messageIDs(restored); len(got) != 2 || got[0] != "r" || got[1] != "tc" {
		t.Fatalf("Restore order = %v", got)
	}
	for _, id := range []string{"r", "tc"} {
		deletedAt, isDeleted := queryMessageDeleted(t, id)
		if deletedAt.Valid || isDeleted.Valid {
			t.Fatalf("%s restore stamps = %v/%v, want NULL/NULL", id, deletedAt, isDeleted)
		}
	}
	if parent := queryMessageParent(t, "c"); parent == nil || *parent != "r" {
		t.Fatalf("c parent after restore = %v, want r", parent)
	}
	if again, err := s.Restore(ctx, []store.RestoreMessageEntry{{ID: "r"}}); err != nil || len(again) != 0 {
		t.Fatalf("Restore live row = %#v, %v", again, err)
	}

	// Soft delete again, then purge only trashed rows.
	if _, err := s.SoftDelete(ctx, []string{"r"}, store.MessageSoftDeleteOptions{DeletedAt: stamp}); err != nil {
		t.Fatalf("SoftDelete before purge: %v", err)
	}
	removed, err := s.Purge(ctx, []string{"r", "u", "bob_msg", "missing"})
	if err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if len(removed) != 1 || removed[0] != "r" {
		t.Fatalf("Purge removed = %v, want [r]", removed)
	}
	if queryMessageExists(t, "r") || !queryMessageExists(t, "u") || !queryMessageExists(t, "bob_msg") {
		t.Fatal("Purge removed live or out-of-scope rows")
	}
	if !queryMessageExists(t, "tc") {
		t.Fatal("companion tc was not purged without being named")
	}
	if empty, err := s.SoftDelete(ctx, nil, store.MessageSoftDeleteOptions{}); err != nil || len(empty) != 0 {
		t.Fatalf("SoftDelete empty = %#v, %v", empty, err)
	}
	if empty, err := s.FindTrashedByIDs(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("FindTrashedByIDs empty = %#v, %v", empty, err)
	}
	if empty, err := s.Purge(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("Purge empty = %#v, %v", empty, err)
	}
	if empty, err := s.Restore(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("Restore empty = %#v, %v", empty, err)
	}
}

func TestMessageStoreNilDBClosedAndCanceled(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)

	nilStore := store.NewMessageStore(nil, store.MessageStoreOptions{UserID: "alice"})
	var nilReceiver *store.MessageStore
	checks := []struct {
		name string
		call func() error
	}{
		{"Create", func() error { _, err := nilStore.Create(ctx, store.CreateMessageInput{Role: "user"}); return err }},
		{"BatchCreate", func() error {
			_, err := nilStore.BatchCreate(ctx, []store.CreateMessageInput{{Role: "user"}})
			return err
		}},
		{"FindByID", func() error { _, err := nilStore.FindByID(ctx, "m"); return err }},
		{"FindByIDs", func() error { _, err := nilStore.FindByIDs(ctx, []string{"m"}); return err }},
		{"FindByClientID", func() error { _, err := nilStore.FindByClientID(ctx, "c"); return err }},
		{"Query", func() error { _, err := nilStore.Query(ctx, store.QueryMessagesParams{}); return err }},
		{"QueryBySessionID", func() error { _, err := nilStore.QueryBySessionID(ctx, nil); return err }},
		{"QueryTopicMessageTree", func() error { _, err := nilStore.QueryTopicMessageTree(ctx, "t", nil); return err }},
		{"Children", func() error { _, err := nilStore.Children(ctx, "m"); return err }},
		{"IsDescendantOf", func() error { _, err := nilStore.IsDescendantOf(ctx, "t", "a", "d"); return err }},
		{"Update", func() error { _, err := nilStore.Update(ctx, "m", store.MessageUpdate{}); return err }},
		{"UpdateMetadata", func() error { _, err := nilStore.UpdateMetadata(ctx, "m", map[string]any{}); return err }},
		{"Delete", func() error { _, err := nilStore.Delete(ctx, "m"); return err }},
		{"DeleteMany", func() error { _, err := nilStore.DeleteMany(ctx, []string{"m"}); return err }},
		{"DeleteAll", func() error { _, err := nilStore.DeleteAll(ctx); return err }},
		{"SoftDelete", func() error {
			_, err := nilStore.SoftDelete(ctx, []string{"m"}, store.MessageSoftDeleteOptions{})
			return err
		}},
		{"Restore", func() error { _, err := nilStore.Restore(ctx, []store.RestoreMessageEntry{{ID: "m"}}); return err }},
		{"FindTrashedByIDs", func() error { _, err := nilStore.FindTrashedByIDs(ctx, []string{"m"}); return err }},
		{"Purge", func() error { _, err := nilStore.Purge(ctx, []string{"m"}); return err }},
		{"nil receiver", func() error { _, err := nilReceiver.FindByID(ctx, "m"); return err }},
	}
	for _, check := range checks {
		if err := check.call(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s err = %v, want ErrNilDB", check.name, err)
		}
	}

	// Empty inputs do not query the database: they work on a closed pool.
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open closed db: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	closedStore := store.NewMessageStore(closedDB, store.MessageStoreOptions{UserID: "alice"})
	if records, err := closedStore.FindByIDs(ctx, nil); err != nil || len(records) != 0 {
		t.Fatalf("closed FindByIDs = %#v, %v", records, err)
	}
	if records, err := closedStore.BatchCreate(ctx, nil); err != nil || len(records) != 0 {
		t.Fatalf("closed BatchCreate = %#v, %v", records, err)
	}
	if entries, err := closedStore.SoftDelete(ctx, nil, store.MessageSoftDeleteOptions{}); err != nil || len(entries) != 0 {
		t.Fatalf("closed SoftDelete = %#v, %v", entries, err)
	}
	if records, err := closedStore.Restore(ctx, nil); err != nil || len(records) != 0 {
		t.Fatalf("closed Restore = %#v, %v", records, err)
	}
	if records, err := closedStore.FindTrashedByIDs(ctx, nil); err != nil || len(records) != 0 {
		t.Fatalf("closed FindTrashedByIDs = %#v, %v", records, err)
	}
	if ids, err := closedStore.Purge(ctx, nil); err != nil || len(ids) != 0 {
		t.Fatalf("closed Purge = %#v, %v", ids, err)
	}
	if records, err := closedStore.Children(ctx, ""); err != nil || len(records) != 0 {
		t.Fatalf("closed Children = %#v, %v", records, err)
	}
	if nodes, err := closedStore.QueryTopicMessageTree(ctx, "", nil); err != nil || len(nodes) != 0 {
		t.Fatalf("closed QueryTopicMessageTree = %#v, %v", nodes, err)
	}
	if hit, err := closedStore.IsDescendantOf(ctx, "", "", ""); err != nil || hit {
		t.Fatalf("closed IsDescendantOf = %v, %v", hit, err)
	}
	if record, err := closedStore.FindByID(ctx, ""); err != nil || record != nil {
		t.Fatalf("closed FindByID empty = %#v, %v", record, err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})
	if _, err := s.Query(canceledCtx, store.QueryMessagesParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Query err = %v", err)
	}
	if _, err := s.DeleteAll(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteAll err = %v", err)
	}
	if _, err := s.UpdateMetadata(canceledCtx, "m", map[string]any{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateMetadata err = %v", err)
	}
}
