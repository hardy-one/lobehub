package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// QuotaHandler adapts AgentQuotaService RPCs to app.QuotaService.
type QuotaHandler struct {
	service *app.QuotaService
}

var _ agentv1connect.AgentQuotaServiceHandler = (*QuotaHandler)(nil)

// NewQuotaHandler builds a quota handler over the PostgreSQL pool.
func NewQuotaHandler(db *sql.DB, opts ...HandlerOption) *QuotaHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &QuotaHandler{service: app.NewQuotaService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *QuotaHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentQuotaServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *QuotaHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func floatMapFromProtoStruct(value *structpb.Struct) (map[string]float64, error) {
	if value == nil {
		return nil, nil
	}
	source := value.AsMap()
	converted := make(map[string]float64, len(source))
	for key, raw := range source {
		number, ok := raw.(float64)
		if !ok {
			return nil, fmt.Errorf("model_mix.%s must be a number", key)
		}
		converted[key] = number
	}
	return converted, nil
}

func floatMapToProtoStruct(value map[string]float64) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	source := make(map[string]any, len(value))
	for key, number := range value {
		source[key] = number
	}
	return structpb.NewStruct(source)
}

func quotaWindowToProto(rec *store.QuotaWindowRecord) (*agentv1.QuotaWindow, error) {
	resetsAt, err := toProtoTimestamp(rec.ResetsAt)
	if err != nil {
		return nil, err
	}
	windowStartAt, err := toProtoTimestamp(rec.WindowStartAt)
	if err != nil {
		return nil, err
	}
	rateLimitedAt, err := toProtoOptionalTimestamp(rec.RateLimitedAt)
	if err != nil {
		return nil, err
	}
	firstSeenAt, err := toProtoOptionalTimestamp(rec.FirstSeenAt)
	if err != nil {
		return nil, err
	}
	lastSeenAt, err := toProtoOptionalTimestamp(rec.LastSeenAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.QuotaWindow{
		Id:                   rec.ID,
		AccountId:            rec.AccountID,
		UserId:               rec.UserID,
		WorkspaceId:          rec.WorkspaceID,
		LimitType:            rec.LimitType,
		ScopeKey:             rec.ScopeKey,
		ResetsAt:             resetsAt,
		WindowStartAt:        windowStartAt,
		WindowSeconds:        int32Value(rec.WindowSeconds),
		PeakUtilization:      int32Value(rec.PeakUtilization),
		LastUtilization:      int32PtrFromInt(rec.LastUtilization),
		RateLimitedAt:        rateLimitedAt,
		ObservedCostUsd:      rec.ObservedCostUSD,
		ObservedTokens:       rec.ObservedTokens,
		EstimatedCapacityUsd: rec.EstimatedCapacityUSD,
		Contaminated:         rec.Contaminated,
		FirstSeenAt:          firstSeenAt,
		LastSeenAt:           lastSeenAt,
		AccessedAt:           accessedAt,
		CreatedAt:            createdAt,
		UpdatedAt:            updatedAt,
	}, nil
}

func quotaSnapshotToProto(rec *store.QuotaSnapshotRecord) (*agentv1.QuotaSnapshot, error) {
	resetsAt, err := toProtoOptionalTimestamp(rec.ResetsAt)
	if err != nil {
		return nil, err
	}
	capturedAt, err := toProtoTimestamp(rec.CapturedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	raw, err := toProtoStruct(rec.Raw)
	if err != nil {
		return nil, err
	}
	return &agentv1.QuotaSnapshot{
		Id:          rec.ID,
		AccountId:   rec.AccountID,
		UserId:      rec.UserID,
		WorkspaceId: rec.WorkspaceID,
		DeviceId:    rec.DeviceID,
		LimitType:   rec.LimitType,
		ScopeKey:    rec.ScopeKey,
		ResetsAt:    resetsAt,
		Utilization: int32Value(rec.Utilization),
		Severity:    rec.Severity,
		IsActive:    rec.IsActive,
		CapturedAt:  capturedAt,
		Raw:         raw,
		CreatedAt:   createdAt,
	}, nil
}

func quotaCalibrationToProto(rec *store.QuotaCalibrationRecord) (*agentv1.QuotaCalibration, error) {
	calibratedAt, err := toProtoTimestamp(rec.CalibratedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	modelMix, err := floatMapToProtoStruct(rec.ModelMix)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	return &agentv1.QuotaCalibration{
		Id:                       rec.ID,
		AccountId:                rec.AccountID,
		UserId:                   rec.UserID,
		WorkspaceId:              rec.WorkspaceID,
		LimitType:                rec.LimitType,
		ScopeKey:                 rec.ScopeKey,
		CapacityUsd:              rec.CapacityUSD,
		CapacityTokensEquivalent: rec.CapacityTokensEquivalent,
		ModelMix:                 modelMix,
		SampleCount:              int32Value(rec.SampleCount),
		Confidence:               rec.Confidence,
		Method:                   rec.Method,
		WindowSeconds:            int32PtrFromInt(rec.WindowSeconds),
		CalibratedAt:             calibratedAt,
		Metadata:                 metadata,
		CreatedAt:                createdAt,
	}, nil
}

func quotaUsageLedgerToProto(rec *store.QuotaUsageLedgerRecord) (*agentv1.QuotaUsageLedger, error) {
	occurredAt, err := toProtoTimestamp(rec.OccurredAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	return &agentv1.QuotaUsageLedger{
		Id:               rec.ID,
		AccountId:        rec.AccountID,
		UserId:           rec.UserID,
		WorkspaceId:      rec.WorkspaceID,
		Provider:         rec.Provider,
		Model:            rec.Model,
		OccurredAt:       occurredAt,
		InputTokens:      int32PtrFromInt(rec.InputTokens),
		OutputTokens:     int32PtrFromInt(rec.OutputTokens),
		CacheReadTokens:  int32PtrFromInt(rec.CacheReadTokens),
		CacheWriteTokens: int32PtrFromInt(rec.CacheWriteTokens),
		ReasoningTokens:  int32PtrFromInt(rec.ReasoningTokens),
		CostUsd:          rec.CostUSD,
		CostSource:       rec.CostSource,
		MessageId:        rec.MessageID,
		OperationId:      rec.OperationID,
		TopicId:          rec.TopicID,
		AgentId:          rec.AgentID,
		ExternalEventId:  rec.ExternalEventID,
		Metadata:         metadata,
		CreatedAt:        createdAt,
	}, nil
}

// UpsertQuotaWindow creates or updates one quota window by natural key.
func (h *QuotaHandler) UpsertQuotaWindow(
	ctx context.Context,
	req *connect.Request[agentv1.UpsertQuotaWindowRequest],
) (*connect.Response[agentv1.UpsertQuotaWindowResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	resetsAt, err := timeFromProtoRequired(msg.GetResetsAt(), "resets_at")
	if err != nil {
		return nil, err
	}
	windowStartAt, err := timeFromProtoRequired(msg.GetWindowStartAt(), "window_start_at")
	if err != nil {
		return nil, err
	}
	rateLimitedAt, err := timeFromProtoOptional(msg.RateLimitedAt)
	if err != nil {
		return nil, err
	}
	firstSeenAt, err := timeFromProtoOptional(msg.FirstSeenAt)
	if err != nil {
		return nil, err
	}
	lastSeenAt, err := timeFromProtoOptional(msg.LastSeenAt)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpsertWindow(ctx, appActor(actor), store.QuotaWindowInput{
		AccountID:            msg.GetAccountId(),
		LimitType:            msg.GetLimitType(),
		ScopeKey:             msg.GetScopeKey(),
		ResetsAt:             resetsAt,
		WindowStartAt:        windowStartAt,
		WindowSeconds:        int(msg.GetWindowSeconds()),
		PeakUtilization:      int(msg.GetPeakUtilization()),
		LastUtilization:      intPtrFromInt32(msg.LastUtilization),
		RateLimitedAt:        rateLimitedAt,
		ObservedCostUSD:      msg.ObservedCostUsd,
		ObservedTokens:       msg.ObservedTokens,
		EstimatedCapacityUSD: msg.EstimatedCapacityUsd,
		Contaminated:         msg.GetContaminated(),
		FirstSeenAt:          firstSeenAt,
		LastSeenAt:           lastSeenAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	window, err := quotaWindowToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpsertQuotaWindowResponse{Window: window}), nil
}

// ListQuotaWindows lists scoped windows for one visible account.
func (h *QuotaHandler) ListQuotaWindows(
	ctx context.Context,
	req *connect.Request[agentv1.ListQuotaWindowsRequest],
) (*connect.Response[agentv1.ListQuotaWindowsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	resetsFrom, err := timeFromProtoOptional(msg.ResetsFrom)
	if err != nil {
		return nil, err
	}
	resetsTo, err := timeFromProtoOptional(msg.ResetsTo)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListWindows(ctx, appActor(actor), store.ListQuotaWindowsParams{
		AccountID:  msg.GetAccountId(),
		LimitType:  msg.LimitType,
		ScopeKey:   msg.ScopeKey,
		ResetsFrom: resetsFrom,
		ResetsTo:   resetsTo,
		Limit:      int(msg.GetLimit()),
		Offset:     int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.QuotaWindow, 0, len(items))
	for _, rec := range items {
		window, mapErr := quotaWindowToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, window)
	}
	return connect.NewResponse(&agentv1.ListQuotaWindowsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// CreateQuotaSnapshot appends one utilization snapshot.
func (h *QuotaHandler) CreateQuotaSnapshot(
	ctx context.Context,
	req *connect.Request[agentv1.CreateQuotaSnapshotRequest],
) (*connect.Response[agentv1.CreateQuotaSnapshotResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	resetsAt, err := timeFromProtoOptional(msg.ResetsAt)
	if err != nil {
		return nil, err
	}
	capturedAt, err := timeFromProtoOptional(msg.CapturedAt)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateSnapshot(ctx, appActor(actor), store.QuotaSnapshotInput{
		AccountID:   msg.GetAccountId(),
		DeviceID:    msg.DeviceId,
		LimitType:   msg.GetLimitType(),
		ScopeKey:    msg.GetScopeKey(),
		ResetsAt:    resetsAt,
		Utilization: int(msg.GetUtilization()),
		Severity:    msg.Severity,
		IsActive:    msg.IsActive,
		CapturedAt:  capturedAt,
		Raw:         structToMap(msg.Raw),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	snapshot, err := quotaSnapshotToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateQuotaSnapshotResponse{Snapshot: snapshot}), nil
}

// ListQuotaSnapshots lists snapshots for one visible account.
func (h *QuotaHandler) ListQuotaSnapshots(
	ctx context.Context,
	req *connect.Request[agentv1.ListQuotaSnapshotsRequest],
) (*connect.Response[agentv1.ListQuotaSnapshotsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	capturedFrom, err := timeFromProtoOptional(msg.CapturedFrom)
	if err != nil {
		return nil, err
	}
	capturedTo, err := timeFromProtoOptional(msg.CapturedTo)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListSnapshots(ctx, appActor(actor), store.ListQuotaSnapshotsParams{
		AccountID:    msg.GetAccountId(),
		LimitType:    msg.LimitType,
		ScopeKey:     msg.ScopeKey,
		CapturedFrom: capturedFrom,
		CapturedTo:   capturedTo,
		Limit:        int(msg.GetLimit()),
		Offset:       int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.QuotaSnapshot, 0, len(items))
	for _, rec := range items {
		snapshot, mapErr := quotaSnapshotToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, snapshot)
	}
	return connect.NewResponse(&agentv1.ListQuotaSnapshotsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// GetLatestQuotaSnapshots returns the newest snapshot per bucket.
func (h *QuotaHandler) GetLatestQuotaSnapshots(
	ctx context.Context,
	req *connect.Request[agentv1.GetLatestQuotaSnapshotsRequest],
) (*connect.Response[agentv1.GetLatestQuotaSnapshotsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, err := h.service.LatestSnapshots(ctx, appActor(actor), store.LatestQuotaSnapshotsParams{
		AccountID: msg.GetAccountId(),
		LimitType: msg.LimitType,
		ScopeKey:  msg.ScopeKey,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.QuotaSnapshot, 0, len(items))
	for _, rec := range items {
		snapshot, mapErr := quotaSnapshotToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, snapshot)
	}
	return connect.NewResponse(&agentv1.GetLatestQuotaSnapshotsResponse{Items: out}), nil
}

// CreateQuotaCalibration appends one capacity calibration.
func (h *QuotaHandler) CreateQuotaCalibration(
	ctx context.Context,
	req *connect.Request[agentv1.CreateQuotaCalibrationRequest],
) (*connect.Response[agentv1.CreateQuotaCalibrationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	modelMix, err := floatMapFromProtoStruct(msg.ModelMix)
	if err != nil {
		return nil, invalidArgument(err.Error())
	}
	calibratedAt, err := timeFromProtoOptional(msg.CalibratedAt)
	if err != nil {
		return nil, err
	}
	var windowSeconds *int
	if msg.WindowSeconds != nil {
		converted := int(*msg.WindowSeconds)
		windowSeconds = &converted
	}
	rec, err := h.service.CreateCalibration(ctx, appActor(actor), store.QuotaCalibrationInput{
		AccountID:                msg.GetAccountId(),
		LimitType:                msg.GetLimitType(),
		ScopeKey:                 msg.GetScopeKey(),
		CapacityUSD:              msg.GetCapacityUsd(),
		CapacityTokensEquivalent: msg.CapacityTokensEquivalent,
		ModelMix:                 modelMix,
		SampleCount:              int(msg.GetSampleCount()),
		Confidence:               msg.Confidence,
		Method:                   msg.Method,
		WindowSeconds:            windowSeconds,
		CalibratedAt:             calibratedAt,
		Metadata:                 structToMap(msg.Metadata),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	calibration, err := quotaCalibrationToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateQuotaCalibrationResponse{
		Calibration: calibration,
	}), nil
}

// GetLatestQuotaCalibration returns the newest calibration for a bucket.
func (h *QuotaHandler) GetLatestQuotaCalibration(
	ctx context.Context,
	req *connect.Request[agentv1.GetLatestQuotaCalibrationRequest],
) (*connect.Response[agentv1.GetLatestQuotaCalibrationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.LatestCalibration(ctx, appActor(actor), store.LatestQuotaCalibrationParams{
		AccountID: msg.GetAccountId(),
		LimitType: msg.GetLimitType(),
		ScopeKey:  msg.GetScopeKey(),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	if rec == nil {
		return connect.NewResponse(&agentv1.GetLatestQuotaCalibrationResponse{Found: false}), nil
	}
	calibration, err := quotaCalibrationToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetLatestQuotaCalibrationResponse{
		Calibration: calibration,
		Found:       true,
	}), nil
}

// ListQuotaCalibrations lists calibrations for one visible account.
func (h *QuotaHandler) ListQuotaCalibrations(
	ctx context.Context,
	req *connect.Request[agentv1.ListQuotaCalibrationsRequest],
) (*connect.Response[agentv1.ListQuotaCalibrationsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	calibratedFrom, err := timeFromProtoOptional(msg.CalibratedFrom)
	if err != nil {
		return nil, err
	}
	calibratedTo, err := timeFromProtoOptional(msg.CalibratedTo)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListCalibrations(ctx, appActor(actor), store.ListQuotaCalibrationsParams{
		AccountID:      msg.GetAccountId(),
		LimitType:      msg.LimitType,
		ScopeKey:       msg.ScopeKey,
		CalibratedFrom: calibratedFrom,
		CalibratedTo:   calibratedTo,
		Limit:          int(msg.GetLimit()),
		Offset:         int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.QuotaCalibration, 0, len(items))
	for _, rec := range items {
		calibration, mapErr := quotaCalibrationToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, calibration)
	}
	return connect.NewResponse(&agentv1.ListQuotaCalibrationsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// CreateQuotaUsageLedger appends one idempotent usage row.
func (h *QuotaHandler) CreateQuotaUsageLedger(
	ctx context.Context,
	req *connect.Request[agentv1.CreateQuotaUsageLedgerRequest],
) (*connect.Response[agentv1.CreateQuotaUsageLedgerResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	occurredAt, err := timeFromProtoOptional(msg.OccurredAt)
	if err != nil {
		return nil, err
	}
	var occurredAtValue time.Time
	if occurredAt != nil {
		occurredAtValue = *occurredAt
	}
	rec, created, err := h.service.CreateUsageLedger(ctx, appActor(actor), store.QuotaUsageLedgerInput{
		AccountID:        msg.AccountId,
		Provider:         msg.GetProvider(),
		Model:            msg.Model,
		OccurredAt:       occurredAtValue,
		InputTokens:      intPtrFromInt32(msg.InputTokens),
		OutputTokens:     intPtrFromInt32(msg.OutputTokens),
		CacheReadTokens:  intPtrFromInt32(msg.CacheReadTokens),
		CacheWriteTokens: intPtrFromInt32(msg.CacheWriteTokens),
		ReasoningTokens:  intPtrFromInt32(msg.ReasoningTokens),
		CostUSD:          msg.CostUsd,
		CostSource:       msg.CostSource,
		MessageID:        msg.MessageId,
		OperationID:      msg.OperationId,
		TopicID:          msg.TopicId,
		AgentID:          msg.AgentId,
		ExternalEventID:  msg.ExternalEventId,
		Metadata:         structToMap(msg.Metadata),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	ledger, err := quotaUsageLedgerToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateQuotaUsageLedgerResponse{
		Ledger:  ledger,
		Created: created,
	}), nil
}

// ListQuotaUsageLedger lists usage rows in the caller's scope.
func (h *QuotaHandler) ListQuotaUsageLedger(
	ctx context.Context,
	req *connect.Request[agentv1.ListQuotaUsageLedgerRequest],
) (*connect.Response[agentv1.ListQuotaUsageLedgerResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	occurredFrom, err := timeFromProtoOptional(msg.OccurredFrom)
	if err != nil {
		return nil, err
	}
	occurredTo, err := timeFromProtoOptional(msg.OccurredTo)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListUsageLedger(ctx, appActor(actor), store.ListQuotaUsageLedgerParams{
		AccountID:    msg.AccountId,
		Provider:     msg.Provider,
		Model:        msg.Model,
		AgentID:      msg.AgentId,
		TopicID:      msg.TopicId,
		MessageID:    msg.MessageId,
		OperationID:  msg.OperationId,
		OccurredFrom: occurredFrom,
		OccurredTo:   occurredTo,
		Limit:        int(msg.GetLimit()),
		Offset:       int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.QuotaUsageLedger, 0, len(items))
	for _, rec := range items {
		ledger, mapErr := quotaUsageLedgerToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, ledger)
	}
	return connect.NewResponse(&agentv1.ListQuotaUsageLedgerResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// GetQuotaUsageSummary aggregates reported cost and tokens.
func (h *QuotaHandler) GetQuotaUsageSummary(
	ctx context.Context,
	req *connect.Request[agentv1.GetQuotaUsageSummaryRequest],
) (*connect.Response[agentv1.GetQuotaUsageSummaryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	occurredFrom, err := timeFromProtoOptional(msg.OccurredFrom)
	if err != nil {
		return nil, err
	}
	occurredTo, err := timeFromProtoOptional(msg.OccurredTo)
	if err != nil {
		return nil, err
	}
	summary, err := h.service.SummarizeUsage(ctx, appActor(actor), store.QuotaUsageSummaryParams{
		AccountID:    msg.AccountId,
		Provider:     msg.Provider,
		OccurredFrom: occurredFrom,
		OccurredTo:   occurredTo,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.GetQuotaUsageSummaryResponse{
		EntryCount:       summary.EntryCount,
		TotalCostUsd:     summary.TotalCostUSD,
		InputTokens:      summary.InputTokens,
		OutputTokens:     summary.OutputTokens,
		CacheReadTokens:  summary.CacheReadTokens,
		CacheWriteTokens: summary.CacheWriteTokens,
		ReasoningTokens:  summary.ReasoningTokens,
	}), nil
}
