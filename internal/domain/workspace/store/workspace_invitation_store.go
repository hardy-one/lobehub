package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// InvitationStatusPending is the default status for a new invitation.
	InvitationStatusPending = "pending"
	// InvitationStatusAccepted marks a consumed single-use invitation.
	InvitationStatusAccepted = "accepted"
	// InvitationStatusExpired marks an invitation that is no longer valid.
	InvitationStatusExpired = "expired"
	// InvitationStatusRevoked marks an invitation cancelled by an admin.
	InvitationStatusRevoked = "revoked"

	// InvitationExpiryDays mirrors INVITATION_EXPIRY_DAYS in
	// packages/const/src/workspace.ts.
	InvitationExpiryDays = 7
	// InvitationTokenLength mirrors nanoid(32) / secureNanoid(32) in
	// packages/database/src/models/workspaceMember.ts.
	InvitationTokenLength = 32
)

const workspaceInvitationColumns = `id, workspace_id, inviter_id, email, role,
	token, status, reusable, expires_at, created_at, updated_at`

// IsInvitationStatus reports whether status is one of the persisted
// workspace_invitations.status values.
func IsInvitationStatus(status string) bool {
	switch status {
	case InvitationStatusPending,
		InvitationStatusAccepted,
		InvitationStatusExpired,
		InvitationStatusRevoked:
		return true
	default:
		return false
	}
}

// IsInvitationTransitionStatus reports whether status may be written by
// UpdateInvitationStatus, mirroring the baseline
// `'accepted' | 'expired' | 'revoked'` union.
func IsInvitationTransitionStatus(status string) bool {
	switch status {
	case InvitationStatusAccepted, InvitationStatusExpired, InvitationStatusRevoked:
		return true
	default:
		return false
	}
}

// WorkspaceInvitationStoreOptions configures a per-request
// WorkspaceInvitationStore.
type WorkspaceInvitationStoreOptions struct {
	// UserID is the authenticated actor and the inviter_id written by
	// CreateInvitation and CreateLinkInvitation. Administering invitations
	// requires an active Admin or Owner membership.
	UserID string
	// WorkspaceID optionally pins every operation to one workspace. nil or a
	// blank value allows an explicit workspace ID per call.
	WorkspaceID *string
	// Clock supplies expiry, creation, and revocation timestamps. Nil means
	// time.Now.
	Clock func() time.Time
}

// WorkspaceInvitationRecord mirrors one row of
// public.workspace_invitations.
type WorkspaceInvitationRecord struct {
	ID          string
	WorkspaceID string
	InviterID   string
	Email       *string
	Role        string
	Token       string
	Status      string
	Reusable    bool
	ExpiresAt   *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateInvitationInput is the payload for a single-use invitation. ID and
// Token are optional native extensions for deterministic callers; empty
// values generate the schema defaults (16-character id, 32-character token).
// Role defaults to "member". ExpiresAt defaults to the clock plus
// InvitationExpiryDays.
type CreateInvitationInput struct {
	ID          string
	WorkspaceID string
	Email       *string
	Role        string
	Token       string
	ExpiresAt   *time.Time
}

// CreateLinkInvitationInput is the payload for a reusable share link. ID and
// Token use the same generation defaults as CreateInvitationInput. Role
// defaults to "member". A nil ExpiresAt means the link never expires.
type CreateLinkInvitationInput struct {
	ID          string
	WorkspaceID string
	Role        string
	Token       string
	ExpiresAt   *time.Time
}

// WorkspaceInvitationStore is the PostgreSQL store for
// public.workspace_invitations. It is immutable after construction and safe
// for concurrent use.
type WorkspaceInvitationStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewWorkspaceInvitationStore creates a per-request invitation store. A nil
// db is accepted; every operation then returns ErrNilDB.
func NewWorkspaceInvitationStore(
	db *sql.DB,
	opts WorkspaceInvitationStoreOptions,
) *WorkspaceInvitationStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &WorkspaceInvitationStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *WorkspaceInvitationStore) scopedWorkspaceID(workspaceID string) (string, error) {
	return resolveScopedWorkspace(s.workspaceID, workspaceID)
}

func scanWorkspaceInvitation(row rowScanner) (*WorkspaceInvitationRecord, error) {
	var (
		rec       WorkspaceInvitationRecord
		email     sql.NullString
		expiresAt sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.WorkspaceID,
		&rec.InviterID,
		&email,
		&rec.Role,
		&rec.Token,
		&rec.Status,
		&rec.Reusable,
		&expiresAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Email = nullableString(email)
	rec.ExpiresAt = nullableTime(expiresAt)
	return &rec, nil
}

func nullableTimeArg(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

func normalizeInvitationRole(role string) (string, error) {
	if role == "" {
		return core.RoleMember, nil
	}
	if !core.IsAssignableMemberRole(role) {
		return "", ErrInvalidRole
	}
	return role, nil
}

func generateInvitationToken(token string) (string, error) {
	if token != "" {
		return token, nil
	}
	return kernel.NewNanoID(InvitationTokenLength)
}

func generateInvitationID(id string) (string, error) {
	if id != "" {
		return id, nil
	}
	return kernel.NewNanoID(16)
}

// CreateInvitation inserts a single-use pending invitation. It requires an
// active Admin or Owner actor. The invitation expires after
// InvitationExpiryDays unless ExpiresAt is supplied.
func (s *WorkspaceInvitationStore) CreateInvitation(
	ctx context.Context,
	input CreateInvitationInput,
) (*WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create workspace invitation", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(input.WorkspaceID)
	if err != nil {
		return nil, err
	}
	role, err := normalizeInvitationRole(input.Role)
	if err != nil {
		return nil, err
	}
	id, err := generateInvitationID(input.ID)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: generate invitation id: %w", err)
	}
	token, err := generateInvitationToken(input.Token)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: generate invitation token: %w", err)
	}
	now := s.now()
	expiresAt := input.ExpiresAt
	if expiresAt == nil {
		defaultExpiry := now.Add(time.Duration(InvitationExpiryDays) * 24 * time.Hour)
		expiresAt = &defaultExpiry
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create workspace invitation transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize create workspace invitation", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	invitation, err := scanWorkspaceInvitation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspace_invitations (
			id, workspace_id, inviter_id, email, role, token, status,
			reusable, expires_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, false, $8, $9, $9)
		RETURNING %s`, workspaceInvitationColumns),
		id,
		targetWorkspaceID,
		s.userID,
		nullableStringArg(input.Email),
		role,
		token,
		InvitationStatusPending,
		nullableTimeArg(expiresAt),
		now,
	))
	if err != nil {
		return nil, mapDBError("create workspace invitation", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create workspace invitation", ctx, err)
	}
	return invitation, nil
}

// CreateLinkInvitation inserts a reusable pending share link. It requires an
// active Admin or Owner actor. A nil ExpiresAt means the link never expires
// (allowed by workspace_invitations_expiry_required only when reusable).
func (s *WorkspaceInvitationStore) CreateLinkInvitation(
	ctx context.Context,
	input CreateLinkInvitationInput,
) (*WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create workspace link invitation", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(input.WorkspaceID)
	if err != nil {
		return nil, err
	}
	role, err := normalizeInvitationRole(input.Role)
	if err != nil {
		return nil, err
	}
	id, err := generateInvitationID(input.ID)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: generate link invitation id: %w", err)
	}
	token, err := generateInvitationToken(input.Token)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: generate link invitation token: %w", err)
	}
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create link invitation transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize create workspace link invitation", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	invitation, err := scanWorkspaceInvitation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspace_invitations (
			id, workspace_id, inviter_id, email, role, token, status,
			reusable, expires_at, created_at, updated_at
		) VALUES ($1, $2, $3, NULL, $4, $5, $6, true, $7, $8, $8)
		RETURNING %s`, workspaceInvitationColumns),
		id,
		targetWorkspaceID,
		s.userID,
		role,
		token,
		InvitationStatusPending,
		nullableTimeArg(input.ExpiresAt),
		now,
	))
	if err != nil {
		return nil, mapDBError("create workspace link invitation", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create workspace link invitation", ctx, err)
	}
	return invitation, nil
}

// FindByToken resolves an invitation by its secret token. It intentionally
// does not require workspace membership because the invitee is not a member
// yet. When the store is pinned to WorkspaceID, a token from another
// workspace yields (nil, nil).
func (s *WorkspaceInvitationStore) FindByToken(
	ctx context.Context,
	token string,
) (*WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find workspace invitation by token", ctx); err != nil {
		return nil, err
	}
	if token == "" {
		return nil, nil
	}

	invitation, err := scanWorkspaceInvitation(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_invitations
		WHERE token = $1
		LIMIT 1`, workspaceInvitationColumns),
		token,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("find workspace invitation by token", ctx, err)
	}
	if s.workspaceID != "" && invitation.WorkspaceID != s.workspaceID {
		return nil, nil
	}
	return invitation, nil
}

// ListPendingInvitations returns pending single-use invitations of the
// workspace ordered by created_at with id as a deterministic tie-breaker.
// Reusable share links are excluded. It requires an active Admin or Owner
// actor.
func (s *WorkspaceInvitationStore) ListPendingInvitations(
	ctx context.Context,
	workspaceID string,
) ([]WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list pending workspace invitations", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize list pending workspace invitations", ctx,
		requireActiveManager(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_invitations
		WHERE workspace_id = $1 AND status = $2 AND reusable = false
		ORDER BY created_at ASC, id ASC`, workspaceInvitationColumns),
		targetWorkspaceID,
		InvitationStatusPending,
	)
	if err != nil {
		return nil, mapDBError("list pending workspace invitations", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	return scanWorkspaceInvitations(ctx, rows, "list pending workspace invitations")
}

// ListLinkInvitations returns the live reusable share links of the
// workspace: reusable, pending, and either never-expiring or not past
// expires_at at the store clock. Newest created_at first. It requires an
// active Admin or Owner actor.
func (s *WorkspaceInvitationStore) ListLinkInvitations(
	ctx context.Context,
	workspaceID string,
) ([]WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list workspace link invitations", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize list workspace link invitations", ctx,
		requireActiveManager(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_invitations
		WHERE workspace_id = $1
			AND reusable = true
			AND status = $2
			AND (expires_at IS NULL OR expires_at > $3)
		ORDER BY created_at DESC, id ASC`, workspaceInvitationColumns),
		targetWorkspaceID,
		InvitationStatusPending,
		s.now(),
	)
	if err != nil {
		return nil, mapDBError("list workspace link invitations", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	return scanWorkspaceInvitations(ctx, rows, "list workspace link invitations")
}

// CountLinkInvitations counts the live reusable share links of the
// workspace using the same predicate as ListLinkInvitations.
func (s *WorkspaceInvitationStore) CountLinkInvitations(
	ctx context.Context,
	workspaceID string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count workspace link invitations", ctx); err != nil {
		return 0, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return 0, err
	}
	if err := authorizeError("authorize count workspace link invitations", ctx,
		requireActiveManager(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return 0, err
	}

	var count int64
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM workspace_invitations
		WHERE workspace_id = $1
			AND reusable = true
			AND status = $2
			AND (expires_at IS NULL OR expires_at > $3)`,
		targetWorkspaceID,
		InvitationStatusPending,
		s.now(),
	).Scan(&count); err != nil {
		return 0, mapDBError("count workspace link invitations", ctx, err)
	}
	return count, nil
}

// RevokeLinkInvitation revokes one pending reusable share link of the
// workspace and reports whether it was revoked. Unknown ids, another
// workspace's links, single-use invitations, and already-revoked links
// return false.
func (s *WorkspaceInvitationStore) RevokeLinkInvitation(
	ctx context.Context,
	workspaceID string,
	id string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("revoke workspace link invitation", ctx); err != nil {
		return false, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return false, err
	}
	if id == "" {
		return false, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin revoke link invitation transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize revoke workspace link invitation", ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return false, err
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE workspace_invitations
		SET status = $1, updated_at = $2
		WHERE id = $3 AND workspace_id = $4 AND reusable = true AND status = $5`,
		InvitationStatusRevoked,
		s.now(),
		id,
		targetWorkspaceID,
		InvitationStatusPending,
	)
	if err != nil {
		return false, mapDBError("revoke workspace link invitation", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read revoked workspace link invitation count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit revoke workspace link invitation", ctx, err)
	}
	return affected > 0, nil
}

// RevokeInvitation marks an invitation of the workspace revoked and returns
// the updated row, or (nil, nil) when it is missing. Matching the baseline
// model, only status changes (updated_at is left as stored).
func (s *WorkspaceInvitationStore) RevokeInvitation(
	ctx context.Context,
	workspaceID string,
	id string,
) (*WorkspaceInvitationRecord, error) {
	return s.updateInvitationStatus(ctx, "revoke workspace invitation", workspaceID, id, InvitationStatusRevoked)
}

// UpdateInvitationStatus transitions an invitation of the workspace to one
// of accepted, expired, or revoked and returns the updated row, or
// (nil, nil) when it is missing. Matching the baseline model, only status
// changes (updated_at is left as stored).
func (s *WorkspaceInvitationStore) UpdateInvitationStatus(
	ctx context.Context,
	workspaceID string,
	id string,
	status string,
) (*WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if !IsInvitationTransitionStatus(status) {
		return nil, ErrInvalidInvitationStatus
	}
	return s.updateInvitationStatus(ctx, "update workspace invitation status", workspaceID, id, status)
}

func (s *WorkspaceInvitationStore) updateInvitationStatus(
	ctx context.Context,
	op string,
	workspaceID string,
	id string,
	status string,
) (*WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize "+op, ctx,
		requireActiveManager(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	invitation, err := scanWorkspaceInvitation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE workspace_invitations
		SET status = $1
		WHERE id = $2 AND workspace_id = $3
		RETURNING %s`, workspaceInvitationColumns),
		status,
		id,
		targetWorkspaceID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return invitation, nil
}

// AcceptInvitation validates an invitation token and atomically joins the
// caller (the store's UserID) to the invitation's workspace:
//
//   - the invitation is locked FOR UPDATE;
//   - status must be pending (otherwise ErrInvitationNotPending);
//   - expires_at, when present, must be strictly after the store clock
//     (otherwise ErrInvitationExpired, leaving status unchanged);
//   - an invitation addressed to an email only admits a user whose
//     users.email matches case-insensitively (otherwise
//     ErrInvitationEmailMismatch, leaving the invitation untouched);
//   - an absent membership is inserted with the invitation role, a
//     soft-deleted membership is revived with that role, and an already-active
//     membership is reused without changing its role (so repeating a reusable
//     link accept is idempotent and a primary owner cannot be demoted);
//   - a single-use invitation becomes accepted while a reusable share link
//     stays pending.
//
// Unknown tokens and tokens outside a pinned workspace return (nil, nil). Any
// failure rolls back both the membership write and the status transition.
// Audit logs, notifications, and email delivery remain outside this store; the
// caller's email is read from public.users inside the same transaction.
func (s *WorkspaceInvitationStore) AcceptInvitation(
	ctx context.Context,
	token string,
) (*WorkspaceInvitationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("accept workspace invitation", ctx); err != nil {
		return nil, err
	}
	if token == "" {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin accept workspace invitation transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	invitation, err := scanWorkspaceInvitation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_invitations
		WHERE token = $1
		FOR UPDATE`, workspaceInvitationColumns),
		token,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("lock workspace invitation for accept", ctx, err)
	}
	if s.workspaceID != "" && invitation.WorkspaceID != s.workspaceID {
		return nil, nil
	}
	if invitation.Status != InvitationStatusPending {
		return nil, fmt.Errorf("%w: invitation status is %q", ErrInvitationNotPending, invitation.Status)
	}
	now := s.now()
	if invitation.ExpiresAt != nil && !now.Before(*invitation.ExpiresAt) {
		return nil, ErrInvitationExpired
	}

	if strings.TrimSpace(s.userID) == "" {
		return nil, fmt.Errorf("%w: user id is required to accept an invitation", ErrInvalidInput)
	}
	if err := authorizeInvitationEmail(ctx, tx, s.userID, invitation.Email); err != nil {
		return nil, err
	}
	role, err := normalizeInvitationRole(invitation.Role)
	if err != nil {
		return nil, err
	}
	if err := joinWorkspaceForInvitation(ctx, tx, invitation.WorkspaceID, s.userID, role, now); err != nil {
		return nil, err
	}

	if invitation.Reusable {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit accept workspace link invitation", ctx, err)
		}
		return invitation, nil
	}

	accepted, err := scanWorkspaceInvitation(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE workspace_invitations
		SET status = $1
		WHERE id = $2
		RETURNING %s`, workspaceInvitationColumns),
		InvitationStatusAccepted,
		invitation.ID,
	))
	if err != nil {
		return nil, mapDBError("mark workspace invitation accepted", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit accept workspace invitation", ctx, err)
	}
	return accepted, nil
}

// authorizeInvitationEmail enforces an email-addressed invitation inside the
// accept transaction. Invitations without an email (including reusable share
// links) admit any authenticated user holding the token.
func authorizeInvitationEmail(
	ctx context.Context,
	tx *sql.Tx,
	userID string,
	invitationEmail *string,
) error {
	if invitationEmail == nil {
		return nil
	}
	target := strings.TrimSpace(*invitationEmail)
	if target == "" {
		return nil
	}
	var userEmail sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT email FROM users WHERE id = $1
		FOR SHARE`, userID).Scan(&userEmail)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvitationEmailMismatch
		}
		return mapDBError("read invited user email", ctx, err)
	}
	if !userEmail.Valid || !strings.EqualFold(strings.TrimSpace(userEmail.String), target) {
		return ErrInvitationEmailMismatch
	}
	return nil
}

// joinWorkspaceForInvitation inserts, revives, or reuses one membership row in
// the same transaction as the invitation transition. An active membership is
// left untouched; a tombstone is revived with role; an absent pair is inserted.
func joinWorkspaceForInvitation(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	userID string,
	role string,
	now time.Time,
) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_members (
			workspace_id, user_id, role, joined_at, updated_at, config
		) VALUES ($1, $2, $3, $4, $4, '{}'::jsonb)
		ON CONFLICT (workspace_id, user_id) DO UPDATE
		SET deleted_at = NULL,
			joined_at = EXCLUDED.joined_at,
			updated_at = EXCLUDED.updated_at,
			role = EXCLUDED.role
		WHERE workspace_members.deleted_at IS NOT NULL`,
		workspaceID,
		userID,
		role,
		now,
	)
	if err != nil {
		return mapDBError("join workspace membership for invitation", ctx, err)
	}
	return nil
}

func scanWorkspaceInvitations(
	ctx context.Context,
	rows *sql.Rows,
	op string,
) ([]WorkspaceInvitationRecord, error) {
	invitations := make([]WorkspaceInvitationRecord, 0)
	for rows.Next() {
		invitation, scanErr := scanWorkspaceInvitation(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		invitations = append(invitations, *invitation)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return invitations, nil
}
