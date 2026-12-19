package queue

import (
	"context"
	"database/sql"
	"fmt"
)

// EnqueueSQLTx coalesces items into fts_search_sync_outbox through a
// database/sql transaction. It executes the same enqueue upsert as
// Outbox.EnqueueTx, so callers using database/sql stores (for example the
// knowledge document store) share the baseline revive, priority-minimum,
// revision-allocation and (entity, document_id) coalescing semantics.
//
// The caller owns the transaction. A nil transaction returns ErrNilTx and no
// database call is made; errors are never wrapped with bound item values.
func EnqueueSQLTx(ctx context.Context, tx *sql.Tx, items []OutboxItem) (int64, error) {
	if tx == nil {
		return 0, ErrNilTx
	}
	if len(items) == 0 {
		return 0, nil
	}
	entities, documents, priorities, err := outboxEnqueueArgs(items)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, enqueueOutboxSQL, entities, documents, priorities)
	if err != nil {
		return 0, fmt.Errorf("queue: enqueue outbox in transaction: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("queue: read enqueued outbox count: %w", err)
	}
	return count, nil
}
