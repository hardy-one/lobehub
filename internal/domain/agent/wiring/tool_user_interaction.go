package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const userInteractionsMetadataKey = "userInteractions"

// UserInteractionAdapterOption customizes UserInteractionAdapter.
type UserInteractionAdapterOption func(*UserInteractionAdapter)

// WithUserInteractionClock overrides the clock used for interaction state.
func WithUserInteractionClock(now func() time.Time) UserInteractionAdapterOption {
	return func(a *UserInteractionAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// UserInteractionAdapter implements tools.UserInteractionPort persisting
// per-request interaction lifecycle state in the current operation's metadata.
// State is scoped by operation visibility (user + workspace), so request ids
// cannot be observed or mutated across scopes.
type UserInteractionAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.UserInteractionPort = (*UserInteractionAdapter)(nil)

// NewUserInteractionAdapter builds the real user-interaction tool port.
func NewUserInteractionAdapter(db *sql.DB, opts ...UserInteractionAdapterOption) *UserInteractionAdapter {
	adapter := &UserInteractionAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *UserInteractionAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

func interactionEntries(metadata map[string]any) map[string]any {
	raw, ok := metadata[userInteractionsMetadataKey]
	if !ok {
		return map[string]any{}
	}
	if object, ok := raw.(map[string]any); ok {
		return object
	}
	return map[string]any{}
}

func interactionEntry(metadata map[string]any, requestID string) (map[string]any, bool) {
	entries := interactionEntries(metadata)
	raw, ok := entries[requestID]
	if !ok {
		return nil, false
	}
	entry, ok := raw.(map[string]any)
	return entry, ok
}

func interactionStateFromEntry(requestID string, entry map[string]any) tools.InteractionState {
	state := tools.InteractionState{
		RequestID: requestID,
		Status:    strings.TrimSpace(stringValue(entry["status"])),
	}
	if rawQuestion, ok := entry["question"]; ok && rawQuestion != nil {
		encoded, err := json.Marshal(rawQuestion)
		if err == nil {
			var payload tools.InteractionQuestionPayload
			if unmarshalErr := json.Unmarshal(encoded, &payload); unmarshalErr == nil {
				state.Question = &payload
			}
		}
	}
	if rawResponse, ok := entry["response"].(map[string]any); ok {
		state.Response = rawResponse
	}
	state.SkipReason = stringValue(entry["skipReason"])
	return state
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func validateQuestionPayload(payload tools.InteractionQuestionPayload) error {
	if len(payload.Questions) < 1 || len(payload.Questions) > 4 {
		return tools.ErrInvalidInput
	}
	for _, question := range payload.Questions {
		if strings.TrimSpace(question.Header) == "" || strings.TrimSpace(question.Question) == "" {
			return tools.ErrInvalidInput
		}
		if len(question.Options) < 2 || len(question.Options) > 4 {
			return tools.ErrInvalidInput
		}
		for _, option := range question.Options {
			if option.Label == "" {
				return tools.ErrInvalidInput
			}
		}
	}
	return nil
}

func interactionPayloadMap(payload tools.InteractionQuestionPayload) map[string]any {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return map[string]any{}
	}
	return out
}

// AskUserQuestion stores a pending interaction request for the operation.
func (a *UserInteractionAdapter) AskUserQuestion(
	ctx context.Context,
	scope tools.Scope,
	payload tools.InteractionQuestionPayload,
) (tools.InteractionState, error) {
	if err := a.ready(); err != nil {
		return tools.InteractionState{}, err
	}
	ctx = normalizeContext(ctx)
	if _, _, err := agentScopeReady(scope); err != nil {
		return tools.InteractionState{}, err
	}
	if strings.TrimSpace(scope.OperationID) == "" {
		return tools.InteractionState{}, tools.ErrFailedPrecondition
	}
	if err := validateQuestionPayload(payload); err != nil {
		return tools.InteractionState{}, err
	}
	suffix, err := kernel.NewNanoID(8)
	if err != nil {
		return tools.InteractionState{}, tools.ErrUnavailable
	}
	requestID := "ask_" + suffix
	now := a.now().UTC().Format(time.RFC3339Nano)
	entry := map[string]any{
		"status":    "pending",
		"question":  interactionPayloadMap(payload),
		"createdAt": now,
		"updatedAt": now,
	}
	_, err = updateOperationMetadata(ctx, a.db, scope, scope.OperationID, func(metadata map[string]any) error {
		entries := interactionEntries(metadata)
		entries[requestID] = entry
		metadata[userInteractionsMetadataKey] = entries
		return nil
	})
	if err != nil {
		return tools.InteractionState{}, err
	}
	return tools.InteractionState{
		RequestID: requestID,
		Status:    "pending",
		Question:  &payload,
	}, nil
}

func (a *UserInteractionAdapter) mutateInteraction(
	ctx context.Context,
	scope tools.Scope,
	requestID string,
	mutate func(entry map[string]any) error,
) (tools.InteractionState, error) {
	if err := a.ready(); err != nil {
		return tools.InteractionState{}, err
	}
	ctx = normalizeContext(ctx)
	if _, _, err := agentScopeReady(scope); err != nil {
		return tools.InteractionState{}, err
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return tools.InteractionState{}, tools.ErrInvalidInput
	}
	if strings.TrimSpace(scope.OperationID) == "" {
		return tools.InteractionState{}, tools.ErrFailedPrecondition
	}
	var state tools.InteractionState
	_, err := updateOperationMetadata(ctx, a.db, scope, scope.OperationID, func(metadata map[string]any) error {
		entry, ok := interactionEntry(metadata, requestID)
		if !ok {
			return tools.ErrNotFound
		}
		if err := mutate(entry); err != nil {
			return err
		}
		entry["updatedAt"] = a.now().UTC().Format(time.RFC3339Nano)
		entries := interactionEntries(metadata)
		entries[requestID] = entry
		metadata[userInteractionsMetadataKey] = entries
		state = interactionStateFromEntry(requestID, entry)
		return nil
	})
	if err != nil {
		return tools.InteractionState{}, err
	}
	return state, nil
}

func requirePending(entry map[string]any) error {
	status := strings.TrimSpace(stringValue(entry["status"]))
	if status != "pending" {
		return fmt.Errorf("%w: interaction is already %s", tools.ErrFailedPrecondition, status)
	}
	return nil
}

// SubmitUserResponse records the user's response for a pending request.
func (a *UserInteractionAdapter) SubmitUserResponse(
	ctx context.Context,
	scope tools.Scope,
	requestID string,
	response map[string]any,
) (tools.InteractionState, error) {
	if response == nil {
		return tools.InteractionState{}, tools.ErrInvalidInput
	}
	return a.mutateInteraction(ctx, scope, requestID, func(entry map[string]any) error {
		if err := requirePending(entry); err != nil {
			return err
		}
		entry["status"] = "submitted"
		entry["response"] = response
		return nil
	})
}

// SkipUserResponse marks a pending request skipped with an optional reason.
func (a *UserInteractionAdapter) SkipUserResponse(
	ctx context.Context,
	scope tools.Scope,
	requestID, reason string,
) (tools.InteractionState, error) {
	return a.mutateInteraction(ctx, scope, requestID, func(entry map[string]any) error {
		if err := requirePending(entry); err != nil {
			return err
		}
		entry["status"] = "skipped"
		entry["skipReason"] = reason
		return nil
	})
}

// CancelUserResponse cancels a pending interaction request.
func (a *UserInteractionAdapter) CancelUserResponse(
	ctx context.Context,
	scope tools.Scope,
	requestID string,
) (tools.InteractionState, error) {
	return a.mutateInteraction(ctx, scope, requestID, func(entry map[string]any) error {
		if err := requirePending(entry); err != nil {
			return err
		}
		entry["status"] = "cancelled"
		return nil
	})
}

// GetInteractionState reads one interaction request in the caller's scope.
func (a *UserInteractionAdapter) GetInteractionState(
	ctx context.Context,
	scope tools.Scope,
	requestID string,
) (tools.InteractionState, error) {
	if err := a.ready(); err != nil {
		return tools.InteractionState{}, err
	}
	ctx = normalizeContext(ctx)
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return tools.InteractionState{}, tools.ErrInvalidInput
	}
	operation, err := loadOperation(ctx, a.db, scope, scope.OperationID)
	if err != nil {
		return tools.InteractionState{}, err
	}
	entry, ok := interactionEntry(operation.Metadata, requestID)
	if !ok {
		return tools.InteractionState{}, tools.ErrNotFound
	}
	return interactionStateFromEntry(requestID, entry), nil
}
