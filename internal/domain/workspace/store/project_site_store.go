package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const projectSiteColumns = `id, project_id, workspace_id, created_by_user_id,
	name, array_to_json(origins)::text, acceptance_id::text, last_seen_at,
	accessed_at, created_at, updated_at`

// ProjectSiteRecord mirrors one row of public.project_sites.
type ProjectSiteRecord struct {
	ID              string
	ProjectID       string
	WorkspaceID     *string
	CreatedByUserID *string
	Name            string
	Origins         []string
	AcceptanceID    *string
	LastSeenAt      *time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// CreateProjectSiteInput is the payload accepted by ProjectSiteStore.Create.
type CreateProjectSiteInput struct {
	ID           string
	ProjectID    string
	Name         string
	Origins      []string
	AcceptanceID *string
}

// UpdateProjectSiteInput is the partial patch accepted by
// ProjectSiteStore.Update. Omitted fields stay unchanged; ClearOptional clears
// nullable acceptance_id.
type UpdateProjectSiteInput struct {
	Name         Optional[string]
	Origins      Optional[[]string]
	AcceptanceID Optional[*string]
}

// ListProjectSitesParams controls site search, acceptance filtering and offset
// pagination.
type ListProjectSitesParams struct {
	Search       string
	AcceptanceID *string
	Limit        int32
	Offset       int32
}

// ProjectSiteStore is the PostgreSQL store for public.project_sites.
type ProjectSiteStore struct {
	db    *sql.DB
	scope projectOpsScope
	now   func() time.Time
}

// NewProjectSiteStore creates a per-request project site store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewProjectSiteStore(db *sql.DB, opts ProjectOpsStoreOptions) *ProjectSiteStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectSiteStore{
		db:    db,
		scope: newProjectOpsScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ProjectSiteStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func generateProjectSiteID() (string, error) {
	body, err := kernel.NewNanoID(core.ProjectSiteIDSize)
	if err != nil {
		return "", fmt.Errorf("workspace/store: generate project site id: %w", err)
	}
	return core.ProjectSiteIDPrefix + body, nil
}

func validateProjectSiteName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%w: project site name is required", ErrInvalidInput)
	}
	if utf8.RuneCountInString(name) > core.ProjectSiteNameMax {
		return "", fmt.Errorf("%w: project site name must be at most %d characters",
			ErrInvalidInput, core.ProjectSiteNameMax)
	}
	return name, nil
}

func normalizeProjectSiteOrigins(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput,
			&core.InvalidSiteOriginError{Index: 0, Reason: core.SiteOriginReasonInvalid})
	}
	if len(raw) > core.ProjectSiteOriginsMax {
		return nil, fmt.Errorf("%w: at most %d origins are allowed",
			ErrInvalidInput, core.ProjectSiteOriginsMax)
	}
	for index, value := range raw {
		if len(value) > core.ProjectSiteOriginMaxLength {
			return nil, fmt.Errorf("%w: %w", ErrInvalidInput,
				&core.InvalidSiteOriginError{Index: index, Reason: core.SiteOriginReasonInvalid})
		}
	}
	origins, issue := core.NormalizeSiteOrigins(raw)
	if issue != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, issue)
	}
	return origins, nil
}

func decodeProjectSiteOrigins(raw string) ([]string, error) {
	var origins []string
	if err := json.Unmarshal([]byte(raw), &origins); err != nil {
		return nil, fmt.Errorf("decode project site origins: %w", err)
	}
	if origins == nil {
		origins = []string{}
	}
	return origins, nil
}

func scanProjectSite(row rowScanner) (*ProjectSiteRecord, error) {
	var (
		record          ProjectSiteRecord
		workspaceID     sql.NullString
		createdByUserID sql.NullString
		originsRaw      string
		acceptanceID    sql.NullString
		lastSeenAt      sql.NullTime
	)
	if err := row.Scan(
		&record.ID,
		&record.ProjectID,
		&workspaceID,
		&createdByUserID,
		&record.Name,
		&originsRaw,
		&acceptanceID,
		&lastSeenAt,
		&record.AccessedAt,
		&record.CreatedAt,
		&record.UpdatedAt,
	); err != nil {
		return nil, err
	}
	origins, err := decodeProjectSiteOrigins(originsRaw)
	if err != nil {
		return nil, err
	}
	record.WorkspaceID = nullableString(workspaceID)
	record.CreatedByUserID = nullableString(createdByUserID)
	record.Origins = origins
	record.AcceptanceID = nullableString(acceptanceID)
	record.LastSeenAt = nullableTime(lastSeenAt)
	return &record, nil
}

func (s *ProjectSiteStore) validateAcceptanceLink(
	ctx context.Context,
	q queryRower,
	project *ProjectRecord,
	raw *string,
) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	validated, err := validateUUIDArg("acceptance id", trimmed)
	if err != nil {
		return nil, err
	}
	accessible, err := s.scope.acceptanceAccessible(ctx, q, project, validated)
	if err != nil {
		return nil, err
	}
	if !accessible {
		return nil, ErrReferenceViolation
	}
	return &validated, nil
}

func (s *ProjectSiteStore) loadSite(
	ctx context.Context,
	q queryRower,
	project *ProjectRecord,
	siteID string,
	lock bool,
) (*ProjectSiteRecord, error) {
	siteID = strings.TrimSpace(siteID)
	if siteID == "" {
		return nil, fmt.Errorf("%w: site id is required", ErrInvalidInput)
	}
	query := fmt.Sprintf(`
		SELECT %s FROM project_sites
		WHERE id = $1 AND project_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3
		LIMIT 1`, projectSiteColumns)
	if lock {
		query += ` FOR UPDATE`
	}
	site, err := scanProjectSite(q.QueryRowContext(ctx, query,
		siteID, project.ID, nullableStringArg(project.WorkspaceID)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectSiteNotFound
	}
	if err != nil {
		return nil, err
	}
	return site, nil
}

// List returns one visible project's sites ordered by created_at ASC then id,
// with optional name search and acceptance filter.
func (s *ProjectSiteStore) List(
	ctx context.Context,
	projectID string,
	params ListProjectSitesParams,
) ([]ProjectSiteRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list project sites", ctx); err != nil {
		return nil, 0, err
	}
	limit, err := validateProjectWorkPage(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, 0, mapProjectOpsError("authorize list project sites", ctx, err)
	}
	args := []any{project.ID, nullableStringArg(project.WorkspaceID)}
	where := "project_id = $1 AND workspace_id IS NOT DISTINCT FROM $2"
	if search := strings.TrimSpace(params.Search); search != "" {
		args = append(args, "%"+escapeLikePattern(search)+"%")
		where += fmt.Sprintf(" AND name ILIKE $%d ESCAPE '\\'", len(args))
	}
	if params.AcceptanceID != nil && strings.TrimSpace(*params.AcceptanceID) != "" {
		acceptanceID, validateErr := validateUUIDArg("acceptance id", *params.AcceptanceID)
		if validateErr != nil {
			return nil, 0, validateErr
		}
		args = append(args, acceptanceID)
		where += fmt.Sprintf(" AND acceptance_id = $%d::uuid", len(args))
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM project_sites WHERE %s`, where), args...,
	).Scan(&total); err != nil {
		return nil, 0, mapProjectOpsError("count project sites", ctx, err)
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	args = append(args, limit, params.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM project_sites
		WHERE %s
		ORDER BY created_at ASC, id ASC
		LIMIT $%d OFFSET $%d`,
		projectSiteColumns, where, limitArg, offsetArg), args...)
	if err != nil {
		return nil, 0, mapProjectOpsError("list project sites", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectSiteRecord, 0)
	for rows.Next() {
		item, scanErr := scanProjectSite(rows)
		if scanErr != nil {
			return nil, 0, mapProjectOpsError("scan project site", ctx, scanErr)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapProjectOpsError("iterate project sites", ctx, err)
	}
	return items, total, nil
}

// Get returns one site belonging to a visible project.
func (s *ProjectSiteStore) Get(
	ctx context.Context,
	projectID string,
	siteID string,
) (*ProjectSiteRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("get project site", ctx); err != nil {
		return nil, err
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, mapProjectOpsError("authorize get project site", ctx, err)
	}
	site, err := s.loadSite(ctx, s.db, project, siteID, false)
	if err != nil {
		return nil, mapProjectOpsError("get project site", ctx, err)
	}
	return site, nil
}

// Create inserts one site into a writable project.
func (s *ProjectSiteStore) Create(
	ctx context.Context,
	input CreateProjectSiteInput,
) (*ProjectSiteRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("create project site", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	name, err := validateProjectSiteName(input.Name)
	if err != nil {
		return nil, err
	}
	origins, err := normalizeProjectSiteOrigins(input.Origins)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id, err = generateProjectSiteID()
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin create project site transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize create project site", ctx, err)
	}
	acceptanceID, err := s.validateAcceptanceLink(ctx, tx, project, input.AcceptanceID)
	if err != nil {
		return nil, mapProjectOpsError("validate project site acceptance", ctx, err)
	}
	now := s.now()
	site, err := scanProjectSite(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_sites (
			id, project_id, workspace_id, created_by_user_id, name, origins,
			acceptance_id, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6::text[], $7::uuid, $8, $8, $8)
		RETURNING %s`, projectSiteColumns),
		id,
		project.ID,
		nullableStringArg(project.WorkspaceID),
		s.scope.userID,
		name,
		origins,
		nullableStringArg(acceptanceID),
		now,
	))
	if err != nil {
		return nil, mapProjectOpsError("create project site", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit create project site", ctx, err)
	}
	return site, nil
}

// Update patches one site in a writable project.
func (s *ProjectSiteStore) Update(
	ctx context.Context,
	projectID string,
	siteID string,
	patch UpdateProjectSiteInput,
) (*ProjectSiteRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update project site", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	var (
		name     string
		origins  []string
		hasName  bool
		hasOrigs bool
	)
	if patch.Name.Set {
		validated, err := validateProjectSiteName(patch.Name.Value)
		if err != nil {
			return nil, err
		}
		name, hasName = validated, true
	}
	if patch.Origins.Set {
		validated, err := normalizeProjectSiteOrigins(patch.Origins.Value)
		if err != nil {
			return nil, err
		}
		origins, hasOrigs = validated, true
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin update project site transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize update project site", ctx, err)
	}
	if _, err := s.loadSite(ctx, tx, project, siteID, true); err != nil {
		return nil, mapProjectOpsError("lock project site", ctx, err)
	}

	args := []any{}
	sets := make([]string, 0, 4)
	if hasName {
		args = append(args, name)
		sets = append(sets, fmt.Sprintf("name = $%d", len(args)))
	}
	if hasOrigs {
		args = append(args, origins)
		sets = append(sets, fmt.Sprintf("origins = $%d::text[]", len(args)))
	}
	if patch.AcceptanceID.Set {
		acceptanceID, linkErr := s.validateAcceptanceLink(
			ctx, tx, project, patch.AcceptanceID.Value,
		)
		if linkErr != nil {
			return nil, mapProjectOpsError("validate project site acceptance", ctx, linkErr)
		}
		args = append(args, nullableStringArg(acceptanceID))
		sets = append(sets, fmt.Sprintf("acceptance_id = $%d::uuid", len(args)))
	}
	args = append(args, s.now())
	sets = append(sets, fmt.Sprintf("updated_at = $%d", len(args)))
	args = append(args, siteID, project.ID, nullableStringArg(project.WorkspaceID))
	where := fmt.Sprintf(
		"id = $%d AND project_id = $%d AND workspace_id IS NOT DISTINCT FROM $%d",
		len(args)-2, len(args)-1, len(args),
	)
	updated, err := scanProjectSite(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_sites SET %s
		WHERE %s
		RETURNING %s`, strings.Join(sets, ", "), where, projectSiteColumns),
		args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProjectSiteNotFound
		}
		return nil, mapProjectOpsError("update project site", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit update project site", ctx, err)
	}
	return updated, nil
}

// Touch stamps last_seen_at when it is NULL or older than one hour, matching
// ProjectSiteModel.markSeen. It returns the current site and whether the row
// changed.
func (s *ProjectSiteStore) Touch(
	ctx context.Context,
	projectID string,
	siteID string,
) (*ProjectSiteRecord, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if err := contextError("touch project site", ctx); err != nil {
		return nil, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapProjectOpsError("begin touch project site transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, false)
	if err != nil {
		return nil, false, mapProjectOpsError("authorize touch project site", ctx, err)
	}
	site, err := s.loadSite(ctx, tx, project, siteID, true)
	if err != nil {
		return nil, false, mapProjectOpsError("lock project site", ctx, err)
	}
	now := s.now()
	cutoff := now.Add(-time.Hour)
	updated := false
	if site.LastSeenAt == nil || site.LastSeenAt.Before(cutoff) {
		site, err = scanProjectSite(tx.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE project_sites
			SET last_seen_at = $1
			WHERE id = $2 AND project_id = $3
				AND workspace_id IS NOT DISTINCT FROM $4
				AND (last_seen_at IS NULL OR last_seen_at < $5)
			RETURNING %s`, projectSiteColumns),
			now, site.ID, project.ID, nullableStringArg(project.WorkspaceID), cutoff,
		))
		if errors.Is(err, sql.ErrNoRows) {
			site, err = s.loadSite(ctx, tx, project, siteID, false)
		} else {
			updated = true
		}
		if err != nil {
			return nil, false, mapProjectOpsError("touch project site row", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapProjectOpsError("commit touch project site", ctx, err)
	}
	return site, updated, nil
}

// Delete removes one site from a writable project. A linked acceptance is
// deleted only when it is the site's own acceptance row; FK cascades clean
// acceptance_reviews.
func (s *ProjectSiteStore) Delete(
	ctx context.Context,
	projectID string,
	siteID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("delete project site", ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapProjectOpsError("begin delete project site transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireWritableProject(ctx, tx, projectID, true)
	if err != nil {
		return false, mapProjectOpsError("authorize delete project site", ctx, err)
	}
	site, err := s.loadSite(ctx, tx, project, siteID, true)
	if err != nil {
		return false, mapProjectOpsError("lock project site", ctx, err)
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_sites
		WHERE id = $1 AND project_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3`,
		site.ID, project.ID, nullableStringArg(project.WorkspaceID),
	)
	if err != nil {
		return false, mapProjectOpsError("delete project site", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapProjectOpsError("delete project site rows affected", ctx, err)
	}
	if site.AcceptanceID != nil {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM acceptances
			WHERE id = $1::uuid
				AND project_id = $2
				AND workspace_id IS NOT DISTINCT FROM $3
				AND subject_type = 'site'
				AND subject_id = $4`,
			*site.AcceptanceID, project.ID,
			nullableStringArg(project.WorkspaceID), site.ID,
		); err != nil {
			return false, mapProjectOpsError("delete project site acceptance", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, mapProjectOpsError("commit delete project site", ctx, err)
	}
	return affected > 0, nil
}
