package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// SessionHandler adapts the identity IdentityService Session / SessionGroup
// RPCs to the PostgreSQL SessionStore / SessionGroupStore. Actor and workspace
// come exclusively from the kernel.ActorContext injected into the request
// context by the edge authn layer; request messages never carry identity. A
// new scoped store pair is constructed for every request.
type SessionHandler struct {
	db *sql.DB
}

var _ identityv1connect.IdentityServiceHandler = (*SessionHandler)(nil)

// NewSessionHandler builds a handler over the PostgreSQL pool.
func NewSessionHandler(db *sql.DB) *SessionHandler {
	return &SessionHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *SessionHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewIdentityServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *SessionHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// resolveActor obtains the verified actor from the authn-injected context.
func (h *SessionHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func workspaceIDOption(actor *kernel.ActorContext) *string {
	if actor == nil {
		return nil
	}
	if workspaceID := actor.WorkspaceID(); workspaceID != "" {
		return &workspaceID
	}
	return nil
}

func (h *SessionHandler) sessionStore(actor *kernel.ActorContext) *store.SessionStore {
	return store.NewSessionStore(h.db, store.SessionStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func (h *SessionHandler) sessionGroupStore(actor *kernel.ActorContext) *store.SessionGroupStore {
	return store.NewSessionGroupStore(h.db, store.SessionGroupStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

// ListSessions lists visible sessions in caller scope.
func (h *SessionHandler) ListSessions(ctx context.Context, req *connect.Request[identityv1.ListSessionsRequest]) (*connect.Response[identityv1.ListSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	var options store.SessionQueryOptions
	if req.Msg.Current != nil {
		if req.Msg.GetCurrent() < 0 {
			return nil, invalidArgument("current must be non-negative")
		}
		options.Current = int(req.Msg.GetCurrent())
	}
	if req.Msg.PageSize != nil {
		if req.Msg.GetPageSize() < 0 {
			return nil, invalidArgument("pageSize must be non-negative")
		}
		options.PageSize = int(req.Msg.GetPageSize())
	}

	items, err := h.sessionStore(actor).Query(ctx, options)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	response := &identityv1.ListSessionsResponse{
		Items: make([]*identityv1.SessionWithRelations, 0, len(items)),
	}
	for _, item := range items {
		mapped, mapErr := toProtoSessionWithRelations(item)
		if mapErr != nil {
			return nil, internalError()
		}
		response.Items = append(response.Items, mapped)
	}
	return connect.NewResponse(response), nil
}

// GetSession resolves one visible session by id or slug.
func (h *SessionHandler) GetSession(ctx context.Context, req *connect.Request[identityv1.GetSessionRequest]) (*connect.Response[identityv1.GetSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	idOrSlug := req.Msg.GetIdOrSlug()
	if idOrSlug == "" {
		return nil, invalidArgument("idOrSlug is required")
	}

	detail, err := h.sessionStore(actor).FindByIdOrSlug(ctx, idOrSlug)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if detail == nil {
		return nil, sessionNotFoundError()
	}
	mapped, err := toProtoSessionDetail(*detail)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetSessionResponse{Detail: mapped}), nil
}

// HasMoreThanNSessions reports whether more than n visible sessions exist.
func (h *SessionHandler) HasMoreThanNSessions(ctx context.Context, req *connect.Request[identityv1.HasMoreThanNSessionsRequest]) (*connect.Response[identityv1.HasMoreThanNSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	n := req.Msg.GetN()
	if n < 0 {
		return nil, invalidArgument("n must be non-negative")
	}
	hasMore, err := h.sessionStore(actor).HasMoreThanN(ctx, int(n))
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	return connect.NewResponse(&identityv1.HasMoreThanNSessionsResponse{HasMore: hasMore}), nil
}

// CreateSession creates a session (and linked agent for agent sessions) in
// caller scope.
func (h *SessionHandler) CreateSession(ctx context.Context, req *connect.Request[identityv1.CreateSessionRequest]) (*connect.Response[identityv1.CreateSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := createSessionParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}

	rec, err := h.sessionStore(actor).Create(ctx, params)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	session, err := toProtoSession(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateSessionResponse{Session: session}), nil
}

// CreateInboxSession ensures the caller's visible inbox session exists.
func (h *SessionHandler) CreateInboxSession(ctx context.Context, req *connect.Request[identityv1.CreateInboxSessionRequest]) (*connect.Response[identityv1.CreateInboxSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	config, err := agentConfigFromProto(req.Msg.Config)
	if err != nil {
		return nil, err
	}

	rec, err := h.sessionStore(actor).CreateInbox(ctx, config)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	session, err := toProtoSession(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateInboxSessionResponse{Session: session}), nil
}

// UpdateSession applies a partial update to a visible session.
func (h *SessionHandler) UpdateSession(ctx context.Context, req *connect.Request[identityv1.UpdateSessionRequest]) (*connect.Response[identityv1.UpdateSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	patch, err := updateSessionPatchFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}

	rec, err := h.sessionStore(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if rec == nil {
		return nil, sessionNotFoundError()
	}
	session, err := toProtoSession(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateSessionResponse{Session: session}), nil
}

// DeleteSession hard-deletes one visible session.
func (h *SessionHandler) DeleteSession(ctx context.Context, req *connect.Request[identityv1.DeleteSessionRequest]) (*connect.Response[identityv1.DeleteSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	result, err := h.sessionStore(actor).Delete(ctx, id)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if result.Count == 0 {
		return nil, sessionNotFoundError()
	}
	return connect.NewResponse(&identityv1.DeleteSessionResponse{
		OrphanedAgentIds: copyStringSlice(result.OrphanedAgentIDs),
		Deleted:          result.Count,
	}), nil
}

// BatchDeleteSessions hard-deletes several sessions inside caller scope.
func (h *SessionHandler) BatchDeleteSessions(ctx context.Context, req *connect.Request[identityv1.BatchDeleteSessionsRequest]) (*connect.Response[identityv1.BatchDeleteSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	ids := req.Msg.GetIds()
	for _, id := range ids {
		if id == "" {
			return nil, invalidArgument("session id is required")
		}
	}

	result, err := h.sessionStore(actor).BatchDelete(ctx, ids)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if len(ids) > 0 && result.Count == 0 {
		return nil, sessionNotFoundError()
	}
	return connect.NewResponse(&identityv1.BatchDeleteSessionsResponse{
		OrphanedAgentIds: copyStringSlice(result.OrphanedAgentIDs),
		Deleted:          result.Count,
	}), nil
}

// DeleteAllSessions hard-deletes every visible session and caller-scope agent.
func (h *SessionHandler) DeleteAllSessions(ctx context.Context, req *connect.Request[identityv1.DeleteAllSessionsRequest]) (*connect.Response[identityv1.DeleteAllSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	deleted, err := h.sessionStore(actor).DeleteAll(ctx)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	return connect.NewResponse(&identityv1.DeleteAllSessionsResponse{Deleted: deleted}), nil
}

// DeleteEmptySessionShells deletes visible sessions with no topics/messages.
func (h *SessionHandler) DeleteEmptySessionShells(ctx context.Context, req *connect.Request[identityv1.DeleteEmptySessionShellsRequest]) (*connect.Response[identityv1.DeleteEmptySessionShellsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	ids := req.Msg.GetIds()
	for _, id := range ids {
		if id == "" {
			return nil, invalidArgument("session id is required")
		}
	}

	deleted, err := h.sessionStore(actor).DeleteEmptyShellsByIDs(ctx, ids)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	return connect.NewResponse(&identityv1.DeleteEmptySessionShellsResponse{Deleted: deleted}), nil
}

// GetSessionGroup lists visible session groups in caller scope.
func (h *SessionHandler) GetSessionGroup(ctx context.Context, req *connect.Request[identityv1.GetSessionGroupRequest]) (*connect.Response[identityv1.GetSessionGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	records, err := h.sessionGroupStore(actor).Query(ctx)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	groups := make([]*identityv1.SessionGroup, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoSessionGroup(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		groups = append(groups, mapped)
	}
	return connect.NewResponse(&identityv1.GetSessionGroupResponse{Groups: groups}), nil
}

// FindSessionGroup returns one visible session group by id.
func (h *SessionHandler) FindSessionGroup(ctx context.Context, req *connect.Request[identityv1.FindSessionGroupRequest]) (*connect.Response[identityv1.FindSessionGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	rec, err := h.sessionGroupStore(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if rec == nil {
		return nil, sessionGroupNotFoundError()
	}
	group, err := toProtoSessionGroup(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.FindSessionGroupResponse{Group: group}), nil
}

// CreateSessionGroup creates a session group in caller scope.
func (h *SessionHandler) CreateSessionGroup(ctx context.Context, req *connect.Request[identityv1.CreateSessionGroupRequest]) (*connect.Response[identityv1.CreateSessionGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	name := req.Msg.GetName()
	if name == "" {
		return nil, invalidArgument("name is required")
	}
	visibility, err := sessionGroupVisibilityCreateFromProto(req.Msg.Visibility)
	if err != nil {
		return nil, err
	}
	input := store.SessionGroupCreateInput{
		Name:       name,
		Visibility: visibility,
	}
	if req.Msg.Sort != nil {
		sort := int(req.Msg.GetSort())
		input.Sort = &sort
	}

	rec, err := h.sessionGroupStore(actor).Create(ctx, input)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	group, err := toProtoSessionGroup(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateSessionGroupResponse{Group: group}), nil
}

// UpdateSessionGroup renames and/or reorders a visible session group.
func (h *SessionHandler) UpdateSessionGroup(ctx context.Context, req *connect.Request[identityv1.UpdateSessionGroupRequest]) (*connect.Response[identityv1.UpdateSessionGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	patch, err := updateSessionGroupPatchFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}

	updated, err := h.sessionGroupStore(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if updated == 0 {
		return nil, sessionGroupNotFoundError()
	}
	return connect.NewResponse(&identityv1.UpdateSessionGroupResponse{Updated: updated}), nil
}

// UpdateSessionGroupOrder writes sort values for owned session groups.
func (h *SessionHandler) UpdateSessionGroupOrder(ctx context.Context, req *connect.Request[identityv1.UpdateSessionGroupOrderRequest]) (*connect.Response[identityv1.UpdateSessionGroupOrderResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items := req.Msg.GetSortMap()
	sortMap := make([]store.SessionGroupSort, 0, len(items))
	for _, item := range items {
		if item == nil || item.GetId() == "" {
			return nil, invalidArgument("id is required")
		}
		sortMap = append(sortMap, store.SessionGroupSort{
			ID:   item.GetId(),
			Sort: int(item.GetSort()),
		})
	}

	if err := h.sessionGroupStore(actor).UpdateOrder(ctx, sortMap); err != nil {
		return nil, mapSessionStoreError(err)
	}
	return connect.NewResponse(&identityv1.UpdateSessionGroupOrderResponse{}), nil
}

// RemoveSessionGroup hard-deletes one visible session group.
func (h *SessionHandler) RemoveSessionGroup(ctx context.Context, req *connect.Request[identityv1.RemoveSessionGroupRequest]) (*connect.Response[identityv1.RemoveSessionGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	deleted, err := h.sessionGroupStore(actor).Delete(ctx, id)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if deleted == 0 {
		return nil, sessionGroupNotFoundError()
	}
	return connect.NewResponse(&identityv1.RemoveSessionGroupResponse{Deleted: deleted}), nil
}

// DeleteAllSessionGroups hard-deletes every visible session group in scope.
func (h *SessionHandler) DeleteAllSessionGroups(ctx context.Context, req *connect.Request[identityv1.DeleteAllSessionGroupsRequest]) (*connect.Response[identityv1.DeleteAllSessionGroupsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	deleted, err := h.sessionGroupStore(actor).DeleteAll(ctx)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	return connect.NewResponse(&identityv1.DeleteAllSessionGroupsResponse{Deleted: deleted}), nil
}

// PublishSessionGroupToWorkspace promotes a creator-private folder to public.
func (h *SessionHandler) PublishSessionGroupToWorkspace(ctx context.Context, req *connect.Request[identityv1.PublishSessionGroupToWorkspaceRequest]) (*connect.Response[identityv1.PublishSessionGroupToWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	storeForRequest := h.sessionGroupStore(actor)
	updated, err := storeForRequest.PublishToWorkspace(ctx, id)
	if err != nil {
		return nil, mapSessionStoreError(err)
	}
	if updated == 0 {
		existing, findErr := storeForRequest.FindByID(ctx, id)
		if findErr != nil {
			return nil, mapSessionStoreError(findErr)
		}
		if existing == nil {
			return nil, sessionGroupNotFoundError()
		}
	}
	return connect.NewResponse(&identityv1.PublishSessionGroupToWorkspaceResponse{Updated: updated}), nil
}
