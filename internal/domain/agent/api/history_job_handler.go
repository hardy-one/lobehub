package api

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// HistoryJobHandler adapts AgentHistoryJobService RPCs to
// app.HistoryJobService.
type HistoryJobHandler struct {
	service *app.HistoryJobService
}

var _ agentv1connect.AgentHistoryJobServiceHandler = (*HistoryJobHandler)(nil)

// NewHistoryJobHandler builds a history job handler over the PostgreSQL pool.
func NewHistoryJobHandler(db *sql.DB, opts ...HandlerOption) *HistoryJobHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &HistoryJobHandler{service: app.NewHistoryJobService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *HistoryJobHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentHistoryJobServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *HistoryJobHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func agentHistoryJobTopicToProto(
	rec *store.AgentHistoryJobTopicRecord,
) (*agentv1.AgentHistoryJobTopic, error) {
	activityAt, err := toProtoTimestamp(rec.ActivityAt)
	if err != nil {
		return nil, err
	}
	payload, err := toProtoStruct(rec.Payload)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentHistoryJobTopic{
		Id:         rec.ID,
		JobId:      rec.JobID,
		TopicId:    rec.TopicID,
		Priority:   rec.Priority,
		ActivityAt: activityAt,
		Payload:    payload,
	}, nil
}

func agentHistoryJobToProto(rec *store.AgentHistoryJobRecord) (*agentv1.AgentHistoryJob, error) {
	payload, err := toProtoStruct(rec.Payload)
	if err != nil {
		return nil, err
	}
	completedAt, err := toProtoOptionalTimestamp(rec.CompletedAt)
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
	agents := make([]*agentv1.AgentHistoryJobAgent, 0, len(rec.Agents))
	for _, agent := range rec.Agents {
		agents = append(agents, &agentv1.AgentHistoryJobAgent{
			Id:      agent.ID,
			JobId:   agent.JobID,
			AgentId: agent.AgentID,
		})
	}
	groups := make([]*agentv1.AgentHistoryJobGroup, 0, len(rec.Groups))
	for _, group := range rec.Groups {
		groups = append(groups, &agentv1.AgentHistoryJobGroup{
			Id:      group.ID,
			JobId:   group.JobID,
			GroupId: group.GroupID,
		})
	}
	topics := make([]*agentv1.AgentHistoryJobTopic, 0, len(rec.Topics))
	for _, topic := range rec.Topics {
		topicRecord := topic
		mapped, mapErr := agentHistoryJobTopicToProto(&topicRecord)
		if mapErr != nil {
			return nil, mapErr
		}
		topics = append(topics, mapped)
	}
	return &agentv1.AgentHistoryJob{
		Id:                rec.ID,
		Status:            rec.Status,
		Type:              rec.Type,
		Payload:           payload,
		AgentIds:          rec.AgentIDs,
		SessionIds:        rec.SessionIDs,
		GroupIds:          rec.GroupIDs,
		SourceUserId:      rec.SourceUserID,
		SourceWorkspaceId: rec.SourceWorkspaceID,
		TargetUserId:      rec.TargetUserID,
		TargetWorkspaceId: rec.TargetWorkspaceID,
		TotalTopics:       int32Value(rec.TotalTopics),
		CompletedTopics:   int32Value(rec.CompletedTopics),
		CompletedAt:       completedAt,
		AccessedAt:        accessedAt,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
		Agents:            agents,
		Groups:            groups,
		Topics:            topics,
	}, nil
}

// CreateAgentHistoryJob creates one pending history job and associations.
func (h *HistoryJobHandler) CreateAgentHistoryJob(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentHistoryJobRequest],
) (*connect.Response[agentv1.CreateAgentHistoryJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	topics := make([]store.AgentHistoryJobTopicInput, 0, len(msg.Topics))
	for _, topic := range msg.Topics {
		if topic == nil {
			return nil, invalidArgument("topic input must not be null")
		}
		var activityAt time.Time
		if topic.ActivityAt != nil {
			parsed, parseErr := timeFromProtoOptional(topic.ActivityAt)
			if parseErr != nil {
				return nil, parseErr
			}
			if parsed != nil {
				activityAt = *parsed
			}
		}
		topics = append(topics, store.AgentHistoryJobTopicInput{
			TopicID:    topic.GetTopicId(),
			Priority:   topic.GetPriority(),
			ActivityAt: activityAt,
			Payload:    structToMap(topic.Payload),
		})
	}
	rec, err := h.service.CreateJob(ctx, appActor(actor), store.CreateAgentHistoryJobInput{
		Type:              msg.GetType(),
		Payload:           structToMap(msg.Payload),
		AgentIDs:          msg.GetAgentIds(),
		SessionIDs:        msg.GetSessionIds(),
		GroupIDs:          msg.GetGroupIds(),
		TargetUserID:      msg.GetTargetUserId(),
		TargetWorkspaceID: msg.TargetWorkspaceId,
		TotalTopics:       int(msg.GetTotalTopics()),
		Topics:            topics,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentHistoryJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentHistoryJobResponse{Job: job}), nil
}

// GetAgentHistoryJob returns one visible history job with associations.
func (h *HistoryJobHandler) GetAgentHistoryJob(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentHistoryJobRequest],
) (*connect.Response[agentv1.GetAgentHistoryJobResponse], error) {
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
	job, err := agentHistoryJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentHistoryJobResponse{Job: job}), nil
}

// ListAgentHistoryJobs lists visible history jobs with associations.
func (h *HistoryJobHandler) ListAgentHistoryJobs(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentHistoryJobsRequest],
) (*connect.Response[agentv1.ListAgentHistoryJobsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	createdFrom, err := timeFromProtoOptional(msg.CreatedFrom)
	if err != nil {
		return nil, err
	}
	createdTo, err := timeFromProtoOptional(msg.CreatedTo)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListJobs(ctx, appActor(actor), store.ListAgentHistoryJobsParams{
		Status:      msg.Status,
		Type:        msg.Type,
		AgentID:     msg.AgentId,
		GroupID:     msg.GroupId,
		TopicID:     msg.TopicId,
		CreatedFrom: createdFrom,
		CreatedTo:   createdTo,
		Limit:       int(msg.GetLimit()),
		Offset:      int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentHistoryJob, 0, len(items))
	for _, rec := range items {
		job, mapErr := agentHistoryJobToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, job)
	}
	return connect.NewResponse(&agentv1.ListAgentHistoryJobsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// UpdateAgentHistoryJobStatus advances one job's status and progress.
func (h *HistoryJobHandler) UpdateAgentHistoryJobStatus(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentHistoryJobStatusRequest],
) (*connect.Response[agentv1.UpdateAgentHistoryJobStatusResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	completedAt, err := timeFromProtoOptional(msg.CompletedAt)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateStatus(ctx, appActor(actor), msg.GetId(), store.UpdateAgentHistoryJobStatusInput{
		Status:          msg.GetStatus(),
		CompletedTopics: intPtrFromInt32(msg.CompletedTopics),
		CompletedAt:     completedAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	job, err := agentHistoryJobToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentHistoryJobStatusResponse{Job: job}), nil
}

// PrioritizeAgentHistoryJobTopic marks one pending job's topic as prioritized.
func (h *HistoryJobHandler) PrioritizeAgentHistoryJobTopic(
	ctx context.Context,
	req *connect.Request[agentv1.PrioritizeAgentHistoryJobTopicRequest],
) (*connect.Response[agentv1.PrioritizeAgentHistoryJobTopicResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.PrioritizeTopic(
		ctx, appActor(actor), msg.GetJobId(), msg.GetTopicId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	topic, err := agentHistoryJobTopicToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.PrioritizeAgentHistoryJobTopicResponse{Topic: topic}), nil
}

// DeleteAgentHistoryJob deletes one visible history job.
func (h *HistoryJobHandler) DeleteAgentHistoryJob(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentHistoryJobRequest],
) (*connect.Response[agentv1.DeleteAgentHistoryJobResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteJob(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteAgentHistoryJobResponse{
		Deleted: deleted,
		Id:      req.Msg.GetId(),
	}), nil
}
