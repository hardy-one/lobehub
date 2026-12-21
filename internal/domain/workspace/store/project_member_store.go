package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

const projectMemberColumns = `id::text, project_id, workspace_id, user_id,
	added_by_user_id, role, accessed_at, created_at, updated_at`

const projectMemberJoinedColumns = `pm.id::text, pm.project_id, pm.workspace_id,
	pm.user_id, pm.added_by_user_id, pm.role, pm.accessed_at, pm.created_at,
	pm.updated_at`

// ProjectMemberStoreOptions configures a per-request ProjectMemberStore.
type ProjectMemberStoreOptions struct {
	// UserID is the authenticated caller and the added_by_user_id attribution.
	UserID string
	// WorkspaceID selects workspace mode when non-nil/non-blank; nil/blank is
	// personal mode.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// ProjectMemberRecord mirrors one row of public.project_members.
type ProjectMemberRecord struct {
	ID            string
	ProjectID     string
	WorkspaceID   string
	UserID        string
	AddedByUserID *string
	Role          string
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// AddProjectMemberInput is the payload accepted by ProjectMemberStore.Add.
type AddProjectMemberInput struct {
	ID        string
	ProjectID string
	UserID    string
	Role      string
}

// ProjectMemberStore is the PostgreSQL store for public.project_members,
// which stores per-project role overrides for active workspace members.
type ProjectMemberStore struct {
	db    *sql.DB
	scope projectScope
	now   func() time.Time
}

// NewProjectMemberStore creates a per-request project member store. A nil db
// is accepted; every operation then returns ErrNilDB.
func NewProjectMemberStore(db *sql.DB, opts ProjectMemberStoreOptions) *ProjectMemberStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectMemberStore{
		db:    db,
		scope: newProjectScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func scanProjectMember(row rowScanner) (*ProjectMemberRecord, error) {
	var (
		rec           ProjectMemberRecord
		addedByUserID sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.ProjectID,
		&rec.WorkspaceID,
		&rec.UserID,
		&addedByUserID,
		&rec.Role,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.AddedByUserID = nullableString(addedByUserID)
	return &rec, nil
}

func validateProjectMemberRole(role string, allowDefault bool) (string, error) {
	role = strings.TrimSpace(role)
	if role == "" && allowDefault {
		return core.ProjectMemberRoleMember, nil
	}
	if !core.IsProjectMemberRole(role) {
		return "", ErrInvalidRole
	}
	return role, nil
}

func (s *ProjectMemberStore) loadProject(
	ctx context.Context,
	projectID string,
	lock bool,
) (*ProjectRecord, activeMembership, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, activeMembership{}, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	return s.scope.loadProjectForActor(ctx, s.db, projectID, lock)
}

func (s *ProjectMemberStore) requireMemberManager(
	project *ProjectRecord,
	membership activeMembership,
) error {
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return err
	}
	if !s.scope.canManageProjectMembers(project, membership) {
		return fmt.Errorf("%w: project member management requires the project creator or a workspace admin",
			ErrPermissionDenied)
	}
	return nil
}

func requireWorkspaceProject(project *ProjectRecord) (string, error) {
	if project.WorkspaceID == nil || strings.TrimSpace(*project.WorkspaceID) == "" {
		return "", ErrProjectMemberRequiresWorkspace
	}
	return *project.WorkspaceID, nil
}

// GetActive returns one active project member override whose user still holds
// an active membership in the project's workspace, or (nil, nil).
func (s *ProjectMemberStore) GetActive(
	ctx context.Context,
	projectID string,
	userID string,
) (*ProjectMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get project member", ctx); err != nil {
		return nil, err
	}
	project, _, err := s.loadProject(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	member, err := scanProjectMember(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_members pm
		INNER JOIN workspace_members wm
			ON wm.workspace_id = pm.workspace_id AND wm.user_id = pm.user_id
		WHERE pm.project_id = $1 AND pm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, projectMemberJoinedColumns),
		project.ID, userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get project member", ctx, err)
	}
	return member, nil
}

// List returns active project member overrides for the project, ordered by
// created_at ASC then id ASC.
func (s *ProjectMemberStore) List(
	ctx context.Context,
	projectID string,
) ([]ProjectMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list project members", ctx); err != nil {
		return nil, err
	}
	project, _, err := s.loadProject(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_members pm
		INNER JOIN workspace_members wm
			ON wm.workspace_id = pm.workspace_id AND wm.user_id = pm.user_id
		WHERE pm.project_id = $1 AND wm.deleted_at IS NULL
		ORDER BY pm.created_at ASC, pm.id ASC`, projectMemberJoinedColumns),
		project.ID,
	)
	if err != nil {
		return nil, mapDBError("list project members", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	members := make([]ProjectMemberRecord, 0)
	for rows.Next() {
		member, scanErr := scanProjectMember(rows)
		if scanErr != nil {
			return nil, mapDBError("scan project member", ctx, scanErr)
		}
		members = append(members, *member)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project members", ctx, err)
	}
	return members, nil
}

// Add upserts a project member override for an active workspace member. The
// conflict update keeps the original id/workspace_id/added_by_user_id and
// created_at, updating only role and updated_at (baseline ProjectMemberModel.add).
func (s *ProjectMemberStore) Add(
	ctx context.Context,
	input AddProjectMemberInput,
) (*ProjectMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add project member", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	targetUserID := strings.TrimSpace(input.UserID)
	if targetUserID == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	role, err := validateProjectMemberRole(input.Role, true)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add project member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	if err := s.requireMemberManager(project, membership); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspaceProject(project)
	if err != nil {
		return nil, err
	}

	// Lock the target's active workspace membership row so a concurrent member
	// removal serializes with this override write.
	var targetRole string
	if err := tx.QueryRowContext(ctx, `
		SELECT role FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		FOR SHARE`,
		workspaceID, targetUserID,
	).Scan(&targetRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: target user is not an active workspace member", ErrTargetNotMember)
		}
		return nil, mapDBError("lock target workspace membership", ctx, err)
	}

	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	now := s.now()
	member, err := scanProjectMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_members (
			id, project_id, workspace_id, user_id, added_by_user_id, role,
			accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $7, $7)
		ON CONFLICT (project_id, user_id) DO UPDATE
		SET role = EXCLUDED.role, updated_at = EXCLUDED.updated_at
		RETURNING %s`, projectMemberColumns),
		id, project.ID, workspaceID, targetUserID, s.scope.userID, role, now,
	))
	if err != nil {
		return nil, mapDBError("add project member", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add project member", ctx, err)
	}
	return member, nil
}

// UpdateRole changes the role of an existing project member override. A
// missing override yields (nil, nil).
func (s *ProjectMemberStore) UpdateRole(
	ctx context.Context,
	projectID string,
	userID string,
	role string,
) (*ProjectMemberRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update project member role", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	userID = strings.TrimSpace(userID)
	if projectID == "" || userID == "" {
		return nil, fmt.Errorf("%w: project id and user id are required", ErrInvalidInput)
	}
	role, err := validateProjectMemberRole(role, false)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update project member role transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	if err := s.requireMemberManager(project, membership); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspaceProject(project)
	if err != nil {
		return nil, err
	}
	var targetRole string
	if err := tx.QueryRowContext(ctx, `
		SELECT role FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		FOR SHARE`,
		workspaceID, userID,
	).Scan(&targetRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: target user is not an active workspace member", ErrTargetNotMember)
		}
		return nil, mapDBError("lock target workspace membership", ctx, err)
	}

	member, err := scanProjectMember(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_members
		SET role = $3, updated_at = $4
		WHERE project_id = $1 AND user_id = $2
		RETURNING %s`, projectMemberColumns),
		project.ID, userID, role, s.now(),
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update project member role", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update project member role", ctx, err)
	}
	return member, nil
}

// Remove deletes one project member override, returning whether a row was
// deleted.
func (s *ProjectMemberStore) Remove(
	ctx context.Context,
	projectID string,
	userID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("remove project member", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	userID = strings.TrimSpace(userID)
	if projectID == "" || userID == "" {
		return false, fmt.Errorf("%w: project id and user id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin remove project member transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return false, err
	}
	if project == nil {
		return false, ErrNotFound
	}
	if err := s.requireMemberManager(project, membership); err != nil {
		return false, err
	}
	if _, err := requireWorkspaceProject(project); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_members WHERE project_id = $1 AND user_id = $2`,
		project.ID, userID,
	)
	if err != nil {
		return false, mapDBError("remove project member", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read remove project member count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit remove project member", ctx, err)
	}
	return affected > 0, nil
}
