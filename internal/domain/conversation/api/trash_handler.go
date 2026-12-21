package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TrashHandlerOption customizes the unified TrashService handler.
type TrashHandlerOption func(*TrashHandler)

// WithTrashPortFactory wires a cross-domain trash adapter (agent, knowledge,
// …). Without factories the handler serves the conversation resource kinds
// only, preserving the original TrashService behavior.
func WithTrashPortFactory(factory conversation.TrashPortFactory) TrashHandlerOption {
	return func(h *TrashHandler) {
		if factory != nil {
			h.portFactories = append(h.portFactories, factory)
		}
	}
}

// TrashHandler adapts the unified TrashService RPCs to the PostgreSQL trash
// stores. Actor and workspace scope come exclusively from the verified
// kernel.ActorContext; request messages never carry a caller identity.
type TrashHandler struct {
	db            *sql.DB
	portFactories []conversation.TrashPortFactory
}

var _ conversationv1connect.TrashServiceHandler = (*TrashHandler)(nil)

// NewTrashHandler builds a recycle-bin handler over the PostgreSQL pool.
func NewTrashHandler(db *sql.DB, opts ...TrashHandlerOption) *TrashHandler {
	handler := &TrashHandler{db: db}
	for _, opt := range opts {
		if opt != nil {
			opt(handler)
		}
	}
	return handler
}

func (h *TrashHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *TrashHandler) portsFor(userID, workspaceID string) []conversation.TrashDomainPort {
	if h == nil || len(h.portFactories) == 0 {
		return nil
	}
	ports := make([]conversation.TrashDomainPort, 0, len(h.portFactories))
	for _, factory := range h.portFactories {
		if factory == nil {
			continue
		}
		if port := factory.NewPort(userID, workspaceID); port != nil {
			ports = append(ports, port)
		}
	}
	return ports
}

func (h *TrashHandler) supportedTypes() []string {
	all := core.UnifiedTrashResourceTypes()
	ports := h.portsFor("", "")
	result := make([]string, 0, len(all))
	for _, resourceType := range all {
		if core.IsConversationTrashResourceType(resourceType) {
			result = append(result, resourceType)
			continue
		}
		for _, port := range ports {
			if port.Supports(resourceType) {
				result = append(result, resourceType)
				break
			}
		}
	}
	return result
}

func (h *TrashHandler) trashService(
	ctx context.Context,
	actor *kernel.ActorContext,
) (*app.TrashService, error) {
	workspaceID := workspaceIDOption(actor)
	workspace := ""
	if workspaceID != nil {
		workspace = *workspaceID
	}
	role := ""
	if workspace != "" {
		resolved, err := store.ResolveWorkspaceRole(ctx, h.db, workspace, actor.UserID())
		if err != nil {
			return nil, err
		}
		role = resolved
	}
	repo := store.NewTrashStore(h.db, store.TrashStoreOptions{
		UserID:         actor.UserID(),
		WorkspaceID:    workspaceID,
		WorkspaceRole:  role,
		SupportedTypes: core.UnifiedTrashResourceTypes(),
	})
	ports := h.portsFor(actor.UserID(), workspace)
	opts := make([]app.TrashServiceOption, 0, len(ports))
	for _, port := range ports {
		opts = append(opts, app.WithTrashPort(port))
	}
	return app.NewTrashService(repo, opts...), nil
}

// Handler returns the ConnectRPC mount path and HTTP handler for TrashService.
func (h *TrashHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewTrashServiceHandler(h, opts...)
}

// Mount registers TrashService on mux at the generated ConnectRPC path.
func (h *TrashHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// ListTrashItems lists recycle-bin roots in caller scope.
func (h *TrashHandler) ListTrashItems(ctx context.Context, req *connect.Request[conversationv1.ListTrashItemsRequest]) (*connect.Response[conversationv1.ListTrashItemsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	resourceTypes, err := trashResourceTypesFromProto(msg.GetResourceTypes())
	if err != nil {
		return nil, err
	}
	cursor, err := trashCursorFromProto(msg.GetBefore())
	if err != nil {
		return nil, err
	}
	visibility, err := trashVisibilityFromProto(msg.Visibility)
	if err != nil {
		return nil, err
	}
	limit := 0
	if msg.Limit != nil {
		if *msg.Limit < 0 || *msg.Limit > store.MaxTrashListLimit {
			return nil, invalidArgument("limit must be between 1 and 200")
		}
		limit = int(*msg.Limit)
	}
	service, err := h.trashService(ctx, actor)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	result, err := service.List(ctx, store.TrashListParams{
		ResourceTypes: resourceTypes,
		Cursor:        cursor,
		Limit:         limit,
		Visibility:    visibility,
	})
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	items, err := trashItemsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	nextCursor, err := trashCursorToProto(result.NextCursor)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListTrashItemsResponse{
		Items:      items,
		NextCursor: nextCursor,
		Total:      result.Total,
	}), nil
}

// CountTrashByType counts recycle-bin roots per resource type.
func (h *TrashHandler) CountTrashByType(ctx context.Context, req *connect.Request[conversationv1.CountTrashByTypeRequest]) (*connect.Response[conversationv1.CountTrashByTypeResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	resourceTypes, err := trashResourceTypesFromProto(req.Msg.GetResourceTypes())
	if err != nil {
		return nil, err
	}
	visibility, err := trashVisibilityFromProto(req.Msg.Visibility)
	if err != nil {
		return nil, err
	}
	service, err := h.trashService(ctx, actor)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	counts, err := service.CountByType(ctx, resourceTypes, visibility)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	var total int64
	for _, count := range counts {
		total += count
	}
	return connect.NewResponse(&conversationv1.CountTrashByTypeResponse{
		Counts: counts,
		Total:  total,
	}), nil
}

// RestoreTrashItems restores recycle-bin roots by trash item id.
func (h *TrashHandler) RestoreTrashItems(ctx context.Context, req *connect.Request[conversationv1.RestoreTrashItemsRequest]) (*connect.Response[conversationv1.RestoreTrashItemsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	service, err := h.trashService(ctx, actor)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	outcome, err := service.Restore(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	if len(outcome.Items) == 0 && len(outcome.Failures) > 0 {
		return nil, trashFailureConnectError(outcome.Failures[0])
	}
	items, err := trashItemsToProto(outcome.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RestoreTrashItemsResponse{
		Items:    items,
		Failures: trashFailuresToProto(outcome.Failures),
	}), nil
}

// PurgeTrashItems permanently deletes recycle-bin roots by trash item id.
func (h *TrashHandler) PurgeTrashItems(ctx context.Context, req *connect.Request[conversationv1.PurgeTrashItemsRequest]) (*connect.Response[conversationv1.PurgeTrashItemsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	service, err := h.trashService(ctx, actor)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	outcome, err := service.Purge(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	if len(outcome.Result.RemovedItemIDs) == 0 && len(outcome.Failures) > 0 {
		return nil, trashFailureConnectError(outcome.Failures[0])
	}
	return connect.NewResponse(&conversationv1.PurgeTrashItemsResponse{
		RemovedItemIds:     outcome.Result.RemovedItemIDs,
		RemovedResourceIds: outcome.Result.RemovedResourceIDs,
		Failures:           trashFailuresToProto(outcome.Failures),
	}), nil
}

// EmptyTrash purges one bounded batch of matching recycle-bin roots.
func (h *TrashHandler) EmptyTrash(ctx context.Context, req *connect.Request[conversationv1.EmptyTrashRequest]) (*connect.Response[conversationv1.EmptyTrashResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	resourceTypes, err := trashResourceTypesFromProto(msg.GetResourceTypes())
	if err != nil {
		return nil, err
	}
	visibility, err := trashVisibilityFromProto(msg.Visibility)
	if err != nil {
		return nil, err
	}
	limit := 0
	if msg.Limit != nil {
		if *msg.Limit < 0 || *msg.Limit > store.MaxEmptyTrashLimit {
			return nil, invalidArgument("limit must be between 1 and 1000")
		}
		limit = int(*msg.Limit)
	}
	service, err := h.trashService(ctx, actor)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	outcome, err := service.Empty(ctx, store.EmptyTrashParams{
		ResourceTypes: resourceTypes,
		ExpiredOnly:   msg.GetExpiredOnly(),
		Limit:         limit,
		Visibility:    visibility,
	})
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	return connect.NewResponse(&conversationv1.EmptyTrashResponse{
		RemovedItemIds: outcome.RemovedItemIDs,
		PurgedCount:    outcome.PurgedCount,
		HasMore:        outcome.HasMore,
		Failures:       trashFailuresToProto(outcome.Failures),
	}), nil
}

// TrashResources batch soft-deletes resources into the bin.
func (h *TrashHandler) TrashResources(ctx context.Context, req *connect.Request[conversationv1.TrashResourcesRequest]) (*connect.Response[conversationv1.TrashResourcesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	raw := req.Msg.GetResources()
	resources := make([]store.TrashResourceSpec, 0, len(raw))
	for _, item := range raw {
		if item == nil {
			return nil, invalidArgument("resource is required")
		}
		resourceType, mapErr := trashResourceTypeFromProto(item.GetResourceType())
		if mapErr != nil {
			return nil, mapErr
		}
		if strings.TrimSpace(item.GetResourceId()) == "" {
			return nil, invalidArgument("resourceId is required")
		}
		resources = append(resources, store.TrashResourceSpec{
			ResourceType: resourceType,
			ResourceID:   item.GetResourceId(),
		})
	}
	service, err := h.trashService(ctx, actor)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	outcome, err := service.TrashResources(ctx, resources)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	if len(outcome.Items) == 0 && len(outcome.Failures) > 0 {
		return nil, trashFailureConnectError(outcome.Failures[0])
	}
	items, err := trashItemsToProto(outcome.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.TrashResourcesResponse{
		Items:    items,
		Failures: trashFailuresToProto(outcome.Failures),
	}), nil
}

type trashSweepRepository struct {
	db *sql.DB
}

func (r *trashSweepRepository) ListExpiredRoots(
	ctx context.Context,
	now time.Time,
	limit int,
	resourceTypes []string,
) ([]*store.TrashItemRecord, error) {
	return store.ListExpiredTrashRoots(ctx, r.db, now, limit, resourceTypes)
}

func (r *trashSweepRepository) PruneOrphans(
	ctx context.Context,
	resourceTypes []string,
) (int64, error) {
	return store.PruneOrphanTrashRoots(ctx, r.db, resourceTypes)
}

type trashSweepScopeFactory struct {
	db            *sql.DB
	portFactories []conversation.TrashPortFactory
}

func (f *trashSweepScopeFactory) ForRoot(
	root *store.TrashItemRecord,
) (*app.TrashService, error) {
	userID := root.UserID
	if root.DeletedByUserID != nil && strings.TrimSpace(*root.DeletedByUserID) != "" {
		userID = strings.TrimSpace(*root.DeletedByUserID)
	}
	workspace := ""
	if root.WorkspaceID != nil {
		workspace = strings.TrimSpace(*root.WorkspaceID)
	}
	role := ""
	if workspace != "" {
		role = "owner"
	}
	repo := store.NewTrashStore(f.db, store.TrashStoreOptions{
		UserID:         userID,
		WorkspaceID:    root.WorkspaceID,
		WorkspaceRole:  role,
		SupportedTypes: core.UnifiedTrashResourceTypes(),
	})
	opts := make([]app.TrashServiceOption, 0, len(f.portFactories))
	for _, factory := range f.portFactories {
		if factory == nil {
			continue
		}
		if port := factory.NewPort(userID, workspace); port != nil {
			opts = append(opts, app.WithTrashPort(port))
		}
	}
	return app.NewTrashService(repo, opts...), nil
}

// SweepWorker builds the injectable background sweep worker over the same
// PostgreSQL registry and cross-domain adapters as the RPC handler. Callers can
// invoke Tick from River or any scheduler; this task does not register one.
func (h *TrashHandler) SweepWorker(opts ...app.TrashSweepOption) *app.TrashSweepWorker {
	combined := make([]app.TrashSweepOption, 0, len(opts)+1)
	combined = append(combined, app.WithSweepResourceTypes(h.supportedTypes()))
	combined = append(combined, opts...)
	return app.NewTrashSweepWorker(
		&trashSweepRepository{db: h.db},
		&trashSweepScopeFactory{db: h.db, portFactories: h.portFactories},
		combined...,
	)
}
