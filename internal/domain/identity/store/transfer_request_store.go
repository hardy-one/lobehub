package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// TransferRequestTTL mirrors TRANSFER_REQUEST_TTL_MS (7 days).
	TransferRequestTTL = 7 * 24 * time.Hour
	// TransferPendingListDefaultLimit mirrors PENDING_TRANSFER_LIST_LIMIT (50).
	TransferPendingListDefaultLimit = 50
	// TransferPendingListMaxLimit bounds pages accepted by the transfer list API.
	TransferPendingListMaxLimit = 100

	transferRequestSelectColumns = `id, resource_type, resource_id, workspace_id,
		initiator_id, recipient_id, previous_owner_id, status, options,
		expires_at, resolved_at, accessed_at, created_at, updated_at`
)

// Transfer request sentinel errors. They carry no SQL or driver detail.
var (
	ErrTransferRequestNotFound       = errors.New("identity/store: transfer request not found")
	ErrTransferRequestAlreadyPending = errors.New("identity/store: resource already has a pending transfer request")
	ErrTransferRequestNotPending     = errors.New("identity/store: transfer request is not pending")
	ErrTransferRequestExpired        = errors.New("identity/store: transfer request expired")
	ErrTransferRecipientIneligible   = errors.New("identity/store: transfer recipient is not an active member")
	ErrTransferRecipientViewer       = errors.New("identity/store: transfer recipient cannot own resources")
	ErrTransferRequestStale          = errors.New("identity/store: transfer resource changed")
	ErrTransferInitiatorStale        = errors.New("identity/store: transfer initiator authority changed")
	ErrTransferUnsupported           = errors.New("identity/store: transfer resource type is not supported")
	ErrTransferAgentOwnedByGroup     = errors.New("identity/store: agent is owned by a chat group")
	ErrTransferSharedBlocked         = errors.New("identity/store: agent has a share link")
	ErrTransferInProgress            = errors.New("identity/store: agent transfer job is in progress")
	ErrTransferCopyInProgress        = errors.New("identity/store: agent copy job is in progress")
	ErrTransferGroupHiddenMember     = errors.New("identity/store: group has an inaccessible member agent")
)

var transferResourceTypes = map[string]struct{}{
	"agent":         {},
	"agentGroup":    {},
	"document":      {},
	"file":          {},
	"knowledgeBase": {},
}

var transferRequestStatuses = map[string]struct{}{
	"pending":   {},
	"accepted":  {},
	"declined":  {},
	"cancelled": {},
	"expired":   {},
}

// IsTransferResourceType reports whether value is one of TRANSFER_RESOURCE_TYPES.
func IsTransferResourceType(value string) bool {
	_, ok := transferResourceTypes[value]
	return ok
}

// IsTransferRequestStatus reports whether value is one of the baseline
// RESOURCE_TRANSFER_REQUEST_STATUSES.
func IsTransferRequestStatus(value string) bool {
	_, ok := transferRequestStatuses[value]
	return ok
}

// TransferStoreOptions configures a workspace-scoped transfer request store.
type TransferStoreOptions struct {
	WorkspaceID string
	Clock       func() time.Time
}

// TransferRequestRecord mirrors one public.resource_transfer_requests row.
type TransferRequestRecord struct {
	ID              string
	ResourceType    string
	ResourceID      string
	WorkspaceID     string
	InitiatorID     *string
	RecipientID     *string
	PreviousOwnerID *string
	Status          string
	Options         map[string]any
	ExpiresAt       time.Time
	ResolvedAt      *time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// CreateTransferRequestParams inserts one pending request.
type CreateTransferRequestParams struct {
	ResourceType    string
	ResourceID      string
	InitiatorID     string
	RecipientID     string
	PreviousOwnerID string
	Options         map[string]any
}

// TransferListOptions filters and paginates the caller's requests.
type TransferListOptions struct {
	UserID       string
	Status       *string
	ResourceType *string
	Limit        int
	Offset       int
}

// TransferRequestStore is the PostgreSQL store for
// public.resource_transfer_requests, aligned with ResourceTransferRequestModel
// (packages/database/src/models/resourceTransferRequest.ts).
type TransferRequestStore struct {
	db          *sql.DB
	workspaceID string
	now         func() time.Time
}

// NewTransferRequestStore creates a workspace-scoped store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTransferRequestStore(db *sql.DB, opts TransferStoreOptions) *TransferRequestStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TransferRequestStore{
		db:          db,
		workspaceID: strings.TrimSpace(opts.WorkspaceID),
		now:         now,
	}
}

func (s *TransferRequestStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if s.workspaceID == "" {
		return fmt.Errorf("%w: workspace id is required", ErrDataInvalidArgument)
	}
	return nil
}

func (s *TransferRequestStore) utcNow() time.Time {
	return s.now().UTC()
}

func scanTransferRequest(scanner rowScanner) (*TransferRequestRecord, error) {
	var (
		rec         TransferRequestRecord
		initiatorID sql.NullString
		recipientID sql.NullString
		prevOwnerID sql.NullString
		optionsRaw  []byte
		resolvedAt  sql.NullTime
	)
	if err := scanner.Scan(
		&rec.ID, &rec.ResourceType, &rec.ResourceID, &rec.WorkspaceID,
		&initiatorID, &recipientID, &prevOwnerID, &rec.Status, &optionsRaw,
		&rec.ExpiresAt, &resolvedAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.InitiatorID = nullableStringValue(initiatorID)
	rec.RecipientID = nullableStringValue(recipientID)
	rec.PreviousOwnerID = nullableStringValue(prevOwnerID)
	rec.Options = decodeTransferOptions(optionsRaw)
	rec.ResolvedAt = nullableTimeValue(resolvedAt)
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	rec.AccessedAt = rec.AccessedAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return &rec, nil
}

func decodeTransferOptions(raw []byte) map[string]any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	if out == nil {
		return nil
	}
	return out
}

func encodeTransferOptions(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: encode options: %v", ErrDataInvalidArgument, err)
	}
	return string(encoded), nil
}

func requireTransferRequestUUID(value string) (string, error) {
	if _, err := uuid.Parse(value); err != nil {
		return "", fmt.Errorf("%w: id must be a valid uuid", ErrDataInvalidArgument)
	}
	return value, nil
}

// Create expires any overdue live request for the same resource first, then
// inserts a new pending request with a 7-day TTL. The partial unique index
// resource_transfer_requests_pending_resource_unique arbitrates concurrent
// creations and maps to ErrTransferRequestAlreadyPending.
func (s *TransferRequestStore) Create(ctx context.Context, params CreateTransferRequestParams) (*TransferRequestRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create transfer request", ctx); err != nil {
		return nil, err
	}
	if !IsTransferResourceType(params.ResourceType) {
		return nil, fmt.Errorf("%w: invalid resource type", ErrDataInvalidArgument)
	}
	if strings.TrimSpace(params.ResourceID) == "" {
		return nil, fmt.Errorf("%w: resource id is required", ErrDataInvalidArgument)
	}
	if strings.TrimSpace(params.InitiatorID) == "" {
		return nil, fmt.Errorf("%w: initiator id is required", ErrDataInvalidArgument)
	}
	if strings.TrimSpace(params.RecipientID) == "" {
		return nil, fmt.Errorf("%w: recipient id is required", ErrDataInvalidArgument)
	}
	previousOwner := strings.TrimSpace(params.PreviousOwnerID)
	if previousOwner == "" {
		previousOwner = params.InitiatorID
	}
	optionsArg, err := encodeTransferOptions(params.Options)
	if err != nil {
		return nil, err
	}

	now := s.utcNow()
	expiresAt := now.Add(TransferRequestTTL)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("create transfer request", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	// A stale pending row past its TTL must not block a new request: the
	// partial unique index only sees status, so stamp it expired first and
	// settle its linked notifications in the same transaction.
	if _, err := expireTransferRowsTx(ctx, tx, `workspace_id = $2 AND resource_type = $3 AND resource_id = $4
		AND status = 'pending' AND recipient_id IS NOT NULL AND expires_at <= $1`,
		[]any{s.workspaceID, params.ResourceType, params.ResourceID}, now); err != nil {
		return nil, err
	}

	insertQuery := fmt.Sprintf(`INSERT INTO resource_transfer_requests
		(id, resource_type, resource_id, workspace_id, initiator_id, recipient_id,
		 previous_owner_id, status, options, expires_at, accessed_at, created_at, updated_at)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, 'pending', $7, $8, $9, $9, $9)
		RETURNING %s`, transferRequestSelectColumns)
	rec, err := scanTransferRequest(tx.QueryRowContext(ctx, insertQuery,
		params.ResourceType, params.ResourceID, s.workspaceID,
		params.InitiatorID, params.RecipientID, previousOwner,
		optionsArg, expiresAt, now))
	if err != nil {
		return nil, mapStoreDataError("create transfer request", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit transfer request", ctx, err)
	}
	return rec, nil
}

// GetByID returns one request in the store's workspace, applying lazy expiry to
// an overdue pending row.
func (s *TransferRequestStore) GetByID(ctx context.Context, id string) (*TransferRequestRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get transfer request", ctx); err != nil {
		return nil, err
	}
	id, err := requireTransferRequestUUID(id)
	if err != nil {
		return nil, err
	}
	query := fmt.Sprintf(`SELECT %s FROM resource_transfer_requests
		WHERE id = $1 AND workspace_id = $2 LIMIT 1`, transferRequestSelectColumns)
	rec, err := scanTransferRequest(s.db.QueryRowContext(ctx, query, id, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotFound
	}
	if err != nil {
		return nil, mapStoreDataError("get transfer request", ctx, err)
	}
	return s.applyLazyExpiry(ctx, rec)
}

// GetByIDForUser returns one request only when userID is its initiator or
// recipient, applying lazy expiry. Other callers get ErrTransferRequestNotFound.
func (s *TransferRequestStore) GetByIDForUser(ctx context.Context, id, userID string) (*TransferRequestRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get transfer request", ctx); err != nil {
		return nil, err
	}
	id, err := requireTransferRequestUUID(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrDataInvalidArgument)
	}
	query := fmt.Sprintf(`SELECT %s FROM resource_transfer_requests
		WHERE id = $1 AND workspace_id = $2
		  AND (initiator_id = $3 OR recipient_id = $3)
		LIMIT 1`, transferRequestSelectColumns)
	rec, err := scanTransferRequest(s.db.QueryRowContext(ctx, query, id, s.workspaceID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotFound
	}
	if err != nil {
		return nil, mapStoreDataError("get transfer request", ctx, err)
	}
	return s.applyLazyExpiry(ctx, rec)
}

func (s *TransferRequestStore) applyLazyExpiry(ctx context.Context, rec *TransferRequestRecord) (*TransferRequestRecord, error) {
	if rec.Status != "pending" || rec.ExpiresAt.After(s.utcNow()) {
		return rec, nil
	}
	now := s.utcNow()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin expire transfer request", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	query := fmt.Sprintf(`UPDATE resource_transfer_requests
		SET status = 'expired', resolved_at = $1, updated_at = $1
		WHERE id = $2 AND workspace_id = $3 AND status = 'pending'
		RETURNING %s`, transferRequestSelectColumns)
	updated, err := scanTransferRequest(tx.QueryRowContext(ctx, query, now, rec.ID, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		// A race resolved it first; reload whatever won and still settle its
		// notice (idempotent when already settled).
		reloadQuery := fmt.Sprintf(`SELECT %s FROM resource_transfer_requests
			WHERE id = $1 AND workspace_id = $2 LIMIT 1`, transferRequestSelectColumns)
		reloaded, reloadErr := scanTransferRequest(tx.QueryRowContext(ctx, reloadQuery, rec.ID, s.workspaceID))
		if reloadErr != nil {
			return nil, mapStoreDataError("reload transfer request", ctx, reloadErr)
		}
		if err := settleTransferNotificationsTx(ctx, tx, []string{rec.ID}, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, mapStoreDataError("commit reload transfer request", ctx, err)
		}
		return reloaded, nil
	}
	if err != nil {
		return nil, mapStoreDataError("expire transfer request", ctx, err)
	}
	if err := settleTransferNotificationsTx(ctx, tx, []string{rec.ID}, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit expire transfer request", ctx, err)
	}
	return updated, nil
}

// ListForUser lists requests in the store workspace where userID is initiator
// or recipient, newest first. Overdue pending rows in the caller's scope are
// stamped expired before filtering so status filters observe the real state.
func (s *TransferRequestStore) ListForUser(ctx context.Context, opts TransferListOptions) ([]TransferRequestRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := dataContextError("list transfer requests", ctx); err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(opts.UserID) == "" {
		return nil, 0, fmt.Errorf("%w: user id is required", ErrDataInvalidArgument)
	}
	limit := opts.Limit
	if limit == 0 {
		limit = TransferPendingListDefaultLimit
	}
	if limit < 1 || limit > TransferPendingListMaxLimit {
		return nil, 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrDataInvalidArgument, TransferPendingListMaxLimit)
	}
	if opts.Offset < 0 {
		return nil, 0, fmt.Errorf("%w: offset must not be negative", ErrDataInvalidArgument)
	}
	if opts.Status != nil && *opts.Status != "" && !IsTransferRequestStatus(*opts.Status) {
		return nil, 0, fmt.Errorf("%w: invalid status", ErrDataInvalidArgument)
	}
	if opts.ResourceType != nil && *opts.ResourceType != "" && !IsTransferResourceType(*opts.ResourceType) {
		return nil, 0, fmt.Errorf("%w: invalid resource type", ErrDataInvalidArgument)
	}

	now := s.utcNow()
	expireTx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, mapStoreDataError("begin expire transfer requests", ctx, err)
	}
	if _, err := expireTransferRowsTx(ctx, expireTx, `workspace_id = $2 AND (initiator_id = $3 OR recipient_id = $3)
		AND status = 'pending' AND expires_at <= $1`,
		[]any{s.workspaceID, opts.UserID}, now); err != nil {
		_ = expireTx.Rollback()
		return nil, 0, err
	}
	if err := expireTx.Commit(); err != nil {
		return nil, 0, mapStoreDataError("commit expire transfer requests", ctx, err)
	}

	conditions := []string{
		"workspace_id = $1",
		"(initiator_id = $2 OR recipient_id = $2)",
	}
	args := []any{s.workspaceID, opts.UserID}
	if opts.Status != nil && *opts.Status != "" {
		args = append(args, *opts.Status)
		conditions = append(conditions, fmt.Sprintf("status = $%d", len(args)))
	}
	if opts.ResourceType != nil && *opts.ResourceType != "" {
		args = append(args, *opts.ResourceType)
		conditions = append(conditions, fmt.Sprintf("resource_type = $%d", len(args)))
	}
	where := strings.Join(conditions, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*)::bigint FROM resource_transfer_requests WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, mapStoreDataError("count transfer requests", ctx, err)
	}

	limitPlaceholder := len(args) + 1
	offsetPlaceholder := len(args) + 2
	listArgs := append(append([]any{}, args...), limit, opts.Offset)
	query := fmt.Sprintf(`SELECT %s FROM resource_transfer_requests WHERE %s
		ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`,
		transferRequestSelectColumns, where, limitPlaceholder, offsetPlaceholder)
	rows, err := s.db.QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, mapStoreDataError("list transfer requests", ctx, err)
	}
	defer rows.Close()
	out := make([]TransferRequestRecord, 0)
	for rows.Next() {
		rec, scanErr := scanTransferRequest(rows)
		if scanErr != nil {
			return nil, 0, mapStoreDataError("scan transfer request", ctx, scanErr)
		}
		out = append(out, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapStoreDataError("iterate transfer requests", ctx, err)
	}
	return out, total, nil
}

// Reject transitions a live pending request to declined for its recipient.
func (s *TransferRequestStore) Reject(ctx context.Context, id, recipientID string) (*TransferRequestRecord, error) {
	return s.transition(ctx, id, recipientID, "recipient", "declined", false)
}

// Cancel transitions a live pending request to cancelled for its initiator.
func (s *TransferRequestStore) Cancel(ctx context.Context, id, initiatorID string) (*TransferRequestRecord, error) {
	return s.transition(ctx, id, initiatorID, "initiator", "cancelled", false)
}

func (s *TransferRequestStore) transition(
	ctx context.Context,
	id, actorID, actorRole, targetStatus string,
	checkRecipientMembership bool,
) (*TransferRequestRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("transition transfer request", ctx); err != nil {
		return nil, err
	}
	id, err := requireTransferRequestUUID(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(actorID) == "" {
		return nil, fmt.Errorf("%w: actor id is required", ErrDataInvalidArgument)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("transition transfer request", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	selectQuery := fmt.Sprintf(`SELECT %s FROM resource_transfer_requests
		WHERE id = $1 AND workspace_id = $2 FOR UPDATE`, transferRequestSelectColumns)
	rec, err := scanTransferRequest(tx.QueryRowContext(ctx, selectQuery, id, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotFound
	}
	if err != nil {
		return nil, mapStoreDataError("lock transfer request", ctx, err)
	}

	// Hide existence from callers that are not the required party.
	if actorRole == "recipient" {
		if rec.RecipientID == nil || *rec.RecipientID != actorID {
			return nil, ErrTransferRequestNotFound
		}
	} else if rec.InitiatorID == nil || *rec.InitiatorID != actorID {
		return nil, ErrTransferRequestNotFound
	}

	now := s.utcNow()
	if rec.Status == "pending" && !rec.ExpiresAt.After(now) {
		if err := s.stampExpiredTx(ctx, tx, rec.ID, now); err != nil {
			return nil, err
		}
		if err := settleTransferNotificationsTx(ctx, tx, []string{rec.ID}, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, mapStoreDataError("commit expired transfer request", ctx, err)
		}
		return nil, ErrTransferRequestExpired
	}
	if rec.Status == "expired" {
		return nil, ErrTransferRequestExpired
	}
	if rec.Status != "pending" {
		return nil, ErrTransferRequestNotPending
	}

	if checkRecipientMembership {
		var role string
		err := tx.QueryRowContext(ctx, `SELECT wm.role
			FROM workspace_members wm
			INNER JOIN workspaces w ON w.id = wm.workspace_id
			WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
			FOR UPDATE OF wm`, s.workspaceID, actorID).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTransferRecipientIneligible
		}
		if err != nil {
			return nil, mapStoreDataError("lock transfer recipient membership", ctx, err)
		}
		if strings.ToLower(strings.TrimSpace(role)) == "viewer" {
			return nil, ErrTransferRecipientViewer
		}
	}

	updateQuery := fmt.Sprintf(`UPDATE resource_transfer_requests
		SET status = $1, resolved_at = $2, updated_at = $2
		WHERE id = $3 AND workspace_id = $4 AND status = 'pending'
		RETURNING %s`, transferRequestSelectColumns)
	updated, err := scanTransferRequest(tx.QueryRowContext(ctx, updateQuery,
		targetStatus, now, rec.ID, s.workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferRequestNotPending
	}
	if err != nil {
		return nil, mapStoreDataError("update transfer request", ctx, err)
	}
	if err := settleTransferNotificationsTx(ctx, tx, []string{updated.ID}, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit transfer request transition", ctx, err)
	}
	return updated, nil
}

func (s *TransferRequestStore) stampExpiredTx(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE resource_transfer_requests
		SET status = 'expired', resolved_at = $1, updated_at = $1
		WHERE id = $2 AND workspace_id = $3 AND status = 'pending'`,
		now, id, s.workspaceID)
	if err != nil {
		return mapStoreDataError("expire transfer request", ctx, err)
	}
	return nil
}

// InvalidateRequest retires one pending request as cancelled (e.g. the
// resource changed or was deleted). It is conditional on pending so a racing
// replacement request for the same resource is never touched.
func (s *TransferRequestStore) InvalidateRequest(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("invalidate transfer request", ctx); err != nil {
		return false, err
	}
	id, err := requireTransferRequestUUID(id)
	if err != nil {
		return false, err
	}
	now := s.utcNow()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapStoreDataError("begin invalidate transfer request", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var invalidatedID string
	err = tx.QueryRowContext(ctx, `UPDATE resource_transfer_requests
		SET status = 'cancelled', resolved_at = $1, updated_at = $1
		WHERE id = $2 AND workspace_id = $3 AND status = 'pending'
		RETURNING id`, now, id, s.workspaceID).Scan(&invalidatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapStoreDataError("invalidate transfer request", ctx, err)
	}
	if err := settleTransferNotificationsTx(ctx, tx, []string{invalidatedID}, now); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, mapStoreDataError("commit invalidate transfer request", ctx, err)
	}
	return true, nil
}

// InvalidateForResources voids every live request for the given resource ids
// in the store workspace, e.g. when a resource is deleted or leaves the
// workspace.
func (s *TransferRequestStore) InvalidateForResources(ctx context.Context, resourceType string, resourceIDs []string) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := dataContextError("invalidate transfer resources", ctx); err != nil {
		return 0, err
	}
	if !IsTransferResourceType(resourceType) {
		return 0, fmt.Errorf("%w: invalid resource type", ErrDataInvalidArgument)
	}
	if len(resourceIDs) == 0 {
		return 0, nil
	}
	now := s.utcNow()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapStoreDataError("begin invalidate transfer resources", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	args := []any{now, s.workspaceID, resourceType}
	placed := make([]string, 0, len(resourceIDs))
	for _, resourceID := range resourceIDs {
		args = append(args, resourceID)
		placed = append(placed, fmt.Sprintf("$%d", len(args)))
	}
	query := fmt.Sprintf(`UPDATE resource_transfer_requests
		SET status = 'cancelled', resolved_at = $1, updated_at = $1
		WHERE workspace_id = $2 AND resource_type = $3
		  AND resource_id IN (%s) AND status = 'pending' RETURNING id`, strings.Join(placed, ", "))
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, mapStoreDataError("invalidate transfer resources", ctx, err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return 0, mapStoreDataError("scan invalidated transfer resources", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, mapStoreDataError("iterate invalidated transfer resources", ctx, err)
	}
	rows.Close()
	if err := settleTransferNotificationsTx(ctx, tx, ids, now); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapStoreDataError("commit invalidate transfer resources", ctx, err)
	}
	return int64(len(ids)), nil
}
