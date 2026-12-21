package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ChannelService orchestrates the conversation Channel aggregate operations
// over the ChannelRepository port. The PostgreSQL store enforces scope,
// membership/role permissions and schema constraints; this layer owns the
// service entry points and input preparation shared by API callers.
type ChannelService struct {
	repo ChannelRepository
}

// NewChannelService builds a service over the injected repository port.
func NewChannelService(repo ChannelRepository) *ChannelService {
	return &ChannelService{repo: repo}
}

func (s *ChannelService) repository() (ChannelRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *ChannelService) CreateChannel(ctx context.Context, input store.CreateChannelInput) (*store.ChannelRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Create(ctx, input)
}

func (s *ChannelService) FindChannel(ctx context.Context, channelID string) (*store.ChannelRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindByID(ctx, channelID)
}

func (s *ChannelService) QueryChannels(ctx context.Context, params store.QueryChannelsParams) (store.QueryChannelsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelsResult{}, err
	}
	return repo.Query(ctx, params)
}

func (s *ChannelService) UpdateChannel(ctx context.Context, channelID string, patch store.ChannelUpdate) (*store.ChannelRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Update(ctx, channelID, patch)
}

func (s *ChannelService) SoftDeleteChannel(ctx context.Context, channelID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.SoftDelete(ctx, channelID)
}

func (s *ChannelService) RestoreChannel(ctx context.Context, channelID string) (*store.ChannelRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Restore(ctx, channelID)
}

func (s *ChannelService) PurgeChannel(ctx context.Context, channelID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.Purge(ctx, channelID)
}

func (s *ChannelService) AddMember(ctx context.Context, input store.AddChannelMemberInput) (*store.ChannelMemberRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AddMember(ctx, input)
}

func (s *ChannelService) FindMember(ctx context.Context, channelID, memberID string) (*store.ChannelMemberRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindMember(ctx, channelID, memberID)
}

func (s *ChannelService) QueryMembers(ctx context.Context, params store.QueryChannelMembersParams) (store.QueryChannelMembersResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelMembersResult{}, err
	}
	return repo.QueryMembers(ctx, params)
}

func (s *ChannelService) UpdateMember(ctx context.Context, channelID, memberID string, patch store.ChannelMemberUpdate) (*store.ChannelMemberRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateMember(ctx, channelID, memberID, patch)
}

func (s *ChannelService) RemoveMember(ctx context.Context, channelID, memberID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.RemoveMember(ctx, channelID, memberID)
}

func (s *ChannelService) CreateMessage(ctx context.Context, channelID string, input store.CreateChannelMessageInput) (*store.ChannelMessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateMessage(ctx, channelID, input)
}

func (s *ChannelService) FindMessage(ctx context.Context, channelID, messageID string) (*store.ChannelMessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindMessage(ctx, channelID, messageID)
}

func (s *ChannelService) QueryMessages(ctx context.Context, params store.QueryChannelMessagesParams) (store.QueryChannelMessagesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelMessagesResult{}, err
	}
	return repo.QueryMessages(ctx, params)
}

func (s *ChannelService) UpdateMessage(ctx context.Context, channelID, messageID string, patch store.ChannelMessageUpdate) (*store.ChannelMessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateMessage(ctx, channelID, messageID, patch)
}

func (s *ChannelService) DeleteMessage(ctx context.Context, channelID, messageID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteMessage(ctx, channelID, messageID)
}

func (s *ChannelService) CreateThread(ctx context.Context, channelID string, input store.CreateChannelThreadInput) (*store.ChannelThreadRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateThread(ctx, channelID, input)
}

func (s *ChannelService) FindThread(ctx context.Context, channelID, threadID string) (*store.ChannelThreadRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindThread(ctx, channelID, threadID)
}

func (s *ChannelService) QueryThreads(ctx context.Context, params store.QueryChannelThreadsParams) (store.QueryChannelThreadsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelThreadsResult{}, err
	}
	return repo.QueryThreads(ctx, params)
}

func (s *ChannelService) UpdateThread(ctx context.Context, channelID, threadID string, patch store.ChannelThreadUpdate) (*store.ChannelThreadRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateThread(ctx, channelID, threadID, patch)
}

func (s *ChannelService) SoftDeleteThread(ctx context.Context, channelID, threadID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.SoftDeleteThread(ctx, channelID, threadID)
}

func (s *ChannelService) AddReaction(ctx context.Context, channelID, messageID, emoji string) (*store.ChannelReactionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AddReaction(ctx, channelID, messageID, emoji)
}

func (s *ChannelService) RemoveReaction(ctx context.Context, channelID, messageID, emoji string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.RemoveReaction(ctx, channelID, messageID, emoji)
}

func (s *ChannelService) QueryReactions(ctx context.Context, channelID, messageID string) ([]*store.ChannelReactionRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.QueryReactions(ctx, channelID, messageID)
}

func (s *ChannelService) PinMessage(ctx context.Context, channelID, messageID string) (*store.ChannelPinRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.PinMessage(ctx, channelID, messageID)
}

func (s *ChannelService) UnpinMessage(ctx context.Context, channelID, messageID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.UnpinMessage(ctx, channelID, messageID)
}

func (s *ChannelService) QueryPins(ctx context.Context, channelID string) ([]*store.ChannelPinRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.QueryPins(ctx, channelID)
}

func (s *ChannelService) FavoriteChannelMessage(ctx context.Context, channelID, messageID string) (*store.ChannelFavoriteRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FavoriteChannelMessage(ctx, channelID, messageID)
}

func (s *ChannelService) DeleteFavorite(ctx context.Context, favoriteID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteFavorite(ctx, favoriteID)
}

func (s *ChannelService) QueryFavorites(ctx context.Context, params store.QueryChannelFavoritesParams) (store.QueryChannelFavoritesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryChannelFavoritesResult{}, err
	}
	return repo.QueryFavorites(ctx, params)
}
