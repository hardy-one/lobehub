package store

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// FileFtsOutboxEntity and KnowledgeBaseFtsOutboxEntity are the baseline
// fts_search_sync_outbox entities for files and knowledgeBases rows. Document
// rows use DocumentFtsOutboxEntity (document_fts_outbox.go).
const (
	FileFtsOutboxEntity          = "files"
	KnowledgeBaseFtsOutboxEntity = "knowledgeBases"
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
