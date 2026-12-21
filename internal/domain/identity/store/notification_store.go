package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// NotificationDefaultLimit mirrors the baseline list default (20).
	NotificationDefaultLimit = 20
	// NotificationMaxLimit mirrors the baseline list max (50).
	NotificationMaxLimit = 50
	// NotificationMaxMarkReadIDs mirrors MAX_MARK_AS_READ_IDS (100).
	NotificationMaxMarkReadIDs = 100

	notificationSelectColumns = `id, user_id, workspace_id, category, type, title, content,
		context, metadata, dedupe_key, action_url, is_read, is_archived, created_at, updated_at`
	notificationDeliverySelectColumns = `id, notification_id, channel, status,
		provider_message_id, failed_reason, sent_at, created_at`
)

// NotificationStoreOptions configures a per-request inbox store. WorkspaceID
// nil/blank selects personal scope (workspace_id IS NULL); a value selects that
// workspace. All rows remain pinned to UserID.
type NotificationStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// NotificationRecord mirrors one public.notifications row.
type NotificationRecord struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Category    string
	Type        string
	Title       string
	Content     string
	Context     *string
	Metadata    map[string]any
	DedupeKey   *string
	ActionURL   *string
	IsRead      bool
	IsArchived  bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NotificationDeliveryRecord mirrors one public.notification_deliveries row.
type NotificationDeliveryRecord struct {
	ID                string
	NotificationID    string
	Channel           string
	Status            string
	ProviderMessageID *string
	FailedReason      *string
	SentAt            *time.Time
	CreatedAt         time.Time
}

// NotificationCategoryCount is one category rollup returned by navigation
// counts.
type NotificationCategoryCount struct {
	Category    string
	ReadCount   int64
	TotalCount  int64
	UnreadCount int64
}

// NotificationListOptions mirrors the baseline notification.list filters.
type NotificationListOptions struct {
	Category   *string
	Cursor     *string
	IsRead     *bool
	Limit      int
	UnreadOnly bool
}

// NotificationCreateParams inserts one notification in the configured scope.
type NotificationCreateParams struct {
	Category  string
	Type      string
	Title     string
	Content   string
	Context   *string
	Metadata  map[string]any
	DedupeKey *string
	ActionURL *string
}

// NotificationDeliveryCreateParams inserts one delivery for an owned
// notification.
type NotificationDeliveryCreateParams struct {
	NotificationID    string
	Channel           string
	Status            string
	ProviderMessageID *string
	FailedReason      *string
	SentAt            *time.Time
}

// NotificationDeliveryStatusUpdate is a lifecycle status patch for one
// delivery.
type NotificationDeliveryStatusUpdate struct {
	ProviderMessageID Optional[*string]
	FailedReason      Optional[*string]
	SentAt            Optional[*time.Time]
}

// NotificationStore is the PostgreSQL store for public.notifications and
// public.notification_deliveries, aligned with NotificationModel.
type NotificationStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewNotificationStore creates a per-request inbox store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewNotificationStore(db *sql.DB, opts NotificationStoreOptions) *NotificationStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &NotificationStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeStoreWorkspace(opts.WorkspaceID),
		now:         now,
	}
}

func (s *NotificationStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if _, err := requireStoreDataUserID(s.userID); err != nil {
		return err
	}
	return nil
}

func (s *NotificationStore) scope(alias string, start int) (string, []any) {
	if s.workspaceID == "" {
		return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id IS NULL", alias, start, alias),
			[]any{s.userID}
	}
	return fmt.Sprintf("%s.user_id = $%d AND %s.workspace_id = $%d", alias, start, alias, start+1),
		[]any{s.userID, s.workspaceID}
}

func (s *NotificationStore) utcNow() time.Time {
	return s.now().UTC()
}

func requireNotificationUUID(value, field string) (string, error) {
	if _, err := uuid.Parse(value); err != nil {
		return "", fmt.Errorf("%w: %s must be a valid uuid", ErrDataInvalidArgument, field)
	}
	return value, nil
}

func scanNotification(scanner rowScanner) (*NotificationRecord, error) {
	var (
		rec         NotificationRecord
		workspaceID sql.NullString
		context     sql.NullString
		metadataRaw []byte
		dedupeKey   sql.NullString
		actionURL   sql.NullString
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &rec.Category, &rec.Type, &rec.Title,
		&rec.Content, &context, &metadataRaw, &dedupeKey, &actionURL,
		&rec.IsRead, &rec.IsArchived, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableStringValue(workspaceID)
	rec.Context = nullableStringValue(context)
	rec.Metadata = decodeJSONObject(metadataRaw)
	rec.DedupeKey = nullableStringValue(dedupeKey)
	rec.ActionURL = nullableStringValue(actionURL)
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return &rec, nil
}

func scanNotificationDelivery(scanner rowScanner) (*NotificationDeliveryRecord, error) {
	var (
		rec               NotificationDeliveryRecord
		providerMessageID sql.NullString
		failedReason      sql.NullString
		sentAt            sql.NullTime
	)
	if err := scanner.Scan(
		&rec.ID, &rec.NotificationID, &rec.Channel, &rec.Status,
		&providerMessageID, &failedReason, &sentAt, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.ProviderMessageID = nullableStringValue(providerMessageID)
	rec.FailedReason = nullableStringValue(failedReason)
	rec.SentAt = nullableTimeValue(sentAt)
	rec.CreatedAt = rec.CreatedAt.UTC()
	return &rec, nil
}

func normalizeNotificationLimit(limit int) (int, error) {
	if limit == 0 {
		return NotificationDefaultLimit, nil
	}
	if limit < 1 || limit > NotificationMaxLimit {
		return 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrDataInvalidArgument, NotificationMaxLimit)
	}
	return limit, nil
}

// List returns unarchived visible notifications ordered by created_at DESC,
// id DESC.
func (s *NotificationStore) List(ctx context.Context, opts NotificationListOptions) ([]NotificationRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("list notifications", ctx); err != nil {
		return nil, err
	}
	limit, err := normalizeNotificationLimit(opts.Limit)
	if err != nil {
		return nil, err
	}

	scopeSQL, scopeArgs := s.scope("notifications", 1)
	args := append([]any{}, scopeArgs...)
	conditions := []string{scopeSQL, "notifications.is_archived = false"}

	if opts.Category != nil && *opts.Category != "" {
		args = append(args, *opts.Category)
		conditions = append(conditions, fmt.Sprintf("notifications.category = $%d", len(args)))
	}
	if opts.IsRead != nil {
		args = append(args, *opts.IsRead)
		conditions = append(conditions, fmt.Sprintf("notifications.is_read = $%d", len(args)))
	} else if opts.UnreadOnly {
		conditions = append(conditions, "notifications.is_read = false")
	}
	if opts.Cursor != nil && *opts.Cursor != "" {
		cursor, cursorErr := requireNotificationUUID(*opts.Cursor, "cursor")
		if cursorErr != nil {
			return nil, cursorErr
		}
		// Rebuild the cursor scope with its own placeholder position.
		cursorScope, cursorScopeArgs := s.scope("notifications", 2)
		cursorArgs := append([]any{cursor}, cursorScopeArgs...)
		var (
			cursorCreatedAt time.Time
			cursorID        string
		)
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT created_at, id
			FROM notifications WHERE id = $1::uuid AND %s LIMIT 1`, cursorScope),
			cursorArgs...).Scan(&cursorCreatedAt, &cursorID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, mapStoreDataError("read notification cursor", ctx, err)
		}
		if err == nil {
			args = append(args, cursorCreatedAt, cursorID)
			timePlaceholder := len(args) - 1
			idPlaceholder := len(args)
			conditions = append(conditions, fmt.Sprintf(
				"(notifications.created_at < $%d OR (notifications.created_at = $%d AND notifications.id < $%d::uuid))",
				timePlaceholder, timePlaceholder, idPlaceholder))
		}
	}

	args = append(args, limit)
	query := fmt.Sprintf(`SELECT %s FROM notifications
		WHERE %s
		ORDER BY notifications.created_at DESC, notifications.id DESC
		LIMIT $%d`, notificationSelectColumns, strings.Join(conditions, " AND "), len(args))
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapStoreDataError("list notifications", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]NotificationRecord, 0)
	for rows.Next() {
		rec, scanErr := scanNotification(rows)
		if scanErr != nil {
			return nil, mapStoreDataError("scan notification", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate notifications", ctx, err)
	}
	return records, nil
}

// GetNavigationCounts returns per-category read/total/unread counts for
// unarchived visible notifications, ordered by category.
func (s *NotificationStore) GetNavigationCounts(ctx context.Context) ([]NotificationCategoryCount, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get notification navigation counts", ctx); err != nil {
		return nil, err
	}
	scopeSQL, args := s.scope("notifications", 1)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT category,
			count(*) FILTER (WHERE is_read)::bigint,
			count(*)::bigint,
			count(*) FILTER (WHERE NOT is_read)::bigint
		FROM notifications
		WHERE %s AND is_archived = false
		GROUP BY category
		ORDER BY category COLLATE "C"`, scopeSQL), args...)
	if err != nil {
		return nil, mapStoreDataError("get notification navigation counts", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	counts := make([]NotificationCategoryCount, 0)
	for rows.Next() {
		var item NotificationCategoryCount
		if scanErr := rows.Scan(&item.Category, &item.ReadCount, &item.TotalCount, &item.UnreadCount); scanErr != nil {
			return nil, mapStoreDataError("scan notification navigation count", ctx, scanErr)
		}
		counts = append(counts, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate notification navigation counts", ctx, err)
	}
	return counts, nil
}

// GetUnreadCount returns the active unread notification count in scope.
func (s *NotificationStore) GetUnreadCount(ctx context.Context) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("get notification unread count", ctx); err != nil {
		return 0, err
	}
	scopeSQL, args := s.scope("notifications", 1)
	var count int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*)::bigint
		FROM notifications
		WHERE %s AND is_read = false AND is_archived = false`, scopeSQL), args...).Scan(&count); err != nil {
		return 0, mapStoreDataError("get notification unread count", ctx, err)
	}
	return count, nil
}

// MarkAsRead marks the supplied visible ids as read and returns the affected
// row count.
func (s *NotificationStore) MarkAsRead(ctx context.Context, ids []string) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("mark notifications read", ctx); err != nil {
		return 0, err
	}
	if len(ids) < 1 || len(ids) > NotificationMaxMarkReadIDs {
		return 0, fmt.Errorf("%w: ids must contain 1 to %d entries",
			ErrDataInvalidArgument, NotificationMaxMarkReadIDs)
	}
	for _, id := range ids {
		if _, err := requireNotificationUUID(id, "id"); err != nil {
			return 0, err
		}
	}
	scopeSQL, scopeArgs := s.scope("notifications", 1)
	args := append([]any{}, scopeArgs...)
	args = append(args, s.utcNow())
	updatedAtPlaceholder := len(args)
	args = append(args, ids)
	idsPlaceholder := len(args)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`UPDATE notifications
		SET is_read = true, updated_at = $%d
		WHERE %s AND id::text = ANY($%d::text[])`,
		updatedAtPlaceholder, scopeSQL, idsPlaceholder), args...)
	if err != nil {
		return 0, mapStoreDataError("mark notifications read", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapStoreDataError("mark notifications read", ctx, err)
	}
	return affected, nil
}

// MarkAllAsRead marks every active unread notification in scope as read.
func (s *NotificationStore) MarkAllAsRead(ctx context.Context) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("mark all notifications read", ctx); err != nil {
		return 0, err
	}
	scopeSQL, scopeArgs := s.scope("notifications", 1)
	args := append([]any{}, scopeArgs...)
	args = append(args, s.utcNow())
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`UPDATE notifications
		SET is_read = true, updated_at = $%d
		WHERE %s AND is_read = false AND is_archived = false`,
		len(args), scopeSQL), args...)
	if err != nil {
		return 0, mapStoreDataError("mark all notifications read", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapStoreDataError("mark all notifications read", ctx, err)
	}
	return affected, nil
}

// Archive archives one visible notification. Missing/out-of-scope ids return
// false.
func (s *NotificationStore) Archive(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("archive notification", ctx); err != nil {
		return false, err
	}
	id, err := requireNotificationUUID(id, "id")
	if err != nil {
		return false, err
	}
	scopeSQL, scopeArgs := s.scope("notifications", 2)
	args := append([]any{id}, scopeArgs...)
	args = append(args, s.utcNow())
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`UPDATE notifications
		SET is_archived = true, updated_at = $%d
		WHERE id = $1::uuid AND %s`, len(args), scopeSQL), args...)
	if err != nil {
		return false, mapStoreDataError("archive notification", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("archive notification", ctx, err)
	}
	return affected > 0, nil
}

// ArchiveAll archives every active notification in scope.
func (s *NotificationStore) ArchiveAll(ctx context.Context) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("archive all notifications", ctx); err != nil {
		return 0, err
	}
	scopeSQL, scopeArgs := s.scope("notifications", 1)
	args := append([]any{}, scopeArgs...)
	args = append(args, s.utcNow())
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`UPDATE notifications
		SET is_archived = true, updated_at = $%d
		WHERE %s AND is_archived = false`, len(args), scopeSQL), args...)
	if err != nil {
		return 0, mapStoreDataError("archive all notifications", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapStoreDataError("archive all notifications", ctx, err)
	}
	return affected, nil
}

// Create inserts one notification in scope. A duplicate (user_id, dedupe_key)
// pair returns (nil, false, nil).
func (s *NotificationStore) Create(
	ctx context.Context,
	params NotificationCreateParams,
) (*NotificationRecord, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if err := dataContextError("create notification", ctx); err != nil {
		return nil, false, err
	}
	category, err := requireStoreDataText(params.Category, "category")
	if err != nil {
		return nil, false, err
	}
	notificationType, err := requireStoreDataText(params.Type, "type")
	if err != nil {
		return nil, false, err
	}
	title, err := requireStoreDataText(params.Title, "title")
	if err != nil {
		return nil, false, err
	}
	content, err := requireStoreDataText(params.Content, "content")
	if err != nil {
		return nil, false, err
	}
	metadataArg, err := encodeJSONArg(params.Metadata)
	if err != nil {
		return nil, false, fmt.Errorf("%w: encode notification metadata", ErrDataInvalidArgument)
	}
	var workspaceArg any
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.utcNow()
	rec, err := scanNotification(s.db.QueryRowContext(ctx, `INSERT INTO notifications (
			id, user_id, workspace_id, category, type, title, content, context,
			metadata, dedupe_key, action_url, is_read, is_archived, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11,
			false, false, $12, $12
		)
		ON CONFLICT (user_id, dedupe_key) DO NOTHING
		RETURNING `+notificationSelectColumns,
		uuid.NewString(), s.userID, workspaceArg, category, notificationType, title, content,
		ptrValue(params.Context), metadataArg, ptrValue(params.DedupeKey),
		ptrValue(params.ActionURL), now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, mapStoreDataError("create notification", ctx, err)
	}
	return rec, true, nil
}

// Delete hard-deletes one visible notification (deliveries cascade).
func (s *NotificationStore) Delete(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("delete notification", ctx); err != nil {
		return false, err
	}
	id, err := requireNotificationUUID(id, "id")
	if err != nil {
		return false, err
	}
	scopeSQL, scopeArgs := s.scope("notifications", 2)
	args := append([]any{id}, scopeArgs...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM notifications
		WHERE id = $1::uuid AND %s`, scopeSQL), args...)
	if err != nil {
		return false, mapStoreDataError("delete notification", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("delete notification", ctx, err)
	}
	return affected > 0, nil
}

// CreateDelivery inserts one delivery for a visible notification. Missing or
// out-of-scope notifications return ErrDataNotFound.
func (s *NotificationStore) CreateDelivery(
	ctx context.Context,
	params NotificationDeliveryCreateParams,
) (*NotificationDeliveryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create notification delivery", ctx); err != nil {
		return nil, err
	}
	notificationID, err := requireNotificationUUID(params.NotificationID, "notification_id")
	if err != nil {
		return nil, err
	}
	channel, err := requireStoreDataText(params.Channel, "channel")
	if err != nil {
		return nil, err
	}
	status, err := requireStoreDataText(params.Status, "status")
	if err != nil {
		return nil, err
	}
	now := s.utcNow()
	args := []any{
		uuid.NewString(), notificationID, channel, status,
		ptrValue(params.ProviderMessageID), ptrValue(params.FailedReason),
		nullableTimeArg(params.SentAt), now,
	}
	scopeSQL, scopeArgs := s.scope("n", len(args)+1)
	args = append(args, scopeArgs...)
	rec, err := scanNotificationDelivery(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO notification_deliveries (
			id, notification_id, channel, status, provider_message_id, failed_reason, sent_at, created_at
		) SELECT $1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8
		WHERE EXISTS (
			SELECT 1 FROM notifications n
			WHERE n.id = $2::uuid AND %s
		)
		RETURNING %s`, scopeSQL, notificationDeliverySelectColumns), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDataNotFound
		}
		return nil, mapStoreDataError("create notification delivery", ctx, err)
	}
	return rec, nil
}

// UpdateDeliveryStatus updates the lifecycle status and optional details of a
// delivery whose notification is visible in scope.
func (s *NotificationStore) UpdateDeliveryStatus(
	ctx context.Context,
	id, status string,
	update NotificationDeliveryStatusUpdate,
) (*NotificationDeliveryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("update notification delivery status", ctx); err != nil {
		return nil, err
	}
	id, err := requireNotificationUUID(id, "id")
	if err != nil {
		return nil, err
	}
	status, err = requireStoreDataText(status, "status")
	if err != nil {
		return nil, err
	}

	args := []any{id, status}
	sets := []string{"status = $2"}
	addValue := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if update.ProviderMessageID.Set {
		addValue("provider_message_id", ptrValue(update.ProviderMessageID.Value))
	}
	if update.FailedReason.Set {
		addValue("failed_reason", ptrValue(update.FailedReason.Value))
	}
	if update.SentAt.Set {
		addValue("sent_at", nullableTimeArg(update.SentAt.Value))
	}
	scopeSQL, scopeArgs := s.scope("n", len(args)+1)
	args = append(args, scopeArgs...)
	rec, err := scanNotificationDelivery(s.db.QueryRowContext(ctx, fmt.Sprintf(`UPDATE notification_deliveries d
		SET %s
		FROM notifications n
		WHERE d.id = $1::uuid AND n.id = d.notification_id AND %s
		RETURNING %s`, strings.Join(sets, ", "), scopeSQL, prefixedColumns("d", notificationDeliverySelectColumns)), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDataNotFound
		}
		return nil, mapStoreDataError("update notification delivery status", ctx, err)
	}
	return rec, nil
}

func prefixedColumns(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = alias + "." + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

// ListDeliveries lists deliveries of one visible notification ordered by
// created_at ASC, id ASC.
func (s *NotificationStore) ListDeliveries(
	ctx context.Context,
	notificationID string,
) ([]NotificationDeliveryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("list notification deliveries", ctx); err != nil {
		return nil, err
	}
	notificationID, err := requireNotificationUUID(notificationID, "notification_id")
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.scope("n", 2)
	args := append([]any{notificationID}, scopeArgs...)
	var exists bool
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT EXISTS (
		SELECT 1 FROM notifications n WHERE n.id = $1::uuid AND %s
	)`, scopeSQL), args...).Scan(&exists); err != nil {
		return nil, mapStoreDataError("check notification for deliveries", ctx, err)
	}
	if !exists {
		return nil, ErrDataNotFound
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT %s
		FROM notification_deliveries d
		INNER JOIN notifications n ON n.id = d.notification_id
		WHERE d.notification_id = $1::uuid AND %s
		ORDER BY d.created_at ASC, d.id ASC`,
		prefixedColumns("d", notificationDeliverySelectColumns), scopeSQL), args...)
	if err != nil {
		return nil, mapStoreDataError("list notification deliveries", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]NotificationDeliveryRecord, 0)
	for rows.Next() {
		rec, scanErr := scanNotificationDelivery(rows)
		if scanErr != nil {
			return nil, mapStoreDataError("scan notification delivery", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate notification deliveries", ctx, err)
	}
	return records, nil
}
