package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// NotificationActor is the verified caller derived from kernel.ActorContext.
type NotificationActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// NotificationServiceOption configures a NotificationService.
type NotificationServiceOption func(*NotificationService)

// WithNotificationClock overrides the service clock.
func WithNotificationClock(now func() time.Time) NotificationServiceOption {
	return func(s *NotificationService) {
		if now != nil {
			s.now = now
		}
	}
}

// NotificationService owns notification/delivery validation, actor and
// workspace scope checks, and safe persistence error mapping.
type NotificationService struct {
	db  *sql.DB
	now func() time.Time
}

// NewNotificationService creates the service over db.
func NewNotificationService(db *sql.DB, opts ...NotificationServiceOption) *NotificationService {
	s := &NotificationService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *NotificationService) storeFor(actor NotificationActor) *store.NotificationStore {
	var workspaceID *string
	if actor.WorkspaceID != "" {
		workspaceID = &actor.WorkspaceID
	}
	now := time.Now
	if s != nil && s.now != nil {
		now = s.now
	}
	return store.NewNotificationStore(s.db, store.NotificationStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceID,
		Clock:       now,
	})
}

func (s *NotificationService) authorizeActor(
	ctx context.Context,
	actor NotificationActor,
) (NotificationActor, error) {
	userID, workspaceID, err := normalizeDataActor(actor.UserID, actor.WorkspaceID, actor.PrincipalType)
	if err != nil {
		return NotificationActor{}, err
	}
	normalized := NotificationActor{
		UserID:        userID,
		WorkspaceID:   workspaceID,
		PrincipalType: actor.PrincipalType,
	}
	if err := requireActiveWorkspaceMembership(ctx, s.db, userID, workspaceID); err != nil {
		return NotificationActor{}, err
	}
	return normalized, nil
}

func notificationValidationError(err error) error {
	if err == nil {
		return nil
	}
	return badRequest(err.Error())
}

// ListNotificationsInput carries the baseline notification.list filters.
type ListNotificationsInput struct {
	Category   *string
	Cursor     *string
	IsRead     *bool
	Limit      *int
	UnreadOnly bool
}

// CreateNotificationInput carries one notification row.
type CreateNotificationInput struct {
	Category  string
	Type      string
	Title     string
	Content   string
	Context   *string
	Metadata  map[string]any
	DedupeKey *string
	ActionURL *string
}

// CreateNotificationDeliveryInput carries one delivery row.
type CreateNotificationDeliveryInput struct {
	NotificationID    string
	Channel           string
	Status            string
	ProviderMessageID *string
	FailedReason      *string
	SentAt            *time.Time
}

// UpdateNotificationDeliveryStatusInput patches one delivery status.
type UpdateNotificationDeliveryStatusInput struct {
	ID                string
	Status            string
	ProviderMessageID store.Optional[*string]
	FailedReason      store.Optional[*string]
	SentAt            store.Optional[*time.Time]
}

// ListNotifications lists active notifications in caller scope.
func (s *NotificationService) ListNotifications(
	ctx context.Context,
	actor NotificationActor,
	input ListNotificationsInput,
) ([]store.NotificationRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if input.Category != nil {
		if err := core.ValidateNotificationCategory(*input.Category); err != nil {
			return nil, notificationValidationError(err)
		}
	}
	if input.Cursor != nil {
		if err := core.ValidateNotificationUUID(*input.Cursor); err != nil {
			return nil, notificationValidationError(err)
		}
	}
	limit := 0
	if input.Limit != nil {
		if *input.Limit < 1 || *input.Limit > core.NotificationMaxPageSize {
			return nil, badRequest("limit must be between 1 and 50")
		}
		limit = *input.Limit
	}
	records, err := s.storeFor(normalized).List(ctx, store.NotificationListOptions{
		Category:   input.Category,
		Cursor:     input.Cursor,
		IsRead:     input.IsRead,
		Limit:      limit,
		UnreadOnly: input.UnreadOnly,
	})
	if err != nil {
		return nil, mapIdentityDataStoreError("list notifications", err)
	}
	return records, nil
}

// GetNotificationNavigationCounts returns per-category active counts.
func (s *NotificationService) GetNotificationNavigationCounts(
	ctx context.Context,
	actor NotificationActor,
) ([]store.NotificationCategoryCount, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	counts, err := s.storeFor(normalized).GetNavigationCounts(ctx)
	if err != nil {
		return nil, mapIdentityDataStoreError("get notification navigation counts", err)
	}
	return counts, nil
}

// GetNotificationUnreadCount returns the active unread total.
func (s *NotificationService) GetNotificationUnreadCount(
	ctx context.Context,
	actor NotificationActor,
) (int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return 0, err
	}
	count, err := s.storeFor(normalized).GetUnreadCount(ctx)
	if err != nil {
		return 0, mapIdentityDataStoreError("get notification unread count", err)
	}
	return count, nil
}

// MarkNotificationsAsRead marks up to 100 visible notifications as read.
func (s *NotificationService) MarkNotificationsAsRead(
	ctx context.Context,
	actor NotificationActor,
	ids []string,
) (int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return 0, err
	}
	if err := core.ValidateNotificationIDList(ids); err != nil {
		return 0, notificationValidationError(err)
	}
	updated, err := s.storeFor(normalized).MarkAsRead(ctx, ids)
	if err != nil {
		return 0, mapIdentityDataStoreError("mark notifications read", err)
	}
	return updated, nil
}

// MarkAllNotificationsAsRead marks every active unread row as read.
func (s *NotificationService) MarkAllNotificationsAsRead(
	ctx context.Context,
	actor NotificationActor,
) (int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return 0, err
	}
	updated, err := s.storeFor(normalized).MarkAllAsRead(ctx)
	if err != nil {
		return 0, mapIdentityDataStoreError("mark all notifications read", err)
	}
	return updated, nil
}

// ArchiveNotification archives one visible notification.
func (s *NotificationService) ArchiveNotification(
	ctx context.Context,
	actor NotificationActor,
	id string,
) (bool, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return false, err
	}
	if err := core.ValidateNotificationUUID(id); err != nil {
		return false, notificationValidationError(err)
	}
	archived, err := s.storeFor(normalized).Archive(ctx, id)
	if err != nil {
		return false, mapIdentityDataStoreError("archive notification", err)
	}
	return archived, nil
}

// ArchiveAllNotifications archives every active notification in scope.
func (s *NotificationService) ArchiveAllNotifications(
	ctx context.Context,
	actor NotificationActor,
) (int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return 0, err
	}
	updated, err := s.storeFor(normalized).ArchiveAll(ctx)
	if err != nil {
		return 0, mapIdentityDataStoreError("archive all notifications", err)
	}
	return updated, nil
}

// CreateNotification inserts one notification. A duplicate dedupe key returns
// (nil, false, nil).
func (s *NotificationService) CreateNotification(
	ctx context.Context,
	actor NotificationActor,
	input CreateNotificationInput,
) (*store.NotificationRecord, bool, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, false, err
	}
	if err := core.ValidateNotificationCreate(input.Category, input.Type, input.Title, input.Content); err != nil {
		return nil, false, notificationValidationError(err)
	}
	rec, created, err := s.storeFor(normalized).Create(ctx, store.NotificationCreateParams{
		Category:  input.Category,
		Type:      input.Type,
		Title:     input.Title,
		Content:   input.Content,
		Context:   input.Context,
		Metadata:  cloneJSONMap(input.Metadata),
		DedupeKey: input.DedupeKey,
		ActionURL: input.ActionURL,
	})
	if err != nil {
		return nil, false, mapIdentityDataStoreError("create notification", err)
	}
	return rec, created, nil
}

// DeleteNotification hard-deletes one visible notification.
func (s *NotificationService) DeleteNotification(
	ctx context.Context,
	actor NotificationActor,
	id string,
) (bool, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return false, err
	}
	if err := core.ValidateNotificationUUID(id); err != nil {
		return false, notificationValidationError(err)
	}
	deleted, err := s.storeFor(normalized).Delete(ctx, id)
	if err != nil {
		return false, mapIdentityDataStoreError("delete notification", err)
	}
	return deleted, nil
}

// CreateNotificationDelivery inserts one delivery for a visible notification.
func (s *NotificationService) CreateNotificationDelivery(
	ctx context.Context,
	actor NotificationActor,
	input CreateNotificationDeliveryInput,
) (*store.NotificationDeliveryRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateNotificationDeliveryCreate(
		input.NotificationID, input.Channel, input.Status); err != nil {
		return nil, notificationValidationError(err)
	}
	rec, err := s.storeFor(normalized).CreateDelivery(ctx, store.NotificationDeliveryCreateParams{
		NotificationID:    input.NotificationID,
		Channel:           input.Channel,
		Status:            input.Status,
		ProviderMessageID: input.ProviderMessageID,
		FailedReason:      input.FailedReason,
		SentAt:            input.SentAt,
	})
	if err != nil {
		if errors.Is(err, store.ErrDataNotFound) {
			return nil, notFoundMessage("notification not found")
		}
		return nil, mapIdentityDataStoreError("create notification delivery", err)
	}
	return rec, nil
}

// UpdateNotificationDeliveryStatus updates one row's lifecycle fields.
func (s *NotificationService) UpdateNotificationDeliveryStatus(
	ctx context.Context,
	actor NotificationActor,
	input UpdateNotificationDeliveryStatusInput,
) (*store.NotificationDeliveryRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateNotificationDeliveryUpdate(input.ID, input.Status); err != nil {
		return nil, notificationValidationError(err)
	}
	rec, err := s.storeFor(normalized).UpdateDeliveryStatus(ctx, input.ID, input.Status,
		store.NotificationDeliveryStatusUpdate{
			ProviderMessageID: input.ProviderMessageID,
			FailedReason:      input.FailedReason,
			SentAt:            input.SentAt,
		})
	if err != nil {
		if errors.Is(err, store.ErrDataNotFound) {
			return nil, notFoundMessage("notification delivery not found")
		}
		return nil, mapIdentityDataStoreError("update notification delivery status", err)
	}
	return rec, nil
}

// ListNotificationDeliveries lists deliveries of one visible notification.
func (s *NotificationService) ListNotificationDeliveries(
	ctx context.Context,
	actor NotificationActor,
	notificationID string,
) ([]store.NotificationDeliveryRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateNotificationUUID(notificationID); err != nil {
		return nil, notificationValidationError(err)
	}
	records, err := s.storeFor(normalized).ListDeliveries(ctx, notificationID)
	if err != nil {
		if errors.Is(err, store.ErrDataNotFound) {
			return nil, notFoundMessage("notification not found")
		}
		return nil, mapIdentityDataStoreError("list notification deliveries", err)
	}
	return records, nil
}
