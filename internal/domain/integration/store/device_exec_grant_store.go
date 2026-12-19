package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const deviceExecGrantColumns = `id::text, workspace_id, device_id, grantee_id,
	granted_by, note, expires_at, revoked_at, revoked_by, last_used_at,
	accessed_at, created_at, updated_at`

// DeviceExecGrantStore is the PostgreSQL store for public.device_exec_grants.
// Every operation is scoped to one workspace; construct one per workspace (or
// request).
type DeviceExecGrantStore struct {
	db          *sql.DB
	workspaceID string
	now         func() time.Time
}

// NewDeviceExecGrantStore creates a workspace-scoped grant store.
func NewDeviceExecGrantStore(db *sql.DB, opts DeviceExecGrantStoreOptions) *DeviceExecGrantStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &DeviceExecGrantStore{
		db:          db,
		workspaceID: strings.TrimSpace(opts.WorkspaceID),
		now:         now,
	}
}

func scanDeviceExecGrant(row rowScanner) (*DeviceExecGrantRecord, error) {
	var (
		rec       DeviceExecGrantRecord
		note      sql.NullString
		expiresAt sql.NullTime
		revokedAt sql.NullTime
		revokedBy sql.NullString
		lastUsed  sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.WorkspaceID,
		&rec.DeviceID,
		&rec.GranteeID,
		&rec.GrantedBy,
		&note,
		&expiresAt,
		&revokedAt,
		&revokedBy,
		&lastUsed,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Note = nullableString(note)
	rec.ExpiresAt = nullableTime(expiresAt)
	rec.RevokedAt = nullableTime(revokedAt)
	rec.RevokedBy = nullableString(revokedBy)
	rec.LastUsedAt = nullableTime(lastUsed)
	return &rec, nil
}

// Grant creates a new active grant, first revoking any previous active grant
// for the same (workspace, device, grantee) so the history stays auditable and
// the newest expiry wins.
func (s *DeviceExecGrantStore) Grant(
	ctx context.Context,
	input GrantDeviceExecInput,
) (*DeviceExecGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("grant device exec", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	if strings.TrimSpace(input.DeviceID) == "" || strings.TrimSpace(input.GranteeID) == "" ||
		strings.TrimSpace(input.GrantedBy) == "" {
		return nil, invalidInputError("grant device exec", "device, grantee and granter are required")
	}
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin grant device exec", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE device_exec_grants
		SET revoked_at = $3, revoked_by = $4, updated_at = $3
		WHERE workspace_id = $1 AND device_id = $2 AND grantee_id = $5
			AND revoked_at IS NULL`,
		s.workspaceID, input.DeviceID, now, input.GrantedBy, input.GranteeID,
	); err != nil {
		return nil, mapDBError("revoke previous device exec grant", ctx, err)
	}

	rec, err := scanDeviceExecGrant(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO device_exec_grants (
			workspace_id, device_id, grantee_id, granted_by, note, expires_at,
			accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, deviceExecGrantColumns),
		s.workspaceID,
		input.DeviceID,
		input.GranteeID,
		input.GrantedBy,
		nullableStringArg(input.Note),
		nullableTimeArg(input.ExpiresAt),
		now,
	))
	if err != nil {
		return nil, mapDBError("grant device exec", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit grant device exec", ctx, err)
	}
	return rec, nil
}

// Revoke stamps revoked_at and revoked_by on the member's active grant and
// reports whether one was revoked.
func (s *DeviceExecGrantStore) Revoke(
	ctx context.Context,
	deviceID, granteeID, revokedBy string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("revoke device exec grant", ctx); err != nil {
		return false, err
	}
	if s.workspaceID == "" {
		return false, ErrScopeMismatch
	}
	now := s.now()
	result, err := s.db.ExecContext(ctx, `
		UPDATE device_exec_grants
		SET revoked_at = $3, revoked_by = $4, updated_at = $3
		WHERE workspace_id = $1 AND device_id = $2 AND grantee_id = $5
			AND revoked_at IS NULL`,
		s.workspaceID, deviceID, now, revokedBy, granteeID,
	)
	if err != nil {
		return false, mapDBError("revoke device exec grant", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("revoke device exec grant", ctx, err)
	}
	return affected > 0, nil
}

// FindActive returns the member's active, unexpired grant on a device, or
// ErrNotFound.
func (s *DeviceExecGrantStore) FindActive(
	ctx context.Context,
	deviceID, granteeID string,
) (*DeviceExecGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find active device exec grant", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	now := s.now()
	rec, err := scanDeviceExecGrant(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM device_exec_grants
		WHERE workspace_id = $1 AND device_id = $2 AND grantee_id = $3
			AND revoked_at IS NULL
			AND (expires_at IS NULL OR expires_at > $4)
		ORDER BY created_at DESC, id ASC
		LIMIT 1`, deviceExecGrantColumns),
		s.workspaceID, deviceID, granteeID, now,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find active device exec grant", ctx, err)
	}
	return rec, nil
}

// ListActive returns active, unexpired grants on one device, newest first.
func (s *DeviceExecGrantStore) ListActive(
	ctx context.Context,
	deviceID string,
) ([]*DeviceExecGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list active device exec grants", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM device_exec_grants
		WHERE workspace_id = $1 AND device_id = $2
			AND revoked_at IS NULL
			AND (expires_at IS NULL OR expires_at > $3)
		ORDER BY created_at DESC, id ASC`, deviceExecGrantColumns),
		s.workspaceID, deviceID, s.now(),
	)
	if err != nil {
		return nil, mapDBError("list active device exec grants", ctx, err)
	}
	defer rows.Close()
	items := make([]*DeviceExecGrantRecord, 0)
	for rows.Next() {
		rec, err := scanDeviceExecGrant(rows)
		if err != nil {
			return nil, mapDBError("list active device exec grants", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list active device exec grants", ctx, err)
	}
	return items, nil
}

// Touch records that a grant was used, scoped to its workspace.
func (s *DeviceExecGrantStore) Touch(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("touch device exec grant", ctx); err != nil {
		return err
	}
	if s.workspaceID == "" {
		return ErrScopeMismatch
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE device_exec_grants SET last_used_at = $3
		WHERE id = $1::uuid AND workspace_id = $2`,
		normalized, s.workspaceID, s.now(),
	)
	if err != nil {
		return mapDBError("touch device exec grant", ctx, err)
	}
	return nil
}

// ListActiveWithContext returns active grants across the workspace enriched
// with device and user context; grants whose device has left the workspace are
// dropped. The app layer filters to devices the caller may manage.
func (s *DeviceExecGrantStore) ListActiveWithContext(
	ctx context.Context,
) ([]*ManagedDeviceExecGrantRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list managed device exec grants", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" {
		return nil, ErrScopeMismatch
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			g.id::text, g.workspace_id, g.device_id, g.grantee_id, g.granted_by,
			g.note, g.expires_at, g.revoked_at, g.revoked_by, g.last_used_at,
			g.accessed_at, g.created_at, g.updated_at,
			d.user_id, d.friendly_name, d.hostname, d.visibility,
			grantee.username, grantee.full_name, grantee.avatar,
			granter.username, granter.full_name, granter.avatar
		FROM device_exec_grants AS g
		INNER JOIN devices AS d
			ON d.workspace_id = g.workspace_id AND d.device_id = g.device_id
		INNER JOIN users AS grantee ON grantee.id = g.grantee_id
		INNER JOIN users AS granter ON granter.id = g.granted_by
		WHERE g.workspace_id = $1
			AND g.revoked_at IS NULL
			AND (g.expires_at IS NULL OR g.expires_at > $2)
		ORDER BY g.created_at DESC, g.id ASC`,
		s.workspaceID, s.now(),
	)
	if err != nil {
		return nil, mapDBError("list managed device exec grants", ctx, err)
	}
	defer rows.Close()
	items := make([]*ManagedDeviceExecGrantRecord, 0)
	for rows.Next() {
		var (
			rec             ManagedDeviceExecGrantRecord
			note            sql.NullString
			expiresAt       sql.NullTime
			revokedAt       sql.NullTime
			revokedBy       sql.NullString
			lastUsed        sql.NullTime
			friendlyName    sql.NullString
			hostname        sql.NullString
			granteeUsername sql.NullString
			granteeFullName sql.NullString
			granteeAvatar   sql.NullString
			granterUsername sql.NullString
			granterFullName sql.NullString
			granterAvatar   sql.NullString
		)
		if err := rows.Scan(
			&rec.Grant.ID,
			&rec.Grant.WorkspaceID,
			&rec.Grant.DeviceID,
			&rec.Grant.GranteeID,
			&rec.Grant.GrantedBy,
			&note,
			&expiresAt,
			&revokedAt,
			&revokedBy,
			&lastUsed,
			&rec.Grant.AccessedAt,
			&rec.Grant.CreatedAt,
			&rec.Grant.UpdatedAt,
			&rec.EnrollerUserID,
			&friendlyName,
			&hostname,
			&rec.DeviceVisibility,
			&granteeUsername,
			&granteeFullName,
			&granteeAvatar,
			&granterUsername,
			&granterFullName,
			&granterAvatar,
		); err != nil {
			return nil, mapDBError("list managed device exec grants", ctx, err)
		}
		rec.Grant.Note = nullableString(note)
		rec.Grant.ExpiresAt = nullableTime(expiresAt)
		rec.Grant.RevokedAt = nullableTime(revokedAt)
		rec.Grant.RevokedBy = nullableString(revokedBy)
		rec.Grant.LastUsedAt = nullableTime(lastUsed)
		rec.DeviceFriendlyName = nullableString(friendlyName)
		rec.DeviceHostname = nullableString(hostname)
		rec.GranteeUsername = nullableString(granteeUsername)
		rec.GranteeFullName = nullableString(granteeFullName)
		rec.GranteeAvatar = nullableString(granteeAvatar)
		rec.GranterUsername = nullableString(granterUsername)
		rec.GranterFullName = nullableString(granterFullName)
		rec.GranterAvatar = nullableString(granterAvatar)
		items = append(items, &rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list managed device exec grants", ctx, err)
	}
	return items, nil
}
