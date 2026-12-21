package tools

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

// GoalPort is the domain port consumed by the goal tool. Implementations own
// goal graph creation, coordinator scheduling and task dispatch.
type GoalPort interface {
	CreateGoal(ctx context.Context, scope Scope, input GoalCreateInput) (GoalCreateResult, error)
}

// GoalCriterion is one editable acceptance criterion draft.
type GoalCriterion struct {
	Title          string
	Description    string
	Instruction    string
	OnFail         string
	Required       *bool
	VerifierConfig map[string]any
	VerifierType   string
}

// GoalCreateInput is the createGoal payload.
type GoalCreateInput struct {
	AgentID       string
	Name          string
	Instruction   string
	Criteria      []GoalCriterion
	Deadline      *string
	MaxIterations *int
	MaxTotalCost  *float64
}

// GoalCreateResult identifies the created goal and first dispatched task.
type GoalCreateResult struct {
	GoalID    string
	TaskID    string
	Name      string
	StartedAt string
}

// GoalTool implements the in-process Tier 1 builtin-goal tool.
type GoalTool struct {
	port GoalPort
}

// NewGoalTool builds the tool over port.
func NewGoalTool(port GoalPort) (*GoalTool, error) {
	if port == nil {
		return nil, fmt.Errorf("goal tool requires a GoalPort")
	}
	return &GoalTool{port: port}, nil
}

// Manifest returns the goal manifest aligned with packages/builtin-tool-goal.
func (*GoalTool) Manifest() Manifest {
	return Manifest{
		Identifier:    GoalIdentifier,
		Aliases:       []string{LegacyGoalIdentifier},
		Name:          "Goal",
		Description:   "Plan and start goals with editable acceptance criteria.",
		Avatar:        "🎯",
		SystemRole:    "Use the goal tool only when the user explicitly asks to run a long-horizon goal or starts the request with /goal.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:        "createGoal",
				Description: "Create and immediately start a long-horizon goal with an editable acceptance plan. The call pauses for confirmation.",
				Permissions: []string{PermissionGoalWrite},
				Intervention: InterventionPolicy{
					Mode:   InterventionAlways,
					Type:   "goal_creation",
					Reason: "Creating a goal starts background work and requires user confirmation before approval.",
				},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":        map[string]any{"type": "string", "description": "Short goal title."},
						"instruction": map[string]any{"type": "string", "description": "Detailed task direction and constraints."},
						"criteria": map[string]any{
							"type":        "array",
							"description": "Concrete acceptance criteria derived from every explicit user requirement.",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"properties": map[string]any{
									"title":       map[string]any{"type": "string"},
									"description": map[string]any{"type": "string"},
									"instruction": map[string]any{"type": "string"},
									"onFail":      map[string]any{"type": "string", "enum": []string{"auto_repair", "manual"}},
									"required":    map[string]any{"type": "boolean"},
									"verifierConfig": map[string]any{
										"type": "object",
									},
									"verifierType": map[string]any{"type": "string", "enum": []string{"agent", "llm", "program"}},
								},
								"required": []string{"title"},
							},
						},
						"deadline": map[string]any{
							"type":        []string{"string", "null"},
							"description": "Optional ISO-8601 calendar deadline; null means no user-specified deadline.",
						},
						"maxIterations": map[string]any{
							"type":        []string{"number", "null"},
							"description": "Maximum attempts one task may take (default 8, minimum 2).",
						},
						"maxTotalCost": map[string]any{
							"type":        []string{"number", "null"},
							"description": "Optional total USD budget.",
						},
					},
					"required": []string{"name", "instruction", "criteria"},
				},
			},
		},
	}
}

// Execute dispatches createGoal.
func (t *GoalTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "goal service is not configured")
	}
	if inv.Action != "createGoal" {
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown goal action %q", inv.Action))
	}
	if strings.TrimSpace(inv.Scope.AgentID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "a goal needs the current agent")
	}
	input, err := parseGoalInput(inv)
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.CreateGoal(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	startedAt := result.StartedAt
	if startedAt == "" {
		startedAt = time.Now().UTC().Format(time.RFC3339)
	}
	goalName := result.Name
	if goalName == "" {
		goalName = input.Name
	}
	output := map[string]any{
		"goalId":    result.GoalID,
		"name":      goalName,
		"startedAt": startedAt,
		"success":   true,
	}
	if result.TaskID != "" {
		output["taskId"] = result.TaskID
	}
	content := fmt.Sprintf(
		"Goal %q created with %d acceptance criteria. Execution continues in its own task; do not perform or reproduce the work in this conversation.",
		input.Name, len(input.Criteria),
	)
	return ToolOutput{Content: content, Output: output}, nil
}

func parseGoalInput(inv Invocation) (GoalCreateInput, error) {
	args := inv.Arguments
	name, err := requiredStringArg(args, "name")
	if err != nil {
		return GoalCreateInput{}, actionError("createGoal", "name", "is required")
	}
	instruction, err := requiredStringArg(args, "instruction")
	if err != nil {
		return GoalCreateInput{}, actionError("createGoal", "instruction", "is required")
	}
	rawCriteria, ok := args["criteria"].([]any)
	if !ok || len(rawCriteria) == 0 {
		return GoalCreateInput{}, actionError("createGoal", "criteria", "requires at least one acceptance criterion")
	}
	criteria := make([]GoalCriterion, 0, len(rawCriteria))
	for index, raw := range rawCriteria {
		item, ok := raw.(map[string]any)
		if !ok {
			return GoalCreateInput{}, actionError("createGoal", fmt.Sprintf("criteria[%d]", index), "must be an object")
		}
		title := strings.TrimSpace(stringArg(item, "title"))
		if title == "" {
			return GoalCreateInput{}, actionError("createGoal", fmt.Sprintf("criteria[%d].title", index), "is required")
		}
		criteria = append(criteria, GoalCriterion{
			Title:          title,
			Description:    stringArg(item, "description"),
			Instruction:    stringArg(item, "instruction"),
			OnFail:         stringArg(item, "onFail"),
			Required:       optionalBoolArg(item, "required"),
			VerifierConfig: objectMapArg(item, "verifierConfig"),
			VerifierType:   stringArg(item, "verifierType"),
		})
	}
	input := GoalCreateInput{
		AgentID:     inv.Scope.AgentID,
		Name:        name,
		Instruction: instruction,
		Criteria:    criteria,
	}
	if deadline := optionalStringArg(args, "deadline"); deadline != nil {
		trimmed := strings.TrimSpace(*deadline)
		if trimmed == "" {
			return GoalCreateInput{}, actionError("createGoal", "deadline", "must be an ISO-8601 date or timestamp")
		}
		if _, err := time.Parse(time.RFC3339, trimmed); err != nil {
			if _, dateErr := time.Parse("2006-01-02", trimmed); dateErr != nil {
				return GoalCreateInput{}, actionError("createGoal", "deadline", "must be an ISO-8601 date or timestamp")
			}
		}
		input.Deadline = &trimmed
	}
	if raw, exists := args["maxIterations"]; exists && raw != nil {
		maxIterations, ok := asInt(raw)
		if !ok {
			return GoalCreateInput{}, actionError("createGoal", "maxIterations", "must be an integer")
		}
		if maxIterations < 2 {
			return GoalCreateInput{}, actionError("createGoal", "maxIterations", "must be at least 2")
		}
		input.MaxIterations = &maxIterations
	}
	if maxTotalCost := optionalNumberArg(args, "maxTotalCost"); maxTotalCost != nil {
		if *maxTotalCost < 0 || math.IsNaN(*maxTotalCost) || math.IsInf(*maxTotalCost, 0) {
			return GoalCreateInput{}, actionError("createGoal", "maxTotalCost", "must be a non-negative number")
		}
		input.MaxTotalCost = maxTotalCost
	}
	return input, nil
}
