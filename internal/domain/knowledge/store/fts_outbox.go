package store

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// FileFtsOutboxEntity and KnowledgeBaseFtsOutboxEntity are the baseline
// fts_search_sync_outbox entities for files and knowledgeBases rows. Document
// rows use DocumentFtsOutboxEntity (document_fts_outbox.go).
const (
	FileFtsOutboxEntity             = "files"
	KnowledgeBaseFtsOutboxEntity    = "knowledgeBases"
	UserMemoryFtsOutboxEntity       = "userMemories"
	MemoryContextFtsOutboxEntity    = "memoryContexts"
	MemoryPreferenceFtsOutboxEntity = "memoryPreferences"
	MemoryActivityFtsOutboxEntity   = "memoryActivities"
	MemoryIdentityFtsOutboxEntity   = "memoryIdentities"
	MemoryExperienceFtsOutboxEntity = "memoryExperiences"
	PersonaDocumentFtsOutboxEntity  = "personaDocuments"
)

// ftsOutboxItem is one (entity, document_id, priority) enqueue request.
type ftsOutboxItem struct {
	entity   string
	id       string
	priority int16
}

// enqueueFtsOutboxItemsTx writes coalesced items into
// fts_search_sync_outbox through tx so they commit or roll back with the
// business write. Duplicate (entity, document_id) pairs inside one call keep
// the lowest priority; queue.EnqueueSQLTx applies the baseline upsert
// (priority LEAST, attempts reset, revision allocation) across existing rows.
func enqueueFtsOutboxItemsTx(
	ctx context.Context,
	tx *sql.Tx,
	items []ftsOutboxItem,
) error {
	if len(items) == 0 {
		return nil
	}
	type key struct {
		entity string
		id     string
	}
	indexByKey := make(map[key]int, len(items))
	deduped := make([]queue.OutboxItem, 0, len(items))
	for _, item := range items {
		if item.entity == "" || item.id == "" {
			continue
		}
		k := key{entity: item.entity, id: item.id}
		if index, ok := indexByKey[k]; ok {
			if item.priority < deduped[index].Priority {
				deduped[index].Priority = item.priority
			}
			continue
		}
		indexByKey[k] = len(deduped)
		deduped = append(deduped, queue.OutboxItem{
			Entity:     item.entity,
			DocumentID: item.id,
			Priority:   item.priority,
		})
	}
	if len(deduped) == 0 {
		return nil
	}
	if _, err := queue.EnqueueSQLTx(ctx, tx, deduped); err != nil {
		return mapWriteError("enqueue fts sync outbox", ctx, err)
	}
	return nil
}

// enqueueFtsOutboxIDsTx enqueues one entity's ids at priority.
func enqueueFtsOutboxIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	entity string,
	ids []string,
	priority int16,
) error {
	if len(ids) == 0 {
		return nil
	}
	items := make([]ftsOutboxItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, ftsOutboxItem{entity: entity, id: id, priority: priority})
	}
	return enqueueFtsOutboxItemsTx(ctx, tx, items)
}

func enqueueMemoryEntityIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	entity string,
	ids []string,
	priority int16,
) error {
	if len(ids) == 0 {
		return nil
	}
	items := make([]ftsoutbox.Item, 0, len(ids))
	for _, id := range ids {
		items = append(items, ftsoutbox.Item{Entity: entity, ID: id, Priority: priority})
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, items); err != nil {
		return mapWriteError("enqueue fts sync outbox", ctx, err)
	}
	return nil
}

func queryFtsOutboxIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	query string,
	args ...any,
) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapWriteError("query fts outbox ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapWriteError("scan fts outbox id", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate fts outbox ids", ctx, err)
	}
	return ids, nil
}

// memoryFanoutItemsTx mirrors capture_fts_search_sync_memory_fanout: every
// parent user_memories mutation enqueues the derived memory projections that
// reference it (and a delete fans out at destructive priority).
func memoryFanoutItemsTx(
	ctx context.Context,
	tx *sql.Tx,
	memoryIDs []string,
	priority int16,
) ([]ftsoutbox.Item, error) {
	if len(memoryIDs) == 0 {
		return nil, nil
	}
	queries := []struct {
		entity string
		query  string
	}{
		{
			entity: MemoryContextFtsOutboxEntity,
			query: `SELECT DISTINCT id FROM user_memories_contexts
				WHERE EXISTS (
					SELECT 1 FROM unnest($1::text[]) AS mid
					WHERE user_memory_ids @> to_jsonb(ARRAY[mid])
				)
				ORDER BY id`,
		},
		{
			entity: MemoryPreferenceFtsOutboxEntity,
			query:  `SELECT id FROM user_memories_preferences WHERE user_memory_id = ANY($1::text[]) ORDER BY id`,
		},
		{
			entity: MemoryActivityFtsOutboxEntity,
			query:  `SELECT id FROM user_memories_activities WHERE user_memory_id = ANY($1::text[]) ORDER BY id`,
		},
		{
			entity: MemoryIdentityFtsOutboxEntity,
			query:  `SELECT id FROM user_memories_identities WHERE user_memory_id = ANY($1::text[]) ORDER BY id`,
		},
		{
			entity: MemoryExperienceFtsOutboxEntity,
			query:  `SELECT id FROM user_memories_experiences WHERE user_memory_id = ANY($1::text[]) ORDER BY id`,
		},
	}
	items := make([]ftsoutbox.Item, 0)
	for _, entry := range queries {
		ids, err := queryFtsOutboxIDsTx(ctx, tx, entry.query, memoryIDs)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			items = append(items, ftsoutbox.Item{
				Entity:   entry.entity,
				ID:       id,
				Priority: priority,
			})
		}
	}
	return items, nil
}

func enqueueUserMemoryWriteTx(
	ctx context.Context,
	tx *sql.Tx,
	memoryID string,
	priority int16,
	fanout bool,
) error {
	items := []ftsoutbox.Item{{
		Entity:   UserMemoryFtsOutboxEntity,
		ID:       memoryID,
		Priority: priority,
	}}
	if fanout {
		fanoutItems, err := memoryFanoutItemsTx(ctx, tx, []string{memoryID}, priority)
		if err != nil {
			return err
		}
		items = append(items, fanoutItems...)
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, items); err != nil {
		return mapWriteError("enqueue user memory fts outbox", ctx, err)
	}
	return nil
}

func enqueueUserMemoryDeleteItemsTx(
	ctx context.Context,
	tx *sql.Tx,
	memoryIDs []string,
	fanoutItems []ftsoutbox.Item,
) error {
	if len(memoryIDs) == 0 && len(fanoutItems) == 0 {
		return nil
	}
	items := make([]ftsoutbox.Item, 0, len(memoryIDs)+len(fanoutItems))
	for _, id := range memoryIDs {
		items = append(items, ftsoutbox.Item{
			Entity:   UserMemoryFtsOutboxEntity,
			ID:       id,
			Priority: queue.OutboxPriorityDestructive,
		})
	}
	items = append(items, fanoutItems...)
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, items); err != nil {
		return mapWriteError("enqueue user memory delete fts outbox", ctx, err)
	}
	return nil
}

func memoryChildEntity(table string) string {
	switch table {
	case "user_memories_contexts":
		return MemoryContextFtsOutboxEntity
	case "user_memories_preferences":
		return MemoryPreferenceFtsOutboxEntity
	case "user_memories_activities":
		return MemoryActivityFtsOutboxEntity
	case "user_memories_identities":
		return MemoryIdentityFtsOutboxEntity
	case "user_memories_experiences":
		return MemoryExperienceFtsOutboxEntity
	default:
		return ""
	}
}

// documentIDsByFileIDsTx mirrors the baseline knowledge_base_files fan-out:
// SELECT id FROM documents WHERE file_id = ANY(file_ids) ORDER BY id. It has
// no scope or soft-delete filter, matching capture_fts_search_sync_knowledge_base_files.
func documentIDsByFileIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	fileIDs []string,
) ([]string, error) {
	if len(fileIDs) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(
		ctx,
		`SELECT id FROM documents WHERE file_id = ANY($1) ORDER BY id`,
		fileIDs,
	)
	if err != nil {
		return nil, mapWriteError("find documents by file ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapWriteError("scan document id by file id", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if iterErr := rows.Err(); iterErr != nil {
		return nil, mapWriteError("iterate document ids by file id", ctx, iterErr)
	}
	return ids, nil
}

// enqueueKnowledgeBaseFilesFanoutTx mirrors the baseline
// capture_fts_search_sync_knowledge_base_files trigger: every changed
// knowledge_base_files link enqueues its file (entity files) and all documents
// referencing that file (entity documents) at destructive priority 0.
func enqueueKnowledgeBaseFilesFanoutTx(
	ctx context.Context,
	tx *sql.Tx,
	fileIDs []string,
) error {
	if len(fileIDs) == 0 {
		return nil
	}
	items := make([]ftsOutboxItem, 0, len(fileIDs)*2)
	for _, id := range fileIDs {
		items = append(items, ftsOutboxItem{
			entity:   FileFtsOutboxEntity,
			id:       id,
			priority: queue.OutboxPriorityDestructive,
		})
	}
	documentIDs, err := documentIDsByFileIDsTx(ctx, tx, fileIDs)
	if err != nil {
		return err
	}
	for _, id := range documentIDs {
		items = append(items, ftsOutboxItem{
			entity:   DocumentFtsOutboxEntity,
			id:       id,
			priority: queue.OutboxPriorityDestructive,
		})
	}
	return enqueueFtsOutboxItemsTx(ctx, tx, items)
}

// sqlDBTX is the query surface shared by *sql.DB and *sql.Tx.
type sqlDBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
