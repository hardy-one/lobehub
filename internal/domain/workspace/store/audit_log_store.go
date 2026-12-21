package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	workspacedomain "github.com/hardy-one/lobehub-native/internal/domain/workspace"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	auditLogColumns       = `id, workspace_id, user_id, action, resource_type, resource_id, metadata, ip_address, created_at`
	defaultAuditLogLimit  = int32(50)
	maxAuditLogLimit      = int32(200)
	auditLogCursorSepChar = "\x00"
)

// AuditLogAppendInput is the store-facing alias of the cross-domain append
// payload. Workspace and actor identity come from AuditLogStoreOptions.
type AuditLogAppendInput = workspacedomain.AuditLogAppend

// AuditLogStore is the append-only PostgreSQL store for
// public.workspace_audit_logs. Construct it per request with a verified UserID
// and WorkspaceID; reads require an active owner/admin membership and list/get
// queries are always confined to that pinned workspace.
type AuditLogStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// AuditLogStoreOptions binds the authenticated actor, workspace scope and
// optional deterministic clock.
type AuditLogStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// AuditLogRecord mirrors one public.workspace_audit_logs row.
type AuditLogRecord struct {
	ID           string
	WorkspaceID  string
	UserID       *string
	Action       string
	ResourceType *string
	ResourceID   *string
	Metadata     map[string]any
	IPAddress    *string
	CreatedAt    time.Time
}

// AuditLogFilter controls List. StartTime and EndTime are inclusive; Limit 0
// uses the default 50 and values above 200 are rejected.
type AuditLogFilter struct {
	StartTime    *time.Time
	EndTime      *time.Time
	UserIDs      []string
	ResourceType string
	ResourceID   string
	Action       string
	Query        string
	Cursor       string
	Limit        int32
}

// AuditLogPage is one newest-first page plus the opaque cursor for the next.
type AuditLogPage struct {
	Items      []AuditLogRecord
	NextCursor *string
}

type auditLogCursor struct {
	CreatedAt time.Time
	ID        string
}

var _ workspacedomain.AuditLogWriter = (*AuditLogStore)(nil)

// NewAuditLogStore creates a per-request audit store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewAuditLogStore(db *sql.DB, opts AuditLogStoreOptions) *AuditLogStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AuditLogStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

// Append inserts one sanitized audit record. The workspace comes exclusively
// from the store scope and the actor is the bound store user (NULL when the
// bound user is empty, for trusted system actions). There is intentionally no
// Update or Delete method.
func (s *AuditLogStore) Append(
	ctx context.Context,
	input AuditLogAppendInput,
) (*AuditLogRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("append workspace audit log", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrWorkspaceScopeRequired
	}

	action := strings.TrimSpace(input.Action)
	if action == "" {
		return nil, fmt.Errorf("%w: audit action is required", ErrInvalidInput)
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := kernel.NewNanoID(16)
		if err != nil {
			return nil, fmt.Errorf("workspace/store: generate audit log id: %w", err)
		}
		id = generated
	}
	_, encodedMetadata, err := encodeSanitizedAuditMetadata(input.Metadata)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	createdAt := s.now().UTC().Truncate(time.Microsecond)

	record, err := scanAuditLog(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspace_audit_logs (
			id, workspace_id, user_id, action, resource_type, resource_id,
			metadata, ip_address, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)
		RETURNING %s`, auditLogColumns),
		id,
		s.workspaceID,
		nullableStringArg(nullIfBlank(s.userID)),
		action,
		nullableStringArg(normalizeOptionalAuditText(input.ResourceType)),
		nullableStringArg(normalizeOptionalAuditText(input.ResourceID)),
		encodedMetadata,
		nullableStringArg(normalizeOptionalAuditText(input.IPAddress)),
		createdAt,
	))
	if err != nil {
		return nil, mapDBError("append workspace audit log", ctx, err)
	}
	return record, nil
}

// AppendAuditLog implements the cross-domain workspace.AuditLogWriter port.
func (s *AuditLogStore) AppendAuditLog(
	ctx context.Context,
	input workspacedomain.AuditLogAppend,
) (string, error) {
	record, err := s.Append(ctx, input)
	if err != nil {
		return "", err
	}
	return record.ID, nil
}

// Get returns one record from the pinned workspace. A missing id and a record
// belonging to another workspace both return (nil, nil).
func (s *AuditLogStore) Get(ctx context.Context, id string) (*AuditLogRecord, error) {
	if err := s.prepareRead(ctx, "get workspace audit log"); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	record, err := scanAuditLog(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_audit_logs
		WHERE workspace_id = $1 AND id = $2
		LIMIT 1`, auditLogColumns),
		s.workspaceID,
		id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get workspace audit log", ctx, err)
	}
	return record, nil
}

// List returns a newest-first page using a stable (created_at, id) keyset.
func (s *AuditLogStore) List(
	ctx context.Context,
	filter AuditLogFilter,
) (*AuditLogPage, error) {
	if err := s.prepareRead(ctx, "list workspace audit logs"); err != nil {
		return nil, err
	}
	normalized, cursor, err := normalizeAuditLogFilter(filter)
	if err != nil {
		return nil, err
	}
	query, args := buildAuditLogListQuery(s.workspaceID, normalized, cursor)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("list workspace audit logs", ctx, err)
	}
	defer rows.Close()

	limit := int(normalized.Limit)
	records := make([]AuditLogRecord, 0, limit+1)
	for rows.Next() {
		record, scanErr := scanAuditLog(rows)
		if scanErr != nil {
			return nil, mapDBError("scan workspace audit log", ctx, scanErr)
		}
		records = append(records, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace audit logs", ctx, err)
	}

	hasMore := len(records) > limit
	if hasMore {
		records = records[:limit]
	}
	var nextCursor *string
	if hasMore && len(records) > 0 {
		last := records[len(records)-1]
		encoded := encodeAuditLogCursor(last.CreatedAt, last.ID)
		nextCursor = &encoded
	}
	return &AuditLogPage{Items: records, NextCursor: nextCursor}, nil
}

func (s *AuditLogStore) prepareRead(ctx context.Context, op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.workspaceID == "" {
		return ErrWorkspaceScopeRequired
	}
	return authorizeError("authorize "+op, ctx,
		requireActiveManager(ctx, s.db, s.workspaceID, s.userID))
}

func normalizeAuditLogFilter(filter AuditLogFilter) (AuditLogFilter, *auditLogCursor, error) {
	normalized := AuditLogFilter{
		Action:       strings.TrimSpace(filter.Action),
		ResourceType: strings.TrimSpace(filter.ResourceType),
		ResourceID:   strings.TrimSpace(filter.ResourceID),
		Query:        strings.TrimSpace(filter.Query),
		Cursor:       strings.TrimSpace(filter.Cursor),
		Limit:        filter.Limit,
	}
	if normalized.Limit == 0 {
		normalized.Limit = defaultAuditLogLimit
	}
	if normalized.Limit < 0 || normalized.Limit > maxAuditLogLimit {
		return AuditLogFilter{}, nil,
			fmt.Errorf("%w: limit must be between 0 and %d", ErrInvalidInput, maxAuditLogLimit)
	}

	if filter.StartTime != nil {
		start := filter.StartTime.UTC()
		normalized.StartTime = &start
	}
	if filter.EndTime != nil {
		end := filter.EndTime.UTC()
		normalized.EndTime = &end
	}
	if normalized.StartTime != nil && normalized.EndTime != nil &&
		normalized.StartTime.After(*normalized.EndTime) {
		return AuditLogFilter{}, nil,
			fmt.Errorf("%w: startTime must not be after endTime", ErrInvalidInput)
	}

	seenUsers := make(map[string]struct{}, len(filter.UserIDs))
	for _, raw := range filter.UserIDs {
		userID := strings.TrimSpace(raw)
		if userID == "" {
			continue
		}
		if _, exists := seenUsers[userID]; exists {
			continue
		}
		seenUsers[userID] = struct{}{}
		normalized.UserIDs = append(normalized.UserIDs, userID)
	}

	var cursor *auditLogCursor
	if normalized.Cursor != "" {
		decoded, err := decodeAuditLogCursor(normalized.Cursor)
		if err != nil {
			return AuditLogFilter{}, nil, fmt.Errorf("%w: invalid cursor", ErrInvalidInput)
		}
		cursor = decoded
	}
	return normalized, cursor, nil
}

func buildAuditLogListQuery(
	workspaceID string,
	filter AuditLogFilter,
	cursor *auditLogCursor,
) (string, []any) {
	conditions := []string{"workspace_id = $1"}
	args := []any{workspaceID}

	addExact := func(column, value string) {
		if value == "" {
			return
		}
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	addExact("action", filter.Action)
	addExact("resource_type", filter.ResourceType)
	addExact("resource_id", filter.ResourceID)

	if filter.StartTime != nil {
		args = append(args, *filter.StartTime)
		conditions = append(conditions, fmt.Sprintf("created_at >= $%d", len(args)))
	}
	if filter.EndTime != nil {
		args = append(args, *filter.EndTime)
		conditions = append(conditions, fmt.Sprintf("created_at <= $%d", len(args)))
	}
	if len(filter.UserIDs) > 0 {
		placeholders := make([]string, 0, len(filter.UserIDs))
		for _, userID := range filter.UserIDs {
			args = append(args, userID)
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		conditions = append(conditions,
			"user_id IN ("+strings.Join(placeholders, ", ")+")")
	}
	if filter.Query != "" {
		args = append(args, "%"+filter.Query+"%")
		placeholder := fmt.Sprintf("$%d", len(args))
		conditions = append(conditions, fmt.Sprintf(
			"(action ILIKE %[1]s OR COALESCE(resource_type, '') ILIKE %[1]s OR "+
				"COALESCE(resource_id, '') ILIKE %[1]s OR COALESCE(ip_address, '') ILIKE %[1]s)",
			placeholder,
		))
	}
	if cursor != nil {
		args = append(args, cursor.CreatedAt)
		createdPlaceholder := fmt.Sprintf("$%d", len(args))
		args = append(args, cursor.ID)
		idPlaceholder := fmt.Sprintf("$%d", len(args))
		conditions = append(conditions, fmt.Sprintf(
			"(created_at < %[1]s OR (created_at = %[1]s AND id < %[2]s))",
			createdPlaceholder,
			idPlaceholder,
		))
	}

	args = append(args, filter.Limit+1)
	limitPlaceholder := fmt.Sprintf("$%d", len(args))
	query := fmt.Sprintf(`
		SELECT %s FROM workspace_audit_logs
		WHERE %s
		ORDER BY created_at DESC, id DESC
		LIMIT %s`,
		auditLogColumns,
		strings.Join(conditions, " AND "),
		limitPlaceholder,
	)
	return query, args
}

func scanAuditLog(row rowScanner) (*AuditLogRecord, error) {
	var (
		record       AuditLogRecord
		userID       sql.NullString
		resourceType sql.NullString
		resourceID   sql.NullString
		metadataRaw  []byte
		ipAddress    sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&record.WorkspaceID,
		&userID,
		&record.Action,
		&resourceType,
		&resourceID,
		&metadataRaw,
		&ipAddress,
		&record.CreatedAt,
	); err != nil {
		return nil, err
	}
	record.UserID = nullableString(userID)
	record.ResourceType = nullableString(resourceType)
	record.ResourceID = nullableString(resourceID)
	record.Metadata = decodeAuditLogMetadata(metadataRaw)
	record.IPAddress = nullableString(ipAddress)
	record.CreatedAt = record.CreatedAt.UTC()
	return &record, nil
}

func encodeAuditLogCursor(createdAt time.Time, id string) string {
	raw := createdAt.UTC().Format(time.RFC3339Nano) + auditLogCursorSepChar + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeAuditLogCursor(cursor string) (*auditLogCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, err
	}
	timestampText, id, ok := strings.Cut(string(decoded), auditLogCursorSepChar)
	if !ok || strings.TrimSpace(id) == "" {
		return nil, errors.New("malformed audit cursor")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, timestampText)
	if err != nil {
		return nil, err
	}
	return &auditLogCursor{CreatedAt: createdAt.UTC(), ID: id}, nil
}

func normalizeOptionalAuditText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func nullIfBlank(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
