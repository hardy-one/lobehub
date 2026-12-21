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

const taskActivityColumns = `id, task_id, user_id, workspace_id,
	actor_user_id, actor_agent_id, type, payload, visibility, created_at`

// TaskActivityRecord mirrors one public.task_activities row. Payload decodes
// any JSON value. Rows are append-only at the store boundary: there are no
// update or delete methods, matching the baseline event log.
type TaskActivityRecord struct {
	ID           string
	TaskID       string
	UserID       string
	WorkspaceID  *string
	ActorUserID  *string
	ActorAgentID *string
	Type         string
	Payload      any
	Visibility   string
	CreatedAt    time.Time
}

// AppendTaskActivityInput is the payload accepted by AppendActivity. ID is
// server-generated when empty (explicit uuids are supported for internal
// callers/tests). UserID/workspace/visibility/timestamps are bound by the
// store scope and locked parent task.
//
// ActorUserID and ActorAgentID are mutually exclusive. When both are nil the
// bound caller is recorded as actor_user_id. ActorUserID may only repeat the
// bound caller; actor_agent_id names an agent usable by the caller.
type AppendTaskActivityInput struct {
	ID           string
	TaskID       string
	Type         string
	Payload      any
	ActorUserID  *string
	ActorAgentID *string
}

// TaskActivityFilter carries the ownership-scoped filters and offset
// pagination accepted by ListActivities. CreatedAfter is inclusive and
// CreatedBefore is exclusive.
type TaskActivityFilter struct {
	TaskID        string
	Types         []string
	UserID        *string
	ActorUserID   *string
	ActorAgentID  *string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Limit         int32
	Offset        int32
}

// TaskActivityListResult is one oldest-first activity page plus the filtered
// total.
type TaskActivityListResult struct {
	Items []*TaskActivityRecord
	Total int64
}

// TaskActivityStore is the append-only PostgreSQL store for
// public.task_activities. Construct one per request from the verified actor
// scope; it re-checks workspace membership, parent task visibility and the
// parent project guard on every operation.
type TaskActivityStore struct {
	db          *sql.DB
	tasks       *TaskStore
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTaskActivityStore creates a per-request activity store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTaskActivityStore(db *sql.DB, opts TaskStoreOptions) *TaskActivityStore {
	tasks := NewTaskStore(db, opts)
	return &TaskActivityStore{
		db:          db,
		tasks:       tasks,
		userID:      tasks.userID,
		workspaceID: tasks.workspaceID,
		now:         tasks.now,
	}
}

func (s *TaskActivityStore) ready() error {
	if s == nil || s.db == nil || s.tasks == nil {
		return ErrNilDB
	}
	return nil
}

func scanTaskActivity(row rowScanner) (*TaskActivityRecord, error) {
	var (
		rec          TaskActivityRecord
		workspaceID  sql.NullString
		actorUserID  sql.NullString
		actorAgentID sql.NullString
		payloadRaw   []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&rec.UserID,
		&workspaceID,
		&actorUserID,
		&actorAgentID,
		&rec.Type,
		&payloadRaw,
		&rec.Visibility,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	payload, err := decodeJSONValue(payloadRaw)
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ActorUserID = nullableString(actorUserID)
	rec.ActorAgentID = nullableString(actorAgentID)
	rec.Payload = payload
	return &rec, nil
}

func normalizeTaskActivityAppend(
	userID string,
	input *AppendTaskActivityInput,
) (any, error) {
	input.ID = strings.TrimSpace(input.ID)
	input.TaskID = strings.TrimSpace(input.TaskID)
	input.Type = strings.TrimSpace(input.Type)
	input.ActorUserID = normalizeTaskRef(input.ActorUserID)
	input.ActorAgentID = normalizeTaskRef(input.ActorAgentID)
	if input.TaskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if input.Type == "" {
		return nil, fmt.Errorf("%w: activity type is required", ErrInvalidInput)
	}
	if input.ActorUserID != nil && input.ActorAgentID != nil {
		return nil, fmt.Errorf("%w: actor_user_id and actor_agent_id are mutually exclusive", ErrInvalidInput)
	}
	if input.ActorUserID != nil && *input.ActorUserID != userID {
		return nil, fmt.Errorf("%w: actor_user_id must match the authenticated user", ErrPermissionDenied)
	}
	if input.ActorUserID == nil && input.ActorAgentID == nil {
		actor := userID
		input.ActorUserID = &actor
	}
	if input.ID != "" {
		parsed, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, fmt.Errorf("%w: activity id must be a valid uuid", ErrInvalidInput)
		}
		input.ID = parsed.String()
	}
	payload, err := encodeJSONValue(input.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return payload, nil
}

// AppendActivity inserts one immutable event row mirroring the locked parent
// task's visibility. The bound caller becomes user_id.
func (s *TaskActivityStore) AppendActivity(
	ctx context.Context,
	input AppendTaskActivityInput,
) (*TaskActivityRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("append task activity", ctx); err != nil {
		return nil, err
	}
	payload, err := normalizeTaskActivityAppend(s.userID, &input)
	if err != nil {
		return nil, err
	}
	id := input.ID
	if id == "" {
		id = uuid.NewString()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin append task activity transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize append task activity", ctx, s.tasks.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, tx, tx, input.TaskID, true)
	if err != nil {
		return nil, mapKnownError("load task for activity", ctx, err)
	}
	if input.ActorAgentID != nil {
		if err := s.tasks.requireAgentUsable(ctx, tx, *input.ActorAgentID); err != nil {
			return nil, mapKnownError("validate task activity actor agent", ctx, err)
		}
	}

	now := s.now()
	rec, err := scanTaskActivity(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_activities (
			id, task_id, user_id, workspace_id, actor_user_id, actor_agent_id,
			type, payload, visibility, created_at
		) VALUES (
			$1::uuid, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10
		)
		RETURNING %s`, taskActivityColumns),
		id,
		task.ID,
		s.userID,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		nullableStringArg(input.ActorUserID),
		nullableStringArg(input.ActorAgentID),
		input.Type,
		payload,
		task.Visibility,
		now,
	))
	if err != nil {
		return nil, mapKnownError("append task activity", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit append task activity", ctx, err)
	}
	return rec, nil
}

// FindActivity returns one activity row belonging to one visible task, or
// (nil, nil) when the row is absent, belongs to another task, has a malformed
// uuid or is hidden by child visibility. A missing or hidden task returns
// ErrTaskNotFound.
func (s *TaskActivityStore) FindActivity(
	ctx context.Context,
	taskID string,
	activityID string,
) (*TaskActivityRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find task activity", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	activityID = strings.TrimSpace(activityID)
	if taskID == "" || activityID == "" {
		return nil, fmt.Errorf("%w: task id and activity id are required", ErrInvalidInput)
	}
	if err := mapKnownError("authorize find task activity", ctx, s.tasks.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, s.db, nil, taskID, false)
	if err != nil {
		return nil, mapKnownError("load task for activity", ctx, err)
	}
	parsedID, err := uuid.Parse(activityID)
	if err != nil {
		return nil, nil
	}

	b := &taskSQLBuilder{}
	scope := s.tasks.taskChildReadScopeSQL(b, "a", task)
	idExpr := b.bind(parsedID.String())
	taskExpr := b.bind(task.ID)
	rec, err := scanTaskActivity(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_activities a
		WHERE a.id = %s::uuid AND a.task_id = %s AND %s
		LIMIT 1`, taskActivityColumns, idExpr, taskExpr, scope), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownError("find task activity", ctx, err)
	}
	return rec, nil
}

func (s *TaskActivityStore) normalizeActivityFilter(
	filter TaskActivityFilter,
) (TaskActivityFilter, error) {
	filter.TaskID = strings.TrimSpace(filter.TaskID)
	if filter.TaskID == "" {
		return filter, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	limit, offset, err := core.NormalizeTaskCollabPage(filter.Limit, filter.Offset)
	if err != nil {
		return filter, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	filter.Limit = int32(limit)
	filter.Offset = int32(offset)
	if len(filter.Types) > 0 {
		types := make([]string, 0, len(filter.Types))
		for _, activityType := range filter.Types {
			activityType = strings.TrimSpace(activityType)
			if activityType == "" {
				return filter, fmt.Errorf("%w: activity type filter must not be blank", ErrInvalidInput)
			}
			types = append(types, activityType)
		}
		filter.Types = types
	}
	filter.UserID = trimOptionalString(filter.UserID)
	filter.ActorUserID = trimOptionalString(filter.ActorUserID)
	filter.ActorAgentID = trimOptionalString(filter.ActorAgentID)
	if filter.CreatedAfter != nil && filter.CreatedBefore != nil &&
		filter.CreatedAfter.After(*filter.CreatedBefore) {
		return filter, fmt.Errorf("%w: created_after must not be after created_before", ErrInvalidInput)
	}
	return filter, nil
}

func (s *TaskActivityStore) buildActivityConditions(
	b *taskSQLBuilder,
	task *TaskRecord,
	filter TaskActivityFilter,
) []string {
	conds := []string{
		fmt.Sprintf("a.task_id = %s", b.bind(task.ID)),
		s.tasks.taskChildReadScopeSQL(b, "a", task),
	}
	if len(filter.Types) > 0 {
		conds = append(conds, fmt.Sprintf("a.type = ANY(%s::text[])", b.bind(filter.Types)))
	}
	if filter.UserID != nil {
		conds = append(conds, fmt.Sprintf("a.user_id = %s", b.bind(*filter.UserID)))
	}
	if filter.ActorUserID != nil {
		conds = append(conds, fmt.Sprintf("a.actor_user_id = %s", b.bind(*filter.ActorUserID)))
	}
	if filter.ActorAgentID != nil {
		conds = append(conds, fmt.Sprintf("a.actor_agent_id = %s", b.bind(*filter.ActorAgentID)))
	}
	if filter.CreatedAfter != nil {
		conds = append(conds, fmt.Sprintf("a.created_at >= %s", b.bind(*filter.CreatedAfter)))
	}
	if filter.CreatedBefore != nil {
		conds = append(conds, fmt.Sprintf("a.created_at < %s", b.bind(*filter.CreatedBefore)))
	}
	return conds
}

// ListActivities returns one visible task's activities oldest first with
// type/owner/actor/time filters and the filtered total.
func (s *TaskActivityStore) ListActivities(
	ctx context.Context,
	filter TaskActivityFilter,
) (TaskActivityListResult, error) {
	if err := s.ready(); err != nil {
		return TaskActivityListResult{}, err
	}
	if err := contextError("list task activities", ctx); err != nil {
		return TaskActivityListResult{}, err
	}
	normalized, err := s.normalizeActivityFilter(filter)
	if err != nil {
		return TaskActivityListResult{}, err
	}
	if err := mapKnownError("authorize list task activities", ctx, s.tasks.authorize(ctx, s.db, false)); err != nil {
		return TaskActivityListResult{}, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, s.db, nil, normalized.TaskID, false)
	if err != nil {
		return TaskActivityListResult{}, mapKnownError("load task for activities", ctx, err)
	}

	countBuilder := &taskSQLBuilder{}
	countConds := s.buildActivityConditions(countBuilder, task, normalized)
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM task_activities a WHERE %s`,
		strings.Join(countConds, " AND "),
	), countBuilder.args...).Scan(&total); err != nil {
		return TaskActivityListResult{}, mapKnownError("count task activities", ctx, err)
	}

	listBuilder := &taskSQLBuilder{}
	listConds := s.buildActivityConditions(listBuilder, task, normalized)
	limitExpr := listBuilder.bind(int(normalized.Limit))
	offsetExpr := listBuilder.bind(int(normalized.Offset))
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_activities a
		WHERE %s
		ORDER BY a.created_at ASC, a.id ASC
		LIMIT %s OFFSET %s`,
		taskActivityColumns, strings.Join(listConds, " AND "), limitExpr, offsetExpr,
	), listBuilder.args...)
	if err != nil {
		return TaskActivityListResult{}, mapKnownError("list task activities", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TaskActivityRecord, 0, int(normalized.Limit))
	for rows.Next() {
		rec, scanErr := scanTaskActivity(rows)
		if scanErr != nil {
			return TaskActivityListResult{}, mapKnownError("scan task activity", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return TaskActivityListResult{}, mapKnownError("iterate task activities", ctx, err)
	}
	return TaskActivityListResult{Items: items, Total: total}, nil
}
