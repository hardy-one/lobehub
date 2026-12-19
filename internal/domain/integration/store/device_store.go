package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
)

const deviceColumns = `id::text, user_id, device_id, identity_source, hostname,
	platform, friendly_name, default_cwd, array_to_json(recent_cwds)::text AS recent_cwds,
	first_seen_at, last_seen_at, accessed_at, created_at, updated_at, workspace_id,
	working_dirs, visibility, shared_from_device_id, architecture, metadata`

// DeviceStore is the PostgreSQL store for public.devices. It is immutable
// after construction and safe for concurrent use; construct one per request so
// UserID and WorkspaceID never leak across requests.
type DeviceStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewDeviceStore creates a per-request device store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewDeviceStore(db *sql.DB, opts DeviceStoreOptions) *DeviceStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &DeviceStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func deviceMetadataArg(metadata map[string]string) (any, error) {
	if metadata == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("encode device metadata: %w", err)
	}
	return string(encoded), nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDevice(row rowScanner) (*DeviceRecord, error) {
	var (
		rec           DeviceRecord
		hostname      sql.NullString
		platform      sql.NullString
		friendlyName  sql.NullString
		defaultCWD    sql.NullString
		recentCWDsRaw sql.NullString
		workspaceID   sql.NullString
		workingRaw    []byte
		sharedFrom    sql.NullString
		architecture  sql.NullString
		metadataRaw   []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&rec.DeviceID,
		&rec.IdentitySource,
		&hostname,
		&platform,
		&friendlyName,
		&defaultCWD,
		&recentCWDsRaw,
		&rec.FirstSeenAt,
		&rec.LastSeenAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&workspaceID,
		&workingRaw,
		&rec.Visibility,
		&sharedFrom,
		&architecture,
		&metadataRaw,
	); err != nil {
		return nil, err
	}
	rec.Hostname = nullableString(hostname)
	rec.Platform = nullableString(platform)
	rec.FriendlyName = nullableString(friendlyName)
	rec.DefaultCWD = nullableString(defaultCWD)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.SharedFromDeviceID = nullableString(sharedFrom)
	rec.Architecture = nullableString(architecture)

	if recentCWDsRaw.Valid {
		recent, err := decodeStringList([]byte(recentCWDsRaw.String))
		if err != nil {
			return nil, err
		}
		rec.RecentCWDs = recent
	}
	workingDirs, err := decodeJSONValue(workingRaw)
	if err != nil {
		return nil, err
	}
	rec.WorkingDirs = workingDirs
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.Metadata = metadata
	return &rec, nil
}

// RegisterPersonal upserts one personal device row on
// (user_id, device_id) WHERE workspace_id IS NULL. Machine-reported fields and
// last_seen_at refresh on conflict, metadata merges, and user-owned fields
// survive. A conflict with a managed cloud device returns
// ErrManagedDeviceConflict.
func (s *DeviceStore) RegisterPersonal(
	ctx context.Context,
	input RegisterDeviceInput,
) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("register personal device", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("register personal device", "user id is required")
	}
	if strings.TrimSpace(input.DeviceID) == "" {
		return nil, invalidInputError("register personal device", "device id is required")
	}
	metadataArg, err := deviceMetadataArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("register personal device", err.Error())
	}
	now := s.now()

	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO devices (
			user_id, device_id, identity_source, hostname, platform, architecture,
			metadata, first_seen_at, last_seen_at, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $8, $8, $8, $8)
		ON CONFLICT (user_id, device_id) WHERE workspace_id IS NULL
		DO UPDATE SET
			identity_source = EXCLUDED.identity_source,
			hostname = COALESCE(EXCLUDED.hostname, devices.hostname),
			platform = COALESCE(EXCLUDED.platform, devices.platform),
			architecture = COALESCE(EXCLUDED.architecture, devices.architecture),
			metadata = CASE
				WHEN $7::jsonb IS NULL THEN devices.metadata
				ELSE COALESCE(devices.metadata, '{}'::jsonb) || EXCLUDED.metadata
			END,
			last_seen_at = EXCLUDED.last_seen_at
		WHERE devices.identity_source <> $9
		RETURNING %s`, deviceColumns),
		s.userID,
		input.DeviceID,
		input.IdentitySource,
		nullableStringArg(input.Hostname),
		nullableStringArg(input.Platform),
		nullableStringArg(input.Architecture),
		metadataArg,
		now,
		core.ManagedCloudDeviceIdentitySource,
	)
	rec, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrManagedDeviceConflict
	}
	if err != nil {
		return nil, mapDBError("register personal device", ctx, err)
	}
	return rec, nil
}

// RegisterWorkspace upserts one workspace device row on
// (workspace_id, device_id). The first enroller and stored visibility survive
// re-enrollment unless visibility explicitly requests public. A collision with
// another member's private row returns ErrPrivateDeviceConflict and a managed
// cloud row returns ErrManagedDeviceConflict.
func (s *DeviceStore) RegisterWorkspace(
	ctx context.Context,
	input RegisterDeviceInput,
) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("register workspace device", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	if strings.TrimSpace(s.userID) == "" {
		return nil, invalidInputError("register workspace device", "user id is required")
	}
	if strings.TrimSpace(input.DeviceID) == "" {
		return nil, invalidInputError("register workspace device", "device id is required")
	}
	metadataArg, err := deviceMetadataArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("register workspace device", err.Error())
	}
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin register workspace device", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Fail closed on another member's private enrollment before the upsert:
	// deviceId is client-supplied, so a cross-user hit must never be treated as
	// the same physical machine.
	var conflict int
	err = tx.QueryRowContext(ctx, `
		SELECT 1 FROM devices
		WHERE workspace_id = $1 AND device_id = $2 AND user_id <> $3 AND visibility = 'private'
		LIMIT 1`,
		s.workspaceID, input.DeviceID, s.userID,
	).Scan(&conflict)
	if err == nil {
		return nil, ErrPrivateDeviceConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("check private workspace device conflict", ctx, err)
	}

	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO devices (
			user_id, device_id, identity_source, hostname, platform, architecture,
			metadata, workspace_id, visibility, shared_from_device_id,
			first_seen_at, last_seen_at, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7::jsonb, $8, COALESCE($9, 'private'), $10,
			$11, $11, $11, $11, $11
		)
		ON CONFLICT (workspace_id, device_id) WHERE workspace_id IS NOT NULL
		DO UPDATE SET
			identity_source = EXCLUDED.identity_source,
			hostname = COALESCE(EXCLUDED.hostname, devices.hostname),
			platform = COALESCE(EXCLUDED.platform, devices.platform),
			architecture = COALESCE(EXCLUDED.architecture, devices.architecture),
			metadata = CASE
				WHEN $7::jsonb IS NULL THEN devices.metadata
				ELSE COALESCE(devices.metadata, '{}'::jsonb) || EXCLUDED.metadata
			END,
			last_seen_at = EXCLUDED.last_seen_at,
			visibility = CASE
				WHEN EXCLUDED.visibility = 'public' THEN 'public'
				ELSE devices.visibility
			END
		WHERE devices.identity_source <> $12
			AND (devices.user_id = EXCLUDED.user_id OR devices.visibility <> 'private')
		RETURNING %s`, deviceColumns),
		s.userID,
		input.DeviceID,
		input.IdentitySource,
		nullableStringArg(input.Hostname),
		nullableStringArg(input.Platform),
		nullableStringArg(input.Architecture),
		metadataArg,
		s.workspaceID,
		nullableStringArg(input.Visibility),
		nullableStringArg(input.SharedFromDeviceID),
		now,
		core.ManagedCloudDeviceIdentitySource,
	)
	rec, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		classified, classifyErr := s.classifySkippedWorkspaceUpsert(ctx, tx, input.DeviceID)
		if classifyErr != nil {
			return nil, classifyErr
		}
		return nil, classified
	}
	if err != nil {
		return nil, mapDBError("register workspace device", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit register workspace device", ctx, err)
	}
	return rec, nil
}

func (s *DeviceStore) classifySkippedWorkspaceUpsert(
	ctx context.Context,
	q dbTX,
	deviceID string,
) (error, error) {
	var (
		enroller       string
		identitySource string
		visibility     string
	)
	err := q.QueryRowContext(ctx, `
		SELECT user_id, identity_source, visibility
		FROM devices
		WHERE workspace_id = $1 AND device_id = $2`,
		s.workspaceID, deviceID,
	).Scan(&enroller, &identitySource, &visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, mapDBError("classify workspace device conflict", ctx, err)
	}
	if core.IsManagedCloudIdentitySource(identitySource) {
		return nil, ErrManagedDeviceConflict
	}
	if enroller != s.userID && visibility == core.DeviceVisibilityPrivate {
		return nil, ErrPrivateDeviceConflict
	}
	return nil, ErrConflict
}

// ListPersonal returns the caller's personal devices ordered by last_seen_at
// DESC, id ASC.
func (s *DeviceStore) ListPersonal(ctx context.Context) ([]*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list personal devices", ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM devices
		WHERE user_id = $1 AND workspace_id IS NULL
		ORDER BY last_seen_at DESC, id ASC`, deviceColumns),
		s.userID,
	)
	if err != nil {
		return nil, mapDBError("list personal devices", ctx, err)
	}
	return scanDeviceRows(rows, "list personal devices", ctx)
}

// ListWorkspace returns workspace devices visible to the caller: every public
// device plus the caller's own private enrollments.
func (s *DeviceStore) ListWorkspace(ctx context.Context) ([]*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list workspace devices", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM devices
		WHERE workspace_id = $1
			AND (visibility IS NULL OR visibility = 'public'
				OR (visibility IN ('private', 'owner') AND user_id = $2))
		ORDER BY last_seen_at DESC, id ASC`, deviceColumns),
		s.workspaceID,
		s.userID,
	)
	if err != nil {
		return nil, mapDBError("list workspace devices", ctx, err)
	}
	return scanDeviceRows(rows, "list workspace devices", ctx)
}

func scanDeviceRows(rows *sql.Rows, op string, ctx context.Context) ([]*DeviceRecord, error) {
	defer rows.Close()
	items := make([]*DeviceRecord, 0)
	for rows.Next() {
		rec, err := scanDevice(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// GetPersonal returns one personal device by device_id or ErrNotFound.
func (s *DeviceStore) GetPersonal(ctx context.Context, deviceID string) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get personal device", ctx); err != nil {
		return nil, err
	}
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM devices
		WHERE user_id = $1 AND workspace_id IS NULL AND device_id = $2
		LIMIT 1`, deviceColumns),
		s.userID, deviceID,
	)
	rec, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get personal device", ctx, err)
	}
	return rec, nil
}

// GetWorkspace returns one visible workspace device by device_id or
// ErrNotFound. Another member's private row resolves as missing.
func (s *DeviceStore) GetWorkspace(ctx context.Context, deviceID string) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace device", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM devices
		WHERE workspace_id = $1 AND device_id = $2
			AND (visibility IS NULL OR visibility = 'public'
				OR (visibility IN ('private', 'owner') AND user_id = $3))
		LIMIT 1`, deviceColumns),
		s.workspaceID, deviceID, s.userID,
	)
	rec, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get workspace device", ctx, err)
	}
	return rec, nil
}

func (s *DeviceStore) buildDeviceUpdateSets(
	b *queryBuilder,
	update DeviceUpdate,
	now time.Time,
) ([]string, error) {
	sets := make([]string, 0, 4)
	if update.FriendlyName.Set {
		sets = append(sets, "friendly_name = "+b.add(nullableStringArg(update.FriendlyName.Value)))
	}
	if update.DefaultCWD.Set {
		sets = append(sets, "default_cwd = "+b.add(nullableStringArg(update.DefaultCWD.Value)))
	}
	if update.WorkingDirs.Set {
		raw, err := encodeJSONValueArg(update.WorkingDirs.Value)
		if err != nil {
			return nil, invalidInputError("update device", err.Error())
		}
		sets = append(sets, "working_dirs = "+b.add(raw)+"::jsonb")
	}
	if len(sets) == 0 {
		return nil, invalidInputError("update device", "no updatable fields provided")
	}
	sets = append(sets, "updated_at = "+b.add(now))
	return sets, nil
}

// UpdatePersonal patches user-owned fields on one personal device.
func (s *DeviceStore) UpdatePersonal(
	ctx context.Context,
	deviceID string,
	update DeviceUpdate,
) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update personal device", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets, err := s.buildDeviceUpdateSets(b, update, s.now())
	if err != nil {
		return nil, err
	}
	whereUser := b.add(s.userID)
	whereDevice := b.add(deviceID)
	query := fmt.Sprintf(`
		UPDATE devices SET %s
		WHERE user_id = %s AND workspace_id IS NULL AND device_id = %s
		RETURNING %s`,
		strings.Join(sets, ", "), whereUser, whereDevice, deviceColumns)
	rec, err := scanDevice(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update personal device", ctx, err)
	}
	return rec, nil
}

// UpdateWorkspace patches user-owned fields on one workspace device. The app
// layer authorizes the caller before calling because workspace rows are not
// user-scoped for writes.
func (s *DeviceStore) UpdateWorkspace(
	ctx context.Context,
	deviceID string,
	update DeviceUpdate,
) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update workspace device", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	b := &queryBuilder{}
	sets, err := s.buildDeviceUpdateSets(b, update, s.now())
	if err != nil {
		return nil, err
	}
	whereWorkspace := b.add(s.workspaceID)
	whereDevice := b.add(deviceID)
	query := fmt.Sprintf(`
		UPDATE devices SET %s
		WHERE workspace_id = %s AND device_id = %s
		RETURNING %s`,
		strings.Join(sets, ", "), whereWorkspace, whereDevice, deviceColumns)
	rec, err := scanDevice(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update workspace device", ctx, err)
	}
	return rec, nil
}

// SetWorkspaceVisibility publishes or privatizes one workspace device.
func (s *DeviceStore) SetWorkspaceVisibility(
	ctx context.Context,
	deviceID string,
	visibility string,
) (*DeviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("set workspace device visibility", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	rec, err := scanDevice(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE devices SET visibility = $3, updated_at = $4
		WHERE workspace_id = $1 AND device_id = $2
		RETURNING %s`, deviceColumns),
		s.workspaceID, deviceID, visibility, s.now(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("set workspace device visibility", ctx, err)
	}
	return rec, nil
}

// DeletePersonal hard-deletes one personal device row.
func (s *DeviceStore) DeletePersonal(ctx context.Context, deviceID string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete personal device", ctx); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM devices
		WHERE user_id = $1 AND workspace_id IS NULL AND device_id = $2`,
		s.userID, deviceID,
	)
	if err != nil {
		return mapDBError("delete personal device", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete personal device", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteWorkspace hard-deletes one workspace device row.
func (s *DeviceStore) DeleteWorkspace(ctx context.Context, deviceID string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete workspace device", ctx); err != nil {
		return err
	}
	if s.workspaceID == "" {
		return ErrScopeMismatch
	}
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM devices WHERE workspace_id = $1 AND device_id = $2`,
		s.workspaceID, deviceID,
	)
	if err != nil {
		return mapDBError("delete workspace device", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete workspace device", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
