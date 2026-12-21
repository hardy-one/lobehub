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

const projectEnvironmentColumns = `id::text, project_id, environment_id::text,
	workspace_id, added_by_user_id, default_instance_id::text, enabled,
	is_default, sort_order, accessed_at, created_at, updated_at`

// ProjectEnvironmentStoreOptions configures a per-request project environment
// link store.
type ProjectEnvironmentStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// ProjectEnvironmentRecord mirrors one row of public.project_environments.
type ProjectEnvironmentRecord struct {
	ID                string
	ProjectID         string
	EnvironmentID     string
	WorkspaceID       *string
	AddedByUserID     *string
	DefaultInstanceID *string
	Enabled           bool
	IsDefault         bool
	SortOrder         int32
	AccessedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// AddProjectEnvironmentInput is the payload accepted by
// ProjectEnvironmentStore.Add. Empty ID generates a UUID; nil Enabled
// defaults to true, nil IsDefault to false, nil SortOrder to 0.
type AddProjectEnvironmentInput struct {
	ID                string
	ProjectID         string
	EnvironmentID     string
	DefaultInstanceID *string
	Enabled           *bool
	IsDefault         *bool
	SortOrder         *int32
}

// UpdateProjectEnvironmentInput is the partial patch accepted by Update.
type UpdateProjectEnvironmentInput struct {
	DefaultInstanceID Optional[*string]
	Enabled           Optional[bool]
	IsDefault         Optional[bool]
	SortOrder         Optional[int32]
}

// ProjectEnvironmentStore is the PostgreSQL store for
// public.project_environments.
type ProjectEnvironmentStore struct {
	db    *sql.DB
	scope projectScope
	now   func() time.Time
}

// NewProjectEnvironmentStore creates a per-request project environment store.
// A nil db is accepted; every operation then returns ErrNilDB.
func NewProjectEnvironmentStore(
	db *sql.DB,
	opts ProjectEnvironmentStoreOptions,
) *ProjectEnvironmentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectEnvironmentStore{
		db:    db,
		scope: newProjectScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func scanProjectEnvironment(row rowScanner) (*ProjectEnvironmentRecord, error) {
	var (
		rec               ProjectEnvironmentRecord
		workspaceID       sql.NullString
		addedByUserID     sql.NullString
		defaultInstanceID sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.ProjectID,
		&rec.EnvironmentID,
		&workspaceID,
		&addedByUserID,
		&defaultInstanceID,
		&rec.Enabled,
		&rec.IsDefault,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AddedByUserID = nullableString(addedByUserID)
	rec.DefaultInstanceID = nullableString(defaultInstanceID)
	return &rec, nil
}

func (s *ProjectEnvironmentStore) loadProject(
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

func validateProjectEnvironmentDefault(
	ctx context.Context,
	q queryRower,
	environmentID string,
	defaultInstanceID *string,
) (*string, error) {
	if defaultInstanceID == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*defaultInstanceID)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: default instance id must not be empty", ErrInvalidInput)
	}
	ok, err := scopeInstanceBelongsToEnvironment(ctx, q, environmentID, trimmed)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrReferenceViolation
	}
	return &trimmed, nil
}

// List returns the project's environment links ordered by sort_order,
// created_at and id.
func (s *ProjectEnvironmentStore) List(
	ctx context.Context,
	projectID string,
) ([]ProjectEnvironmentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list project environments", ctx); err != nil {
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
		SELECT %s FROM project_environments
		WHERE project_id = $1
		ORDER BY sort_order ASC, created_at ASC, id ASC`,
		projectEnvironmentColumns),
		project.ID,
	)
	if err != nil {
		return nil, mapDBError("list project environments", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectEnvironmentRecord, 0)
	for rows.Next() {
		item, scanErr := scanProjectEnvironment(rows)
		if scanErr != nil {
			return nil, mapDBError("scan project environment", ctx, scanErr)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project environments", ctx, err)
	}
	return items, nil
}

// Get returns one project environment link, or (nil, nil).
func (s *ProjectEnvironmentStore) Get(
	ctx context.Context,
	projectID string,
	linkID string,
) (*ProjectEnvironmentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get project environment", ctx); err != nil {
		return nil, err
	}
	project, _, err := s.loadProject(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	linkID = strings.TrimSpace(linkID)
	if linkID == "" {
		return nil, nil
	}
	record, err := scanProjectEnvironment(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_environments
		WHERE id = $1::uuid AND project_id = $2
		LIMIT 1`, projectEnvironmentColumns),
		linkID, project.ID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get project environment", ctx, err)
	}
	return record, nil
}

// Add links an environment visible in the project's scope to the project, or
// updates the existing link for the (project_id, environment_id) pair.
// Setting IsDefault clears the project's previous default in the same
// transaction.
func (s *ProjectEnvironmentStore) Add(
	ctx context.Context,
	input AddProjectEnvironmentInput,
) (*ProjectEnvironmentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add project environment", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	environmentID := strings.TrimSpace(input.EnvironmentID)
	if projectID == "" || environmentID == "" {
		return nil, fmt.Errorf("%w: project id and environment id are required", ErrInvalidInput)
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	isDefault := false
	if input.IsDefault != nil {
		isDefault = *input.IsDefault
	}
	sortOrder := int32(0)
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	if isDefault && !enabled {
		return nil, fmt.Errorf("%w: default project environment must be enabled", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add project environment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return nil, err
	}
	exists, err := s.scope.scopeEnvironmentExists(ctx, tx, project, environmentID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrReferenceViolation
	}
	defaultInstanceID, err := validateProjectEnvironmentDefault(
		ctx, tx, environmentID, input.DefaultInstanceID,
	)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	now := s.now()
	if isDefault {
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_environments
			SET is_default = false, updated_at = $2
			WHERE project_id = $1 AND is_default = true`,
			project.ID, now,
		); err != nil {
			return nil, mapDBError("clear project default environment", ctx, err)
		}
	}
	link, err := scanProjectEnvironment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_environments (
			id, project_id, environment_id, workspace_id, added_by_user_id,
			default_instance_id, enabled, is_default, sort_order, accessed_at,
			created_at, updated_at
		) VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6::uuid, $7, $8, $9, $10, $10, $10)
		ON CONFLICT (project_id, environment_id) DO UPDATE
		SET default_instance_id = EXCLUDED.default_instance_id,
			enabled = EXCLUDED.enabled,
			is_default = EXCLUDED.is_default,
			sort_order = EXCLUDED.sort_order,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, projectEnvironmentColumns),
		id,
		project.ID,
		environmentID,
		nullableStringArg(project.WorkspaceID),
		s.scope.userID,
		nullableStringArg(defaultInstanceID),
		enabled,
		isDefault,
		sortOrder,
		now,
	))
	if err != nil {
		return nil, mapDBError("add project environment", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add project environment", ctx, err)
	}
	return link, nil
}

// Update patches one project environment link.
func (s *ProjectEnvironmentStore) Update(
	ctx context.Context,
	projectID string,
	linkID string,
	patch UpdateProjectEnvironmentInput,
) (*ProjectEnvironmentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update project environment", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	linkID = strings.TrimSpace(linkID)
	if projectID == "" || linkID == "" {
		return nil, fmt.Errorf("%w: project id and project environment id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update project environment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return nil, err
	}
	current, err := scanProjectEnvironment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_environments
		WHERE id = $1::uuid AND project_id = $2
		FOR UPDATE`, projectEnvironmentColumns),
		linkID, project.ID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("lock project environment for update", ctx, err)
	}

	defaultInstanceID := current.DefaultInstanceID
	if patch.DefaultInstanceID.Set {
		defaultInstanceID, err = validateProjectEnvironmentDefault(
			ctx, tx, current.EnvironmentID, patch.DefaultInstanceID.Value,
		)
		if err != nil {
			return nil, err
		}
	}
	enabled := current.Enabled
	if patch.Enabled.Set {
		enabled = patch.Enabled.Value
	}
	isDefault := current.IsDefault
	if patch.IsDefault.Set {
		isDefault = patch.IsDefault.Value
	}
	if isDefault && !enabled {
		return nil, fmt.Errorf("%w: default project environment must be enabled", ErrInvalidInput)
	}
	sortOrder := current.SortOrder
	if patch.SortOrder.Set {
		sortOrder = patch.SortOrder.Value
	}
	now := s.now()
	if patch.IsDefault.Set && isDefault && !current.IsDefault {
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_environments
			SET is_default = false, updated_at = $3
			WHERE project_id = $1 AND id <> $2::uuid AND is_default = true`,
			project.ID, current.ID, now,
		); err != nil {
			return nil, mapDBError("clear project default environment", ctx, err)
		}
	}

	updated, err := scanProjectEnvironment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_environments
		SET default_instance_id = $3::uuid, enabled = $4, is_default = $5,
			sort_order = $6, updated_at = $7
		WHERE id = $1::uuid AND project_id = $2
		RETURNING %s`, projectEnvironmentColumns),
		current.ID, project.ID, nullableStringArg(defaultInstanceID),
		enabled, isDefault, sortOrder, now,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update project environment", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update project environment", ctx, err)
	}
	return updated, nil
}

// Remove deletes one project environment link, returning whether a row was
// deleted. The environment row itself stays untouched.
func (s *ProjectEnvironmentStore) Remove(
	ctx context.Context,
	projectID string,
	linkID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("remove project environment", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	linkID = strings.TrimSpace(linkID)
	if projectID == "" || linkID == "" {
		return false, fmt.Errorf("%w: project id and project environment id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin remove project environment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, projectID, true)
	if err != nil {
		return false, err
	}
	if project == nil {
		return false, ErrNotFound
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_environments
		WHERE id = $1::uuid AND project_id = $2`,
		linkID, project.ID,
	)
	if err != nil {
		return false, mapDBError("remove project environment", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read remove project environment count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit remove project environment", ctx, err)
	}
	return affected > 0, nil
}
