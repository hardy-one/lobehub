package executor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
)

// InterventionPlan describes the intervention rows to create atomically with
// one Step commit.
type InterventionPlan struct {
	BatchID                 string
	ActivityKey             string
	Source                  string
	Provider                *string
	ApprovalMode            *string
	SystemActionEligibility string
	Deadline                time.Time
	StepIndex               int
	Items                   []InterventionItemPlan
}

// InterventionItemPlan describes one sealed intervention item.
type InterventionItemPlan struct {
	ToolCallID          string
	ToolMessageID       *string
	CanonicalToolKey    *string
	InteractionKind     string
	Surface             string
	AllowedActions      []string
	RequestRevisionHash string
	ReviewTokenHash     string
	ReviewContext       map[string]any
	SanitizedRequest    map[string]any
	Risk                map[string]any
}

// PGApprovalTransport implements runtime.ApprovalTransport against the real
// public.agent_interventions table.
type PGApprovalTransport struct {
	pool         *pgxpool.Pool
	clock        func() time.Time
	humanTimeout time.Duration
}

// NewPGApprovalTransport creates a PostgreSQL approval/intervention transport.
func NewPGApprovalTransport(
	pool *pgxpool.Pool,
	clock func() time.Time,
	humanTimeout time.Duration,
) *PGApprovalTransport {
	if clock == nil {
		clock = time.Now
	}
	if humanTimeout <= 0 {
		humanTimeout = DefaultHumanTimeout
	}
	return &PGApprovalTransport{pool: pool, clock: clock, humanTimeout: humanTimeout}
}

func (t *PGApprovalTransport) RequestApproval(
	ctx context.Context,
	operationID string,
	request runtime.RequestHumanApprovePayload,
) (runtime.ApprovalTicket, error) {
	now := t.clock().UTC()
	stepIndex, err := t.currentStepIndex(ctx, operationID)
	if err != nil {
		return runtime.ApprovalTicket{}, err
	}
	plan := approvalPlan(operationID, stepIndex, request, now.Add(t.humanTimeout))
	if err := t.insertPlan(ctx, operationID, plan); err != nil {
		return runtime.ApprovalTicket{}, err
	}
	return runtime.ApprovalTicket{
		ID:          plan.BatchID,
		OperationID: operationID,
		Kind:        "approve",
		BatchID:     plan.BatchID,
		ExpiresAt:   plan.Deadline,
		Status:      core.InterventionStatusPending,
	}, nil
}

func (t *PGApprovalTransport) RequestPrompt(
	ctx context.Context,
	operationID string,
	request runtime.RequestHumanPromptPayload,
) (runtime.ApprovalTicket, error) {
	now := t.clock().UTC()
	stepIndex, err := t.currentStepIndex(ctx, operationID)
	if err != nil {
		return runtime.ApprovalTicket{}, err
	}
	plan := promptPlan(operationID, stepIndex, request, now.Add(t.humanTimeout))
	if err := t.insertPlan(ctx, operationID, plan); err != nil {
		return runtime.ApprovalTicket{}, err
	}
	return runtime.ApprovalTicket{
		ID: plan.BatchID, OperationID: operationID, Kind: "prompt",
		BatchID: plan.BatchID, ExpiresAt: plan.Deadline, Status: core.InterventionStatusPending,
	}, nil
}

func (t *PGApprovalTransport) RequestSelect(
	ctx context.Context,
	operationID string,
	request runtime.RequestHumanSelectPayload,
) (runtime.ApprovalTicket, error) {
	now := t.clock().UTC()
	stepIndex, err := t.currentStepIndex(ctx, operationID)
	if err != nil {
		return runtime.ApprovalTicket{}, err
	}
	plan := selectPlan(operationID, stepIndex, request, now.Add(t.humanTimeout))
	if err := t.insertPlan(ctx, operationID, plan); err != nil {
		return runtime.ApprovalTicket{}, err
	}
	return runtime.ApprovalTicket{
		ID: plan.BatchID, OperationID: operationID, Kind: "select",
		BatchID: plan.BatchID, ExpiresAt: plan.Deadline, Status: core.InterventionStatusPending,
	}, nil
}

func (t *PGApprovalTransport) Resolve(ctx context.Context, resolution runtime.ApprovalResolution) error {
	if t == nil || t.pool == nil {
		return errors.New("executor: approval pool is not configured")
	}
	status := strings.TrimSpace(resolution.Status)
	if status == "" {
		status = core.InterventionStatusResolved
	}
	now := resolution.ResolvedAt.UTC()
	if now.IsZero() {
		now = t.clock().UTC()
	}
	_, err := t.pool.Exec(ctx, `
		UPDATE agent_interventions
		SET status = $4, resolved_at = COALESCE(resolved_at, $5), updated_at = $5,
		    version = version + 1
		WHERE operation_id = $1 AND (batch_id = $2 OR id::text = $2)
		  AND ($3 = '' OR batch_id = $3)
		  AND status IN ('pending', 'published', 'resolving')`,
		resolution.OperationID, resolution.TicketID, resolution.OperationID,
		status, now,
	)
	return err
}

func (t *PGApprovalTransport) Expire(ctx context.Context, expiry runtime.ApprovalExpiry) error {
	if t == nil || t.pool == nil {
		return errors.New("executor: approval pool is not configured")
	}
	now := expiry.ExpiredAt.UTC()
	if now.IsZero() {
		now = t.clock().UTC()
	}
	_, err := t.pool.Exec(ctx, `
		UPDATE agent_interventions
		SET status = 'timed_out', resolved_at = COALESCE(resolved_at, $3), updated_at = $3,
		    version = version + 1
		WHERE operation_id = $1 AND (batch_id = $2 OR id::text = $2)
		  AND status IN ('pending', 'published', 'resolving')`,
		expiry.OperationID, expiry.TicketID, now,
	)
	return err
}

func (t *PGApprovalTransport) currentStepIndex(ctx context.Context, operationID string) (int, error) {
	if t == nil || t.pool == nil {
		return 0, errors.New("executor: approval pool is not configured")
	}
	var stepCount int
	err := t.pool.QueryRow(ctx,
		`SELECT step_count FROM operation_runtime_states WHERE operation_id = $1`,
		operationID,
	).Scan(&stepCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrOperationNotFound
	}
	return stepCount, err
}

func (t *PGApprovalTransport) insertPlan(ctx context.Context, operationID string, plan InterventionPlan) error {
	tx, err := t.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := insertInterventionPlanTx(ctx, tx, operationID, plan, t.clock().UTC()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// insertInterventionPlanTx inserts a sealed intervention batch in the caller's
// transaction. Rows are idempotent per (operation_id, batch_id, item_index).
func insertInterventionPlanTx(
	ctx context.Context,
	tx pgx.Tx,
	operationID string,
	plan InterventionPlan,
	now time.Time,
) ([]string, error) {
	if len(plan.Items) == 0 {
		return nil, nil
	}
	var userID string
	var workspaceID *string
	err := tx.QueryRow(ctx,
		`SELECT user_id, workspace_id FROM agent_operations WHERE id = $1`,
		operationID,
	).Scan(&userID, &workspaceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOperationNotFound
		}
		return nil, err
	}
	ids := make([]string, 0, len(plan.Items))
	for index, item := range plan.Items {
		allowedActions, err := json.Marshal(item.AllowedActions)
		if err != nil {
			return nil, err
		}
		reviewContext, err := json.Marshal(orEmptyObject(item.ReviewContext))
		if err != nil {
			return nil, err
		}
		sanitizedRequest, err := json.Marshal(orEmptyObject(item.SanitizedRequest))
		if err != nil {
			return nil, err
		}
		var riskJSON any
		if item.Risk != nil {
			encoded, marshalErr := json.Marshal(item.Risk)
			if marshalErr != nil {
				return nil, marshalErr
			}
			riskJSON = string(encoded)
		}
		var id string
		insertErr := tx.QueryRow(ctx, `
			INSERT INTO agent_interventions (
				operation_id, tool_call_id, tool_message_id, user_id, workspace_id,
				source, provider, interaction_kind, surface, system_action_eligibility,
				approval_mode, batch_id, activity_key, step_index, item_index, item_count,
				sealed, canonical_tool_key, request_revision_hash, allowed_actions, risk,
				review_token_hash, review_context, sanitized_request, deadline, status,
				version, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9, $10,
				$11, $12, $13, $14, $15, $16,
				true, $17, $18, $19::jsonb, $20::jsonb,
				$21, $22::jsonb, $23::jsonb, $24, 'pending',
				1, $25, $25
			)
			ON CONFLICT (operation_id, batch_id, item_index)
			DO UPDATE SET updated_at = agent_interventions.updated_at
			RETURNING id::text`,
			operationID, item.ToolCallID, item.ToolMessageID, userID, workspaceID,
			plan.Source, plan.Provider, item.InteractionKind, item.Surface,
			plan.SystemActionEligibility,
			plan.ApprovalMode, plan.BatchID, plan.ActivityKey, plan.StepIndex,
			index, len(plan.Items),
			item.CanonicalToolKey, item.RequestRevisionHash, string(allowedActions),
			nullableJSONString(riskJSON), item.ReviewTokenHash, string(reviewContext),
			string(sanitizedRequest), plan.Deadline, now,
		).Scan(&id)
		if insertErr != nil {
			return nil, fmt.Errorf("executor: insert intervention: %w", insertErr)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func nullableJSONString(value any) any {
	if value == nil {
		return nil
	}
	return value
}

func orEmptyObject(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func approvalPlan(
	operationID string,
	stepIndex int,
	payload runtime.RequestHumanApprovePayload,
	deadline time.Time,
) InterventionPlan {
	batchID := strings.TrimSpace(payload.BatchID)
	if batchID == "" {
		batchID = fmt.Sprintf("batch:%s:%d", operationID, stepIndex)
	}
	items := make([]InterventionItemPlan, 0, len(payload.PendingToolsCalling))
	for index, call := range payload.PendingToolsCalling {
		toolCallID := strings.TrimSpace(call.ID)
		if toolCallID == "" {
			toolCallID = fmt.Sprintf("call:%d:%d", stepIndex, index)
		}
		canonicalKey := strings.TrimSpace(call.DisplayName())
		if canonicalKey == "" {
			canonicalKey = toolCallID
		}
		var toolMessageID *string
		if existing := strings.TrimSpace(payload.ExistingToolMessageIDs[toolCallID]); existing != "" {
			toolMessageID = &existing
		}
		argsPreview := call.Arguments
		if len(argsPreview) > 1024 {
			argsPreview = argsPreview[:1024]
		}
		items = append(items, InterventionItemPlan{
			ToolCallID:          toolCallID,
			ToolMessageID:       toolMessageID,
			CanonicalToolKey:    &canonicalKey,
			InteractionKind:     core.InterventionKindToolApproval,
			Surface:             core.InterventionSurfaceBinary,
			AllowedActions:      []string{core.AllowedActionApprove, core.AllowedActionApproveRemember, core.AllowedActionRejectContinue, core.AllowedActionStop},
			RequestRevisionHash: requestRevisionHash(operationID, batchID, toolCallID, call),
			ReviewTokenHash:     reviewTokenHash(operationID, batchID, toolCallID, index),
			ReviewContext: map[string]any{
				"operationId": operationID,
				"batchId":     batchID,
				"stepIndex":   stepIndex,
				"reason":      payload.Reason,
				"parentId":    payload.ParentMessageID,
			},
			SanitizedRequest: map[string]any{
				"toolCallId":       toolCallID,
				"identifier":       call.Identifier,
				"apiName":          call.APIName,
				"argumentsPreview": argsPreview,
			},
			Risk: map[string]any{"level": "review"},
		})
	}
	return InterventionPlan{
		BatchID:                 batchID,
		ActivityKey:             batchID,
		Source:                  core.InterventionSourceRuntime,
		SystemActionEligibility: core.InterventionEligibilityReviewOnly,
		Deadline:                deadline.UTC(),
		StepIndex:               stepIndex,
		Items:                   items,
	}
}

func promptPlan(
	operationID string,
	stepIndex int,
	payload runtime.RequestHumanPromptPayload,
	deadline time.Time,
) InterventionPlan {
	batchID := fmt.Sprintf("prompt:%s:%d", operationID, stepIndex)
	toolCallID := fmt.Sprintf("prompt:%s:%d", operationID, stepIndex)
	sanitized := map[string]any{
		"prompt":   payload.Prompt,
		"reason":   payload.Reason,
		"metadata": orEmptyObject(payload.Metadata),
	}
	return InterventionPlan{
		BatchID:                 batchID,
		ActivityKey:             batchID,
		Source:                  core.InterventionSourceRuntime,
		SystemActionEligibility: core.InterventionEligibilityReviewOnly,
		Deadline:                deadline.UTC(),
		StepIndex:               stepIndex,
		Items: []InterventionItemPlan{{
			ToolCallID:          toolCallID,
			InteractionKind:     core.InterventionKindQuestion,
			Surface:             core.InterventionSurfaceForm,
			AllowedActions:      []string{core.AllowedActionSubmitAnswers, core.AllowedActionSubmitCustom, core.AllowedActionSkipInteraction, core.AllowedActionCancelInteraction},
			RequestRevisionHash: hashJSON(operationID + "|" + batchID + "|prompt|" + payload.Prompt),
			ReviewTokenHash:     reviewTokenHash(operationID, batchID, toolCallID, 0),
			ReviewContext: map[string]any{
				"operationId": operationID, "batchId": batchID, "stepIndex": stepIndex,
				"kind": "prompt", "reason": payload.Reason,
			},
			SanitizedRequest: sanitized,
			Risk:             map[string]any{"level": "question"},
		}},
	}
}

func selectPlan(
	operationID string,
	stepIndex int,
	payload runtime.RequestHumanSelectPayload,
	deadline time.Time,
) InterventionPlan {
	batchID := fmt.Sprintf("select:%s:%d", operationID, stepIndex)
	toolCallID := fmt.Sprintf("select:%s:%d", operationID, stepIndex)
	options := make([]map[string]any, 0, len(payload.Options))
	for _, option := range payload.Options {
		options = append(options, map[string]any{"label": option.Label, "value": option.Value})
	}
	sanitized := map[string]any{
		"prompt":   payload.Prompt,
		"reason":   payload.Reason,
		"multi":    payload.Multi,
		"options":  options,
		"metadata": orEmptyObject(payload.Metadata),
	}
	return InterventionPlan{
		BatchID:                 batchID,
		ActivityKey:             batchID,
		Source:                  core.InterventionSourceRuntime,
		SystemActionEligibility: core.InterventionEligibilityReviewOnly,
		Deadline:                deadline.UTC(),
		StepIndex:               stepIndex,
		Items: []InterventionItemPlan{{
			ToolCallID:          toolCallID,
			InteractionKind:     core.InterventionKindQuestion,
			Surface:             core.InterventionSurfaceForm,
			AllowedActions:      []string{core.AllowedActionSubmitAnswers, core.AllowedActionSubmitCustom, core.AllowedActionSelectProviderOption, core.AllowedActionSkipInteraction, core.AllowedActionCancelInteraction},
			RequestRevisionHash: hashJSON(operationID + "|" + batchID + "|select|" + payload.Prompt),
			ReviewTokenHash:     reviewTokenHash(operationID, batchID, toolCallID, 0),
			ReviewContext: map[string]any{
				"operationId": operationID, "batchId": batchID, "stepIndex": stepIndex,
				"kind": "select", "reason": payload.Reason, "multi": payload.Multi,
			},
			SanitizedRequest: sanitized,
			Risk:             map[string]any{"level": "question"},
		}},
	}
}

func requestRevisionHash(operationID, batchID, toolCallID string, call model.ToolCall) string {
	encoded, _ := json.Marshal(map[string]any{
		"operationId": operationID,
		"batchId":     batchID,
		"toolCallId":  toolCallID,
		"identifier":  call.Identifier,
		"apiName":     call.APIName,
		"arguments":   call.Arguments,
	})
	return hashJSON(string(encoded))
}

func reviewTokenHash(operationID, batchID, toolCallID string, index int) string {
	return hashJSON(fmt.Sprintf("%s|%s|%s|%d", operationID, batchID, toolCallID, index))
}

func hashJSON(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

var _ runtime.ApprovalTransport = (*PGApprovalTransport)(nil)
