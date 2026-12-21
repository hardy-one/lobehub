package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// SelfIterationPort is the domain port consumed by the self-feedback intent
// tool. Implementations own validation, rate limiting and the Agent Signal
// enqueue boundary; the executor never mutates memory or skills.
type SelfIterationPort interface {
	DeclareIntent(ctx context.Context, scope Scope, input SelfIterationInput) (SelfIterationResult, error)
}

// SelfIterationEvidenceRef grounds one declaration.
type SelfIterationEvidenceRef struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Summary string `json:"summary,omitempty"`
}

// SelfIterationInput is the declareSelfFeedbackIntent payload.
type SelfIterationInput struct {
	Action       string
	Kind         string
	Confidence   float64
	Summary      string
	Reason       string
	EvidenceRefs []SelfIterationEvidenceRef
	MemoryID     string
	SkillID      string
}

// SelfIterationResult is the declaration outcome.
type SelfIterationResult struct {
	Accepted bool
	Reason   string
	SourceID string
	Strength string
}

// SelfIterationTool implements the in-process Tier 1 self-feedback intent tool.
type SelfIterationTool struct {
	port SelfIterationPort
}

// NewSelfIterationTool builds the tool over port.
func NewSelfIterationTool(port SelfIterationPort) (*SelfIterationTool, error) {
	if port == nil {
		return nil, fmt.Errorf("self-iteration tool requires a SelfIterationPort")
	}
	return &SelfIterationTool{port: port}, nil
}

var (
	selfIterationActions  = []string{"write", "create", "refine", "consolidate", "proposal"}
	selfIterationKinds    = []string{"memory", "skill", "gap"}
	selfIterationRefTypes = []string{
		"topic", "message", "operation", "source", "receipt",
		"tool_call", "task", "agent_document", "memory",
	}
)

// Manifest returns the self-feedback intent manifest aligned with
// packages/builtin-tool-self-iteration.
func (*SelfIterationTool) Manifest() Manifest {
	return Manifest{
		Identifier:    SelfIterationIdentifier,
		Name:          "Self Feedback Intent",
		Description:   "Let a running agent proactively declare advisory self-feedback intent without mutating memory or skills directly.",
		SystemRole:    "Use declareSelfFeedbackIntent to record concrete, reusable improvement opportunities as advisory intent only; it does not mutate memory or skills.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "declareSelfFeedbackIntent",
				Description:  "Declare advisory self-feedback intent for future review whenever the running agent finds a concrete, reusable improvement opportunity. Use this proactively for memory, skill, or system gap feedback; it only records intent and does not mutate memory or skills.",
				Permissions:  []string{PermissionSelfIterationDeclare},
				Intervention: InterventionPolicy{Mode: InterventionNever},
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"action": map[string]any{
							"type":        "string",
							"enum":        selfIterationActions,
							"description": "Self-iteration action the agent believes may be useful.",
						},
						"kind": map[string]any{
							"type":        "string",
							"enum":        selfIterationKinds,
							"description": "Self-iteration target category.",
						},
						"confidence": map[string]any{
							"type":        "number",
							"minimum":     0,
							"maximum":     1,
							"description": "Agent confidence from 0 to 1 that this declaration is worth downstream review.",
						},
						"summary": map[string]any{
							"type":        "string",
							"description": "Short, actionable summary of the self-feedback intent.",
						},
						"reason": map[string]any{
							"type":        "string",
							"description": "Rationale explaining the triggering evidence and expected future benefit.",
						},
						"evidenceRefs": map[string]any{
							"type":        "array",
							"description": "Optional stable references that justify the declaration.",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"properties": map[string]any{
									"id":      map[string]any{"type": "string"},
									"summary": map[string]any{"type": "string"},
									"type": map[string]any{
										"type": "string",
										"enum": selfIterationRefTypes,
									},
								},
								"required": []string{"id", "type"},
							},
						},
						"memoryId": map[string]any{"type": "string"},
						"skillId":  map[string]any{"type": "string"},
					},
					"required": []string{"action", "kind", "confidence", "summary", "reason"},
				},
			},
		},
	}
}

// Execute dispatches declareSelfFeedbackIntent.
func (t *SelfIterationTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "self-iteration service is not configured")
	}
	if inv.Action != "declareSelfFeedbackIntent" {
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown self-iteration action %q", inv.Action))
	}
	if strings.TrimSpace(inv.Scope.UserID) == "" ||
		strings.TrimSpace(inv.Scope.AgentID) == "" ||
		strings.TrimSpace(inv.Scope.TopicID) == "" {
		return ToolOutput{}, NewError(
			ErrorCodeFailedPrecondition,
			"declareSelfFeedbackIntent requires agent, user and topic context",
		)
	}
	args := inv.Arguments
	summary := strings.TrimSpace(stringArg(args, "summary"))
	reason := strings.TrimSpace(stringArg(args, "reason"))
	if summary == "" || reason == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "summary and reason are required")
	}
	confidence, ok := numberArg(args, "confidence")
	if !ok {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "confidence is required")
	}
	input := SelfIterationInput{
		Action:     stringArg(args, "action"),
		Kind:       stringArg(args, "kind"),
		Confidence: confidence,
		Summary:    summary,
		Reason:     reason,
		MemoryID:   strings.TrimSpace(stringArg(args, "memoryId")),
		SkillID:    strings.TrimSpace(stringArg(args, "skillId")),
	}
	if rawRefs, ok := args["evidenceRefs"].([]any); ok {
		for _, rawRef := range rawRefs {
			obj, ok := rawRef.(map[string]any)
			if !ok {
				continue
			}
			input.EvidenceRefs = append(input.EvidenceRefs, SelfIterationEvidenceRef{
				ID:      strings.TrimSpace(stringArg(obj, "id")),
				Type:    stringArg(obj, "type"),
				Summary: strings.TrimSpace(stringArg(obj, "summary")),
			})
		}
	}
	result, err := t.port.DeclareIntent(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	strength := result.Strength
	if strength == "" {
		strength = "weak"
	}
	var reasonValue any
	if result.Reason != "" {
		reasonValue = result.Reason
	}
	var sourceValue any
	if result.SourceID != "" {
		sourceValue = result.SourceID
	}
	state := map[string]any{
		"accepted": result.Accepted,
		"reason":   reasonValue,
		"sourceId": sourceValue,
		"strength": strength,
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return ToolOutput{}, NewError(ErrorCodeInternal, "tool execution failed")
	}
	return ToolOutput{Content: string(raw), Output: state}, nil
}
