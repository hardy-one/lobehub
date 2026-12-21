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

// EmojiPackHandler adapts the generated EmojiPackService ConnectRPC interface
// to the PostgreSQL EmojiPackStore through the app EmojiPackService.
type EmojiPackHandler struct {
	db *sql.DB
}

var _ conversationv1connect.EmojiPackServiceHandler = (*EmojiPackHandler)(nil)

// NewEmojiPackHandler builds an emoji pack handler over the PostgreSQL pool.
func NewEmojiPackHandler(db *sql.DB) *EmojiPackHandler {
	return &EmojiPackHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *EmojiPackHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewEmojiPackServiceHandler(h, opts...)
}

// Mount registers EmojiPackService on mux.
func (h *EmojiPackHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *EmojiPackHandler) service(actor *kernel.ActorContext) *app.EmojiPackService {
	repo := store.NewEmojiPackStore(h.db, store.EmojiPackStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewEmojiPackService(repo)
}

func (h *EmojiPackHandler) ListEmojiPacks(ctx context.Context, req *connect.Request[conversationv1.ListEmojiPacksRequest]) (*connect.Response[conversationv1.ListEmojiPacksResponse], error) {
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
	params := store.ListEmojiPacksParams{
		IncludeRemoved: req.Msg.GetIncludeRemoved(),
		Current:        current,
		PageSize:       pageSize,
	}
	if req.Msg.Scope != nil {
		scope, mapErr := emojiPackScopeFromProto(*req.Msg.Scope)
		if mapErr != nil {
			return nil, mapErr
		}
		params.Scope = &scope
	}
	if req.Msg.Kind != nil {
		kind, mapErr := emojiPackKindFromProto(*req.Msg.Kind)
		if mapErr != nil {
			return nil, mapErr
		}
		params.Kind = &kind
	}
	result, err := h.service(actor).ListEmojiPacks(ctx, params)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := userEmojiPackRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListEmojiPacksResponse{Items: items, Total: result.Total}), nil
}

func (h *EmojiPackHandler) GetEmojiPack(ctx context.Context, req *connect.Request[conversationv1.GetEmojiPackRequest]) (*connect.Response[conversationv1.GetEmojiPackResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	packID, err := requireID(req.Msg.GetPackId(), "pack_id")
	if err != nil {
		return nil, err
	}
	detail, err := h.service(actor).GetEmojiPack(ctx, packID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	pack, err := emojiPackRecordToProto(detail.Pack)
	if err != nil {
		return nil, internalError()
	}
	emojis, err := customEmojiRecordsToProto(detail.Emojis)
	if err != nil {
		return nil, internalError()
	}
	var sortOrder *int32
	if detail.SortOrder != nil {
		v := int32(*detail.SortOrder)
		sortOrder = &v
	}
	return connect.NewResponse(&conversationv1.GetEmojiPackResponse{
		Pack:        pack,
		Emojis:      emojis,
		TotalEmojis: detail.TotalEmojis,
		InUserPacks: detail.InUserPacks,
		SortOrder:   sortOrder,
	}), nil
}

func (h *EmojiPackHandler) AddUserEmojiPack(ctx context.Context, req *connect.Request[conversationv1.AddUserEmojiPackRequest]) (*connect.Response[conversationv1.AddUserEmojiPackResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	packID, err := requireID(req.Msg.GetPackId(), "pack_id")
	if err != nil {
		return nil, err
	}
	input := store.AddUserEmojiPackInput{PackID: packID}
	if req.Msg.SortOrder != nil {
		sortOrder := int(*req.Msg.SortOrder)
		input.SortOrder = &sortOrder
	}
	rec, err := h.service(actor).AddUserEmojiPack(ctx, input)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	item, err := userEmojiPackRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AddUserEmojiPackResponse{Item: item}), nil
}

func (h *EmojiPackHandler) UpdateUserEmojiPack(ctx context.Context, req *connect.Request[conversationv1.UpdateUserEmojiPackRequest]) (*connect.Response[conversationv1.UpdateUserEmojiPackResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	packID, err := requireID(req.Msg.GetPackId(), "pack_id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).UpdateUserEmojiPack(ctx, packID, int(req.Msg.GetSortOrder()))
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	item, err := userEmojiPackRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateUserEmojiPackResponse{Item: item}), nil
}

func (h *EmojiPackHandler) RemoveUserEmojiPack(ctx context.Context, req *connect.Request[conversationv1.RemoveUserEmojiPackRequest]) (*connect.Response[conversationv1.RemoveUserEmojiPackResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	packID, err := requireID(req.Msg.GetPackId(), "pack_id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).RemoveUserEmojiPack(ctx, packID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError("user emoji pack entry not found")
	}
	return connect.NewResponse(&conversationv1.RemoveUserEmojiPackResponse{Deleted: deleted}), nil
}
