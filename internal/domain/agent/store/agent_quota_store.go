package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// AgentQuotaStoreOptions configures a per-request quota store.
type AgentQuotaStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// QuotaWindowInput is the upsert payload for public.agent_quota_windows.
type QuotaWindowInput struct {
	AccountID            string
	LimitType            string
	ScopeKey             string
	ResetsAt             time.Time
	WindowStartAt        time.Time
	WindowSeconds        int
	PeakUtilization      int
	LastUtilization      *int
	RateLimitedAt        *time.Time
	ObservedCostUSD      *float64
	ObservedTokens       *int64
	EstimatedCapacityUSD *float64
	Contaminated         bool
	FirstSeenAt          *time.Time
	LastSeenAt           *time.Time
}

// QuotaWindowRecord mirrors one public.agent_quota_windows row.
type QuotaWindowRecord struct {
	ID                   string
	AccountID            string
	UserID               string
	WorkspaceID          *string
	LimitType            string
	ScopeKey             string
	ResetsAt             time.Time
	WindowStartAt        time.Time
	WindowSeconds        int
	PeakUtilization      int
	LastUtilization      *int
	RateLimitedAt        *time.Time
	ObservedCostUSD      *float64
	ObservedTokens       *int64
	EstimatedCapacityUSD *float64
	Contaminated         bool
	FirstSeenAt          *time.Time
	LastSeenAt           *time.Time
	AccessedAt           time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// ListQuotaWindowsParams filters and paginates quota windows for one account.
type ListQuotaWindowsParams struct {
	AccountID  string
	LimitType  *string
	ScopeKey   *string
	ResetsFrom *time.Time
	ResetsTo   *time.Time
	Limit      int
	Offset     int
}

// QuotaSnapshotInput is the append payload for public.agent_quota_snapshots.
type QuotaSnapshotInput struct {
	AccountID   string
	DeviceID    *string
	LimitType   string
	ScopeKey    string
	ResetsAt    *time.Time
	Utilization int
	Severity    *string
	IsActive    *bool
	CapturedAt  *time.Time
	Raw         map[string]any
}

// QuotaSnapshotRecord mirrors one public.agent_quota_snapshots row.
type QuotaSnapshotRecord struct {
	ID          string
	AccountID   string
	UserID      string
	WorkspaceID *string
	DeviceID    *string
	LimitType   string
	ScopeKey    string
	ResetsAt    *time.Time
	Utilization int
	Severity    *string
	IsActive    *bool
	CapturedAt  time.Time
	Raw         map[string]any
	CreatedAt   time.Time
}

// ListQuotaSnapshotsParams filters and paginates snapshots for one account.
type ListQuotaSnapshotsParams struct {
	AccountID    string
	LimitType    *string
	ScopeKey     *string
	CapturedFrom *time.Time
	CapturedTo   *time.Time
	Limit        int
	Offset       int
}

// LatestQuotaSnapshotsParams selects the newest snapshot per bucket.
type LatestQuotaSnapshotsParams struct {
	AccountID string
	LimitType *string
	ScopeKey  *string
}

// AgentQuotaStore is the PostgreSQL store for the quota tables. It is
// immutable after construction and safe for concurrent use.
type AgentQuotaStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentQuotaStore creates a per-request quota store.
func NewAgentQuotaStore(db *sql.DB, opts AgentQuotaStoreOptions) *AgentQuotaStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentQuotaStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *AgentQuotaStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *AgentQuotaStore) workspaceIDPtr() *string {
	if s.workspaceID == "" {
		return nil
	}
	workspace := s.workspaceID
	return &workspace
}

func quotaNumericArg(value *float64) any {
	if value == nil {
		return nil
	}
	return strconv.FormatFloat(*value, 'f', 6, 64)
}

func quotaNumericValue(value float64) string {
	return strconv.FormatFloat(value, 'f', 6, 64)
}

func nullableIntValue(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt64Value(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func appendLimitOffset(b *queryBuilder, limit, offset int) (string, error) {
	if limit < 0 {
		return "", invalidInputError("list", "limit must not be negative")
	}
	if offset < 0 {
		return "", invalidInputError("list", "offset must not be negative")
	}
	clause := ""
	if limit > 0 {
		clause += " LIMIT " + b.add(limit)
	}
	if offset > 0 {
		clause += " OFFSET " + b.add(offset)
	}
	return clause, nil
}

func (s *AgentQuotaStore) requireVisibleAccount(
	ctx context.Context,
	db dbTX,
	op, accountID string,
) (string, error) {
	id, err := normalizeUUID(accountID)
	if err != nil {
		return "", invalidInputError(op, "account id must be a valid uuid")
	}
	b := &queryBuilder{}
	idPlaceholder := b.add(id) + "::uuid"
	cond := scopedVisibilityCondition(b, "apa", s.userID, s.workspaceID)
	query := `SELECT 1 FROM agent_provider_accounts apa WHERE apa.id = ` +
		idPlaceholder + ` AND ` + cond
	var one int
	err = db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return "", referenceError(op, "quota account not found")
	}
	if err != nil {
		return "", mapDBError(op, ctx, err)
	}
	return id, nil
}

func (s *AgentQuotaStore) requireVisibleDevice(
	ctx context.Context,
	db dbTX,
	op string,
	deviceID *string,
) (string, error) {
	if deviceID == nil || strings.TrimSpace(*deviceID) == "" {
		return "", nil
	}
	id, err := normalizeUUID(*deviceID)
	if err != nil {
		return "", invalidInputError(op, "device id must be a valid uuid")
	}
	b := &queryBuilder{}
	idPlaceholder := b.add(id) + "::uuid"
	cond := scopedVisibilityCondition(b, "d", s.userID, s.workspaceID)
	query := `SELECT 1 FROM devices d WHERE d.id = ` + idPlaceholder + ` AND ` + cond
	var one int
	err = db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return "", referenceError(op, "device not found")
	}
	if err != nil {
		return "", mapDBError(op, ctx, err)
	}
	return id, nil
}

const quotaWindowColumns = `w.id::text, w.account_id::text, w.user_id, w.workspace_id,
	w.limit_type, w.scope_key, w.resets_at, w.window_start_at, w.window_seconds,
	w.peak_utilization, w.last_utilization, w.rate_limited_at,
	w.observed_cost_usd::double precision, w.observed_tokens,
	w.estimated_capacity_usd::double precision, w.contaminated,
	w.first_seen_at, w.last_seen_at, w.accessed_at, w.created_at, w.updated_at`

const quotaWindowReturningColumns = `id::text, account_id::text, user_id, workspace_id,
	limit_type, scope_key, resets_at, window_start_at, window_seconds,
	peak_utilization, last_utilization, rate_limited_at,
	observed_cost_usd::double precision, observed_tokens,
	estimated_capacity_usd::double precision, contaminated,
	first_seen_at, last_seen_at, accessed_at, created_at, updated_at`

func scanQuotaWindow(row rowScanner) (*QuotaWindowRecord, error) {
	var (
		rec               QuotaWindowRecord
		workspaceID       sql.NullString
		lastUtilization   sql.NullInt64
		rateLimitedAt     sql.NullTime
		observedCost      sql.NullFloat64
		observedTokens    sql.NullInt64
		estimatedCapacity sql.NullFloat64
		firstSeenAt       sql.NullTime
		lastSeenAt        sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.AccountID, &rec.UserID, &workspaceID,
		&rec.LimitType, &rec.ScopeKey, &rec.ResetsAt, &rec.WindowStartAt, &rec.WindowSeconds,
		&rec.PeakUtilization, &lastUtilization, &rateLimitedAt,
		&observedCost, &observedTokens, &estimatedCapacity, &rec.Contaminated,
		&firstSeenAt, &lastSeenAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.LastUtilization = nullableInt(lastUtilization)
	rec.RateLimitedAt = nullableTime(rateLimitedAt)
	rec.ObservedCostUSD = nullableFloat64(observedCost)
	rec.ObservedTokens = nullableInt64(observedTokens)
	rec.EstimatedCapacityUSD = nullableFloat64(estimatedCapacity)
	rec.FirstSeenAt = nullableTime(firstSeenAt)
	rec.LastSeenAt = nullableTime(lastSeenAt)
	return &rec, nil
}

// UpsertWindow inserts or updates one quota window by its natural key.
func (s *AgentQuotaStore) UpsertWindow(
	ctx context.Context,
	input QuotaWindowInput,
) (*QuotaWindowRecord, error) {
	const op = "upsert quota window"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	limitType := strings.TrimSpace(input.LimitType)
	scopeKey := strings.TrimSpace(input.ScopeKey)
	resetsAt := input.ResetsAt.UTC()
	windowStartAt := input.WindowStartAt.UTC()
	if err := core.ValidateQuotaWindow(
		limitType, windowStartAt, resetsAt, input.WindowSeconds,
		input.PeakUtilization, input.LastUtilization,
	); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if input.AccountID == "" {
		return nil, invalidInputError(op, "account id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)

	accountID, err := s.requireVisibleAccount(ctx, tx, op, input.AccountID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	b := &queryBuilder{}
	args := []string{
		b.add(accountID) + "::uuid",
		b.add(s.userID),
		b.add(nullableStringArg(s.workspaceIDPtr())),
		b.add(limitType),
		b.add(scopeKey),
		b.add(resetsAt),
		b.add(windowStartAt),
		b.add(input.WindowSeconds),
		b.add(input.PeakUtilization),
		b.add(nullableIntValue(input.LastUtilization)),
		b.add(nullableTimeArg(input.RateLimitedAt)),
		b.add(quotaNumericArg(input.ObservedCostUSD)) + "::numeric",
		b.add(nullableInt64Value(input.ObservedTokens)),
		b.add(quotaNumericArg(input.EstimatedCapacityUSD)) + "::numeric",
		b.add(input.Contaminated),
		b.add(nullableTimeArg(input.FirstSeenAt)),
		b.add(nullableTimeArg(input.LastSeenAt)),
		b.add(now),
		b.add(now),
		b.add(now),
	}
	query := `INSERT INTO agent_quota_windows AS w (
		account_id, user_id, workspace_id, limit_type, scope_key, resets_at, window_start_at,
		window_seconds, peak_utilization, last_utilization, rate_limited_at, observed_cost_usd,
		observed_tokens, estimated_capacity_usd, contaminated, first_seen_at, last_seen_at,
		accessed_at, created_at, updated_at
	) VALUES (` + strings.Join(args, ", ") + `)
	ON CONFLICT (account_id, limit_type, scope_key, resets_at) DO UPDATE SET
		contaminated = EXCLUDED.contaminated,
		estimated_capacity_usd = EXCLUDED.estimated_capacity_usd,
		last_seen_at = EXCLUDED.last_seen_at,
		last_utilization = EXCLUDED.last_utilization,
		observed_cost_usd = EXCLUDED.observed_cost_usd,
		observed_tokens = EXCLUDED.observed_tokens,
		peak_utilization = GREATEST(w.peak_utilization, EXCLUDED.peak_utilization),
		rate_limited_at = COALESCE(w.rate_limited_at, EXCLUDED.rate_limited_at),
		updated_at = EXCLUDED.updated_at
	RETURNING ` + quotaWindowReturningColumns
	rec, err := scanQuotaWindow(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// ListWindows lists scoped quota windows for one visible account.
func (s *AgentQuotaStore) ListWindows(
	ctx context.Context,
	params ListQuotaWindowsParams,
) ([]*QuotaWindowRecord, int, error) {
	const op = "list quota windows"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	accountID, err := normalizeUUID(params.AccountID)
	if err != nil {
		return nil, 0, invalidInputError(op, "account id must be a valid uuid")
	}
	if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"w.account_id = " + b.add(accountID) + "::uuid",
		scopedRowCondition(b, "w", s.userID, s.workspaceID),
	}
	if params.LimitType != nil && strings.TrimSpace(*params.LimitType) != "" {
		conditions = append(conditions, "w.limit_type = "+b.add(strings.TrimSpace(*params.LimitType)))
	}
	if params.ScopeKey != nil {
		conditions = append(conditions, "w.scope_key = "+b.add(strings.TrimSpace(*params.ScopeKey)))
	}
	if params.ResetsFrom != nil {
		conditions = append(conditions, "w.resets_at >= "+b.add(params.ResetsFrom.UTC()))
	}
	if params.ResetsTo != nil {
		conditions = append(conditions, "w.resets_at <= "+b.add(params.ResetsTo.UTC()))
	}
	where := strings.Join(conditions, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_quota_windows w WHERE `+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + quotaWindowColumns + ` FROM agent_quota_windows w WHERE ` +
		where + ` ORDER BY w.resets_at DESC, w.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*QuotaWindowRecord, 0)
	for rows.Next() {
		rec, scanErr := scanQuotaWindow(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

const quotaSnapshotColumns = `s.id::text, s.account_id::text, s.user_id, s.workspace_id,
	s.device_id::text, s.limit_type, s.scope_key, s.resets_at, s.utilization,
	s.severity, s.is_active, s.captured_at, s.raw, s.created_at`

const quotaSnapshotReturningColumns = `id::text, account_id::text, user_id, workspace_id,
	device_id::text, limit_type, scope_key, resets_at, utilization,
	severity, is_active, captured_at, raw, created_at`

func scanQuotaSnapshot(row rowScanner) (*QuotaSnapshotRecord, error) {
	var (
		rec         QuotaSnapshotRecord
		workspaceID sql.NullString
		deviceID    sql.NullString
		resetsAt    sql.NullTime
		severity    sql.NullString
		isActive    sql.NullBool
		raw         []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.AccountID, &rec.UserID, &workspaceID,
		&deviceID, &rec.LimitType, &rec.ScopeKey, &resetsAt, &rec.Utilization,
		&severity, &isActive, &rec.CapturedAt, &raw, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DeviceID = nullableString(deviceID)
	rec.ResetsAt = nullableTime(resetsAt)
	rec.Severity = nullableString(severity)
	rec.IsActive = nullableBool(isActive)
	decoded, err := decodeJSONObject(raw)
	if err != nil {
		return nil, err
	}
	rec.Raw = decoded
	return &rec, nil
}

// CreateSnapshot appends one provider utilization reading.
func (s *AgentQuotaStore) CreateSnapshot(
	ctx context.Context,
	input QuotaSnapshotInput,
) (*QuotaSnapshotRecord, error) {
	const op = "create quota snapshot"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	limitType := strings.TrimSpace(input.LimitType)
	scopeKey := strings.TrimSpace(input.ScopeKey)
	now := s.now().UTC()
	capturedAt := now
	if input.CapturedAt != nil {
		capturedAt = input.CapturedAt.UTC()
	}
	if err := core.ValidateQuotaSnapshot(limitType, input.Utilization, capturedAt); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if input.AccountID == "" {
		return nil, invalidInputError(op, "account id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	accountID, err := s.requireVisibleAccount(ctx, tx, op, input.AccountID)
	if err != nil {
		return nil, err
	}
	deviceID, err := s.requireVisibleDevice(ctx, tx, op, input.DeviceID)
	if err != nil {
		return nil, err
	}
	rawArg, err := encodeJSONObjectArg(input.Raw)
	if err != nil {
		return nil, invalidInputError(op, "raw must be a JSON object")
	}
	var deviceArg any
	if deviceID != "" {
		deviceArg = deviceID
	}
	var resetsAt any
	if input.ResetsAt != nil {
		resetsAt = input.ResetsAt.UTC()
	}
	b := &queryBuilder{}
	args := []string{
		b.add(accountID) + "::uuid",
		b.add(s.userID),
		b.add(nullableStringArg(s.workspaceIDPtr())),
		b.add(deviceArg) + "::uuid",
		b.add(limitType),
		b.add(scopeKey),
		b.add(resetsAt),
		b.add(input.Utilization),
		b.add(nullableStringArg(input.Severity)),
		b.add(nullableBoolArg(input.IsActive)),
		b.add(capturedAt),
		b.add(rawArg),
		b.add(now),
	}
	query := `INSERT INTO agent_quota_snapshots AS s (
		account_id, user_id, workspace_id, device_id, limit_type, scope_key, resets_at,
		utilization, severity, is_active, captured_at, raw, created_at
	) VALUES (` + strings.Join(args, ", ") + `) RETURNING ` + quotaSnapshotReturningColumns
	rec, err := scanQuotaSnapshot(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentQuotaStore) snapshotConditions(
	b *queryBuilder,
	accountID string,
	limitType, scopeKey *string,
	from, to *time.Time,
) []string {
	conditions := []string{
		"s.account_id = " + b.add(accountID) + "::uuid",
		scopedRowCondition(b, "s", s.userID, s.workspaceID),
	}
	if limitType != nil && strings.TrimSpace(*limitType) != "" {
		conditions = append(conditions, "s.limit_type = "+b.add(strings.TrimSpace(*limitType)))
	}
	if scopeKey != nil {
		conditions = append(conditions, "s.scope_key = "+b.add(strings.TrimSpace(*scopeKey)))
	}
	if from != nil {
		conditions = append(conditions, "s.captured_at >= "+b.add(from.UTC()))
	}
	if to != nil {
		conditions = append(conditions, "s.captured_at <= "+b.add(to.UTC()))
	}
	return conditions
}

// ListSnapshots lists scoped snapshots for one visible account, oldest first.
func (s *AgentQuotaStore) ListSnapshots(
	ctx context.Context,
	params ListQuotaSnapshotsParams,
) ([]*QuotaSnapshotRecord, int, error) {
	const op = "list quota snapshots"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	accountID, err := normalizeUUID(params.AccountID)
	if err != nil {
		return nil, 0, invalidInputError(op, "account id must be a valid uuid")
	}
	if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := s.snapshotConditions(
		b, accountID, params.LimitType, params.ScopeKey, params.CapturedFrom, params.CapturedTo,
	)
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_quota_snapshots s WHERE `+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + quotaSnapshotColumns + ` FROM agent_quota_snapshots s WHERE ` +
		where + ` ORDER BY s.captured_at ASC, s.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*QuotaSnapshotRecord, 0)
	for rows.Next() {
		rec, scanErr := scanQuotaSnapshot(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

// LatestSnapshots returns the newest snapshot per (limit_type, scope_key).
func (s *AgentQuotaStore) LatestSnapshots(
	ctx context.Context,
	params LatestQuotaSnapshotsParams,
) ([]*QuotaSnapshotRecord, error) {
	const op = "get latest quota snapshots"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	accountID, err := normalizeUUID(params.AccountID)
	if err != nil {
		return nil, invalidInputError(op, "account id must be a valid uuid")
	}
	if _, err := s.requireVisibleAccount(ctx, s.db, op, accountID); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.snapshotConditions(b, accountID, params.LimitType, params.ScopeKey, nil, nil)
	query := `SELECT DISTINCT ON (s.limit_type, s.scope_key) ` + quotaSnapshotColumns + `
		FROM agent_quota_snapshots s
		WHERE ` + strings.Join(conditions, " AND ") + `
		ORDER BY s.limit_type ASC, s.scope_key ASC, s.captured_at DESC, s.id ASC`
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*QuotaSnapshotRecord, 0)
	for rows.Next() {
		rec, scanErr := scanQuotaSnapshot(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}
