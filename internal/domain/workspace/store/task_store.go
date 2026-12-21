package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const runnableAutomationSQL = `(status NOT IN ('canceled', 'completed', 'failed') AND (
	(automation_mode = 'schedule' AND schedule_pattern IS NOT NULL AND schedule_pattern <> '')
	OR (automation_mode = 'heartbeat' AND heartbeat_interval > 0)
))`

const liveAutomationSQL = `(` + runnableAutomationSQL + ` AND archived_at IS NULL)`

// TaskStore is the PostgreSQL store for public.tasks and the task-owned
// relation tables. It is immutable after construction and safe for concurrent
// use; construct one per request from the verified actor scope.
type TaskStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTaskStore creates a per-request task store. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewTaskStore(db *sql.DB, opts TaskStoreOptions) *TaskStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TaskStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeTaskWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *TaskStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func sameOptionalString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameOptionalInt32(a, b *int32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func normalizeTaskRef(value *string) *string {
	return trimOptionalString(value)
}

func validateTaskCreateInput(input *CreateTaskInput) error {
	if strings.TrimSpace(input.Instruction) == "" {
		return fmt.Errorf("%w: task instruction is required", ErrInvalidInput)
	}
	if input.Status == "" {
		input.Status = "backlog"
	}
	if !core.IsTaskStatus(input.Status) {
		return fmt.Errorf("%w: unsupported task status %q", ErrInvalidInput, input.Status)
	}
	if input.Visibility == "" {
		input.Visibility = "public"
	}
	if !core.IsTaskVisibility(input.Visibility) {
		return fmt.Errorf("%w: task visibility must be private or public", ErrInvalidInput)
	}
	if input.Description != nil && len([]rune(*input.Description)) > core.TaskDescriptionMaxLength {
		return fmt.Errorf("%w: task description must be at most 255 characters", ErrInvalidInput)
	}
	if input.Priority != nil && !core.IsTaskPriority(*input.Priority) {
		return fmt.Errorf("%w: task priority must be between 0 and 4", ErrInvalidInput)
	}
	if input.HeartbeatInterval != nil && *input.HeartbeatInterval < 0 {
		return fmt.Errorf("%w: heartbeat interval must be non-negative", ErrInvalidInput)
	}
	if input.HeartbeatTimeout != nil && *input.HeartbeatTimeout < 0 {
		return fmt.Errorf("%w: heartbeat timeout must be non-negative", ErrInvalidInput)
	}
	if input.MaxTopics != nil && *input.MaxTopics < 0 {
		return fmt.Errorf("%w: max topics must be non-negative", ErrInvalidInput)
	}
	input.ParentTaskID = normalizeTaskRef(input.ParentTaskID)
	input.ProjectID = normalizeTaskRef(input.ProjectID)
	input.AutomationMode = normalizeTaskRef(input.AutomationMode)
	if input.AutomationMode != nil {
		if !core.IsTaskAutomationMode(*input.AutomationMode) {
			return fmt.Errorf("%w: automation mode must be heartbeat or schedule", ErrInvalidInput)
		}
		switch *input.AutomationMode {
		case "schedule":
			if input.SchedulePattern == nil || strings.TrimSpace(*input.SchedulePattern) == "" {
				return fmt.Errorf("%w: schedule mode requires schedule_pattern", ErrInvalidInput)
			}
		case "heartbeat":
			if input.HeartbeatInterval == nil || *input.HeartbeatInterval <= 0 {
				return fmt.Errorf("%w: heartbeat mode requires a positive heartbeat_interval", ErrInvalidInput)
			}
		}
	}
	return nil
}

func (s *TaskStore) createOnce(ctx context.Context, input CreateTaskInput) (*TaskRecord, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create task transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize create task", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}

	projectID := normalizeTaskRef(input.ProjectID)
	var parentTask *TaskRecord
	if parentID := normalizeTaskRef(input.ParentTaskID); parentID != nil {
		parent, parentErr := s.requireTaskReadable(ctx, tx, *parentID)
		if parentErr != nil {
			return nil, mapKnownError("load parent task for create", ctx, parentErr)
		}
		parentTask = parent
		if projectID != nil && !sameOptionalString(projectID, parent.ProjectID) {
			return nil, fmt.Errorf("%w: subtask must belong to the same project as its parent", ErrInvalidInput)
		}
		if projectID == nil {
			projectID = copyStringPtr(parent.ProjectID)
		}
	}

	var project *taskProject
	if projectID != nil {
		project, err = s.projectAccess(ctx, tx, *projectID, true)
		if err != nil {
			return nil, mapKnownError("authorize task project", ctx, err)
		}
	}

	prefix := ""
	if project != nil {
		prefix = core.TaskIdentifierPrefix(project.Identifier)
	}

	seqBuilder := &taskSQLBuilder{}
	seqScope := s.taskScopeSQL(seqBuilder, "")
	var maxSeq int32
	if err := tx.QueryRowContext(ctx,
		"SELECT COALESCE(MAX(seq), 0) FROM tasks WHERE "+seqScope,
		seqBuilder.args...,
	).Scan(&maxSeq); err != nil {
		return nil, mapDBError("allocate task seq", ctx, err)
	}
	seq := maxSeq + 1
	identifier := core.TaskIdentifier(prefix, int(seq))

	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, genErr := kernel.NewPrefixedID(kernel.NamespaceTasks)
		if genErr != nil {
			return nil, fmt.Errorf("workspace/store: generate task id: %w", genErr)
		}
		id = generated.String()
	}

	status := input.Status
	visibility := input.Visibility
	if parentTask != nil && parentTask.Visibility == "private" && visibility == "public" {
		return nil, fmt.Errorf("%w: a subtask cannot be more public than its parent", ErrInvalidInput)
	}
	input.AssigneeUserID = normalizeTaskRef(input.AssigneeUserID)
	input.AssigneeAgentID = normalizeTaskRef(input.AssigneeAgentID)
	if err := s.validateAssigneePair(ctx, tx, visibility, s.userID, input.AssigneeUserID, input.AssigneeAgentID); err != nil {
		return nil, mapKnownError("validate create task assignee", ctx, err)
	}
	priority := int32(0)
	if input.Priority != nil {
		priority = *input.Priority
	}
	sortOrder := int32(0)
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	timezone := "UTC"
	if tz := trimOptionalString(input.ScheduleTimezone); tz != nil {
		timezone = *tz
	}
	contextJSON, err := encodeJSONObject(input.Context)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	configJSON, err := encodeJSONObject(input.Config)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	editorJSON, err := encodeJSONValue(input.EditorData)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	now := s.now()

	rec, err := scanTask(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO tasks (
			id, identifier, seq, created_by_user_id, created_by_agent_id,
			assignee_user_id, assignee_agent_id, parent_task_id, name,
			description, instruction, status, priority, sort_order,
			heartbeat_interval, heartbeat_timeout, schedule_pattern,
			schedule_timezone, total_topics, max_topics, context, config,
			editor_data, visibility, project_id, accessed_at, created_at,
			updated_at, automation_mode, workspace_id
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
			$15, $16, $17, $18, 0, $19, $20::jsonb, $21::jsonb, $22::jsonb,
			$23, $24, $25, $25, $25, $26, $27
		)
		RETURNING %s`, taskColumns),
		id,
		identifier,
		seq,
		s.userID,
		nullableStringArg(input.CreatedByAgentID),
		nullableStringArg(input.AssigneeUserID),
		nullableStringArg(input.AssigneeAgentID),
		nullableStringArg(input.ParentTaskID),
		nullableStringArg(input.Name),
		nullableStringArg(input.Description),
		input.Instruction,
		status,
		priority,
		sortOrder,
		nullableInt32Arg(input.HeartbeatInterval),
		nullableInt32Arg(input.HeartbeatTimeout),
		nullableStringArg(input.SchedulePattern),
		timezone,
		nullableInt32Arg(input.MaxTopics),
		contextJSON,
		configJSON,
		editorJSON,
		visibility,
		nullableStringArg(projectID),
		now,
		nullableStringArg(input.AutomationMode),
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
	))
	if err != nil {
		return nil, mapKnownError("create task", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create task", ctx, err)
	}
	return rec, nil
}

func taskWorkspaceArg(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	return &workspaceID
}

func nullableInt32Arg(value *int32) any {
	if value == nil {
		return nil
	}
	return *value
}

// Create inserts one task in caller scope. Seq/identifier allocation retries
// when a concurrent create takes the same workspace identifier first.
func (s *TaskStore) Create(ctx context.Context, input CreateTaskInput) (*TaskRecord, error) {
	if err := s.ready("create task"); err != nil {
		return nil, err
	}
	if err := contextError("create task", ctx); err != nil {
		return nil, err
	}
	if err := validateTaskCreateInput(&input); err != nil {
		return nil, err
	}
	const maxAttempts = 5
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		rec, err := s.createOnce(ctx, input)
		if err == nil {
			return rec, nil
		}
		lastErr = err
		if strings.TrimSpace(input.ID) != "" || !errors.Is(err, ErrTaskConflict) || attempt == maxAttempts-1 {
			return nil, err
		}
	}
	return nil, lastErr
}

// FindByID returns one visible live task, or (nil, nil) when absent, trashed,
// hidden by visibility, or outside caller scope.
func (s *TaskStore) FindByID(ctx context.Context, id string) (*TaskRecord, error) {
	if err := s.ready("find task"); err != nil {
		return nil, err
	}
	if err := contextError("find task", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownError("authorize find task", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	rec, err := s.findTaskInScope(ctx, s.db, id)
	if err != nil {
		return nil, mapKnownError("find task", ctx, err)
	}
	return rec, nil
}

// FindByReference mirrors TaskModel.resolve: a task_ prefixed reference is an
// id, otherwise it resolves an upper-cased identifier in caller scope.
func (s *TaskStore) FindByReference(ctx context.Context, reference string) (*TaskRecord, error) {
	if err := s.ready("find task by reference"); err != nil {
		return nil, err
	}
	if err := contextError("find task by reference", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownError("authorize find task by reference", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	ref := strings.TrimSpace(reference)
	if ref == "" {
		return nil, nil
	}
	if strings.HasPrefix(ref, "task_") {
		rec, err := s.findTaskInScope(ctx, s.db, ref)
		if err != nil {
			return nil, mapKnownError("find task by reference", ctx, err)
		}
		return rec, nil
	}
	b := &taskSQLBuilder{}
	where := s.taskOwnershipSQL(b, "")
	identifierExpr := b.bind(ref)
	rec, err := scanTask(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM tasks
		WHERE upper(identifier) = upper(%s) AND %s
		LIMIT 1`, taskColumns, identifierExpr, where),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownError("find task by reference", ctx, err)
	}
	return rec, nil
}

func (s *TaskStore) validateTaskUpdate(id string, patch *TaskUpdate) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if patch.Instruction.Set && strings.TrimSpace(patch.Instruction.Value) == "" {
		return fmt.Errorf("%w: task instruction must not be empty", ErrInvalidInput)
	}
	if patch.Status.Set && !core.IsTaskStatus(patch.Status.Value) {
		return fmt.Errorf("%w: unsupported task status %q", ErrInvalidInput, patch.Status.Value)
	}
	if patch.Visibility.Set && !core.IsTaskVisibility(patch.Visibility.Value) {
		return fmt.Errorf("%w: task visibility must be private or public", ErrInvalidInput)
	}
	if patch.Description.Set && patch.Description.Value != nil &&
		len([]rune(*patch.Description.Value)) > core.TaskDescriptionMaxLength {
		return fmt.Errorf("%w: task description must be at most 255 characters", ErrInvalidInput)
	}
	if patch.Priority.Set && patch.Priority.Value != nil && !core.IsTaskPriority(*patch.Priority.Value) {
		return fmt.Errorf("%w: task priority must be between 0 and 4", ErrInvalidInput)
	}
	if patch.HeartbeatInterval.Set && patch.HeartbeatInterval.Value != nil && *patch.HeartbeatInterval.Value < 0 {
		return fmt.Errorf("%w: heartbeat interval must be non-negative", ErrInvalidInput)
	}
	if patch.HeartbeatTimeout.Set && patch.HeartbeatTimeout.Value != nil && *patch.HeartbeatTimeout.Value < 0 {
		return fmt.Errorf("%w: heartbeat timeout must be non-negative", ErrInvalidInput)
	}
	if patch.MaxTopics.Set && patch.MaxTopics.Value != nil && *patch.MaxTopics.Value < 0 {
		return fmt.Errorf("%w: max topics must be non-negative", ErrInvalidInput)
	}
	if patch.AutomationMode.Set && patch.AutomationMode.Value != nil {
		mode := strings.TrimSpace(*patch.AutomationMode.Value)
		if mode == "" {
			patch.AutomationMode = ClearOptional[*string]()
		} else if !core.IsTaskAutomationMode(mode) {
			return fmt.Errorf("%w: automation mode must be heartbeat or schedule", ErrInvalidInput)
		} else {
			patch.AutomationMode = SetOptional(&mode)
		}
	}
	if patch.ParentTaskID.Set {
		patch.ParentTaskID = SetOptional(normalizeTaskRef(patch.ParentTaskID.Value))
	}
	if patch.ProjectID.Set {
		patch.ProjectID = SetOptional(normalizeTaskRef(patch.ProjectID.Value))
	}
	return nil
}

func (s *TaskStore) hasTaskUpdates(patch TaskUpdate) bool {
	return patch.CreatedByAgentID.Set || patch.AssigneeUserID.Set || patch.AssigneeAgentID.Set ||
		patch.ParentTaskID.Set || patch.Name.Set || patch.Description.Set || patch.Instruction.Set ||
		patch.Status.Set || patch.Priority.Set || patch.SortOrder.Set || patch.HeartbeatInterval.Set ||
		patch.HeartbeatTimeout.Set || patch.SchedulePattern.Set || patch.ScheduleTimezone.Set ||
		patch.MaxTopics.Set || patch.CurrentTopicID.Set || patch.Context.Set || patch.Config.Set ||
		patch.Error.Set || patch.StartedAt.Set || patch.CompletedAt.Set || patch.AutomationMode.Set ||
		patch.EditorData.Set || patch.Visibility.Set || patch.ProjectID.Set
}

// Update patches one visible task and returns ErrTaskNotFound when absent or
// out of scope.
func (s *TaskStore) Update(
	ctx context.Context,
	id string,
	patch TaskUpdate,
) (*TaskRecord, error) {
	if err := s.ready("update task"); err != nil {
		return nil, err
	}
	if err := contextError("update task", ctx); err != nil {
		return nil, err
	}
	if err := s.validateTaskUpdate(id, &patch); err != nil {
		return nil, err
	}
	if !s.hasTaskUpdates(patch) {
		rec, err := s.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if rec == nil {
			return nil, ErrTaskNotFound
		}
		return rec, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update task transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize update task", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	current, err := s.lockTaskInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownError("lock task for update", ctx, err)
	}

	projectChecked := false
	if patch.ParentTaskID.Set && patch.ParentTaskID.Value != nil {
		parentID := *patch.ParentTaskID.Value
		if parentID == current.ID {
			return nil, fmt.Errorf("%w: task cannot be its own parent", ErrInvalidInput)
		}
		parent, parentErr := s.requireTaskReadable(ctx, tx, parentID)
		if parentErr != nil {
			return nil, mapKnownError("load parent task for update", ctx, parentErr)
		}
		effectiveProject := current.ProjectID
		if patch.ProjectID.Set {
			effectiveProject = patch.ProjectID.Value
		}
		if !sameOptionalString(effectiveProject, parent.ProjectID) {
			if patch.ProjectID.Set {
				return nil, fmt.Errorf("%w: subtask must belong to the same project as its parent", ErrInvalidInput)
			}
			patch.ProjectID = SetOptional(copyStringPtr(parent.ProjectID))
		}
	}
	if patch.ProjectID.Set && patch.ProjectID.Value != nil {
		if _, err := s.projectAccess(ctx, tx, *patch.ProjectID.Value, true); err != nil {
			return nil, mapKnownError("authorize updated task project", ctx, err)
		}
		projectChecked = true
	}
	if !projectChecked && current.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *current.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project", ctx, err)
		}
	}

	effVisibility := current.Visibility
	if patch.Visibility.Set {
		effVisibility = patch.Visibility.Value
	}
	effAssigneeUser := current.AssigneeUserID
	if patch.AssigneeUserID.Set {
		effAssigneeUser = patch.AssigneeUserID.Value
	}
	effAssigneeAgent := current.AssigneeAgentID
	if patch.AssigneeAgentID.Set {
		effAssigneeAgent = patch.AssigneeAgentID.Value
	}
	if effVisibility == "private" && effAssigneeUser != nil && *effAssigneeUser != current.CreatedByUserID {
		return nil, fmt.Errorf("%w: a private task can only be assigned to its creator", ErrInvalidInput)
	}
	if patch.AssigneeUserID.Set || patch.AssigneeAgentID.Set {
		if err := s.validateAssigneePair(
			ctx, tx, effVisibility, current.CreatedByUserID, effAssigneeUser, effAssigneeAgent,
		); err != nil {
			return nil, mapKnownError("validate updated task assignee", ctx, err)
		}
	}
	if patch.ParentTaskID.Set && patch.ParentTaskID.Value != nil {
		if err := s.validateParentChange(ctx, tx, current, *patch.ParentTaskID.Value, effVisibility); err != nil {
			return nil, mapKnownError("validate updated task parent", ctx, err)
		}
	}

	incomingConfigHasExecution := patch.Config.Set && patch.Config.Value != nil &&
		patch.Config.Value["execution"] != nil
	if patch.Context.Set && patch.Context.Value != nil {
		patch.Context = SetOptional(core.DeepMergeJSON(current.Context, patch.Context.Value))
	}
	if patch.Config.Set && patch.Config.Value != nil {
		patch.Config = SetOptional(core.DeepMergeJSON(current.Config, patch.Config.Value))
	}
	agentChanged := patch.AssigneeAgentID.Set &&
		!sameOptionalString(patch.AssigneeAgentID.Value, current.AssigneeAgentID)
	if agentChanged && current.AssigneeAgentID != nil && !incomingConfigHasExecution {
		if execPatch, ok := core.ClearTaskReposSelection(current.Config); ok {
			base := patch.Config.Value
			if !patch.Config.Set || base == nil {
				base = map[string]any{}
			}
			patch.Config = SetOptional(core.DeepMergeJSON(base, execPatch))
		}
	}

	now := s.now()
	b := &taskSQLBuilder{}
	sets := []string{fmt.Sprintf("updated_at = %s", b.bind(now))}
	addString := func(column string, value *string) {
		sets = append(sets, fmt.Sprintf("%s = %s", column, b.bind(nullableStringArg(value))))
	}
	addInt32 := func(column string, value *int32) {
		sets = append(sets, fmt.Sprintf("%s = %s", column, b.bind(nullableInt32Arg(value))))
	}
	addTime := func(column string, value *time.Time) {
		if value == nil {
			sets = append(sets, column+" = NULL")
			return
		}
		sets = append(sets, fmt.Sprintf("%s = %s", column, b.bind(*value)))
	}
	addJSONObject := func(column string, value map[string]any) error {
		encoded, encErr := encodeJSONObject(value)
		if encErr != nil {
			return encErr
		}
		sets = append(sets, fmt.Sprintf("%s = %s::jsonb", column, b.bind(encoded)))
		return nil
	}

	if patch.CreatedByAgentID.Set {
		addString("created_by_agent_id", patch.CreatedByAgentID.Value)
	}
	if patch.AssigneeUserID.Set {
		addString("assignee_user_id", patch.AssigneeUserID.Value)
	}
	if patch.AssigneeAgentID.Set {
		addString("assignee_agent_id", patch.AssigneeAgentID.Value)
	}
	if patch.ParentTaskID.Set {
		addString("parent_task_id", patch.ParentTaskID.Value)
	}
	if patch.Name.Set {
		addString("name", patch.Name.Value)
	}
	if patch.Description.Set {
		addString("description", patch.Description.Value)
	}
	if patch.Instruction.Set {
		sets = append(sets, fmt.Sprintf("instruction = %s", b.bind(patch.Instruction.Value)))
	}
	if patch.Status.Set {
		sets = append(sets, fmt.Sprintf("status = %s", b.bind(patch.Status.Value)))
		if patch.Status.Value == "running" && !patch.StartedAt.Set && current.StartedAt == nil {
			addTime("started_at", &now)
		}
		if core.IsTaskTerminalStatus(patch.Status.Value) && !patch.CompletedAt.Set && current.CompletedAt == nil {
			addTime("completed_at", &now)
		}
	}
	if patch.Priority.Set {
		addInt32("priority", patch.Priority.Value)
	}
	if patch.SortOrder.Set {
		addInt32("sort_order", patch.SortOrder.Value)
	}
	if patch.HeartbeatInterval.Set {
		addInt32("heartbeat_interval", patch.HeartbeatInterval.Value)
	}
	if patch.HeartbeatTimeout.Set {
		addInt32("heartbeat_timeout", patch.HeartbeatTimeout.Value)
	}
	if patch.SchedulePattern.Set {
		addString("schedule_pattern", patch.SchedulePattern.Value)
	}
	if patch.ScheduleTimezone.Set {
		addString("schedule_timezone", patch.ScheduleTimezone.Value)
	}
	if patch.MaxTopics.Set {
		addInt32("max_topics", patch.MaxTopics.Value)
	}
	if patch.CurrentTopicID.Set {
		addString("current_topic_id", patch.CurrentTopicID.Value)
	}
	if patch.Context.Set {
		if err := addJSONObject("context", patch.Context.Value); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	}
	if patch.Config.Set {
		if err := addJSONObject("config", patch.Config.Value); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	}
	if patch.Error.Set {
		addString("error", patch.Error.Value)
	}
	if patch.StartedAt.Set {
		addTime("started_at", patch.StartedAt.Value)
	}
	if patch.CompletedAt.Set {
		addTime("completed_at", patch.CompletedAt.Value)
	}
	if patch.AutomationMode.Set {
		addString("automation_mode", patch.AutomationMode.Value)
	}
	if patch.EditorData.Set {
		encoded, encErr := encodeJSONValue(patch.EditorData.Value)
		if encErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, encErr)
		}
		if encoded == nil {
			sets = append(sets, "editor_data = NULL")
		} else {
			sets = append(sets, fmt.Sprintf("editor_data = %s::jsonb", b.bind(encoded)))
		}
	}
	if patch.Visibility.Set {
		sets = append(sets, fmt.Sprintf("visibility = %s", b.bind(patch.Visibility.Value)))
	}
	if patch.ProjectID.Set {
		addString("project_id", patch.ProjectID.Value)
	}

	where := s.taskOwnershipSQL(b, "")
	idExpr := b.bind(id)
	rec, err := scanTask(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE tasks SET %s WHERE id = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, where, taskColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, mapKnownError("update task", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update task", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one visible task. Owned child rows cascade and direct
// subtasks detach through the schema foreign keys.
func (s *TaskStore) Delete(ctx context.Context, id string) (bool, error) {
	if err := s.ready("delete task"); err != nil {
		return false, err
	}
	if err := contextError("delete task", ctx); err != nil {
		return false, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete task transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize delete task", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	current, err := s.lockTaskInScope(ctx, tx, id)
	if err != nil {
		return false, mapKnownError("lock task for delete", ctx, err)
	}
	if current.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *current.ProjectID, true); err != nil {
			return false, mapKnownError("authorize task project for delete", ctx, err)
		}
	}
	b := &taskSQLBuilder{}
	where := s.taskOwnershipSQL(b, "")
	idExpr := b.bind(id)
	result, err := tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM tasks WHERE id = %s AND %s`, idExpr, where),
		b.args...,
	)
	if err != nil {
		return false, mapKnownError("delete task", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read deleted task count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete task", ctx, err)
	}
	return affected > 0, nil
}

// Archive stamps archived_at on one visible task unless it is running or has
// live heartbeat/schedule automation.
func (s *TaskStore) Archive(ctx context.Context, id string) (*TaskRecord, error) {
	return s.setArchived(ctx, id, true)
}

// Restore clears archived_at on one visible task.
func (s *TaskStore) Restore(ctx context.Context, id string) (*TaskRecord, error) {
	return s.setArchived(ctx, id, false)
}

func (s *TaskStore) setArchived(ctx context.Context, id string, archived bool) (*TaskRecord, error) {
	op := "restore task"
	if archived {
		op = "archive task"
	}
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize "+op, ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	current, err := s.lockTaskInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownError("lock task for "+op, ctx, err)
	}
	if current.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *current.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project for "+op, ctx, err)
		}
	}
	if archived {
		mode := ""
		if current.AutomationMode != nil {
			mode = *current.AutomationMode
		}
		if core.IsTaskArchiveBlocked(current.Status, mode, current.HeartbeatInterval, current.SchedulePattern) {
			return nil, ErrTaskArchiveBlocked
		}
	}

	now := s.now()
	b := &taskSQLBuilder{}
	where := s.taskOwnershipSQL(b, "")
	idExpr := b.bind(id)
	nowExpr := b.bind(now)
	var setClause string
	if archived {
		setClause = fmt.Sprintf("archived_at = COALESCE(archived_at, %s), updated_at = %s", nowExpr, nowExpr)
	} else {
		setClause = fmt.Sprintf("archived_at = NULL, updated_at = %s", nowExpr)
	}
	rec, err := scanTask(tx.QueryRowContext(ctx, fmt.Sprintf(
		`UPDATE tasks SET %s WHERE id = %s AND %s RETURNING %s`,
		setClause, idExpr, where, taskColumns,
	), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, mapKnownError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return rec, nil
}

func escapeLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func (s *TaskStore) buildTaskListConditions(b *taskSQLBuilder, params TaskListParams) ([]string, error) {
	conds := []string{s.taskOwnershipSQL(b, "")}
	if !params.IncludeArchived {
		conds = append(conds, "archived_at IS NULL")
	}
	if len(params.Statuses) > 0 {
		statuses := make([]string, 0, len(params.Statuses))
		for _, status := range params.Statuses {
			status = strings.TrimSpace(status)
			if !core.IsTaskStatus(status) {
				return nil, fmt.Errorf("%w: unsupported task status %q", ErrInvalidInput, status)
			}
			statuses = append(statuses, status)
		}
		conds = append(conds, fmt.Sprintf("status = ANY(%s::text[])", b.bind(statuses)))
	}
	if len(params.Priorities) > 0 {
		for _, priority := range params.Priorities {
			if !core.IsTaskPriority(priority) {
				return nil, fmt.Errorf("%w: task priority must be between 0 and 4", ErrInvalidInput)
			}
		}
		conds = append(conds, fmt.Sprintf("priority = ANY(%s::int[])", b.bind(params.Priorities)))
	}
	if projectID := trimOptionalString(params.ProjectID); projectID != nil {
		conds = append(conds, fmt.Sprintf("project_id = %s", b.bind(*projectID)))
	}
	if params.ParentTaskID.Set {
		if params.ParentTaskID.Value == nil {
			conds = append(conds, "parent_task_id IS NULL")
		} else {
			conds = append(conds, fmt.Sprintf("parent_task_id = %s", b.bind(*params.ParentTaskID.Value)))
		}
	}
	if len(params.LabelIDs) > 0 {
		labelIDs := make([]string, 0, len(params.LabelIDs))
		seen := make(map[string]struct{}, len(params.LabelIDs))
		for _, raw := range params.LabelIDs {
			id := strings.TrimSpace(raw)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			labelIDs = append(labelIDs, id)
		}
		if len(labelIDs) > 0 {
			conds = append(conds, fmt.Sprintf(`EXISTS (
				SELECT 1
				FROM task_label_links ll
				INNER JOIN task_labels l ON l.id = ll.label_id
				WHERE ll.task_id = tasks.id
					AND (l.id::text = ANY(%s::text[]) OR l.parent_id::text = ANY(%s::text[]))
			)`, b.bind(labelIDs), b.bind(labelIDs)))
		}
	}
	if assignee := trimOptionalString(params.AssigneeUserID); assignee != nil {
		conds = append(conds, fmt.Sprintf("assignee_user_id = %s", b.bind(*assignee)))
	}
	if assignee := trimOptionalString(params.AssigneeAgentID); assignee != nil {
		conds = append(conds, fmt.Sprintf("assignee_agent_id = %s", b.bind(*assignee)))
	}
	if creator := trimOptionalString(params.CreatedByUserID); creator != nil {
		conds = append(conds, fmt.Sprintf("created_by_user_id = %s", b.bind(*creator)))
	}
	if params.Visibility != nil {
		visibility := strings.TrimSpace(*params.Visibility)
		if !core.IsTaskVisibility(visibility) {
			return nil, fmt.Errorf("%w: task visibility must be private or public", ErrInvalidInput)
		}
		conds = append(conds, fmt.Sprintf("visibility = %s", b.bind(visibility)))
	}
	if params.Automated != nil {
		if *params.Automated {
			conds = append(conds, liveAutomationSQL)
		} else {
			conds = append(conds, "("+liveAutomationSQL+") IS NOT TRUE")
		}
	}
	if search := strings.TrimSpace(params.Search); search != "" {
		pattern := "%" + escapeLikePattern(search) + "%"
		patternExpr := b.bind(pattern)
		conds = append(conds, fmt.Sprintf(`(
			COALESCE(name, '') ILIKE %s ESCAPE '\'
			OR identifier ILIKE %s ESCAPE '\'
			OR COALESCE(description, '') ILIKE %s ESCAPE '\'
			OR instruction ILIKE %s ESCAPE '\'
		)`, patternExpr, patternExpr, patternExpr, patternExpr))
	}
	if params.CreatedAfter != nil {
		conds = append(conds, fmt.Sprintf("created_at >= %s", b.bind(*params.CreatedAfter)))
	}
	if params.CreatedBefore != nil {
		conds = append(conds, fmt.Sprintf("created_at < %s", b.bind(*params.CreatedBefore)))
	}
	if params.UpdatedAfter != nil {
		conds = append(conds, fmt.Sprintf("updated_at >= %s", b.bind(*params.UpdatedAfter)))
	}
	if params.UpdatedBefore != nil {
		conds = append(conds, fmt.Sprintf("updated_at < %s", b.bind(*params.UpdatedBefore)))
	}
	return conds, nil
}

// List returns visible tasks with filters and offset pagination, newest first
// with seq as a deterministic tie-breaker.
func (s *TaskStore) List(ctx context.Context, params TaskListParams) (TaskListResult, error) {
	if err := s.ready("list tasks"); err != nil {
		return TaskListResult{}, err
	}
	if err := contextError("list tasks", ctx); err != nil {
		return TaskListResult{}, err
	}
	if err := mapKnownError("authorize list tasks", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return TaskListResult{}, err
	}
	if params.Limit < 0 || params.Offset < 0 {
		return TaskListResult{}, fmt.Errorf("%w: limit and offset must be non-negative", ErrInvalidInput)
	}
	if params.Limit == 0 {
		params.Limit = core.TaskDefaultPageLimit
	}
	if params.Limit > core.TaskMaxPageLimit {
		return TaskListResult{}, fmt.Errorf("%w: limit must be at most %d", ErrInvalidInput, core.TaskMaxPageLimit)
	}
	orderColumn := "created_at"
	if params.OrderBy == "updatedAt" {
		orderColumn = "updated_at"
	}

	countBuilder := &taskSQLBuilder{}
	conds, err := s.buildTaskListConditions(countBuilder, params)
	if err != nil {
		return TaskListResult{}, err
	}
	var total int64
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM tasks WHERE "+strings.Join(conds, " AND "),
		countBuilder.args...,
	).Scan(&total); err != nil {
		return TaskListResult{}, mapKnownError("count tasks", ctx, err)
	}

	listBuilder := &taskSQLBuilder{}
	conds, err = s.buildTaskListConditions(listBuilder, params)
	if err != nil {
		return TaskListResult{}, err
	}
	limitExpr := listBuilder.bind(params.Limit)
	offsetExpr := listBuilder.bind(params.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM tasks
		WHERE %s
		ORDER BY %s DESC, seq DESC
		LIMIT %s OFFSET %s`,
		taskColumns, strings.Join(conds, " AND "), orderColumn, limitExpr, offsetExpr),
		listBuilder.args...,
	)
	if err != nil {
		return TaskListResult{}, mapKnownError("list tasks", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TaskRecord, 0)
	for rows.Next() {
		rec, scanErr := scanTask(rows)
		if scanErr != nil {
			return TaskListResult{}, mapKnownError("scan task", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return TaskListResult{}, mapKnownError("iterate tasks", ctx, err)
	}
	return TaskListResult{Items: items, Total: total}, nil
}
