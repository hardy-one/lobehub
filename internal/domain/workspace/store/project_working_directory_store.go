package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

const projectWorkingDirectoryColumns = `id::text, project_id, device_id::text,
	workspace_id, added_by_user_id, path, name, permission, is_primary,
	sort_order, accessed_at, created_at, updated_at`

// ProjectWorkingDirectoryStoreOptions configures a per-request working
// directory store.
type ProjectWorkingDirectoryStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// ProjectWorkingDirectoryRecord mirrors one row of
// public.project_working_directories.
type ProjectWorkingDirectoryRecord struct {
	ID            string
	ProjectID     string
	DeviceID      *string
	WorkspaceID   *string
	AddedByUserID *string
	Path          string
	Name          string
	Permission    string
	IsPrimary     bool
	SortOrder     int32
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// CreateProjectWorkingDirectoryInput is the payload accepted by
// ProjectWorkingDirectoryStore.Create. Empty ID generates a UUID. Empty
// Permission defaults to readWrite.
type CreateProjectWorkingDirectoryInput struct {
	ID         string
	ProjectID  string
	DeviceID   *string
	Path       string
	Name       string
	Permission string
	IsPrimary  bool
	SortOrder  int32
}

// ProjectWorkingDirectoryUpdate is the partial patch accepted by Update.
type ProjectWorkingDirectoryUpdate struct {
	DeviceID   Optional[*string]
	Path       Optional[string]
	Name       Optional[string]
	Permission Optional[string]
	IsPrimary  Optional[bool]
	SortOrder  Optional[int32]
}

// ProjectWorkingDirectoryStore is the PostgreSQL store for
// public.project_working_directories.
type ProjectWorkingDirectoryStore struct {
	db    *sql.DB
	scope projectScope
	now   func() time.Time
}

// NewProjectWorkingDirectoryStore creates a per-request directory store. A
// nil db is accepted; every operation then returns ErrNilDB.
func NewProjectWorkingDirectoryStore(
	db *sql.DB,
	opts ProjectWorkingDirectoryStoreOptions,
) *ProjectWorkingDirectoryStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectWorkingDirectoryStore{
		db:    db,
		scope: newProjectScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func scanProjectWorkingDirectory(row rowScanner) (*ProjectWorkingDirectoryRecord, error) {
	var (
		rec           ProjectWorkingDirectoryRecord
		deviceID      sql.NullString
		workspaceID   sql.NullString
		addedByUserID sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.ProjectID,
		&deviceID,
		&workspaceID,
		&addedByUserID,
		&rec.Path,
		&rec.Name,
		&rec.Permission,
		&rec.IsPrimary,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.DeviceID = nullableString(deviceID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AddedByUserID = nullableString(addedByUserID)
	return &rec, nil
}

func validateWorkingDirectoryName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: working directory name is required", ErrInvalidInput)
	}
	if utf8.RuneCountInString(name) > 255 {
		return fmt.Errorf("%w: working directory name must be at most 255 characters", ErrInvalidInput)
	}
	return nil
}

func validateWorkingDirectoryPath(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%w: working directory path is required", ErrInvalidInput)
	}
	return nil
}

func normalizeWorkingDirectoryPermission(permission string, allowDefault bool) (string, error) {
	permission = strings.TrimSpace(permission)
	if permission == "" && allowDefault {
		return core.ProjectWorkingDirectoryPermissionReadWrite, nil
	}
	if !core.IsProjectWorkingDirectoryPermission(permission) {
		return "", fmt.Errorf("%w: permission must be readOnly or readWrite", ErrInvalidInput)
	}
	return permission, nil
}

func (s *ProjectWorkingDirectoryStore) loadProject(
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

// List returns the project's working directories ordered by sort_order,
// created_at and id.
func (s *ProjectWorkingDirectoryStore) List(
	ctx context.Context,
	projectID string,
) ([]ProjectWorkingDirectoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list project working directories", ctx); err != nil {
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
		SELECT %s FROM project_working_directories
		WHERE project_id = $1
		ORDER BY sort_order ASC, created_at ASC, id ASC`,
		projectWorkingDirectoryColumns),
		project.ID,
	)
	if err != nil {
		return nil, mapDBError("list project working directories", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectWorkingDirectoryRecord, 0)
	for rows.Next() {
		item, scanErr := scanProjectWorkingDirectory(rows)
		if scanErr != nil {
			return nil, mapDBError("scan project working directory", ctx, scanErr)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project working directories", ctx, err)
	}
	return items, nil
}

// Get returns one working directory of the project, or (nil, nil).
func (s *ProjectWorkingDirectoryStore) Get(
	ctx context.Context,
	projectID string,
	directoryID string,
) (*ProjectWorkingDirectoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get project working directory", ctx); err != nil {
		return nil, err
	}
	project, _, err := s.loadProject(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	directoryID = strings.TrimSpace(directoryID)
	if directoryID == "" {
		return nil, nil
	}
	record, err := scanProjectWorkingDirectory(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_working_directories
		WHERE id = $1::uuid AND project_id = $2
		LIMIT 1`, projectWorkingDirectoryColumns),
		directoryID, project.ID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get project working directory", ctx, err)
	}
	return record, nil
}

// Create inserts a working directory. Setting IsPrimary clears any previous
// primary directory of the project in the same transaction.
func (s *ProjectWorkingDirectoryStore) Create(
	ctx context.Context,
	input CreateProjectWorkingDirectoryInput,
) (*ProjectWorkingDirectoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create project working directory", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	if err := validateWorkingDirectoryPath(input.Path); err != nil {
		return nil, err
	}
	if err := validateWorkingDirectoryName(input.Name); err != nil {
		return nil, err
	}
	permission, err := normalizeWorkingDirectoryPermission(input.Permission, true)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create project working directory transaction", ctx, err)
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

	var deviceID *string
	if input.DeviceID != nil {
		trimmed := strings.TrimSpace(*input.DeviceID)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: device id must not be empty", ErrInvalidInput)
		}
		exists, err := s.scope.scopeDeviceExists(ctx, tx, trimmed)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrReferenceViolation
		}
		deviceID = &trimmed
	}

	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	}
	now := s.now()
	if input.IsPrimary {
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_working_directories
			SET is_primary = false, updated_at = $2
			WHERE project_id = $1 AND is_primary = true`,
			project.ID, now,
		); err != nil {
			return nil, mapDBError("clear project primary working directory", ctx, err)
		}
	}
	directory, err := scanProjectWorkingDirectory(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_working_directories (
			id, project_id, device_id, workspace_id, added_by_user_id, path,
			name, permission, is_primary, sort_order, accessed_at, created_at,
			updated_at
		) VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6, $7, $8, $9, $10, $11, $11, $11)
		RETURNING %s`, projectWorkingDirectoryColumns),
		id,
		project.ID,
		nullableStringArg(deviceID),
		nullableStringArg(project.WorkspaceID),
		s.scope.userID,
		input.Path,
		input.Name,
		permission,
		input.IsPrimary,
		input.SortOrder,
		now,
	))
	if err != nil {
		return nil, mapDBError("create project working directory", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create project working directory", ctx, err)
	}
	return directory, nil
}

// Update patches one working directory. The project creator/workspace editor
// may update; missing or cross-scope rows yield (nil, nil).
func (s *ProjectWorkingDirectoryStore) Update(
	ctx context.Context,
	projectID string,
	directoryID string,
	patch ProjectWorkingDirectoryUpdate,
) (*ProjectWorkingDirectoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update project working directory", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	directoryID = strings.TrimSpace(directoryID)
	if projectID == "" || directoryID == "" {
		return nil, fmt.Errorf("%w: project id and working directory id are required", ErrInvalidInput)
	}
	if patch.Path.Set {
		if err := validateWorkingDirectoryPath(patch.Path.Value); err != nil {
			return nil, err
		}
	}
	if patch.Name.Set {
		if err := validateWorkingDirectoryName(patch.Name.Value); err != nil {
			return nil, err
		}
	}
	if patch.Permission.Set {
		if err := validateWorkingDirectoryPermissionValue(patch.Permission.Value); err != nil {
			return nil, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update project working directory transaction", ctx, err)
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
	current, err := scanProjectWorkingDirectory(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_working_directories
		WHERE id = $1::uuid AND project_id = $2
		FOR UPDATE`, projectWorkingDirectoryColumns),
		directoryID, project.ID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("lock project working directory for update", ctx, err)
	}

	deviceID := current.DeviceID
	if patch.DeviceID.Set {
		if patch.DeviceID.Value == nil {
			deviceID = nil
		} else {
			trimmed := strings.TrimSpace(*patch.DeviceID.Value)
			if trimmed == "" {
				return nil, fmt.Errorf("%w: device id must not be empty", ErrInvalidInput)
			}
			exists, err := s.scope.scopeDeviceExists(ctx, tx, trimmed)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, ErrReferenceViolation
			}
			deviceID = &trimmed
		}
	}
	path := current.Path
	if patch.Path.Set {
		path = patch.Path.Value
	}
	name := current.Name
	if patch.Name.Set {
		name = patch.Name.Value
	}
	permission := current.Permission
	if patch.Permission.Set {
		permission = patch.Permission.Value
	}
	isPrimary := current.IsPrimary
	if patch.IsPrimary.Set {
		isPrimary = patch.IsPrimary.Value
	}
	sortOrder := current.SortOrder
	if patch.SortOrder.Set {
		sortOrder = patch.SortOrder.Value
	}
	now := s.now()
	if patch.IsPrimary.Set && isPrimary && !current.IsPrimary {
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_working_directories
			SET is_primary = false, updated_at = $3
			WHERE project_id = $1 AND id <> $2::uuid AND is_primary = true`,
			project.ID, current.ID, now,
		); err != nil {
			return nil, mapDBError("clear project primary working directory", ctx, err)
		}
	}

	updated, err := scanProjectWorkingDirectory(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_working_directories
		SET device_id = $3::uuid, path = $4, name = $5, permission = $6,
			is_primary = $7, sort_order = $8, updated_at = $9
		WHERE id = $1::uuid AND project_id = $2
		RETURNING %s`, projectWorkingDirectoryColumns),
		current.ID, project.ID, nullableStringArg(deviceID), path, name,
		permission, isPrimary, sortOrder, now,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update project working directory", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update project working directory", ctx, err)
	}
	return updated, nil
}

// Delete removes one working directory from the project, returning whether a
// row was deleted.
func (s *ProjectWorkingDirectoryStore) Delete(
	ctx context.Context,
	projectID string,
	directoryID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("delete project working directory", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	directoryID = strings.TrimSpace(directoryID)
	if projectID == "" || directoryID == "" {
		return false, fmt.Errorf("%w: project id and working directory id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete project working directory transaction", ctx, err)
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
		DELETE FROM project_working_directories
		WHERE id = $1::uuid AND project_id = $2`,
		directoryID, project.ID,
	)
	if err != nil {
		return false, mapDBError("delete project working directory", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read delete project working directory count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete project working directory", ctx, err)
	}
	return affected > 0, nil
}

func validateWorkingDirectoryPermissionValue(permission string) error {
	if _, err := normalizeWorkingDirectoryPermission(permission, false); err != nil {
		return err
	}
	return nil
}
