package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// WorkspaceMemberStore is the PostgreSQL store for public.workspace_members.
// It is immutable after construction and safe for concurrent use.
//
// Writes require the store's UserID to be an active Admin or Owner of the
// target workspace (profile edits may also target the actor's own membership),
// and reads require active membership. This mirrors the cloud router's
// wsCompatProcedure/wsCompatAdminProcedure gates at the store boundary.
type WorkspaceMemberStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewWorkspaceMemberStore creates a per-request member store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewWorkspaceMemberStore(db *sql.DB, opts WorkspaceMemberStoreOptions) *WorkspaceMemberStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &WorkspaceMemberStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *WorkspaceMemberStore) scopedWorkspaceID(workspaceID string) (string, error) {
	target := strings.TrimSpace(workspaceID)
	if s.workspaceID != "" {
		if target != "" && target != s.workspaceID {
			return "", ErrScopeMismatch
		}
		return s.workspaceID, nil
	}
	if target == "" {
		return "", fmt.Errorf("%w: workspace id is required", ErrInvalidInput)
	}
	return target, nil
}

// AddMember inserts or revives a member. A duplicate (workspace_id, user_id)
// updates role, clears deleted_at, refreshes joined_at, and returns the
// single row, matching WorkspaceMemberModel.addMember.
func (s *WorkspaceMemberStore) AddMember(
	ctx context.Context,
	input AddMemberInput,
) (*WorkspaceMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add workspace member", ctx); err != nil {
		return nil, err
	}
	workspaceID, err := s.scopedWorkspaceID(input.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.UserID) == "" {
		return nil, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}
	role := input.Role
	if role == "" {
		role = core.RoleMember
	}
	if !core.IsAssignableMemberRole(role) {
		return nil, ErrInvalidRole
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add workspace member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveManager(ctx, tx, workspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize add workspace member", ctx, err)
	}

	now := s.now()
	member, err := scanWorkspaceMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspace_members (
			workspace_id, user_id, role, joined_at, updated_at, config
		) VALUES ($1, $2, $3, $4, $4, '{}'::jsonb)
		ON CONFLICT (workspace_id, user_id) DO UPDATE
		SET deleted_at = NULL,
			joined_at = EXCLUDED.joined_at,
			role = EXCLUDED.role
		RETURNING %s`, memberColumns),
		workspaceID,
		input.UserID,
		role,
		now,
	))
	if err != nil {
		return nil, mapDBError("add workspace member", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add workspace member", ctx, err)
	}
	return member, nil
}

// GetMember returns the active membership row for targetUserID, or
// (nil, nil) when it is missing or removed. The actor must be an active
// member of the same workspace.
func (s *WorkspaceMemberStore) GetMember(
	ctx context.Context,
	workspaceID string,
	userID string,
) (*WorkspaceMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace member", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize get workspace member", ctx, err)
	}
	if userID == "" {
		return nil, nil
	}
	member, err := scanWorkspaceMember(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		LIMIT 1`, memberColumns),
		targetWorkspaceID,
		userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get workspace member", ctx, err)
	}
	return member, nil
}

// ListMembers returns active memberships, or all memberships including the
// deleted_at tombstone when options.IncludeDeleted is true. The actor must be
// an active member of the workspace.
func (s *WorkspaceMemberStore) ListMembers(
	ctx context.Context,
	workspaceID string,
	options ListMembersOptions,
) ([]WorkspaceMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list workspace members", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize list workspace members", ctx, err)
	}

	query := fmt.Sprintf(
		`SELECT %s FROM workspace_members WHERE workspace_id = $1`,
		memberColumns,
	)
	if !options.IncludeDeleted {
		query += ` AND deleted_at IS NULL`
	}
	query += ` ORDER BY user_id ASC`
	rows, err := s.db.QueryContext(ctx, query, targetWorkspaceID)
	if err != nil {
		return nil, mapDBError("list workspace members", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	members := make([]WorkspaceMemberRecord, 0)
	for rows.Next() {
		member, scanErr := scanWorkspaceMember(rows)
		if scanErr != nil {
			return nil, mapDBError("scan workspace member", ctx, scanErr)
		}
		members = append(members, *member)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace members", ctx, err)
	}
	return members, nil
}

// GetRolesInWorkspaces returns active raw membership roles for userID across
// workspaceIDs in one query. The baseline method does not normalize the
// legacy owner label.
func (s *WorkspaceMemberStore) GetRolesInWorkspaces(
	ctx context.Context,
	workspaceIDs []string,
	userID string,
) (map[string]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace roles", ctx); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(workspaceIDs))
	seen := make(map[string]struct{}, len(workspaceIDs))
	for _, raw := range workspaceIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if s.workspaceID != "" && id != s.workspaceID {
			return nil, ErrScopeMismatch
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if s.workspaceID != "" && len(workspaceIDs) > 0 && len(ids) == 0 {
		return nil, fmt.Errorf("%w: workspace id is required", ErrInvalidInput)
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args = append(args, id)
	}
	args = append(args, userID)
	query := fmt.Sprintf(`
		SELECT workspace_id, role FROM workspace_members
		WHERE workspace_id IN (%s) AND user_id = $%d AND deleted_at IS NULL`,
		strings.Join(placeholders, ", "),
		len(args),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("get workspace roles", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	roles := make(map[string]string, len(ids))
	for rows.Next() {
		var workspaceID, role string
		if scanErr := rows.Scan(&workspaceID, &role); scanErr != nil {
			return nil, mapDBError("scan workspace role", ctx, scanErr)
		}
		roles[workspaceID] = role
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace roles", ctx, err)
	}
	return roles, nil
}

// GetNicknames maps active workspace members to their non-blank configured
// nickname, using the same trim-plus-nullif expression as memberNicknameSql.
func (s *WorkspaceMemberStore) GetNicknames(
	ctx context.Context,
	workspaceID string,
	userIDs []string,
) (map[string]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace member nicknames", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize get workspace member nicknames", ctx, err)
	}
	ids := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, id := range userIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}
	args = append([]any{targetWorkspaceID}, args...)
	query := fmt.Sprintf(`
		SELECT user_id, NULLIF(trim(config ->> 'nickname'), '')
		FROM workspace_members
		WHERE workspace_id = $1
			AND user_id IN (%s)
			AND deleted_at IS NULL
			AND NULLIF(trim(config ->> 'nickname'), '') IS NOT NULL`,
		strings.Join(placeholders, ", "),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("get workspace member nicknames", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	nicknames := make(map[string]string)
	for rows.Next() {
		var userID, nickname string
		if scanErr := rows.Scan(&userID, &nickname); scanErr != nil {
			return nil, mapDBError("scan workspace member nickname", ctx, scanErr)
		}
		nicknames[userID] = nickname
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate workspace member nicknames", ctx, err)
	}
	return nicknames, nil
}

// GetActiveMembershipRole mirrors getActiveWorkspaceMembershipRole: it
// returns the normalized role for an active member, or "" when no active
// membership exists. A legacy "owner" label not bound to primary_owner_id is
// returned as "admin".
func (s *WorkspaceMemberStore) GetActiveMembershipRole(
	ctx context.Context,
	workspaceID string,
	userID string,
) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	if err := contextError("get active workspace membership role", ctx); err != nil {
		return "", err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return "", err
	}
	membership, found, err := lookupActiveMembership(ctx, s.db, targetWorkspaceID, userID)
	if err != nil {
		return "", mapDBError("get active workspace membership role", ctx, err)
	}
	if !found {
		return "", nil
	}
	return membership.Role, nil
}

// HasActiveMembership reports whether userID has an active membership row.
func (s *WorkspaceMemberStore) HasActiveMembership(
	ctx context.Context,
	workspaceID string,
	userID string,
) (bool, error) {
	role, err := s.GetActiveMembershipRole(ctx, workspaceID, userID)
	if err != nil {
		return false, err
	}
	return role != "", nil
}

// HasOwnerAccess reports whether userID is the active normalized owner.
func (s *WorkspaceMemberStore) HasOwnerAccess(
	ctx context.Context,
	workspaceID string,
	userID string,
) (bool, error) {
	role, err := s.GetActiveMembershipRole(ctx, workspaceID, userID)
	if err != nil {
		return false, err
	}
	return role == core.RoleOwner, nil
}

// HasAdminAccess reports whether userID is an active Admin or Owner.
func (s *WorkspaceMemberStore) HasAdminAccess(
	ctx context.Context,
	workspaceID string,
	userID string,
) (bool, error) {
	role, err := s.GetActiveMembershipRole(ctx, workspaceID, userID)
	if err != nil {
		return false, err
	}
	return core.IsManagerRole(role), nil
}

// UpdateMemberRole changes an active non-owner membership's role. The role
// must be admin, member, or viewer; the owner role changes only through
// TransferPrimaryOwnership. Missing and removed memberships affect zero rows.
func (s *WorkspaceMemberStore) UpdateMemberRole(
	ctx context.Context,
	workspaceID string,
	userID string,
	role string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("update workspace member role", ctx); err != nil {
		return 0, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return 0, err
	}
	if userID == "" {
		return 0, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}
	if !core.IsAssignableMemberRole(role) {
		return 0, ErrInvalidRole
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin update member role transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveManager(ctx, tx, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return 0, err
		}
		return 0, mapDBError("authorize update member role", ctx, err)
	}

	var deletedAt sql.NullTime
	var isPrimaryOwner bool
	err = tx.QueryRowContext(ctx, `
		SELECT wm.deleted_at, (w.primary_owner_id = wm.user_id)
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2
		FOR UPDATE OF wm`,
		targetWorkspaceID,
		userID,
	).Scan(&deletedAt, &isPrimaryOwner)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, mapDBError("read workspace member for role update", ctx, err)
	}
	if deletedAt.Valid {
		return 0, nil
	}
	if isPrimaryOwner {
		return 0, ErrOwnerCannotBeDemoted
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE workspace_members SET role = $3
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL`,
		targetWorkspaceID,
		userID,
		role,
	)
	if err != nil {
		return 0, mapDBError("update workspace member role", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("read workspace member role update count", ctx, err)
	}
	if affected > 0 && role == core.RoleViewer {
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET assignee_user_id = NULL, updated_at = $3
			WHERE workspace_id = $1 AND assignee_user_id = $2`,
			targetWorkspaceID,
			userID,
			s.now(),
		); err != nil {
			return 0, mapDBError("clear tasks assigned to downgraded viewer", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit update member role", ctx, err)
	}
	return affected, nil
}

// UpdateMemberProfile updates title, responsibilities, and the nickname and
// badgeColor keys in workspace_members.config. Other config keys are
// preserved. A member may edit their own profile; editing another member
// requires Admin or Owner.
func (s *WorkspaceMemberStore) UpdateMemberProfile(
	ctx context.Context,
	workspaceID string,
	userID string,
	patch MemberProfileUpdate,
) (*WorkspaceMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update workspace member profile", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update member profile transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if userID == s.userID {
		if err := requireActiveMember(ctx, tx, targetWorkspaceID, s.userID); err != nil {
			if errors.Is(err, ErrPermissionDenied) {
				return nil, err
			}
			return nil, mapDBError("authorize update own member profile", ctx, err)
		}
	} else if err := requireActiveManager(ctx, tx, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize update member profile", ctx, err)
	}

	member, err := scanWorkspaceMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		FOR UPDATE`, memberColumns),
		targetWorkspaceID,
		userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("lock workspace member for profile update", ctx, err)
	}

	title := member.Title
	if patch.Title.Set {
		title = patch.Title.Value
	}
	responsibilities := member.Responsibilities
	if patch.Responsibilities.Set {
		responsibilities = patch.Responsibilities.Value
	}
	config := make(map[string]any, len(member.Config)+2)
	for key, value := range member.Config {
		config[key] = value
	}
	if patch.Nickname.Set {
		if patch.Nickname.Value == nil {
			delete(config, "nickname")
		} else {
			config["nickname"] = *patch.Nickname.Value
		}
	}
	if patch.BadgeColor.Set {
		if patch.BadgeColor.Value == nil {
			delete(config, "badgeColor")
		} else {
			config["badgeColor"] = *patch.BadgeColor.Value
		}
	}
	configJSON, err := encodeJSONObject(config)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: encode member config: %w", err)
	}

	updated, err := scanWorkspaceMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE workspace_members
		SET title = $1, responsibilities = $2, config = $3::jsonb
		WHERE workspace_id = $4 AND user_id = $5 AND deleted_at IS NULL
		RETURNING %s`, memberColumns),
		nullableStringArg(title),
		nullableStringArg(responsibilities),
		configJSON,
		targetWorkspaceID,
		userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update workspace member profile", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update workspace member profile", ctx, err)
	}
	return updated, nil
}

// RemoveMember soft-deletes an active non-primary-owner membership, clears its
// workspace profile, and cleans the member's workspace-owned cross-domain rows
// in one transaction:
//
//   - devices: private enrollments and devices shared from the member's
//     personal list are deleted; public machines enrolled directly stay;
//   - resource_permissions: the member's collaborator grants are deleted;
//   - project_members: the member's project overrides are deleted;
//   - workspace_team_members: the member's team memberships are deleted;
//   - tasks: assignee_user_id is cleared for tasks in this workspace.
//
// Devices, grants, project membership, tasks, teams, and memberships in other
// workspaces are untouched. Removing the primary owner is rejected, a manager
// cannot remove themselves through this method (use LeaveWorkspace), and a
// missing or already removed member is an idempotent no-op.
func (s *WorkspaceMemberStore) RemoveMember(
	ctx context.Context,
	workspaceID string,
	userID string,
) (RemoveMemberResult, error) {
	if s == nil || s.db == nil {
		return RemoveMemberResult{}, ErrNilDB
	}
	if err := contextError("remove workspace member", ctx); err != nil {
		return RemoveMemberResult{}, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return RemoveMemberResult{}, err
	}
	if userID == "" {
		return RemoveMemberResult{}, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("begin remove member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveManager(ctx, tx, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return RemoveMemberResult{}, err
		}
		return RemoveMemberResult{}, mapDBError("authorize remove workspace member", ctx, err)
	}

	var deletedAt sql.NullTime
	var isPrimaryOwner bool
	err = tx.QueryRowContext(ctx, `
		SELECT wm.deleted_at, (w.primary_owner_id = wm.user_id)
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2
		FOR UPDATE OF wm`,
		targetWorkspaceID,
		userID,
	).Scan(&deletedAt, &isPrimaryOwner)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RemoveMemberResult{}, nil
		}
		return RemoveMemberResult{}, mapDBError("read workspace member for removal", ctx, err)
	}
	if deletedAt.Valid {
		return RemoveMemberResult{}, nil
	}
	if isPrimaryOwner {
		return RemoveMemberResult{}, ErrOwnerCannotBeRemoved
	}
	if userID == s.userID {
		return RemoveMemberResult{}, ErrCannotRemoveSelf
	}

	result, err := cleanupMembership(
		ctx, tx, targetWorkspaceID, userID, s.now(),
	)
	if err != nil {
		return RemoveMemberResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return RemoveMemberResult{}, mapDBError("commit remove workspace member", ctx, err)
	}
	return result, nil
}

// LeaveWorkspace removes the store's own UserID from the workspace with the
// same profile/team/device/grant/project/task cleanup as RemoveMember. The
// primary owner cannot leave (ownership must be transferred first); a missing
// membership is rejected and an already-left membership is an idempotent
// no-op.
func (s *WorkspaceMemberStore) LeaveWorkspace(
	ctx context.Context,
	workspaceID string,
) (RemoveMemberResult, error) {
	if s == nil || s.db == nil {
		return RemoveMemberResult{}, ErrNilDB
	}
	if err := contextError("leave workspace", ctx); err != nil {
		return RemoveMemberResult{}, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return RemoveMemberResult{}, err
	}
	if strings.TrimSpace(s.userID) == "" {
		return RemoveMemberResult{}, fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("begin leave workspace transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var deletedAt sql.NullTime
	var isPrimaryOwner bool
	err = tx.QueryRowContext(ctx, `
		SELECT wm.deleted_at, (w.primary_owner_id = wm.user_id)
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2
		FOR UPDATE OF wm`,
		targetWorkspaceID,
		s.userID,
	).Scan(&deletedAt, &isPrimaryOwner)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RemoveMemberResult{}, fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
		}
		return RemoveMemberResult{}, mapDBError("read workspace membership for leave", ctx, err)
	}
	if deletedAt.Valid {
		return RemoveMemberResult{}, nil
	}
	if isPrimaryOwner {
		return RemoveMemberResult{}, ErrOwnerCannotLeave
	}

	result, err := cleanupMembership(
		ctx, tx, targetWorkspaceID, s.userID, s.now(),
	)
	if err != nil {
		return RemoveMemberResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return RemoveMemberResult{}, mapDBError("commit leave workspace", ctx, err)
	}
	return result, nil
}

// cleanupMembership performs the departure writes after the caller has locked
// and validated the membership row. Every statement participates in the
// caller's transaction so a failure rolls back the whole departure.
func cleanupMembership(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	userID string,
	now time.Time,
) (RemoveMemberResult, error) {
	updateResult, err := tx.ExecContext(ctx, `
		UPDATE workspace_members
		SET deleted_at = $3,
			updated_at = $3,
			title = NULL,
			responsibilities = NULL,
			config = '{}'::jsonb
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL`,
		workspaceID,
		userID,
		now,
	)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("soft-delete workspace member", ctx, err)
	}
	affected, err := updateResult.RowsAffected()
	if err != nil {
		return RemoveMemberResult{}, mapDBError("read workspace member removal count", ctx, err)
	}
	if affected == 0 {
		return RemoveMemberResult{}, nil
	}

	deviceRows, err := tx.QueryContext(ctx, `
		DELETE FROM devices
		WHERE workspace_id = $1
			AND user_id = $2
			AND (visibility = 'private' OR shared_from_device_id IS NOT NULL)
		RETURNING device_id`,
		workspaceID,
		userID,
	)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("remove departing member devices", ctx, err)
	}
	removedDevices := make([]string, 0)
	for deviceRows.Next() {
		var deviceID string
		if scanErr := deviceRows.Scan(&deviceID); scanErr != nil {
			_ = deviceRows.Close()
			return RemoveMemberResult{}, mapDBError("scan removed departing member device", ctx, scanErr)
		}
		removedDevices = append(removedDevices, deviceID)
	}
	if err := deviceRows.Err(); err != nil {
		_ = deviceRows.Close()
		return RemoveMemberResult{}, mapDBError("iterate removed departing member devices", ctx, err)
	}
	if err := deviceRows.Close(); err != nil {
		return RemoveMemberResult{}, mapDBError("close removed departing member devices", ctx, err)
	}
	sort.Strings(removedDevices)

	permissionResult, err := tx.ExecContext(ctx, `
		DELETE FROM resource_permissions
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID,
		userID,
	)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("remove departing member resource permissions", ctx, err)
	}
	permissionsRemoved, err := permissionResult.RowsAffected()
	if err != nil {
		return RemoveMemberResult{}, mapDBError("read removed resource permission count", ctx, err)
	}

	projectResult, err := tx.ExecContext(ctx, `
		DELETE FROM project_members
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID,
		userID,
	)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("remove departing member project memberships", ctx, err)
	}
	projectsRemoved, err := projectResult.RowsAffected()
	if err != nil {
		return RemoveMemberResult{}, mapDBError("read removed project membership count", ctx, err)
	}

	teamResult, err := tx.ExecContext(ctx, `
		DELETE FROM workspace_team_members
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID,
		userID,
	)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("remove departing member team memberships", ctx, err)
	}
	teamCount, err := teamResult.RowsAffected()
	if err != nil {
		return RemoveMemberResult{}, mapDBError("read team membership removal count", ctx, err)
	}

	taskResult, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET assignee_user_id = NULL, updated_at = $3
		WHERE workspace_id = $1 AND assignee_user_id = $2`,
		workspaceID,
		userID,
		now,
	)
	if err != nil {
		return RemoveMemberResult{}, mapDBError("clear departing member task assignments", ctx, err)
	}
	tasksCleared, err := taskResult.RowsAffected()
	if err != nil {
		return RemoveMemberResult{}, mapDBError("read cleared task assignment count", ctx, err)
	}

	return RemoveMemberResult{
		Removed:                    true,
		TeamMembershipsRemoved:     teamCount,
		RemovedDeviceIDs:           removedDevices,
		ResourcePermissionsRemoved: permissionsRemoved,
		ProjectMembersRemoved:      projectsRemoved,
		TaskAssignmentsCleared:     tasksCleared,
	}, nil
}

// RestoreRemovedMember revives a deleted_at tombstone with role. It returns
// (nil, nil) when the row is missing or already active.
func (s *WorkspaceMemberStore) RestoreRemovedMember(
	ctx context.Context,
	workspaceID string,
	userID string,
	role string,
) (*WorkspaceMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("restore removed workspace member", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}
	if !core.IsAssignableMemberRole(role) {
		return nil, ErrInvalidRole
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin restore member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveManager(ctx, tx, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
		return nil, mapDBError("authorize restore workspace member", ctx, err)
	}

	now := s.now()
	member, err := scanWorkspaceMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE workspace_members
		SET deleted_at = NULL, joined_at = $3, updated_at = $3, role = $4
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NOT NULL
		RETURNING %s`, memberColumns),
		targetWorkspaceID,
		userID,
		now,
		role,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("restore workspace member", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit restore workspace member", ctx, err)
	}
	return member, nil
}

// PurgeRemovedMember hard-deletes a tombstoned membership row and reports
// whether one existed. Active memberships are never touched.
func (s *WorkspaceMemberStore) PurgeRemovedMember(
	ctx context.Context,
	workspaceID string,
	userID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("purge removed workspace member", ctx); err != nil {
		return false, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return false, err
	}
	if userID == "" {
		return false, fmt.Errorf("%w: member user id is required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin purge member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := requireActiveManager(ctx, tx, targetWorkspaceID, s.userID); err != nil {
		if errors.Is(err, ErrPermissionDenied) {
			return false, err
		}
		return false, mapDBError("authorize purge workspace member", ctx, err)
	}

	result, err := tx.ExecContext(ctx, `
		DELETE FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NOT NULL`,
		targetWorkspaceID,
		userID,
	)
	if err != nil {
		return false, mapDBError("purge workspace member", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read purged workspace member count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit purge workspace member", ctx, err)
	}
	return affected > 0, nil
}

// TransferPrimaryOwnership swaps the workspace primary owner and membership
// roles. It is provided on the member store for callers that manage
// membership operations; WorkspaceStore exposes the same transaction.
func (s *WorkspaceMemberStore) TransferPrimaryOwnership(
	ctx context.Context,
	workspaceID string,
	newPrimaryOwnerUserID string,
) (*TransferOwnershipResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("transfer primary ownership", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	return transferPrimaryOwnership(
		ctx,
		s.db,
		s.userID,
		targetWorkspaceID,
		newPrimaryOwnerUserID,
		s.now(),
	)
}
