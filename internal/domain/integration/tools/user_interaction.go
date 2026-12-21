package tools

import (
	"context"
	"fmt"
	"strings"
)

// InteractionOption is one choice of a question.
type InteractionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// InteractionQuestion is one question presented to the user.
type InteractionQuestion struct {
	Header      string              `json:"header"`
	Question    string              `json:"question"`
	MultiSelect bool                `json:"multiSelect,omitempty"`
	Options     []InteractionOption `json:"options"`
}

// InteractionQuestionPayload is the whole questions payload.
type InteractionQuestionPayload struct {
	Questions []InteractionQuestion `json:"questions"`
}

// InteractionState is the persisted lifecycle state of an interaction request.
type InteractionState struct {
	RequestID  string
	Status     string
	Question   *InteractionQuestionPayload
	Response   map[string]any
	SkipReason string
}

// UserInteractionPort is the domain port consumed by lobe-user-interaction.
// Implementations own request ids and state, scoped to the supplied Scope so a
// request id from another user/workspace cannot be observed or mutated.
type UserInteractionPort interface {
	AskUserQuestion(ctx context.Context, scope Scope, payload InteractionQuestionPayload) (InteractionState, error)
	SubmitUserResponse(ctx context.Context, scope Scope, requestID string, response map[string]any) (InteractionState, error)
	SkipUserResponse(ctx context.Context, scope Scope, requestID, reason string) (InteractionState, error)
	CancelUserResponse(ctx context.Context, scope Scope, requestID string) (InteractionState, error)
	GetInteractionState(ctx context.Context, scope Scope, requestID string) (InteractionState, error)
}

// UserInteractionTool implements the in-process Tier 1 lobe-user-interaction tool.
type UserInteractionTool struct {
	port UserInteractionPort
}

// NewUserInteractionTool builds the tool over port.
func NewUserInteractionTool(port UserInteractionPort) (*UserInteractionTool, error) {
	if port == nil {
		return nil, fmt.Errorf("user-interaction tool requires a UserInteractionPort")
	}
	return &UserInteractionTool{port: port}, nil
}

// Manifest returns the user-interaction manifest aligned with
// packages/builtin-tool-user-interaction.
func (*UserInteractionTool) Manifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	return Manifest{
		Identifier:    UserInteractionIdentifier,
		Name:          "User Interaction",
		Description:   "Ask users questions through UI interactions and observe their lifecycle outcomes",
		Avatar:        "💬",
		SystemRole:    "Use askUserQuestion to ask clarifying questions with multiple-choice options, and the response tools only to observe the user's lifecycle outcome.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:        "askUserQuestion",
				Description: "Ask the user one or more clarifying questions with multiple-choice options.",
				Permissions: []string{PermissionUserInteractionAsk},
				Intervention: InterventionPolicy{
					Mode:   InterventionAlways,
					Type:   InterventionTypeUserInteractionAsk,
					Reason: "The question is presented to the user and waits for their response; it is never auto-confirmed.",
				},
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"questions": map[string]any{
							"type":     "array",
							"minItems": 1,
							"maxItems": 4,
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"header":      map[string]any{"type": "string"},
									"multiSelect": map[string]any{"type": "boolean"},
									"options": map[string]any{
										"type":        "array",
										"minItems":    2,
										"maxItems":    4,
										"description": "Provide 2-4 mutually exclusive choices.",
										"items": map[string]any{
											"type": "object",
											"properties": map[string]any{
												"description": map[string]any{"type": "string"},
												"label":       map[string]any{"type": "string"},
											},
											"required": []string{"label", "description"},
										},
									},
									"question": map[string]any{"type": "string"},
								},
								"required": []string{"header", "question", "options"},
							},
						},
					},
					"required": []string{"questions"},
				},
			},
			{
				Name:         "submitUserResponse",
				Description:  "Record the user's submitted response for a pending interaction request. In normal product flows, this is usually handled by the client or framework after the user submits in the UI.",
				Permissions:  []string{PermissionUserInteractionRespond},
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"requestId": map[string]any{
							"type":        "string",
							"description": "The interaction request ID to submit a response for.",
						},
						"response": map[string]any{
							"type":                 "object",
							"additionalProperties": true,
							"description":          "The user's response data.",
						},
					},
					"required": []string{"requestId", "response"},
				},
			},
			{
				Name:         "skipUserResponse",
				Description:  "Mark a pending interaction request as skipped with an optional reason. In normal product flows, this is usually handled by the client or framework after the user skips in the UI.",
				Permissions:  []string{PermissionUserInteractionRespond},
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reason":    map[string]any{"type": "string"},
						"requestId": map[string]any{"type": "string"},
					},
					"required": []string{"requestId"},
				},
			},
			{
				Name:         "cancelUserResponse",
				Description:  "Cancel a pending interaction request. In normal product flows, this is usually handled by the client or framework after the user cancels in the UI.",
				Permissions:  []string{PermissionUserInteractionRespond},
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"requestId": map[string]any{"type": "string"},
					},
					"required": []string{"requestId"},
				},
			},
			{
				Name:         "getInteractionState",
				Description:  "Inspect the current state of a known interaction request. Use for recovery or diagnostics, not routine polling.",
				Permissions:  []string{PermissionUserInteractionRead},
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"requestId": map[string]any{"type": "string"},
					},
					"required": []string{"requestId"},
				},
			},
		},
	}
}

// Execute dispatches one user-interaction action.
func (t *UserInteractionTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "user-interaction service is not configured")
	}
	switch inv.Action {
	case "askUserQuestion":
		return t.askUserQuestion(ctx, inv)
	case "submitUserResponse":
		return t.submitUserResponse(ctx, inv)
	case "skipUserResponse":
		return t.skipUserResponse(ctx, inv)
	case "cancelUserResponse":
		return t.cancelUserResponse(ctx, inv)
	case "getInteractionState":
		return t.getInteractionState(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown user-interaction action %q", inv.Action))
	}
}

func (t *UserInteractionTool) askUserQuestion(ctx context.Context, inv Invocation) (ToolOutput, error) {
	rawQuestions, ok := inv.Arguments["questions"].([]any)
	if !ok || len(rawQuestions) < 1 || len(rawQuestions) > 4 {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "questions must contain 1 to 4 items")
	}
	questions := make([]InteractionQuestion, 0, len(rawQuestions))
	for index, rawQuestion := range rawQuestions {
		obj, ok := rawQuestion.(map[string]any)
		if !ok {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("questions[%d] must be an object", index))
		}
		rawOptions, ok := obj["options"].([]any)
		if !ok || len(rawOptions) < 2 || len(rawOptions) > 4 {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("questions[%d].options must contain 2 to 4 items", index))
		}
		options := make([]InteractionOption, 0, len(rawOptions))
		for optionIndex, rawOption := range rawOptions {
			optionObj, ok := rawOption.(map[string]any)
			if !ok {
				return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("questions[%d].options[%d] must be an object", index, optionIndex))
			}
			label, labelOK := optionObj["label"].(string)
			description, descOK := optionObj["description"].(string)
			if !labelOK || !descOK {
				return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("questions[%d].options[%d] requires label and description", index, optionIndex))
			}
			options = append(options, InteractionOption{Label: label, Description: description})
		}
		header, headerOK := obj["header"].(string)
		question, questionOK := obj["question"].(string)
		if !headerOK || !questionOK {
			return ToolOutput{}, NewError(ErrorCodeInvalidArguments, fmt.Sprintf("questions[%d] requires header and question", index))
		}
		questions = append(questions, InteractionQuestion{
			Header:      header,
			Question:    question,
			MultiSelect: boolArg(obj, "multiSelect"),
			Options:     options,
		})
	}
	state, err := t.port.AskUserQuestion(ctx, inv.Scope, InteractionQuestionPayload{Questions: questions})
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: "Question(s) presented to the user; awaiting response.",
		Output:  interactionStateMap(state),
	}, nil
}

func (t *UserInteractionTool) submitUserResponse(ctx context.Context, inv Invocation) (ToolOutput, error) {
	requestID := strings.TrimSpace(stringArg(inv.Arguments, "requestId"))
	if requestID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "requestId is required")
	}
	response, ok := inv.Arguments["response"].(map[string]any)
	if !ok {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "response must be an object")
	}
	state, err := t.port.SubmitUserResponse(ctx, inv.Scope, requestID, response)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: fmt.Sprintf("User response submitted for interaction %s.", requestID),
		Output:  interactionStateMap(state),
	}, nil
}

func (t *UserInteractionTool) skipUserResponse(ctx context.Context, inv Invocation) (ToolOutput, error) {
	requestID := strings.TrimSpace(stringArg(inv.Arguments, "requestId"))
	if requestID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "requestId is required")
	}
	reason := stringArg(inv.Arguments, "reason")
	state, err := t.port.SkipUserResponse(ctx, inv.Scope, requestID, reason)
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("Interaction %s skipped.", requestID)
	if reason != "" {
		content += " Reason: " + reason
	}
	return ToolOutput{Content: content, Output: interactionStateMap(state)}, nil
}

func (t *UserInteractionTool) cancelUserResponse(ctx context.Context, inv Invocation) (ToolOutput, error) {
	requestID := strings.TrimSpace(stringArg(inv.Arguments, "requestId"))
	if requestID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "requestId is required")
	}
	state, err := t.port.CancelUserResponse(ctx, inv.Scope, requestID)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: fmt.Sprintf("Interaction %s cancelled.", requestID),
		Output:  interactionStateMap(state),
	}, nil
}

func (t *UserInteractionTool) getInteractionState(ctx context.Context, inv Invocation) (ToolOutput, error) {
	requestID := strings.TrimSpace(stringArg(inv.Arguments, "requestId"))
	if requestID == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "requestId is required")
	}
	state, err := t.port.GetInteractionState(ctx, inv.Scope, requestID)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: fmt.Sprintf("Interaction %s is %s.", requestID, state.Status),
		Output:  interactionStateMap(state),
	}, nil
}

func interactionStateMap(state InteractionState) map[string]any {
	out := map[string]any{
		"requestId": state.RequestID,
		"status":    state.Status,
	}
	if state.Question != nil {
		out["question"] = state.Question
	}
	if state.Response != nil {
		out["response"] = state.Response
	}
	if state.SkipReason != "" {
		out["skipReason"] = state.SkipReason
	}
	return out
}
