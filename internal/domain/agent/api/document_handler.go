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

// DocumentHandler adapts AgentDocumentService RPCs to app.DocumentService.
type DocumentHandler struct {
	service *app.DocumentService
}

var _ agentv1connect.AgentDocumentServiceHandler = (*DocumentHandler)(nil)

// NewDocumentHandler builds a document handler over the PostgreSQL pool.
func NewDocumentHandler(db *sql.DB, opts ...HandlerOption) *DocumentHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &DocumentHandler{service: app.NewDocumentService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *DocumentHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentDocumentServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *DocumentHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateAgentDocument creates or associates one agent document binding.
func (h *DocumentHandler) CreateAgentDocument(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentDocumentRequest],
) (*connect.Response[agentv1.CreateAgentDocumentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := store.CreateAgentDocumentInput{
		AgentID:          msg.GetAgentId(),
		DocumentID:       msg.DocumentId,
		Filename:         msg.GetFilename(),
		Content:          msg.GetContent(),
		Title:            msg.Title,
		Description:      msg.Description,
		FileType:         msg.FileType,
		Source:           msg.Source,
		SourceType:       msg.SourceType,
		FileID:           msg.FileId,
		ParentID:         msg.ParentId,
		Metadata:         structToMap(msg.Metadata),
		EditorData:       valueToAny(msg.EditorData),
		TemplateID:       msg.TemplateId,
		AccessSelf:       optionalInt32ToInt(msg.AccessSelf),
		AccessShared:     optionalInt32ToInt(msg.AccessShared),
		AccessPublic:     optionalInt32ToInt(msg.AccessPublic),
		PolicyLoad:       msg.PolicyLoad,
		Policy:           valueToAny(msg.Policy),
		PolicyLoadPos:    msg.PolicyLoadPosition,
		PolicyLoadFormat: msg.PolicyLoadFormat,
		PolicyLoadRule:   msg.PolicyLoadRule,
	}
	rec, created, err := h.service.CreateDocument(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	document, err := toProtoAgentDocument(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentDocumentResponse{
		Document: document,
		Created:  created,
	}), nil
}

// GetAgentDocument returns one live binding by uuid.
func (h *DocumentHandler) GetAgentDocument(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentDocumentRequest],
) (*connect.Response[agentv1.GetAgentDocumentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetDocument(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	document, err := toProtoAgentDocument(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentDocumentResponse{Document: document}), nil
}

// ListAgentDocuments lists visible bindings with filters and pagination.
func (h *DocumentHandler) ListAgentDocuments(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentDocumentsRequest],
) (*connect.Response[agentv1.ListAgentDocumentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListDocuments(ctx, appActor(actor), store.ListAgentDocumentsParams{
		AgentID:        msg.AgentId,
		DocumentID:     msg.DocumentId,
		TemplateID:     msg.TemplateId,
		PolicyLoad:     msg.PolicyLoad,
		SourceType:     msg.SourceType,
		Keyword:        msg.Keyword,
		IncludeDeleted: msg.GetIncludeDeleted(),
		DeletedOnly:    msg.GetDeletedOnly(),
		Limit:          int(msg.GetLimit()),
		Offset:         int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentDocument, 0, len(items))
	for _, rec := range items {
		document, err := toProtoAgentDocument(rec)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, document)
	}
	return connect.NewResponse(&agentv1.ListAgentDocumentsResponse{
		Items: out,
		Total: int32(total),
	}), nil
}

// UpdateAgentDocument patches binding settings and backing metadata.
func (h *DocumentHandler) UpdateAgentDocument(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentDocumentRequest],
) (*connect.Response[agentv1.UpdateAgentDocumentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	metadata, err := optionalMapFromResourceNullable(msg.Metadata, "metadata")
	if err != nil {
		return nil, err
	}
	update := store.AgentDocumentUpdate{
		TemplateID:       optionalStringFromResourceNullable(msg.TemplateId),
		PolicyLoad:       optionalRequiredStringFromResourceNullable(msg.PolicyLoad),
		Policy:           optionalValueFromResourceNullable(msg.Policy),
		PolicyLoadPos:    optionalRequiredStringFromResourceNullable(msg.PolicyLoadPosition),
		PolicyLoadFormat: optionalRequiredStringFromResourceNullable(msg.PolicyLoadFormat),
		PolicyLoadRule:   optionalRequiredStringFromResourceNullable(msg.PolicyLoadRule),
		Title:            optionalStringFromResourceNullable(msg.Title),
		Filename:         optionalStringFromResourceNullable(msg.Filename),
		Content:          optionalStringFromResourceNullable(msg.Content),
		Description:      optionalStringFromResourceNullable(msg.Description),
		FileType:         optionalStringFromResourceNullable(msg.FileType),
		ParentID:         optionalStringFromResourceNullable(msg.ParentId),
		Metadata:         metadata,
		EditorData:       optionalValueFromResourceNullable(msg.EditorData),
	}
	if msg.AccessSelf != nil {
		update.AccessSelf = store.SetOptional(int(*msg.AccessSelf))
	}
	if msg.AccessShared != nil {
		update.AccessShared = store.SetOptional(int(*msg.AccessShared))
	}
	if msg.AccessPublic != nil {
		update.AccessPublic = store.SetOptional(int(*msg.AccessPublic))
	}
	rec, err := h.service.UpdateDocument(ctx, appActor(actor), msg.GetId(), update)
	if err != nil {
		return nil, mapAppError(err)
	}
	document, err := toProtoAgentDocument(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentDocumentResponse{Document: document}), nil
}

// DeleteAgentDocument soft-deletes one live binding.
func (h *DocumentHandler) DeleteAgentDocument(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentDocumentRequest],
) (*connect.Response[agentv1.DeleteAgentDocumentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.DeleteDocument(ctx, appActor(actor), req.Msg.GetId(), req.Msg.DeleteReason)
	if err != nil {
		return nil, mapAppError(err)
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.DeleteAgentDocumentResponse{
		Deleted:   true,
		Id:        rec.ID,
		DeletedAt: deletedAt,
	}), nil
}

// RestoreAgentDocument restores one soft-deleted binding.
func (h *DocumentHandler) RestoreAgentDocument(
	ctx context.Context,
	req *connect.Request[agentv1.RestoreAgentDocumentRequest],
) (*connect.Response[agentv1.RestoreAgentDocumentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.RestoreDocument(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	document, err := toProtoAgentDocument(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.RestoreAgentDocumentResponse{Document: document}), nil
}
