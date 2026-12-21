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

// ChannelHandler adapts the generated ChannelService ConnectRPC interface to
// the PostgreSQL ChannelStore through the app ChannelService. Actor and
// workspace scope come exclusively from the verified kernel.ActorContext;
// request messages never carry a caller identity.
type ChannelHandler struct {
	db *sql.DB
}

var _ conversationv1connect.ChannelServiceHandler = (*ChannelHandler)(nil)

// NewChannelHandler builds a channel handler over the PostgreSQL pool.
func NewChannelHandler(db *sql.DB) *ChannelHandler {
	return &ChannelHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for ChannelService.
func (h *ChannelHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewChannelServiceHandler(h, opts...)
}

// Mount registers ChannelService on mux at the generated ConnectRPC path.
func (h *ChannelHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ChannelHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *ChannelHandler) channelService(actor *kernel.ActorContext) *app.ChannelService {
	repo := store.NewChannelStore(h.db, store.ChannelStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewChannelService(repo)
}

func requireChannelID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", invalidArgument("channelId is required")
	}
	return trimmed, nil
}

func requireID(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", invalidArgument(field + " is required")
	}
	return trimmed, nil
}

func (h *ChannelHandler) CreateChannel(ctx context.Context, req *connect.Request[conversationv1.CreateChannelRequest]) (*connect.Response[conversationv1.CreateChannelResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := channelCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).CreateChannel(ctx, input)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	channel, err := channelRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelResponse{Channel: channel}), nil
}

func (h *ChannelHandler) GetChannel(ctx context.Context, req *connect.Request[conversationv1.GetChannelRequest]) (*connect.Response[conversationv1.GetChannelResponse], error) {
	actor, err := h.resolveActor(ctx)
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
	rec, err := h.channelService(actor).FindChannel(ctx, id)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelNotFoundError()
	}
	channel, err := channelRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelResponse{Channel: channel}), nil
}

func (h *ChannelHandler) ListChannels(ctx context.Context, req *connect.Request[conversationv1.ListChannelsRequest]) (*connect.Response[conversationv1.ListChannelsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := channelQueryParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	result, err := h.channelService(actor).QueryChannels(ctx, params)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelHandler) UpdateChannel(ctx context.Context, req *connect.Request[conversationv1.UpdateChannelRequest]) (*connect.Response[conversationv1.UpdateChannelResponse], error) {
	actor, err := h.resolveActor(ctx)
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
	patch, err := channelUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).UpdateChannel(ctx, id, patch)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelNotFoundError()
	}
	channel, err := channelRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateChannelResponse{Channel: channel}), nil
}

func (h *ChannelHandler) DeleteChannel(ctx context.Context, req *connect.Request[conversationv1.DeleteChannelRequest]) (*connect.Response[conversationv1.DeleteChannelResponse], error) {
	actor, err := h.resolveActor(ctx)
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
	deleted, err := h.channelService(actor).SoftDeleteChannel(ctx, id)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteChannelResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) RestoreChannel(ctx context.Context, req *connect.Request[conversationv1.RestoreChannelRequest]) (*connect.Response[conversationv1.RestoreChannelResponse], error) {
	actor, err := h.resolveActor(ctx)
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
	rec, err := h.channelService(actor).RestoreChannel(ctx, id)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelNotFoundError()
	}
	channel, err := channelRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RestoreChannelResponse{Channel: channel}), nil
}

func (h *ChannelHandler) PurgeChannel(ctx context.Context, req *connect.Request[conversationv1.PurgeChannelRequest]) (*connect.Response[conversationv1.PurgeChannelResponse], error) {
	actor, err := h.resolveActor(ctx)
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
	deleted, err := h.channelService(actor).PurgeChannel(ctx, id)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelNotFoundError()
	}
	return connect.NewResponse(&conversationv1.PurgeChannelResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) AddChannelMember(ctx context.Context, req *connect.Request[conversationv1.AddChannelMemberRequest]) (*connect.Response[conversationv1.AddChannelMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := addChannelMemberInputFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).AddMember(ctx, input)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelNotFoundError()
	}
	member, err := channelMemberRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AddChannelMemberResponse{Member: member}), nil
}

func (h *ChannelHandler) GetChannelMember(ctx context.Context, req *connect.Request[conversationv1.GetChannelMemberRequest]) (*connect.Response[conversationv1.GetChannelMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	memberID, err := requireID(req.Msg.GetMemberId(), "memberId")
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).FindMember(ctx, channelID, memberID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelMemberNotFoundError()
	}
	member, err := channelMemberRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelMemberResponse{Member: member}), nil
}

func (h *ChannelHandler) ListChannelMembers(ctx context.Context, req *connect.Request[conversationv1.ListChannelMembersRequest]) (*connect.Response[conversationv1.ListChannelMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := channelMemberQueryParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	result, err := h.channelService(actor).QueryMembers(ctx, params)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelMemberRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMembersResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelHandler) UpdateChannelMember(ctx context.Context, req *connect.Request[conversationv1.UpdateChannelMemberRequest]) (*connect.Response[conversationv1.UpdateChannelMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	memberID, err := requireID(req.Msg.GetMemberId(), "memberId")
	if err != nil {
		return nil, err
	}
	patch, err := channelMemberUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).UpdateMember(ctx, channelID, memberID, patch)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelMemberNotFoundError()
	}
	member, err := channelMemberRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateChannelMemberResponse{Member: member}), nil
}

func (h *ChannelHandler) RemoveChannelMember(ctx context.Context, req *connect.Request[conversationv1.RemoveChannelMemberRequest]) (*connect.Response[conversationv1.RemoveChannelMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	memberID, err := requireID(req.Msg.GetMemberId(), "memberId")
	if err != nil {
		return nil, err
	}
	removed, err := h.channelService(actor).RemoveMember(ctx, channelID, memberID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if removed == 0 {
		return nil, channelMemberNotFoundError()
	}
	return connect.NewResponse(&conversationv1.RemoveChannelMemberResponse{Removed: removed}), nil
}

func (h *ChannelHandler) CreateChannelMessage(ctx context.Context, req *connect.Request[conversationv1.CreateChannelMessageRequest]) (*connect.Response[conversationv1.CreateChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	input, err := channelMessageCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, invalidArgument("content is required")
	}
	rec, err := h.channelService(actor).CreateMessage(ctx, channelID, input)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	message, err := channelMessageRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelMessageResponse{Message: message}), nil
}

func (h *ChannelHandler) GetChannelMessage(ctx context.Context, req *connect.Request[conversationv1.GetChannelMessageRequest]) (*connect.Response[conversationv1.GetChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).FindMessage(ctx, channelID, messageID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelMessageNotFoundError()
	}
	message, err := channelMessageRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelMessageResponse{Message: message}), nil
}

func (h *ChannelHandler) ListChannelMessages(ctx context.Context, req *connect.Request[conversationv1.ListChannelMessagesRequest]) (*connect.Response[conversationv1.ListChannelMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := channelMessageQueryParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	result, err := h.channelService(actor).QueryMessages(ctx, params)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelMessageRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMessagesResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelHandler) UpdateChannelMessage(ctx context.Context, req *connect.Request[conversationv1.UpdateChannelMessageRequest]) (*connect.Response[conversationv1.UpdateChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	patch, err := channelMessageUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).UpdateMessage(ctx, channelID, messageID, patch)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelMessageNotFoundError()
	}
	message, err := channelMessageRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateChannelMessageResponse{Message: message}), nil
}

func (h *ChannelHandler) DeleteChannelMessage(ctx context.Context, req *connect.Request[conversationv1.DeleteChannelMessageRequest]) (*connect.Response[conversationv1.DeleteChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	deleted, err := h.channelService(actor).DeleteMessage(ctx, channelID, messageID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelMessageNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteChannelMessageResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) CreateChannelThread(ctx context.Context, req *connect.Request[conversationv1.CreateChannelThreadRequest]) (*connect.Response[conversationv1.CreateChannelThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	input, err := channelThreadCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).CreateThread(ctx, channelID, input)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	thread, err := channelThreadRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateChannelThreadResponse{Thread: thread}), nil
}

func (h *ChannelHandler) GetChannelThread(ctx context.Context, req *connect.Request[conversationv1.GetChannelThreadRequest]) (*connect.Response[conversationv1.GetChannelThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	threadID, err := requireID(req.Msg.GetThreadId(), "threadId")
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).FindThread(ctx, channelID, threadID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelThreadNotFoundError()
	}
	thread, err := channelThreadRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetChannelThreadResponse{Thread: thread}), nil
}

func (h *ChannelHandler) ListChannelThreads(ctx context.Context, req *connect.Request[conversationv1.ListChannelThreadsRequest]) (*connect.Response[conversationv1.ListChannelThreadsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := channelThreadQueryParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	result, err := h.channelService(actor).QueryThreads(ctx, params)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelThreadRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelThreadsResponse{Items: items, Total: result.Total}), nil
}

func (h *ChannelHandler) UpdateChannelThread(ctx context.Context, req *connect.Request[conversationv1.UpdateChannelThreadRequest]) (*connect.Response[conversationv1.UpdateChannelThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	threadID, err := requireID(req.Msg.GetThreadId(), "threadId")
	if err != nil {
		return nil, err
	}
	patch, err := channelThreadUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).UpdateThread(ctx, channelID, threadID, patch)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if rec == nil {
		return nil, channelThreadNotFoundError()
	}
	thread, err := channelThreadRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateChannelThreadResponse{Thread: thread}), nil
}

func (h *ChannelHandler) DeleteChannelThread(ctx context.Context, req *connect.Request[conversationv1.DeleteChannelThreadRequest]) (*connect.Response[conversationv1.DeleteChannelThreadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	threadID, err := requireID(req.Msg.GetThreadId(), "threadId")
	if err != nil {
		return nil, err
	}
	deleted, err := h.channelService(actor).SoftDeleteThread(ctx, channelID, threadID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelThreadNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteChannelThreadResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) AddChannelMessageReaction(ctx context.Context, req *connect.Request[conversationv1.AddChannelMessageReactionRequest]) (*connect.Response[conversationv1.AddChannelMessageReactionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	emoji := strings.TrimSpace(req.Msg.GetEmoji())
	if emoji == "" {
		return nil, invalidArgument("emoji is required")
	}
	rec, err := h.channelService(actor).AddReaction(ctx, channelID, messageID, emoji)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	reaction, err := channelReactionRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AddChannelMessageReactionResponse{Reaction: reaction}), nil
}

func (h *ChannelHandler) RemoveChannelMessageReaction(ctx context.Context, req *connect.Request[conversationv1.RemoveChannelMessageReactionRequest]) (*connect.Response[conversationv1.RemoveChannelMessageReactionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	emoji := strings.TrimSpace(req.Msg.GetEmoji())
	if emoji == "" {
		return nil, invalidArgument("emoji is required")
	}
	deleted, err := h.channelService(actor).RemoveReaction(ctx, channelID, messageID, emoji)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelReactionNotFoundError()
	}
	return connect.NewResponse(&conversationv1.RemoveChannelMessageReactionResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) ListChannelMessageReactions(ctx context.Context, req *connect.Request[conversationv1.ListChannelMessageReactionsRequest]) (*connect.Response[conversationv1.ListChannelMessageReactionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	records, err := h.channelService(actor).QueryReactions(ctx, channelID, messageID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelReactionRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMessageReactionsResponse{Items: items}), nil
}

func (h *ChannelHandler) PinChannelMessage(ctx context.Context, req *connect.Request[conversationv1.PinChannelMessageRequest]) (*connect.Response[conversationv1.PinChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).PinMessage(ctx, channelID, messageID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	pin, err := channelPinRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.PinChannelMessageResponse{Pin: pin}), nil
}

func (h *ChannelHandler) UnpinChannelMessage(ctx context.Context, req *connect.Request[conversationv1.UnpinChannelMessageRequest]) (*connect.Response[conversationv1.UnpinChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	deleted, err := h.channelService(actor).UnpinMessage(ctx, channelID, messageID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelPinNotFoundError()
	}
	return connect.NewResponse(&conversationv1.UnpinChannelMessageResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) ListChannelMessagePins(ctx context.Context, req *connect.Request[conversationv1.ListChannelMessagePinsRequest]) (*connect.Response[conversationv1.ListChannelMessagePinsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	records, err := h.channelService(actor).QueryPins(ctx, channelID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelPinRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMessagePinsResponse{Items: items}), nil
}

func (h *ChannelHandler) FavoriteChannelMessage(ctx context.Context, req *connect.Request[conversationv1.FavoriteChannelMessageRequest]) (*connect.Response[conversationv1.FavoriteChannelMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	channelID, err := requireChannelID(req.Msg.GetChannelId())
	if err != nil {
		return nil, err
	}
	messageID, err := requireID(req.Msg.GetMessageId(), "messageId")
	if err != nil {
		return nil, err
	}
	rec, err := h.channelService(actor).FavoriteChannelMessage(ctx, channelID, messageID)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	favorite, err := channelFavoriteRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.FavoriteChannelMessageResponse{Favorite: favorite}), nil
}

func (h *ChannelHandler) DeleteChannelMessageFavorite(ctx context.Context, req *connect.Request[conversationv1.DeleteChannelMessageFavoriteRequest]) (*connect.Response[conversationv1.DeleteChannelMessageFavoriteResponse], error) {
	actor, err := h.resolveActor(ctx)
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
	deleted, err := h.channelService(actor).DeleteFavorite(ctx, id)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	if deleted == 0 {
		return nil, channelFavoriteNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteChannelMessageFavoriteResponse{Deleted: deleted}), nil
}

func (h *ChannelHandler) ListChannelMessageFavorites(ctx context.Context, req *connect.Request[conversationv1.ListChannelMessageFavoritesRequest]) (*connect.Response[conversationv1.ListChannelMessageFavoritesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := channelFavoriteQueryParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	result, err := h.channelService(actor).QueryFavorites(ctx, params)
	if err != nil {
		return nil, mapChannelStoreError(err)
	}
	items, err := channelFavoriteRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListChannelMessageFavoritesResponse{Items: items, Total: result.Total}), nil
}
