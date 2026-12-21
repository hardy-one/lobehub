package core

import "strings"

// ContactType mirrors CONTACT_TYPES in packages/types/src/contact.ts.
type ContactType string

const (
	ContactTypeUser  ContactType = "user"
	ContactTypeAgent ContactType = "agent"
)

// IsValidContactType reports whether value is one of the baseline contact
// types.
func IsValidContactType(value string) bool {
	return value == string(ContactTypeUser) || value == string(ContactTypeAgent)
}

// ContactRequestStatus mirrors CONTACT_REQUEST_STATUSES in
// packages/types/src/contact.ts.
type ContactRequestStatus string

const (
	ContactRequestStatusPending   ContactRequestStatus = "pending"
	ContactRequestStatusAccepted  ContactRequestStatus = "accepted"
	ContactRequestStatusDeclined  ContactRequestStatus = "declined"
	ContactRequestStatusCancelled ContactRequestStatus = "cancelled"
)

// IsValidContactRequestStatus reports whether value is one of the baseline
// request statuses.
func IsValidContactRequestStatus(value string) bool {
	switch ContactRequestStatus(value) {
	case ContactRequestStatusPending, ContactRequestStatusAccepted,
		ContactRequestStatusDeclined, ContactRequestStatusCancelled:
		return true
	default:
		return false
	}
}

const (
	// ContactRequestMessageMaxLength mirrors CONTACT_REQUEST_MESSAGE_MAX_LENGTH.
	ContactRequestMessageMaxLength = 200
	// ContactRemarkMaxLength mirrors CONTACT_REMARK_MAX_LENGTH.
	ContactRemarkMaxLength = 64
	// ContactTagNameMaxLength caps a tag name.
	ContactTagNameMaxLength = 64
	// ContactTagColorMaxLength caps a display color value.
	ContactTagColorMaxLength = 32
)

// NormalizeContactRemark trims a remark and validates it against the baseline
// 64 UTF-16 code unit limit. An empty optional remark normalizes to nil.
func NormalizeContactRemark(value *string) (*string, bool) {
	if value == nil {
		return nil, true
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, true
	}
	if utf16Length(trimmed) > ContactRemarkMaxLength {
		return nil, false
	}
	return &trimmed, true
}

// NormalizeContactRequestMessage trims an optional request message and
// validates the baseline 200 UTF-16 code unit limit. Blank becomes nil.
func NormalizeContactRequestMessage(value *string) (*string, bool) {
	if value == nil {
		return nil, true
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, true
	}
	if utf16Length(trimmed) > ContactRequestMessageMaxLength {
		return nil, false
	}
	return &trimmed, true
}

// NormalizeContactTagName trims and validates a tag name.
func NormalizeContactTagName(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || utf16Length(trimmed) > ContactTagNameMaxLength {
		return "", false
	}
	return trimmed, true
}

// NormalizeContactTagColor trims an optional tag color; blank becomes nil.
func NormalizeContactTagColor(value *string) (*string, bool) {
	if value == nil {
		return nil, true
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, true
	}
	if utf16Length(trimmed) > ContactTagColorMaxLength {
		return nil, false
	}
	return &trimmed, true
}

// EmojiPackScope mirrors EmojiPackScope in packages/types/src/emoji.ts.
type EmojiPackScope string

const (
	EmojiPackScopeUser      EmojiPackScope = "user"
	EmojiPackScopeWorkspace EmojiPackScope = "workspace"
)

// IsValidEmojiPackScope reports whether value is a known emoji pack scope.
func IsValidEmojiPackScope(value string) bool {
	return value == string(EmojiPackScopeUser) || value == string(EmojiPackScopeWorkspace)
}

// EmojiPackKind mirrors EmojiPackKind.
type EmojiPackKind string

const (
	EmojiPackKindFavorites EmojiPackKind = "favorites"
	EmojiPackKindPack      EmojiPackKind = "pack"
)

// IsValidEmojiPackKind reports whether value is a known emoji pack kind.
func IsValidEmojiPackKind(value string) bool {
	return value == string(EmojiPackKindFavorites) || value == string(EmojiPackKindPack)
}

// EmojiPackVisibility mirrors EmojiPackVisibility.
type EmojiPackVisibility string

const (
	EmojiPackVisibilityPrivate EmojiPackVisibility = "private"
	EmojiPackVisibilityPublic  EmojiPackVisibility = "public"
)

// IsValidEmojiPackVisibility reports whether value is a known visibility.
func IsValidEmojiPackVisibility(value string) bool {
	return value == string(EmojiPackVisibilityPrivate) || value == string(EmojiPackVisibilityPublic)
}
