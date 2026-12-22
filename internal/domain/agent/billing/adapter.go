package billing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
)

// ErrScopeMismatch is returned when a billing request references an operation
// outside the verified user/workspace scope.
var ErrScopeMismatch = errors.New("billing: operation scope mismatch")

// Adapter implements runtime.BillingTransport over the real PostgreSQL
// quota/usage tables and ai_models pricing. It performs no provider network
// calls: usage is recorded from already-observed token counts.
type Adapter struct {
	db  *sql.DB
	now func() time.Time
}

// Option customizes an Adapter.
type Option func(*Adapter)

// WithClock overrides the billing clock.
func WithClock(now func() time.Time) Option {
	return func(adapter *Adapter) {
		if now != nil {
			adapter.now = now
		}
	}
}

// NewAdapter builds the PostgreSQL billing transport.
func NewAdapter(db *sql.DB, opts ...Option) (*Adapter, error) {
	if db == nil {
		return nil, errors.New("billing: database is required")
	}
	adapter := &Adapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter, nil
}

type operationBillingRow struct {
	UserID      string
	WorkspaceID string
	AgentID     string
	TopicID     string
	Provider    string
	Model       string
	TotalCost   float64
	CostLimit   []byte
}

func (a *Adapter) loadOperation(ctx context.Context, operationID string) (*operationBillingRow, error) {
	if strings.TrimSpace(operationID) == "" {
		return nil, errors.New("billing: operationId is required")
	}
	var row operationBillingRow
	var workspaceID, agentID, topicID, provider, modelName sql.NullString
	var costLimit []byte
	err := a.db.QueryRowContext(ctx, `
		SELECT user_id, workspace_id, agent_id, topic_id, provider, model,
		       COALESCE(total_cost, 0)::double precision, cost_limit
		FROM agent_operations
		WHERE id = $1`, operationID,
	).Scan(
		&row.UserID, &workspaceID, &agentID, &topicID, &provider, &modelName,
		&row.TotalCost, &costLimit,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("billing: operation %q not found", operationID)
	}
	if err != nil {
		return nil, err
	}
	row.WorkspaceID = workspaceID.String
	row.AgentID = agentID.String
	row.TopicID = topicID.String
	row.Provider = provider.String
	row.Model = modelName.String
	row.CostLimit = costLimit
	return &row, nil
}

func (a *Adapter) ensureScope(
	operation *operationBillingRow,
	userID, workspaceID string,
) error {
	if operation.UserID != strings.TrimSpace(userID) {
		return ErrScopeMismatch
	}
	if operation.WorkspaceID != strings.TrimSpace(workspaceID) {
		return ErrScopeMismatch
	}
	return nil
}

// CheckQuota enforces the operation cost limit and any active provider quota
// window/calibration for the operation's provider. Missing quota records mean
// "no provider quota configured" and do not deny the operation; persisted
// rate-limit/exhaustion markers and calibration capacity do.
func (a *Adapter) CheckQuota(
	ctx context.Context,
	request runtime.QuotaCheckRequest,
) (runtime.QuotaDecision, error) {
	if a == nil || a.db == nil {
		return runtime.QuotaDecision{}, errors.New("billing: adapter is not configured")
	}
	operation, err := a.loadOperation(ctx, request.OperationID)
	if err != nil {
		return runtime.QuotaDecision{}, err
	}
	if err := a.ensureScope(operation, request.UserID, request.WorkspaceID); err != nil {
		return runtime.QuotaDecision{}, err
	}
	if limitMicro, limitSet := parseCostLimit(operation.CostLimit); limitSet {
		currentMicro := int64(math.Round(operation.TotalCost * 1e6))
		estimated := request.EstimatedCostMicroUSD
		if estimated < 0 {
			estimated = 0
		}
		remaining := limitMicro - currentMicro
		if remaining < 0 {
			remaining = 0
		}
		if currentMicro+estimated > limitMicro {
			return runtime.QuotaDecision{
				Allowed:           false,
				Reason:            "cost_limit_exceeded",
				RemainingMicroUSD: remaining,
			}, nil
		}
	}
	provider := strings.TrimSpace(request.Provider)
	if provider == "" {
		provider = operation.Provider
	}
	if provider == "" {
		return runtime.QuotaDecision{Allowed: true}, nil
	}
	return a.checkProviderQuota(
		ctx,
		request.UserID,
		strings.TrimSpace(request.WorkspaceID),
		provider,
		request.EstimatedCostMicroUSD,
	)
}

type activeQuotaWindow struct {
	AccountID       string
	LimitType       string
	ResetsAt        time.Time
	WindowStartAt   time.Time
	RateLimitedAt   sql.NullTime
	ObservedCostUSD float64
	EstimatedCapUSD sql.NullFloat64
	PeakUtilization int
	LastUtilization sql.NullInt64
}

func (a *Adapter) checkProviderQuota(
	ctx context.Context,
	userID, workspaceID, provider string,
	estimatedMicro int64,
) (runtime.QuotaDecision, error) {
	now := a.now().UTC()
	rows, err := a.db.QueryContext(ctx, `
		SELECT w.account_id::text, w.limit_type, w.resets_at, w.window_start_at,
		       w.rate_limited_at,
		       COALESCE(w.observed_cost_usd, 0)::double precision,
		       w.estimated_capacity_usd,
		       w.peak_utilization, w.last_utilization
		FROM agent_quota_windows w
		JOIN agent_provider_accounts a ON a.id = w.account_id
		WHERE w.user_id = $1
		  AND (
		    ($2 = '' AND w.workspace_id IS NULL)
		    OR ($2 <> '' AND w.workspace_id = $2 AND (a.visibility IS NULL OR a.visibility = 'public' OR a.user_id = $1))
		  )
		  AND a.provider = $3
		  AND a.enabled = true
		  AND w.resets_at > $4
		ORDER BY w.resets_at ASC`, userID, workspaceID, provider, now)
	if err != nil {
		return runtime.QuotaDecision{}, err
	}
	defer rows.Close()
	windows := make([]activeQuotaWindow, 0)
	for rows.Next() {
		var window activeQuotaWindow
		if scanErr := rows.Scan(
			&window.AccountID, &window.LimitType, &window.ResetsAt, &window.WindowStartAt,
			&window.RateLimitedAt, &window.ObservedCostUSD, &window.EstimatedCapUSD,
			&window.PeakUtilization, &window.LastUtilization,
		); scanErr != nil {
			return runtime.QuotaDecision{}, scanErr
		}
		windows = append(windows, window)
	}
	if err := rows.Err(); err != nil {
		return runtime.QuotaDecision{}, err
	}
	if len(windows) == 0 {
		return runtime.QuotaDecision{Allowed: true}, nil
	}
	estimatedUSD := float64(estimatedMicro) / 1e6
	var minRemainingMicro int64
	remainingSet := false
	for _, window := range windows {
		if window.RateLimitedAt.Valid && !window.RateLimitedAt.Time.Before(window.WindowStartAt) {
			resetAt := window.ResetsAt
			return runtime.QuotaDecision{
				Allowed: false,
				Reason:  "quota_rate_limited",
				ResetAt: &resetAt,
			}, nil
		}
		utilization := window.PeakUtilization
		if window.LastUtilization.Valid {
			utilization = int(window.LastUtilization.Int64)
		}
		if utilization >= 100 {
			resetAt := window.ResetsAt
			return runtime.QuotaDecision{
				Allowed:           false,
				Reason:            "quota_exhausted",
				RemainingMicroUSD: 0,
				ResetAt:           &resetAt,
			}, nil
		}
		capacityUSD, hasCapacity, capErr := a.windowCapacity(ctx, window)
		if capErr != nil {
			return runtime.QuotaDecision{}, capErr
		}
		if !hasCapacity || capacityUSD <= 0 {
			continue
		}
		remainingUSD := capacityUSD - window.ObservedCostUSD - estimatedUSD
		remainingMicro := int64(math.Round(remainingUSD * 1e6))
		if !remainingSet || remainingMicro < minRemainingMicro {
			minRemainingMicro = remainingMicro
			remainingSet = true
		}
		if remainingUSD < 0 {
			resetAt := window.ResetsAt
			return runtime.QuotaDecision{
				Allowed:           false,
				Reason:            "quota_exceeded",
				RemainingMicroUSD: 0,
				ResetAt:           &resetAt,
			}, nil
		}
	}
	decision := runtime.QuotaDecision{Allowed: true}
	if remainingSet {
		if minRemainingMicro < 0 {
			minRemainingMicro = 0
		}
		decision.RemainingMicroUSD = minRemainingMicro
	}
	return decision, nil
}

func (a *Adapter) windowCapacity(
	ctx context.Context,
	window activeQuotaWindow,
) (float64, bool, error) {
	capacity := 0.0
	hasCapacity := false
	if window.EstimatedCapUSD.Valid {
		capacity = window.EstimatedCapUSD.Float64
		hasCapacity = true
	}
	var calibrated float64
	err := a.db.QueryRowContext(ctx, `
		SELECT capacity_usd::double precision
		FROM agent_quota_calibrations
		WHERE account_id = $1::uuid AND limit_type = $2
		ORDER BY calibrated_at DESC
		LIMIT 1`, window.AccountID, window.LimitType,
	).Scan(&calibrated)
	if err == nil && calibrated > capacity {
		capacity = calibrated
		hasCapacity = true
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	return capacity, hasCapacity, nil
}

func parseCostLimit(raw []byte) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return 0, false
	}
	if micro, ok := numberValue(values["maxTotalCostMicroUsd"]); ok && micro > 0 {
		return int64(math.Round(micro)), true
	}
	for _, key := range []string{"maxTotalCost", "maxTotalCostUsd", "max_total_cost"} {
		if amount, ok := numberValue(values[key]); ok && amount > 0 {
			return int64(math.Round(amount * 1e6)), true
		}
	}
	return 0, false
}

// RecordUsage appends one usage-ledger row (idempotent by IdempotencyKey) and
// rolls the cost/tokens into active quota windows for the matching account.
func (a *Adapter) RecordUsage(ctx context.Context, record runtime.UsageRecord) error {
	if a == nil || a.db == nil {
		return errors.New("billing: adapter is not configured")
	}
	operation, err := a.loadOperation(ctx, record.OperationID)
	if err != nil {
		return err
	}
	if err := a.ensureScope(operation, record.UserID, record.WorkspaceID); err != nil {
		return err
	}
	provider := firstNonEmpty(record.Provider, operation.Provider)
	modelName := firstNonEmpty(record.Model, operation.Model)
	recordedAt := record.RecordedAt.UTC()
	if recordedAt.IsZero() {
		recordedAt = a.now().UTC()
	}
	accountID, err := a.visibleAccountID(ctx, record.UserID, record.WorkspaceID, provider)
	if err != nil {
		return err
	}

	var costUSD *float64
	costSource := "unknown"
	if record.Usage.CostMicroUSD > 0 {
		cost := float64(record.Usage.CostMicroUSD) / 1e6
		costUSD = &cost
		costSource = "reported"
	} else if provider != "" && modelName != "" {
		rates, pricingErr := a.modelPricing(ctx, record.UserID, record.WorkspaceID, provider, modelName)
		if pricingErr != nil {
			return pricingErr
		}
		if cost, ok := ComputeCostUSD(record.Usage, rates); ok {
			costUSD = &cost
			costSource = "computed"
		}
	}

	externalEventID := strings.TrimSpace(record.IdempotencyKey)
	if externalEventID == "" {
		externalEventID = fmt.Sprintf("%s:%d", record.OperationID, recordedAt.UnixNano())
	}
	metadata, err := json.Marshal(map[string]any{
		"usage":       record.Usage,
		"workspaceId": record.WorkspaceID,
		"idempotency": record.IdempotencyKey,
	})
	if err != nil {
		return err
	}
	inputTokens := int(record.Usage.PromptTokens)
	outputTokens := int(record.Usage.CompletionTokens)
	cachedTokens := int(record.Usage.CachedTokens)
	reasoningTokens := int(record.Usage.ReasoningTokens)
	var accountArg any
	if accountID != "" {
		accountArg = accountID
	}
	workspaceArg := nullableString(operation.WorkspaceID)
	result, err := a.db.ExecContext(ctx, `
		INSERT INTO agent_quota_usage_ledger (
			account_id, user_id, workspace_id, provider, model, occurred_at,
			input_tokens, output_tokens, cache_read_tokens, reasoning_tokens,
			cost_usd, cost_source, operation_id, topic_id, agent_id,
			external_event_id, metadata
		) VALUES (
			$1::uuid, $2, $3, $4, $5, $6,
			$7, $8, $9, $10,
			$11, $12, $13, $14, $15,
			$16, $17::jsonb
		)
		ON CONFLICT DO NOTHING`,
		accountArg, record.UserID, workspaceArg, provider, nullableString(modelName), recordedAt,
		inputTokens, outputTokens, cachedTokens, reasoningTokens,
		nullableFloat(costUSD), costSource, record.OperationID,
		nullableString(operation.TopicID), nullableString(operation.AgentID),
		externalEventID, string(metadata),
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 || accountID == "" {
		return nil
	}
	totalTokens := int64(record.Usage.TotalTokens)
	if totalTokens == 0 {
		totalTokens = record.Usage.PromptTokens + record.Usage.CompletionTokens
	}
	_, err = a.db.ExecContext(ctx, `
		UPDATE agent_quota_windows
		SET observed_cost_usd = COALESCE(observed_cost_usd, 0) + COALESCE($1::numeric, 0),
		    observed_tokens = COALESCE(observed_tokens, 0) + $2,
		    last_seen_at = $3,
		    updated_at = $3,
		    accessed_at = $3
		WHERE account_id = $4::uuid
		  AND resets_at > $3`,
		nullableFloat(costUSD), totalTokens, a.now().UTC(), accountID,
	)
	return err
}

func (a *Adapter) visibleAccountID(
	ctx context.Context,
	userID, workspaceID, provider string,
) (string, error) {
	if provider == "" {
		return "", nil
	}
	var accountID string
	err := a.db.QueryRowContext(ctx, `
		SELECT id::text
		FROM agent_provider_accounts
		WHERE provider = $3
		  AND enabled = true
		  AND (
		    ($2 = '' AND user_id = $1 AND workspace_id IS NULL)
		    OR ($2 <> '' AND workspace_id = $2 AND (visibility IS NULL OR visibility = 'public' OR user_id = $1))
		  )
		ORDER BY accessed_at DESC
		LIMIT 1`, userID, strings.TrimSpace(workspaceID), provider,
	).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return accountID, nil
}

func (a *Adapter) modelPricing(
	ctx context.Context,
	userID, workspaceID, provider, modelName string,
) (PricingRates, error) {
	var raw []byte
	err := a.db.QueryRowContext(ctx, `
		SELECT pricing
		FROM ai_models
		WHERE provider_id = $3 AND id = $4 AND user_id = $1
		  AND (
		    ($2 = '' AND workspace_id IS NULL)
		    OR ($2 <> '' AND workspace_id = $2)
		  )
		ORDER BY accessed_at DESC
		LIMIT 1`, userID, strings.TrimSpace(workspaceID), provider, modelName,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return PricingRates{}, nil
	}
	if err != nil {
		return PricingRates{}, err
	}
	return ParsePricing(json.RawMessage(raw)), nil
}

func nullableString(value string) any {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

var _ runtime.BillingTransport = (*Adapter)(nil)
