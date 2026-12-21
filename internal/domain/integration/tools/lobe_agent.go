package tools

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

const (
	lobeDefaultSubAgentTimeoutMS = 30 * 60 * 1000
	lobeMinSubAgentTimeoutMS     = 60 * 1000
	lobeMaxMediaURLs             = 8
)

// LobeAgentPort is the domain port consumed by lobe-agent. AgentRuntime,
// sub-agent execution, media understanding and plan/todo persistence stay
// behind this port.
type LobeAgentPort interface {
	AnalyzeMedia(ctx context.Context, scope Scope, input LobeAnalyzeMediaInput) (map[string]any, error)
	CreatePlan(ctx context.Context, scope Scope, input LobePlanCreateInput) (map[string]any, error)
	UpdatePlan(ctx context.Context, scope Scope, input LobePlanUpdateInput) (map[string]any, error)
	CreateTodos(ctx context.Context, scope Scope, adds []string) (map[string]any, error)
	UpdateTodos(ctx context.Context, scope Scope, operations []map[string]any) (map[string]any, error)
	ClearTodos(ctx context.Context, scope Scope, mode string) (map[string]any, error)
	AskUserQuestion(ctx context.Context, scope Scope, questions []map[string]any) (map[string]any, error)
	CallSubAgent(ctx context.Context, scope Scope, input LobeSubAgentInput) (map[string]any, error)
	CancelSubAgent(ctx context.Context, scope Scope, subAgentID, reason string) (map[string]any, error)
	Vent(ctx context.Context, scope Scope, input LobeVentInput) (map[string]any, error)
}

// LobeAnalyzeMediaInput is the analyzeMedia payload.
type LobeAnalyzeMediaInput struct {
	Question string
	Refs     []string
	URLs     []string
}

// LobePlanCreateInput is the createPlan payload.
type LobePlanCreateInput struct {
	Goal        string
	Description string
	Context     string
}

// LobePlanUpdateInput is the updatePlan payload.
type LobePlanUpdateInput struct {
	PlanID      string
	Goal        *string
	Description *string
	Context     *string
	Completed   *bool
}

// LobeSubAgentInput is the callSubAgent payload.
type LobeSubAgentInput struct {
	Description     string
	Instruction     string
	SubAgentID      string
	InheritMessages bool
	RunInBackground bool
	Timeout         int
}

// LobeVentEvidenceRef grounds one friction report.
type LobeVentEvidenceRef struct {
	ID      string `json:"id"`
	Summary string `json:"summary,omitempty"`
	Type    string `json:"type"`
}

// LobeVentInput is the vent payload.
type LobeVentInput struct {
	Attempts     *int
	Category     string
	Details      string
	EvidenceRefs []LobeVentEvidenceRef
	Severity     string
	Summary      string
	ToolName     string
}

// LobeAgentTool implements lobe-agent.
type LobeAgentTool struct {
	port LobeAgentPort
}

// NewLobeAgentTool constructs the tool over port.
func NewLobeAgentTool(port LobeAgentPort) (*LobeAgentTool, error) {
	if port == nil {
		return nil, fmt.Errorf("lobe agent tool requires a LobeAgentPort")
	}
	return &LobeAgentTool{port: port}, nil
}

// Manifest returns the lobe-agent manifest.
func (*LobeAgentTool) Manifest() Manifest {
	evidenceType := batchEnum("tool_call", "message", "operation", "topic", "task", "source")
	return Manifest{
		Identifier:    LobeAgentIdentifier,
		Name:          "Lobe Agent",
		Description:   "Create plans and todos, ask structured questions, analyze media, report blockers and delegate to sub-agents.",
		Avatar:        "🤖",
		SystemRole:    "Use lobe-agent for conversation planning, todo tracking, media analysis and sub-agent delegation.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchClosedAction("analyzeMedia", "Analyze audio, images or videos via refs or direct URLs.",
				[]string{PermissionLobeAgentRead}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{
					"question": map[string]any{"type": "string"},
					"refs":     batchArray(map[string]any{"type": "string"}, 1, 0),
					"urls":     batchArray(map[string]any{"type": "string"}, 1, lobeMaxMediaURLs),
				}, "question")),
			batchAction("createPlan", "Create a high-level strategic plan document.", []string{PermissionLobeAgentWrite},
				InterventionPolicy{Mode: InterventionRequired, Type: "plan_create", Reason: "Creating a plan changes the conversation plan document."},
				batchObject(map[string]any{
					"goal":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"context":     map[string]any{"type": "string"},
				}, "goal", "description", "context")),
			batchAction("updatePlan", "Update an existing plan document.", []string{PermissionLobeAgentWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"planId":      map[string]any{"type": "string"},
					"goal":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"context":     map[string]any{"type": "string"},
				}, "planId")),
			batchAction("createTodos", "Create new todo items from a list of strings.", []string{PermissionLobeAgentWrite},
				InterventionPolicy{Mode: InterventionRequired, Type: "todo_create", Reason: "Creating todos changes the active plan."},
				batchObject(map[string]any{
					"adds": batchArray(map[string]any{"type": "string"}, 0, 0),
				}, "adds")),
			batchAction("updateTodos", "Batch update todos.", []string{PermissionLobeAgentWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"operations": batchArray(batchObject(map[string]any{
						"type":    batchEnum("add", "update", "remove", "complete", "processing"),
						"text":    map[string]any{"type": "string"},
						"index":   map[string]any{"type": "number"},
						"newText": map[string]any{"type": "string"},
						"status":  batchEnum("todo", "processing", "completed"),
					}, "type"), 0, 0),
				}, "operations")),
			batchAction("clearTodos", "Clear completed or all todo items.", []string{PermissionLobeAgentWrite},
				InterventionPolicy{Mode: InterventionRequired, Type: "todo_clear", Reason: "Clearing todos changes the active plan."},
				batchObject(map[string]any{"mode": batchEnum("completed", "all")}, "mode")),
			batchAction("askUserQuestion", "Ask the user one or more multiple-choice questions.", []string{PermissionLobeAgentWrite},
				InterventionPolicy{Mode: InterventionAlways, Type: "user_question", Reason: "The user must answer the structured question."},
				batchObject(map[string]any{
					"questions": batchArray(batchObject(map[string]any{
						"header":      map[string]any{"type": "string"},
						"multiSelect": map[string]any{"type": "boolean"},
						"options": batchArray(batchObject(map[string]any{
							"description": map[string]any{"type": "string"},
							"label":       map[string]any{"type": "string"},
						}, "label", "description"), 2, 4),
						"question": map[string]any{"type": "string"},
					}, "header", "question", "options"), 1, 4),
				}, "questions")),
			batchAction("callSubAgent", "Dispatch an isolated sub-agent or continue an existing one.", []string{PermissionLobeAgentWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"description":     map[string]any{"type": "string"},
					"instruction":     map[string]any{"type": "string"},
					"inheritMessages": map[string]any{"type": "boolean"},
					"subAgentId":      map[string]any{"type": "string"},
					"runInBackground": map[string]any{"type": "boolean"},
					"timeout":         map[string]any{"type": "number"},
				}, "description", "instruction")),
			batchClosedAction("cancelSubAgent", "Cancel a running sub-agent.",
				[]string{PermissionLobeAgentWrite}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{
					"subAgentId": map[string]any{"type": "string"},
					"reason":     map[string]any{"type": "string"},
				}, "subAgentId")),
			batchClosedAction("vent", "Privately report platform friction.",
				[]string{PermissionLobeAgentWrite}, InterventionPolicy{Mode: InterventionNever},
				batchClosedObject(map[string]any{
					"category": batchEnum("missing_tool", "schema_mismatch", "doc_conflict", "platform_bug", "env_limitation", "other"),
					"severity": batchEnum("low", "medium", "high"),
					"summary":  map[string]any{"type": "string"},
					"details":  map[string]any{"type": "string"},
					"attempts": map[string]any{"minimum": 1, "type": "integer"},
					"toolName": map[string]any{"type": "string"},
					"evidenceRefs": batchArray(batchClosedObject(map[string]any{
						"id":      map[string]any{"type": "string"},
						"summary": map[string]any{"type": "string"},
						"type":    evidenceType,
					}, "id", "type"), 0, 0),
				}, "category", "severity", "summary", "details")),
		},
	}
}

// Execute dispatches a lobe-agent action.
func (t *LobeAgentTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "lobe agent service is not configured")
	}
	switch inv.Action {
	case "analyzeMedia":
		return t.analyzeMedia(ctx, inv)
	case "createPlan":
		return t.createPlan(ctx, inv)
	case "updatePlan":
		return t.updatePlan(ctx, inv)
	case "createTodos":
		return t.createTodos(ctx, inv)
	case "updateTodos":
		return t.updateTodos(ctx, inv)
	case "clearTodos":
		return t.clearTodos(ctx, inv)
	case "askUserQuestion":
		return t.askUserQuestion(ctx, inv)
	case "callSubAgent":
		return t.callSubAgent(ctx, inv)
	case "cancelSubAgent":
		return t.cancelSubAgent(ctx, inv)
	case "vent":
		return t.vent(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("lobe-agent", inv.Action)
	}
}

func (t *LobeAgentTool) analyzeMedia(ctx context.Context, inv Invocation) (ToolOutput, error) {
	question, err := batchRequireString(inv.Action, inv.Arguments, "question")
	if err != nil {
		return ToolOutput{}, err
	}
	refs := cleanNonEmptyStrings(stringSliceArg(inv.Arguments, "refs"))
	urls := cleanNonEmptyStrings(stringSliceArg(inv.Arguments, "urls"))
	if len(refs) == 0 && len(urls) == 0 {
		return ToolOutput{}, actionError(inv.Action, "refs", "or urls must include at least one media reference")
	}
	for index, rawURL := range urls {
		if !isAllowedMediaURL(rawURL) {
			return ToolOutput{}, actionError(inv.Action, fmt.Sprintf("urls[%d]", index),
				"must use http(s) or data:audio|image|video; local file paths and file:// URLs are unsupported")
		}
	}
	result, err := t.port.AnalyzeMedia(ctx, inv.Scope, LobeAnalyzeMediaInput{
		Question: question, Refs: refs, URLs: urls,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, "Analyzed the requested media."), nil
}

func (t *LobeAgentTool) createPlan(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if strings.TrimSpace(inv.Scope.TopicID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "createPlan requires the current topic")
	}
	goal, err := batchRequireString(inv.Action, inv.Arguments, "goal")
	if err != nil {
		return ToolOutput{}, err
	}
	description, err := batchRequireString(inv.Action, inv.Arguments, "description")
	if err != nil {
		return ToolOutput{}, err
	}
	contextText, ok := inv.Arguments["context"].(string)
	if !ok {
		return ToolOutput{}, actionError(inv.Action, "context", "must be a string")
	}
	result, err := t.port.CreatePlan(ctx, inv.Scope, LobePlanCreateInput{
		Goal: goal, Description: description, Context: contextText,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Created plan %q.", goal)), nil
}

func (t *LobeAgentTool) updatePlan(ctx context.Context, inv Invocation) (ToolOutput, error) {
	planID, err := batchRequireString(inv.Action, inv.Arguments, "planId")
	if err != nil {
		return ToolOutput{}, err
	}
	input := LobePlanUpdateInput{
		PlanID:      planID,
		Goal:        optionalStringArg(inv.Arguments, "goal"),
		Description: optionalStringArg(inv.Arguments, "description"),
		Context:     optionalStringArg(inv.Arguments, "context"),
		Completed:   optionalBoolArg(inv.Arguments, "completed"),
	}
	if input.Goal == nil && input.Description == nil && input.Context == nil && input.Completed == nil {
		return ToolOutput{}, actionError(inv.Action, "planId", "nothing to update: pass goal, description or context")
	}
	result, err := t.port.UpdatePlan(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Updated plan %s.", planID)), nil
}

func (t *LobeAgentTool) createTodos(ctx context.Context, inv Invocation) (ToolOutput, error) {
	adds := cleanNonEmptyStrings(stringSliceArg(inv.Arguments, "adds"))
	if len(adds) == 0 {
		return ToolOutput{}, actionError(inv.Action, "adds", "requires at least one todo item")
	}
	result, err := t.port.CreateTodos(ctx, inv.Scope, adds)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Created %d todo item(s).", len(adds))), nil
}

func (t *LobeAgentTool) updateTodos(ctx context.Context, inv Invocation) (ToolOutput, error) {
	operations := objectSliceArg(inv.Arguments, "operations")
	if len(operations) == 0 {
		return ToolOutput{}, actionError(inv.Action, "operations", "requires at least one operation")
	}
	for index, operation := range operations {
		if err := validateTodoOperation(inv.Action, index, operation); err != nil {
			return ToolOutput{}, err
		}
	}
	result, err := t.port.UpdateTodos(ctx, inv.Scope, operations)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Applied %d todo operation(s).", len(operations))), nil
}

func (t *LobeAgentTool) clearTodos(ctx context.Context, inv Invocation) (ToolOutput, error) {
	mode := stringArg(inv.Arguments, "mode")
	if mode != "completed" && mode != "all" {
		return ToolOutput{}, actionError(inv.Action, "mode", `must be "completed" or "all"`)
	}
	result, err := t.port.ClearTodos(ctx, inv.Scope, mode)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Cleared %s todo items.", mode)), nil
}

func (t *LobeAgentTool) askUserQuestion(ctx context.Context, inv Invocation) (ToolOutput, error) {
	questions := objectSliceArg(inv.Arguments, "questions")
	if len(questions) == 0 {
		return ToolOutput{}, actionError(inv.Action, "questions", "requires at least one question")
	}
	for index, question := range questions {
		if strings.TrimSpace(stringArg(question, "header")) == "" ||
			strings.TrimSpace(stringArg(question, "question")) == "" {
			return ToolOutput{}, actionError(inv.Action, fmt.Sprintf("questions[%d]", index), "header and question are required")
		}
		options := objectSliceArg(question, "options")
		if len(options) < 2 || len(options) > 4 {
			return ToolOutput{}, actionError(inv.Action, fmt.Sprintf("questions[%d].options", index), "must contain 2 to 4 options")
		}
		for optionIndex, option := range options {
			if strings.TrimSpace(stringArg(option, "label")) == "" {
				return ToolOutput{}, actionError(inv.Action,
					fmt.Sprintf("questions[%d].options[%d].label", index, optionIndex), "is required")
			}
		}
	}
	result, err := t.port.AskUserQuestion(ctx, inv.Scope, questions)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, "Waiting for the user's answer."), nil
}

func (t *LobeAgentTool) callSubAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	description, err := batchRequireString(inv.Action, inv.Arguments, "description")
	if err != nil {
		return ToolOutput{}, err
	}
	instruction, err := batchRequireString(inv.Action, inv.Arguments, "instruction")
	if err != nil {
		return ToolOutput{}, err
	}
	timeout := lobeDefaultSubAgentTimeoutMS
	if value := optionalIntArg(inv.Arguments, "timeout"); value != nil {
		if *value < lobeMinSubAgentTimeoutMS {
			return ToolOutput{}, actionError(inv.Action, "timeout", "must be at least 60000 milliseconds")
		}
		timeout = *value
	}
	result, err := t.port.CallSubAgent(ctx, inv.Scope, LobeSubAgentInput{
		Description:     description,
		Instruction:     instruction,
		SubAgentID:      stringArg(inv.Arguments, "subAgentId"),
		InheritMessages: boolArg(inv.Arguments, "inheritMessages"),
		RunInBackground: boolArg(inv.Arguments, "runInBackground"),
		Timeout:         timeout,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Dispatched sub-agent for %q.", description)), nil
}

func (t *LobeAgentTool) cancelSubAgent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	subAgentID, err := batchRequireString(inv.Action, inv.Arguments, "subAgentId")
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.CancelSubAgent(ctx, inv.Scope, subAgentID, stringArg(inv.Arguments, "reason"))
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, fmt.Sprintf("Cancelled sub-agent %s.", subAgentID)), nil
}

func (t *LobeAgentTool) vent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	summary, err := batchRequireString(inv.Action, inv.Arguments, "summary")
	if err != nil {
		return ToolOutput{}, err
	}
	details, err := batchRequireString(inv.Action, inv.Arguments, "details")
	if err != nil {
		return ToolOutput{}, err
	}
	attempts, err := batchOptionalInt(inv.Action, inv.Arguments, "attempts")
	if err != nil {
		return ToolOutput{}, err
	}
	if attempts != nil && *attempts < 1 {
		return ToolOutput{}, actionError(inv.Action, "attempts", "must be at least 1")
	}
	evidenceRefs := make([]LobeVentEvidenceRef, 0)
	for index, ref := range objectSliceArg(inv.Arguments, "evidenceRefs") {
		id, err := batchRequireString(inv.Action, ref, "id")
		if err != nil {
			return ToolOutput{}, actionError(inv.Action, fmt.Sprintf("evidenceRefs[%d].id", index), "is required")
		}
		evidenceRefs = append(evidenceRefs, LobeVentEvidenceRef{
			ID: id, Summary: stringArg(ref, "summary"), Type: stringArg(ref, "type"),
		})
	}
	result, err := t.port.Vent(ctx, inv.Scope, LobeVentInput{
		Attempts:     attempts,
		Category:     stringArg(inv.Arguments, "category"),
		Details:      details,
		EvidenceRefs: evidenceRefs,
		Severity:     stringArg(inv.Arguments, "severity"),
		Summary:      summary,
		ToolName:     stringArg(inv.Arguments, "toolName"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(result, "Recorded the platform friction report."), nil
}

func validateTodoOperation(action string, index int, operation map[string]any) error {
	field := fmt.Sprintf("operations[%d]", index)
	kind := stringArg(operation, "type")
	switch kind {
	case "add":
		if strings.TrimSpace(stringArg(operation, "text")) == "" {
			return actionError(action, field+".text", "is required for add")
		}
	case "update":
		idx, ok := asInt(operation["index"])
		if !ok || idx < 0 {
			return actionError(action, field+".index", "must be a non-negative integer")
		}
		if _, hasText := operation["newText"]; !hasText {
			if _, hasStatus := operation["status"]; !hasStatus {
				return actionError(action, field, "update requires newText or status")
			}
		}
	case "remove", "complete", "processing":
		idx, ok := asInt(operation["index"])
		if !ok || idx < 0 {
			return actionError(action, field+".index", "must be a non-negative integer")
		}
	default:
		return actionError(action, field+".type", "must be add, update, remove, complete or processing")
	}
	return nil
}

func isAllowedMediaURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "data:audio/") ||
		strings.HasPrefix(lower, "data:image/") ||
		strings.HasPrefix(lower, "data:video/") {
		return true
	}
	parsed, err := url.Parse(lower)
	if err != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func batchClosedAction(action, description string, permissions []string, policy InterventionPolicy, parameters map[string]any) ActionManifest {
	if _, exists := parameters["additionalProperties"]; !exists {
		parameters["additionalProperties"] = false
	}
	return batchAction(action, description, permissions, policy, parameters)
}
