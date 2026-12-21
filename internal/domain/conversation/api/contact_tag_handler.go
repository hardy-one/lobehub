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

// ContactTagHandler adapts the generated ContactTagService ConnectRPC
// interface to the PostgreSQL ContactStore through the app ContactService.
type ContactTagHandler struct {
	db *sql.DB
}

var _ conversationv1connect.ContactTagServiceHandler = (*ContactTagHandler)(nil)

// NewContactTagHandler builds a contact tag handler over the pool.
func NewContactTagHandler(db *sql.DB) *ContactTagHandler {
	return &ContactTagHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *ContactTagHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewContactTagServiceHandler(h, opts...)
}

// Mount registers ContactTagService on mux.
func (h *ContactTagHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ContactTagHandler) CreateContactTag(ctx context.Context, req *connect.Request[conversationv1.CreateContactTagRequest]) (*connect.Response[conversationv1.CreateContactTagResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input := store.CreateContactTagInput{
		Name:  req.Msg.GetName(),
		Color: copyString(req.Msg.Color),
	}
	if req.Msg.SortOrder != nil {
		sortOrder := int(*req.Msg.SortOrder)
		input.SortOrder = &sortOrder
	}
	rec, err := contactServiceFor(h.db, actor).CreateContactTag(ctx, input)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	tag, err := contactTagRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateContactTagResponse{Tag: tag}), nil
}

func (h *ContactTagHandler) GetContactTag(ctx context.Context, req *connect.Request[conversationv1.GetContactTagRequest]) (*connect.Response[conversationv1.GetContactTagResponse], error) {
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
	rec, err := contactServiceFor(h.db, actor).FindContactTag(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("contact tag not found")
	}
	tag, err := contactTagRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetContactTagResponse{Tag: tag}), nil
}

func (h *ContactTagHandler) ListContactTags(ctx context.Context, req *connect.Request[conversationv1.ListContactTagsRequest]) (*connect.Response[conversationv1.ListContactTagsResponse], error) {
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
	records, total, err := contactServiceFor(h.db, actor).QueryContactTags(ctx, current, pageSize)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := contactTagRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListContactTagsResponse{Items: items, Total: total}), nil
}

func (h *ContactTagHandler) UpdateContactTag(ctx context.Context, req *connect.Request[conversationv1.UpdateContactTagRequest]) (*connect.Response[conversationv1.UpdateContactTagResponse], error) {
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
	var patch store.ContactTagUpdate
	if req.Msg.Name != nil {
		if req.Msg.Name.Value == nil {
			return nil, invalidArgument("name is required")
		}
		patch.Name = store.SetOptional(*req.Msg.Name.Value)
	}
	patch.Color = contactNullableStringPatch(req.Msg.Color)
	if req.Msg.SortOrder != nil {
		if req.Msg.SortOrder.Value == nil {
			return nil, invalidArgument("sort_order must be specified")
		}
		patch.SortOrder = store.SetOptional(int(*req.Msg.SortOrder.Value))
	}
	rec, err := contactServiceFor(h.db, actor).UpdateContactTag(ctx, id, patch)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("contact tag not found")
	}
	tag, err := contactTagRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateContactTagResponse{Tag: tag}), nil
}

func (h *ContactTagHandler) DeleteContactTag(ctx context.Context, req *connect.Request[conversationv1.DeleteContactTagRequest]) (*connect.Response[conversationv1.DeleteContactTagResponse], error) {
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
	deleted, err := contactServiceFor(h.db, actor).DeleteContactTag(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError("contact tag not found")
	}
	return connect.NewResponse(&conversationv1.DeleteContactTagResponse{Deleted: deleted}), nil
}

func (h *ContactTagHandler) AssignContactTag(ctx context.Context, req *connect.Request[conversationv1.AssignContactTagRequest]) (*connect.Response[conversationv1.AssignContactTagResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	tagID, err := requireID(req.Msg.GetTagId(), "tag_id")
	if err != nil {
		return nil, err
	}
	contactID, err := requireID(req.Msg.GetContactId(), "contact_id")
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).AssignContactTag(ctx, tagID, contactID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	assignment, err := contactTagAssignmentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AssignContactTagResponse{Assignment: assignment}), nil
}

func (h *ContactTagHandler) UnassignContactTag(ctx context.Context, req *connect.Request[conversationv1.UnassignContactTagRequest]) (*connect.Response[conversationv1.UnassignContactTagResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	tagID, err := requireID(req.Msg.GetTagId(), "tag_id")
	if err != nil {
		return nil, err
	}
	contactID, err := requireID(req.Msg.GetContactId(), "contact_id")
	if err != nil {
		return nil, err
	}
	deleted, err := contactServiceFor(h.db, actor).UnassignContactTag(ctx, tagID, contactID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	return connect.NewResponse(&conversationv1.UnassignContactTagResponse{Deleted: deleted}), nil
}

func (h *ContactTagHandler) ListContactTagsForContact(ctx context.Context, req *connect.Request[conversationv1.ListContactTagsForContactRequest]) (*connect.Response[conversationv1.ListContactTagsForContactResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	contactID, err := requireID(req.Msg.GetContactId(), "contact_id")
	if err != nil {
		return nil, err
	}
	records, err := contactServiceFor(h.db, actor).ListTagsForContact(ctx, contactID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := contactTagRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListContactTagsForContactResponse{Items: items}), nil
}

func (h *ContactTagHandler) ListTagContacts(ctx context.Context, req *connect.Request[conversationv1.ListTagContactsRequest]) (*connect.Response[conversationv1.ListTagContactsResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	tagID, err := requireID(req.Msg.GetTagId(), "tag_id")
	if err != nil {
		return nil, err
	}
	current, pageSize, err := contactPagination(req.Msg.Current, req.Msg.PageSize)
	if err != nil {
		return nil, err
	}
	result, err := contactServiceFor(h.db, actor).ListTagContacts(ctx, tagID, current, pageSize)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := contactRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListTagContactsResponse{Items: items, Total: result.Total}), nil
}
