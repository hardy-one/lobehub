package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"unicode/utf8"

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
		AgentShare:    copyString(req.Msg.AgentShare),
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
	return connect.NewResponse(&conversationv1.DeleteContactResponse{Deleted: deleted}), nil
}

func (h *ContactHandler) GetContactScopeRole(ctx context.Context, req *connect.Request[conversationv1.GetContactScopeRoleRequest]) (*connect.Response[conversationv1.GetContactScopeRoleResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	role, memberRole, err := contactServiceFor(h.db, actor).ScopeRole(ctx)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	protoRole, err := contactScopeRoleRecordToProto(role)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetContactScopeRoleResponse{
		Role:       protoRole,
		MemberRole: memberRole,
	}), nil
}

func (h *ContactHandler) ListAddressBook(ctx context.Context, req *connect.Request[conversationv1.ListAddressBookRequest]) (*connect.Response[conversationv1.ListAddressBookResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := contactServiceFor(h.db, actor).ListAddressBook(ctx)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items := make([]*conversationv1.AddressBookItem, len(records))
	for i, rec := range records {
		item, mapErr := addressBookItemToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items[i] = item
	}
	return connect.NewResponse(&conversationv1.ListAddressBookResponse{Items: items}), nil
}

func (h *ContactHandler) SearchContacts(ctx context.Context, req *connect.Request[conversationv1.SearchContactsRequest]) (*connect.Response[conversationv1.SearchContactsResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	query := strings.TrimSpace(req.Msg.GetQuery())
	if query == "" {
		return nil, invalidArgument("query is required")
	}
	if utf8.RuneCountInString(query) > 512 {
		return nil, invalidArgument("query must be at most 512 characters")
	}
	records, err := contactServiceFor(h.db, actor).SearchContacts(ctx, query)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	results := make([]*conversationv1.ContactSearchResult, len(records))
	for i, rec := range records {
		result, mapErr := contactSearchResultToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		results[i] = result
	}
	return connect.NewResponse(&conversationv1.SearchContactsResponse{Results: results}), nil
}

func (h *ContactHandler) GetContactRelation(ctx context.Context, req *connect.Request[conversationv1.GetContactRelationRequest]) (*connect.Response[conversationv1.GetContactRelationResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	userID, err := requireID(req.Msg.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}
	relation, err := contactServiceFor(h.db, actor).ContactRelation(ctx, userID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	protoRelation, err := contactRelationRecordToProto(relation)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetContactRelationResponse{Relation: protoRelation}), nil
}

func (h *ContactHandler) ListPeople(ctx context.Context, req *connect.Request[conversationv1.ListPeopleRequest]) (*connect.Response[conversationv1.ListPeopleResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	limit := 50
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 1 || *req.Msg.Limit > 100 {
			return nil, invalidArgument("limit must be between 1 and 100")
		}
		limit = int(*req.Msg.Limit)
	}
	result, err := contactServiceFor(h.db, actor).ListPeople(ctx, limit, copyString(req.Msg.Query))
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	people := make([]*conversationv1.ContactUserProfile, len(result.People))
	for i, rec := range result.People {
		profile, mapErr := contactUserProfileToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		people[i] = profile
	}
	return connect.NewResponse(&conversationv1.ListPeopleResponse{
		People:  people,
		HasMore: result.HasMore,
	}), nil
}

func (h *ContactHandler) GetContactProfile(ctx context.Context, req *connect.Request[conversationv1.GetContactProfileRequest]) (*connect.Response[conversationv1.GetContactProfileResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	userID, err := requireID(req.Msg.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}
	profile, err := contactServiceFor(h.db, actor).ContactProfile(ctx, userID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	user, mapErr := contactUserProfileToProto(profile.User)
	if mapErr != nil {
		return nil, internalError()
	}
	relation, mapErr := contactRelationRecordToProto(profile.Relation)
	if mapErr != nil {
		return nil, internalError()
	}
	sharedAgents := make([]*conversationv1.ContactAgentProfile, len(profile.SharedAgents))
	for i, rec := range profile.SharedAgents {
		agent, agentErr := contactAgentProfileToProto(rec)
		if agentErr != nil {
			return nil, internalError()
		}
		sharedAgents[i] = agent
	}
	return connect.NewResponse(&conversationv1.GetContactProfileResponse{
		User:         user,
		Relation:     relation,
		SharedAgents: sharedAgents,
	}), nil
}

func (h *ContactHandler) ResolveAgentShare(ctx context.Context, req *connect.Request[conversationv1.ResolveAgentShareRequest]) (*connect.Response[conversationv1.ResolveAgentShareResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	share := strings.TrimSpace(req.Msg.GetShare())
	if share == "" {
		return nil, invalidArgument("share is required")
	}
	if utf8.RuneCountInString(share) > 512 {
		return nil, invalidArgument("share must be at most 512 characters")
	}
	agent, relation, err := contactServiceFor(h.db, actor).ResolveAgentShare(ctx, share)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	agentProfile, mapErr := contactAgentProfileToProto(agent)
	if mapErr != nil {
		return nil, internalError()
	}
	protoRelation, mapErr := contactRelationRecordToProto(relation)
	if mapErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ResolveAgentShareResponse{
		Agent:    agentProfile,
		Relation: protoRelation,
	}), nil
}

func (h *ContactHandler) ListExternalWorkspaces(ctx context.Context, req *connect.Request[conversationv1.ListExternalWorkspacesRequest]) (*connect.Response[conversationv1.ListExternalWorkspacesResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := contactServiceFor(h.db, actor).ListExternalWorkspaces(ctx)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	workspaces := make([]*conversationv1.ContactWorkspace, len(records))
	for i, rec := range records {
		workspaces[i] = contactWorkspaceToProto(rec)
	}
	return connect.NewResponse(&conversationv1.ListExternalWorkspacesResponse{Workspaces: workspaces}), nil
}

func (h *ContactHandler) OpenToExternal(ctx context.Context, req *connect.Request[conversationv1.OpenToExternalRequest]) (*connect.Response[conversationv1.OpenToExternalResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	userID, err := requireID(req.Msg.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}
	if err := contactServiceFor(h.db, actor).OpenToExternal(ctx, userID); err != nil {
		return nil, mapContactStoreError(err)
	}
	return connect.NewResponse(&conversationv1.OpenToExternalResponse{Success: true}), nil
}

func (h *ContactHandler) RemoveExternal(ctx context.Context, req *connect.Request[conversationv1.RemoveExternalRequest]) (*connect.Response[conversationv1.RemoveExternalResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	userID, err := requireID(req.Msg.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}
	if err := contactServiceFor(h.db, actor).RemoveExternal(ctx, userID); err != nil {
		return nil, mapContactStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RemoveExternalResponse{Success: true}), nil
}
