package app

import (
	"context"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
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

// GetEmojiPackPage returns one pack with optionally paginated live emojis.
func (s *EmojiPackService) GetEmojiPackPage(ctx context.Context, packID string, current, pageSize int) (*store.EmojiPackDetail, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetEmojiPackPage(ctx, packID, current, pageSize)
}

func (s *EmojiPackService) CreateEmojiPack(ctx context.Context, title string) (*store.EmojiPackRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateEmojiPack(ctx, title)
}

func (s *EmojiPackService) RenameEmojiPack(ctx context.Context, packID, title string) (*store.EmojiPackRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.RenameEmojiPack(ctx, packID, title)
}

func (s *EmojiPackService) DeleteEmojiPack(ctx context.Context, packID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteEmojiPack(ctx, packID)
}

func (s *EmojiPackService) UpdateEmojiPackVisibility(ctx context.Context, packID, visibility string) (*store.EmojiPackRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateEmojiPackVisibility(ctx, packID, visibility)
}

func (s *EmojiPackService) ListAccessibleEmojiPacks(ctx context.Context, params store.ListAccessibleEmojiPacksParams) (store.ListAccessibleEmojiPacksResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.ListAccessibleEmojiPacksResult{}, err
	}
	return repo.ListAccessibleEmojiPacks(ctx, params)
}

func (s *EmojiPackService) CreateCustomEmoji(ctx context.Context, input store.CreateCustomEmojiInput) (*store.CreateCustomEmojiResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateCustomEmoji(ctx, input)
}

// BatchCustomEmojiInput pairs one create input with its result/error.
type BatchCustomEmojiResult struct {
	Result *store.CreateCustomEmojiResult
	Err    error
}

// CreateCustomEmojiBatch creates items in order, stopping nothing on a
// per-item failure and returning one outcome per item.
func (s *EmojiPackService) CreateCustomEmojiBatch(
	ctx context.Context,
	packID string,
	items []store.CreateCustomEmojiInput,
) ([]BatchCustomEmojiResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: items must contain at least one emoji", store.ErrInvalidInput)
	}
	if len(items) > core.EmojiBatchMaxItems {
		return nil, fmt.Errorf("%w: items must contain at most %d emojis", store.ErrInvalidInput, core.EmojiBatchMaxItems)
	}
	results := make([]BatchCustomEmojiResult, 0, len(items))
	for _, item := range items {
		if item.PackID == "" {
			item.PackID = packID
		}
		result, createErr := repo.CreateCustomEmoji(ctx, item)
		results = append(results, BatchCustomEmojiResult{Result: result, Err: createErr})
	}
	return results, nil
}

func (s *EmojiPackService) UpdateCustomEmoji(ctx context.Context, input store.UpdateCustomEmojiInput) (*store.CustomEmojiRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateCustomEmoji(ctx, input)
}

func (s *EmojiPackService) DeleteCustomEmoji(ctx context.Context, emojiID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteCustomEmoji(ctx, emojiID)
}

func (s *EmojiPackService) SaveCustomEmoji(ctx context.Context, emojiID string) (*store.CreateCustomEmojiResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.SaveCustomEmoji(ctx, emojiID)
}

func (s *EmojiPackService) ListFavoriteEmojis(ctx context.Context) ([]*store.CustomEmojiRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ListFavoriteEmojis(ctx)
}

func (s *EmojiPackService) ResolveCustomEmojis(ctx context.Context, ids []string) ([]*store.CustomEmojiRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ResolveCustomEmojis(ctx, ids)
}
