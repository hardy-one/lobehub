package core

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Notification validation limits mirror the baseline notification router.
const (
	// NotificationDefaultPageSize mirrors the list limit default (20).
	NotificationDefaultPageSize = 20
	// NotificationMaxPageSize mirrors the list limit max (50).
	NotificationMaxPageSize = 50
	// NotificationMaxMarkReadIDs mirrors MAX_MARK_AS_READ_IDS (100).
	NotificationMaxMarkReadIDs = 100
	// NotificationMaxCategoryLength mirrors the category zod max(64).
	NotificationMaxCategoryLength = 64

	// NotificationChannelInbox mirrors the inbox delivery channel.
	NotificationChannelInbox = "inbox"
	// NotificationChannelEmail mirrors the email delivery channel.
	NotificationChannelEmail = "email"
	// NotificationChannelPush mirrors the push delivery channel.
	NotificationChannelPush = "push"
	// NotificationChannelIM mirrors the im delivery channel.
	NotificationChannelIM = "im"

	// NotificationStatusPending mirrors the pending delivery status.
	NotificationStatusPending = "pending"
	// NotificationStatusSent mirrors the sent delivery status.
	NotificationStatusSent = "sent"
	// NotificationStatusDelivered mirrors the delivered delivery status.
	NotificationStatusDelivered = "delivered"
	// NotificationStatusFailed mirrors the failed delivery status.
	NotificationStatusFailed = "failed"
)

// Sentinel validation errors for notifications and deliveries.
var (
	ErrNotificationIDInvalid         = errors.New("notification id must be a valid uuid")
	ErrNotificationCategoryRequired  = errors.New("notification category is required")
	ErrNotificationCategoryTooLong   = errors.New("notification category is too long")
	ErrNotificationCategoryNUL       = errors.New("notification category must not contain NUL characters")
	ErrNotificationLimitInvalid      = errors.New("notification limit must be between 1 and 50")
	ErrNotificationIDsInvalid        = errors.New("notification ids must contain 1 to 100 valid uuids")
	ErrNotificationTypeRequired      = errors.New("notification type is required")
	ErrNotificationTitleRequired     = errors.New("notification title is required")
	ErrNotificationContentRequired   = errors.New("notification content is required")
	ErrNotificationChannelInvalid    = errors.New("notification delivery channel is invalid")
	ErrNotificationStatusInvalid     = errors.New("notification delivery status is invalid")
	ErrNotificationDeliveryIDInvalid = errors.New("notification delivery id must be a valid uuid")
)

// ValidateNotificationUUID requires a canonical PostgreSQL uuid value.
func ValidateNotificationUUID(value string) error {
	if _, err := uuid.Parse(value); err != nil {
		return ErrNotificationIDInvalid
	}
	return nil
}

// ValidateNotificationCategory mirrors categorySchema: at most 64 characters
// and no NUL bytes. Empty categories are accepted by list filtering but
// rejected on create.
func ValidateNotificationCategory(category string) error {
	if strings.ContainsRune(category, '\x00') {
		return ErrNotificationCategoryNUL
	}
	if utf8.RuneCountInString(category) > NotificationMaxCategoryLength {
		return ErrNotificationCategoryTooLong
	}
	return nil
}

// ValidateNotificationCreateCategory additionally requires a non-empty
// category when creating a notification.
func ValidateNotificationCreateCategory(category string) error {
	if category == "" {
		return ErrNotificationCategoryRequired
	}
	return ValidateNotificationCategory(category)
}

// ValidateNotificationCreate validates the required fields of a new
// notification. Dedupe keys, metadata, context and action URLs remain
// optional.
func ValidateNotificationCreate(category, notificationType, title, content string) error {
	if err := ValidateNotificationCreateCategory(category); err != nil {
		return err
	}
	if strings.TrimSpace(notificationType) == "" {
		return ErrNotificationTypeRequired
	}
	if strings.TrimSpace(title) == "" {
		return ErrNotificationTitleRequired
	}
	if strings.TrimSpace(content) == "" {
		return ErrNotificationContentRequired
	}
	return nil
}

// ValidateNotificationLimit normalizes an explicit limit: 0 (omitted) selects
// the default 20, while 1..50 is accepted and anything else rejected.
func ValidateNotificationLimit(limit int) (int, error) {
	if limit == 0 {
		return NotificationDefaultPageSize, nil
	}
	if limit < 1 || limit > NotificationMaxPageSize {
		return 0, ErrNotificationLimitInvalid
	}
	return limit, nil
}

// ValidateNotificationIDList mirrors markAsRead zod: 1..100 uuid ids.
func ValidateNotificationIDList(ids []string) error {
	if len(ids) < 1 || len(ids) > NotificationMaxMarkReadIDs {
		return ErrNotificationIDsInvalid
	}
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return ErrNotificationIDsInvalid
		}
	}
	return nil
}

// IsValidNotificationChannel reports whether channel is one of the baseline
// delivery channels.
func IsValidNotificationChannel(channel string) bool {
	switch channel {
	case NotificationChannelInbox, NotificationChannelEmail,
		NotificationChannelPush, NotificationChannelIM:
		return true
	default:
		return false
	}
}

// IsValidNotificationStatus reports whether status is one of the baseline
// delivery statuses.
func IsValidNotificationStatus(status string) bool {
	switch status {
	case NotificationStatusPending, NotificationStatusSent,
		NotificationStatusDelivered, NotificationStatusFailed:
		return true
	default:
		return false
	}
}

// ValidateNotificationDeliveryCreate validates a delivery insert.
func ValidateNotificationDeliveryCreate(notificationID, channel, status string) error {
	if err := ValidateNotificationUUID(notificationID); err != nil {
		return err
	}
	if !IsValidNotificationChannel(channel) {
		return ErrNotificationChannelInvalid
	}
	if !IsValidNotificationStatus(status) {
		return ErrNotificationStatusInvalid
	}
	return nil
}

// ValidateNotificationDeliveryUpdate validates a delivery status update.
func ValidateNotificationDeliveryUpdate(id, status string) error {
	if err := ValidateNotificationUUID(id); err != nil {
		return err
	}
	if !IsValidNotificationStatus(status) {
		return ErrNotificationStatusInvalid
	}
	return nil
}
