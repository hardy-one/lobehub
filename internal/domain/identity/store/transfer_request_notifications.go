package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// settleTransferNotificationsTx marks the unread inbox notifications linked to
// the given transfer requests as read. Baseline ResourceTransferRequestModel
// links notices through notifications.metadata.transfer.requestId and settles
// them on every accepted/declined/cancelled/expired transition (and lazy
// expiry), inside the same transaction.
func settleTransferNotificationsTx(
	ctx context.Context,
	tx *sql.Tx,
	requestIDs []string,
	now time.Time,
) error {
	if len(requestIDs) == 0 {
		return nil
	}
	args := []any{now.UTC()}
	placeholders := make([]string, 0, len(requestIDs))
	seen := make(map[string]struct{}, len(requestIDs))
	for _, id := range requestIDs {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		args = append(args, id)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	if len(placeholders) == 0 {
		return nil
	}
	query := fmt.Sprintf(`UPDATE notifications
		SET is_read = true, updated_at = $1
		WHERE is_read = false
		  AND metadata -> 'transfer' ->> 'requestId' IN (%s)`, strings.Join(placeholders, ", "))
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return mapStoreDataError("settle transfer notifications", ctx, err)
	}
	return nil
}

// expireTransferRowsTx stamps overdue pending transfer requests as expired and
// settles their linked notifications in the same transaction. It returns the
// ids that were stamped by this call.
func expireTransferRowsTx(
	ctx context.Context,
	tx *sql.Tx,
	where string,
	args []any,
	now time.Time,
) ([]string, error) {
	query := fmt.Sprintf(`UPDATE resource_transfer_requests
		SET status = 'expired', resolved_at = $1, updated_at = $1
		WHERE %s RETURNING id`, where)
	queryArgs := append([]any{now.UTC()}, args...)
	rows, err := tx.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, mapStoreDataError("expire transfer requests", ctx, err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return nil, mapStoreDataError("scan expired transfer requests", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapStoreDataError("iterate expired transfer requests", ctx, err)
	}
	rows.Close()
	if err := settleTransferNotificationsTx(ctx, tx, ids, now); err != nil {
		return nil, err
	}
	return ids, nil
}
