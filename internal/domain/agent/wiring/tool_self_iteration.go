package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const (
	selfFeedbackSignalSource = "agent-signal"
	selfFeedbackSignalType   = "agent.self_feedback_intent.declared"
	selfFeedbackLimit        = 3
)

// SelfIterationAdapterOption customizes SelfIterationAdapter.
type SelfIterationAdapterOption func(*SelfIterationAdapter)

// WithSelfIterationClock overrides the clock used for signal rows.
func WithSelfIterationClock(now func() time.Time) SelfIterationAdapterOption {
	return func(a *SelfIterationAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// SelfIterationAdapter implements tools.SelfIterationPort by recording the
// advisory declaration as an Agent Signal source event in the signals table.
// It never mutates memories or skills and enforces the per-scope declaration
// limit and agent usability.
type SelfIterationAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.SelfIterationPort = (*SelfIterationAdapter)(nil)

// NewSelfIterationAdapter builds the real self-iteration tool port over db.
func NewSelfIterationAdapter(db *sql.DB, opts ...SelfIterationAdapterOption) *SelfIterationAdapter {
	adapter := &SelfIterationAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *SelfIterationAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

func (a *SelfIterationAdapter) requireAgentUsable(
	ctx context.Context,
	scope tools.Scope,
	agentID string,
) error {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return err
	}
	var one int
	if workspaceID == "" {
		err = a.db.QueryRowContext(ctx, `
			SELECT 1 FROM agents
			WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL
				AND is_deleted IS NOT TRUE
			LIMIT 1`, agentID, userID).Scan(&one)
	} else {
		err = a.db.QueryRowContext(ctx, `
			SELECT 1 FROM agents
			WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
				AND (visibility IS NULL OR visibility = 'public' OR user_id = $3)
			LIMIT 1`, agentID, workspaceID, userID).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return tools.ErrNotFound
	}
	if err != nil {
		return mapDBError("check agent usability", ctx, err)
	}
	return nil
}

func selfFeedbackStrength(confidence float64, evidenceCount int) string {
	if evidenceCount > 0 && confidence >= 0.75 {
		return "strong"
	}
	return "weak"
}

func selfFeedbackValidAction(value string) bool {
	switch value {
	case "write", "create", "refine", "consolidate", "proposal":
		return true
	default:
		return false
	}
}

func selfFeedbackValidKind(value string) bool {
	return value == "memory" || value == "skill" || value == "gap"
}

// DeclareIntent records one advisory self-feedback intent for later review.
func (a *SelfIterationAdapter) DeclareIntent(
	ctx context.Context,
	scope tools.Scope,
	input tools.SelfIterationInput,
) (tools.SelfIterationResult, error) {
	if err := a.ready(); err != nil {
		return tools.SelfIterationResult{}, err
	}
	ctx = normalizeContext(ctx)
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return tools.SelfIterationResult{}, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	topicID := strings.TrimSpace(scope.TopicID)
	if agentID == "" || topicID == "" {
		return tools.SelfIterationResult{}, tools.ErrFailedPrecondition
	}
	strength := selfFeedbackStrength(input.Confidence, len(input.EvidenceRefs))
	if !selfFeedbackValidAction(input.Action) {
		return tools.SelfIterationResult{Accepted: false, Reason: "invalid_action", Strength: strength}, nil
	}
	if !selfFeedbackValidKind(input.Kind) {
		return tools.SelfIterationResult{Accepted: false, Reason: "invalid_kind", Strength: strength}, nil
	}
	if input.Confidence < 0 || input.Confidence > 1 {
		return tools.SelfIterationResult{Accepted: false, Reason: "invalid_confidence", Strength: strength}, nil
	}
	if strings.TrimSpace(input.Summary) == "" || strings.TrimSpace(input.Reason) == "" {
		return tools.SelfIterationResult{}, tools.ErrInvalidInput
	}
	if err := requireActiveWorkspaceMember(ctx, a.db, workspaceID, userID); err != nil {
		return tools.SelfIterationResult{}, err
	}
	if err := a.requireAgentUsable(ctx, scope, agentID); err != nil {
		return tools.SelfIterationResult{}, err
	}
	operationID := strings.TrimSpace(scope.OperationID)
	scopeType := "topic"
	scopeID := topicID
	scopeKey := "topic:" + topicID
	if operationID != "" {
		scopeType = "operation"
		scopeID = operationID
		scopeKey = "operation:" + operationID
	}
	toolCallID := strings.TrimSpace(scope.ToolCallID)
	if toolCallID == "" {
		toolCallID = "direct"
	}
	sourceID := "self-feedback-intent:" + userID + ":" + agentID + ":" + scopeType + ":" + scopeID + ":" + toolCallID

	var existingCount int
	if err := a.db.QueryRowContext(ctx, `
		SELECT count(*) FROM signals
		WHERE source = $1 AND type = $2 AND user_id = $3
			AND agent_id = $4 AND scope_key = $5`,
		selfFeedbackSignalSource, selfFeedbackSignalType, userID, agentID, scopeKey,
	).Scan(&existingCount); err != nil {
		return tools.SelfIterationResult{}, mapDBError("count self feedback declarations", ctx, err)
	}
	if existingCount >= selfFeedbackLimit {
		return tools.SelfIterationResult{Accepted: false, Reason: "rate_limited", Strength: strength}, nil
	}

	payload := map[string]any{
		"action":     input.Action,
		"agentId":    agentID,
		"confidence": input.Confidence,
		"kind":       input.Kind,
		"reason":     input.Reason,
		"summary":    input.Summary,
		"toolCallId": toolCallID,
		"topicId":    topicID,
		"userId":     userID,
		"scopeKey":   scopeKey,
		"sourceId":   sourceID,
		"declaredAt": a.now().UTC().Format(time.RFC3339Nano),
	}
	if operationID != "" {
		payload["operationId"] = operationID
	}
	if input.MemoryID != "" {
		payload["memoryId"] = input.MemoryID
	}
	if input.SkillID != "" {
		payload["skillId"] = input.SkillID
	}
	if len(input.EvidenceRefs) > 0 {
		payload["evidenceRefs"] = input.EvidenceRefs
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return tools.SelfIterationResult{}, tools.ErrInvalidInput
	}
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	now := a.now().UTC()
	var insertedID string
	err = a.db.QueryRowContext(ctx, `
		INSERT INTO signals (
			user_id, workspace_id, source, type, external_id, agent_id,
			payload, status, scope_key, metadata, occurred_at, accessed_at,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, 'pending', $8, '{}'::jsonb, $9, $9, $9, $9)
		ON CONFLICT (source, external_id) DO NOTHING
		RETURNING id::text`,
		userID, workspaceArg, selfFeedbackSignalSource, selfFeedbackSignalType,
		sourceID, agentID, string(encoded), scopeKey, now,
	).Scan(&insertedID)
	if errors.Is(err, sql.ErrNoRows) {
		// The same source id was already recorded: idempotent acceptance.
		return tools.SelfIterationResult{Accepted: true, SourceID: sourceID, Strength: strength}, nil
	}
	if err != nil {
		return tools.SelfIterationResult{}, mapDBError("insert self feedback signal", ctx, err)
	}
	return tools.SelfIterationResult{Accepted: true, SourceID: sourceID, Strength: strength}, nil
}
