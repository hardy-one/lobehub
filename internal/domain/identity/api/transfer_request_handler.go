package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

// TransferRequestHandler adapts the ResourceTransferRequestService ConnectRPCs
// to the app layer. Actor and workspace scope come solely from
// kernel.ActorContext.
type TransferRequestHandler struct {
	service *app.TransferRequestService
}

var _ identityv1connect.ResourceTransferRequestServiceHandler = (*TransferRequestHandler)(nil)

// NewTransferRequestHandler builds a handler over the PostgreSQL pool.
func NewTransferRequestHandler(
	db *sql.DB,
	opts ...app.TransferRequestServiceOption,
) *TransferRequestHandler {
	return NewTransferRequestHandlerWithService(app.NewTransferRequestService(db, opts...))
}

// NewTransferRequestHandlerWithService builds a handler over an existing service.
func NewTransferRequestHandlerWithService(service *app.TransferRequestService) *TransferRequestHandler {
	return &TransferRequestHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *TransferRequestHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewResourceTransferRequestServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *TransferRequestHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateTransferRequest creates one pending transfer request.
func (h *TransferRequestHandler) CreateTransferRequest(
	ctx context.Context,
	req *connect.Request[identityv1.CreateTransferRequestRequest],
) (*connect.Response[identityv1.CreateTransferRequestResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	resourceType, err := transferResourceTypeFromProto(msg.GetResourceType())
	if err != nil {
		return nil, err
	}
	record, err := h.service.CreateTransferRequest(ctx, transferActorFromKernel(actor),
		app.CreateTransferRequestInput{
			ResourceType: resourceType,
			ResourceID:   msg.GetResourceId(),
			RecipientID:  msg.GetRecipientId(),
			Options:      fromProtoStruct(msg.Options),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoTransferRequest(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateTransferRequestResponse{Request: mapped}), nil
}

// GetTransferRequest returns one request visible to the caller.
func (h *TransferRequestHandler) GetTransferRequest(
	ctx context.Context,
	req *connect.Request[identityv1.GetTransferRequestRequest],
) (*connect.Response[identityv1.GetTransferRequestResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.GetTransferRequest(ctx, transferActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoTransferRequest(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetTransferRequestResponse{Request: mapped}), nil
}

// ListTransferRequests lists requests where the caller is a party.
func (h *TransferRequestHandler) ListTransferRequests(
	ctx context.Context,
	req *connect.Request[identityv1.ListTransferRequestsRequest],
) (*connect.Response[identityv1.ListTransferRequestsResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := transferStatusPtrFromProto(msg.Status)
	if err != nil {
		return nil, err
	}
	resourceType, err := transferResourceTypePtrFromProto(msg.ResourceType)
	if err != nil {
		return nil, err
	}
	var limit *int
	if msg.Limit != nil {
		value := int(*msg.Limit)
		if value < 1 || value > 100 {
			return nil, invalidArgument("limit must be between 1 and 100")
		}
		limit = &value
	}
	var offset *int
	if msg.Offset != nil {
		value := int(*msg.Offset)
		if value < 0 {
			return nil, invalidArgument("offset must not be negative")
		}
		offset = &value
	}
	records, total, err := h.service.ListTransferRequests(ctx, transferActorFromKernel(actor),
		app.ListTransferRequestsInput{
			Status:       status,
			ResourceType: resourceType,
			Limit:        limit,
			Offset:       offset,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.ResourceTransferRequest, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoTransferRequest(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListTransferRequestsResponse{
		Items:      items,
		TotalCount: total,
	}), nil
}

// ApproveTransferRequest accepts one pending request as its recipient.
func (h *TransferRequestHandler) ApproveTransferRequest(
	ctx context.Context,
	req *connect.Request[identityv1.ApproveTransferRequestRequest],
) (*connect.Response[identityv1.ApproveTransferRequestResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.ApproveTransferRequest(
		ctx, transferActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoTransferRequest(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ApproveTransferRequestResponse{Request: mapped}), nil
}

// RejectTransferRequest declines one pending request as its recipient.
func (h *TransferRequestHandler) RejectTransferRequest(
	ctx context.Context,
	req *connect.Request[identityv1.RejectTransferRequestRequest],
) (*connect.Response[identityv1.RejectTransferRequestResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.RejectTransferRequest(
		ctx, transferActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoTransferRequest(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.RejectTransferRequestResponse{Request: mapped}), nil
}

// CancelTransferRequest withdraws one pending request as its initiator.
func (h *TransferRequestHandler) CancelTransferRequest(
	ctx context.Context,
	req *connect.Request[identityv1.CancelTransferRequestRequest],
) (*connect.Response[identityv1.CancelTransferRequestResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.CancelTransferRequest(
		ctx, transferActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoTransferRequest(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CancelTransferRequestResponse{Request: mapped}), nil
}
