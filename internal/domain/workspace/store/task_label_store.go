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

const taskLabelColumns = `id, user_id, workspace_id, parent_id, is_group,
	name, description, color, sort_order, accessed_at, created_at, updated_at`

// TaskLabelStoreOptions configures a per-request TaskLabelStore.
type TaskLabelStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// TaskLabelRecord mirrors one public.task_labels row. UsageCount is populated
// by List; point reads leave it zero.
type TaskLabelRecord struct {
	ID          string
	UserID      *string
	WorkspaceID *string
	ParentID    *string
	IsGroup     bool
	Name        string
	Description *string
	Color       *string
	SortOrder   int32
	UsageCount  int64
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateTaskLabelInput is the create payload accepted by
// TaskLabelStore.Create.
type CreateTaskLabelInput struct {
	ID          string
	ParentID    *string
	IsGroup     bool
	Name        string
	Description *string
	Color       *string
	SortOrder   int32
}

// TaskLabelUpdate is the partial patch accepted by TaskLabelStore.Update.
type TaskLabelUpdate struct {
	Name        Optional[string]
	Description Optional[*string]
	Color       Optional[*string]
	ParentID    Optional[*string]
	SortOrder   Optional[int32]
}

// TaskLabelStore is the PostgreSQL store for public.task_labels and
// public.task_label_links. It is immutable after construction and safe for
// concurrent use.
type TaskLabelStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTaskLabelStore creates a per-request label store.
func NewTaskLabelStore(db *sql.DB, opts TaskLabelStoreOptions) *TaskLabelStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TaskLabelStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeTaskWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *TaskLabelStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func (s *TaskLabelStore) taskStore() *TaskStore {
	return &TaskStore{
		db:          s.db,
		userID:      s.userID,
		workspaceID: s.workspaceID,
		now:         s.now,
	}
}

func isUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func scanTaskLabel(row rowScanner) (*TaskLabelRecord, error) {
	var (
		rec         TaskLabelRecord
		userID      sql.NullString
		workspaceID sql.NullString
		parentID    sql.NullString
		description sql.NullString
		color       sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&userID,
		&workspaceID,
		&parentID,
		&rec.IsGroup,
		&rec.Name,
		&description,
		&color,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ParentID = nullableString(parentID)
	rec.Description = nullableString(description)
	rec.Color = nullableString(color)
	return &rec, nil
}

func scanTaskLabelWithUsage(row rowScanner) (*TaskLabelRecord, error) {
	var (
		rec         TaskLabelRecord
		userID      sql.NullString
		workspaceID sql.NullString
		parentID    sql.NullString
		description sql.NullString
		color       sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&userID,
		&workspaceID,
		&parentID,
		&rec.IsGroup,
		&rec.Name,
		&description,
		&color,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.UsageCount,
	); err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ParentID = nullableString(parentID)
	rec.Description = nullableString(description)
	rec.Color = nullableString(color)
	return &rec, nil
}

func normalizeLabelColor(color *string) *string {
	if color == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*color)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateTaskLabelInput(
	name string,
	isGroup bool,
	parentID *string,
	color *string,
	sortOrder int32,
) (string, *string, *string, error) {
	trimmedName := strings.TrimSpace(name)
	if !core.IsTaskLabelNameValid(trimmedName) {
		return "", nil, nil, fmt.Errorf("%w: label name is required and at most 64 characters", ErrTaskLabelInvalid)
	}
	parent := trimOptionalString(parentID)
	if isGroup && parent != nil {
		return "", nil, nil, fmt.Errorf("%w: a label group cannot be nested", ErrTaskLabelInvalid)
	}
	if parent != nil && !isUUID(*parent) {
		return "", nil, nil, fmt.Errorf("%w: parent label id must be a uuid", ErrTaskLabelInvalid)
	}
	normalizedColor := normalizeLabelColor(color)
	if normalizedColor != nil && !core.IsTaskLabelColorValid(*normalizedColor) {
		return "", nil, nil, fmt.Errorf("%w: label color must be a hex value", ErrTaskLabelInvalid)
	}
	if sortOrder < 0 {
		return "", nil, nil, fmt.Errorf("%w: label sort order must be non-negative", ErrTaskLabelInvalid)
	}
	return trimmedName, parent, normalizedColor, nil
}

func (s *TaskLabelStore) labelExistsAsGroup(
	ctx context.Context,
	q queryRower,
	labelID string,
) (bool, error) {
	b := &taskSQLBuilder{}
	scope := s.taskStore().labelScopeSQL(b, "")
	idExpr := b.bind(labelID) + "::uuid"
	var isGroup bool
	err := q.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT is_group FROM task_labels WHERE id = %s AND %s LIMIT 1`,
		idExpr, scope,
	), b.args...).Scan(&isGroup)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return isGroup, nil
}

// List returns every label in caller scope with visible non-archived task
// usage counts, ordered by sort_order then case-insensitive name.
func (s *TaskLabelStore) List(ctx context.Context) ([]*TaskLabelRecord, error) {
	if err := s.ready("list task labels"); err != nil {
		return nil, err
	}
	if err := contextError("list task labels", ctx); err != nil {
		return nil, err
	}
	ts := s.taskStore()
	if err := mapKnownError("authorize list task labels", ctx, ts.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	b := &taskSQLBuilder{}
	usageOwnership := ts.taskOwnershipSQL(b, "t")
	scope := ts.labelScopeSQL(b, "l")
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT l.id, l.user_id, l.workspace_id, l.parent_id, l.is_group, l.name,
			l.description, l.color, l.sort_order, l.accessed_at, l.created_at,
			l.updated_at,
			COALESCE((
				SELECT count(*)
				FROM task_label_links ll
				INNER JOIN tasks t ON t.id = ll.task_id
				WHERE ll.label_id = l.id AND t.archived_at IS NULL AND %s
			), 0) AS usage_count
		FROM task_labels l
		WHERE %s
		ORDER BY l.sort_order ASC, lower(l.name) ASC`, usageOwnership, scope),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownError("list task labels", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	labels := make([]*TaskLabelRecord, 0)
	for rows.Next() {
		label, scanErr := scanTaskLabelWithUsage(rows)
		if scanErr != nil {
			return nil, mapKnownError("scan task label", ctx, scanErr)
		}
		labels = append(labels, label)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate task labels", ctx, err)
	}
	return labels, nil
}

// FindByID returns one label in caller scope, or (nil, nil) when absent or
// malformed.
func (s *TaskLabelStore) FindByID(ctx context.Context, id string) (*TaskLabelRecord, error) {
	if err := s.ready("find task label"); err != nil {
		return nil, err
	}
	if err := contextError("find task label", ctx); err != nil {
		return nil, err
	}
	ts := s.taskStore()
	if err := mapKnownError("authorize find task label", ctx, ts.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if !isUUID(id) {
		return nil, nil
	}
	b := &taskSQLBuilder{}
	scope := ts.labelScopeSQL(b, "")
	idExpr := b.bind(id) + "::uuid"
	rec, err := scanTaskLabel(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM task_labels WHERE id = %s AND %s LIMIT 1`,
		taskLabelColumns, idExpr, scope,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownError("find task label", ctx, err)
	}
	return rec, nil
}

// Create inserts one label in caller scope. Duplicate names conflict.
func (s *TaskLabelStore) Create(
	ctx context.Context,
	input CreateTaskLabelInput,
) (*TaskLabelRecord, error) {
	if err := s.ready("create task label"); err != nil {
		return nil, err
	}
	if err := contextError("create task label", ctx); err != nil {
		return nil, err
	}
	name, parentID, color, err := validateTaskLabelInput(
		input.Name, input.IsGroup, input.ParentID, input.Color, input.SortOrder,
	)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = uuid.NewString()
	} else if !isUUID(id) {
		return nil, fmt.Errorf("%w: label id must be a uuid", ErrTaskLabelInvalid)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create task label transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ts := s.taskStore()
	if err := mapKnownError("authorize create task label", ctx, ts.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if parentID != nil {
		isGroup, parentErr := s.labelExistsAsGroup(ctx, tx, *parentID)
		if parentErr != nil {
			return nil, mapKnownError("load parent task label", ctx, parentErr)
		}
		if !isGroup {
			return nil, fmt.Errorf("%w: parent label group does not exist", ErrTaskLabelInvalid)
		}
	}

	now := s.now()
	rec, err := scanTaskLabel(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_labels (
			id, user_id, workspace_id, parent_id, is_group, name, description,
			color, sort_order, accessed_at, created_at, updated_at
		) VALUES (
			$1::uuid, $2, $3, $4::uuid, $5, $6, $7, $8, $9, $10, $10, $10
		)
		RETURNING %s`, taskLabelColumns),
		id,
		s.userID,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		nullableStringArg(parentID),
		input.IsGroup,
		name,
		nullableStringArg(input.Description),
		nullableStringArg(color),
		input.SortOrder,
		now,
	))
	if err != nil {
		return nil, mapKnownError("create task label", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create task label", ctx, err)
	}
	return rec, nil
}

// Update patches one label in caller scope. Parent/color/description are
// tri-state; moving a label into a group that already collides on a task
// returns ErrTaskLabelGroupConflict.
func (s *TaskLabelStore) Update(
	ctx context.Context,
	id string,
	patch TaskLabelUpdate,
) (*TaskLabelRecord, error) {
	if err := s.ready("update task label"); err != nil {
		return nil, err
	}
	if err := contextError("update task label", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if !isUUID(id) {
		return nil, ErrTaskLabelNotFound
	}
	if !patch.Name.Set && !patch.Description.Set && !patch.Color.Set &&
		!patch.ParentID.Set && !patch.SortOrder.Set {
		rec, err := s.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if rec == nil {
			return nil, ErrTaskLabelNotFound
		}
		return rec, nil
	}

	var normalizedName string
	if patch.Name.Set {
		normalizedName = strings.TrimSpace(patch.Name.Value)
		if !core.IsTaskLabelNameValid(normalizedName) {
			return nil, fmt.Errorf("%w: label name is required and at most 64 characters", ErrTaskLabelInvalid)
		}
	}
	if patch.SortOrder.Set && patch.SortOrder.Value < 0 {
		return nil, fmt.Errorf("%w: label sort order must be non-negative", ErrTaskLabelInvalid)
	}
	if patch.ParentID.Set {
		patch.ParentID = SetOptional(trimOptionalString(patch.ParentID.Value))
		if patch.ParentID.Value != nil && !isUUID(*patch.ParentID.Value) {
			return nil, fmt.Errorf("%w: parent label id must be a uuid", ErrTaskLabelInvalid)
		}
	}
	if patch.Color.Set {
		patch.Color = SetOptional(normalizeLabelColor(patch.Color.Value))
		if patch.Color.Value != nil && !core.IsTaskLabelColorValid(*patch.Color.Value) {
			return nil, fmt.Errorf("%w: label color must be a hex value", ErrTaskLabelInvalid)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update task label transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ts := s.taskStore()
	if err := mapKnownError("authorize update task label", ctx, ts.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	lockBuilder := &taskSQLBuilder{}
	lockScope := ts.labelScopeSQL(lockBuilder, "")
	lockID := lockBuilder.bind(id) + "::uuid"
	current, lockErr := scanTaskLabel(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM task_labels WHERE id = %s AND %s LIMIT 1 FOR UPDATE`,
		taskLabelColumns, lockID, lockScope,
	), lockBuilder.args...))
	if errors.Is(lockErr, sql.ErrNoRows) {
		return nil, ErrTaskLabelNotFound
	}
	if lockErr != nil {
		return nil, mapKnownError("lock task label", ctx, lockErr)
	}

	if patch.ParentID.Set && patch.ParentID.Value != nil {
		newParent := *patch.ParentID.Value
		if newParent == current.ID {
			return nil, fmt.Errorf("%w: label cannot be its own parent", ErrTaskLabelInvalid)
		}
		if current.IsGroup {
			return nil, fmt.Errorf("%w: a label group cannot be nested", ErrTaskLabelInvalid)
		}
		isGroup, parentErr := s.labelExistsAsGroup(ctx, tx, newParent)
		if parentErr != nil {
			return nil, mapKnownError("load parent task label", ctx, parentErr)
		}
		if !isGroup {
			return nil, fmt.Errorf("%w: parent label group does not exist", ErrTaskLabelInvalid)
		}
		if !sameOptionalString(current.ParentID, &newParent) {
			var conflict int
			conflictErr := tx.QueryRowContext(ctx, `
				SELECT 1
				FROM task_label_links l1
				INNER JOIN task_label_links l2
					ON l2.task_id = l1.task_id AND l2.label_id <> l1.label_id
				INNER JOIN task_labels sibling
					ON sibling.id = l2.label_id AND sibling.parent_id = $2::uuid
				WHERE l1.label_id = $1::uuid
				LIMIT 1`, id, newParent).Scan(&conflict)
			if conflictErr == nil {
				return nil, ErrTaskLabelGroupConflict
			}
			if !errors.Is(conflictErr, sql.ErrNoRows) {
				return nil, mapKnownError("check task label group conflict", ctx, conflictErr)
			}
		}
	}

	now := s.now()
	b := &taskSQLBuilder{}
	sets := []string{fmt.Sprintf("updated_at = %s", b.bind(now))}
	if patch.Name.Set {
		sets = append(sets, fmt.Sprintf("name = %s", b.bind(normalizedName)))
	}
	if patch.Description.Set {
		sets = append(sets, fmt.Sprintf("description = %s", b.bind(nullableStringArg(patch.Description.Value))))
	}
	if patch.Color.Set {
		sets = append(sets, fmt.Sprintf("color = %s", b.bind(nullableStringArg(patch.Color.Value))))
	}
	if patch.ParentID.Set {
		sets = append(sets, fmt.Sprintf("parent_id = %s::uuid", b.bind(nullableStringArg(patch.ParentID.Value))))
	}
	if patch.SortOrder.Set {
		sets = append(sets, fmt.Sprintf("sort_order = %s", b.bind(patch.SortOrder.Value)))
	}
	scope := ts.labelScopeSQL(b, "")
	idExpr := b.bind(id)
	rec, err := scanTaskLabel(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE task_labels SET %s WHERE id = %s::uuid AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, taskLabelColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskLabelNotFound
	}
	if err != nil {
		return nil, mapKnownError("update task label", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update task label", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one label in caller scope; links and child labels
// cascade through foreign keys.
func (s *TaskLabelStore) Delete(ctx context.Context, id string) (bool, error) {
	if err := s.ready("delete task label"); err != nil {
		return false, err
	}
	if err := contextError("delete task label", ctx); err != nil {
		return false, err
	}
	id = strings.TrimSpace(id)
	if !isUUID(id) {
		return false, nil
	}
	ts := s.taskStore()
	if err := mapKnownError("authorize delete task label", ctx, ts.authorize(ctx, s.db, true)); err != nil {
		return false, err
	}
	b := &taskSQLBuilder{}
	scope := ts.labelScopeSQL(b, "")
	idExpr := b.bind(id) + "::uuid"
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM task_labels WHERE id = %s AND %s`, idExpr, scope),
		b.args...,
	)
	if err != nil {
		return false, mapKnownError("delete task label", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read deleted task label count", ctx, err)
	}
	return affected > 0, nil
}

// GetTaskLabels returns labels attached to one visible task.
func (s *TaskLabelStore) GetTaskLabels(
	ctx context.Context,
	taskID string,
) ([]*TaskLabelRecord, error) {
	if err := s.ready("get task labels"); err != nil {
		return nil, err
	}
	if err := contextError("get task labels", ctx); err != nil {
		return nil, err
	}
	ts := s.taskStore()
	if err := mapKnownError("authorize get task labels", ctx, ts.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	if _, err := ts.requireTaskReadable(ctx, s.db, taskID); err != nil {
		return nil, mapKnownError("load task for labels", ctx, err)
	}
	b := &taskSQLBuilder{}
	scope := ts.labelScopeSQL(b, "l")
	taskExpr := b.bind(strings.TrimSpace(taskID))
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT l.id, l.user_id, l.workspace_id, l.parent_id, l.is_group, l.name,
			l.description, l.color, l.sort_order, l.accessed_at, l.created_at,
			l.updated_at
		FROM task_label_links ll
		INNER JOIN task_labels l ON l.id = ll.label_id
		WHERE ll.task_id = %s AND %s
		ORDER BY l.sort_order ASC, lower(l.name) ASC`, taskExpr, scope),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownError("get task labels", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	labels := make([]*TaskLabelRecord, 0)
	for rows.Next() {
		label, scanErr := scanTaskLabel(rows)
		if scanErr != nil {
			return nil, mapKnownError("scan task label", ctx, scanErr)
		}
		labels = append(labels, label)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate task labels", ctx, err)
	}
	return labels, nil
}

// normalizeLabelIDs de-duplicates and validates UUIDs for task attachment.
func normalizeLabelIDs(labelIDs []string) ([]string, error) {
	ids := make([]string, 0, len(labelIDs))
	seen := make(map[string]struct{}, len(labelIDs))
	for _, raw := range labelIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !isUUID(id) {
			return nil, ErrTaskLabelNotFound
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *TaskLabelStore) resolveAssignableLabels(
	ctx context.Context,
	tx *sql.Tx,
	labelIDs []string,
) ([]*TaskLabelRecord, error) {
	ids, err := normalizeLabelIDs(labelIDs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TaskLabelRecord{}, nil
	}

	b := &taskSQLBuilder{}
	scope := s.taskStore().labelScopeSQL(b, "")
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.bind(id) + "::uuid"
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_labels
		WHERE id IN (%s) AND %s
		ORDER BY id ASC
		FOR SHARE`, taskLabelColumns, strings.Join(placeholders, ", "), scope),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownError("load task labels for assignment", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	byID := make(map[string]*TaskLabelRecord, len(ids))
	for rows.Next() {
		label, scanErr := scanTaskLabel(rows)
		if scanErr != nil {
			return nil, mapKnownError("scan assigned task label", ctx, scanErr)
		}
		byID[label.ID] = label
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate assigned task labels", ctx, err)
	}

	resolved := make([]*TaskLabelRecord, 0, len(ids))
	groups := make(map[string]struct{})
	for _, id := range ids {
		label, ok := byID[id]
		if !ok {
			return nil, ErrTaskLabelNotFound
		}
		if label.IsGroup {
			return nil, fmt.Errorf("%w: %q is a label group", ErrTaskLabelInvalid, label.Name)
		}
		if label.ParentID != nil {
			if _, dup := groups[*label.ParentID]; dup {
				return nil, ErrTaskLabelGroupConflict
			}
			groups[*label.ParentID] = struct{}{}
		}
		resolved = append(resolved, label)
	}
	return resolved, nil
}

func (s *TaskLabelStore) lockTaskForLabelWrite(
	ctx context.Context,
	tx *sql.Tx,
	taskID string,
) (*TaskRecord, error) {
	ts := s.taskStore()
	task, err := ts.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return nil, mapKnownError("lock task for label write", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := ts.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project for label write", ctx, err)
		}
	}
	return task, nil
}

func (s *TaskLabelStore) insertTaskLabelLink(
	ctx context.Context,
	tx *sql.Tx,
	task *TaskRecord,
	labelID string,
	now time.Time,
) error {
	linkID := uuid.NewString()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO task_label_links (
			id, task_id, label_id, user_id, workspace_id, created_at
		) VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6)
		ON CONFLICT (task_id, label_id) DO NOTHING`,
		linkID,
		task.ID,
		labelID,
		task.CreatedByUserID,
		nullableStringArg(task.WorkspaceID),
		now,
	)
	if err != nil {
		return mapKnownError("attach task label", ctx, err)
	}
	return nil
}

// Attach adds labels to a task. Adding a grouped label replaces the task's
// previous sibling in that group.
func (s *TaskLabelStore) Attach(
	ctx context.Context,
	taskID string,
	labelIDs []string,
) ([]*TaskLabelRecord, error) {
	if err := s.ready("attach task labels"); err != nil {
		return nil, err
	}
	if err := contextError("attach task labels", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin attach task labels transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ts := s.taskStore()
	if err := mapKnownError("authorize attach task labels", ctx, ts.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskForLabelWrite(ctx, tx, taskID)
	if err != nil {
		return nil, err
	}
	labels, err := s.resolveAssignableLabels(ctx, tx, labelIDs)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for _, label := range labels {
		if label.ParentID != nil {
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM task_label_links
				WHERE task_id = $1
					AND label_id IN (
						SELECT id FROM task_labels WHERE parent_id = $2::uuid
					)
					AND label_id <> $3::uuid`,
				task.ID, *label.ParentID, label.ID,
			); err != nil {
				return nil, mapKnownError("replace grouped task label", ctx, err)
			}
		}
		if err := s.insertTaskLabelLink(ctx, tx, task, label.ID, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit attach task labels", ctx, err)
	}
	return s.GetTaskLabels(ctx, task.ID)
}

// Detach removes labels from a task; missing links are ignored.
func (s *TaskLabelStore) Detach(
	ctx context.Context,
	taskID string,
	labelIDs []string,
) ([]*TaskLabelRecord, error) {
	if err := s.ready("detach task labels"); err != nil {
		return nil, err
	}
	if err := contextError("detach task labels", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin detach task labels transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ts := s.taskStore()
	if err := mapKnownError("authorize detach task labels", ctx, ts.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskForLabelWrite(ctx, tx, taskID)
	if err != nil {
		return nil, err
	}
	for _, raw := range labelIDs {
		id := strings.TrimSpace(raw)
		if !isUUID(id) {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM task_label_links WHERE task_id = $1 AND label_id = $2::uuid`,
			task.ID, id,
		); err != nil {
			return nil, mapKnownError("detach task label", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit detach task labels", ctx, err)
	}
	return s.GetTaskLabels(ctx, task.ID)
}

// Set replaces a task's complete label set.
func (s *TaskLabelStore) Set(
	ctx context.Context,
	taskID string,
	labelIDs []string,
) ([]*TaskLabelRecord, error) {
	if err := s.ready("set task labels"); err != nil {
		return nil, err
	}
	if err := contextError("set task labels", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin set task labels transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ts := s.taskStore()
	if err := mapKnownError("authorize set task labels", ctx, ts.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskForLabelWrite(ctx, tx, taskID)
	if err != nil {
		return nil, err
	}
	labels, err := s.resolveAssignableLabels(ctx, tx, labelIDs)
	if err != nil {
		return nil, err
	}

	if len(labels) == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM task_label_links WHERE task_id = $1`, task.ID); err != nil {
			return nil, mapKnownError("clear task labels", ctx, err)
		}
	} else {
		b := &taskSQLBuilder{}
		placeholders := make([]string, len(labels))
		for i, label := range labels {
			placeholders[i] = b.bind(label.ID) + "::uuid"
		}
		taskExpr := b.bind(task.ID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(
			`DELETE FROM task_label_links WHERE task_id = %s AND label_id NOT IN (%s)`,
			taskExpr, strings.Join(placeholders, ", "),
		), b.args...); err != nil {
			return nil, mapKnownError("replace task labels", ctx, err)
		}
		now := s.now()
		for _, label := range labels {
			if err := s.insertTaskLabelLink(ctx, tx, task, label.ID, now); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit set task labels", ctx, err)
	}
	return s.GetTaskLabels(ctx, task.ID)
}
