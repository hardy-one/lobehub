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

const projectAgentColumns = `id::text, project_id, agent_id, added_by_user_id,
	workspace_id, role, responsibility, enabled, sort_order, accessed_at,
	created_at, updated_at`

const projectAgentColumnsAliased = `pa.id::text, pa.project_id, pa.agent_id,
	pa.added_by_user_id, pa.workspace_id, pa.role, pa.responsibility, pa.enabled,
	pa.sort_order, pa.accessed_at, pa.created_at, pa.updated_at`

// ProjectAgentRecord mirrors one row of public.project_agents.
type ProjectAgentRecord struct {
	ID             string
	ProjectID      string
	AgentID        string
	AddedByUserID  *string
	WorkspaceID    *string
	Role           *string
	Responsibility *string
	Enabled        bool
	SortOrder      int32
	AccessedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// AddProjectAgentInput is the payload accepted by ProjectAgentStore.Add.
type AddProjectAgentInput struct {
	ID             string
	ProjectID      string
	AgentID        string
	Role           *string
	Responsibility *string
	Enabled        *bool
	SortOrder      *int32
}

// UpdateProjectAgentInput patches an existing project agent binding.
type UpdateProjectAgentInput struct {
	Enabled        Optional[bool]
	Role           Optional[*string]
	Responsibility Optional[*string]
	SortOrder      Optional[int32]
}

// ListProjectAgentsParams controls binding filtering, search and pagination.
type ListProjectAgentsParams struct {
	Enabled *bool
	Role    *string
	Search  string
	Limit   int32
	Offset  int32
}

// ProjectAgentStore is the PostgreSQL store for public.project_agents.
type ProjectAgentStore struct {
	db    *sql.DB
	scope projectOpsScope
	now   func() time.Time
}

// NewProjectAgentStore creates a per-request project agent binding store. A
// nil db is accepted; every operation then returns ErrNilDB.
func NewProjectAgentStore(db *sql.DB, opts ProjectOpsStoreOptions) *ProjectAgentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectAgentStore{
		db:    db,
		scope: newProjectOpsScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ProjectAgentStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func scanProjectAgent(row rowScanner) (*ProjectAgentRecord, error) {
	var (
		record         ProjectAgentRecord
		addedByUserID  sql.NullString
		workspaceID    sql.NullString
		role           sql.NullString
		responsibility sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&record.ProjectID,
		&record.AgentID,
		&addedByUserID,
		&workspaceID,
		&role,
		&responsibility,
		&record.Enabled,
		&record.SortOrder,
		&record.AccessedAt,
		&record.CreatedAt,
		&record.UpdatedAt,
	); err != nil {
		return nil, err
	}
	record.AddedByUserID = nullableString(addedByUserID)
	record.WorkspaceID = nullableString(workspaceID)
	record.Role = nullableString(role)
	record.Responsibility = nullableString(responsibility)
	return &record, nil
}

func isProjectCoordinator(project *ProjectRecord, agentID string) bool {
	return project != nil && project.CoordinatorAgentID != nil &&
		strings.TrimSpace(*project.CoordinatorAgentID) == strings.TrimSpace(agentID)
}

func (s *ProjectAgentStore) visibleAgentCondition() string {
	if s.scope.workspaceID != "" {
		return `a.workspace_id = $2
			AND (a.visibility IS NULL OR a.visibility = 'public'
				OR (a.visibility IN ('private', 'owner') AND a.user_id = $3))
			AND a.deleted_at IS NULL
			AND a.is_deleted IS NOT TRUE`
	}
	return `a.workspace_id IS NULL
		AND a.user_id = $3
		AND a.deleted_at IS NULL
		AND a.is_deleted IS NOT TRUE`
}

// List returns visible bindings of one visible project, coordinator first,
// then sort_order, created_at and id.
func (s *ProjectAgentStore) List(
	ctx context.Context,
	projectID string,
	params ListProjectAgentsParams,
) ([]ProjectAgentRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list project agents", ctx); err != nil {
		return nil, 0, err
	}
	limit, err := validateProjectWorkPage(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, 0, mapProjectOpsError("authorize list project agents", ctx, err)
	}
	args := []any{
		project.ID,
		nullableStringArg(project.WorkspaceID),
		s.scope.userID,
	}
	where := fmt.Sprintf(
		"pa.project_id = $1 AND pa.workspace_id IS NOT DISTINCT FROM $2 AND %s",
		s.visibleAgentCondition(),
	)
	if params.Enabled != nil {
		args = append(args, *params.Enabled)
		where += fmt.Sprintf(" AND pa.enabled = $%d", len(args))
	}
	if params.Role != nil {
		role := strings.TrimSpace(*params.Role)
		if role == "" {
			where += " AND pa.role IS NULL"
		} else {
			args = append(args, role)
			where += fmt.Sprintf(" AND pa.role = $%d", len(args))
		}
	}
	if search := strings.TrimSpace(params.Search); search != "" {
		args = append(args, "%"+escapeLikePattern(search)+"%")
		patternIndex := len(args)
		where += fmt.Sprintf(` AND (
			COALESCE(pa.role, '') ILIKE $%[1]d ESCAPE '\'
			OR COALESCE(pa.responsibility, '') ILIKE $%[1]d ESCAPE '\'
			OR COALESCE(a.title, '') ILIKE $%[1]d ESCAPE '\'
			OR COALESCE(a.name, '') ILIKE $%[1]d ESCAPE '\'
		)`, patternIndex)
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*)
		FROM project_agents pa
		INNER JOIN agents a ON a.id = pa.agent_id
		WHERE %s`, where), args...,
	).Scan(&total); err != nil {
		return nil, 0, mapProjectOpsError("count project agents", ctx, err)
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	args = append(args, limit, params.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_agents pa
		INNER JOIN agents a ON a.id = pa.agent_id
		INNER JOIN projects p ON p.id = pa.project_id
		WHERE %s
		ORDER BY CASE WHEN pa.agent_id = p.coordinator_agent_id THEN 0 ELSE 1 END,
			pa.sort_order ASC, pa.created_at ASC, pa.id ASC
		LIMIT $%d OFFSET $%d`,
		projectAgentColumnsAliased, where, limitArg, offsetArg), args...)
	if err != nil {
		return nil, 0, mapProjectOpsError("list project agents", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectAgentRecord, 0)
	for rows.Next() {
		item, scanErr := scanProjectAgent(rows)
		if scanErr != nil {
			return nil, 0, mapProjectOpsError("scan project agent", ctx, scanErr)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapProjectOpsError("iterate project agents", ctx, err)
	}
	return items, total, nil
}

// Get returns one visible project agent binding.
func (s *ProjectAgentStore) Get(
	ctx context.Context,
	projectID string,
	agentID string,
) (*ProjectAgentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("get project agent", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	agentID = strings.TrimSpace(agentID)
	if projectID == "" || agentID == "" {
		return nil, fmt.Errorf("%w: project id and agent id are required", ErrInvalidInput)
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, mapProjectOpsError("authorize get project agent", ctx, err)
	}
	record, err := scanProjectAgent(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_agents pa
		INNER JOIN agents a ON a.id = pa.agent_id
		WHERE pa.project_id = $1 AND pa.agent_id = $4
			AND pa.workspace_id IS NOT DISTINCT FROM $2
			AND %s
		LIMIT 1`, projectAgentColumnsAliased, s.visibleAgentCondition()),
		project.ID, nullableStringArg(project.WorkspaceID), s.scope.userID, agentID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectAgentNotFound
	}
	if err != nil {
		return nil, mapProjectOpsError("get project agent", ctx, err)
	}
	return record, nil
}

// Add upserts one visible agent into a manageable project, preserving the
// original binding id, creator, workspace and created_at on conflict.
func (s *ProjectAgentStore) Add(
	ctx context.Context,
	input AddProjectAgentInput,
) (*ProjectAgentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("add project agent", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	agentID := strings.TrimSpace(input.AgentID)
	if projectID == "" || agentID == "" {
		return nil, fmt.Errorf("%w: project id and agent id are required", ErrInvalidInput)
	}
	id, err := validateUUIDArg("project agent id", input.ID)
	if err != nil {
		return nil, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	role, err := normalizeProjectBindingRole(input.Role)
	if err != nil {
		return nil, err
	}
	responsibility, err := normalizeProjectBindingResponsibility(input.Responsibility)
	if err != nil {
		return nil, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	sortOrder := int32(0)
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin add project agent transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireManageableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize add project agent", ctx, err)
	}
	if isProjectCoordinator(project, agentID) {
		return nil, ErrProjectAgentCoordinator
	}
	agent, err := s.scope.visibleAgent(ctx, tx, agentID)
	if err != nil {
		return nil, mapProjectOpsError("load agent for project", ctx, err)
	}
	if agent == nil {
		return nil, ErrProjectAgentAgentNotFound
	}
	if project.WorkspaceID != nil && project.Visibility == "public" &&
		agent.Visibility != "public" {
		return nil, ErrProjectAgentSharedResource
	}

	now := s.now()
	record, err := scanProjectAgent(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_agents (
			id, project_id, agent_id, added_by_user_id, workspace_id, role,
			responsibility, enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $10)
		ON CONFLICT (project_id, agent_id) DO UPDATE
		SET enabled = EXCLUDED.enabled,
			responsibility = EXCLUDED.responsibility,
			role = EXCLUDED.role,
			sort_order = EXCLUDED.sort_order,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, projectAgentColumns),
		id,
		project.ID,
		agentID,
		s.scope.userID,
		nullableStringArg(project.WorkspaceID),
		nullableStringArg(role),
		nullableStringArg(responsibility),
		enabled,
		sortOrder,
		now,
	))
	if err != nil {
		return nil, mapProjectOpsError("add project agent", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit add project agent", ctx, err)
	}
	return record, nil
}

// Update patches one existing project agent binding.
func (s *ProjectAgentStore) Update(
	ctx context.Context,
	projectID string,
	agentID string,
	patch UpdateProjectAgentInput,
) (*ProjectAgentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update project agent", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	agentID = strings.TrimSpace(agentID)
	if projectID == "" || agentID == "" {
		return nil, fmt.Errorf("%w: project id and agent id are required", ErrInvalidInput)
	}
	rolePatch, err := normalizeProjectBindingRolePatch(patch.Role)
	if err != nil {
		return nil, err
	}
	responsibilityPatch, err := normalizeProjectBindingResponsibilityPatch(
		patch.Responsibility,
	)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapProjectOpsError("begin update project agent transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireManageableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize update project agent", ctx, err)
	}
	if isProjectCoordinator(project, agentID) {
		return nil, ErrProjectAgentCoordinator
	}

	args := make([]any, 0, 8)
	sets := make([]string, 0, 5)
	if patch.Enabled.Set {
		args = append(args, patch.Enabled.Value)
		sets = append(sets, fmt.Sprintf("enabled = $%d", len(args)))
	}
	if rolePatch.Set {
		args = append(args, nullableStringArg(rolePatch.Value))
		sets = append(sets, fmt.Sprintf("role = $%d", len(args)))
	}
	if responsibilityPatch.Set {
		args = append(args, nullableStringArg(responsibilityPatch.Value))
		sets = append(sets, fmt.Sprintf("responsibility = $%d", len(args)))
	}
	if patch.SortOrder.Set {
		args = append(args, patch.SortOrder.Value)
		sets = append(sets, fmt.Sprintf("sort_order = $%d", len(args)))
	}
	args = append(args, s.now())
	sets = append(sets, fmt.Sprintf("updated_at = $%d", len(args)))
	args = append(args, project.ID, agentID, nullableStringArg(project.WorkspaceID))
	where := fmt.Sprintf(
		"project_id = $%d AND agent_id = $%d AND workspace_id IS NOT DISTINCT FROM $%d",
		len(args)-2, len(args)-1, len(args),
	)
	record, err := scanProjectAgent(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_agents SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), where, projectAgentColumns), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProjectAgentNotFound
		}
		return nil, mapProjectOpsError("update project agent", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit update project agent", ctx, err)
	}
	return record, nil
}

// Remove deletes one non-coordinator project agent binding.
func (s *ProjectAgentStore) Remove(
	ctx context.Context,
	projectID string,
	agentID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("remove project agent", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	agentID = strings.TrimSpace(agentID)
	if projectID == "" || agentID == "" {
		return false, fmt.Errorf("%w: project id and agent id are required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapProjectOpsError("begin remove project agent transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireManageableProject(ctx, tx, projectID, true)
	if err != nil {
		return false, mapProjectOpsError("authorize remove project agent", ctx, err)
	}
	if isProjectCoordinator(project, agentID) {
		return false, ErrProjectAgentCoordinator
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_agents
		WHERE project_id = $1 AND agent_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3`,
		project.ID, agentID, nullableStringArg(project.WorkspaceID),
	)
	if err != nil {
		return false, mapProjectOpsError("remove project agent", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapProjectOpsError("remove project agent rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapProjectOpsError("commit remove project agent", ctx, err)
	}
	return affected > 0, nil
}
