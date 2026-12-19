package store

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// DocumentFtsOutboxEntity is the baseline fts_search_sync_outbox entity for
// documents rows (capture_fts_search_sync_change('documents', ...)).
const DocumentFtsOutboxEntity = "documents"

// enqueueDocumentFtsOutboxTx writes document changes into
// fts_search_sync_outbox through tx so they commit or roll back with the
// document write.
//
// Baseline trigger behavior mirrored here:
//   - INSERT enqueues with priority 10 (OutboxPriorityDefault);
//   - DELETE enqueues with priority 0 (OutboxPriorityDestructive);
//   - UPDATE enqueues with priority 10 unless ownership/visibility columns
//     changed. DocumentStore.Update never patches user_id, workspace_id or
//     visibility, so document updates through this store use priority 10.
//
// queue.EnqueueSQLTx applies the same upsert as Outbox.EnqueueTx: rows
// coalesce on (entity, document_id), keep the lowest priority, reset
// attempts/lease/dead-letter state and allocate a new revision.
func enqueueDocumentFtsOutboxTx(
	ctx context.Context,
	tx *sql.Tx,
	documentIDs []string,
	priority int16,
) error {
	if len(documentIDs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(documentIDs))
	items := make([]queue.OutboxItem, 0, len(documentIDs))
	for _, id := range documentIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		items = append(items, queue.OutboxItem{
			Entity:     DocumentFtsOutboxEntity,
			DocumentID: id,
			Priority:   priority,
		})
	}
	if len(items) == 0 {
		return nil
	}
	if _, err := queue.EnqueueSQLTx(ctx, tx, items); err != nil {
		return mapWriteError("enqueue fts sync outbox", ctx, err)
	}
	return nil
}
