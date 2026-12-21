package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const projectColumns = `id, slug, name, description, avatar, status, sort_order,
	user_id, workspace_id, visibility, coordinator_agent_id, completed_review_id,
	started_at, completed_at, archived_at, accessed_at, created_at, updated_at,
	deleted_at, is_deleted, identifier`

// ProjectStoreOptions configures a per-request ProjectStore.
type ProjectStoreOptions struct {
	// UserID is the authenticated caller. In workspace mode the caller must be
	// an active member; project mutations additionally require a non-viewer
	// (owner/admin/member) role. In personal mode it owns the scoped rows.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank; nil or
	// blank selects personal mode (workspace_id IS NULL).
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// ProjectRecord mirrors one row of public.projects. Nullable columns are
// pointers; soft-delete columns stay visible so callers can map them.
type ProjectRecord struct {
	ID                 string
	Slug               *string
	Name               string
	Description        *string
	Avatar             *string
	Status             string
	SortOrder          *int32
	UserID             string
	WorkspaceID        *string
	Visibility         string
	CoordinatorAgentID *string
	CompletedReviewID  *string
	StartedAt          *time.Time
	CompletedAt        *time.Time
	ArchivedAt         *time.Time
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	DeletedAt          *time.Time
	IsDeleted          *bool
	Identifier         *string
}

// CreateProjectInput is the payload accepted by ProjectStore.Create. An empty
// ID generates prj_<12>; a nil Slug generates a random slug; a nil or blank
// Identifier stores SQL NULL; empty Visibility defaults to public.
type CreateProjectInput struct {
	ID                 string
	Slug               *string
	Name               string
	Description        *string
	Avatar             *string
	Identifier         *string
	Visibility         string
	CoordinatorAgentID *string
}

// ProjectUpdate is the partial patch accepted by ProjectStore.Update.
type ProjectUpdate struct {
	Name        Optional[string]
	Slug        Optional[*string]
	Description Optional[*string]
	Avatar      Optional[*string]
	Visibility  Optional[string]
}

// ListProjectsOptions controls ListProjects paging and status filtering.
type ListProjectsOptions struct {
	// Limit defaults to 50 when zero; values above 100 are rejected.
	Limit  int32
	Offset int32
	// Statuses filters by public.projects.status when non-empty.
	Statuses []string
}

// ProjectDeleteResult reports a hard-delete outcome.
type ProjectDeleteResult struct {
	Deleted   bool
	ProjectID string
}

// ProjectStore is the PostgreSQL store for public.projects. It is immutable
// after construction and safe for concurrent use.
type ProjectStore struct {
	db    *sql.DB
	scope projectScope
	now   func() time.Time
}

// NewProjectStore creates a per-request project store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewProjectStore(db *sql.DB, opts ProjectStoreOptions) *ProjectStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectStore{
		db:    db,
		scope: newProjectScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func nullableInt32FromInt64(value sql.NullInt64) *int32 {
	if !value.Valid {
		return nil
	}
	v := int32(value.Int64)
	return &v
}

func nullableBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	v := value.Bool
	return &v
}

func scanProject(row rowScanner) (*ProjectRecord, error) {
	var (
		rec             ProjectRecord
		slug            sql.NullString
		description     sql.NullString
		avatar          sql.NullString
		sortOrder       sql.NullInt64
		workspaceID     sql.NullString
		coordinatorID   sql.NullString
		completedReview sql.NullString
		startedAt       sql.NullTime
		completedAt     sql.NullTime
		archivedAt      sql.NullTime
		deletedAt       sql.NullTime
		isDeleted       sql.NullBool
		identifier      sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&slug,
		&rec.Name,
		&description,
		&avatar,
		&rec.Status,
		&sortOrder,
		&rec.UserID,
		&workspaceID,
		&rec.Visibility,
		&coordinatorID,
		&completedReview,
		&startedAt,
		&completedAt,
		&archivedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&deletedAt,
		&isDeleted,
		&identifier,
	); err != nil {
		return nil, err
	}
	rec.Slug = nullableString(slug)
	rec.Description = nullableString(description)
	rec.Avatar = nullableString(avatar)
	rec.SortOrder = nullableInt32FromInt64(sortOrder)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.CoordinatorAgentID = nullableString(coordinatorID)
	rec.CompletedReviewID = nullableString(completedReview)
	rec.StartedAt = nullableTime(startedAt)
	rec.CompletedAt = nullableTime(completedAt)
	rec.ArchivedAt = nullableTime(archivedAt)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	rec.Identifier = nullableString(identifier)
	return &rec, nil
}

func validateProjectName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: project name is required", ErrInvalidInput)
	}
	if utf8.RuneCountInString(name) > core.ProjectNameMax {
		return fmt.Errorf("%w: project name must be at most 255 characters", ErrInvalidInput)
	}
	return nil
}

func validateProjectSlugValue(slug string) error {
	if strings.TrimSpace(slug) == "" {
		return fmt.Errorf("%w: project slug must not be empty", ErrInvalidInput)
	}
	if len(slug) > core.ProjectSlugMax {
		return fmt.Errorf("%w: project slug must be at most 100 characters", ErrInvalidInput)
	}
	return nil
}

func normalizeProjectIdentifierInput(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	identifier := core.NormalizeProjectIdentifier(*raw)
	if identifier == "" {
		return nil, nil
	}
	if !core.IsProjectIdentifierLengthValid(identifier) {
		return nil, fmt.Errorf("%w: project identifier must be between 3 and 6 characters", ErrInvalidInput)
	}
	return &identifier, nil
}

func generateProjectID() (string, error) {
	body, err := kernel.NewNanoID(core.ProjectIDSize)
	if err != nil {
		return "", fmt.Errorf("workspace/store: generate project id: %w", err)
	}
	return core.ProjectIDPrefix + body, nil
}

func generateProjectSlug() (string, error) {
	body, err := kernel.NewNanoID(12)
	if err != nil {
		return "", fmt.Errorf("workspace/store: generate project slug: %w", err)
	}
	return strings.ToLower(body), nil
}

// CheckIdentifierAvailable reports whether identifier is free in the actor's
// scope. Trashed rows still hold their identifier, matching the partial unique
// indexes and ProjectModel.identifierScope.
func (s *ProjectStore) CheckIdentifierAvailable(
	ctx context.Context,
	identifier string,
	excludeProjectID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("check project identifier availability", ctx); err != nil {
		return false, err
	}
	if _, err := s.scope.requireActor(ctx, s.db); err != nil {
		return false, err
	}
	normalized := core.NormalizeProjectIdentifier(identifier)
	if normalized == "" {
		return true, nil
	}
	var exists bool
	var err error
	if s.scope.workspaceID != "" {
		err = s.db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM projects
				WHERE workspace_id = $1 AND identifier = $2
					AND ($3 = '' OR id <> $3)
			)`,
			s.scope.workspaceID, normalized, strings.TrimSpace(excludeProjectID),
		).Scan(&exists)
	} else {
		err = s.db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM projects
				WHERE workspace_id IS NULL AND user_id = $1 AND identifier = $2
					AND ($3 = '' OR id <> $3)
			)`,
			s.scope.userID, normalized, strings.TrimSpace(excludeProjectID),
		).Scan(&exists)
	}
	if err != nil {
		return false, mapDBError("check project identifier availability", ctx, err)
	}
	return !exists, nil
}

// Create inserts a project row in the actor's scope.
func (s *ProjectStore) Create(
	ctx context.Context,
	input CreateProjectInput,
) (*ProjectRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create project", ctx); err != nil {
		return nil, err
	}
	if _, err := s.scope.requireEditor(ctx, s.db); err != nil {
		return nil, err
	}
	if err := validateProjectName(input.Name); err != nil {
		return nil, err
	}

	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := generateProjectID()
		if err != nil {
			return nil, err
		}
		id = generated
	}
	var slug string
	if input.Slug == nil {
		generated, err := generateProjectSlug()
		if err != nil {
			return nil, err
		}
		slug = generated
	} else {
		if err := validateProjectSlugValue(*input.Slug); err != nil {
			return nil, err
		}
		slug = *input.Slug
	}
	identifier, err := normalizeProjectIdentifierInput(input.Identifier)
	if err != nil {
		return nil, err
	}
	visibility := input.Visibility
	if visibility == "" {
		visibility = core.ProjectVisibilityPublic
	}
	if !core.IsProjectVisibility(visibility) {
		return nil, fmt.Errorf("%w: invalid project visibility", ErrInvalidInput)
	}
	var coordinatorID *string
	if input.CoordinatorAgentID != nil && strings.TrimSpace(*input.CoordinatorAgentID) != "" {
		agentID := strings.TrimSpace(*input.CoordinatorAgentID)
		visible, err := s.scope.scopeVisibleAgentExists(ctx, s.db, agentID)
		if err != nil {
			return nil, err
		}
		if !visible {
			return nil, ErrReferenceViolation
		}
		coordinatorID = &agentID
	}

	var workspaceArg any
	if s.scope.workspaceID != "" {
		workspaceArg = s.scope.workspaceID
	}
	now := s.now()
	project, err := scanProject(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO projects (
			id, slug, name, description, avatar, status, user_id, workspace_id,
			visibility, coordinator_agent_id, identifier, accessed_at, created_at,
			updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12, $12)
		RETURNING %s`, projectColumns),
		id,
		slug,
		input.Name,
		nullableStringArg(input.Description),
		nullableStringArg(input.Avatar),
		core.ProjectStatusBacklog,
		s.scope.userID,
		workspaceArg,
		visibility,
		nullableStringArg(coordinatorID),
		nullableStringArg(identifier),
		now,
	))
	if err != nil {
		return nil, mapDBError("create project", ctx, err)
	}
	return project, nil
}

// FindByReference resolves a project by exact id, slug or case-insensitive
// identifier, with id taking precedence over slug and slug over identifier.
func (s *ProjectStore) FindByReference(
	ctx context.Context,
	reference string,
) (*ProjectRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find project by reference", ctx); err != nil {
		return nil, err
	}
	if _, err := s.scope.requireActor(ctx, s.db); err != nil {
		return nil, err
	}
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return nil, nil
	}
	args := make([]any, 0, 5)
	where := s.scope.appendReadable(&args, "p")
	args = append(args, reference)
	refArg := len(args)
	args = append(args, core.NormalizeProjectIdentifier(reference))
	identifierArg := len(args)
	query := fmt.Sprintf(`
		SELECT %s FROM projects p
		WHERE %s AND (p.id = $%d OR p.slug = $%d OR p.identifier = $%d)
		ORDER BY CASE WHEN p.id = $%d THEN 0 WHEN p.slug = $%d THEN 1 ELSE 2 END,
			p.id ASC
		LIMIT 1`,
		projectColumns, where, refArg, refArg, identifierArg, refArg, refArg,
	)
	project, err := scanProject(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("find project by reference", ctx, err)
	}
	return project, nil
}

// List returns projects visible to the actor, ordered by updated_at DESC then
// id ASC, excluding soft-deleted rows.
func (s *ProjectStore) List(
	ctx context.Context,
	options ListProjectsOptions,
) ([]ProjectRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list projects", ctx); err != nil {
		return nil, err
	}
	if _, err := s.scope.requireActor(ctx, s.db); err != nil {
		return nil, err
	}
	limit := options.Limit
	if limit == 0 {
		limit = 50
	}
	if limit < 0 || limit > 100 {
		return nil, fmt.Errorf("%w: project list limit must be between 1 and 100", ErrInvalidInput)
	}
	if options.Offset < 0 {
		return nil, fmt.Errorf("%w: project list offset must not be negative", ErrInvalidInput)
	}
	for _, status := range options.Statuses {
		if !core.IsProjectStatus(status) {
			return nil, fmt.Errorf("%w: %s", ErrInvalidProjectStatus, status)
		}
	}

	args := make([]any, 0, 8)
	where := s.scope.appendReadable(&args, "p")
	if len(options.Statuses) > 0 {
		placeholders := make([]string, 0, len(options.Statuses))
		for _, status := range options.Statuses {
			args = append(args, status)
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		where += " AND p.status IN (" + strings.Join(placeholders, ", ") + ")"
	}
	args = append(args, limit)
	limitArg := len(args)
	args = append(args, options.Offset)
	offsetArg := len(args)
	query := fmt.Sprintf(`
		SELECT %s FROM projects p
		WHERE %s
		ORDER BY p.updated_at DESC, p.id ASC
		LIMIT $%d OFFSET $%d`,
		projectColumns, where, limitArg, offsetArg,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("list projects", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	projects := make([]ProjectRecord, 0)
	for rows.Next() {
		project, scanErr := scanProject(rows)
		if scanErr != nil {
			return nil, mapDBError("scan project", ctx, scanErr)
		}
		projects = append(projects, *project)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate projects", ctx, err)
	}
	return projects, nil
}

// Update patches a project the actor may edit. Only the creator may provide a
// visibility change, matching project.update.
func (s *ProjectStore) Update(
	ctx context.Context,
	id string,
	patch ProjectUpdate,
) (*ProjectRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update project", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	if patch.Name.Set {
		if err := validateProjectName(patch.Name.Value); err != nil {
			return nil, err
		}
	}
	if patch.Slug.Set && patch.Slug.Value != nil {
		if err := validateProjectSlugValue(*patch.Slug.Value); err != nil {
			return nil, err
		}
	}
	if patch.Visibility.Set && !core.IsProjectVisibility(patch.Visibility.Value) {
		return nil, fmt.Errorf("%w: invalid project visibility", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update project transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return nil, err
	}
	if patch.Visibility.Set && project.UserID != s.scope.userID {
		return nil, fmt.Errorf("%w: only the project creator can change visibility", ErrPermissionDenied)
	}

	sets := []string{"updated_at = $1"}
	args := []any{s.now()}
	if patch.Name.Set {
		args = append(args, patch.Name.Value)
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	if patch.Slug.Set {
		args = append(args, nullableStringArg(patch.Slug.Value))
		sets = append(sets, fmt.Sprintf("slug = $%d", len(args)))
	}
	if patch.Description.Set {
		args = append(args, nullableStringArg(patch.Description.Value))
		sets = append(sets, fmt.Sprintf("description = $%d", len(args)))
	}
	if patch.Avatar.Set {
		args = append(args, nullableStringArg(patch.Avatar.Value))
		sets = append(sets, fmt.Sprintf("avatar = $%d", len(args)))
	}
	if patch.Visibility.Set {
		args = append(args, patch.Visibility.Value)
		sets = append(sets, fmt.Sprintf("visibility = $%d", len(args)))
	}
	args = append(args, project.ID)
	idArg := len(args)
	updated, err := scanProject(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE projects SET %s WHERE id = $%d RETURNING %s`,
		strings.Join(sets, ", "), idArg, projectColumns,
	), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update project", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update project", ctx, err)
	}
	return updated, nil
}

// UpdateStatus applies a direct status transition following the baseline
// updateStatus guards. reviewing/completed are rejected as invalid direct
// updates; completed/archived transition gates return ErrProjectStatusTransition.
func (s *ProjectStore) UpdateStatus(
	ctx context.Context,
	id string,
	status string,
) (*ProjectRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update project status", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	if !core.IsProjectStatus(status) || !core.IsDirectProjectStatusUpdate(status) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidProjectStatus, status)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update project status transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, nil
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return nil, err
	}
	if !core.CanUpdateProjectStatus(project.Status, status, project.CompletedReviewID != nil) {
		return nil, fmt.Errorf("%w: cannot change project status from %s to %s",
			ErrProjectStatusTransition, project.Status, status)
	}

	now := s.now()
	var archivedAt any
	if status == core.ProjectStatusArchived {
		archivedAt = now
	}
	updated, err := scanProject(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE projects
		SET status = $1,
			started_at = CASE WHEN $1 = 'active' THEN COALESCE(started_at, $2) ELSE started_at END,
			archived_at = $3,
			updated_at = $2
		WHERE id = $4
		RETURNING %s`, projectColumns),
		status, now, archivedAt, project.ID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("update project status", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update project status", ctx, err)
	}
	return updated, nil
}

// Delete hard-deletes a project the actor may edit. Before deleting, an
// environment owned by the project (environments.project_id, FK RESTRICT) is
// released: deleted with its links when no instance was built from it, or
// detached standalone under a unique project-derived name when instances
// exist. All other project-owned rows cascade.
func (s *ProjectStore) Delete(
	ctx context.Context,
	id string,
) (ProjectDeleteResult, error) {
	if s == nil || s.db == nil {
		return ProjectDeleteResult{}, ErrNilDB
	}
	if err := contextError("delete project", ctx); err != nil {
		return ProjectDeleteResult{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ProjectDeleteResult{}, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectDeleteResult{}, mapDBError("begin delete project transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, membership, err := s.scope.loadProjectForActor(ctx, tx, id, true)
	if err != nil {
		return ProjectDeleteResult{}, err
	}
	if project == nil {
		return ProjectDeleteResult{}, nil
	}
	if err := s.scope.requireProjectEditor(membership); err != nil {
		return ProjectDeleteResult{}, err
	}

	now := s.now()
	var (
		environmentID   string
		environmentName string
	)
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, name FROM environments
		WHERE project_id = $1
		LIMIT 1`,
		project.ID,
	).Scan(&environmentID, &environmentName)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ProjectDeleteResult{}, mapDBError("find project environment for release", ctx, err)
	}
	if err == nil {
		var instances int64
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM environment_instances WHERE environment_id = $1::uuid`,
			environmentID,
		).Scan(&instances); err != nil {
			return ProjectDeleteResult{}, mapDBError("count project environment instances", ctx, err)
		}
		if instances == 0 {
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM project_environments WHERE environment_id = $1::uuid`,
				environmentID,
			); err != nil {
				return ProjectDeleteResult{}, mapDBError("delete project environment links", ctx, err)
			}
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM environments WHERE id = $1::uuid`,
				environmentID,
			); err != nil {
				return ProjectDeleteResult{}, mapDBError("delete project environment", ctx, err)
			}
		} else {
			suffix := " (" + environmentID[:8] + ")"
			maxBase := 255 - utf8.RuneCountInString(suffix)
			baseRunes := []rune(environmentName)
			if len(baseRunes) > maxBase {
				baseRunes = baseRunes[:maxBase]
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE environments
				SET name = $1, project_id = NULL, updated_at = $2
				WHERE id = $3::uuid`,
				string(baseRunes)+suffix, now, environmentID,
			); err != nil {
				return ProjectDeleteResult{}, mapDBError("release project environment", ctx, err)
			}
		}
	}

	result, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, project.ID)
	if err != nil {
		return ProjectDeleteResult{}, mapDBError("delete project", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return ProjectDeleteResult{}, mapDBError("read delete project count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return ProjectDeleteResult{}, mapDBError("commit delete project", ctx, err)
	}
	return ProjectDeleteResult{Deleted: affected > 0, ProjectID: project.ID}, nil
}
