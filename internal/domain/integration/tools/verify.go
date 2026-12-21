package tools

import (
	"context"
	"fmt"
	"strings"
)

// VerifyPort is the domain port consumed by lobe-verify. Implementations own
// resolving the parent operation/run and recording the check verdict.
type VerifyPort interface {
	SubmitVerifyResult(ctx context.Context, scope Scope, input VerifySubmitInput) (VerifySubmitResult, error)
}

// VerifySubmitInput is the submitVerifyResult payload.
type VerifySubmitInput struct {
	CheckItemID     string
	Verdict         string
	Evidence        string
	Reasoning       string
	CounterEvidence string
	Limitation      string
	Suggestion      string
}

// VerifySubmitResult is the recorded verdict projection.
type VerifySubmitResult struct {
	Status string
}

// VerifyTool implements the in-process Tier 1 lobe-verify tool.
type VerifyTool struct {
	port VerifyPort
}

// NewVerifyTool builds the tool over port.
func NewVerifyTool(port VerifyPort) (*VerifyTool, error) {
	if port == nil {
		return nil, fmt.Errorf("verify tool requires a VerifyPort")
	}
	return &VerifyTool{port: port}, nil
}

// Manifest returns the verify manifest aligned with packages/builtin-tool-verify.
func (*VerifyTool) Manifest() Manifest {
	return Manifest{
		Identifier:    VerifyIdentifier,
		Name:          "Delivery Check Verifier",
		Description:   "Submit the verdict for a single delivery check",
		Avatar:        "✅",
		SystemRole:    "Use submitVerifyResult exactly once, after investigating, with the checkItemId you were given and your verdict.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "submitVerifyResult",
				Description:  "Record the verdict for the delivery check you were asked to judge. Call this exactly once, after investigating, with the checkItemId you were given and your verdict. This is the only way to submit your judgement.",
				Permissions:  []string{PermissionVerifySubmit},
				Intervention: InterventionPolicy{Mode: InterventionNever},
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"checkItemId": map[string]any{
							"type":        "string",
							"description": "The id of the check being judged (given to you in your instructions).",
						},
						"verdict": map[string]any{
							"type":        "string",
							"enum":        []string{"passed", "failed", "uncertain"},
							"description": "Your judgement: 'passed', 'failed', or 'uncertain'.",
						},
						"evidence":        map[string]any{"type": "string", "description": "The concrete evidence from the work supporting your verdict."},
						"reasoning":       map[string]any{"type": "string", "description": "Why that evidence supports your verdict."},
						"counterEvidence": map[string]any{"type": "string", "description": "Evidence pointing the other way, if any."},
						"limitation":      map[string]any{"type": "string", "description": "What you could not verify and why."},
						"suggestion":      map[string]any{"type": "string", "description": "A concrete fix when the verdict is failed or uncertain."},
					},
					"required": []string{"checkItemId", "verdict"},
				},
			},
		},
	}
}

// Execute dispatches submitVerifyResult.
func (t *VerifyTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "verify service is not configured")
	}
	if inv.Action != "submitVerifyResult" {
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown verify action %q", inv.Action))
	}
	if strings.TrimSpace(inv.Scope.OperationID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "verify requires an operation context")
	}
	args := inv.Arguments
	checkItemID := strings.TrimSpace(stringArg(args, "checkItemId"))
	if checkItemID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "checkItemId is required")
	}
	verdict := stringArg(args, "verdict")
	switch verdict {
	case "passed", "failed", "uncertain":
	default:
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "verdict is not an allowed value")
	}
	input := VerifySubmitInput{
		CheckItemID:     checkItemID,
		Verdict:         verdict,
		Evidence:        stringArg(args, "evidence"),
		Reasoning:       stringArg(args, "reasoning"),
		CounterEvidence: stringArg(args, "counterEvidence"),
		Limitation:      stringArg(args, "limitation"),
		Suggestion:      stringArg(args, "suggestion"),
	}
	result, err := t.port.SubmitVerifyResult(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	status := result.Status
	if status == "" {
		if verdict == "passed" {
			status = "passed"
		} else {
			status = "failed"
		}
	}
	content := fmt.Sprintf("Recorded verdict %q for the check. Verification complete.", verdict)
	output := map[string]any{
		"checkItemId": checkItemID,
		"verdict":     verdict,
		"status":      status,
	}
	return ToolOutput{Content: content, Output: output}, nil
}
