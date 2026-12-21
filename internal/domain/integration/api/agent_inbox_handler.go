package api

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// AgentInboxHandler adapts the integration AgentInboxService RPCs to the
// app-layer AgentInboxService.
type AgentInboxHandler struct {
	service *app.AgentInboxService
}

var _ integrationv1connect.AgentInboxServiceHandler = (*AgentInboxHandler)(nil)

// NewAgentInboxHandler builds a handler over the PostgreSQL pool.
func NewAgentInboxHandler(db *sql.DB, opts ...HandlerOption) *AgentInboxHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.AgentInboxServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithAgentInboxClock(cfg.clock))
	}
	return &AgentInboxHandler{service: app.NewAgentInboxService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *AgentInboxHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewAgentInboxServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *AgentInboxHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// DeliverInboxMessage delivers one source record idempotently.
func (h *AgentInboxHandler) DeliverInboxMessage(
	ctx context.Context,
	req *connect.Request[integrationv1.DeliverInboxMessageRequest],
) (*connect.Response[integrationv1.DeliverInboxMessageResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.ReceivedAt == nil {
		return nil, invalidArgument("receivedAt is required")
	}
	receivedAt, err := timestampFromProto(msg.ReceivedAt, "receivedAt")
	if err != nil {
		return nil, err
	}
	rec, created, err := h.service.DeliverInboxMessage(
		ctx,
		appActor(actor),
		store.CreateAgentInboxMessageInput{
			AgentID:    msg.GetAgentId(),
			AccountID:  msg.AccountId,
			SourceType: msg.GetSourceType(),
			SourceID:   msg.GetSourceId(),
			Sender:     msg.GetSender(),
			Title:      msg.Title,
			Preview:    msg.Preview,
			ThreadKey:  msg.ThreadKey,
			ReceivedAt: *receivedAt,
			TopicID:    msg.TopicId,
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	message, err := toProtoAgentInboxMessage(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.DeliverInboxMessageResponse{
		Message: message,
		Created: created,
	}), nil
}

// GetInboxMessage returns one visible inbox message.
func (h *AgentInboxHandler) GetInboxMessage(
	ctx context.Context,
	req *connect.Request[integrationv1.GetInboxMessageRequest],
) (*connect.Response[integrationv1.GetInboxMessageResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetInboxMessage(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	message, err := toProtoAgentInboxMessage(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetInboxMessageResponse{Message: message}), nil
}

// ListInboxMessages lists visible inbox messages with keyset pagination.
func (h *AgentInboxHandler) ListInboxMessages(
	ctx context.Context,
	req *connect.Request[integrationv1.ListInboxMessagesRequest],
) (*connect.Response[integrationv1.ListInboxMessagesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := store.ListAgentInboxMessagesParams{
		AgentID:         msg.AgentId,
		AccountID:       msg.AccountId,
		ThreadKey:       msg.ThreadKey,
		UnreadOnly:      msg.GetUnreadOnly(),
		FromContains:    msg.FromContains,
		SubjectContains: msg.SubjectContains,
		QueryContains:   msg.QueryContains,
	}
	if msg.GetLimit() < 0 {
		return nil, invalidArgument("limit must be between 1 and 100")
	}
	if msg.GetLimit() > 0 {
		params.Limit = int(msg.GetLimit())
	}
	if msg.Before != nil {
		receivedAt, err := timestampFromProto(msg.Before.ReceivedAt, "before.receivedAt")
		if err != nil {
			return nil, err
		}
		if msg.Before.GetId() == "" || receivedAt == nil {
			return nil, invalidArgument("before requires id and receivedAt")
		}
		params.Before = &store.AgentInboxCursor{
			ID:         msg.Before.GetId(),
			ReceivedAt: *receivedAt,
		}
	}
	if msg.ReceivedAfter != nil {
		after, err := timestampFromProto(msg.ReceivedAfter, "receivedAfter")
		if err != nil {
			return nil, err
		}
		params.ReceivedAfter = after
	}
	if msg.ReceivedBefore != nil {
		before, err := timestampFromProto(msg.ReceivedBefore, "receivedBefore")
		if err != nil {
			return nil, err
		}
		params.ReceivedBefore = before
	}
	records, cursor, err := h.service.ListInboxMessages(ctx, appActor(actor), params)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.AgentInboxMessage, 0, len(records))
	for _, rec := range records {
		message, err := toProtoAgentInboxMessage(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, message)
	}
	nextCursor, err := toProtoInboxCursor(cursor)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ListInboxMessagesResponse{
		Items:      items,
		NextCursor: nextCursor,
	}), nil
}

// UpdateInboxMessage patches one visible inbox message.
func (h *AgentInboxHandler) UpdateInboxMessage(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateInboxMessageRequest],
) (*connect.Response[integrationv1.UpdateInboxMessageResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	readAt, err := optionalTimestampFromProto(msg.ReadAt, "readAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateInboxMessage(
		ctx,
		appActor(actor),
		msg.GetId(),
		store.AgentInboxMessageUpdate{
			Title:     optionalStringFromProto(msg.Title),
			Preview:   optionalStringFromProto(msg.Preview),
			ThreadKey: optionalStringFromProto(msg.ThreadKey),
			TopicID:   optionalStringFromProto(msg.TopicId),
			ReadAt:    readAt,
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	message, err := toProtoAgentInboxMessage(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateInboxMessageResponse{
		Message: message,
	}), nil
}

// DeleteInboxMessage hard-deletes one visible inbox message.
func (h *AgentInboxHandler) DeleteInboxMessage(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteInboxMessageRequest],
) (*connect.Response[integrationv1.DeleteInboxMessageResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteInboxMessage(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteInboxMessageResponse{
		Deleted: deleted,
	}), nil
}

// MarkInboxMessagesRead marks up to 200 visible messages read.
func (h *AgentInboxHandler) MarkInboxMessagesRead(
	ctx context.Context,
	req *connect.Request[integrationv1.MarkInboxMessagesReadRequest],
) (*connect.Response[integrationv1.MarkInboxMessagesReadResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.service.MarkInboxMessagesRead(ctx, appActor(actor), req.Msg.GetIds())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.MarkInboxMessagesReadResponse{
		Count: int32(count),
	}), nil
}

// MarkAgentInboxRead marks every unread message for an agent read.
func (h *AgentInboxHandler) MarkAgentInboxRead(
	ctx context.Context,
	req *connect.Request[integrationv1.MarkAgentInboxReadRequest],
) (*connect.Response[integrationv1.MarkAgentInboxReadResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.service.MarkAgentInboxRead(
		ctx, appActor(actor), req.Msg.GetAgentId(), req.Msg.AccountId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.MarkAgentInboxReadResponse{
		Count: int32(count),
	}), nil
}

// CountUnreadInboxMessages counts unread messages for an agent.
func (h *AgentInboxHandler) CountUnreadInboxMessages(
	ctx context.Context,
	req *connect.Request[integrationv1.CountUnreadInboxMessagesRequest],
) (*connect.Response[integrationv1.CountUnreadInboxMessagesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.service.CountUnreadInboxMessages(
		ctx, appActor(actor), req.Msg.GetAgentId(), req.Msg.AccountId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.CountUnreadInboxMessagesResponse{
		UnreadCount: int32(count),
	}), nil
}

// GetInboxEntry returns one visible inbox item joined with mail content.
func (h *AgentInboxHandler) GetInboxEntry(
	ctx context.Context,
	req *connect.Request[integrationv1.GetInboxEntryRequest],
) (*connect.Response[integrationv1.GetInboxEntryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetInboxEntry(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	entry, err := toProtoAgentInboxEntry(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetInboxEntryResponse{Entry: entry}), nil
}

type agentInboxListRequest interface {
	GetAgentId() string
	GetAccountId() string
	GetThreadKey() string
	GetBefore() *integrationv1.InboxCursor
	GetLimit() int32
	GetUnreadOnly() bool
	GetReceivedAfter() *timestamppb.Timestamp
	GetReceivedBefore() *timestamppb.Timestamp
	GetFromContains() string
	GetSubjectContains() string
	GetQueryContains() string
}

func inboxListParamsFromProto(msg agentInboxListRequest) (
	store.ListAgentInboxMessagesParams, error,
) {
	params := store.ListAgentInboxMessagesParams{
		UnreadOnly: msg.GetUnreadOnly(),
	}
	if agentID := msg.GetAgentId(); agentID != "" {
		params.AgentID = &agentID
	}
	if accountID := msg.GetAccountId(); accountID != "" {
		params.AccountID = &accountID
	}
	if threadKey := msg.GetThreadKey(); threadKey != "" {
		params.ThreadKey = &threadKey
	}
	if from := msg.GetFromContains(); from != "" {
		params.FromContains = &from
	}
	if subject := msg.GetSubjectContains(); subject != "" {
		params.SubjectContains = &subject
	}
	if query := msg.GetQueryContains(); query != "" {
		params.QueryContains = &query
	}
	if msg.GetLimit() < 0 {
		return params, invalidArgument("limit must be between 1 and 100")
	}
	if msg.GetLimit() > 0 {
		params.Limit = int(msg.GetLimit())
	}
	if msg.GetBefore() != nil {
		before := msg.GetBefore()
		receivedAt, err := timestampFromProto(before.GetReceivedAt(), "before.receivedAt")
		if err != nil {
			return params, err
		}
		if before.GetId() == "" || receivedAt == nil {
			return params, invalidArgument("before requires id and receivedAt")
		}
		params.Before = &store.AgentInboxCursor{
			ID:         before.GetId(),
			ReceivedAt: *receivedAt,
		}
	}
	if msg.GetReceivedAfter() != nil {
		after, err := timestampFromProto(msg.GetReceivedAfter(), "receivedAfter")
		if err != nil {
			return params, err
		}
		params.ReceivedAfter = after
	}
	if msg.GetReceivedBefore() != nil {
		before, err := timestampFromProto(msg.GetReceivedBefore(), "receivedBefore")
		if err != nil {
			return params, err
		}
		params.ReceivedBefore = before
	}
	return params, nil
}

// ListInboxEntries lists visible inbox items joined with mail content.
func (h *AgentInboxHandler) ListInboxEntries(
	ctx context.Context,
	req *connect.Request[integrationv1.ListInboxEntriesRequest],
) (*connect.Response[integrationv1.ListInboxEntriesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := inboxListParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	records, cursor, err := h.service.ListInboxEntries(ctx, appActor(actor), params)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.AgentInboxEntry, 0, len(records))
	for _, rec := range records {
		entry, err := toProtoAgentInboxEntry(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, entry)
	}
	nextCursor, err := toProtoInboxCursor(cursor)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ListInboxEntriesResponse{
		Items:      items,
		NextCursor: nextCursor,
	}), nil
}

// ClaimInboxWake claims one unread inbox item for a wake run.
func (h *AgentInboxHandler) ClaimInboxWake(
	ctx context.Context,
	req *connect.Request[integrationv1.ClaimInboxWakeRequest],
) (*connect.Response[integrationv1.ClaimInboxWakeResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	claimed, err := h.service.ClaimInboxWake(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.ClaimInboxWakeResponse{Claimed: claimed}), nil
}

// ReleaseInboxWake releases a wake claim lease.
func (h *AgentInboxHandler) ReleaseInboxWake(
	ctx context.Context,
	req *connect.Request[integrationv1.ReleaseInboxWakeRequest],
) (*connect.Response[integrationv1.ReleaseInboxWakeResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	released, err := h.service.ReleaseInboxWake(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.ReleaseInboxWakeResponse{Released: released}), nil
}

// MarkInboxWoken marks a woken item read and optionally stores its topic.
func (h *AgentInboxHandler) MarkInboxWoken(
	ctx context.Context,
	req *connect.Request[integrationv1.MarkInboxWokenRequest],
) (*connect.Response[integrationv1.MarkInboxWokenResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.MarkInboxWoken(
		ctx, appActor(actor), req.Msg.GetId(), req.Msg.TopicId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	message, err := toProtoAgentInboxMessage(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.MarkInboxWokenResponse{Message: message}), nil
}

// ClaimInboxDigest claims deferred-for-digest mail items with joined content.
func (h *AgentInboxHandler) ClaimInboxDigest(
	ctx context.Context,
	req *connect.Request[integrationv1.ClaimInboxDigestRequest],
) (*connect.Response[integrationv1.ClaimInboxDigestResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	limit := 0
	if msg.Limit != nil {
		if *msg.Limit <= 0 {
			return nil, invalidArgument("limit must be positive")
		}
		limit = int(*msg.Limit)
	}
	var since *time.Time
	if msg.Since != nil {
		value, err := timestampFromProto(msg.Since, "since")
		if err != nil {
			return nil, err
		}
		since = value
	}
	records, err := h.service.ClaimInboxDigest(
		ctx, appActor(actor), msg.GetAccountId(), limit, since,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.AgentInboxEntry, 0, len(records))
	ids := make([]string, 0, len(records))
	for _, rec := range records {
		entry, err := toProtoAgentInboxEntry(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, entry)
		ids = append(ids, rec.ID)
	}
	return connect.NewResponse(&integrationv1.ClaimInboxDigestResponse{
		Ids:   ids,
		Items: items,
	}), nil
}

// CheckInboxWakeQuota returns the hourly wake quota verdict.
func (h *AgentInboxHandler) CheckInboxWakeQuota(
	ctx context.Context,
	req *connect.Request[integrationv1.CheckInboxWakeQuotaRequest],
) (*connect.Response[integrationv1.CheckInboxWakeQuotaResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	quota, err := h.service.CheckInboxWakeQuota(
		ctx, appActor(actor), req.Msg.GetAccountId(), req.Msg.From,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.CheckInboxWakeQuotaResponse{
		OverBudget:      quota.OverBudget,
		AccountCount:    quota.AccountCount,
		SenderCount:     quota.SenderCount,
		PerAccountLimit: quota.PerAccountLimit,
		PerSenderLimit:  quota.PerSenderLimit,
		WindowMs:        quota.Window.Milliseconds(),
	}), nil
}

// MarkInboxWaitConsumed records that a wait returned one inbox item.
func (h *AgentInboxHandler) MarkInboxWaitConsumed(
	ctx context.Context,
	req *connect.Request[integrationv1.MarkInboxWaitConsumedRequest],
) (*connect.Response[integrationv1.MarkInboxWaitConsumedResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	updated, err := h.service.MarkInboxWaitConsumed(
		ctx, appActor(actor), req.Msg.GetId(), req.Msg.GetOperationId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.MarkInboxWaitConsumedResponse{Updated: updated}), nil
}
