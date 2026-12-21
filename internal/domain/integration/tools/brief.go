package tools

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// BriefPort is the domain port consumed by lobe-brief. Implementations own
// brief persistence and task pausing/workspace validation for the supplied Scope.
type BriefPort interface {
	CreateBrief(ctx context.Context, scope Scope, input BriefCreateInput) (BriefCreateResult, error)
	RequestCheckpoint(ctx context.Context, scope Scope, input BriefCheckpointInput) (BriefCheckpointResult, error)
}

// BriefAction is one action button on a brief.
type BriefAction struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

// BriefDraft is the outward draft text shown before approval.
type BriefDraft struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
}

// BriefRefStat is one short tag under an evidence row.
type BriefRefStat struct {
	Label string `json:"label"`
	Tone  string `json:"tone,omitempty"`
}

// BriefRef is one evidence row of a decision brief.
type BriefRef struct {
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle,omitempty"`
	Quote    string         `json:"quote,omitempty"`
	Type     string         `json:"type,omitempty"`
	URL      string         `json:"url,omitempty"`
	Stats    []BriefRefStat `json:"stats,omitempty"`
}

// BriefDecisionMetadata is the normalized decision-only metadata.
type BriefDecisionMetadata struct {
	Draft             *BriefDraft `json:"draft,omitempty"`
	RecommendedAction string      `json:"recommendedAction,omitempty"`
	Refs              []BriefRef  `json:"refs,omitempty"`
	Suggestion        string      `json:"suggestion,omitempty"`
}

// BriefCreateInput is the createBrief payload.
type BriefCreateInput struct {
	Type     string
	Title    string
	Summary  string
	Priority string
	Actions  []BriefAction
	Decision *BriefDecisionMetadata
}

// BriefCreateResult identifies the created brief.
type BriefCreateResult struct {
	ID string
}

// BriefCheckpointInput is the requestCheckpoint payload.
type BriefCheckpointInput struct {
	Reason string
}

// BriefCheckpointResult identifies the created checkpoint brief.
type BriefCheckpointResult struct {
	ID string
}

// BriefTool implements the in-process Tier 1 lobe-brief tool.
type BriefTool struct {
	port BriefPort
}

// NewBriefTool builds the tool over port.
func NewBriefTool(port BriefPort) (*BriefTool, error) {
	if port == nil {
		return nil, fmt.Errorf("brief tool requires a BriefPort")
	}
	return &BriefTool{port: port}, nil
}

// Manifest returns the brief manifest aligned with packages/builtin-tool-brief.
func (*BriefTool) Manifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	writePerm := []string{PermissionBriefWrite}
	return Manifest{
		Identifier:    BriefIdentifier,
		Name:          "Brief Tools",
		Description:   "Report progress, deliver results, and request user decisions",
		Avatar:        "📋",
		SystemRole:    "Use the brief tool to report progress, deliver results, or request decisions from the user.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "createBrief",
				Description:  "Create a brief to report progress, deliver results, or request decisions from the user. Use type 'decision' when you need user input, 'result' for deliverables, 'insight' for observations.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"actions": map[string]any{
							"type":        "array",
							"description": "Custom action buttons for the user. Ignored when type is \"result\" (result briefs render a fixed approve button).",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"key":   map[string]any{"type": "string", "description": "Action identifier, e.g. \"approve\", \"split\""},
									"label": map[string]any{"type": "string", "description": "Display label"},
									"type": map[string]any{
										"type":        "string",
										"enum":        []string{"resolve", "comment"},
										"description": "\"resolve\" closes the brief, \"comment\" prompts for text input",
									},
								},
								"required": []string{"key", "label", "type"},
							},
						},
						"draft": map[string]any{
							"type":        "object",
							"description": "Decision briefs only: the exact text an outward action will send if the user approves.",
							"properties": map[string]any{
								"label": map[string]any{"type": "string"},
								"text":  map[string]any{"type": "string"},
							},
							"required": []string{"text"},
						},
						"priority": map[string]any{
							"type":        "string",
							"enum":        []string{"urgent", "normal", "info"},
							"description": "How soon the user should look.",
						},
						"recommendedAction": map[string]any{
							"type":        "string",
							"description": "Decision briefs only: the key of the action you advise.",
						},
						"refs": map[string]any{
							"type":        "array",
							"description": "Decision briefs only: the evidence the decision rests on, up to 10.",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"stats": map[string]any{
										"type": "array",
										"items": map[string]any{
											"type": "object",
											"properties": map[string]any{
												"label": map[string]any{"type": "string"},
												"tone":  map[string]any{"type": "string", "enum": []string{"ok", "warn", "danger"}},
											},
											"required": []string{"label"},
										},
									},
									"quote":    map[string]any{"type": "string"},
									"subtitle": map[string]any{"type": "string"},
									"title":    map[string]any{"type": "string"},
									"type": map[string]any{
										"type": "string",
										"enum": []string{"message", "data", "task", "document", "file", "link", "pr", "issue"},
									},
									"url": map[string]any{"type": "string"},
								},
								"required": []string{"title"},
							},
						},
						"suggestion": map[string]any{"type": "string"},
						"summary":    map[string]any{"type": "string"},
						"title":      map[string]any{"type": "string"},
						"type": map[string]any{
							"type": "string",
							"enum": []string{"decision", "result", "insight"},
						},
					},
					"required": []string{"type", "title", "summary"},
				},
			},
			{
				Name:        "requestCheckpoint",
				Description: "Pause execution and request the user to review your work before continuing. Use at natural review points.",
				Permissions: writePerm,
				Intervention: InterventionPolicy{
					Mode:   InterventionRequired,
					Type:   InterventionTypeBriefCheckpoint,
					Reason: "Requesting a checkpoint pauses the task and waits for user review.",
				},
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reason": map[string]any{
							"type":        "string",
							"description": "The reason for requesting a checkpoint.",
						},
					},
					"required": []string{"reason"},
				},
			},
		},
	}
}

// Execute dispatches one brief action.
func (t *BriefTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "brief service is not configured")
	}
	switch inv.Action {
	case "createBrief":
		return t.createBrief(ctx, inv)
	case "requestCheckpoint":
		return t.requestCheckpoint(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown brief action %q", inv.Action))
	}
}

func (t *BriefTool) createBrief(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	briefType := stringArg(args, "type")
	title := stringArg(args, "title")
	summary := stringArg(args, "summary")
	if strings.TrimSpace(title) == "" || strings.TrimSpace(summary) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "title and summary are required")
	}
	priority := stringArg(args, "priority")
	if priority == "" {
		priority = "info"
	}

	var actions []BriefAction
	if briefType != "result" {
		actions = parseBriefActions(args)
		if actions == nil {
			actions = defaultBriefActions(briefType)
		}
	}

	var decision *BriefDecisionMetadata
	if briefType == "decision" {
		keys := make([]string, 0, len(actions))
		for _, action := range actions {
			keys = append(keys, action.Key)
		}
		decision = normalizeBriefDecision(args, keys)
	}

	result, err := t.port.CreateBrief(ctx, inv.Scope, BriefCreateInput{
		Type:     briefType,
		Title:    title,
		Summary:  summary,
		Priority: priority,
		Actions:  actions,
		Decision: decision,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("Brief created (%s, %s):\n  %q\n  %s\n\nBrief ID: %s", briefType, priority, title, summary, result.ID)
	output := map[string]any{
		"id":       result.ID,
		"type":     briefType,
		"priority": priority,
		"title":    title,
		"summary":  summary,
	}
	return ToolOutput{Content: content, Output: output}, nil
}

func (t *BriefTool) requestCheckpoint(ctx context.Context, inv Invocation) (ToolOutput, error) {
	reason := stringArg(inv.Arguments, "reason")
	if strings.TrimSpace(reason) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "reason is required")
	}
	result, err := t.port.RequestCheckpoint(ctx, inv.Scope, BriefCheckpointInput{Reason: reason})
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf(
		"Checkpoint created. Task is now paused and waiting for user review.\n\nReason: %s\n\nThe user will see this as a \"decision\" brief and can resume the task after review.",
		reason,
	)
	return ToolOutput{
		Content: content,
		Output:  map[string]any{"id": result.ID, "reason": reason},
	}, nil
}

func defaultBriefActions(briefType string) []BriefAction {
	switch briefType {
	case "decision":
		return []BriefAction{
			{Key: "approve", Label: "✅ Confirm", Type: "resolve"},
			{Key: "feedback", Label: "💬 Request changes", Type: "comment"},
		}
	case "insight":
		return []BriefAction{{Key: "acknowledge", Label: "👍 Acknowledged", Type: "resolve"}}
	default:
		return nil
	}
}

func parseBriefActions(args map[string]any) []BriefAction {
	items, ok := args["actions"].([]any)
	if !ok {
		return nil
	}
	out := make([]BriefAction, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		action := BriefAction{
			Key:   stringArg(obj, "key"),
			Label: stringArg(obj, "label"),
			Type:  stringArg(obj, "type"),
		}
		out = append(out, action)
	}
	return out
}

const (
	briefDraftLength    = 4000
	briefLabelLength    = 80
	briefMaxRefs        = 10
	briefMaxStats       = 6
	briefQuoteLength    = 1000
	briefSubtitleLength = 200
	briefSuggestionLen  = 1000
	briefTitleLength    = 200
	briefURLLength      = 2048
)

func normalizeBriefDecision(args map[string]any, actionKeys []string) *BriefDecisionMetadata {
	decision := &BriefDecisionMetadata{}
	if suggestion := briefText(stringArg(args, "suggestion"), briefSuggestionLen); suggestion != "" {
		decision.Suggestion = suggestion
	}
	recommended := briefText(stringArg(args, "recommendedAction"), briefLabelLength)
	if recommended != "" {
		for _, key := range actionKeys {
			if key == recommended {
				decision.RecommendedAction = recommended
				break
			}
		}
	}
	if rawRefs, ok := args["refs"].([]any); ok {
		for _, rawRef := range rawRefs {
			if len(decision.Refs) >= briefMaxRefs {
				break
			}
			obj, ok := rawRef.(map[string]any)
			if !ok {
				continue
			}
			ref := normalizeBriefRef(obj)
			if ref != nil {
				decision.Refs = append(decision.Refs, *ref)
			}
		}
	}
	if draftObj, ok := args["draft"].(map[string]any); ok {
		draftText := briefText(stringArg(draftObj, "text"), briefDraftLength)
		if draftText != "" {
			draft := &BriefDraft{Text: draftText}
			if label := briefText(stringArg(draftObj, "label"), briefLabelLength); label != "" {
				draft.Label = label
			}
			decision.Draft = draft
		}
	}
	if decision.Draft == nil && decision.RecommendedAction == "" &&
		len(decision.Refs) == 0 && decision.Suggestion == "" {
		return nil
	}
	return decision
}

func normalizeBriefRef(obj map[string]any) *BriefRef {
	title := briefText(stringArg(obj, "title"), briefTitleLength)
	if title == "" {
		return nil
	}
	ref := &BriefRef{Title: title}
	if subtitle := briefText(stringArg(obj, "subtitle"), briefSubtitleLength); subtitle != "" {
		ref.Subtitle = subtitle
	}
	if quote := briefText(stringArg(obj, "quote"), briefQuoteLength); quote != "" {
		ref.Quote = quote
	}
	refType := stringArg(obj, "type")
	if refType == "url" {
		refType = "link"
	}
	switch refType {
	case "data", "document", "file", "issue", "link", "message", "pr", "task":
		ref.Type = refType
	}
	if rawURL := briefText(stringArg(obj, "url"), briefURLLength); rawURL != "" {
		if safe := briefSafeURL(rawURL); safe != "" {
			ref.URL = safe
		}
	}
	if stats, ok := obj["stats"].([]any); ok {
		for _, rawStat := range stats {
			if len(ref.Stats) >= briefMaxStats {
				break
			}
			statObj, ok := rawStat.(map[string]any)
			if !ok {
				continue
			}
			label := briefText(stringArg(statObj, "label"), briefLabelLength)
			if label == "" {
				continue
			}
			stat := BriefRefStat{Label: label}
			if tone := stringArg(statObj, "tone"); tone == "ok" || tone == "warn" || tone == "danger" {
				stat.Tone = tone
			}
			ref.Stats = append(ref.Stats, stat)
		}
	}
	return ref
}

func briefText(value string, max int) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) > max {
		return string(runes[:max])
	}
	return trimmed
}

func briefSafeURL(raw string) string {
	if strings.HasPrefix(raw, "/") {
		if strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, "/\\") {
			return ""
		}
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	return raw
}
