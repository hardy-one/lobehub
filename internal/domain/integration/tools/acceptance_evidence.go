package tools

import (
	"context"
	"fmt"
	"strings"
)

// AcceptanceEvidencePort is the domain port consumed by
// lobe-acceptance-evidence. Implementations own resolving the run operation,
// criterion plan, evidence persistence and dispute filing.
type AcceptanceEvidencePort interface {
	ListCriteria(ctx context.Context, scope Scope) ([]AcceptanceCriterion, error)
	SubmitEvidence(ctx context.Context, scope Scope, input AcceptanceSubmitInput) (AcceptanceSubmitResult, error)
	DisputeCriterion(ctx context.Context, scope Scope, input AcceptanceDisputeInput) (AcceptanceDisputeResult, error)
}

// AcceptanceRequiredEvidence describes a required evidence type for a criterion.
type AcceptanceRequiredEvidence struct {
	Type string `json:"type"`
	Hint string `json:"hint,omitempty"`
}

// AcceptanceCriterion is one criterion of the current run's plan.
type AcceptanceCriterion struct {
	ID                string                       `json:"id"`
	Index             int                          `json:"index"`
	Required          bool                         `json:"required"`
	Title             string                       `json:"title"`
	RequiredEvidence  []AcceptanceRequiredEvidence `json:"requiredEvidence,omitempty"`
	SubmittedEvidence int                          `json:"submittedEvidence"`
}

// AcceptanceEvidenceItem is one evidence item submitted for a criterion.
type AcceptanceEvidenceItem struct {
	Type        string `json:"type"`
	Content     string `json:"content,omitempty"`
	Description string `json:"description,omitempty"`
	DocumentID  string `json:"documentId,omitempty"`
	FileID      string `json:"fileId,omitempty"`
}

// AcceptanceSubmitInput is the submitEvidence payload.
type AcceptanceSubmitInput struct {
	CheckItemID string
	Evidence    []AcceptanceEvidenceItem
}

// AcceptanceSubmitResult is the submitEvidence result.
type AcceptanceSubmitResult struct {
	CheckItemTitle string
	Recorded       int
}

// AcceptanceDisputeInput is the disputeCriterion payload.
type AcceptanceDisputeInput struct {
	CheckItemID string
	Kind        string
	Reason      string
	EvidenceIDs []string
}

// AcceptanceDisputeResult is the disputeCriterion result.
type AcceptanceDisputeResult struct {
	Success   bool
	Message   string
	DisputeID string
}

// AcceptanceEvidenceTool implements the in-process Tier 1
// lobe-acceptance-evidence tool.
type AcceptanceEvidenceTool struct {
	port AcceptanceEvidencePort
}

// NewAcceptanceEvidenceTool builds the tool over port.
func NewAcceptanceEvidenceTool(port AcceptanceEvidencePort) (*AcceptanceEvidenceTool, error) {
	if port == nil {
		return nil, fmt.Errorf("acceptance-evidence tool requires an AcceptanceEvidencePort")
	}
	return &AcceptanceEvidenceTool{port: port}, nil
}

// Manifest returns the acceptance-evidence manifest aligned with
// packages/builtin-tool-acceptance-evidence.
func (*AcceptanceEvidenceTool) Manifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionAcceptanceEvidenceRead}
	writePerm := []string{PermissionAcceptanceEvidenceWrite}
	return Manifest{
		Identifier:    AcceptanceEvidenceIdentifier,
		Name:          "Acceptance Evidence",
		Description:   "Submit builder-owned evidence for Acceptance criteria",
		Avatar:        "🧾",
		SystemRole:    "Use listCriteria first, then submit evidence for the criterion it proves. Submit evidence only; it does not decide the verdict.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "listCriteria",
				Description:  "List the Acceptance criteria of the run you are working in, with the evidence already recorded for each.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			{
				Name:         "submitEvidence",
				Description:  "Submit evidence produced by your work for one Acceptance criterion. This records evidence only; it does not decide the verdict.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"checkItemId": map[string]any{
							"type":        "string",
							"description": "A criterion id returned by listCriteria.",
						},
						"evidence": map[string]any{
							"type":        "array",
							"description": "One or more concrete artifacts or observations produced by the work.",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"content":     map[string]any{"type": "string"},
									"description": map[string]any{"type": "string"},
									"documentId":  map[string]any{"type": "string"},
									"fileId":      map[string]any{"type": "string"},
									"type": map[string]any{
										"type": "string",
										"enum": []string{"dom_snapshot", "gif", "markdown", "screenshot", "text", "transcript", "video"},
									},
								},
								"required": []string{"type"},
							},
						},
					},
					"required": []string{"checkItemId", "evidence"},
				},
			},
			{
				Name:         "disputeCriterion",
				Description:  "Dispute one Acceptance criterion instead of satisfying it. kind \"invalid_criterion\" contests a wrong criterion; kind \"missed_evidence\" points at already submitted evidence.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"checkItemId": map[string]any{"type": "string"},
						"evidenceIds": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "string"},
						},
						"kind": map[string]any{
							"type": "string",
							"enum": []string{"invalid_criterion", "missed_evidence"},
						},
						"reason": map[string]any{"type": "string"},
					},
					"required": []string{"checkItemId", "kind", "reason"},
				},
			},
		},
	}
}

// Execute dispatches one acceptance-evidence action.
func (t *AcceptanceEvidenceTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "acceptance-evidence service is not configured")
	}
	if strings.TrimSpace(inv.Scope.OperationID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "acceptance-evidence requires an operation context")
	}
	switch inv.Action {
	case "listCriteria":
		return t.listCriteria(ctx, inv)
	case "submitEvidence":
		return t.submitEvidence(ctx, inv)
	case "disputeCriterion":
		return t.disputeCriterion(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown acceptance-evidence action %q", inv.Action))
	}
}

func (t *AcceptanceEvidenceTool) listCriteria(ctx context.Context, inv Invocation) (ToolOutput, error) {
	criteria, err := t.port.ListCriteria(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	if len(criteria) == 0 {
		return ToolOutput{}, NewError(
			ErrorCodeFailedPrecondition,
			"no Acceptance plan is attached to this run yet",
		)
	}
	lines := make([]string, 0, len(criteria))
	outCriteria := make([]map[string]any, 0, len(criteria))
	for _, criterion := range criteria {
		line := fmt.Sprintf("- %s — %s", criterion.ID, criterion.Title)
		if criterion.Required {
			line += " (required)"
		}
		if len(criterion.RequiredEvidence) > 0 {
			types := make([]string, 0, len(criterion.RequiredEvidence))
			for _, req := range criterion.RequiredEvidence {
				types = append(types, req.Type)
			}
			line += ", requires " + strings.Join(types, "/")
		}
		if criterion.SubmittedEvidence > 0 {
			line += fmt.Sprintf(", %d evidence already submitted", criterion.SubmittedEvidence)
		}
		lines = append(lines, line)
		item := map[string]any{
			"id":                criterion.ID,
			"index":             criterion.Index,
			"required":          criterion.Required,
			"title":             criterion.Title,
			"submittedEvidence": criterion.SubmittedEvidence,
		}
		if len(criterion.RequiredEvidence) > 0 {
			reqList := make([]map[string]any, 0, len(criterion.RequiredEvidence))
			for _, req := range criterion.RequiredEvidence {
				entry := map[string]any{"type": req.Type}
				if req.Hint != "" {
					entry["hint"] = req.Hint
				}
				reqList = append(reqList, entry)
			}
			item["requiredEvidence"] = reqList
		}
		outCriteria = append(outCriteria, item)
	}
	content := "Acceptance criteria for this run — pass an id as checkItemId to submitEvidence:\n" + strings.Join(lines, "\n")
	return ToolOutput{
		Content: content,
		Output:  map[string]any{"criteria": outCriteria},
	}, nil
}

func (t *AcceptanceEvidenceTool) submitEvidence(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	checkItemID := strings.TrimSpace(stringArg(args, "checkItemId"))
	if checkItemID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "checkItemId is required")
	}
	rawItems, ok := args["evidence"].([]any)
	if !ok || len(rawItems) == 0 {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "evidence must contain at least one item")
	}
	items := make([]AcceptanceEvidenceItem, 0, len(rawItems))
	for index, rawItem := range rawItems {
		obj, ok := rawItem.(map[string]any)
		if !ok {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("evidence[%d] must be an object", index))
		}
		item := AcceptanceEvidenceItem{
			Type:        strings.TrimSpace(stringArg(obj, "type")),
			Content:     strings.TrimSpace(stringArg(obj, "content")),
			Description: strings.TrimSpace(stringArg(obj, "description")),
			DocumentID:  strings.TrimSpace(stringArg(obj, "documentId")),
			FileID:      strings.TrimSpace(stringArg(obj, "fileId")),
		}
		if item.Type == "" {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("evidence[%d].type is required", index))
		}
		switch item.Type {
		case "dom_snapshot", "gif", "markdown", "screenshot", "text", "transcript", "video":
		default:
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("evidence[%d].type is not an allowed value", index))
		}
		if item.Content == "" && item.DocumentID == "" && item.FileID == "" {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("evidence[%d] needs content, a documentId, or a fileId", index))
		}
		if item.DocumentID != "" && item.FileID != "" {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("evidence[%d] references either a documentId or a fileId, not both", index))
		}
		if (item.Type == "gif" || item.Type == "screenshot" || item.Type == "video") && item.FileID == "" {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("evidence[%d] of type %q must reference a real artifact through fileId", index, item.Type))
		}
		items = append(items, item)
	}
	result, err := t.port.SubmitEvidence(ctx, inv.Scope, AcceptanceSubmitInput{
		CheckItemID: checkItemID,
		Evidence:    items,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	recorded := result.Recorded
	if recorded == 0 {
		recorded = len(items)
	}
	title := result.CheckItemTitle
	if title == "" {
		title = checkItemID
	}
	content := fmt.Sprintf("Recorded %d evidence item(s) for %q.", recorded, title)
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"checkItemId": checkItemID,
			"recorded":    recorded,
			"title":       title,
		},
	}, nil
}

func (t *AcceptanceEvidenceTool) disputeCriterion(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	checkItemID := strings.TrimSpace(stringArg(args, "checkItemId"))
	if checkItemID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "checkItemId is required")
	}
	kind := stringArg(args, "kind")
	if kind != "invalid_criterion" && kind != "missed_evidence" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "kind is not an allowed value")
	}
	reason := strings.TrimSpace(stringArg(args, "reason"))
	if reason == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "reason is required")
	}
	rawEvidenceIDs := stringSliceArg(args, "evidenceIds")
	evidenceIDs := make([]string, 0, len(rawEvidenceIDs))
	for _, id := range rawEvidenceIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			evidenceIDs = append(evidenceIDs, trimmed)
		}
	}
	result, err := t.port.DisputeCriterion(ctx, inv.Scope, AcceptanceDisputeInput{
		CheckItemID: checkItemID,
		Kind:        kind,
		Reason:      reason,
		EvidenceIDs: evidenceIDs,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if !result.Success {
		message := result.Message
		if message == "" {
			message = "criterion dispute was rejected"
		}
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, message)
	}
	output := map[string]any{
		"checkItemId": checkItemID,
		"kind":        kind,
		"success":     true,
	}
	if result.DisputeID != "" {
		output["disputeId"] = result.DisputeID
	}
	return ToolOutput{Content: result.Message, Output: output}, nil
}
