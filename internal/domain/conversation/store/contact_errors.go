package store

import (
	"errors"
	"time"
)

var (
	// ErrContactNotFound marks a contact that is missing or outside caller
	// ownership/scope.
	ErrContactNotFound = errors.New("conversation/store: contact not found")
	// ErrContactAlreadyExists marks a user contact entry that already exists
	// in the scope (including during send-request checks).
	ErrContactAlreadyExists = errors.New("conversation/store: contact already exists")
	// ErrContactUserConflict matches user_contacts_user_unique /
	// user_contacts_workspace_user_unique.
	ErrContactUserConflict = errors.New("conversation/store: user contact already exists in scope")
	// ErrContactAgentConflict matches user_contacts_agent_unique /
	// user_contacts_workspace_agent_unique.
	ErrContactAgentConflict = errors.New("conversation/store: agent contact already exists in scope")
	// ErrContactRequestNotFound marks a request visible to neither party or
	// outside caller scope.
	ErrContactRequestNotFound = errors.New("conversation/store: contact request not found")
	// ErrContactRequestNotPending marks a request that already left pending.
	ErrContactRequestNotPending = errors.New("conversation/store: contact request is not pending")
	// ErrContactRequestPendingConflict matches the partial unique pending
	// request indexes.
	ErrContactRequestPendingConflict = errors.New("conversation/store: pending contact request already exists")
	// ErrContactTagNotFound marks a tag missing or owned by another user.
	ErrContactTagNotFound = errors.New("conversation/store: contact tag not found")
	// ErrContactTagNameConflict matches user_contact_tags_user_id_name_unique.
	ErrContactTagNameConflict = errors.New("conversation/store: contact tag name already exists for user")
	// ErrContactTagAssignmentConflict matches
	// user_contact_tag_assignments_tag_id_contact_id_unique.
	ErrContactTagAssignmentConflict = errors.New("conversation/store: contact tag already assigned")
	// ErrEmojiPackNotFound marks an emoji pack missing, removed or not
	// accessible in caller scope.
	ErrEmojiPackNotFound = errors.New("conversation/store: emoji pack not found")
	// ErrEmojiPackConflict matches user_emoji_packs_user_id_pack_id_unique.
	ErrEmojiPackConflict = errors.New("conversation/store: emoji pack already added")
	// ErrEmojiPackEntryNotFound marks a user_emoji_packs picker entry missing.
	ErrEmojiPackEntryNotFound = errors.New("conversation/store: user emoji pack entry not found")
	// ErrEmojiPackFavoritesProtected marks attempts to delete the implicit
	// favorites pack.
	ErrEmojiPackFavoritesProtected = errors.New("conversation/store: favorites emoji pack cannot be deleted")
	// ErrEmojiNotFound marks a custom emoji missing or outside caller scope.
	ErrEmojiNotFound = errors.New("conversation/store: custom emoji not found")
	// ErrEmojiNameConflict matches custom_emojis_pack_id_name_unique.
	ErrEmojiNameConflict = errors.New("conversation/store: custom emoji name already exists in pack")
	// ErrEmojiFileNotFound marks a files row referenced by an emoji create
	// missing, trashed or outside caller scope.
	ErrEmojiFileNotFound = errors.New("conversation/store: emoji source file not found")
	// ErrContactForbidden marks a workspace scope caller who is neither an
	// active member nor an external contact paired there, or an operation
	// denied to the caller's scope role.
	ErrContactForbidden = errors.New("conversation/store: contact operation forbidden")
	// ErrContactUserNotFound marks a user profile lookup with no matching user.
	ErrContactUserNotFound = errors.New("conversation/store: user not found")
	// ErrContactShareNotFound marks an Agent link share handle with no live
	// link share.
	ErrContactShareNotFound = errors.New("conversation/store: agent share not found")
	// ErrContactMemberConflict marks an operation that would add an existing
	// workspace member as an external contact.
	ErrContactMemberConflict = errors.New("conversation/store: already a member of this workspace")
)

func contactNotFoundError(op string, sentinel error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, sentinel},
		cause:     errorString(detail),
	}
}

func contactConflictError(op string, sentinels []error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: append([]error{ErrConflict}, sentinels...),
		cause:     errorString(detail),
	}
}
func contactForbiddenError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindPermission,
		Sentinels: []error{ErrPermissionDenied, ErrContactForbidden},
		cause:     errorString(detail),
	}
}

func contactMemberConflictError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{ErrConflict, ErrContactAlreadyExists, ErrContactMemberConflict},
		cause:     errorString(detail),
	}
}
func contactStateError(op string, sentinel error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{sentinel},
		cause:     errorString(detail),
	}
}

func contactConflictSentinels(constraint string) []error {
	switch constraint {
	case "user_contacts_user_unique", "user_contacts_workspace_user_unique":
		return []error{ErrContactUserConflict}
	case "user_contacts_agent_unique", "user_contacts_workspace_agent_unique":
		return []error{ErrContactAgentConflict}
	case "user_contact_requests_pending_unique", "user_contact_requests_workspace_pending_unique":
		return []error{ErrContactRequestPendingConflict}
	case "user_contact_tags_user_id_name_unique":
		return []error{ErrContactTagNameConflict}
	case "user_contact_tag_assignments_tag_id_contact_id_unique":
		return []error{ErrContactTagAssignmentConflict}
	case "user_emoji_packs_user_id_pack_id_unique":
		return []error{ErrEmojiPackConflict}
	case "custom_emojis_pack_id_name_unique":
		return []error{ErrEmojiNameConflict}
	default:
		return nil
	}
}

// nowTime is a small helper for stores that accept an injectable clock.
func nowTime(clock func() time.Time) time.Time {
	if clock == nil {
		return time.Now()
	}
	return clock()
}
