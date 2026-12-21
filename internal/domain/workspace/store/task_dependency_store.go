package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

const taskDependencyColumns = `id, task_id, depends_on_id, user_id, workspace_id,
	type, condition, visibility, created_at`

const taskExternalLinkColumns = `id, task_id, user_id, workspace_id, provider,
	external_id, external_identifier, external_url, external_container_id,
	external_updated_at, synced_hash, last_synced_at, metadata, accessed_at,
	created_at, updated_at`

// TaskDependencyRecord mirrors one public.task_dependencies row.
type TaskDependencyRecord struct {
	ID          string
	TaskID      string
	DependsOnID string
	UserID      string
	WorkspaceID *string
	Type        string
	Condition   any
	Visibility  string
	CreatedAt   time.Time
}

// AddTaskDependencyInput is the payload accepted by AddDependency.
type AddTaskDependencyInput struct {
	TaskID      string
	DependsOnID string
	Type        string
	Condition   any
}

// TaskExternalLinkRecord mirrors one public.task_external_links row.
type TaskExternalLinkRecord struct {
	ID                  string
	TaskID              string
	UserID              string
	WorkspaceID         *string
	Provider            string
	ExternalID          string
	ExternalIdentifier  string
	ExternalURL         string
	ExternalContainerID *string
	ExternalUpdatedAt   *time.Time
	SyncedHash          string
	LastSyncedAt        time.Time
	Metadata            map[string]any
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// CreateTaskExternalLinkInput is the payload accepted by CreateExternalLink.
type CreateTaskExternalLinkInput struct {
	TaskID              string
	Provider            string
	ExternalID          string
	ExternalIdentifier  string
	ExternalURL         string
	ExternalContainerID *string
	ExternalUpdatedAt   *time.Time
	SyncedHash          string
	Metadata            map[string]any
}

// TaskExternalLinkUpdate is the partial patch accepted by UpdateExternalLink.
type TaskExternalLinkUpdate struct {
	ExternalIdentifier  Optional[*string]
	ExternalURL         Optional[*string]
	ExternalContainerID Optional[*string]
	SyncedHash          Optional[*string]
	ExternalUpdatedAt   Optional[*time.Time]
	Metadata            Optional[map[string]any]
}

func scanTaskDependency(row rowScanner) (*TaskDependencyRecord, error) {
	var (
		rec         TaskDependencyRecord
		workspaceID sql.NullString
		condition   []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&rec.DependsOnID,
		&rec.UserID,
		&workspaceID,
		&rec.Type,
		&condition,
		&rec.Visibility,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	value, err := decodeJSONValue(condition)
	if err != nil {
		return nil, err
	}
	rec.Condition = value
	return &rec, nil
}

// ListDependencies returns dependencies of one visible task.
func (s *TaskStore) ListDependencies(
	ctx context.Context,
	taskID string,
) ([]*TaskDependencyRecord, error) {
	if err := s.ready("list task dependencies"); err != nil {
		return nil, err
	}
	if err := contextError("list task dependencies", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownError("authorize list task dependencies", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	if _, err := s.requireTaskReadable(ctx, s.db, taskID); err != nil {
		return nil, mapKnownError("load task for dependencies", ctx, err)
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "d")
	taskExpr := b.bind(strings.TrimSpace(taskID))
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_dependencies d
		WHERE d.task_id = %s AND %s
		ORDER BY d.created_at ASC, d.id ASC`, taskDependencyColumns, taskExpr, scope),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownError("list task dependencies", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TaskDependencyRecord, 0)
	for rows.Next() {
		dep, scanErr := scanTaskDependency(rows)
		if scanErr != nil {
			return nil, mapKnownError("scan task dependency", ctx, scanErr)
		}
		items = append(items, dep)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate task dependencies", ctx, err)
	}
	return items, nil
}

func (s *TaskStore) hasTaskDependencyCycle(
	ctx context.Context,
	tx *sql.Tx,
	taskID string,
	dependsOnID string,
) (bool, error) {
	b := &taskSQLBuilder{}
	startExpr := b.bind(dependsOnID)
	scope1 := s.childScopeSQL(b, "d")
	scope2 := s.childScopeSQL(b, "d2")
	targetExpr := b.bind(taskID)
	var hit int
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		WITH RECURSIVE walk(task_id, depends_on_id) AS (
			SELECT d.task_id, d.depends_on_id
			FROM task_dependencies d
			WHERE d.task_id = %s AND %s
			UNION
			SELECT d2.task_id, d2.depends_on_id
			FROM task_dependencies d2
			INNER JOIN walk w ON d2.task_id = w.depends_on_id
			WHERE %s
		)
		SELECT 1 FROM walk WHERE depends_on_id = %s LIMIT 1`,
		startExpr, scope1, scope2, targetExpr,
	), b.args...).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// AddDependency inserts one dependency edge between two visible tasks in the
// same project, rejecting self edges, duplicates, and cycles.
func (s *TaskStore) AddDependency(
	ctx context.Context,
	input AddTaskDependencyInput,
) (*TaskDependencyRecord, error) {
	if err := s.ready("add task dependency"); err != nil {
		return nil, err
	}
	if err := contextError("add task dependency", ctx); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	dependsOnID := strings.TrimSpace(input.DependsOnID)
	if taskID == "" || dependsOnID == "" {
		return nil, fmt.Errorf("%w: task id and depends_on_id are required", ErrTaskDependencyInvalid)
	}
	if taskID == dependsOnID {
		return nil, fmt.Errorf("%w: a task cannot depend on itself", ErrTaskDependencyInvalid)
	}
	dependencyType := strings.TrimSpace(input.Type)
	if dependencyType == "" {
		dependencyType = "blocks"
	}
	if !core.IsTaskDependencyType(dependencyType) {
		return nil, fmt.Errorf("%w: dependency type must be blocks or relates", ErrTaskDependencyInvalid)
	}
	conditionArg, err := encodeJSONValue(input.Condition)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTaskDependencyInvalid, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add task dependency transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize add task dependency", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}

	firstID, secondID := taskID, dependsOnID
	if secondID < firstID {
		firstID, secondID = secondID, firstID
	}
	firstTask, err := s.lockTaskInScope(ctx, tx, firstID)
	if err != nil {
		return nil, mapKnownError("lock first dependency task", ctx, err)
	}
	secondTask, err := s.lockTaskInScope(ctx, tx, secondID)
	if err != nil {
		return nil, mapKnownError("lock second dependency task", ctx, err)
	}
	task, dependsOn := firstTask, secondTask
	if firstID != taskID {
		task, dependsOn = secondTask, firstTask
	}

	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize dependency source project", ctx, err)
		}
	}
	if dependsOn.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *dependsOn.ProjectID, false); err != nil {
			return nil, mapKnownError("authorize dependency target project", ctx, err)
		}
	}
	if !sameOptionalString(task.ProjectID, dependsOn.ProjectID) {
		return nil, ErrTaskDependencyCrossProject
	}

	var existing int
	err = tx.QueryRowContext(ctx, `
		SELECT 1 FROM task_dependencies
		WHERE task_id = $1 AND depends_on_id = $2
		LIMIT 1`, taskID, dependsOnID).Scan(&existing)
	if err == nil {
		return nil, ErrTaskDependencyConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapKnownError("check duplicate task dependency", ctx, err)
	}

	cycle, err := s.hasTaskDependencyCycle(ctx, tx, taskID, dependsOnID)
	if err != nil {
		return nil, mapKnownError("check task dependency cycle", ctx, err)
	}
	if cycle {
		return nil, ErrTaskDependencyCycle
	}

	now := s.now()
	rec, err := scanTaskDependency(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_dependencies (
			id, task_id, depends_on_id, user_id, workspace_id, type, condition,
			visibility, created_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)
		RETURNING %s`, taskDependencyColumns),
		uuid.NewString(),
		taskID,
		dependsOnID,
		s.userID,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		dependencyType,
		conditionArg,
		task.Visibility,
		now,
	))
	if err != nil {
		return nil, mapKnownError("add task dependency", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add task dependency", ctx, err)
	}
	return rec, nil
}

// RemoveDependency removes one edge between visible tasks and reports whether
// a row was deleted. A missing task returns ErrTaskNotFound.
func (s *TaskStore) RemoveDependency(
	ctx context.Context,
	taskID string,
	dependsOnID string,
) (bool, error) {
	if err := s.ready("remove task dependency"); err != nil {
		return false, err
	}
	if err := contextError("remove task dependency", ctx); err != nil {
		return false, err
	}
	taskID = strings.TrimSpace(taskID)
	dependsOnID = strings.TrimSpace(dependsOnID)
	if taskID == "" || dependsOnID == "" {
		return false, fmt.Errorf("%w: task id and depends_on_id are required", ErrTaskDependencyInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin remove task dependency transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize remove task dependency", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return false, mapKnownError("lock task for dependency removal", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return false, mapKnownError("authorize dependency project", ctx, err)
		}
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "")
	taskExpr := b.bind(taskID)
	depExpr := b.bind(dependsOnID)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM task_dependencies
		WHERE task_id = %s AND depends_on_id = %s AND %s`,
		taskExpr, depExpr, scope), b.args...)
	if err != nil {
		return false, mapKnownError("remove task dependency", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read removed dependency count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit remove task dependency", ctx, err)
	}
	return affected > 0, nil
}

func scanTaskExternalLink(row rowScanner) (*TaskExternalLinkRecord, error) {
	var (
		rec                 TaskExternalLinkRecord
		workspaceID         sql.NullString
		externalContainerID sql.NullString
		externalUpdatedAt   sql.NullTime
		metadataRaw         []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&rec.UserID,
		&workspaceID,
		&rec.Provider,
		&rec.ExternalID,
		&rec.ExternalIdentifier,
		&rec.ExternalURL,
		&externalContainerID,
		&externalUpdatedAt,
		&rec.SyncedHash,
		&rec.LastSyncedAt,
		&metadataRaw,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ExternalContainerID = nullableString(externalContainerID)
	rec.ExternalUpdatedAt = nullableTime(externalUpdatedAt)
	rec.Metadata = metadata
	return &rec, nil
}

func validateExternalLinkURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%w: external url is required", ErrInvalidInput)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%w: external url must be an absolute http(s) url", ErrInvalidInput)
	}
	return nil
}

func validateBoundedExternalField(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%w: %s is required", ErrInvalidInput, field)
	}
	if len([]rune(value)) > 255 {
		return fmt.Errorf("%w: %s must be at most 255 characters", ErrInvalidInput, field)
	}
	return nil
}

func normalizeExternalContainerID(value *string) (*string, error) {
	trimmed := trimOptionalString(value)
	if trimmed != nil && len([]rune(*trimmed)) > 255 {
		return nil, fmt.Errorf("%w: external_container_id must be at most 255 characters", ErrInvalidInput)
	}
	return trimmed, nil
}

// GetExternalLink returns the external link of one visible task, or
// (nil, nil) when none exists.
func (s *TaskStore) GetExternalLink(
	ctx context.Context,
	taskID string,
) (*TaskExternalLinkRecord, error) {
	if err := s.ready("get task external link"); err != nil {
		return nil, err
	}
	if err := contextError("get task external link", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownError("authorize get task external link", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	if _, err := s.requireTaskReadable(ctx, s.db, taskID); err != nil {
		return nil, mapKnownError("load task for external link", ctx, err)
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "")
	taskExpr := b.bind(strings.TrimSpace(taskID))
	rec, err := scanTaskExternalLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_external_links
		WHERE task_id = %s AND %s
		LIMIT 1`, taskExternalLinkColumns, taskExpr, scope), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownError("get task external link", ctx, err)
	}
	return rec, nil
}

// CreateExternalLink creates the single external link allowed for a task.
func (s *TaskStore) CreateExternalLink(
	ctx context.Context,
	input CreateTaskExternalLinkInput,
) (*TaskExternalLinkRecord, error) {
	if err := s.ready("create task external link"); err != nil {
		return nil, err
	}
	if err := contextError("create task external link", ctx); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	provider := strings.TrimSpace(input.Provider)
	if provider == "" {
		return nil, fmt.Errorf("%w: external link provider is required", ErrInvalidInput)
	}
	externalID := strings.TrimSpace(input.ExternalID)
	if err := validateBoundedExternalField("external_id", externalID); err != nil {
		return nil, err
	}
	externalIdentifier := strings.TrimSpace(input.ExternalIdentifier)
	if err := validateBoundedExternalField("external_identifier", externalIdentifier); err != nil {
		return nil, err
	}
	externalURL := strings.TrimSpace(input.ExternalURL)
	if err := validateExternalLinkURL(externalURL); err != nil {
		return nil, err
	}
	containerID, err := normalizeExternalContainerID(input.ExternalContainerID)
	if err != nil {
		return nil, err
	}
	syncedHash := strings.TrimSpace(input.SyncedHash)
	if syncedHash == "" {
		return nil, fmt.Errorf("%w: synced_hash is required", ErrInvalidInput)
	}
	metadata, err := encodeJSONObject(input.Metadata)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create task external link transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize create task external link", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return nil, mapKnownError("lock task for external link", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project for external link", ctx, err)
		}
	}

	now := s.now()
	rec, err := scanTaskExternalLink(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_external_links (
			id, task_id, user_id, workspace_id, provider, external_id,
			external_identifier, external_url, external_container_id,
			external_updated_at, synced_hash, last_synced_at, metadata,
			accessed_at, created_at, updated_at
		) VALUES (
			$1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
			$13::jsonb, $12, $12, $12
		)
		RETURNING %s`, taskExternalLinkColumns),
		uuid.NewString(),
		task.ID,
		s.userID,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		provider,
		externalID,
		externalIdentifier,
		externalURL,
		nullableStringArg(containerID),
		nullableTimeArg(input.ExternalUpdatedAt),
		syncedHash,
		now,
		metadata,
	))
	if err != nil {
		return nil, mapKnownError("create task external link", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create task external link", ctx, err)
	}
	return rec, nil
}

// UpdateExternalLink patches the external link of one visible task.
func (s *TaskStore) UpdateExternalLink(
	ctx context.Context,
	taskID string,
	patch TaskExternalLinkUpdate,
) (*TaskExternalLinkRecord, error) {
	if err := s.ready("update task external link"); err != nil {
		return nil, err
	}
	if err := contextError("update task external link", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if patch.ExternalIdentifier.Set {
		if patch.ExternalIdentifier.Value == nil {
			return nil, fmt.Errorf("%w: external_identifier must not be null", ErrInvalidInput)
		}
		trimmed := strings.TrimSpace(*patch.ExternalIdentifier.Value)
		if err := validateBoundedExternalField("external_identifier", trimmed); err != nil {
			return nil, err
		}
		patch.ExternalIdentifier = SetOptional(&trimmed)
	}
	if patch.ExternalURL.Set {
		if patch.ExternalURL.Value == nil {
			return nil, fmt.Errorf("%w: external_url must not be null", ErrInvalidInput)
		}
		trimmed := strings.TrimSpace(*patch.ExternalURL.Value)
		if err := validateExternalLinkURL(trimmed); err != nil {
			return nil, err
		}
		patch.ExternalURL = SetOptional(&trimmed)
	}
	if patch.ExternalContainerID.Set {
		containerID, err := normalizeExternalContainerID(patch.ExternalContainerID.Value)
		if err != nil {
			return nil, err
		}
		patch.ExternalContainerID = SetOptional(containerID)
	}
	if patch.SyncedHash.Set {
		if patch.SyncedHash.Value == nil || strings.TrimSpace(*patch.SyncedHash.Value) == "" {
			return nil, fmt.Errorf("%w: synced_hash is required", ErrInvalidInput)
		}
		trimmed := strings.TrimSpace(*patch.SyncedHash.Value)
		patch.SyncedHash = SetOptional(&trimmed)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update task external link transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize update task external link", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return nil, mapKnownError("lock task for external link update", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project for external link update", ctx, err)
		}
	}

	now := s.now()
	b := &taskSQLBuilder{}
	sets := []string{
		fmt.Sprintf("last_synced_at = %s", b.bind(now)),
		fmt.Sprintf("updated_at = %s", b.bind(now)),
	}
	if patch.ExternalIdentifier.Set {
		sets = append(sets, fmt.Sprintf("external_identifier = %s", b.bind(*patch.ExternalIdentifier.Value)))
	}
	if patch.ExternalURL.Set {
		sets = append(sets, fmt.Sprintf("external_url = %s", b.bind(*patch.ExternalURL.Value)))
	}
	if patch.ExternalContainerID.Set {
		sets = append(sets, fmt.Sprintf("external_container_id = %s", b.bind(nullableStringArg(patch.ExternalContainerID.Value))))
	}
	if patch.SyncedHash.Set {
		sets = append(sets, fmt.Sprintf("synced_hash = %s", b.bind(*patch.SyncedHash.Value)))
	}
	if patch.ExternalUpdatedAt.Set {
		if patch.ExternalUpdatedAt.Value == nil {
			sets = append(sets, "external_updated_at = NULL")
		} else {
			sets = append(sets, fmt.Sprintf("external_updated_at = %s", b.bind(*patch.ExternalUpdatedAt.Value)))
		}
	}
	if patch.Metadata.Set {
		encoded, encErr := encodeJSONObject(patch.Metadata.Value)
		if encErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, encErr)
		}
		sets = append(sets, fmt.Sprintf("metadata = %s::jsonb", b.bind(encoded)))
	}
	scope := s.childScopeSQL(b, "")
	taskExpr := b.bind(taskID)
	rec, err := scanTaskExternalLink(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE task_external_links SET %s WHERE task_id = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), taskExpr, scope, taskExternalLinkColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskExternalLinkNotFound
	}
	if err != nil {
		return nil, mapKnownError("update task external link", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update task external link", ctx, err)
	}
	return rec, nil
}

// DeleteExternalLink removes the external link of one visible task.
func (s *TaskStore) DeleteExternalLink(ctx context.Context, taskID string) (bool, error) {
	if err := s.ready("delete task external link"); err != nil {
		return false, err
	}
	if err := contextError("delete task external link", ctx); err != nil {
		return false, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return false, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete task external link transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize delete task external link", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return false, mapKnownError("lock task for external link delete", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return false, mapKnownError("authorize task project for external link delete", ctx, err)
		}
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "")
	taskExpr := b.bind(taskID)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM task_external_links WHERE task_id = %s AND %s`, taskExpr, scope,
	), b.args...)
	if err != nil {
		return false, mapKnownError("delete task external link", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read deleted external link count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete task external link", ctx, err)
	}
	return affected > 0, nil
}
