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

// ProjectWorkStore is the PostgreSQL store for public.project_works. It is
// immutable after construction and safe for concurrent use.
type ProjectWorkStore struct {
	db    *sql.DB
	scope workScope
	now   func() time.Time
}

// NewProjectWorkStore creates a per-request project Work binding store. A nil
// db is accepted; every operation then returns ErrNilDB.
func NewProjectWorkStore(db *sql.DB, opts ProjectWorkStoreOptions) *ProjectWorkStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectWorkStore{
		db:    db,
		scope: newWorkScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ProjectWorkStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func validateProjectWorkPage(limit, offset int32) (int32, error) {
	if limit < 0 || limit > core.ProjectRelationMaxPageLimit {
		return 0, fmt.Errorf("%w: limit must be between 0 and %d",
			ErrInvalidInput, core.ProjectRelationMaxPageLimit)
	}
	if limit == 0 {
		limit = core.ProjectRelationDefaultPageLimit
	}
	if offset < 0 {
		return 0, fmt.Errorf("%w: offset must be non-negative", ErrInvalidInput)
	}
	return limit, nil
}

// List returns the Works curated by one visible project, joined only against
// live Works visible in caller scope, ordered by sort_order, created_at and id.
func (s *ProjectWorkStore) List(
	ctx context.Context,
	projectID string,
	limit int32,
	offset int32,
) ([]ProjectWorkRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list project works", ctx); err != nil {
		return nil, 0, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, 0, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	limit, err := validateProjectWorkPage(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	project, err := s.scope.projectAccess(ctx, s.db, projectID, false, false)
	if err != nil {
		return nil, 0, mapWorkError("authorize list project works", ctx, err)
	}

	b := &workSQLBuilder{}
	worksScope := s.scope.ownershipSQL(b, "w", true)
	projectArg := b.bind(project.ID)
	projectWSArg := b.bind(nullableStringArg(project.WorkspaceID))
	where := fmt.Sprintf(
		"pw.project_id = %s AND pw.workspace_id IS NOT DISTINCT FROM %s AND %s",
		projectArg, projectWSArg, worksScope,
	)

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM project_works pw
		INNER JOIN works w ON w.id = pw.work_id
		WHERE %s`, where),
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapWorkError("count project works", ctx, err)
	}

	limitArg := b.bind(limit)
	offsetArg := b.bind(offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s, %s
		FROM project_works pw
		INNER JOIN works w ON w.id = pw.work_id
		WHERE %s
		ORDER BY pw.sort_order ASC, pw.created_at ASC, pw.id ASC
		LIMIT %s OFFSET %s`,
		projectWorkColumnsAliased, workColumnsAliased, where, limitArg, offsetArg,
	), b.args...)
	if err != nil {
		return nil, 0, mapWorkError("list project works", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectWorkRecord, 0)
	for rows.Next() {
		record, scanErr := scanProjectWorkWithWork(rows)
		if scanErr != nil {
			return nil, 0, mapWorkError("scan project work", ctx, scanErr)
		}
		items = append(items, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapWorkError("iterate project works", ctx, err)
	}
	return items, total, nil
}

// Add associates one visible Work with one writable project. Re-adding the
// pair updates sort_order in place while preserving the binding id, creator
// and creation timestamp.
func (s *ProjectWorkStore) Add(
	ctx context.Context,
	input AddProjectWorkInput,
) (*ProjectWorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("add project work", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	workID := strings.TrimSpace(input.WorkID)
	if projectID == "" || workID == "" {
		return nil, fmt.Errorf("%w: project id and work id are required", ErrInvalidInput)
	}
	id, err := validateUUIDArg("project work id", input.ID)
	if err != nil {
		return nil, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	sortOrder := int32(0)
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin add project work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, err := s.scope.projectAccess(ctx, tx, projectID, true, true)
	if err != nil {
		return nil, mapWorkError("authorize add project work", ctx, err)
	}
	work, err := s.scope.findWork(ctx, tx, workID, false, true)
	if err != nil {
		return nil, mapWorkError("load work for project", ctx, err)
	}
	if work == nil {
		return nil, ErrWorkNotFound
	}

	now := s.now()
	binding, err := scanProjectWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_works (
			id, project_id, work_id, added_by_user_id, workspace_id, sort_order,
			accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $7, $7)
		ON CONFLICT (project_id, work_id) DO UPDATE
		SET sort_order = EXCLUDED.sort_order,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, projectWorkColumns),
		id,
		project.ID,
		work.ID,
		s.scope.userID,
		nullableStringArg(project.WorkspaceID),
		sortOrder,
		now,
	))
	if err != nil {
		return nil, mapWorkError("add project work", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit add project work", ctx, err)
	}
	binding.Work = work
	return binding, nil
}

// Update patches one project Work binding's sort_order.
func (s *ProjectWorkStore) Update(
	ctx context.Context,
	projectID string,
	workID string,
	patch UpdateProjectWorkInput,
) (*ProjectWorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update project work", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	workID = strings.TrimSpace(workID)
	if projectID == "" || workID == "" {
		return nil, fmt.Errorf("%w: project id and work id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin update project work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, err := s.scope.projectAccess(ctx, tx, projectID, true, true)
	if err != nil {
		return nil, mapWorkError("authorize update project work", ctx, err)
	}
	var (
		binding     ProjectWorkRecord
		addedByID   sql.NullString
		workspaceID sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_works
		WHERE project_id = $1 AND work_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3
		FOR UPDATE`, projectWorkColumns),
		project.ID, workID, nullableStringArg(project.WorkspaceID),
	).Scan(
		&binding.ID,
		&binding.ProjectID,
		&binding.WorkID,
		&addedByID,
		&workspaceID,
		&binding.SortOrder,
		&binding.AccessedAt,
		&binding.CreatedAt,
		&binding.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectWorkNotFound
	}
	if err != nil {
		return nil, mapWorkError("lock project work", ctx, err)
	}
	binding.AddedByUserID = nullableString(addedByID)
	binding.WorkspaceID = nullableString(workspaceID)
	if patch.SortOrder.Set {
		binding.SortOrder = patch.SortOrder.Value
	}
	now := s.now()
	updated, err := scanProjectWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_works
		SET sort_order = $1, updated_at = $2
		WHERE id = $3::uuid
		RETURNING %s`, projectWorkColumns),
		binding.SortOrder, now, binding.ID,
	))
	if err != nil {
		return nil, mapWorkError("update project work", ctx, err)
	}
	work, err := s.scope.findWork(ctx, tx, workID, false, false)
	if err != nil {
		return nil, mapWorkError("load work for project binding", ctx, err)
	}
	updated.Work = work
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit update project work", ctx, err)
	}
	return updated, nil
}

// Remove unbinds one Work from a project without deleting the Work row.
func (s *ProjectWorkStore) Remove(
	ctx context.Context,
	projectID string,
	workID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("remove project work", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	workID = strings.TrimSpace(workID)
	if projectID == "" || workID == "" {
		return false, fmt.Errorf("%w: project id and work id are required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWorkError("begin remove project work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, err := s.scope.projectAccess(ctx, tx, projectID, true, false)
	if err != nil {
		return false, mapWorkError("authorize remove project work", ctx, err)
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_works
		WHERE project_id = $1 AND work_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3`,
		project.ID, workID, nullableStringArg(project.WorkspaceID),
	)
	if err != nil {
		return false, mapWorkError("remove project work", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapWorkError("remove project work rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapWorkError("commit remove project work", ctx, err)
	}
	return affected > 0, nil
}
