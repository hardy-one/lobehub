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

// LabelHandler adapts AgentLabelService RPCs to app.LabelService.
type LabelHandler struct {
	service *app.LabelService
}

var _ agentv1connect.AgentLabelServiceHandler = (*LabelHandler)(nil)

// NewLabelHandler builds a label handler over the PostgreSQL pool.
func NewLabelHandler(db *sql.DB, opts ...HandlerOption) *LabelHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &LabelHandler{service: app.NewLabelService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *LabelHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentLabelServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *LabelHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateAgentLabel creates one scoped label.
func (h *LabelHandler) CreateAgentLabel(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentLabelRequest],
) (*connect.Response[agentv1.CreateAgentLabelResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.CreateLabel(ctx, appActor(actor), store.CreateAgentLabelInput{
		Name:        msg.GetName(),
		Description: msg.Description,
		Color:       msg.Color,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	label, err := toProtoAgentLabel(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentLabelResponse{Label: label}), nil
}

// GetAgentLabel returns one scoped label.
func (h *LabelHandler) GetAgentLabel(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentLabelRequest],
) (*connect.Response[agentv1.GetAgentLabelResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetLabel(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	label, err := toProtoAgentLabel(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentLabelResponse{Label: label}), nil
}

// ListAgentLabels lists scoped labels with filters and pagination.
func (h *LabelHandler) ListAgentLabels(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentLabelsRequest],
) (*connect.Response[agentv1.ListAgentLabelsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListLabels(ctx, appActor(actor), store.ListAgentLabelsParams{
		Query:    msg.Query,
		Archived: msg.Archived,
		Limit:    int(msg.GetLimit()),
		Offset:   int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentLabel, 0, len(items))
	for _, rec := range items {
		label, err := toProtoAgentLabel(rec)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, label)
	}
	return connect.NewResponse(&agentv1.ListAgentLabelsResponse{
		Items: out,
		Total: int32(total),
	}), nil
}

// UpdateAgentLabel patches one scoped label.
func (h *LabelHandler) UpdateAgentLabel(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentLabelRequest],
) (*connect.Response[agentv1.UpdateAgentLabelResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	update := store.AgentLabelUpdate{
		Description: optionalStringFromResourceNullable(msg.Description),
		Color:       optionalStringFromResourceNullable(msg.Color),
	}
	if msg.Name != nil {
		if msg.Name.Value == nil {
			update.Name = store.ClearOptional[string]()
		} else {
			update.Name = store.SetOptional(*msg.Name.Value)
		}
	}
	if msg.Archived != nil {
		update.Archived = store.SetOptional(*msg.Archived)
	}
	rec, err := h.service.UpdateLabel(ctx, appActor(actor), msg.GetId(), update)
	if err != nil {
		return nil, mapAppError(err)
	}
	label, err := toProtoAgentLabel(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentLabelResponse{Label: label}), nil
}

// DeleteAgentLabel deletes one scoped label and cascades assignments.
func (h *LabelHandler) DeleteAgentLabel(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentLabelRequest],
) (*connect.Response[agentv1.DeleteAgentLabelResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, deleted, err := h.service.DeleteLabel(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteAgentLabelResponse{
		Deleted: deleted,
		Id:      id,
	}), nil
}

// SetAgentLabels replaces one visible agent's full label set.
func (h *LabelHandler) SetAgentLabels(
	ctx context.Context,
	req *connect.Request[agentv1.SetAgentLabelsRequest],
) (*connect.Response[agentv1.SetAgentLabelsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	ids, err := h.service.SetAgentLabels(
		ctx, appActor(actor), msg.GetAgentId(), msg.GetLabelIds())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.SetAgentLabelsResponse{LabelIds: ids}), nil
}

// ToggleAgentLabel applies or removes one label for one visible agent.
func (h *LabelHandler) ToggleAgentLabel(
	ctx context.Context,
	req *connect.Request[agentv1.ToggleAgentLabelRequest],
) (*connect.Response[agentv1.ToggleAgentLabelResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	ids, err := h.service.ToggleAgentLabel(
		ctx, appActor(actor), msg.GetAgentId(), msg.GetLabelId(), msg.GetAssigned())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.ToggleAgentLabelResponse{LabelIds: ids}), nil
}

// ListAgentLabelAssignments lists scoped assignments with optional filters.
func (h *LabelHandler) ListAgentLabelAssignments(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentLabelAssignmentsRequest],
) (*connect.Response[agentv1.ListAgentLabelAssignmentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListAssignments(
		ctx, appActor(actor), store.ListAgentLabelAssignmentsParams{
			AgentID: msg.AgentId,
			LabelID: msg.LabelId,
			Limit:   int(msg.GetLimit()),
			Offset:  int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentLabelAssignment, 0, len(items))
	for _, rec := range items {
		assignment, err := toProtoAgentLabelAssignment(rec)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, assignment)
	}
	return connect.NewResponse(&agentv1.ListAgentLabelAssignmentsResponse{
		Items: out,
		Total: int32(total),
	}), nil
}
