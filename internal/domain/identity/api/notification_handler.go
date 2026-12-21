package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

// NotificationHandler adapts the NotificationService ConnectRPCs to the app
// layer. Actor and workspace scope come solely from kernel.ActorContext.
type NotificationHandler struct {
	service *app.NotificationService
}

var _ identityv1connect.NotificationServiceHandler = (*NotificationHandler)(nil)

// NewNotificationHandler builds a handler over the PostgreSQL pool.
func NewNotificationHandler(
	db *sql.DB,
	opts ...app.NotificationServiceOption,
) *NotificationHandler {
	return NewNotificationHandlerWithService(app.NewNotificationService(db, opts...))
}

// NewNotificationHandlerWithService builds a handler over an existing service.
func NewNotificationHandlerWithService(service *app.NotificationService) *NotificationHandler {
	return &NotificationHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *NotificationHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewNotificationServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *NotificationHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// ListNotifications lists active notifications in caller scope.
func (h *NotificationHandler) ListNotifications(
	ctx context.Context,
	req *connect.Request[identityv1.ListNotificationsRequest],
) (*connect.Response[identityv1.ListNotificationsResponse], error) {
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
	var limit *int
	if msg.Limit != nil {
		value := int(*msg.Limit)
		limit = &value
	}
	records, err := h.service.ListNotifications(ctx, notificationActorFromKernel(actor),
		app.ListNotificationsInput{
			Category:   copyStringPointer(msg.Category),
			Cursor:     copyStringPointer(msg.Cursor),
			IsRead:     copyBoolPointer(msg.IsRead),
			Limit:      limit,
			UnreadOnly: msg.GetUnreadOnly(),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.Notification, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoNotification(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListNotificationsResponse{Items: items}), nil
}

// GetNotificationNavigationCounts returns per-category active counts.
func (h *NotificationHandler) GetNotificationNavigationCounts(
	ctx context.Context,
	req *connect.Request[identityv1.GetNotificationNavigationCountsRequest],
) (*connect.Response[identityv1.GetNotificationNavigationCountsResponse], error) {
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
	counts, err := h.service.GetNotificationNavigationCounts(
		ctx, notificationActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.NotificationCategoryCount, 0, len(counts))
	for _, count := range counts {
		items = append(items, toProtoNotificationCategoryCount(count))
	}
	return connect.NewResponse(&identityv1.GetNotificationNavigationCountsResponse{
		Items: items,
	}), nil
}

// GetNotificationUnreadCount returns the active unread count.
func (h *NotificationHandler) GetNotificationUnreadCount(
	ctx context.Context,
	req *connect.Request[identityv1.GetNotificationUnreadCountRequest],
) (*connect.Response[identityv1.GetNotificationUnreadCountResponse], error) {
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
	count, err := h.service.GetNotificationUnreadCount(ctx, notificationActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.GetNotificationUnreadCountResponse{
		UnreadCount: count,
	}), nil
}

// MarkNotificationsAsRead marks up to 100 visible notifications as read.
func (h *NotificationHandler) MarkNotificationsAsRead(
	ctx context.Context,
	req *connect.Request[identityv1.MarkNotificationsAsReadRequest],
) (*connect.Response[identityv1.MarkNotificationsAsReadResponse], error) {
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
	updated, err := h.service.MarkNotificationsAsRead(
		ctx, notificationActorFromKernel(actor), append([]string{}, req.Msg.GetIds()...))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.MarkNotificationsAsReadResponse{Updated: updated}), nil
}

// MarkAllNotificationsAsRead marks every active unread notification as read.
func (h *NotificationHandler) MarkAllNotificationsAsRead(
	ctx context.Context,
	req *connect.Request[identityv1.MarkAllNotificationsAsReadRequest],
) (*connect.Response[identityv1.MarkAllNotificationsAsReadResponse], error) {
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
	updated, err := h.service.MarkAllNotificationsAsRead(
		ctx, notificationActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.MarkAllNotificationsAsReadResponse{
		Updated: updated,
	}), nil
}

// ArchiveNotification archives one visible notification.
func (h *NotificationHandler) ArchiveNotification(
	ctx context.Context,
	req *connect.Request[identityv1.ArchiveNotificationRequest],
) (*connect.Response[identityv1.ArchiveNotificationResponse], error) {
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
	archived, err := h.service.ArchiveNotification(
		ctx, notificationActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.ArchiveNotificationResponse{Archived: archived}), nil
}

// ArchiveAllNotifications archives every active notification in scope.
func (h *NotificationHandler) ArchiveAllNotifications(
	ctx context.Context,
	req *connect.Request[identityv1.ArchiveAllNotificationsRequest],
) (*connect.Response[identityv1.ArchiveAllNotificationsResponse], error) {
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
	updated, err := h.service.ArchiveAllNotifications(
		ctx, notificationActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.ArchiveAllNotificationsResponse{
		Updated: updated,
	}), nil
}

// CreateNotification inserts one notification in caller scope.
func (h *NotificationHandler) CreateNotification(
	ctx context.Context,
	req *connect.Request[identityv1.CreateNotificationRequest],
) (*connect.Response[identityv1.CreateNotificationResponse], error) {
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
	rec, created, err := h.service.CreateNotification(ctx, notificationActorFromKernel(actor),
		app.CreateNotificationInput{
			Category:  msg.GetCategory(),
			Type:      msg.GetType(),
			Title:     msg.GetTitle(),
			Content:   msg.GetContent(),
			Context:   copyStringPointer(msg.Context),
			Metadata:  fromProtoStruct(msg.Metadata),
			DedupeKey: copyStringPointer(msg.DedupeKey),
			ActionURL: copyStringPointer(msg.ActionUrl),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	response := &identityv1.CreateNotificationResponse{Created: created}
	if rec != nil {
		mapped, mapErr := toProtoNotification(*rec)
		if mapErr != nil {
			return nil, internalError()
		}
		response.Notification = mapped
	}
	return connect.NewResponse(response), nil
}

// DeleteNotification hard-deletes one visible notification.
func (h *NotificationHandler) DeleteNotification(
	ctx context.Context,
	req *connect.Request[identityv1.DeleteNotificationRequest],
) (*connect.Response[identityv1.DeleteNotificationResponse], error) {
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
	deleted, err := h.service.DeleteNotification(
		ctx, notificationActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteNotificationResponse{Deleted: deleted}), nil
}

// CreateNotificationDelivery creates one delivery for a visible notification.
func (h *NotificationHandler) CreateNotificationDelivery(
	ctx context.Context,
	req *connect.Request[identityv1.CreateNotificationDeliveryRequest],
) (*connect.Response[identityv1.CreateNotificationDeliveryResponse], error) {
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
	sentAt, err := authProtoTimestampValue(msg.SentAt, "sentAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateNotificationDelivery(ctx, notificationActorFromKernel(actor),
		app.CreateNotificationDeliveryInput{
			NotificationID:    msg.GetNotificationId(),
			Channel:           msg.GetChannel(),
			Status:            msg.GetStatus(),
			ProviderMessageID: copyStringPointer(msg.ProviderMessageId),
			FailedReason:      copyStringPointer(msg.FailedReason),
			SentAt:            sentAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoNotificationDelivery(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateNotificationDeliveryResponse{
		Delivery: mapped,
	}), nil
}

// UpdateNotificationDeliveryStatus updates one delivery's lifecycle fields.
func (h *NotificationHandler) UpdateNotificationDeliveryStatus(
	ctx context.Context,
	req *connect.Request[identityv1.UpdateNotificationDeliveryStatusRequest],
) (*connect.Response[identityv1.UpdateNotificationDeliveryStatusResponse], error) {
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
	sentAt, err := notificationDeliveryTimestampPatchFromProto(msg.SentAt, "sentAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateNotificationDeliveryStatus(
		ctx, notificationActorFromKernel(actor),
		app.UpdateNotificationDeliveryStatusInput{
			ID:                msg.GetId(),
			Status:            msg.GetStatus(),
			ProviderMessageID: notificationDeliveryStringPatchFromProto(msg.ProviderMessageId),
			FailedReason:      notificationDeliveryStringPatchFromProto(msg.FailedReason),
			SentAt:            sentAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoNotificationDelivery(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateNotificationDeliveryStatusResponse{
		Delivery: mapped,
	}), nil
}

// ListNotificationDeliveries lists deliveries of one visible notification.
func (h *NotificationHandler) ListNotificationDeliveries(
	ctx context.Context,
	req *connect.Request[identityv1.ListNotificationDeliveriesRequest],
) (*connect.Response[identityv1.ListNotificationDeliveriesResponse], error) {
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
	records, err := h.service.ListNotificationDeliveries(
		ctx, notificationActorFromKernel(actor), req.Msg.GetNotificationId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.NotificationDelivery, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoNotificationDelivery(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListNotificationDeliveriesResponse{
		Items: items,
	}), nil
}
