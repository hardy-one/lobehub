package store_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func newUserMemoryFtsOutboxStore() *store.UserMemoryStore {
	return store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{UserID: "alice"})
}

func TestUserMemoryFtsOutboxParentAndFanoutWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := newUserMemoryFtsOutboxStore()

	parent, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		ID:          "mem_fts_parent",
		Title:       ptr("Alpha"),
		MemoryLayer: ptr("context"),
	})
	if err != nil {
		t.Fatalf("CreateMemory: %v", err)
	}
	rows := fetchAllFtsOutboxRows(t)
	requireFtsOutboxOnly(t, rows, "userMemories:"+parent.ID)
	requireFtsOutboxRow(t, rows, "userMemories", parent.ID, 10)

	contextMemory, contextRecord, err := alice.CreateContextMemory(
		ctx,
		store.CreateUserMemoryContextInput{
			Base: store.CreateUserMemoryInput{
				ID:          "mem_fts_context_parent",
				Title:       ptr("Context parent"),
				MemoryLayer: ptr("context"),
			},
			Title:       ptr("Context child"),
			Description: ptr("Description"),
		},
	)
	if err != nil {
		t.Fatalf("CreateContextMemory: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	parentCreated := requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 10)
	requireFtsOutboxRow(t, rows, "memoryContexts", contextRecord.ID, 10)

	if _, err := alice.UpdateMemory(ctx, contextMemory.ID, store.UserMemoryUpdate{
		Title: store.SetOptional(ptr("Beta")),
	}); err != nil {
		t.Fatalf("UpdateMemory title: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	updatedParent := requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 10)
	updatedContext := requireFtsOutboxRow(t, rows, "memoryContexts", contextRecord.ID, 10)
	if updatedParent.Revision <= parentCreated.Revision {
		t.Fatalf("parent revision did not advance: %d -> %d", parentCreated.Revision, updatedParent.Revision)
	}
	parentRev := requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 10).Revision
	contextRev := updatedContext.Revision

	if _, err := alice.UpdateMemory(ctx, contextMemory.ID, store.UserMemoryUpdate{
		State: store.SetOptional(ptr("archived")),
	}); err != nil {
		t.Fatalf("UpdateMemory state: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	stateParent := requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 10)
	stateContext := requireFtsOutboxRow(t, rows, "memoryContexts", contextRecord.ID, 10)
	if stateParent.Revision <= parentRev {
		t.Fatalf("state update did not advance parent revision: %d -> %d", parentRev, stateParent.Revision)
	}
	if stateContext.Revision != contextRev {
		t.Fatalf("state-only update fanned out: %d -> %d", contextRev, stateContext.Revision)
	}

	if _, err := alice.TrashMemory(ctx, contextMemory.ID); err != nil {
		t.Fatalf("TrashMemory: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	trashed := requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 10)
	trashedContext := requireFtsOutboxRow(t, rows, "memoryContexts", contextRecord.ID, 10)
	if trashed.Revision <= stateParent.Revision {
		t.Fatalf("trash did not advance parent revision: %d -> %d", stateParent.Revision, trashed.Revision)
	}
	if trashedContext.Revision != contextRev {
		t.Fatalf("trash fanned out to context: %d -> %d", contextRev, trashedContext.Revision)
	}

	if _, err := alice.RestoreMemory(ctx, contextMemory.ID); err != nil {
		t.Fatalf("RestoreMemory: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	restored := requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 10)
	if restored.Revision <= trashed.Revision {
		t.Fatalf("restore did not advance parent revision: %d -> %d", trashed.Revision, restored.Revision)
	}

	if deleted, err := alice.DeleteMemory(ctx, contextMemory.ID); err != nil || !deleted {
		t.Fatalf("DeleteMemory: deleted=%v err=%v", deleted, err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 0)
	requireFtsOutboxRow(t, rows, "memoryContexts", contextRecord.ID, 0)
}

func TestUserMemoryFtsOutboxChildLifecycleWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := newUserMemoryFtsOutboxStore()

	memory, activity, err := alice.CreateActivityMemory(
		ctx,
		store.CreateUserMemoryActivityInput{
			Base: store.CreateUserMemoryInput{
				Title:       ptr("Activity parent"),
				MemoryLayer: ptr("activity"),
			},
			Type:      "meeting",
			Narrative: ptr("narrative"),
		},
	)
	if err != nil {
		t.Fatalf("CreateActivityMemory: %v", err)
	}
	rows := fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, "userMemories", memory.ID, 10)
	requireFtsOutboxRow(t, rows, "memoryActivities", activity.ID, 10)
	createdParent := requireFtsOutboxRow(t, rows, "userMemories", memory.ID, 10)
	createdChild := requireFtsOutboxRow(t, rows, "memoryActivities", activity.ID, 10)

	if ok, err := alice.UpdateActivity(ctx, activity.ID, store.UserMemoryActivityUpdate{
		Narrative: store.SetOptional(ptr("updated narrative")),
	}); err != nil || !ok {
		t.Fatalf("UpdateActivity: ok=%v err=%v", ok, err)
	}
	rows = fetchAllFtsOutboxRows(t)
	updatedChild := requireFtsOutboxRow(t, rows, "memoryActivities", activity.ID, 10)
	if updatedChild.Revision <= createdChild.Revision {
		t.Fatalf("activity revision did not advance: %d -> %d", createdChild.Revision, updatedChild.Revision)
	}
	if got := requireFtsOutboxRow(t, rows, "userMemories", memory.ID, 10); got.Revision != createdParent.Revision {
		t.Fatalf("child update changed parent revision: %d -> %d", createdParent.Revision, got.Revision)
	}

	if ok, err := alice.DeleteActivity(ctx, activity.ID); err != nil || !ok {
		t.Fatalf("DeleteActivity: ok=%v err=%v", ok, err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, "userMemories", memory.ID, 0)
	requireFtsOutboxRow(t, rows, "memoryActivities", activity.ID, 0)
}

func TestUserMemoryFtsOutboxDeleteContextAndAllWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := newUserMemoryFtsOutboxStore()

	contextMemory, contextRecord, err := alice.CreateContextMemory(
		ctx,
		store.CreateUserMemoryContextInput{
			Base: store.CreateUserMemoryInput{
				ID:          "mem_fts_del_context",
				Title:       ptr("Context parent"),
				MemoryLayer: ptr("context"),
			},
			Title: ptr("Context child"),
		},
	)
	if err != nil {
		t.Fatalf("CreateContextMemory: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)

	if deleted, err := alice.DeleteContext(ctx, contextRecord.ID); err != nil || !deleted {
		t.Fatalf("DeleteContext: deleted=%v err=%v", deleted, err)
	}
	rows := fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, "memoryContexts", contextRecord.ID, 0)
	requireFtsOutboxRow(t, rows, "userMemories", contextMemory.ID, 0)

	other, otherContext, err := alice.CreateContextMemory(
		ctx,
		store.CreateUserMemoryContextInput{
			Base: store.CreateUserMemoryInput{
				ID:          "mem_fts_delete_all",
				Title:       ptr("Delete all parent"),
				MemoryLayer: ptr("context"),
			},
			Title: ptr("Delete all context"),
		},
	)
	if err != nil {
		t.Fatalf("CreateContextMemory (delete all): %v", err)
	}
	persona, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona: "persona text",
		Profile: "default",
	})
	if err != nil {
		t.Fatalf("UpsertPersona: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, "personaDocuments", persona.Document.ID, 10)
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)

	if _, err := alice.DeleteAllMemories(ctx); err != nil {
		t.Fatalf("DeleteAllMemories: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, "userMemories", other.ID, 0)
	requireFtsOutboxRow(t, rows, "memoryContexts", otherContext.ID, 0)
	requireFtsOutboxRow(t, rows, "personaDocuments", persona.Document.ID, 0)
}

func TestUserMemoryFtsOutboxPersonaDeleteWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := newUserMemoryFtsOutboxStore()

	upserted, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona: "persona text",
		Profile: "default",
	})
	if err != nil {
		t.Fatalf("UpsertPersona: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	if _, err := alice.UpsertPersona(ctx, store.UpsertPersonaParams{
		Persona: "persona text",
		Profile: "default",
	}); err != nil {
		t.Fatalf("UpsertPersona unchanged: %v", err)
	}
	if rows := fetchAllFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("unchanged persona wrote outbox rows: %v", rows)
	}
	if deleted, err := alice.DeletePersona(ctx, "default"); err != nil || !deleted {
		t.Fatalf("DeletePersona: deleted=%v err=%v", deleted, err)
	}
	requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), "personaDocuments", upserted.Document.ID, 0,
	)
}

func TestUserMemoryFtsOutboxRollsBackOnEnqueueFailure(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := newUserMemoryFtsOutboxStore()

	execSQL(t, `CREATE OR REPLACE FUNCTION test_fail_user_memory_outbox() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'user memory outbox failure';
		END;
		$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_user_memory_outbox ON fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_user_memory_outbox
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_user_memory_outbox()`)
	defer func() {
		_, _ = testDB.ExecContext(
			context.Background(),
			`DROP TRIGGER IF EXISTS test_fail_user_memory_outbox ON fts_search_sync_outbox`,
		)
	}()

	if _, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		ID:    "mem_fts_fail",
		Title: ptr("Fail"),
	}); err == nil {
		t.Fatal("CreateMemory succeeded despite outbox failure")
	}
	var count int
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM user_memories WHERE id = 'mem_fts_fail'`,
	).Scan(&count); err != nil {
		t.Fatalf("count user memories: %v", err)
	}
	if count != 0 {
		t.Fatalf("user memory survived outbox failure: count=%d", count)
	}
	if _, _, err := alice.CreateContextMemory(ctx, store.CreateUserMemoryContextInput{
		Base: store.CreateUserMemoryInput{
			ID:    "mem_fts_fail_context",
			Title: ptr("Fail context"),
		},
	}); err == nil {
		t.Fatal("CreateContextMemory succeeded despite outbox failure")
	}
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM user_memories_contexts WHERE user_memory_id = 'mem_fts_fail_context'`,
	).Scan(&count); err != nil {
		t.Fatalf("count context rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("context row survived outbox failure: count=%d", count)
	}

	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_user_memory_outbox ON fts_search_sync_outbox`)
	memory, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		ID:    "mem_fts_rollback",
		Title: ptr("Before"),
	})
	if err != nil {
		t.Fatalf("CreateMemory before rollback: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_user_memory_outbox
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_user_memory_outbox()`)

	if _, err := alice.UpdateMemory(ctx, memory.ID, store.UserMemoryUpdate{
		Title: store.SetOptional(ptr("After")),
	}); err == nil {
		t.Fatal("UpdateMemory succeeded despite outbox failure")
	}
	var title string
	if err := testDB.QueryRowContext(
		ctx, `SELECT title FROM user_memories WHERE id = $1`, memory.ID,
	).Scan(&title); err != nil {
		t.Fatalf("load user memory title: %v", err)
	}
	if title != "Before" {
		t.Fatalf("title changed despite rollback: %q", title)
	}

	if deleted, err := alice.DeleteMemory(ctx, memory.ID); err == nil || deleted {
		t.Fatalf("DeleteMemory should fail: deleted=%v err=%v", deleted, err)
	}
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM user_memories WHERE id = $1`, memory.ID,
	).Scan(&count); err != nil {
		t.Fatalf("count rolled-back memory: %v", err)
	}
	if count != 1 {
		t.Fatalf("user memory delete was not rolled back: count=%d", count)
	}
}
