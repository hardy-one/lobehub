package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// TaskAdapterOption customizes TaskAdapter.
type TaskAdapterOption func(*TaskAdapter)

// WithTaskClock overrides the clock used by the scoped task stores.
func WithTaskClock(now func() time.Time) TaskAdapterOption {
	return func(a *TaskAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// TaskAdapter implements tools.TaskPort over the workspace task, label,
// comment, dependency and member stores.
type TaskAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.TaskPort = (*TaskAdapter)(nil)

// NewTaskAdapter builds the real task tool port over db.
func NewTaskAdapter(db *sql.DB, opts ...TaskAdapterOption) *TaskAdapter {
	adapter := &TaskAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *TaskAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	return nil
}

type taskStores struct {
	tasks    *store.TaskStore
	labels   *store.TaskLabelStore
	comments *store.TaskCommentStore
	members  *store.WorkspaceMemberStore
}

func (a *TaskAdapter) stores(scope tools.Scope) (*taskStores, error) {
	options, err := workspaceTaskOptions(scope, a.now)
	if err != nil {
		return nil, err
	}
	return &taskStores{
		tasks: store.NewTaskStore(a.db, options),
		labels: store.NewTaskLabelStore(a.db, store.TaskLabelStoreOptions{
			UserID:      options.UserID,
			WorkspaceID: options.WorkspaceID,
			Clock:       options.Clock,
		}),
		comments: store.NewTaskCommentStore(a.db, options),
		members: store.NewWorkspaceMemberStore(a.db, store.WorkspaceMemberStoreOptions{
			UserID:      options.UserID,
			WorkspaceID: options.WorkspaceID,
			Clock:       options.Clock,
		}),
	}, nil
}

func taskPriorityPtr(value *int) (*int32, error) {
	if value == nil {
		return nil, nil
	}
	if *value < 0 || *value > 4 {
		return nil, tools.ErrInvalidInput
	}
	converted := int32(*value)
	return &converted, nil
}

func taskStringConfig(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	value, _ := config[key].(string)
	return value
}

func taskCloneConfig(config map[string]any) map[string]any {
	if config == nil {
		return map[string]any{}
	}
	copied := make(map[string]any, len(config))
	for key, value := range config {
		copied[key] = value
	}
	return copied
}

func taskRecordFromStore(record *store.TaskRecord) tools.TaskRecord {
	if record == nil {
		return tools.TaskRecord{}
	}
	return tools.TaskRecord{
		ID:              record.ID,
		Identifier:      record.Identifier,
		Name:            workspaceStringValue(record.Name),
		Description:     workspaceStringValue(record.Description),
		Instruction:     record.Instruction,
		Status:          record.Status,
		Priority:        workspaceInt32Value(record.Priority),
		AssigneeAgentID: workspaceStringValue(record.AssigneeAgentID),
		AssigneeUserID:  workspaceStringValue(record.AssigneeUserID),
		Model:           taskStringConfig(record.Config, "model"),
		Provider:        taskStringConfig(record.Config, "provider"),
		SortOrder:       workspaceInt32Value(record.SortOrder),
		Error:           workspaceStringValue(record.Error),
		CreatedAt:       formatWorkspaceToolTime(record.CreatedAt),
		UpdatedAt:       formatWorkspaceToolTime(record.UpdatedAt),
	}
}

func (a *TaskAdapter) enrichTask(
	ctx context.Context,
	stores *taskStores,
	record *store.TaskRecord,
	includeLabels bool,
) (tools.TaskRecord, error) {
	out := taskRecordFromStore(record)
	if record == nil {
		return out, nil
	}
	if record.ParentTaskID != nil && strings.TrimSpace(*record.ParentTaskID) != "" {
		parent, err := stores.tasks.FindByID(ctx, *record.ParentTaskID)
		if err != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(err)
		}
		if parent != nil {
			out.ParentIdentifier = parent.Identifier
		}
	}
	if includeLabels {
		labels, err := stores.labels.GetTaskLabels(ctx, record.ID)
		if err != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(err)
		}
		out.Labels = make([]string, 0, len(labels))
		for _, label := range labels {
			if label != nil && label.Name != "" {
				out.Labels = append(out.Labels, label.Name)
			}
		}
	}
	return out, nil
}

func resolveTaskReferences(
	ctx context.Context,
	tasks *store.TaskStore,
	references []string,
) ([]string, error) {
	seen := make(map[string]struct{}, len(references))
	out := make([]string, 0, len(references))
	for _, raw := range references {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			return nil, tools.ErrInvalidInput
		}
		task, err := tasks.FindByReference(ctx, ref)
		if err != nil {
			return nil, mapWorkspaceToolError(err)
		}
		if task == nil {
			return nil, tools.ErrNotFound
		}
		if _, ok := seen[task.ID]; ok {
			continue
		}
		seen[task.ID] = struct{}{}
		out = append(out, task.ID)
	}
	return out, nil
}

func resolveTaskLabelIDs(
	ctx context.Context,
	labels *store.TaskLabelStore,
	names []string,
	allowGroups bool,
) ([]string, error) {
	registry, err := labels.List(ctx)
	if err != nil {
		return nil, mapWorkspaceToolError(err)
	}
	groups := map[string]*store.TaskLabelRecord{}
	byName := map[string]*store.TaskLabelRecord{}
	byPath := map[string]*store.TaskLabelRecord{}
	for _, label := range registry {
		if label == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(label.Name))
		if label.IsGroup {
			groups[key] = label
			continue
		}
		byName[key] = label
	}
	for _, label := range registry {
		if label == nil || label.IsGroup || label.ParentID == nil {
			continue
		}
		for _, group := range registry {
			if group != nil && group.IsGroup && group.ID == *label.ParentID {
				path := strings.ToLower(strings.TrimSpace(group.Name)) + "/" + strings.ToLower(strings.TrimSpace(label.Name))
				byPath[path] = label
				break
			}
		}
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		var resolved *store.TaskLabelRecord
		if allowGroups {
			resolved = groups[lower]
		}
		if resolved == nil {
			resolved = byPath[lower]
		}
		if resolved == nil {
			resolved = byName[lower]
		}
		if resolved == nil {
			return nil, fmt.Errorf("%w: unknown task label %q", tools.ErrNotFound, raw)
		}
		if _, ok := seen[resolved.ID]; ok {
			continue
		}
		seen[resolved.ID] = struct{}{}
		out = append(out, resolved.ID)
	}
	return out, nil
}

func (a *TaskAdapter) validateAssignee(
	ctx context.Context,
	scope tools.Scope,
	stores *taskStores,
	agentID, userID string,
) error {
	if strings.TrimSpace(agentID) != "" {
		if err := agentVisibleInScope(ctx, a.db, scope, agentID); err != nil {
			return err
		}
	}
	if uid := strings.TrimSpace(userID); uid != "" {
		if scope.WorkspaceID == "" {
			if uid != strings.TrimSpace(scope.UserID) {
				return tools.ErrNotFound
			}
			return nil
		}
		member, err := stores.members.GetMember(ctx, scope.WorkspaceID, uid)
		if err != nil {
			return mapWorkspaceToolError(err)
		}
		if member == nil {
			return tools.ErrNotFound
		}
	}
	return nil
}

// CreateTask creates one task in caller scope.
func (a *TaskAdapter) CreateTask(
	ctx context.Context,
	scope tools.Scope,
	input tools.TaskCreateInput,
) (tools.TaskRecord, error) {
	if err := a.ready(); err != nil {
		return tools.TaskRecord{}, err
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskRecord{}, err
	}
	name := strings.TrimSpace(input.Name)
	instruction := strings.TrimSpace(input.Instruction)
	if name == "" || instruction == "" {
		return tools.TaskRecord{}, tools.ErrInvalidInput
	}
	if strings.TrimSpace(input.Provider) != "" && strings.TrimSpace(input.Model) == "" {
		return tools.TaskRecord{}, tools.ErrInvalidInput
	}
	if err := a.validateAssignee(ctx, scope, stores, input.AssigneeAgentID, input.AssigneeUserID); err != nil {
		return tools.TaskRecord{}, err
	}
	var parentID *string
	if strings.TrimSpace(input.ParentIdentifier) != "" {
		parent, findErr := stores.tasks.FindByReference(ctx, input.ParentIdentifier)
		if findErr != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(findErr)
		}
		if parent == nil {
			return tools.TaskRecord{}, tools.ErrNotFound
		}
		parentID = &parent.ID
	}
	priority, err := taskPriorityPtr(input.Priority)
	if err != nil {
		return tools.TaskRecord{}, err
	}
	var sortOrder *int32
	if input.SortOrder != nil {
		value := int32(*input.SortOrder)
		sortOrder = &value
	}
	config := map[string]any{}
	if strings.TrimSpace(input.Model) != "" {
		config["model"] = strings.TrimSpace(input.Model)
	}
	if strings.TrimSpace(input.Provider) != "" {
		config["provider"] = strings.TrimSpace(input.Provider)
	}
	if len(config) == 0 {
		config = nil
	}
	var labelIDs []string
	if len(input.Labels) > 0 {
		labelIDs, err = resolveTaskLabelIDs(ctx, stores.labels, input.Labels, false)
		if err != nil {
			return tools.TaskRecord{}, err
		}
	}
	created, createErr := stores.tasks.Create(ctx, store.CreateTaskInput{
		Name:             &name,
		Instruction:      instruction,
		AssigneeAgentID:  workspaceStringPtr(input.AssigneeAgentID),
		AssigneeUserID:   workspaceStringPtr(input.AssigneeUserID),
		ParentTaskID:     parentID,
		Priority:         priority,
		SortOrder:        sortOrder,
		Config:           config,
		ProjectID:        nil,
		Description:      nil,
		Status:           "",
		Visibility:       "",
		CreatedByAgentID: workspaceStringPtr(scope.AgentID),
	})
	if createErr != nil {
		return tools.TaskRecord{}, mapWorkspaceToolError(createErr)
	}
	if len(labelIDs) > 0 {
		if _, attachErr := stores.labels.Attach(ctx, created.ID, labelIDs); attachErr != nil {
			_, _ = stores.tasks.Delete(ctx, created.ID)
			return tools.TaskRecord{}, mapWorkspaceToolError(attachErr)
		}
	}
	return a.enrichTask(ctx, stores, created, true)
}

func taskListFilterFromTool(
	ctx context.Context,
	stores *taskStores,
	filter tools.TaskListFilter,
) (store.TaskListParams, error) {
	params := store.TaskListParams{
		Limit:           filter.Limit,
		Offset:          filter.Offset,
		AssigneeAgentID: workspaceStringPtr(filter.AssigneeAgentID),
		OrderBy:         "createdAt",
	}
	if filter.TopLevelOnly {
		params.ParentTaskID = store.ClearOptional[*string]()
	}
	if strings.TrimSpace(filter.ParentIdentifier) != "" {
		parent, err := stores.tasks.FindByReference(ctx, filter.ParentIdentifier)
		if err != nil {
			return store.TaskListParams{}, mapWorkspaceToolError(err)
		}
		if parent == nil {
			return store.TaskListParams{}, tools.ErrNotFound
		}
		params.ParentTaskID = store.SetOptional(&parent.ID)
	}
	if len(filter.Labels) > 0 {
		labelIDs, err := resolveTaskLabelIDs(ctx, stores.labels, filter.Labels, true)
		if err != nil {
			return store.TaskListParams{}, err
		}
		params.LabelIDs = labelIDs
	}
	if len(filter.Priorities) > 0 {
		params.Priorities = make([]int32, 0, len(filter.Priorities))
		for _, priority := range filter.Priorities {
			if priority < 0 || priority > 4 {
				return store.TaskListParams{}, tools.ErrInvalidInput
			}
			params.Priorities = append(params.Priorities, int32(priority))
		}
	}
	if len(filter.Statuses) > 0 {
		params.Statuses = append([]string(nil), filter.Statuses...)
	}
	return params, nil
}

// ListTasks lists visible tasks with the supplied filters.
func (a *TaskAdapter) ListTasks(
	ctx context.Context,
	scope tools.Scope,
	filter tools.TaskListFilter,
) (tools.TaskListResult, error) {
	if err := a.ready(); err != nil {
		return tools.TaskListResult{}, err
	}
	if filter.Limit < 1 || filter.Limit > 100 || filter.Offset < 0 {
		return tools.TaskListResult{}, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskListResult{}, err
	}
	params, err := taskListFilterFromTool(ctx, stores, filter)
	if err != nil {
		return tools.TaskListResult{}, err
	}
	result, listErr := stores.tasks.List(ctx, params)
	if listErr != nil {
		return tools.TaskListResult{}, mapWorkspaceToolError(listErr)
	}
	tasks := make([]tools.TaskRecord, 0, len(result.Items))
	for _, record := range result.Items {
		enriched, enrichErr := a.enrichTask(ctx, stores, record, true)
		if enrichErr != nil {
			return tools.TaskListResult{}, enrichErr
		}
		tasks = append(tasks, enriched)
	}
	return tools.TaskListResult{Tasks: tasks, Total: int(result.Total)}, nil
}

// GetTask returns one visible task by id or identifier.
func (a *TaskAdapter) GetTask(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
) (tools.TaskRecord, error) {
	if err := a.ready(); err != nil {
		return tools.TaskRecord{}, err
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return tools.TaskRecord{}, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskRecord{}, err
	}
	record, findErr := stores.tasks.FindByReference(ctx, identifier)
	if findErr != nil {
		return tools.TaskRecord{}, mapWorkspaceToolError(findErr)
	}
	if record == nil {
		return tools.TaskRecord{}, tools.ErrNotFound
	}
	return a.enrichTask(ctx, stores, record, true)
}

func taskPatchString(value any, field string) (store.Optional[*string], error) {
	if value == nil {
		return store.ClearOptional[*string](), nil
	}
	text, ok := value.(string)
	if !ok {
		return store.Optional[*string]{}, fmt.Errorf("%w: %s must be a string or null", tools.ErrInvalidInput, field)
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return store.Optional[*string]{}, fmt.Errorf("%w: %s must not be blank", tools.ErrInvalidInput, field)
	}
	return store.SetOptional(&trimmed), nil
}

func taskPatchStringList(value any, field string) ([]string, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, fmt.Errorf("%w: %s must contain non-blank strings", tools.ErrInvalidInput, field)
			}
			out = append(out, text)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: %s must be an array", tools.ErrInvalidInput, field)
	}
}

func taskPatchInt(value any, field string, min, max int) (int, error) {
	switch typed := value.(type) {
	case int:
		if typed < min || typed > max {
			return 0, tools.ErrInvalidInput
		}
		return typed, nil
	case int32:
		if int(typed) < min || int(typed) > max {
			return 0, tools.ErrInvalidInput
		}
		return int(typed), nil
	case int64:
		if typed < int64(min) || typed > int64(max) {
			return 0, tools.ErrInvalidInput
		}
		return int(typed), nil
	case float64:
		if typed != float64(int(typed)) || int(typed) < min || int(typed) > max {
			return 0, tools.ErrInvalidInput
		}
		return int(typed), nil
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < int64(min) || parsed > int64(max) {
			return 0, tools.ErrInvalidInput
		}
		return int(parsed), nil
	default:
		return 0, fmt.Errorf("%w: %s must be an integer", tools.ErrInvalidInput, field)
	}
}

func taskModelConfigPatch(
	current map[string]any,
	patch map[string]any,
) (map[string]any, bool, error) {
	modelRaw, hasModel := patch["model"]
	providerRaw, hasProvider := patch["provider"]
	if !hasModel && !hasProvider {
		return nil, false, nil
	}
	config := taskCloneConfig(current)
	if hasModel {
		if modelRaw == nil {
			delete(config, "model")
			if !hasProvider {
				delete(config, "provider")
			}
		} else {
			model, ok := modelRaw.(string)
			if !ok || strings.TrimSpace(model) == "" {
				return nil, false, fmt.Errorf("%w: model must be a non-blank string or null", tools.ErrInvalidInput)
			}
			config["model"] = strings.TrimSpace(model)
			if !hasProvider {
				delete(config, "provider")
			}
		}
	}
	if hasProvider {
		if providerRaw == nil {
			delete(config, "provider")
		} else {
			provider, ok := providerRaw.(string)
			if !ok || strings.TrimSpace(provider) == "" {
				return nil, false, fmt.Errorf("%w: provider must be a non-blank string or null", tools.ErrInvalidInput)
			}
			config["provider"] = strings.TrimSpace(provider)
		}
	}
	if taskStringConfig(config, "model") == "" && taskStringConfig(config, "provider") != "" {
		return nil, false, fmt.Errorf("%w: provider needs a model", tools.ErrInvalidInput)
	}
	return config, true, nil
}

// UpdateTask patches one visible task, including labels and dependencies.
func (a *TaskAdapter) UpdateTask(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
	patch map[string]any,
) (tools.TaskRecord, error) {
	if err := a.ready(); err != nil {
		return tools.TaskRecord{}, err
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" || len(patch) == 0 {
		return tools.TaskRecord{}, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskRecord{}, err
	}
	current, findErr := stores.tasks.FindByReference(ctx, identifier)
	if findErr != nil {
		return tools.TaskRecord{}, mapWorkspaceToolError(findErr)
	}
	if current == nil {
		return tools.TaskRecord{}, tools.ErrNotFound
	}

	var update store.TaskUpdate
	hasUpdate := false
	if raw, ok := patch["name"]; ok {
		value, err := taskPatchString(raw, "name")
		if err != nil || value.Value == nil {
			if err != nil {
				return tools.TaskRecord{}, err
			}
			return tools.TaskRecord{}, tools.ErrInvalidInput
		}
		update.Name = value
		hasUpdate = true
	}
	if raw, ok := patch["description"]; ok {
		if raw == nil {
			update.Description = store.ClearOptional[*string]()
		} else {
			text, ok := raw.(string)
			if !ok {
				return tools.TaskRecord{}, tools.ErrInvalidInput
			}
			update.Description = store.SetOptional(&text)
		}
		hasUpdate = true
	}
	if raw, ok := patch["instruction"]; ok {
		text, ok := raw.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return tools.TaskRecord{}, tools.ErrInvalidInput
		}
		update.Instruction = store.SetOptional(text)
		hasUpdate = true
	}
	if raw, ok := patch["priority"]; ok {
		priority, err := taskPatchInt(raw, "priority", 0, 4)
		if err != nil {
			return tools.TaskRecord{}, err
		}
		converted := int32(priority)
		update.Priority = store.SetOptional(&converted)
		hasUpdate = true
	}
	if raw, ok := patch["assigneeAgentId"]; ok {
		value, err := taskPatchString(raw, "assigneeAgentId")
		if err != nil {
			return tools.TaskRecord{}, err
		}
		if value.Value != nil {
			if err := agentVisibleInScope(ctx, a.db, scope, *value.Value); err != nil {
				return tools.TaskRecord{}, err
			}
		}
		update.AssigneeAgentID = value
		hasUpdate = true
	}
	if raw, ok := patch["assigneeUserId"]; ok {
		value, err := taskPatchString(raw, "assigneeUserId")
		if err != nil {
			return tools.TaskRecord{}, err
		}
		if value.Value != nil {
			if err := a.validateAssignee(ctx, scope, stores, "", *value.Value); err != nil {
				return tools.TaskRecord{}, err
			}
		}
		update.AssigneeUserID = value
		hasUpdate = true
	}
	if raw, ok := patch["parentIdentifier"]; ok {
		if raw == nil {
			update.ParentTaskID = store.ClearOptional[*string]()
		} else {
			ref, ok := raw.(string)
			if !ok || strings.TrimSpace(ref) == "" {
				return tools.TaskRecord{}, tools.ErrInvalidInput
			}
			parent, findErr := stores.tasks.FindByReference(ctx, ref)
			if findErr != nil {
				return tools.TaskRecord{}, mapWorkspaceToolError(findErr)
			}
			if parent == nil {
				return tools.TaskRecord{}, tools.ErrNotFound
			}
			update.ParentTaskID = store.SetOptional(&parent.ID)
		}
		hasUpdate = true
	}
	if config, changed, err := taskModelConfigPatch(current.Config, patch); err != nil {
		return tools.TaskRecord{}, err
	} else if changed {
		update.Config = store.SetOptional(config)
		hasUpdate = true
	}

	var addLabels, removeLabels []string
	var errLabel error
	if raw, ok := patch["addLabels"]; ok {
		names, err := taskPatchStringList(raw, "addLabels")
		if err != nil {
			return tools.TaskRecord{}, err
		}
		addLabels, errLabel = resolveTaskLabelIDs(ctx, stores.labels, names, false)
		if errLabel != nil {
			return tools.TaskRecord{}, errLabel
		}
	}
	if raw, ok := patch["removeLabels"]; ok {
		names, err := taskPatchStringList(raw, "removeLabels")
		if err != nil {
			return tools.TaskRecord{}, err
		}
		removeLabels, errLabel = resolveTaskLabelIDs(ctx, stores.labels, names, false)
		if errLabel != nil {
			return tools.TaskRecord{}, errLabel
		}
	}
	var addDeps, removeDeps []string
	if raw, ok := patch["addDependencies"]; ok {
		refs, err := taskPatchStringList(raw, "addDependencies")
		if err != nil {
			return tools.TaskRecord{}, err
		}
		addDeps, err = resolveTaskReferences(ctx, stores.tasks, refs)
		if err != nil {
			return tools.TaskRecord{}, err
		}
	}
	if raw, ok := patch["removeDependencies"]; ok {
		refs, err := taskPatchStringList(raw, "removeDependencies")
		if err != nil {
			return tools.TaskRecord{}, err
		}
		removeDeps, err = resolveTaskReferences(ctx, stores.tasks, refs)
		if err != nil {
			return tools.TaskRecord{}, err
		}
	}

	updated := current
	if hasUpdate {
		next, updateErr := stores.tasks.Update(ctx, current.ID, update)
		if updateErr != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(updateErr)
		}
		updated = next
	}
	if len(addLabels) > 0 {
		if _, attachErr := stores.labels.Attach(ctx, current.ID, addLabels); attachErr != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(attachErr)
		}
	}
	if len(removeLabels) > 0 {
		if _, detachErr := stores.labels.Detach(ctx, current.ID, removeLabels); detachErr != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(detachErr)
		}
	}
	for _, dependencyID := range addDeps {
		if _, addErr := stores.tasks.AddDependency(ctx, store.AddTaskDependencyInput{
			TaskID:      current.ID,
			DependsOnID: dependencyID,
			Type:        "blocks",
		}); addErr != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(addErr)
		}
	}
	for _, dependencyID := range removeDeps {
		if _, removeErr := stores.tasks.RemoveDependency(ctx, current.ID, dependencyID); removeErr != nil {
			return tools.TaskRecord{}, mapWorkspaceToolError(removeErr)
		}
	}
	return a.enrichTask(ctx, stores, updated, true)
}

// UpdateTaskStatus applies a task status transition.
func (a *TaskAdapter) UpdateTaskStatus(
	ctx context.Context,
	scope tools.Scope,
	identifier, status string, errorMessage *string,
) (tools.TaskRecord, error) {
	if err := a.ready(); err != nil {
		return tools.TaskRecord{}, err
	}
	identifier = strings.TrimSpace(identifier)
	status = strings.TrimSpace(status)
	if identifier == "" || status == "" {
		return tools.TaskRecord{}, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskRecord{}, err
	}
	current, findErr := stores.tasks.FindByReference(ctx, identifier)
	if findErr != nil {
		return tools.TaskRecord{}, mapWorkspaceToolError(findErr)
	}
	if current == nil {
		return tools.TaskRecord{}, tools.ErrNotFound
	}
	update := store.TaskUpdate{Status: store.SetOptional(status)}
	if errorMessage != nil {
		update.Error = store.SetOptional(errorMessage)
	} else if status != "failed" {
		update.Error = store.ClearOptional[*string]()
	}
	updated, updateErr := stores.tasks.Update(ctx, current.ID, update)
	if updateErr != nil {
		return tools.TaskRecord{}, mapWorkspaceToolError(updateErr)
	}
	return a.enrichTask(ctx, stores, updated, true)
}

// DeleteTask hard-deletes one visible task.
func (a *TaskAdapter) DeleteTask(
	ctx context.Context,
	scope tools.Scope,
	identifier string,
) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return false, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return false, err
	}
	current, findErr := stores.tasks.FindByReference(ctx, identifier)
	if findErr != nil {
		return false, mapWorkspaceToolError(findErr)
	}
	if current == nil {
		return false, nil
	}
	deleted, deleteErr := stores.tasks.Delete(ctx, current.ID)
	if deleteErr != nil {
		return false, mapWorkspaceToolError(deleteErr)
	}
	return deleted, nil
}

func taskCommentFromStore(record *store.TaskCommentRecord) tools.TaskComment {
	if record == nil {
		return tools.TaskComment{}
	}
	authorID := workspaceStringValue(record.AuthorUserID)
	if authorID == "" {
		authorID = workspaceStringValue(record.AuthorAgentID)
	}
	return tools.TaskComment{
		ID:        record.ID,
		TaskID:    record.TaskID,
		Content:   record.Content,
		AuthorID:  authorID,
		CreatedAt: formatWorkspaceToolTime(record.CreatedAt),
		UpdatedAt: formatWorkspaceToolTime(record.UpdatedAt),
	}
}

// AddTaskComment appends a comment to one visible task.
func (a *TaskAdapter) AddTaskComment(
	ctx context.Context,
	scope tools.Scope,
	identifier, content string,
) (tools.TaskComment, error) {
	if err := a.ready(); err != nil {
		return tools.TaskComment{}, err
	}
	if strings.TrimSpace(identifier) == "" || strings.TrimSpace(content) == "" {
		return tools.TaskComment{}, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskComment{}, err
	}
	task, findErr := stores.tasks.FindByReference(ctx, identifier)
	if findErr != nil {
		return tools.TaskComment{}, mapWorkspaceToolError(findErr)
	}
	if task == nil {
		return tools.TaskComment{}, tools.ErrNotFound
	}
	record, createErr := stores.comments.CreateComment(ctx, store.CreateTaskCommentInput{
		TaskID:        task.ID,
		Content:       content,
		AuthorAgentID: workspaceStringPtr(scope.AgentID),
	})
	if createErr != nil {
		return tools.TaskComment{}, mapWorkspaceToolError(createErr)
	}
	return taskCommentFromStore(record), nil
}

// UpdateTaskComment replaces one visible comment's content.
func (a *TaskAdapter) UpdateTaskComment(
	ctx context.Context,
	scope tools.Scope,
	commentID, content string,
) (tools.TaskComment, error) {
	if err := a.ready(); err != nil {
		return tools.TaskComment{}, err
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" || strings.TrimSpace(content) == "" {
		return tools.TaskComment{}, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return tools.TaskComment{}, err
	}
	existing, findErr := stores.comments.FindCommentByID(ctx, commentID)
	if findErr != nil {
		return tools.TaskComment{}, mapWorkspaceToolError(findErr)
	}
	if existing == nil {
		return tools.TaskComment{}, tools.ErrNotFound
	}
	updated, updateErr := stores.comments.UpdateComment(ctx, store.UpdateTaskCommentInput{
		TaskID:    existing.TaskID,
		CommentID: commentID,
		Content:   content,
	})
	if updateErr != nil {
		return tools.TaskComment{}, mapWorkspaceToolError(updateErr)
	}
	return taskCommentFromStore(updated), nil
}

// DeleteTaskComment removes one visible comment.
func (a *TaskAdapter) DeleteTaskComment(
	ctx context.Context,
	scope tools.Scope,
	commentID string,
) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" {
		return false, tools.ErrInvalidInput
	}
	stores, err := a.stores(scope)
	if err != nil {
		return false, err
	}
	existing, findErr := stores.comments.FindCommentByID(ctx, commentID)
	if findErr != nil {
		return false, mapWorkspaceToolError(findErr)
	}
	if existing == nil {
		return false, nil
	}
	deleted, deleteErr := stores.comments.DeleteComment(ctx, existing.TaskID, commentID)
	if deleteErr != nil {
		return false, mapWorkspaceToolError(deleteErr)
	}
	return deleted, nil
}

func taskMemberMatches(member tools.WorkspaceMember, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	values := []string{member.UserID, member.Name, member.Email, member.Handle, member.Role}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}

// ListWorkspaceMembers lists assignable workspace members (or the caller in
// personal scope).
func (a *TaskAdapter) ListWorkspaceMembers(
	ctx context.Context,
	scope tools.Scope,
	query string,
	limit int,
) ([]tools.WorkspaceMember, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		return nil, tools.ErrInvalidInput
	}
	if workspaceID == nil {
		member := tools.WorkspaceMember{UserID: userID}
		if !taskMemberMatches(member, query) {
			return []tools.WorkspaceMember{}, nil
		}
		return []tools.WorkspaceMember{member}, nil
	}
	stores, err := a.stores(scope)
	if err != nil {
		return nil, err
	}
	records, listErr := stores.members.ListMembers(ctx, *workspaceID, store.ListMembersOptions{})
	if listErr != nil {
		return nil, mapWorkspaceToolError(listErr)
	}
	userIDs := make([]string, 0, len(records))
	for _, record := range records {
		userIDs = append(userIDs, record.UserID)
	}
	nicknames, nickErr := stores.members.GetNicknames(ctx, *workspaceID, userIDs)
	if nickErr != nil {
		return nil, mapWorkspaceToolError(nickErr)
	}
	members := make([]tools.WorkspaceMember, 0, len(records))
	for _, record := range records {
		member := tools.WorkspaceMember{
			UserID: record.UserID,
			Name:   nicknames[record.UserID],
			Role:   record.Role,
		}
		if !taskMemberMatches(member, query) {
			continue
		}
		members = append(members, member)
	}
	sort.SliceStable(members, func(i, j int) bool {
		return members[i].UserID < members[j].UserID
	})
	if len(members) > limit {
		members = members[:limit]
	}
	return members, nil
}
