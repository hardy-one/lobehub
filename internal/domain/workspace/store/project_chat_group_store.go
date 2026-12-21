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

const projectChatGroupColumns = `id::text, project_id, chat_group_id,
	added_by_user_id, workspace_id, role, responsibility, enabled, sort_order,
	accessed_at, created_at, updated_at`

const projectChatGroupColumnsAliased = `pcg.id::text, pcg.project_id,
	pcg.chat_group_id, pcg.added_by_user_id, pcg.workspace_id, pcg.role,
	pcg.responsibility, pcg.enabled, pcg.sort_order, pcg.accessed_at,
	pcg.created_at, pcg.updated_at`

// ProjectChatGroupRecord mirrors one row of public.project_chat_groups.
type ProjectChatGroupRecord struct {
	ID             string
	ProjectID      string
	ChatGroupID    string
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

// AddProjectChatGroupInput is the payload accepted by
// ProjectChatGroupStore.Add.
type AddProjectChatGroupInput struct {
	ID             string
	ProjectID      string
	ChatGroupID    string
	Role           *string
	Responsibility *string
	Enabled        *bool
	SortOrder      *int32
}

// UpdateProjectChatGroupInput patches an existing project chat group binding.
type UpdateProjectChatGroupInput struct {
	Enabled        Optional[bool]
	Role           Optional[*string]
	Responsibility Optional[*string]
	SortOrder      Optional[int32]
}

// ListProjectChatGroupsParams controls binding filtering, search and
// pagination.
type ListProjectChatGroupsParams struct {
	Enabled *bool
	Role    *string
	Search  string
	Limit   int32
	Offset  int32
}

// ProjectChatGroupStore is the PostgreSQL store for
// public.project_chat_groups.
type ProjectChatGroupStore struct {
	db    *sql.DB
	scope projectOpsScope
	now   func() time.Time
}

// NewProjectChatGroupStore creates a per-request project chat group binding
// store. A nil db is accepted; every operation then returns ErrNilDB.
func NewProjectChatGroupStore(
	db *sql.DB,
	opts ProjectOpsStoreOptions,
) *ProjectChatGroupStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ProjectChatGroupStore{
		db:    db,
		scope: newProjectOpsScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *ProjectChatGroupStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func scanProjectChatGroup(row rowScanner) (*ProjectChatGroupRecord, error) {
	var (
		record         ProjectChatGroupRecord
		addedByUserID  sql.NullString
		workspaceID    sql.NullString
		role           sql.NullString
		responsibility sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&record.ProjectID,
		&record.ChatGroupID,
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

func (s *ProjectChatGroupStore) visibleChatGroupCondition() string {
	if s.scope.workspaceID != "" {
		return `cg.workspace_id = $2
			AND (COALESCE(cg.visibility, 'public') <> 'private' OR cg.user_id = $3)
			AND cg.deleted_at IS NULL
			AND cg.is_deleted IS NOT TRUE`
	}
	return `cg.workspace_id IS NULL
		AND cg.user_id = $3
		AND cg.deleted_at IS NULL
		AND cg.is_deleted IS NOT TRUE`
}

// List returns visible bindings of one visible project ordered by sort_order,
// created_at and id.
func (s *ProjectChatGroupStore) List(
	ctx context.Context,
	projectID string,
	params ListProjectChatGroupsParams,
) ([]ProjectChatGroupRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list project chat groups", ctx); err != nil {
		return nil, 0, err
	}
	limit, err := validateProjectWorkPage(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, 0, mapProjectOpsError("authorize list project chat groups", ctx, err)
	}
	args := []any{
		project.ID,
		nullableStringArg(project.WorkspaceID),
		s.scope.userID,
	}
	where := fmt.Sprintf(
		"pcg.project_id = $1 AND pcg.workspace_id IS NOT DISTINCT FROM $2 AND %s",
		s.visibleChatGroupCondition(),
	)
	if params.Enabled != nil {
		args = append(args, *params.Enabled)
		where += fmt.Sprintf(" AND pcg.enabled = $%d", len(args))
	}
	if params.Role != nil {
		role := strings.TrimSpace(*params.Role)
		if role == "" {
			where += " AND pcg.role IS NULL"
		} else {
			args = append(args, role)
			where += fmt.Sprintf(" AND pcg.role = $%d", len(args))
		}
	}
	if search := strings.TrimSpace(params.Search); search != "" {
		args = append(args, "%"+escapeLikePattern(search)+"%")
		patternIndex := len(args)
		where += fmt.Sprintf(` AND (
			COALESCE(pcg.role, '') ILIKE $%[1]d ESCAPE '\'
			OR COALESCE(pcg.responsibility, '') ILIKE $%[1]d ESCAPE '\'
			OR COALESCE(cg.title, '') ILIKE $%[1]d ESCAPE '\'
		)`, patternIndex)
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*)
		FROM project_chat_groups pcg
		INNER JOIN chat_groups cg ON cg.id = pcg.chat_group_id
		WHERE %s`, where), args...,
	).Scan(&total); err != nil {
		return nil, 0, mapProjectOpsError("count project chat groups", ctx, err)
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	args = append(args, limit, params.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_chat_groups pcg
		INNER JOIN chat_groups cg ON cg.id = pcg.chat_group_id
		WHERE %s
		ORDER BY pcg.sort_order ASC, pcg.created_at ASC, pcg.id ASC
		LIMIT $%d OFFSET $%d`,
		projectChatGroupColumnsAliased, where, limitArg, offsetArg), args...)
	if err != nil {
		return nil, 0, mapProjectOpsError("list project chat groups", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]ProjectChatGroupRecord, 0)
	for rows.Next() {
		item, scanErr := scanProjectChatGroup(rows)
		if scanErr != nil {
			return nil, 0, mapProjectOpsError("scan project chat group", ctx, scanErr)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapProjectOpsError("iterate project chat groups", ctx, err)
	}
	return items, total, nil
}

// Get returns one visible project chat group binding.
func (s *ProjectChatGroupStore) Get(
	ctx context.Context,
	projectID string,
	chatGroupID string,
) (*ProjectChatGroupRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("get project chat group", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	chatGroupID = strings.TrimSpace(chatGroupID)
	if projectID == "" || chatGroupID == "" {
		return nil, fmt.Errorf("%w: project id and chat group id are required", ErrInvalidInput)
	}
	project, _, _, err := s.scope.requireReadableProject(ctx, s.db, projectID, false)
	if err != nil {
		return nil, mapProjectOpsError("authorize get project chat group", ctx, err)
	}
	record, err := scanProjectChatGroup(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM project_chat_groups pcg
		INNER JOIN chat_groups cg ON cg.id = pcg.chat_group_id
		WHERE pcg.project_id = $1 AND pcg.chat_group_id = $4
			AND pcg.workspace_id IS NOT DISTINCT FROM $2
			AND %s
		LIMIT 1`, projectChatGroupColumnsAliased, s.visibleChatGroupCondition()),
		project.ID, nullableStringArg(project.WorkspaceID), s.scope.userID, chatGroupID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectChatGroupNotFound
	}
	if err != nil {
		return nil, mapProjectOpsError("get project chat group", ctx, err)
	}
	return record, nil
}

// Add upserts one visible chat group into a manageable project, preserving the
// original binding id, creator, workspace and created_at on conflict.
func (s *ProjectChatGroupStore) Add(
	ctx context.Context,
	input AddProjectChatGroupInput,
) (*ProjectChatGroupRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("add project chat group", ctx); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(input.ProjectID)
	chatGroupID := strings.TrimSpace(input.ChatGroupID)
	if projectID == "" || chatGroupID == "" {
		return nil, fmt.Errorf("%w: project id and chat group id are required", ErrInvalidInput)
	}
	id, err := validateUUIDArg("project chat group id", input.ID)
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
		return nil, mapProjectOpsError("begin add project chat group transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireManageableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize add project chat group", ctx, err)
	}
	chatGroup, err := s.scope.visibleChatGroup(ctx, tx, chatGroupID)
	if err != nil {
		return nil, mapProjectOpsError("load chat group for project", ctx, err)
	}
	if chatGroup == nil {
		return nil, ErrProjectChatGroupChatGroupNotFound
	}
	if project.WorkspaceID != nil && project.Visibility == "public" &&
		chatGroup.Visibility != "public" {
		return nil, ErrProjectChatGroupSharedResource
	}

	now := s.now()
	record, err := scanProjectChatGroup(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO project_chat_groups (
			id, project_id, chat_group_id, added_by_user_id, workspace_id, role,
			responsibility, enabled, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $10)
		ON CONFLICT (project_id, chat_group_id) DO UPDATE
		SET enabled = EXCLUDED.enabled,
			responsibility = EXCLUDED.responsibility,
			role = EXCLUDED.role,
			sort_order = EXCLUDED.sort_order,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, projectChatGroupColumns),
		id,
		project.ID,
		chatGroupID,
		s.scope.userID,
		nullableStringArg(project.WorkspaceID),
		nullableStringArg(role),
		nullableStringArg(responsibility),
		enabled,
		sortOrder,
		now,
	))
	if err != nil {
		return nil, mapProjectOpsError("add project chat group", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit add project chat group", ctx, err)
	}
	return record, nil
}

// Update patches one existing project chat group binding.
func (s *ProjectChatGroupStore) Update(
	ctx context.Context,
	projectID string,
	chatGroupID string,
	patch UpdateProjectChatGroupInput,
) (*ProjectChatGroupRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update project chat group", ctx); err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	chatGroupID = strings.TrimSpace(chatGroupID)
	if projectID == "" || chatGroupID == "" {
		return nil, fmt.Errorf("%w: project id and chat group id are required", ErrInvalidInput)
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
		return nil, mapProjectOpsError("begin update project chat group transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireManageableProject(ctx, tx, projectID, true)
	if err != nil {
		return nil, mapProjectOpsError("authorize update project chat group", ctx, err)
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
	args = append(args, project.ID, chatGroupID, nullableStringArg(project.WorkspaceID))
	where := fmt.Sprintf(
		"project_id = $%d AND chat_group_id = $%d AND workspace_id IS NOT DISTINCT FROM $%d",
		len(args)-2, len(args)-1, len(args),
	)
	record, err := scanProjectChatGroup(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE project_chat_groups SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), where, projectChatGroupColumns), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProjectChatGroupNotFound
		}
		return nil, mapProjectOpsError("update project chat group", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapProjectOpsError("commit update project chat group", ctx, err)
	}
	return record, nil
}

// Remove deletes one project chat group binding without touching the chat
// group row.
func (s *ProjectChatGroupStore) Remove(
	ctx context.Context,
	projectID string,
	chatGroupID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("remove project chat group", ctx); err != nil {
		return false, err
	}
	projectID = strings.TrimSpace(projectID)
	chatGroupID = strings.TrimSpace(chatGroupID)
	if projectID == "" || chatGroupID == "" {
		return false, fmt.Errorf("%w: project id and chat group id are required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapProjectOpsError("begin remove project chat group transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	project, _, err := s.scope.requireManageableProject(ctx, tx, projectID, true)
	if err != nil {
		return false, mapProjectOpsError("authorize remove project chat group", ctx, err)
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM project_chat_groups
		WHERE project_id = $1 AND chat_group_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3`,
		project.ID, chatGroupID, nullableStringArg(project.WorkspaceID),
	)
	if err != nil {
		return false, mapProjectOpsError("remove project chat group", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapProjectOpsError("remove project chat group rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapProjectOpsError("commit remove project chat group", ctx, err)
	}
	return affected > 0, nil
}
