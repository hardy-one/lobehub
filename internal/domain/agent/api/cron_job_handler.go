package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CronJobHandler adapts AgentCronJobService RPCs to app.CronJobService.
type CronJobHandler struct {
	service *app.CronJobService
}

var _ agentv1connect.AgentCronJobServiceHandler = (*CronJobHandler)(nil)

// NewCronJobHandler builds a cron job handler over the PostgreSQL pool.
func NewCronJobHandler(db *sql.DB, opts ...HandlerOption) *CronJobHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &CronJobHandler{service: app.NewCronJobService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *CronJobHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentCronJobServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *CronJobHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func agentCronJobToProto(rec *store.AgentCronJobRecord) (*agentv1.AgentCronJob, error) {
	editData, err := toProtoValue(rec.EditData)
	if err != nil {
		return nil, err
	}
	executionConditions, err := toProtoStruct(rec.ExecutionConditions)
	if err != nil {
		return nil, err
	}
	lastExecutedAt, err := toProtoOptionalTimestamp(rec.LastExecutedAt)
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
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentCronJob{
		Id:                  rec.ID,
		AgentId:             rec.AgentID,
		GroupId:             rec.GroupID,
		UserId:              rec.UserID,
		WorkspaceId:         rec.WorkspaceID,
		Name:                rec.Name,
		Description:         rec.Description,
		Enabled:             rec.Enabled,
		CronPattern:         rec.CronPattern,
		Timezone:            rec.Timezone,
		Content:             rec.Content,
		EditData:            editData,
		MaxExecutions:       int32PtrFromInt(rec.MaxExecutions),
		RemainingExecutions: int32PtrFromInt(rec.RemainingExecutions),
		ExecutionConditions: executionConditions,
		LastExecutedAt:      lastExecutedAt,
		TotalExecutions:     int32Value(rec.TotalExecutions),
		AccessedAt:          accessedAt,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
		DeletedAt:           deletedAt,
		IsDeleted:           rec.IsDeleted,
	}, nil
}

func quotaNullableConditionsFromProto(
	value *agentv1.QuotaNullableValue,
) (store.Optional[map[string]any], error) {
	if value == nil {
		return store.Optional[map[string]any]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any](), nil
	}
	object, ok := value.Value.AsInterface().(map[string]any)
	if !ok {
		return store.Optional[map[string]any]{}, invalidArgument("execution_conditions must be a JSON object")
	}
	return store.SetOptional(object), nil
}

// CreateAgentCronJob creates one scoped cron job.
func (h *CronJobHandler) CreateAgentCronJob(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentCronJobRequest],
) (*connect.Response[agentv1.CreateAgentCronJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.CreateJob(ctx, appActor(actor), store.CreateAgentCronJobInput{
		AgentID:             msg.GetAgentId(),
		GroupID:             msg.GroupId,
		Name:                msg.Name,
		Description:         msg.Description,
		Enabled:             msg.Enabled,
		CronPattern:         msg.GetCronPattern(),
		Timezone:            msg.Timezone,
		Content:             msg.GetContent(),
		EditData:            valueToAny(msg.EditData),
		MaxExecutions:       intPtrFromInt32(msg.MaxExecutions),
		ExecutionConditions: structToMap(msg.ExecutionConditions),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentCronJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentCronJobResponse{Job: job}), nil
}

// GetAgentCronJob returns one live scoped cron job.
func (h *CronJobHandler) GetAgentCronJob(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentCronJobRequest],
) (*connect.Response[agentv1.GetAgentCronJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetJob(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentCronJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentCronJobResponse{Job: job}), nil
}

// ListAgentCronJobs lists scoped cron jobs.
func (h *CronJobHandler) ListAgentCronJobs(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentCronJobsRequest],
) (*connect.Response[agentv1.ListAgentCronJobsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListJobs(ctx, appActor(actor), store.ListAgentCronJobsParams{
		AgentID: msg.AgentId,
		GroupID: msg.GroupId,
		Enabled: msg.Enabled,
		Keyword: msg.Keyword,
		Limit:   int(msg.GetLimit()),
		Offset:  int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentCronJob, 0, len(items))
	for _, rec := range items {
		job, mapErr := agentCronJobToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, job)
	}
	return connect.NewResponse(&agentv1.ListAgentCronJobsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// UpdateAgentCronJob patches one scoped cron job.
func (h *CronJobHandler) UpdateAgentCronJob(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentCronJobRequest],
) (*connect.Response[agentv1.UpdateAgentCronJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	executionConditions, err := quotaNullableConditionsFromProto(msg.ExecutionConditions)
	if err != nil {
		return nil, err
	}
	update := store.AgentCronJobUpdate{
		Name:                quotaNullableStringFromProto(msg.Name),
		Description:         quotaNullableStringFromProto(msg.Description),
		CronPattern:         store.Optional[string]{},
		Timezone:            quotaNullableStringFromProto(msg.Timezone),
		Content:             store.Optional[string]{},
		EditData:            quotaNullableValueFromProto(msg.EditData),
		MaxExecutions:       quotaNullableInt32FromProto(msg.MaxExecutions),
		ExecutionConditions: executionConditions,
	}
	if msg.Enabled != nil {
		update.Enabled = store.SetOptional(*msg.Enabled)
	}
	if msg.CronPattern != nil {
		update.CronPattern = store.SetOptional(*msg.CronPattern)
	}
	if msg.Content != nil {
		update.Content = store.SetOptional(*msg.Content)
	}
	rec, err := h.service.UpdateJob(ctx, appActor(actor), msg.GetId(), update)
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentCronJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentCronJobResponse{Job: job}), nil
}

// DeleteAgentCronJob soft-deletes one scoped cron job.
func (h *CronJobHandler) DeleteAgentCronJob(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentCronJobRequest],
) (*connect.Response[agentv1.DeleteAgentCronJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, deletedAt, err := h.service.DeleteJob(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	deletedAtProto, err := toProtoOptionalTimestamp(deletedAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.DeleteAgentCronJobResponse{
		Deleted:   deleted,
		Id:        req.Msg.GetId(),
		DeletedAt: deletedAtProto,
	}), nil
}

// PauseAgentCronJob disables one scoped cron job.
func (h *CronJobHandler) PauseAgentCronJob(
	ctx context.Context,
	req *connect.Request[agentv1.PauseAgentCronJobRequest],
) (*connect.Response[agentv1.PauseAgentCronJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.PauseJob(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentCronJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.PauseAgentCronJobResponse{Job: job}), nil
}

// ResumeAgentCronJob enables one scoped cron job, optionally resetting counters.
func (h *CronJobHandler) ResumeAgentCronJob(
	ctx context.Context,
	req *connect.Request[agentv1.ResumeAgentCronJobRequest],
) (*connect.Response[agentv1.ResumeAgentCronJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.ResumeJob(
		ctx, appActor(actor), msg.GetId(), msg.GetResetExecutions(),
		intPtrFromInt32(msg.MaxExecutions),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentCronJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.ResumeAgentCronJobResponse{Job: job}), nil
}
