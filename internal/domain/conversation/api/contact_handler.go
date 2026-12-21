package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func resolveContactActor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func contactServiceFor(db *sql.DB, actor *kernel.ActorContext) *app.ContactService {
	repo := store.NewContactStore(db, store.ContactStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewContactService(repo)
}

// ContactHandler adapts the generated ContactService ConnectRPC interface to
// the PostgreSQL ContactStore through the app ContactService.
type ContactHandler struct {
	db *sql.DB
}

var _ conversationv1connect.ContactServiceHandler = (*ContactHandler)(nil)

// NewContactHandler builds a contact handler over the PostgreSQL pool.
func NewContactHandler(db *sql.DB) *ContactHandler {
	return &ContactHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for ContactService.
func (h *ContactHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewContactServiceHandler(h, opts...)
}

// Mount registers ContactService on mux at the generated ConnectRPC path.
func (h *ContactHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ContactHandler) CreateContact(ctx context.Context, req *connect.Request[conversationv1.CreateContactRequest]) (*connect.Response[conversationv1.CreateContactResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	contactType, err := contactTypeFromProto(req.Msg.GetType())
	if err != nil {
		return nil, err
	}
	rec, err := contactServiceFor(h.db, actor).CreateContact(ctx, store.CreateContactInput{
		Type:          contactType,
		ContactUserID: copyString(req.Msg.ContactUserId),
		AgentID:       copyString(req.Msg.AgentId),
		Remark:        copyString(req.Msg.Remark),
		Description:   copyString(req.Msg.Description),
		Phones:        copyStrings(req.Msg.GetPhones()),
		Metadata:      contactStructMap(req.Msg.GetMetadata()),
	})
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	contact, err := contactRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateContactResponse{Contact: contact}), nil
}

func (h *ContactHandler) GetContact(ctx context.Context, req *connect.Request[conversationv1.GetContactRequest]) (*connect.Response[conversationv1.GetContactResponse], error) {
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
	rec, err := contactServiceFor(h.db, actor).FindContact(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("contact not found")
	}
	contact, err := contactRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetContactResponse{Contact: contact}), nil
}

func (h *ContactHandler) ListContacts(ctx context.Context, req *connect.Request[conversationv1.ListContactsRequest]) (*connect.Response[conversationv1.ListContactsResponse], error) {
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
	params := store.QueryContactsParams{
		TagID:    copyString(req.Msg.TagId),
		Query:    copyString(req.Msg.Query),
		Current:  current,
		PageSize: pageSize,
	}
	if req.Msg.Type != nil {
		contactType, mapErr := contactTypeFromProto(*req.Msg.Type)
		if mapErr != nil {
			return nil, mapErr
		}
		params.Type = &contactType
	}
	result, err := contactServiceFor(h.db, actor).QueryContacts(ctx, params)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := contactRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListContactsResponse{Items: items, Total: result.Total}), nil
}

func (h *ContactHandler) UpdateContact(ctx context.Context, req *connect.Request[conversationv1.UpdateContactRequest]) (*connect.Response[conversationv1.UpdateContactResponse], error) {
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
	patch := store.ContactUpdate{
		Remark:      contactNullableStringPatch(req.Msg.Remark),
		Description: contactNullableStringPatch(req.Msg.Description),
		Phones:      contactPhonesPatch(req.Msg.Phones),
		Metadata:    contactNullableStructPatch(req.Msg.Metadata),
	}
	rec, err := contactServiceFor(h.db, actor).UpdateContact(ctx, id, patch)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("contact not found")
	}
	contact, err := contactRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateContactResponse{Contact: contact}), nil
}

func (h *ContactHandler) DeleteContact(ctx context.Context, req *connect.Request[conversationv1.DeleteContactRequest]) (*connect.Response[conversationv1.DeleteContactResponse], error) {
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
	deleted, err := contactServiceFor(h.db, actor).DeleteContact(ctx, id)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError("contact not found")
	}
	return connect.NewResponse(&conversationv1.DeleteContactResponse{Deleted: deleted}), nil
}
