package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// SkillHandler adapts the integration SkillService RPCs to the app-layer
// SkillService.
type SkillHandler struct {
	service *app.SkillService
}

var _ integrationv1connect.SkillServiceHandler = (*SkillHandler)(nil)

// NewSkillHandler builds a handler over the PostgreSQL pool.
func NewSkillHandler(db *sql.DB, opts ...HandlerOption) *SkillHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.SkillServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithSkillClock(cfg.clock))
	}
	return &SkillHandler{service: app.NewSkillService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *SkillHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewSkillServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *SkillHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateSkill creates a library or agent-owned skill.
func (h *SkillHandler) CreateSkill(
	ctx context.Context,
	req *connect.Request[integrationv1.CreateSkillRequest],
) (*connect.Response[integrationv1.CreateSkillResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	source, err := skillSourceFromProto(msg.GetSource(), false)
	if err != nil {
		return nil, err
	}
	visibility, err := skillVisibilityFromProto(msg.GetVisibility(), false)
	if err != nil {
		return nil, err
	}
	rec, version, err := h.service.CreateSkill(ctx, appActor(actor), app.CreateSkillInput{
		ID:          msg.GetId(),
		AgentID:     msg.GetAgentId(),
		Name:        msg.GetName(),
		Description: msg.GetDescription(),
		Identifier:  msg.GetIdentifier(),
		Source:      source,
		Manifest:    structFromProto(msg.GetManifest()),
		Content:     msg.Content,
		EditorData:  structFromProto(msg.GetEditorData()),
		Resources:   structFromProto(msg.GetResources()),
		ZipFileHash: msg.ZipFileHash,
		Visibility:  visibility,
		Note:        msg.Note,
		Origin:      structFromProto(msg.GetOrigin()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	skill, err := toProtoSkill(rec)
	if err != nil {
		return nil, internalError()
	}
	response := &integrationv1.CreateSkillResponse{Skill: skill}
	if version != nil {
		protoVersion, err := toProtoSkillVersion(version)
		if err != nil {
			return nil, internalError()
		}
		response.Version = protoVersion
	}
	return connect.NewResponse(response), nil
}

// GetSkill returns one visible skill by id, identifier or name.
func (h *SkillHandler) GetSkill(
	ctx context.Context,
	req *connect.Request[integrationv1.GetSkillRequest],
) (*connect.Response[integrationv1.GetSkillResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.GetSkill(ctx, appActor(actor), app.GetSkillInput{
		ID:         msg.GetId(),
		Identifier: msg.GetIdentifier(),
		Name:       msg.GetName(),
		AgentID:    msg.GetAgentId(),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	skill, err := toProtoSkill(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetSkillResponse{Skill: skill}), nil
}

// ListSkills lists visible skills with filters and pagination.
func (h *SkillHandler) ListSkills(
	ctx context.Context,
	req *connect.Request[integrationv1.ListSkillsRequest],
) (*connect.Response[integrationv1.ListSkillsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	source, err := skillSourceFromProto(msg.GetSource(), false)
	if err != nil {
		return nil, err
	}
	items, total, limit, offset, err := h.service.ListSkills(ctx, appActor(actor), app.ListSkillsInput{
		Source:    source,
		AgentID:   msg.GetAgentId(),
		OwnedOnly: msg.GetOwnedOnly(),
		Query:     msg.GetQuery(),
		Limit:     int(msg.GetLimit()),
		Offset:    int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*integrationv1.Skill, 0, len(items))
	for _, item := range items {
		skill, err := toProtoSkill(item)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, skill)
	}
	return connect.NewResponse(&integrationv1.ListSkillsResponse{
		Items:  out,
		Total:  total,
		Limit:  int32(limit),
		Offset: int32(offset),
	}), nil
}

// UpdateSkill patches one visible skill row.
func (h *SkillHandler) UpdateSkill(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateSkillRequest],
) (*connect.Response[integrationv1.UpdateSkillResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	update := store.SkillUpdate{
		Manifest:    optionalStructFromProto(msg.Manifest),
		Content:     optionalStringFromProto(msg.Content),
		EditorData:  optionalStructFromProto(msg.EditorData),
		Resources:   optionalStructFromProto(msg.Resources),
		ZipFileHash: optionalStringFromProto(msg.ZipFileHash),
		Upstream:    optionalStructFromProto(msg.Upstream),
	}
	if msg.Name != nil {
		update.Name = store.SetOptional(*msg.Name)
	}
	if msg.Description != nil {
		update.Description = store.SetOptional(*msg.Description)
	}
	if msg.Identifier != nil {
		update.Identifier = store.SetOptional(*msg.Identifier)
	}
	if msg.GetSource() != integrationv1.SkillSource_SKILL_SOURCE_UNSPECIFIED {
		source, err := skillSourceFromProto(msg.GetSource(), true)
		if err != nil {
			return nil, err
		}
		update.Source = store.SetOptional(source)
	}
	if msg.GetVisibility() != integrationv1.SkillVisibility_SKILL_VISIBILITY_UNSPECIFIED {
		visibility, err := skillVisibilityFromProto(msg.GetVisibility(), true)
		if err != nil {
			return nil, err
		}
		update.Visibility = store.SetOptional(visibility)
	}
	rec, err := h.service.UpdateSkill(ctx, appActor(actor), msg.GetId(), update)
	if err != nil {
		return nil, mapAppError(err)
	}
	skill, err := toProtoSkill(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateSkillResponse{Skill: skill}), nil
}

// DeleteSkill hard-deletes one visible skill.
func (h *SkillHandler) DeleteSkill(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteSkillRequest],
) (*connect.Response[integrationv1.DeleteSkillResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteSkill(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteSkillResponse{Success: deleted}), nil
}

// PublishSkillVersion publishes the next immutable version of a skill.
func (h *SkillHandler) PublishSkillVersion(
	ctx context.Context,
	req *connect.Request[integrationv1.PublishSkillVersionRequest],
) (*connect.Response[integrationv1.PublishSkillVersionResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	var baseVersion *int
	if msg.BaseVersion != nil {
		value := int(*msg.BaseVersion)
		baseVersion = &value
	}
	rec, version, err := h.service.PublishSkillVersion(
		ctx, appActor(actor), msg.GetSkillId(),
		store.PublishSkillVersionInput{
			BaseVersion: baseVersion,
			Content:     msg.GetContent(),
			Description: msg.Description,
			Manifest:    structFromProto(msg.GetManifest()),
			Resources:   structFromProto(msg.GetResources()),
			ZipFileHash: msg.ZipFileHash,
			Note:        msg.Note,
			Origin:      structFromProto(msg.GetOrigin()),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	skill, err := toProtoSkill(rec)
	if err != nil {
		return nil, internalError()
	}
	protoVersion, err := toProtoSkillVersion(version)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.PublishSkillVersionResponse{
		Skill:   skill,
		Version: protoVersion,
	}), nil
}

// ListSkillVersions lists every version of a visible skill, newest first.
func (h *SkillHandler) ListSkillVersions(
	ctx context.Context,
	req *connect.Request[integrationv1.ListSkillVersionsRequest],
) (*connect.Response[integrationv1.ListSkillVersionsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.service.ListSkillVersions(ctx, appActor(actor), req.Msg.GetSkillId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*integrationv1.SkillVersion, 0, len(items))
	for _, item := range items {
		version, err := toProtoSkillVersion(item)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, version)
	}
	return connect.NewResponse(&integrationv1.ListSkillVersionsResponse{Items: out}), nil
}

// GetSkillVersion returns one published version package of a visible skill.
func (h *SkillHandler) GetSkillVersion(
	ctx context.Context,
	req *connect.Request[integrationv1.GetSkillVersionRequest],
) (*connect.Response[integrationv1.GetSkillVersionResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetSkillVersion(
		ctx, appActor(actor), req.Msg.GetSkillId(), int(req.Msg.GetVersion()),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	version, err := toProtoSkillVersion(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetSkillVersionResponse{Version: version}), nil
}

// BindAgentSkill binds a library skill to an agent or updates its policy.
func (h *SkillHandler) BindAgentSkill(
	ctx context.Context,
	req *connect.Request[integrationv1.BindAgentSkillRequest],
) (*connect.Response[integrationv1.BindAgentSkillResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	policy, err := skillBindingVersionPolicyFromProto(msg.GetVersionPolicy())
	if err != nil {
		return nil, err
	}
	var pinned *int
	if msg.PinnedVersion != nil {
		value := int(*msg.PinnedVersion)
		pinned = &value
	}
	rec, err := h.service.BindAgentSkill(ctx, appActor(actor), app.BindAgentSkillInput{
		AgentID:       msg.GetAgentId(),
		SkillID:       msg.GetSkillId(),
		VersionPolicy: policy,
		PinnedVersion: pinned,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	binding, err := toProtoSkillBinding(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.BindAgentSkillResponse{Binding: binding}), nil
}

// UnbindAgentSkill removes one agent binding to a library skill.
func (h *SkillHandler) UnbindAgentSkill(
	ctx context.Context,
	req *connect.Request[integrationv1.UnbindAgentSkillRequest],
) (*connect.Response[integrationv1.UnbindAgentSkillResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.service.UnbindAgentSkill(
		ctx, appActor(actor), req.Msg.GetAgentId(), req.Msg.GetSkillId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.UnbindAgentSkillResponse{Removed: removed}), nil
}

// ListAgentSkillBindings lists the bindings of one usable agent.
func (h *SkillHandler) ListAgentSkillBindings(
	ctx context.Context,
	req *connect.Request[integrationv1.ListAgentSkillBindingsRequest],
) (*connect.Response[integrationv1.ListAgentSkillBindingsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.service.ListAgentSkillBindings(ctx, appActor(actor), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*integrationv1.SkillBinding, 0, len(items))
	for _, item := range items {
		binding, err := toProtoSkillBinding(item)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, binding)
	}
	return connect.NewResponse(&integrationv1.ListAgentSkillBindingsResponse{Items: out}), nil
}
