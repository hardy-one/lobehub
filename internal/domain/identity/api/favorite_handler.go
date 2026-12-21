package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

// FavoriteHandler adapts the FavoriteService ConnectRPCs to the app layer.
// Actor and workspace scope come solely from kernel.ActorContext.
type FavoriteHandler struct {
	service *app.FavoriteService
}

var _ identityv1connect.FavoriteServiceHandler = (*FavoriteHandler)(nil)

// NewFavoriteHandler builds a handler over the PostgreSQL pool.
func NewFavoriteHandler(
	db *sql.DB,
	opts ...app.FavoriteServiceOption,
) *FavoriteHandler {
	return NewFavoriteHandlerWithService(app.NewFavoriteService(db, opts...))
}

// NewFavoriteHandlerWithService builds a handler over an existing service.
func NewFavoriteHandlerWithService(service *app.FavoriteService) *FavoriteHandler {
	return &FavoriteHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *FavoriteHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewFavoriteServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *FavoriteHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// AddFavorite upserts a favorite in the caller's sidebar.
func (h *FavoriteHandler) AddFavorite(
	ctx context.Context,
	req *connect.Request[identityv1.AddFavoriteRequest],
) (*connect.Response[identityv1.AddFavoriteResponse], error) {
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
	favoriteType, err := favoriteTypeFromProto(msg.GetType())
	if err != nil {
		return nil, err
	}
	record, err := h.service.AddFavorite(ctx, favoriteActorFromKernel(actor), app.AddFavoriteInput{
		Type:     favoriteType,
		TargetID: msg.GetTargetId(),
		Path:     msg.GetPath(),
		Title:    msg.GetTitle(),
		Icon:     copyStringPointer(msg.Icon),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	favorite, err := toProtoFavorite(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.AddFavoriteResponse{Favorite: favorite}), nil
}

// RemoveFavorite deletes one favorite by id.
func (h *FavoriteHandler) RemoveFavorite(
	ctx context.Context,
	req *connect.Request[identityv1.RemoveFavoriteRequest],
) (*connect.Response[identityv1.RemoveFavoriteResponse], error) {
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
	deleted, err := h.service.RemoveFavorite(ctx, favoriteActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RemoveFavoriteResponse{Deleted: deleted}), nil
}

// RemoveFavoriteByTarget deletes the caller's favorite for one target.
func (h *FavoriteHandler) RemoveFavoriteByTarget(
	ctx context.Context,
	req *connect.Request[identityv1.RemoveFavoriteByTargetRequest],
) (*connect.Response[identityv1.RemoveFavoriteByTargetResponse], error) {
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
	favoriteType, err := favoriteTypeFromProto(msg.GetType())
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.RemoveFavoriteByTarget(
		ctx, favoriteActorFromKernel(actor), favoriteType, msg.GetTargetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RemoveFavoriteByTargetResponse{Deleted: deleted}), nil
}

// ListFavorites lists favorites in the caller's sidebar.
func (h *FavoriteHandler) ListFavorites(
	ctx context.Context,
	req *connect.Request[identityv1.ListFavoritesRequest],
) (*connect.Response[identityv1.ListFavoritesResponse], error) {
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
	favoriteType, err := favoriteTypePtrFromProto(msg.Type)
	if err != nil {
		return nil, err
	}
	var limit *int
	if msg.Limit != nil {
		value := int(*msg.Limit)
		if value < 1 || value > 1000 {
			return nil, invalidArgument("limit must be between 1 and 1000")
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
	records, total, err := h.service.ListFavorites(ctx, favoriteActorFromKernel(actor),
		app.ListFavoritesInput{Type: favoriteType, Limit: limit, Offset: offset})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.Favorite, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoFavorite(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListFavoritesResponse{
		Items:      items,
		TotalCount: total,
	}), nil
}

// CheckFavorite reports whether one target is favorited.
func (h *FavoriteHandler) CheckFavorite(
	ctx context.Context,
	req *connect.Request[identityv1.CheckFavoriteRequest],
) (*connect.Response[identityv1.CheckFavoriteResponse], error) {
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
	favoriteType, err := favoriteTypeFromProto(msg.GetType())
	if err != nil {
		return nil, err
	}
	record, err := h.service.CheckFavorite(
		ctx, favoriteActorFromKernel(actor), favoriteType, msg.GetTargetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	if record == nil {
		return connect.NewResponse(&identityv1.CheckFavoriteResponse{Exists: false}), nil
	}
	favorite, err := toProtoFavorite(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CheckFavoriteResponse{
		Exists:   true,
		Favorite: favorite,
	}), nil
}

// CountFavorites counts favorites in the caller's sidebar.
func (h *FavoriteHandler) CountFavorites(
	ctx context.Context,
	req *connect.Request[identityv1.CountFavoritesRequest],
) (*connect.Response[identityv1.CountFavoritesResponse], error) {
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
	favoriteType, err := favoriteTypePtrFromProto(req.Msg.Type)
	if err != nil {
		return nil, err
	}
	count, err := h.service.CountFavorites(ctx, favoriteActorFromKernel(actor), favoriteType)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.CountFavoritesResponse{Count: count}), nil
}

// ReorderFavorites stores the caller's sidebar order.
func (h *FavoriteHandler) ReorderFavorites(
	ctx context.Context,
	req *connect.Request[identityv1.ReorderFavoritesRequest],
) (*connect.Response[identityv1.ReorderFavoritesResponse], error) {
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
	if err := h.service.ReorderFavorites(ctx, favoriteActorFromKernel(actor), req.Msg.GetIds()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.ReorderFavoritesResponse{}), nil
}

// UpdateFavorite applies a partial update to one favorite.
func (h *FavoriteHandler) UpdateFavorite(
	ctx context.Context,
	req *connect.Request[identityv1.UpdateFavoriteRequest],
) (*connect.Response[identityv1.UpdateFavoriteResponse], error) {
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
	if msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	input := app.UpdateFavoriteInput{ID: msg.GetId()}
	if msg.Value.Icon != nil {
		if msg.Value.Icon.Value == nil {
			input.Icon = store.SetOptional[*string](nil)
		} else {
			icon := msg.Value.Icon.GetValue()
			input.Icon = store.SetOptional(&icon)
		}
	}
	if msg.Value.Path != nil {
		input.Path = store.SetOptional(msg.Value.GetPath())
	}
	if msg.Value.Title != nil {
		input.Title = store.SetOptional(msg.Value.GetTitle())
	}
	record, err := h.service.UpdateFavorite(ctx, favoriteActorFromKernel(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	favorite, err := toProtoFavorite(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateFavoriteResponse{Favorite: favorite}), nil
}
