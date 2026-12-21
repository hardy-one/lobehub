package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// BriefAdapterOption customizes BriefAdapter.
type BriefAdapterOption func(*BriefAdapter)

// WithBriefClock overrides the clock used by the brief and task stores.
func WithBriefClock(now func() time.Time) BriefAdapterOption {
	return func(a *BriefAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// BriefAdapter implements tools.BriefPort over the workspace task store and
// the briefs table. Briefs remain per-user notifications scoped to the
// caller's verified workspace (or personal scope).
type BriefAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.BriefPort = (*BriefAdapter)(nil)

// NewBriefAdapter builds the real brief tool port over db.
func NewBriefAdapter(db *sql.DB, opts ...BriefAdapterOption) *BriefAdapter {
	adapter := &BriefAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *BriefAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

func briefAllowedType(value string) bool {
	return value == "decision" || value == "result" || value == "insight"
}

func briefAllowedPriority(value string) bool {
	return value == "urgent" || value == "normal" || value == "info"
}

func (a *BriefAdapter) taskStoreFor(scope tools.Scope) (*store.TaskStore, error) {
	options, err := workspaceTaskOptions(scope, a.now)
	if err != nil {
		return nil, err
	}
	return store.NewTaskStore(a.db, options), nil
}

func (a *BriefAdapter) resolveTask(
	ctx context.Context,
	scope tools.Scope,
	taskID string,
) (*store.TaskStore, *store.TaskRecord, error) {
	tasks, err := a.taskStoreFor(scope)
	if err != nil {
		return nil, nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		if err := tasks.AuthorizeScope(ctx, false); err != nil {
			return nil, nil, mapWorkspaceToolError(err)
		}
		return tasks, nil, nil
	}
	record, err := tasks.FindByID(ctx, taskID)
	if err != nil {
		return nil, nil, mapWorkspaceToolError(err)
	}
	if record == nil {
		if strings.TrimSpace(scope.WorkspaceID) == "" {
			// Recover the task's workspace like resolveTaskWorkspaceId when the
			// run scope dropped workspaceId; membership is still required.
			var taskWorkspace sql.NullString
			lookupErr := a.db.QueryRowContext(ctx, `
				SELECT workspace_id FROM tasks
				WHERE id = $1 AND is_deleted IS NOT TRUE
				LIMIT 1`, taskID).Scan(&taskWorkspace)
			if lookupErr == nil && taskWorkspace.Valid && strings.TrimSpace(taskWorkspace.String) != "" {
				var one int
				memberErr := a.db.QueryRowContext(ctx, `
					SELECT 1 FROM workspace_members
					WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
					LIMIT 1`, taskWorkspace.String, scope.UserID).Scan(&one)
				if memberErr != nil {
					if memberErr == sql.ErrNoRows {
						return nil, nil, tools.ErrPermissionDenied
					}
					return nil, nil, mapWorkspaceToolError(memberErr)
				}
				recovered := scope
				recovered.WorkspaceID = taskWorkspace.String
				tasks, err = a.taskStoreFor(recovered)
				if err != nil {
					return nil, nil, err
				}
				record, err = tasks.FindByID(ctx, taskID)
				if err != nil {
					return nil, nil, mapWorkspaceToolError(err)
				}
			}
		}
	}
	if record == nil {
		return nil, nil, tools.ErrNotFound
	}
	return tasks, record, nil
}

func (a *BriefAdapter) insertBrief(
	ctx context.Context,
	scope tools.Scope,
	workspaceID *string,
	briefType, priority, title, summary string,
	actions any,
	metadata any,
) (string, error) {
	id, err := kernel.NewPrefixedID(kernel.NamespaceBriefs)
	if err != nil {
		return "", fmt.Errorf("%w: brief id generation unavailable", tools.ErrUnavailable)
	}
	var actionsArg any
	if actions != nil {
		encoded, encodeErr := json.Marshal(actions)
		if encodeErr != nil {
			return "", tools.ErrInvalidInput
		}
		actionsArg = string(encoded)
	}
	var metadataArg any
	if metadata != nil {
		encoded, encodeErr := json.Marshal(metadata)
		if encodeErr != nil {
			return "", tools.ErrInvalidInput
		}
		metadataArg = string(encoded)
	}
	var agentID any
	if value := strings.TrimSpace(scope.AgentID); value != "" {
		agentID = value
	}
	var taskID any
	if value := strings.TrimSpace(scope.TaskID); value != "" {
		taskID = value
	}
	var topicID any
	if value := strings.TrimSpace(scope.TopicID); value != "" {
		topicID = value
	}
	var workspaceArg any
	if workspaceID != nil && strings.TrimSpace(*workspaceID) != "" {
		workspaceArg = strings.TrimSpace(*workspaceID)
	}
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO briefs (
			id, user_id, workspace_id, task_id, topic_id, agent_id,
			type, priority, title, summary, actions, metadata, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12::jsonb, $13)`,
		id.String(),
		scope.UserID,
		workspaceArg,
		taskID,
		topicID,
		agentID,
		briefType,
		priority,
		title,
		summary,
		actionsArg,
		metadataArg,
		a.now().UTC(),
	)
	if err != nil {
		return "", mapWorkspaceToolError(err)
	}
	return id.String(), nil
}

// CreateBrief persists one brief for the caller's current task/topic scope.
func (a *BriefAdapter) CreateBrief(
	ctx context.Context,
	scope tools.Scope,
	input tools.BriefCreateInput,
) (tools.BriefCreateResult, error) {
	if err := a.ready(); err != nil {
		return tools.BriefCreateResult{}, err
	}
	if _, _, err := workspaceScopeReady(scope); err != nil {
		return tools.BriefCreateResult{}, err
	}
	title := strings.TrimSpace(input.Title)
	summary := strings.TrimSpace(input.Summary)
	if title == "" || summary == "" || !briefAllowedType(input.Type) {
		return tools.BriefCreateResult{}, tools.ErrInvalidInput
	}
	priority := strings.TrimSpace(input.Priority)
	if priority == "" {
		priority = "info"
	}
	if !briefAllowedPriority(priority) {
		return tools.BriefCreateResult{}, tools.ErrInvalidInput
	}
	_, task, err := a.resolveTask(ctx, scope, scope.TaskID)
	if err != nil {
		return tools.BriefCreateResult{}, err
	}
	workspaceID, _, err := workspaceScopeReady(scope)
	if err != nil {
		return tools.BriefCreateResult{}, err
	}
	var effectiveWorkspace *string
	if task != nil && task.WorkspaceID != nil && strings.TrimSpace(*task.WorkspaceID) != "" {
		value := strings.TrimSpace(*task.WorkspaceID)
		effectiveWorkspace = &value
	} else if workspaceID != "" {
		value := workspaceID
		effectiveWorkspace = &value
	}
	var actions any
	if input.Type != "result" && len(input.Actions) > 0 {
		actions = input.Actions
	}
	var metadata any
	if input.Type == "decision" && input.Decision != nil {
		metadata = map[string]any{"decision": input.Decision}
	}
	id, err := a.insertBrief(
		ctx, scope, effectiveWorkspace, input.Type, priority, title, summary, actions, metadata,
	)
	if err != nil {
		return tools.BriefCreateResult{}, err
	}
	return tools.BriefCreateResult{ID: id}, nil
}

// RequestCheckpoint pauses the current task (when present) and creates a
// decision brief explaining the checkpoint.
func (a *BriefAdapter) RequestCheckpoint(
	ctx context.Context,
	scope tools.Scope,
	input tools.BriefCheckpointInput,
) (tools.BriefCheckpointResult, error) {
	if err := a.ready(); err != nil {
		return tools.BriefCheckpointResult{}, err
	}
	if _, _, err := workspaceScopeReady(scope); err != nil {
		return tools.BriefCheckpointResult{}, err
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		return tools.BriefCheckpointResult{}, tools.ErrInvalidInput
	}
	tasks, task, err := a.resolveTask(ctx, scope, scope.TaskID)
	if err != nil {
		return tools.BriefCheckpointResult{}, err
	}
	workspaceID, _, err := workspaceScopeReady(scope)
	if err != nil {
		return tools.BriefCheckpointResult{}, err
	}
	var effectiveWorkspace *string
	if task != nil {
		if task.WorkspaceID != nil && strings.TrimSpace(*task.WorkspaceID) != "" {
			value := strings.TrimSpace(*task.WorkspaceID)
			effectiveWorkspace = &value
		} else if workspaceID != "" {
			value := workspaceID
			effectiveWorkspace = &value
		}
		if _, updateErr := tasks.Update(ctx, task.ID, store.TaskUpdate{
			Status: store.SetOptional("paused"),
		}); updateErr != nil {
			return tools.BriefCheckpointResult{}, mapWorkspaceToolError(updateErr)
		}
	} else if workspaceID != "" {
		value := workspaceID
		effectiveWorkspace = &value
	}
	id, err := a.insertBrief(
		ctx, scope, effectiveWorkspace, "decision", "normal",
		"Checkpoint requested", reason, nil, nil,
	)
	if err != nil {
		return tools.BriefCheckpointResult{}, err
	}
	return tools.BriefCheckpointResult{ID: id}, nil
}
