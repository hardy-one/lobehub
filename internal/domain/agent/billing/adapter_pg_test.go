package billing_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/billing"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

const (
	billingUser      = "billing-user"
	billingOther     = "billing-other"
	billingWorkspace = "billing-ws"
)

func execBillingSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := pgtest.DB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func resetBillingTables(t *testing.T) {
	t.Helper()
	for _, table := range []string{
		"agent_quota_usage_ledger", "agent_quota_windows", "agent_quota_calibrations",
		"agent_operations", "agent_provider_accounts", "ai_models",
		"workspace_members", "workspaces", "users",
	} {
		execBillingSQL(t, "TRUNCATE TABLE "+table+" CASCADE")
	}
}

func seedBillingScope(t *testing.T) {
	t.Helper()
	execBillingSQL(t, `
		INSERT INTO users (id, username, full_name, avatar)
		VALUES ($1, 'billing-user', 'Billing User', 'https://avatar/billing'),
		       ($2, 'billing-other', 'Billing Other', 'https://avatar/other')`,
		billingUser, billingOther,
	)
	execBillingSQL(t, `
		INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ($1, $2, 'Billing Workspace', $3)`,
		billingWorkspace, "slug-"+billingWorkspace, billingUser,
	)
	execBillingSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, 'member')`, billingWorkspace, billingUser)
}

func seedOperation(
	t *testing.T,
	id, userID, workspaceID, provider, modelName string,
	totalCost float64,
	costLimit map[string]any,
) {
	t.Helper()
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	var limitArg any
	if costLimit != nil {
		encoded, err := json.Marshal(costLimit)
		if err != nil {
			t.Fatalf("marshal cost limit: %v", err)
		}
		limitArg = string(encoded)
	}
	execBillingSQL(t, `
		INSERT INTO agent_operations (
			id, user_id, workspace_id, status, provider, model, total_cost, cost_limit
		) VALUES ($1, $2, $3::text, 'running', NULLIF($4::text, ''), NULLIF($5::text, ''), $6, $7::jsonb)`,
		id, userID, workspaceArg, provider, modelName, totalCost, limitArg,
	)
}

func seedAccount(t *testing.T, userID, workspaceID, provider, visibility string, enabled bool) string {
	t.Helper()
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	var accountID string
	if err := pgtest.DB.QueryRowContext(context.Background(), `
		INSERT INTO agent_provider_accounts (
			user_id, workspace_id, provider, visibility, enabled
		) VALUES ($1, $2::text, $3, $4, $5)
		RETURNING id::text`,
		userID, workspaceArg, provider, visibility, enabled,
	).Scan(&accountID); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	return accountID
}

func seedModelPricing(t *testing.T, userID, workspaceID, provider, modelID string, pricing map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(pricing)
	if err != nil {
		t.Fatalf("marshal pricing: %v", err)
	}
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	execBillingSQL(t, `
		INSERT INTO ai_models (id, provider_id, user_id, workspace_id, pricing)
		VALUES ($1, $2, $3, $4::text, $5::jsonb)`,
		modelID, provider, userID, workspaceArg, string(encoded),
	)
}

func seedWindow(
	t *testing.T,
	accountID, userID, workspaceID string,
	now time.Time,
	resetsAt, windowStart time.Time,
	observedCost float64,
	estimatedCapacity *float64,
	peak, last *int,
	rateLimitedAt *time.Time,
) {
	t.Helper()
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	var capacityArg any
	if estimatedCapacity != nil {
		capacityArg = *estimatedCapacity
	}
	var lastArg any
	if last != nil {
		lastArg = *last
	}
	peakValue := 0
	if peak != nil {
		peakValue = *peak
	}
	var rateLimitedArg any
	if rateLimitedAt != nil {
		rateLimitedArg = *rateLimitedAt
	}
	execBillingSQL(t, `
		INSERT INTO agent_quota_windows (
			account_id, user_id, workspace_id, limit_type, scope_key,
			resets_at, window_start_at, window_seconds,
			observed_cost_usd, estimated_capacity_usd, peak_utilization,
			last_utilization, rate_limited_at, contaminated,
			first_seen_at, last_seen_at
		) VALUES (
			$1::uuid, $2, $3, 'session', '', $4, $5, 18000,
			$6, $7, $8, $9, $10, false, $11, $11
		)`,
		accountID, userID, workspaceArg, resetsAt, windowStart,
		observedCost, capacityArg, peakValue, lastArg, rateLimitedArg, now,
	)
}

func floatPtr(value float64) *float64 { return &value }
func intPtr(value int) *int           { return &value }

func TestBillingCheckQuotaConditions(t *testing.T) {
	for _, table := range []string{
		"agent_quota_usage_ledger", "agent_quota_windows", "agent_quota_calibrations",
		"agent_operations", "agent_provider_accounts", "ai_models",
		"workspace_members", "workspaces", "users",
	} {
		execBillingSQL(t, "TRUNCATE TABLE "+table+" CASCADE")
	}
	seedBillingScope(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	adapter, err := billing.NewAdapter(pgtest.DB, billing.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewAdapter: %v", err)
	}
	ctx := context.Background()

	seedOperation(t, "op_allow", billingUser, "", "openai", "gpt-x", 0.1, nil)
	decision, err := adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_allow", UserID: billingUser, Provider: "openai", Model: "gpt-x",
		EstimatedCostMicroUSD: 100_000,
	})
	if err != nil || !decision.Allowed {
		t.Fatalf("no quota decision = %+v err=%v", decision, err)
	}

	seedOperation(t, "op_limit", billingUser, "", "openai", "gpt-x", 0.45, map[string]any{
		"maxTotalCost": 0.5, "onExceeded": "stop",
	})
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_limit", UserID: billingUser, Provider: "openai", Model: "gpt-x",
		EstimatedCostMicroUSD: 60_000,
	})
	if err != nil || decision.Allowed || decision.Reason != "cost_limit_exceeded" {
		t.Fatalf("cost limit decision = %+v err=%v", decision, err)
	}
	if decision.RemainingMicroUSD != 50_000 {
		t.Fatalf("cost limit remaining = %d, want 50000", decision.RemainingMicroUSD)
	}

	accountID := seedAccount(t, billingUser, "", "anthropic", "private", true)
	resetsAt := now.Add(2 * time.Hour)
	windowStart := resetsAt.Add(-5 * time.Hour)
	seedWindow(t, accountID, billingUser, "", now, resetsAt, windowStart, 0.1, floatPtr(1.0), intPtr(40), intPtr(40), nil)
	seedOperation(t, "op_quota", billingUser, "", "anthropic", "claude-x", 0.0, nil)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_quota", UserID: billingUser, Provider: "anthropic", Model: "claude-x",
		EstimatedCostMicroUSD: 100_000,
	})
	if err != nil || !decision.Allowed || decision.RemainingMicroUSD != 800_000 {
		t.Fatalf("quota allow decision = %+v err=%v", decision, err)
	}

	execBillingSQL(t, `UPDATE agent_quota_windows SET observed_cost_usd = 0.95 WHERE account_id = $1::uuid`, accountID)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_quota", UserID: billingUser, Provider: "anthropic", Model: "claude-x",
		EstimatedCostMicroUSD: 100_000,
	})
	if err != nil || decision.Allowed || decision.Reason != "quota_exceeded" {
		t.Fatalf("quota exceeded decision = %+v err=%v", decision, err)
	}
	if decision.ResetAt == nil || !decision.ResetAt.Equal(resetsAt) {
		t.Fatalf("quota resetAt = %v, want %v", decision.ResetAt, resetsAt)
	}

	rateLimitedAt := now.Add(-time.Minute)
	execBillingSQL(t, `UPDATE agent_quota_windows SET observed_cost_usd = 0.1, rate_limited_at = $2 WHERE account_id = $1::uuid`, accountID, rateLimitedAt)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_quota", UserID: billingUser, Provider: "anthropic",
	})
	if err != nil || decision.Allowed || decision.Reason != "quota_rate_limited" {
		t.Fatalf("rate limit decision = %+v err=%v", decision, err)
	}

	execBillingSQL(t, `UPDATE agent_quota_windows SET rate_limited_at = NULL, last_utilization = 100 WHERE account_id = $1::uuid`, accountID)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_quota", UserID: billingUser, Provider: "anthropic",
	})
	if err != nil || decision.Allowed || decision.Reason != "quota_exhausted" {
		t.Fatalf("exhausted decision = %+v err=%v", decision, err)
	}

	// Calibration capacity overrides a lower estimated capacity.
	execBillingSQL(t, `
		INSERT INTO agent_quota_calibrations (
			account_id, user_id, limit_type, capacity_usd, sample_count
		) VALUES ($1::uuid, $2, 'session', 2.0, 10)`, accountID, billingUser)
	execBillingSQL(t, `UPDATE agent_quota_windows SET last_utilization = 10, observed_cost_usd = 1.5 WHERE account_id = $1::uuid`, accountID)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_quota", UserID: billingUser, Provider: "anthropic",
		EstimatedCostMicroUSD: 300_000,
	})
	if err != nil || !decision.Allowed || decision.RemainingMicroUSD != 200_000 {
		t.Fatalf("calibration decision = %+v err=%v", decision, err)
	}

	if _, err := adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_quota", UserID: billingOther, Provider: "anthropic",
	}); !errors.Is(err, billing.ErrScopeMismatch) {
		t.Fatalf("scope mismatch err = %v", err)
	}

	// Workspace visibility: another user's private account is not visible.
	privateAccount := seedAccount(t, billingOther, billingWorkspace, "google", "private", true)
	wsResets := now.Add(2 * time.Hour)
	seedWindow(t, privateAccount, billingUser, billingWorkspace, now, wsResets, wsResets.Add(-5*time.Hour), 0.9, floatPtr(1.0), intPtr(100), intPtr(100), nil)
	seedOperation(t, "op_ws", billingUser, billingWorkspace, "google", "gemini-x", 0, nil)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_ws", UserID: billingUser, WorkspaceID: billingWorkspace, Provider: "google",
	})
	if err != nil || !decision.Allowed {
		t.Fatalf("workspace private account decision = %+v err=%v", decision, err)
	}
	publicAccount := seedAccount(t, billingOther, billingWorkspace, "google", "public", true)
	seedWindow(t, publicAccount, billingUser, billingWorkspace, now, wsResets, wsResets.Add(-5*time.Hour), 0.9, floatPtr(1.0), intPtr(100), intPtr(100), nil)
	decision, err = adapter.CheckQuota(ctx, runtime.QuotaCheckRequest{
		OperationID: "op_ws", UserID: billingUser, WorkspaceID: billingWorkspace, Provider: "google",
	})
	if err != nil || decision.Allowed || decision.Reason != "quota_exhausted" {
		t.Fatalf("workspace public account decision = %+v err=%v", decision, err)
	}
}

func TestBillingRecordUsageComputesCostIdempotentAndRollsWindow(t *testing.T) {
	for _, table := range []string{
		"agent_quota_usage_ledger", "agent_quota_windows", "agent_quota_calibrations",
		"agent_operations", "agent_provider_accounts", "ai_models",
		"workspace_members", "workspaces", "users",
	} {
		execBillingSQL(t, "TRUNCATE TABLE "+table+" CASCADE")
	}
	seedBillingScope(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	adapter, err := billing.NewAdapter(pgtest.DB, billing.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewAdapter: %v", err)
	}
	ctx := context.Background()
	accountID := seedAccount(t, billingUser, "", "openai", "private", true)
	seedModelPricing(t, billingUser, "", "openai", "gpt-x", map[string]any{
		"units": []any{
			map[string]any{"name": "textInput", "strategy": "fixed", "rate": 3.0},
			map[string]any{"name": "textOutput", "strategy": "fixed", "rate": 15.0},
			map[string]any{"name": "textInput_cacheRead", "strategy": "fixed", "rate": 0.3},
		},
	})
	seedOperation(t, "op_usage", billingUser, "", "openai", "gpt-x", 0.0, nil)
	resetsAt := now.Add(3 * time.Hour)
	windowStart := resetsAt.Add(-5 * time.Hour)
	seedWindow(t, accountID, billingUser, "", now, resetsAt, windowStart, 0.0, floatPtr(5.0), intPtr(0), intPtr(0), nil)

	record := runtime.UsageRecord{
		OperationID: "op_usage",
		UserID:      billingUser,
		Provider:    "openai",
		Model:       "gpt-x",
		Usage: model.Usage{
			PromptTokens:     1000,
			CachedTokens:     200,
			CompletionTokens: 500,
			TotalTokens:      1500,
		},
		RecordedAt:     now,
		IdempotencyKey: "op_usage:step:1:llm",
	}
	if err := adapter.RecordUsage(ctx, record); err != nil {
		t.Fatalf("RecordUsage: %v", err)
	}
	// (800*3 + 200*0.3 + 500*15)/1e6 = 0.00996
	var ledgerCount int
	var costUSD sql.NullFloat64
	var costSource sql.NullString
	var inputTokens, outputTokens, cacheTokens sql.NullInt64
	var operationID, topicID sql.NullString
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) OVER (), cost_usd::double precision, cost_source,
		       input_tokens, output_tokens, cache_read_tokens, operation_id, topic_id
		FROM agent_quota_usage_ledger
		WHERE external_event_id = $1`, record.IdempotencyKey,
	).Scan(&ledgerCount, &costUSD, &costSource, &inputTokens, &outputTokens, &cacheTokens, &operationID, &topicID); err != nil {
		t.Fatalf("query ledger: %v", err)
	}
	costDiff := costUSD.Float64 - 0.00996
	if !costUSD.Valid || costDiff > 1e-9 || costDiff < -1e-9 {
		t.Fatalf("ledger cost = %v, want 0.00996", costUSD)
	}
	if costSource.String != "computed" || inputTokens.Int64 != 1000 || outputTokens.Int64 != 500 ||
		cacheTokens.Int64 != 200 || operationID.String != "op_usage" {
		t.Fatalf("ledger row source=%q input=%v output=%v cache=%v op=%v",
			costSource.String, inputTokens.Int64, outputTokens.Int64, cacheTokens.Int64, operationID.String)
	}
	var observedCost float64
	var observedTokens int64
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT observed_cost_usd::double precision, observed_tokens
		FROM agent_quota_windows WHERE account_id = $1::uuid`, accountID,
	).Scan(&observedCost, &observedTokens); err != nil {
		t.Fatalf("query window: %v", err)
	}
	if diff := observedCost - 0.00996; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("window observed cost = %v, want 0.00996", observedCost)
	}
	if observedTokens != 1500 {
		t.Fatalf("window observed tokens = %d, want 1500", observedTokens)
	}

	// Replaying the same idempotency key must not duplicate the row or window.
	if err := adapter.RecordUsage(ctx, record); err != nil {
		t.Fatalf("RecordUsage replay: %v", err)
	}
	var totalRows int
	if err := pgtest.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_quota_usage_ledger`).Scan(&totalRows); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if totalRows != 1 {
		t.Fatalf("ledger rows after replay = %d, want 1", totalRows)
	}
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT observed_cost_usd::double precision, observed_tokens
		FROM agent_quota_windows WHERE account_id = $1::uuid`, accountID,
	).Scan(&observedCost, &observedTokens); err != nil {
		t.Fatalf("query window after replay: %v", err)
	}
	windowDiff := observedCost - 0.00996
	if observedTokens != 1500 || windowDiff > 1e-9 || windowDiff < -1e-9 {
		t.Fatalf("window after replay cost=%v tokens=%d", observedCost, observedTokens)
	}

	// Reported provider cost wins over computed pricing.
	reported := record
	reported.IdempotencyKey = "op_usage:step:2:llm"
	reported.Usage.CostMicroUSD = 50_000
	if err := adapter.RecordUsage(ctx, reported); err != nil {
		t.Fatalf("RecordUsage reported: %v", err)
	}
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT cost_usd::double precision, cost_source FROM agent_quota_usage_ledger
		WHERE external_event_id = $1`, reported.IdempotencyKey,
	).Scan(&costUSD, &costSource); err != nil {
		t.Fatalf("query reported ledger: %v", err)
	}
	if !costUSD.Valid || costUSD.Float64 != 0.05 || costSource.String != "reported" {
		t.Fatalf("reported ledger cost=%v source=%v", costUSD, costSource)
	}

	// Unknown model pricing: row still recorded, cost stays NULL.
	seedOperation(t, "op_unknown", billingUser, "", "openai", "unknown-model", 0, nil)
	unknown := runtime.UsageRecord{
		OperationID: "op_unknown", UserID: billingUser, Provider: "openai", Model: "unknown-model",
		Usage: model.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}, RecordedAt: now,
		IdempotencyKey: "op_unknown:step:1:llm",
	}
	if err := adapter.RecordUsage(ctx, unknown); err != nil {
		t.Fatalf("RecordUsage unknown: %v", err)
	}
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT cost_usd::double precision, cost_source FROM agent_quota_usage_ledger
		WHERE external_event_id = $1`, unknown.IdempotencyKey,
	).Scan(&costUSD, &costSource); err != nil {
		t.Fatalf("query unknown ledger: %v", err)
	}
	if costUSD.Valid || costSource.String != "unknown" {
		t.Fatalf("unknown ledger cost=%v source=%v", costUSD, costSource)
	}
}
