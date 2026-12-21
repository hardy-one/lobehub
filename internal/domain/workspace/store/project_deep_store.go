package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const (
	projectOverviewTaskLimit  = 4
	projectOverviewAgentLimit = 3
)

// ProjectMoveAnchor names the neighbour one project is moved next to.
type ProjectMoveAnchor struct {
	BeforeID *string
	AfterID  *string
}

// Move reorders one visible project next to an anchor in the scope's shared
// manual order (baseline ProjectModel.move). updated_at is preserved.
func (s *ProjectStore) Move(ctx context.Context, id string, anchor ProjectMoveAnchor) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("move project", ctx); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	before := trimOptionalString(anchor.BeforeID)
	after := trimOptionalString(anchor.AfterID)
	if (before == nil) == (after == nil) {
		return fmt.Errorf("%w: exactly one of before_id or after_id is required", ErrInvalidInput)
	}
	anchorID := ""
	if before != nil {
		anchorID = *before
	} else {
		anchorID = *after
	}
	if anchorID == id {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin move project transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := s.scope.requireEditor(ctx, tx); err != nil {
		return err
	}
	lockKey := "project-order:" + s.scope.workspaceID
	if s.scope.workspaceID == "" {
		lockKey = "project-order:user:" + s.scope.userID
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lockKey); err != nil {
		return mapDBError("lock project order", ctx, err)
	}

	args := make([]any, 0, 6)
	where := s.scope.appendReadable(&args, "p")
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id FROM projects p
		WHERE %s
		ORDER BY p.sort_order ASC NULLS FIRST, p.updated_at DESC, p.id ASC`, where),
		args...,
	)
	if err != nil {
		return mapDBError("load project order", ctx, err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var rowID string
		if scanErr := rows.Scan(&rowID); scanErr != nil {
			_ = rows.Close()
			return mapDBError("scan project order", ctx, scanErr)
		}
		ids = append(ids, rowID)
	}
	if err := rows.Close(); err != nil {
		return mapDBError("close project order rows", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate project order", ctx, err)
	}
	foundID, foundAnchor := false, false
	for _, rowID := range ids {
		if rowID == id {
			foundID = true
		}
		if rowID == anchorID {
			foundAnchor = true
		}
	}
	if !foundID || !foundAnchor {
		return ErrProjectNotFound
	}

	order := make([]string, 0, len(ids))
	for _, rowID := range ids {
		if rowID != id {
			order = append(order, rowID)
		}
	}
	anchorIndex := 0
	for i, rowID := range order {
		if rowID == anchorID {
			anchorIndex = i
			break
		}
	}
	if after != nil {
		anchorIndex++
	}
	order = append(order, "")
	copy(order[anchorIndex+1:], order[anchorIndex:])
	order[anchorIndex] = id

	for index, rowID := range order {
		if _, err := tx.ExecContext(ctx, `
			UPDATE projects SET sort_order = $1
			WHERE id = $2`,
			index, rowID,
		); err != nil {
			return mapDBError("update project order", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit move project", ctx, err)
	}
	return nil
}

// ProjectOverviewTask is the folder-card task projection.
type ProjectOverviewTask struct {
	ID         string
	Identifier *string
	Name       *string
	Status     string
	Summary    *string
	UpdatedAt  time.Time
}

// ProjectOverviewAgent is the folder-card agent projection.
type ProjectOverviewAgent struct {
	ID              string
	Name            *string
	Title           *string
	Avatar          *string
	BackgroundColor *string
}

// ProjectOverview is one folder card (baseline ProjectOverviewRepository.list).
type ProjectOverview struct {
	ProjectID   string
	TaskCount   int64
	TaskDone    int64
	RecentTasks []ProjectOverviewTask
	AgentCount  int64
	Agents      []ProjectOverviewAgent
}

// ListOverviews returns folder-card content for every visible project in a
// fixed number of queries.
func (s *ProjectStore) ListOverviews(ctx context.Context) ([]ProjectOverview, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list project overviews", ctx); err != nil {
		return nil, err
	}
	if _, err := s.scope.requireActor(ctx, s.db); err != nil {
		return nil, err
	}
	overviews := make(map[string]*ProjectOverview)
	order := make([]string, 0)
	ensure := func(projectID string) *ProjectOverview {
		overview, ok := overviews[projectID]
		if !ok {
			overview = &ProjectOverview{ProjectID: projectID}
			overviews[projectID] = overview
			order = append(order, projectID)
		}
		return overview
	}

	projectArgs := make([]any, 0, 2)
	visibleWhere := s.scope.appendReadable(&projectArgs, "p")
	projectRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT p.id FROM projects p WHERE %s ORDER BY p.updated_at DESC, p.id ASC`, visibleWhere),
		projectArgs...)
	if err != nil {
		return nil, mapDBError("list visible projects for overviews", ctx, err)
	}
	for projectRows.Next() {
		var projectID string
		if scanErr := projectRows.Scan(&projectID); scanErr != nil {
			_ = projectRows.Close()
			return nil, mapDBError("scan visible project for overviews", ctx, scanErr)
		}
		ensure(projectID)
	}
	if err := projectRows.Close(); err != nil {
		return nil, mapDBError("close visible project rows", ctx, err)
	}
	if err := projectRows.Err(); err != nil {
		return nil, mapDBError("iterate visible project rows", ctx, err)
	}

	args := make([]any, 0, 4)
	projectWhere := s.scope.appendReadable(&args, "p")
	taskOwnership := s.projectTaskOwnershipSQL(&args, "t")
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.project_id, count(*),
			count(*) FILTER (WHERE t.status = 'completed')
		FROM tasks t
		INNER JOIN projects p ON p.id = t.project_id
		WHERE %s AND %s AND t.status <> 'canceled'
		GROUP BY t.project_id`, projectWhere, taskOwnership), args...)
	if err != nil {
		return nil, mapDBError("count project overview tasks", ctx, err)
	}
	for rows.Next() {
		var (
			projectID string
			total     int64
			done      int64
		)
		if scanErr := rows.Scan(&projectID, &total, &done); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan project overview task counts", ctx, scanErr)
		}
		overview := ensure(projectID)
		overview.TaskCount = total
		overview.TaskDone = done
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close project overview task rows", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project overview tasks", ctx, err)
	}

	recentArgs := make([]any, 0, 6)
	recentWhere := s.scope.appendReadable(&recentArgs, "p")
	recentTaskOwnership := s.projectTaskOwnershipSQL(&recentArgs, "t")
	recentArgs = append(recentArgs, projectOverviewTaskLimit)
	limitArg := len(recentArgs)
	rows, err = s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT project_id, id, identifier, name, status, summary, updated_at
		FROM (
			SELECT t.project_id, t.id, t.identifier, t.name, t.status,
				CASE WHEN row_number() OVER (
					PARTITION BY t.project_id ORDER BY t.updated_at DESC, t.id DESC
				) = 1 THEN t.description ELSE NULL END AS summary,
				t.updated_at,
				row_number() OVER (
					PARTITION BY t.project_id ORDER BY t.updated_at DESC, t.id DESC
				) AS rank
			FROM tasks t
			INNER JOIN projects p ON p.id = t.project_id
			WHERE %s AND %s AND t.status <> 'canceled'
		) ranked
		WHERE rank <= $%d
		ORDER BY project_id ASC, rank ASC`, recentWhere, recentTaskOwnership, limitArg),
		recentArgs...)
	if err != nil {
		return nil, mapDBError("list project overview recent tasks", ctx, err)
	}
	for rows.Next() {
		var (
			projectID  string
			task       ProjectOverviewTask
			identifier sql.NullString
			name       sql.NullString
			summary    sql.NullString
		)
		if scanErr := rows.Scan(
			&projectID, &task.ID, &identifier, &name, &task.Status, &summary, &task.UpdatedAt,
		); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan project overview recent task", ctx, scanErr)
		}
		task.Identifier = nullableString(identifier)
		task.Name = nullableString(name)
		task.Summary = nullableString(summary)
		overview := ensure(projectID)
		overview.RecentTasks = append(overview.RecentTasks, task)
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close project overview recent task rows", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project overview recent tasks", ctx, err)
	}

	agentArgs := make([]any, 0, 4)
	agentWhere := s.scope.appendReadable(&agentArgs, "p")
	agentVisibility := s.projectAgentVisibilitySQL(&agentArgs, "a")
	rows, err = s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT pa.project_id, count(*)
		FROM project_agents pa
		INNER JOIN projects p ON p.id = pa.project_id
		INNER JOIN agents a ON a.id = pa.agent_id
		WHERE %s AND %s
		GROUP BY pa.project_id`, agentWhere, agentVisibility), agentArgs...)
	if err != nil {
		return nil, mapDBError("count project overview agents", ctx, err)
	}
	for rows.Next() {
		var (
			projectID string
			count     int64
		)
		if scanErr := rows.Scan(&projectID, &count); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan project overview agent counts", ctx, scanErr)
		}
		ensure(projectID).AgentCount = count
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close project overview agent rows", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project overview agents", ctx, err)
	}

	memberArgs := make([]any, 0, 4)
	memberWhere := s.scope.appendReadable(&memberArgs, "p")
	memberVisibility := s.projectAgentVisibilitySQL(&memberArgs, "a")
	memberArgs = append(memberArgs, projectOverviewAgentLimit)
	agentLimitArg := len(memberArgs)
	rows, err = s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT project_id, id, name, title, avatar, background_color
		FROM (
			SELECT pa.project_id, a.id, a.name, a.title, a.avatar, a.background_color,
				row_number() OVER (
					PARTITION BY pa.project_id
					ORDER BY CASE WHEN pa.agent_id = p.coordinator_agent_id THEN 0 ELSE 1 END,
						pa.sort_order, pa.created_at, pa.id
				) AS rank
			FROM project_agents pa
			INNER JOIN projects p ON p.id = pa.project_id
			INNER JOIN agents a ON a.id = pa.agent_id
			WHERE %s AND %s
		) ranked
		WHERE rank <= $%d
		ORDER BY project_id ASC, rank ASC`, memberWhere, memberVisibility, agentLimitArg),
		memberArgs...)
	if err != nil {
		return nil, mapDBError("list project overview agents", ctx, err)
	}
	for rows.Next() {
		var (
			projectID string
			agent     ProjectOverviewAgent
			name      sql.NullString
			title     sql.NullString
			avatar    sql.NullString
			bgColor   sql.NullString
		)
		if scanErr := rows.Scan(
			&projectID, &agent.ID, &name, &title, &avatar, &bgColor,
		); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan project overview agent", ctx, scanErr)
		}
		agent.Name = nullableString(name)
		agent.Title = nullableString(title)
		agent.Avatar = nullableString(avatar)
		agent.BackgroundColor = nullableString(bgColor)
		overview := ensure(projectID)
		overview.Agents = append(overview.Agents, agent)
	}
	if err := rows.Close(); err != nil {
		return nil, mapDBError("close project overview members", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate project overview members", ctx, err)
	}

	items := make([]ProjectOverview, 0, len(order))
	for _, projectID := range order {
		items = append(items, *overviews[projectID])
	}
	return items, nil
}

func (s *ProjectStore) projectTaskOwnershipSQL(args *[]any, alias string) string {
	if s.scope.workspaceID != "" {
		*args = append(*args, s.scope.workspaceID, s.scope.userID)
		wsArg := len(*args) - 1
		userArg := len(*args)
		return fmt.Sprintf(
			"%[1]s.workspace_id = $%[2]d AND (%[1]s.visibility = 'public' OR %[1]s.created_by_user_id = $%[3]d) "+
				"AND %[1]s.is_deleted IS NOT TRUE",
			alias, wsArg, userArg,
		)
	}
	*args = append(*args, s.scope.userID)
	userArg := len(*args)
	return fmt.Sprintf(
		"%[1]s.workspace_id IS NULL AND %[1]s.created_by_user_id = $%[2]d AND %[1]s.is_deleted IS NOT TRUE",
		alias, userArg,
	)
}

func (s *ProjectStore) projectAgentVisibilitySQL(args *[]any, alias string) string {
	if s.scope.workspaceID != "" {
		*args = append(*args, s.scope.workspaceID, s.scope.userID)
		wsArg := len(*args) - 1
		userArg := len(*args)
		return fmt.Sprintf(
			"%[1]s.workspace_id = $%[2]d AND (%[1]s.visibility IS NULL OR %[1]s.visibility = 'public' OR "+
				"(%[1]s.visibility IN ('private', 'owner') AND %[1]s.user_id = $%[3]d)) "+
				"AND %[1]s.deleted_at IS NULL AND %[1]s.is_deleted IS NOT TRUE",
			alias, wsArg, userArg,
		)
	}
	*args = append(*args, s.scope.userID)
	userArg := len(*args)
	return fmt.Sprintf(
		"%[1]s.workspace_id IS NULL AND %[1]s.user_id = $%[2]d "+
			"AND %[1]s.deleted_at IS NULL AND %[1]s.is_deleted IS NOT TRUE",
		alias, userArg,
	)
}
