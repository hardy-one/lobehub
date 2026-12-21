package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// GoalAdapterOption customizes GoalAdapter.
type GoalAdapterOption func(*GoalAdapter)

// WithGoalClock overrides the clock used by the scoped goal store.
func WithGoalClock(now func() time.Time) GoalAdapterOption {
	return func(a *GoalAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// GoalAdapter implements tools.GoalPort over the workspace GoalStore. It
// creates the goal aggregate and root problem node; coordinator task dispatch
// remains outside this adapter because it depends on the agent runtime.
type GoalAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.GoalPort = (*GoalAdapter)(nil)

// NewGoalAdapter builds the real goal tool port over db.
func NewGoalAdapter(db *sql.DB, opts ...GoalAdapterOption) *GoalAdapter {
	adapter := &GoalAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *GoalAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: workspace database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func buildGoalRequirement(name string, criteria []tools.GoalCriterion, instruction string) string {
	lines := make([]string, 0, len(criteria))
	for index, item := range criteria {
		line := fmt.Sprintf("%d. **%s**", index+1, item.Title)
		if strings.TrimSpace(item.Description) != "" {
			line += " — " + item.Description
		}
		if strings.TrimSpace(item.Instruction) != "" {
			line += "  \n   *How to judge:* " + item.Instruction
		}
		lines = append(lines, line)
	}
	parts := []string{"## " + name}
	if strings.TrimSpace(instruction) != "" {
		parts = append(parts, "**Scope:** "+instruction)
	}
	parts = append(parts,
		"**Acceptance criteria** — every one must be satisfied with concrete evidence:\n\n"+
			strings.Join(lines, "\n"),
	)
	return strings.Join(parts, "\n\n")
}

func goalScheduleDeadline(raw string) (*string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, tools.ErrInvalidInput
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		value := parsed.UTC().Format(time.RFC3339)
		return &value, nil
	}
	if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
		value := parsed.UTC().Format(time.RFC3339)
		return &value, nil
	}
	return nil, tools.ErrInvalidInput
}

// CreateGoal creates the goal aggregate and its seeded problem node.
func (a *GoalAdapter) CreateGoal(
	ctx context.Context,
	scope tools.Scope,
	input tools.GoalCreateInput,
) (tools.GoalCreateResult, error) {
	if err := a.ready(); err != nil {
		return tools.GoalCreateResult{}, err
	}
	userID, workspaceID, err := workspaceScopeReady(scope)
	if err != nil {
		return tools.GoalCreateResult{}, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	if agentID == "" {
		return tools.GoalCreateResult{}, tools.ErrFailedPrecondition
	}
	name := strings.TrimSpace(input.Name)
	instruction := strings.TrimSpace(input.Instruction)
	if name == "" || instruction == "" || len(input.Criteria) == 0 {
		return tools.GoalCreateResult{}, tools.ErrInvalidInput
	}
	for _, criterion := range input.Criteria {
		if strings.TrimSpace(criterion.Title) == "" {
			return tools.GoalCreateResult{}, tools.ErrInvalidInput
		}
	}
	if err := agentVisibleInScope(ctx, a.db, scope, agentID); err != nil {
		return tools.GoalCreateResult{}, err
	}

	config := map[string]any{}
	if input.MaxIterations != nil {
		attempts := *input.MaxIterations
		if attempts < 2 || attempts > 10 {
			attempts = min(max(attempts, 2), 10)
		}
		config["recovery"] = map[string]any{"maxAttemptsPerTask": attempts}
	}
	if input.Deadline != nil {
		deadline, deadlineErr := goalScheduleDeadline(*input.Deadline)
		if deadlineErr != nil {
			return tools.GoalCreateResult{}, deadlineErr
		}
		if deadline != nil {
			config["schedule"] = map[string]any{"deadline": *deadline}
		}
	}
	if len(config) == 0 {
		config = nil
	}
	var maxTotalCost *string
	if input.MaxTotalCost != nil {
		value := strconv.FormatFloat(*input.MaxTotalCost, 'f', -1, 64)
		maxTotalCost = &value
	}
	requirement := buildGoalRequirement(name, input.Criteria, instruction)
	problemDescription := instruction

	goalStore := store.NewGoalStore(a.db, store.GoalStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	})
	record, createErr := goalStore.Create(ctx, store.CreateGoalInput{
		AgentID:            &agentID,
		Title:              name,
		Requirement:        &requirement,
		ProblemDescription: &problemDescription,
		MaxTotalCost:       maxTotalCost,
		Config:             config,
	})
	if createErr != nil {
		return tools.GoalCreateResult{}, mapWorkspaceToolError(createErr)
	}
	if record == nil {
		return tools.GoalCreateResult{}, fmt.Errorf("workspace goal create returned no row")
	}
	return tools.GoalCreateResult{
		GoalID:    record.ID,
		Name:      record.Title,
		StartedAt: formatWorkspaceToolTime(record.CreatedAt),
	}, nil
}
