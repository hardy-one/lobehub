package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// EmojiPackService orchestrates the caller's emoji pack picker entries and
// metadata reads over the injected persistence port. It never handles emoji
// image uploads or object storage.
type EmojiPackService struct {
	repo EmojiPackRepository
}

// NewEmojiPackService builds a service over the injected repository port.
func NewEmojiPackService(repo EmojiPackRepository) *EmojiPackService {
	return &EmojiPackService{repo: repo}
}

func (s *EmojiPackService) repository() (EmojiPackRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *EmojiPackService) ListEmojiPacks(ctx context.Context, params store.ListEmojiPacksParams) (store.ListEmojiPacksResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.ListEmojiPacksResult{}, err
	}
	return repo.ListEmojiPacks(ctx, params)
}

func (s *EmojiPackService) GetEmojiPack(ctx context.Context, packID string) (*store.EmojiPackDetail, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetEmojiPack(ctx, packID)
}

func (s *EmojiPackService) AddUserEmojiPack(ctx context.Context, input store.AddUserEmojiPackInput) (*store.UserEmojiPackRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AddUserEmojiPack(ctx, input)
}

func (s *EmojiPackService) UpdateUserEmojiPack(ctx context.Context, packID string, sortOrder int) (*store.UserEmojiPackRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateUserEmojiPack(ctx, packID, sortOrder)
}

func (s *EmojiPackService) RemoveUserEmojiPack(ctx context.Context, packID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.RemoveUserEmojiPack(ctx, packID)
}
