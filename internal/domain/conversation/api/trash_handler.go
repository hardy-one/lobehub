package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TrashHandler adapts the conversation TrashService RPCs to the PostgreSQL
// TrashStore through the app TrashService. Actor and workspace scope come
// exclusively from the verified kernel.ActorContext; request messages never
// carry a caller identity.
type TrashHandler struct {
	db *sql.DB
}

var _ conversationv1connect.TrashServiceHandler = (*TrashHandler)(nil)

// NewTrashHandler builds a recycle-bin handler over the PostgreSQL pool.
func NewTrashHandler(db *sql.DB) *TrashHandler {
	return &TrashHandler{db: db}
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

func (h *TrashHandler) trashService(actor *kernel.ActorContext) *app.TrashService {
	repo := store.NewTrashStore(h.db, store.TrashStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewTrashService(repo)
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
	limit := 0
	if msg.Limit != nil {
		if *msg.Limit < 0 || *msg.Limit > store.MaxTrashListLimit {
			return nil, invalidArgument("limit must be between 1 and 200")
		}
		limit = int(*msg.Limit)
	}
	result, err := h.trashService(actor).List(ctx, store.TrashListParams{
		ResourceTypes: resourceTypes,
		Cursor:        cursor,
		Limit:         limit,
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

// CountTrashByType counts recycle-bin roots per conversation resource type.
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
	counts, err := h.trashService(actor).CountByType(ctx, resourceTypes)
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

// RestoreTrashItems atomically restores recycle-bin roots by trash item id.
func (h *TrashHandler) RestoreTrashItems(ctx context.Context, req *connect.Request[conversationv1.RestoreTrashItemsRequest]) (*connect.Response[conversationv1.RestoreTrashItemsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.trashService(actor).Restore(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	items, err := trashItemsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RestoreTrashItemsResponse{Items: items}), nil
}

// PurgeTrashItems atomically permanently deletes recycle-bin roots.
func (h *TrashHandler) PurgeTrashItems(ctx context.Context, req *connect.Request[conversationv1.PurgeTrashItemsRequest]) (*connect.Response[conversationv1.PurgeTrashItemsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	result, err := h.trashService(actor).Purge(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	return connect.NewResponse(&conversationv1.PurgeTrashItemsResponse{
		RemovedItemIds:     result.RemovedItemIDs,
		RemovedResourceIds: result.RemovedResourceIDs,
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
	limit := 0
	if msg.Limit != nil {
		if *msg.Limit < 0 || *msg.Limit > store.MaxEmptyTrashLimit {
			return nil, invalidArgument("limit must be between 1 and 1000")
		}
		limit = int(*msg.Limit)
	}
	result, err := h.trashService(actor).Empty(ctx, store.EmptyTrashParams{
		ResourceTypes: resourceTypes,
		ExpiredOnly:   msg.GetExpiredOnly(),
		Limit:         limit,
	})
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	return connect.NewResponse(&conversationv1.EmptyTrashResponse{
		RemovedItemIds: result.RemovedItemIDs,
		PurgedCount:    result.PurgedCount,
		HasMore:        result.HasMore,
	}), nil
}

// TrashResources batch soft-deletes conversation resources into the bin.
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
	records, err := h.trashService(actor).TrashResources(ctx, resources)
	if err != nil {
		return nil, mapTrashStoreError(err)
	}
	items, err := trashItemsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.TrashResourcesResponse{Items: items}), nil
}
