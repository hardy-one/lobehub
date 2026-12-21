package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ChannelRepository is the persistence port consumed by ChannelService. The
// PostgreSQL implementation is store.ChannelStore; tests may substitute fakes.
type ChannelRepository interface {
	Create(ctx context.Context, input store.CreateChannelInput) (*store.ChannelRecord, error)
	FindByID(ctx context.Context, channelID string) (*store.ChannelRecord, error)
	Query(ctx context.Context, params store.QueryChannelsParams) (store.QueryChannelsResult, error)
	Update(ctx context.Context, channelID string, patch store.ChannelUpdate) (*store.ChannelRecord, error)
	SoftDelete(ctx context.Context, channelID string) (int64, error)
	Restore(ctx context.Context, channelID string) (*store.ChannelRecord, error)
	Purge(ctx context.Context, channelID string) (int64, error)

	AddMember(ctx context.Context, input store.AddChannelMemberInput) (*store.ChannelMemberRecord, error)
	FindMember(ctx context.Context, channelID, memberID string) (*store.ChannelMemberRecord, error)
	QueryMembers(ctx context.Context, params store.QueryChannelMembersParams) (store.QueryChannelMembersResult, error)
	UpdateMember(ctx context.Context, channelID, memberID string, patch store.ChannelMemberUpdate) (*store.ChannelMemberRecord, error)
	RemoveMember(ctx context.Context, channelID, memberID string) (int64, error)

	CreateMessage(ctx context.Context, channelID string, input store.CreateChannelMessageInput) (*store.ChannelMessageRecord, error)
	FindMessage(ctx context.Context, channelID, messageID string) (*store.ChannelMessageRecord, error)
	QueryMessages(ctx context.Context, params store.QueryChannelMessagesParams) (store.QueryChannelMessagesResult, error)
	UpdateMessage(ctx context.Context, channelID, messageID string, patch store.ChannelMessageUpdate) (*store.ChannelMessageRecord, error)
	DeleteMessage(ctx context.Context, channelID, messageID string) (int64, error)

	CreateThread(ctx context.Context, channelID string, input store.CreateChannelThreadInput) (*store.ChannelThreadRecord, error)
	FindThread(ctx context.Context, channelID, threadID string) (*store.ChannelThreadRecord, error)
	QueryThreads(ctx context.Context, params store.QueryChannelThreadsParams) (store.QueryChannelThreadsResult, error)
	UpdateThread(ctx context.Context, channelID, threadID string, patch store.ChannelThreadUpdate) (*store.ChannelThreadRecord, error)
	SoftDeleteThread(ctx context.Context, channelID, threadID string) (int64, error)

	AddReaction(ctx context.Context, channelID, messageID, emoji string) (*store.ChannelReactionRecord, error)
	RemoveReaction(ctx context.Context, channelID, messageID, emoji string) (int64, error)
	QueryReactions(ctx context.Context, channelID, messageID string) ([]*store.ChannelReactionRecord, error)

	PinMessage(ctx context.Context, channelID, messageID string) (*store.ChannelPinRecord, error)
	UnpinMessage(ctx context.Context, channelID, messageID string) (int64, error)
	QueryPins(ctx context.Context, channelID string) ([]*store.ChannelPinRecord, error)

	FavoriteChannelMessage(ctx context.Context, channelID, messageID string) (*store.ChannelFavoriteRecord, error)
	DeleteFavorite(ctx context.Context, favoriteID string) (int64, error)
	QueryFavorites(ctx context.Context, params store.QueryChannelFavoritesParams) (store.QueryChannelFavoritesResult, error)
}
