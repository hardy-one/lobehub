package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ContactRepository is the persistence port consumed by ContactService for
// contacts, requests and tags. The PostgreSQL implementation is
// store.ContactStore; tests may substitute fakes.
type ContactRepository interface {
	CreateContact(ctx context.Context, input store.CreateContactInput) (*store.ContactRecord, error)
	FindContact(ctx context.Context, contactID string) (*store.ContactRecord, error)
	QueryContacts(ctx context.Context, params store.QueryContactsParams) (store.QueryContactsResult, error)
	UpdateContact(ctx context.Context, contactID string, patch store.ContactUpdate) (*store.ContactRecord, error)
	DeleteContact(ctx context.Context, contactID string) (int64, error)

	ScopeRole(ctx context.Context) (string, string, error)
	ListAddressBook(ctx context.Context) ([]*store.AddressBookItemRecord, error)
	SearchContacts(ctx context.Context, query string) ([]*store.ContactSearchResultRecord, error)
	ContactRelation(ctx context.Context, userID string) (string, error)
	ListPeople(ctx context.Context, limit int, query *string) (store.ListPeopleResult, error)
	ContactProfile(ctx context.Context, userID string) (*store.ContactProfileRecord, error)
	ResolveAgentShare(ctx context.Context, share string) (*store.ContactAgentProfileRecord, string, error)
	ListExternalWorkspaces(ctx context.Context) ([]*store.ContactWorkspaceRecord, error)
	OpenToExternal(ctx context.Context, externalUserID string) error
	RemoveExternal(ctx context.Context, externalUserID string) error

	SendContactRequest(ctx context.Context, input store.SendContactRequestInput) (*store.ContactRequestRecord, error)
	FindContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error)
	QueryContactRequests(ctx context.Context, params store.QueryContactRequestsParams) (store.QueryContactRequestsResult, error)
	AcceptContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error)
	DeclineContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error)
	CancelContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error)

	CreateContactTag(ctx context.Context, input store.CreateContactTagInput) (*store.ContactTagRecord, error)
	FindContactTag(ctx context.Context, tagID string) (*store.ContactTagRecord, error)
	QueryContactTags(ctx context.Context, current, pageSize int) ([]*store.ContactTagRecord, int64, error)
	UpdateContactTag(ctx context.Context, tagID string, patch store.ContactTagUpdate) (*store.ContactTagRecord, error)
	DeleteContactTag(ctx context.Context, tagID string) (int64, error)
	AssignContactTag(ctx context.Context, tagID, contactID string) (*store.ContactTagAssignmentRecord, error)
	UnassignContactTag(ctx context.Context, tagID, contactID string) (int64, error)
	ListTagsForContact(ctx context.Context, contactID string) ([]*store.ContactTagRecord, error)
	ListTagContacts(ctx context.Context, tagID string, current, pageSize int) (store.QueryContactsResult, error)
}

// EmojiPackRepository is the persistence port consumed by EmojiPackService.
// The PostgreSQL implementation is store.EmojiPackStore.
type EmojiPackRepository interface {
	ListEmojiPacks(ctx context.Context, params store.ListEmojiPacksParams) (store.ListEmojiPacksResult, error)
	GetEmojiPack(ctx context.Context, packID string) (*store.EmojiPackDetail, error)
	GetEmojiPackPage(ctx context.Context, packID string, current, pageSize int) (*store.EmojiPackDetail, error)
	AddUserEmojiPack(ctx context.Context, input store.AddUserEmojiPackInput) (*store.UserEmojiPackRecord, error)
	UpdateUserEmojiPack(ctx context.Context, packID string, sortOrder int) (*store.UserEmojiPackRecord, error)
	RemoveUserEmojiPack(ctx context.Context, packID string) (int64, error)

	CreateEmojiPack(ctx context.Context, title string) (*store.EmojiPackRecord, error)
	RenameEmojiPack(ctx context.Context, packID, title string) (*store.EmojiPackRecord, error)
	DeleteEmojiPack(ctx context.Context, packID string) (int64, error)
	UpdateEmojiPackVisibility(ctx context.Context, packID, visibility string) (*store.EmojiPackRecord, error)
	ListAccessibleEmojiPacks(ctx context.Context, params store.ListAccessibleEmojiPacksParams) (store.ListAccessibleEmojiPacksResult, error)
	CreateCustomEmoji(ctx context.Context, input store.CreateCustomEmojiInput) (*store.CreateCustomEmojiResult, error)
	UpdateCustomEmoji(ctx context.Context, input store.UpdateCustomEmojiInput) (*store.CustomEmojiRecord, error)
	DeleteCustomEmoji(ctx context.Context, emojiID string) (int64, error)
	SaveCustomEmoji(ctx context.Context, emojiID string) (*store.CreateCustomEmojiResult, error)
	ListFavoriteEmojis(ctx context.Context) ([]*store.CustomEmojiRecord, error)
	ResolveCustomEmojis(ctx context.Context, ids []string) ([]*store.CustomEmojiRecord, error)
}
