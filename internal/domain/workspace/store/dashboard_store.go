package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	dashboardTitleMaxLength       = 200
	dashboardDescriptionMaxLength = 2000
	dashboardMaxItems             = 200
)

// Dashboard/widget store sentinels.
var (
	ErrDashboardNotFound       = errors.New("workspace/store: dashboard not found")
	ErrDashboardInvalid        = errors.New("workspace/store: invalid dashboard input")
	ErrDashboardLevelForbidden = errors.New("workspace/store: dashboard level is not available")
	ErrDashboardItemLimit      = errors.New("workspace/store: dashboard item limit reached")
	ErrWidgetNotFound          = errors.New("workspace/store: widget not found")
	ErrWidgetVersionNotFound   = errors.New("workspace/store: widget version not found")
	ErrWidgetRunNotFound       = errors.New("workspace/store: widget run not found")
	ErrWidgetDryRunRequired    = errors.New("workspace/store: widget draft has no usable dry run")
	ErrWidgetInvalid           = errors.New("workspace/store: invalid widget input")
	ErrWidgetScopedNotFound    = errors.New("workspace/store: widget not found in this conversation level")
	ErrWidgetScopeMismatch     = errors.New("workspace/store: widget and dashboard belong to different workspaces")
	ErrWidgetParentNotFound    = errors.New("workspace/store: widget project or agent not found")
	ErrWidgetPermissionDenied  = errors.New("workspace/store: widget is not manageable by this caller")
)

// DashboardRecord mirrors one public.dashboards row.
type DashboardRecord struct {
	ID          string
	UserID      string
	WorkspaceID *string
	ProjectID   *string
	AgentID     *string
	Title       string
	Description *string
	SortOrder   int32
	Visibility  string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// DashboardCreateRecord is the create input for a dashboard.
type DashboardCreateRecord struct {
	Title       string
	Description *string
	ProjectID   *string
	AgentID     *string
	Visibility  string
}

// DashboardNamePatch patches title/description. ClearDescription writes NULL.
type DashboardNamePatch struct {
	Title            *string
	Description      *string
	ClearDescription bool
}

// DashboardItemWidgetRecord is one placed widget on a dashboard.
type DashboardItemWidgetRecord struct {
	ItemID   string
	WidgetID string
	Title    string
}

// WidgetRecord mirrors one public.widgets row.
type WidgetRecord struct {
	ID                 string
	UserID             string
	WorkspaceID        *string
	ProjectID          *string
	AgentID            *string
	Title              string
	Description        *string
	PublishedVersionID *string
	DraftVersionID     *string
	SchedulePattern    *string
	ScheduleTimezone   *string
	LastRunID          *string
	LastRunAt          *time.Time
	LastRunStatus      *string
	Visibility         string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// WidgetCreateRecord is the create input for a widget.
type WidgetCreateRecord struct {
	Title       string
	Description *string
	ProjectID   *string
	AgentID     *string
	Visibility  string
}

// WidgetNamePatch patches widget metadata. ClearDescription writes NULL.
type WidgetNamePatch struct {
	Title            *string
	Description      *string
	ClearDescription bool
}

// WidgetVersionRecord mirrors one public.widget_versions row.
type WidgetVersionRecord struct {
	ID                string
	WidgetID          string
	UserID            string
	WorkspaceID       *string
	Version           int32
	Runtime           string
	Script            string
	ContentHash       string
	Manifest          map[string]any
	OutputType        string
	View              map[string]any
	Status            string
	ChangeNote        *string
	ParentVersionID   *string
	SourceType        string
	SourceAgentID     *string
	SourceTopicID     *string
	SourceMessageID   *string
	SourceOperationID *string
	PublishedAt       *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// WidgetVersionCreate is the input for a new draft version.
type WidgetVersionCreate struct {
	Runtime           string
	Script            string
	Manifest          map[string]any
	OutputType        string
	View              map[string]any
	ChangeNote        *string
	ParentVersionID   *string
	SourceType        string
	SourceAgentID     *string
	SourceTopicID     *string
	SourceMessageID   *string
	SourceOperationID *string
}

// WidgetRunRecord mirrors one public.widget_runs row.
type WidgetRunRecord struct {
	ID          string
	WidgetID    string
	VersionID   string
	UserID      string
	WorkspaceID *string
	Trigger     string
	Status      string
	StartedAt   time.Time
	FinishedAt  *time.Time
	DurationMs  *int32
	ExitCode    *int32
	Output      map[string]any
	Error       map[string]any
	Stdout      *string
	Stderr      *string
	SandboxID   *string
	OperationID *string
	CreatedAt   time.Time
}

// WidgetRunStart is the input to create one widget run.
type WidgetRunStart struct {
	WidgetID    string
	VersionID   string
	Trigger     string
	OperationID *string
}

// WidgetRunFinish closes a running widget run.
type WidgetRunFinish struct {
	Status     string
	DurationMs *int32
	ExitCode   *int32
	Output     map[string]any
	Error      map[string]any
	Stdout     *string
	Stderr     *string
	SandboxID  *string
}

// WidgetRunFinishResult reports whether the run updated the widget snapshot.
type WidgetRunFinishResult struct {
	Run    *WidgetRunRecord
	Folded bool
}

// WidgetContentHash computes the SHA-256 content identity used to dedupe
// drafts and gate publish on a successful dry run of the same content.
func WidgetContentHash(
	manifest map[string]any,
	outputType, runtime, script string,
	view map[string]any,
) string {
	payload := map[string]any{
		"manifest":   manifest,
		"outputType": outputType,
		"runtime":    runtime,
		"script":     script,
		"view":       view,
	}
	encoded, _ := json.Marshal(payload)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// DashboardStore is the PostgreSQL store for public.dashboards,
// dashboard_items, widgets, widget_versions and widget_runs.
type DashboardStore struct {
	db    *sql.DB
	q     artboardQuerier
	scope workScope
	now   func() time.Time
}

// DashboardStoreOptions configures a per-request DashboardStore.
type DashboardStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// NewDashboardStore creates a per-request dashboard/widget store.
func NewDashboardStore(db *sql.DB, opts DashboardStoreOptions) *DashboardStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &DashboardStore{
		db: db, q: db, scope: newWorkScope(opts.UserID, opts.WorkspaceID), now: now,
	}
}

func (s *DashboardStore) ready() error {
	if s == nil || s.db == nil || s.q == nil {
		return ErrNilDB
	}
	if s.scope.userID == "" {
		return fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	return nil
}

func (s *DashboardStore) authorize(ctx context.Context, write bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.scope.authorize(ctx, s.q, write)
}

// InTx runs fn in one transaction.
func (s *DashboardStore) InTx(
	ctx context.Context,
	fn func(tx *DashboardStore) error,
) error {
	if err := s.ready(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin dashboard transaction", ctx, err)
	}
	txStore := *s
	txStore.q = tx
	if err := fn(&txStore); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit dashboard transaction", ctx, err)
	}
	return nil
}

// parentVisibilitySQL appends project/agent visibility conditions for a
// dashboard or widget row. It mirrors buildParentVisibilityWhere: rows with a
// private project/agent only remain readable to the owner or project members.
func (s *DashboardStore) parentVisibilitySQL(b *workSQLBuilder, prefix string) string {
	var projectSQL, agentSQL string
	if s.scope.workspaceID != "" {
		wsArg := b.bind(s.scope.workspaceID)
		userArg := b.bind(s.scope.userID)
		projectSQL = fmt.Sprintf(
			"(%[1]sproject_id IS NULL OR EXISTS (SELECT 1 FROM projects p "+
				"WHERE p.id = %[1]sproject_id AND p.workspace_id = %[2]s "+
				"AND p.is_deleted IS NOT TRUE AND p.deleted_at IS NULL "+
				"AND (p.visibility <> 'private' OR p.user_id = %[3]s "+
				"OR EXISTS (SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = %[3]s))))",
			prefix, wsArg, userArg,
		)
		agentSQL = fmt.Sprintf(
			"(%[1]sagent_id IS NULL OR EXISTS (SELECT 1 FROM agents ag "+
				"WHERE ag.id = %[1]sagent_id AND ag.workspace_id = %[2]s "+
				"AND ag.is_deleted IS NOT TRUE AND ag.deleted_at IS NULL "+
				"AND (ag.visibility IS NULL OR ag.visibility <> 'private' OR ag.user_id = %[3]s)))",
			prefix, wsArg, userArg,
		)
		return "(" + projectSQL + " AND " + agentSQL + ")"
	}
	userArg := b.bind(s.scope.userID)
	projectSQL = fmt.Sprintf(
		"(%[1]sproject_id IS NULL OR EXISTS (SELECT 1 FROM projects p "+
			"WHERE p.id = %[1]sproject_id AND p.workspace_id IS NULL AND p.user_id = %[2]s "+
			"AND p.is_deleted IS NOT TRUE AND p.deleted_at IS NULL))",
		prefix, userArg,
	)
	agentSQL = fmt.Sprintf(
		"(%[1]sagent_id IS NULL OR EXISTS (SELECT 1 FROM agents ag "+
			"WHERE ag.id = %[1]sagent_id AND ag.workspace_id IS NULL AND ag.user_id = %[2]s "+
			"AND ag.is_deleted IS NOT TRUE AND ag.deleted_at IS NULL))",
		prefix, userArg,
	)
	return "(" + projectSQL + " AND " + agentSQL + ")"
}

func (s *DashboardStore) readableSQL(b *workSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	var base string
	if s.scope.workspaceID != "" {
		wsArg := b.bind(s.scope.workspaceID)
		userArg := b.bind(s.scope.userID)
		base = fmt.Sprintf(
			"(%sworkspace_id = %s AND (COALESCE(%svisibility, 'public') <> 'private' OR %suser_id = %s) "+
				"AND %sis_deleted IS NOT TRUE AND %sdeleted_at IS NULL)",
			prefix, wsArg, prefix, prefix, userArg, prefix, prefix,
		)
	} else {
		userArg := b.bind(s.scope.userID)
		base = fmt.Sprintf(
			"(%sworkspace_id IS NULL AND %suser_id = %s AND %sis_deleted IS NOT TRUE AND %sdeleted_at IS NULL)",
			prefix, prefix, userArg, prefix, prefix,
		)
	}
	parents := s.parentVisibilitySQL(b, prefix)
	return "(" + base + " AND " + parents + ")"
}

func (s *DashboardStore) directLevelSQL(
	b *workSQLBuilder,
	alias string,
	agentID, projectID string,
) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	agentID = strings.TrimSpace(agentID)
	projectID = strings.TrimSpace(projectID)
	switch {
	case agentID != "" && projectID != "":
		agentArg := b.bind(agentID)
		projectArg := b.bind(projectID)
		return fmt.Sprintf("%sagent_id = %s AND %sproject_id = %s", prefix, agentArg, prefix, projectArg)
	case agentID != "":
		agentArg := b.bind(agentID)
		return fmt.Sprintf("%sagent_id = %s AND %sproject_id IS NULL", prefix, agentArg, prefix)
	case projectID != "":
		projectArg := b.bind(projectID)
		return fmt.Sprintf("%sproject_id = %s AND %sagent_id IS NULL", prefix, projectArg, prefix)
	default:
		return fmt.Sprintf("%sproject_id IS NULL AND %sagent_id IS NULL", prefix, prefix)
	}
}

func (s *DashboardStore) checkScopeParents(
	ctx context.Context,
	projectID, agentID *string,
	write bool,
) (bool, error) {
	hasPrivate := false
	if projectID != nil && strings.TrimSpace(*projectID) != "" {
		project, err := s.scope.projectAccess(ctx, s.q, *projectID, write, false)
		if err != nil {
			if errors.Is(err, ErrWorkProjectNotFound) {
				return false, ErrWidgetParentNotFound
			}
			return false, err
		}
		if project.Visibility == "private" {
			hasPrivate = true
		}
	}
	if agentID != nil && strings.TrimSpace(*agentID) != "" {
		var visibility sql.NullString
		var userID string
		var workspaceID sql.NullString
		var err error
		if s.scope.workspaceID != "" {
			err = s.q.QueryRowContext(ctx, `
				SELECT visibility, user_id, workspace_id FROM agents
				WHERE id = $1 AND workspace_id = $2
					AND is_deleted IS NOT TRUE AND deleted_at IS NULL
				LIMIT 1`, *agentID, s.scope.workspaceID,
			).Scan(&visibility, &userID, &workspaceID)
		} else {
			err = s.q.QueryRowContext(ctx, `
				SELECT visibility, user_id, workspace_id FROM agents
				WHERE id = $1 AND workspace_id IS NULL AND user_id = $2
					AND is_deleted IS NOT TRUE AND deleted_at IS NULL
				LIMIT 1`, *agentID, s.scope.userID,
			).Scan(&visibility, &userID, &workspaceID)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrWidgetParentNotFound
		}
		if err != nil {
			return false, mapDBError("resolve widget agent", ctx, err)
		}
		if visibility.Valid && visibility.String != "public" && userID != s.scope.userID {
			return false, ErrWidgetParentNotFound
		}
		if visibility.Valid && visibility.String == "private" {
			hasPrivate = true
		}
	}
	return hasPrivate, nil
}

func validateDashboardMetadata(title string, description *string) error {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > dashboardTitleMaxLength {
		return fmt.Errorf("%w: title must be 1-%d characters", ErrDashboardInvalid, dashboardTitleMaxLength)
	}
	if description != nil && len([]rune(*description)) > dashboardDescriptionMaxLength {
		return fmt.Errorf(
			"%w: description must be at most %d characters",
			ErrDashboardInvalid, dashboardDescriptionMaxLength,
		)
	}
	return nil
}

const dashboardColumns = `id::text, user_id, workspace_id, project_id, agent_id,
	title, description, sort_order, visibility, created_at, updated_at`

func scanDashboard(row rowScanner) (*DashboardRecord, error) {
	var (
		rec                    DashboardRecord
		workspaceID, projectID sql.NullString
		agentID, description   sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &projectID, &agentID,
		&rec.Title, &description, &rec.SortOrder, &rec.Visibility,
		&rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ProjectID = nullableString(projectID)
	rec.AgentID = nullableString(agentID)
	rec.Description = nullableString(description)
	return &rec, nil
}

// CreateDashboard inserts one board.
func (s *DashboardStore) CreateDashboard(
	ctx context.Context,
	input DashboardCreateRecord,
) (*DashboardRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if err := validateDashboardMetadata(input.Title, input.Description); err != nil {
		return nil, err
	}
	hasPrivate, err := s.checkScopeParents(ctx, input.ProjectID, input.AgentID, true)
	if err != nil {
		return nil, err
	}
	visibility := strings.TrimSpace(input.Visibility)
	if visibility == "" {
		visibility = "public"
	}
	if hasPrivate {
		visibility = "private"
	}
	now := s.now()
	var rec DashboardRecord
	var workspaceID, projectID, agentID, description sql.NullString
	err = s.q.QueryRowContext(ctx, `
		INSERT INTO dashboards (
			user_id, workspace_id, project_id, agent_id, title, description,
			visibility, created_at, updated_at, accessed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $8)
		RETURNING `+dashboardColumns,
		s.scope.userID, nullableWorkspaceArg(s.scope.workspaceID),
		nullableStringArg(input.ProjectID), nullableStringArg(input.AgentID),
		strings.TrimSpace(input.Title), nullableStringArg(input.Description),
		visibility, now,
	).Scan(
		&rec.ID, &rec.UserID, &workspaceID, &projectID,
		&agentID, &rec.Title, &description, &rec.SortOrder,
		&rec.Visibility, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError("create dashboard", ctx, err)
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ProjectID = nullableString(projectID)
	rec.AgentID = nullableString(agentID)
	rec.Description = nullableString(description)
	return &rec, nil
}

// FindDashboard returns a readable board.
func (s *DashboardStore) FindDashboard(
	ctx context.Context,
	id string,
) (*DashboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "d")
	idArg := b.bind(id)
	rec, err := scanDashboard(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM dashboards d WHERE d.id = %s::uuid AND %s LIMIT 1`,
		dashboardColumns, idArg, readable), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find dashboard", ctx, err)
	}
	return rec, nil
}

// ListDashboards returns boards offered at the conversation's level.
func (s *DashboardStore) ListDashboards(
	ctx context.Context,
	projectID string,
	agentID string,
) ([]DashboardRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "d")
	projectID = strings.TrimSpace(projectID)
	var levelSQL string
	if s.scope.workspaceID != "" {
		if projectID == "" {
			return []DashboardRecord{}, nil
		}
		projectArg := b.bind(projectID)
		levelSQL = fmt.Sprintf("d.project_id = %s", projectArg)
	} else {
		home := "(d.project_id IS NULL AND d.agent_id IS NULL)"
		if projectID == "" {
			levelSQL = home
		} else {
			projectArg := b.bind(projectID)
			levelSQL = fmt.Sprintf("(d.project_id = %s OR %s)", projectArg, home)
		}
	}
	_ = agentID
	userArg := b.bind(s.scope.userID)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM dashboards d
		WHERE %s AND %s AND d.user_id = %s
		ORDER BY d.sort_order ASC, d.created_at ASC`,
		dashboardColumns, readable, levelSQL, userArg), b.args...)
	if err != nil {
		return nil, mapDBError("list dashboards", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]DashboardRecord, 0)
	for rows.Next() {
		rec, scanErr := scanDashboard(rows)
		if scanErr != nil {
			return nil, mapDBError("scan dashboard", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate dashboards", ctx, err)
	}
	return records, nil
}

// UpdateDashboard patches a board the caller created.
func (s *DashboardStore) UpdateDashboard(
	ctx context.Context,
	id string,
	patch DashboardNamePatch,
) (*DashboardRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(id)); err != nil {
		return nil, ErrDashboardNotFound
	}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" || len([]rune(title)) > dashboardTitleMaxLength {
			return nil, fmt.Errorf("%w: title must be 1-%d characters", ErrDashboardInvalid, dashboardTitleMaxLength)
		}
		patch.Title = &title
	}
	if patch.Description != nil && len([]rune(*patch.Description)) > dashboardDescriptionMaxLength {
		return nil, fmt.Errorf(
			"%w: description must be at most %d characters",
			ErrDashboardInvalid, dashboardDescriptionMaxLength,
		)
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "d")
	idArg := b.bind(id)
	userArg := b.bind(s.scope.userID)
	nowArg := b.bind(s.now())
	titleArg := b.bind(nullableStringArg(patch.Title))
	clearArg := b.bind(patch.ClearDescription)
	var description any
	if !patch.ClearDescription {
		description = nullableStringArg(patch.Description)
	}
	descriptionArg := b.bind(description)
	var rec DashboardRecord
	var (
		workspaceID, projectID, agentID, desc sql.NullString
	)
	err := s.q.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE dashboards d
		SET title = COALESCE(%s, d.title),
			description = CASE WHEN %s::boolean THEN NULL
				ELSE COALESCE(%s, d.description) END,
			updated_at = %s, accessed_at = %s
		WHERE d.id = %s::uuid AND d.user_id = %s AND %s
		RETURNING d.id::text, d.user_id, d.workspace_id, d.project_id,
			d.agent_id, d.title, d.description, d.sort_order, d.visibility,
			d.created_at, d.updated_at`,
		titleArg, clearArg, descriptionArg, nowArg, nowArg,
		idArg, userArg, readable), b.args...,
	).Scan(
		&rec.ID, &rec.UserID, &workspaceID, &projectID, &agentID,
		&rec.Title, &desc, &rec.SortOrder, &rec.Visibility,
		&rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDashboardNotFound
	}
	if err != nil {
		return nil, mapDBError("update dashboard", ctx, err)
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ProjectID = nullableString(projectID)
	rec.AgentID = nullableString(agentID)
	rec.Description = nullableString(desc)
	return &rec, nil
}

// ListDashboardItems returns readable placed widgets in display order.
func (s *DashboardStore) ListDashboardItems(
	ctx context.Context,
	dashboardID string,
) ([]DashboardItemWidgetRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(dashboardID)); err != nil {
		return []DashboardItemWidgetRecord{}, nil
	}
	b := &workSQLBuilder{}
	widgetReadable := s.readableSQL(b, "w")
	dashboardReadable := s.readableSQL(b, "d")
	dashboardArg := b.bind(dashboardID)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`
		SELECT di.id::text, w.id::text, w.title
		FROM dashboard_items di
		INNER JOIN dashboards d ON d.id = di.dashboard_id
		INNER JOIN widgets w ON w.id = di.widget_id
		WHERE di.dashboard_id = %s::uuid AND %s AND %s
		ORDER BY di.sort_order ASC, di.created_at ASC`,
		dashboardArg, widgetReadable, dashboardReadable), b.args...)
	if err != nil {
		return nil, mapDBError("list dashboard items", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]DashboardItemWidgetRecord, 0)
	for rows.Next() {
		var item DashboardItemWidgetRecord
		if scanErr := rows.Scan(&item.ItemID, &item.WidgetID, &item.Title); scanErr != nil {
			return nil, mapDBError("scan dashboard item", ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate dashboard items", ctx, err)
	}
	return items, nil
}

// AddDashboardItem places (or moves) a widget on a board the caller manages.
func (s *DashboardStore) AddDashboardItem(
	ctx context.Context,
	dashboardID, widgetID string,
) (*DashboardItemWidgetRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(dashboardID)); err != nil {
		return nil, ErrDashboardNotFound
	}
	if _, err := uuid.Parse(strings.TrimSpace(widgetID)); err != nil {
		return nil, ErrWidgetNotFound
	}
	b := &workSQLBuilder{}
	readableBoard := s.readableSQL(b, "d")
	userArg := b.bind(s.scope.userID)
	boardArg := b.bind(dashboardID)
	var boardWorkspace sql.NullString
	err := s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT d.workspace_id FROM dashboards d
		WHERE d.id = %s::uuid AND d.user_id = %s AND %s LIMIT 1`,
		boardArg, userArg, readableBoard), b.args...,
	).Scan(&boardWorkspace)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDashboardNotFound
	}
	if err != nil {
		return nil, mapDBError("load dashboard for item", ctx, err)
	}
	widget, err := s.FindWidget(ctx, widgetID)
	if err != nil {
		return nil, err
	}
	if widget == nil {
		return nil, ErrWidgetNotFound
	}
	boardWS := nullableString(boardWorkspace)
	if boardWS == nil && widget.WorkspaceID != nil ||
		boardWS != nil && (widget.WorkspaceID == nil || *widget.WorkspaceID != *boardWS) {
		return nil, ErrWidgetScopeMismatch
	}
	var existingID sql.NullString
	err = s.q.QueryRowContext(ctx, `
		SELECT id::text FROM dashboard_items
		WHERE dashboard_id = $1::uuid AND widget_id = $2::uuid LIMIT 1`,
		dashboardID, widgetID).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("find dashboard item", ctx, err)
	}
	if existingID.Valid {
		now := s.now()
		if _, err := s.q.ExecContext(ctx, `
			UPDATE dashboard_items SET updated_at = $1, accessed_at = $1
			WHERE id = $2::uuid`, now, existingID.String); err != nil {
			return nil, mapDBError("touch dashboard item", ctx, err)
		}
		return &DashboardItemWidgetRecord{
			ItemID: existingID.String, WidgetID: widget.ID, Title: widget.Title,
		}, nil
	}
	var count int
	if err := s.q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM dashboard_items WHERE dashboard_id = $1::uuid`,
		dashboardID).Scan(&count); err != nil {
		return nil, mapDBError("count dashboard items", ctx, err)
	}
	if count >= dashboardMaxItems {
		return nil, ErrDashboardItemLimit
	}
	var maxOrder sql.NullInt64
	if err := s.q.QueryRowContext(ctx, `
		SELECT MAX(sort_order) FROM dashboard_items WHERE dashboard_id = $1::uuid`,
		dashboardID).Scan(&maxOrder); err != nil {
		return nil, mapDBError("read dashboard item order", ctx, err)
	}
	nextOrder := 0
	if maxOrder.Valid {
		nextOrder = int(maxOrder.Int64) + 1
	}
	now := s.now()
	var itemID string
	err = s.q.QueryRowContext(ctx, `
		INSERT INTO dashboard_items (
			dashboard_id, widget_id, user_id, workspace_id, sort_order,
			created_at, updated_at, accessed_at
		) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $6, $6)
		RETURNING id::text`,
		dashboardID, widgetID, s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID), nextOrder, now,
	).Scan(&itemID)
	if err != nil {
		if isUniqueViolationError(err) {
			return nil, mapDBError("insert dashboard item", ctx, err)
		}
		return nil, mapDBError("insert dashboard item", ctx, err)
	}
	return &DashboardItemWidgetRecord{
		ItemID: itemID, WidgetID: widget.ID, Title: widget.Title,
	}, nil
}

const widgetColumns = `id::text, user_id, workspace_id, project_id, agent_id,
	title, description, published_version_id::text, draft_version_id::text,
	schedule_pattern, schedule_timezone, last_run_id::text, last_run_at,
	last_run_status, visibility, created_at, updated_at`

func scanWidget(row rowScanner) (*WidgetRecord, error) {
	var (
		rec                                                     WidgetRecord
		workspaceID, projectID, agentID, description            sql.NullString
		publishedID, draftID, schedulePattern, scheduleTimezone sql.NullString
		lastRunID, lastRunStatus                                sql.NullString
		lastRunAt                                               sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &projectID, &agentID,
		&rec.Title, &description, &publishedID, &draftID,
		&schedulePattern, &scheduleTimezone, &lastRunID, &lastRunAt,
		&lastRunStatus, &rec.Visibility, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ProjectID = nullableString(projectID)
	rec.AgentID = nullableString(agentID)
	rec.Description = nullableString(description)
	rec.PublishedVersionID = nullableString(publishedID)
	rec.DraftVersionID = nullableString(draftID)
	rec.SchedulePattern = nullableString(schedulePattern)
	rec.ScheduleTimezone = nullableString(scheduleTimezone)
	rec.LastRunID = nullableString(lastRunID)
	rec.LastRunAt = nullableTime(lastRunAt)
	rec.LastRunStatus = nullableString(lastRunStatus)
	return &rec, nil
}

// CreateWidget inserts a widget at the caller's conversation level.
func (s *DashboardStore) CreateWidget(
	ctx context.Context,
	input WidgetCreateRecord,
) (*WidgetRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if err := validateDashboardMetadata(input.Title, input.Description); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrWidgetInvalid, err)
	}
	hasPrivate, err := s.checkScopeParents(ctx, input.ProjectID, input.AgentID, true)
	if err != nil {
		return nil, err
	}
	visibility := strings.TrimSpace(input.Visibility)
	if visibility == "" {
		visibility = "public"
	}
	if hasPrivate {
		visibility = "private"
	}
	now := s.now()
	row := s.q.QueryRowContext(ctx, `
		INSERT INTO widgets (
			user_id, workspace_id, project_id, agent_id, title, description,
			visibility, created_at, updated_at, accessed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $8)
		RETURNING `+widgetColumns,
		s.scope.userID, nullableWorkspaceArg(s.scope.workspaceID),
		nullableStringArg(input.ProjectID), nullableStringArg(input.AgentID),
		strings.TrimSpace(input.Title), nullableStringArg(input.Description),
		visibility, now,
	)
	rec, err := scanWidget(row)
	if err != nil {
		return nil, mapDBError("create widget", ctx, err)
	}
	return rec, nil
}

// FindWidget returns a readable widget, or nil.
func (s *DashboardStore) FindWidget(
	ctx context.Context,
	id string,
) (*WidgetRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "w")
	idArg := b.bind(id)
	rec, err := scanWidget(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM widgets w WHERE w.id = %s::uuid AND %s LIMIT 1`,
		widgetColumns, idArg, readable), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find widget", ctx, err)
	}
	return rec, nil
}

// FindScopedWidget returns a readable widget at the exact supplied level.
func (s *DashboardStore) FindScopedWidget(
	ctx context.Context,
	id, agentID, projectID string,
) (*WidgetRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(id)); err != nil {
		return nil, nil
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "w")
	level := s.directLevelSQL(b, "w", agentID, projectID)
	idArg := b.bind(id)
	rec, err := scanWidget(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM widgets w
		WHERE w.id = %s::uuid AND %s AND %s LIMIT 1`,
		widgetColumns, idArg, readable, level), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find scoped widget", ctx, err)
	}
	return rec, nil
}

// ListWidgets returns readable widgets at the conversation's direct level.
func (s *DashboardStore) ListWidgets(
	ctx context.Context,
	agentID, projectID string,
) ([]WidgetRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "w")
	level := s.directLevelSQL(b, "w", agentID, projectID)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM widgets w
		WHERE %s AND %s
		ORDER BY w.updated_at DESC, w.id DESC`, widgetColumns, readable, level),
		b.args...)
	if err != nil {
		return nil, mapDBError("list widgets", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]WidgetRecord, 0)
	for rows.Next() {
		rec, scanErr := scanWidget(rows)
		if scanErr != nil {
			return nil, mapDBError("scan widget", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate widgets", ctx, err)
	}
	return records, nil
}

// UpdateWidget patches a widget the caller created.
func (s *DashboardStore) UpdateWidget(
	ctx context.Context,
	id string,
	patch WidgetNamePatch,
) (*WidgetRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(id)); err != nil {
		return nil, ErrWidgetNotFound
	}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" || len([]rune(title)) > dashboardTitleMaxLength {
			return nil, fmt.Errorf("%w: title must be 1-%d characters", ErrWidgetInvalid, dashboardTitleMaxLength)
		}
		patch.Title = &title
	}
	if patch.Description != nil && len([]rune(*patch.Description)) > dashboardDescriptionMaxLength {
		return nil, fmt.Errorf(
			"%w: description must be at most %d characters",
			ErrWidgetInvalid, dashboardDescriptionMaxLength,
		)
	}
	b := &workSQLBuilder{}
	readable := s.readableSQL(b, "w")
	idArg := b.bind(id)
	userArg := b.bind(s.scope.userID)
	nowArg := b.bind(s.now())
	titleArg := b.bind(nullableStringArg(patch.Title))
	clearArg := b.bind(patch.ClearDescription)
	var description any
	if !patch.ClearDescription {
		description = nullableStringArg(patch.Description)
	}
	descriptionArg := b.bind(description)
	rec, err := scanWidget(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE widgets w
		SET title = COALESCE(%s, w.title),
			description = CASE WHEN %s::boolean THEN NULL
				ELSE COALESCE(%s, w.description) END,
			updated_at = %s, accessed_at = %s
		WHERE w.id = %s::uuid AND w.user_id = %s AND %s
		RETURNING %s`,
		titleArg, clearArg, descriptionArg, nowArg, nowArg,
		idArg, userArg, readable, widgetColumns), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWidgetNotFound
	}
	if err != nil {
		return nil, mapDBError("update widget", ctx, err)
	}
	return rec, nil
}
