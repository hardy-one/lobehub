package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ContactRequestHandler adapts the generated ContactRequestService ConnectRPC
// interface to the PostgreSQL ContactStore through the app ContactService.
type ContactRequestHandler struct {
	db *sql.DB
}

var _ conversationv1connect.ContactRequestServiceHandler = (*ContactRequestHandler)(nil)

// NewContactRequestHandler builds a contact request handler over the pool.
func NewContactRequestHandler(db *sql.DB) *ContactRequestHandler {
	return &ContactRequestHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *ContactRequestHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewContactRequestServiceHandler(h, opts...)
}

// Mount registers ContactRequestService on mux.
func (h *ContactRequestHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ContactRequestHandler) SendContactRequest(ctx context.Context, req *connect.Request[conversationv1.SendContactRequestRequest]) (*connect.Response[conversationv1.SendContactRequestResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	addresseeID, err := requireID(req.Msg.GetAddresseeId(), "addressee_id")
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).SendContactRequest(ctx, store.SendContactRequestInput{
		AddresseeID: addresseeID,
		Message:     copyString(req.Msg.Message),
		Source:      contactStructMap(req.Msg.GetSource()),
	})
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	request, err := contactRequestRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SendContactRequestResponse{Request: request}), nil
}

func (h *ContactRequestHandler) GetContactRequest(ctx context.Context, req *connect.Request[conversationv1.GetContactRequestRequest]) (*connect.Response[conversationv1.GetContactRequestResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).FindContactRequest(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("contact request not found")
	}
	request, err := contactRequestRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetContactRequestResponse{Request: request}), nil
}

func (h *ContactRequestHandler) ListContactRequests(ctx context.Context, req *connect.Request[conversationv1.ListContactRequestsRequest]) (*connect.Response[conversationv1.ListContactRequestsResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	current, pageSize, err := contactPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	params := store.QueryContactRequestsParams{Current: current, PageSize: pageSize}
	if req.Msg.Direction != nil {
		direction, mapErr := contactRequestDirectionFromProto(*req.Msg.Direction)
		if mapErr != nil {
			return nil, mapErr
		}
		params.Direction = direction
	}
	if req.Msg.Status != nil {
		status, mapErr := contactRequestStatusFromProto(*req.Msg.Status)
		if mapErr != nil {
			return nil, mapErr
		}
		params.Status = &status
	}
	result, err := contactServiceFor(h.db, actor).QueryContactRequests(ctx, params)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := contactRequestRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListContactRequestsResponse{Items: items, Total: result.Total}), nil
}

func (h *ContactRequestHandler) AcceptContactRequest(ctx context.Context, req *connect.Request[conversationv1.AcceptContactRequestRequest]) (*connect.Response[conversationv1.AcceptContactRequestResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).AcceptContactRequest(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	request, err := contactRequestRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AcceptContactRequestResponse{Request: request}), nil
}

func (h *ContactRequestHandler) DeclineContactRequest(ctx context.Context, req *connect.Request[conversationv1.DeclineContactRequestRequest]) (*connect.Response[conversationv1.DeclineContactRequestResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).DeclineContactRequest(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	request, err := contactRequestRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.DeclineContactRequestResponse{Request: request}), nil
}

func (h *ContactRequestHandler) CancelContactRequest(ctx context.Context, req *connect.Request[conversationv1.CancelContactRequestRequest]) (*connect.Response[conversationv1.CancelContactRequestResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requireID(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).CancelContactRequest(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	request, err := contactRequestRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CancelContactRequestResponse{Request: request}), nil
}
