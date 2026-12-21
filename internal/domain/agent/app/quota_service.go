package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// QuotaService implements quota observation and projection rules over the
// PostgreSQL quota store. It never calls a model provider or debits a balance.
type QuotaService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewQuotaService creates the quota application service.
func NewQuotaService(db *sql.DB, opts ...ResourceServiceOption) *QuotaService {
	cfg := newResourceServiceConfig(opts)
	return &QuotaService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *QuotaService) quotaStore(actor Actor) *store.AgentQuotaStore {
	return store.NewAgentQuotaStore(s.db, store.AgentQuotaStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapQuotaError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrReferenceViolation) {
		return notFound("quota account or referenced record not found")
	}
	return mapStoreError(operation, err)
}

// UpsertWindow inserts or updates one quota window by its natural key.
func (s *QuotaService) UpsertWindow(
	ctx context.Context,
	actor Actor,
	input store.QuotaWindowInput,
) (*store.QuotaWindowRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.AccountID) == "" {
		return nil, badRequest("account id is required")
	}
	if err := core.ValidateQuotaWindow(
		input.LimitType, input.WindowStartAt, input.ResetsAt, input.WindowSeconds,
		input.PeakUtilization, input.LastUtilization,
	); err != nil {
		return nil, validationError(err)
	}
	rec, err := s.quotaStore(normalized).UpsertWindow(ctx, input)
	if err != nil {
		return nil, mapQuotaError("upsert quota window", err)
	}
	return rec, nil
}

// ListWindows lists scoped quota windows for one visible account.
func (s *QuotaService) ListWindows(
	ctx context.Context,
	actor Actor,
	params store.ListQuotaWindowsParams,
) ([]*store.QuotaWindowRecord, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(params.AccountID) == "" {
		return nil, 0, badRequest("account id is required")
	}
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	items, total, err := s.quotaStore(normalized).ListWindows(ctx, params)
	if err != nil {
		return nil, 0, mapQuotaError("list quota windows", err)
	}
	return items, total, nil
}

// CreateSnapshot appends one provider utilization snapshot.
func (s *QuotaService) CreateSnapshot(
	ctx context.Context,
	actor Actor,
	input store.QuotaSnapshotInput,
) (*store.QuotaSnapshotRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.AccountID) == "" {
		return nil, badRequest("account id is required")
	}
	capturedAt := s.now().UTC()
	if input.CapturedAt != nil {
		capturedAt = input.CapturedAt.UTC()
	}
	if err := core.ValidateQuotaSnapshot(input.LimitType, input.Utilization, capturedAt); err != nil {
		return nil, validationError(err)
	}
	rec, err := s.quotaStore(normalized).CreateSnapshot(ctx, input)
	if err != nil {
		return nil, mapQuotaError("create quota snapshot", err)
	}
	return rec, nil
}

// ListSnapshots lists scoped snapshots for one visible account.
func (s *QuotaService) ListSnapshots(
	ctx context.Context,
	actor Actor,
	params store.ListQuotaSnapshotsParams,
) ([]*store.QuotaSnapshotRecord, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(params.AccountID) == "" {
		return nil, 0, badRequest("account id is required")
	}
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	items, total, err := s.quotaStore(normalized).ListSnapshots(ctx, params)
	if err != nil {
		return nil, 0, mapQuotaError("list quota snapshots", err)
	}
	return items, total, nil
}

// LatestSnapshots returns the newest snapshot per (limit_type, scope_key).
func (s *QuotaService) LatestSnapshots(
	ctx context.Context,
	actor Actor,
	params store.LatestQuotaSnapshotsParams,
) ([]*store.QuotaSnapshotRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.AccountID) == "" {
		return nil, badRequest("account id is required")
	}
	items, err := s.quotaStore(normalized).LatestSnapshots(ctx, params)
	if err != nil {
		return nil, mapQuotaError("get latest quota snapshots", err)
	}
	return items, nil
}

// CreateCalibration appends one learned capacity calibration.
func (s *QuotaService) CreateCalibration(
	ctx context.Context,
	actor Actor,
	input store.QuotaCalibrationInput,
) (*store.QuotaCalibrationRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.AccountID) == "" {
		return nil, badRequest("account id is required")
	}
	if err := core.ValidateQuotaCalibration(
		input.LimitType, input.CapacityUSD, input.SampleCount,
		input.CapacityTokensEquivalent, input.Confidence, input.WindowSeconds, input.ModelMix,
	); err != nil {
		return nil, validationError(err)
	}
	rec, err := s.quotaStore(normalized).CreateCalibration(ctx, input)
	if err != nil {
		return nil, mapQuotaError("create quota calibration", err)
	}
	return rec, nil
}

// LatestCalibration returns the newest calibration for a bucket, or nil when
// none exists.
func (s *QuotaService) LatestCalibration(
	ctx context.Context,
	actor Actor,
	params store.LatestQuotaCalibrationParams,
) (*store.QuotaCalibrationRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.AccountID) == "" {
		return nil, badRequest("account id is required")
	}
	if err := core.ValidateQuotaLimitType(params.LimitType); err != nil {
		return nil, validationError(err)
	}
	rec, err := s.quotaStore(normalized).LatestCalibration(ctx, params)
	if err != nil {
		return nil, mapQuotaError("get latest quota calibration", err)
	}
	return rec, nil
}

// ListCalibrations lists scoped calibrations for one visible account.
func (s *QuotaService) ListCalibrations(
	ctx context.Context,
	actor Actor,
	params store.ListQuotaCalibrationsParams,
) ([]*store.QuotaCalibrationRecord, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(params.AccountID) == "" {
		return nil, 0, badRequest("account id is required")
	}
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	items, total, err := s.quotaStore(normalized).ListCalibrations(ctx, params)
	if err != nil {
		return nil, 0, mapQuotaError("list quota calibrations", err)
	}
	return items, total, nil
}

// CreateUsageLedger appends one idempotent usage row.
func (s *QuotaService) CreateUsageLedger(
	ctx context.Context,
	actor Actor,
	input store.QuotaUsageLedgerInput,
) (*store.QuotaUsageLedgerRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	if input.OccurredAt.IsZero() {
		input.OccurredAt = s.now().UTC()
	} else {
		input.OccurredAt = input.OccurredAt.UTC()
	}
	if err := core.ValidateQuotaUsageLedger(
		input.Provider, input.OccurredAt, input.InputTokens, input.OutputTokens,
		input.CacheReadTokens, input.CacheWriteTokens, input.ReasoningTokens, input.CostUSD,
	); err != nil {
		return nil, false, validationError(err)
	}
	rec, created, err := s.quotaStore(normalized).CreateUsageLedger(ctx, input)
	if err != nil {
		return nil, false, mapQuotaError("create quota usage ledger", err)
	}
	return rec, created, nil
}

// ListUsageLedger lists scoped usage rows, oldest occurred first.
func (s *QuotaService) ListUsageLedger(
	ctx context.Context,
	actor Actor,
	params store.ListQuotaUsageLedgerParams,
) ([]*store.QuotaUsageLedgerRecord, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	items, total, err := s.quotaStore(normalized).ListUsageLedger(ctx, params)
	if err != nil {
		return nil, 0, mapQuotaError("list quota usage ledger", err)
	}
	return items, total, nil
}

// SummarizeUsage aggregates reported usage in the caller's scope.
func (s *QuotaService) SummarizeUsage(
	ctx context.Context,
	actor Actor,
	params store.QuotaUsageSummaryParams,
) (*store.QuotaUsageSummary, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	summary, err := s.quotaStore(normalized).SummarizeUsage(ctx, params)
	if err != nil {
		return nil, mapQuotaError("summarize quota usage", err)
	}
	return summary, nil
}
