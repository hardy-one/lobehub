package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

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
	var detail *store.EmojiPackDetail
	if req.Msg.Current == nil && req.Msg.PageSize == nil {
		detail, err = h.service(actor).GetEmojiPack(ctx, packID)
	} else {
		current, pageSize, pageErr := contactPagination(req.Msg.Current, req.Msg.PageSize)
		if pageErr != nil {
			return nil, pageErr
		}
		detail, err = h.service(actor).GetEmojiPackPage(ctx, packID, current, pageSize)
	}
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

func customEmojiCreateInputFromProto(
	msg *conversationv1.CreateCustomEmojiRequest,
	defaultPackID string,
) store.CreateCustomEmojiInput {
	input := store.CreateCustomEmojiInput{
		PackID:       strings.TrimSpace(msg.GetPackId()),
		FileID:       copyString(msg.FileId),
		FileHash:     copyString(msg.FileHash),
		FileType:     copyString(msg.FileType),
		URL:          copyString(msg.Url),
		FileMetadata: contactStructMap(msg.FileMetadata),
		Name:         copyString(msg.Name),
		Keywords:     copyStrings(msg.GetKeywords()),
		BoundEmojis:  copyStrings(msg.GetBoundEmojis()),
		Animated:     copyBool(msg.Animated),
		Width:        channelOpsIntPtr(msg.Width),
		Height:       channelOpsIntPtr(msg.Height),
		SortOrder:    channelOpsIntPtr(msg.SortOrder),
	}
	if input.PackID == "" {
		input.PackID = defaultPackID
	}
	if msg.Size != nil {
		size := int(*msg.Size)
		input.Size = &size
	}
	return input
}

func (h *EmojiPackHandler) CreateEmojiPack(ctx context.Context, req *connect.Request[conversationv1.CreateEmojiPackRequest]) (*connect.Response[conversationv1.CreateEmojiPackResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service(actor).CreateEmojiPack(ctx, req.Msg.GetTitle())
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	pack, err := emojiPackRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateEmojiPackResponse{Pack: pack}), nil
}

func (h *EmojiPackHandler) RenameEmojiPack(ctx context.Context, req *connect.Request[conversationv1.RenameEmojiPackRequest]) (*connect.Response[conversationv1.RenameEmojiPackResponse], error) {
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
	rec, err := h.service(actor).RenameEmojiPack(ctx, packID, req.Msg.GetTitle())
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	pack, err := emojiPackRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RenameEmojiPackResponse{Pack: pack}), nil
}

func (h *EmojiPackHandler) DeleteEmojiPack(ctx context.Context, req *connect.Request[conversationv1.DeleteEmojiPackRequest]) (*connect.Response[conversationv1.DeleteEmojiPackResponse], error) {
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
	deleted, err := h.service(actor).DeleteEmojiPack(ctx, packID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteEmojiPackResponse{Deleted: deleted}), nil
}

func (h *EmojiPackHandler) UpdateEmojiPackVisibility(ctx context.Context, req *connect.Request[conversationv1.UpdateEmojiPackVisibilityRequest]) (*connect.Response[conversationv1.UpdateEmojiPackVisibilityResponse], error) {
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
	visibility, err := emojiPackVisibilityFromProto(req.Msg.GetVisibility())
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).UpdateEmojiPackVisibility(ctx, packID, visibility)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	pack, err := emojiPackRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateEmojiPackVisibilityResponse{Pack: pack}), nil
}

func (h *EmojiPackHandler) ListAccessibleEmojiPacks(ctx context.Context, req *connect.Request[conversationv1.ListAccessibleEmojiPacksRequest]) (*connect.Response[conversationv1.ListAccessibleEmojiPacksResponse], error) {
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
	params := store.ListAccessibleEmojiPacksParams{
		Query:           copyString(req.Msg.Query),
		OwnedOnly:       req.Msg.GetOwnedOnly(),
		InUserPacksOnly: req.Msg.GetInUserPacksOnly(),
		Current:         current,
		PageSize:        pageSize,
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
	if req.Msg.Visibility != nil {
		visibility, mapErr := emojiPackVisibilityFromProto(*req.Msg.Visibility)
		if mapErr != nil {
			return nil, mapErr
		}
		params.Visibility = &visibility
	}
	result, err := h.service(actor).ListAccessibleEmojiPacks(ctx, params)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := emojiPackCollectionsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListAccessibleEmojiPacksResponse{Items: items, Total: result.Total}), nil
}

func (h *EmojiPackHandler) CreateCustomEmoji(ctx context.Context, req *connect.Request[conversationv1.CreateCustomEmojiRequest]) (*connect.Response[conversationv1.CreateCustomEmojiResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	result, err := h.service(actor).CreateCustomEmoji(ctx, customEmojiCreateInputFromProto(req.Msg, ""))
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	emoji, err := customEmojiRecordToProto(result.Emoji)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateCustomEmojiResponse{Created: result.Created, Emoji: emoji}), nil
}

func (h *EmojiPackHandler) CreateCustomEmojiBatch(ctx context.Context, req *connect.Request[conversationv1.CreateCustomEmojiBatchRequest]) (*connect.Response[conversationv1.CreateCustomEmojiBatchResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	inputs := make([]store.CreateCustomEmojiInput, 0, len(req.Msg.GetItems()))
	for _, item := range req.Msg.GetItems() {
		if item == nil {
			return nil, invalidArgument("items must not contain nil entries")
		}
		inputs = append(inputs, customEmojiCreateInputFromProto(item, req.Msg.GetPackId()))
	}
	outcomes, err := h.service(actor).CreateCustomEmojiBatch(ctx, req.Msg.GetPackId(), inputs)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	results := make([]*conversationv1.CreateCustomEmojiBatchResult, 0, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.Err != nil {
			mapped := mapContactStoreError(outcome.Err)
			code := connect.CodeInternal.String()
			message := "internal error"
			var connectErr *connect.Error
			if errors.As(mapped, &connectErr) {
				code = connectErr.Code().String()
				message = connectErr.Message()
			}
			results = append(results, &conversationv1.CreateCustomEmojiBatchResult{
				ErrorCode: code, ErrorMessage: message,
			})
			continue
		}
		emoji, mapErr := customEmojiRecordToProto(outcome.Result.Emoji)
		if mapErr != nil {
			return nil, internalError()
		}
		results = append(results, &conversationv1.CreateCustomEmojiBatchResult{
			Created: outcome.Result.Created, Emoji: emoji,
		})
	}
	return connect.NewResponse(&conversationv1.CreateCustomEmojiBatchResponse{Results: results}), nil
}

func (h *EmojiPackHandler) UpdateCustomEmoji(ctx context.Context, req *connect.Request[conversationv1.UpdateCustomEmojiRequest]) (*connect.Response[conversationv1.UpdateCustomEmojiResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	emojiID, err := requireID(req.Msg.GetEmojiId(), "emoji_id")
	if err != nil {
		return nil, err
	}
	input := store.UpdateCustomEmojiInput{
		EmojiID:   emojiID,
		Name:      copyString(req.Msg.Name),
		SortOrder: channelOpsIntPtr(req.Msg.SortOrder),
	}
	if req.Msg.Keywords != nil {
		values := append([]string(nil), req.Msg.Keywords.GetValues()...)
		input.Keywords = &values
	}
	if req.Msg.BoundEmojis != nil {
		values := append([]string(nil), req.Msg.BoundEmojis.GetValues()...)
		input.BoundEmojis = &values
	}
	rec, err := h.service(actor).UpdateCustomEmoji(ctx, input)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	emoji, err := customEmojiRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateCustomEmojiResponse{Emoji: emoji}), nil
}

func (h *EmojiPackHandler) DeleteCustomEmoji(ctx context.Context, req *connect.Request[conversationv1.DeleteCustomEmojiRequest]) (*connect.Response[conversationv1.DeleteCustomEmojiResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	emojiID, err := requireID(req.Msg.GetEmojiId(), "emoji_id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DeleteCustomEmoji(ctx, emojiID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteCustomEmojiResponse{Deleted: deleted}), nil
}

func (h *EmojiPackHandler) SaveCustomEmoji(ctx context.Context, req *connect.Request[conversationv1.SaveCustomEmojiRequest]) (*connect.Response[conversationv1.SaveCustomEmojiResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	emojiID, err := requireID(req.Msg.GetEmojiId(), "emoji_id")
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).SaveCustomEmoji(ctx, emojiID)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	emoji, err := customEmojiRecordToProto(result.Emoji)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SaveCustomEmojiResponse{Created: result.Created, Emoji: emoji}), nil
}

func (h *EmojiPackHandler) ListFavoriteEmojis(ctx context.Context, req *connect.Request[conversationv1.ListFavoriteEmojisRequest]) (*connect.Response[conversationv1.ListFavoriteEmojisResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service(actor).ListFavoriteEmojis(ctx)
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := customEmojiRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListFavoriteEmojisResponse{Items: items, Total: int64(len(items))}), nil
}

func (h *EmojiPackHandler) ResolveCustomEmojis(ctx context.Context, req *connect.Request[conversationv1.ResolveCustomEmojisRequest]) (*connect.Response[conversationv1.ResolveCustomEmojisResponse], error) {
	actor, err := resolveContactActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service(actor).ResolveCustomEmojis(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapContactStoreError(err)
	}
	items, err := customEmojiRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ResolveCustomEmojisResponse{Items: items}), nil
}
