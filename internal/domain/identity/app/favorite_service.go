package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	favoriteTargetIDMaxLength = 2048
	favoritePathMaxLength     = 2048
	favoriteIconMaxLength     = 2048
)

// FavoriteActor is the verified caller derived from kernel.ActorContext.
type FavoriteActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// FavoriteServiceOption configures a FavoriteService.
type FavoriteServiceOption func(*FavoriteService)

// WithFavoriteClock overrides the service clock.
func WithFavoriteClock(now func() time.Time) FavoriteServiceOption {
	return func(s *FavoriteService) {
		if now != nil {
			s.now = now
		}
	}
}

// FavoriteService owns favorite validation, actor/workspace scope and safe
// persistence error mapping over store.FavoriteStore.
type FavoriteService struct {
	db  *sql.DB
	now func() time.Time
}

// NewFavoriteService creates the service over db.
func NewFavoriteService(db *sql.DB, opts ...FavoriteServiceOption) *FavoriteService {
	s := &FavoriteService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *FavoriteService) storeFor(actor FavoriteActor) *store.FavoriteStore {
	var workspaceID *string
	if actor.WorkspaceID != "" {
		workspaceID = &actor.WorkspaceID
	}
	now := time.Now
	if s != nil && s.now != nil {
		now = s.now
	}
	return store.NewFavoriteStore(s.db, store.FavoriteStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceID,
		Clock:       now,
	})
}

func (s *FavoriteService) authorizeActor(ctx context.Context, actor FavoriteActor) (FavoriteActor, error) {
	userID, workspaceID, err := normalizeDataActor(actor.UserID, actor.WorkspaceID, actor.PrincipalType)
	if err != nil {
		return FavoriteActor{}, err
	}
	normalized := FavoriteActor{
		UserID:        userID,
		WorkspaceID:   workspaceID,
		PrincipalType: actor.PrincipalType,
	}
	if err := requireActiveWorkspaceMembership(ctx, s.db, userID, workspaceID); err != nil {
		return FavoriteActor{}, err
	}
	return normalized, nil
}

func mapFavoriteStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrFavoriteLimitReached) {
		return badRequest("A sidebar holds at most 1000 favorites")
	}
	if errors.Is(err, store.ErrDataInvalidArgument) {
		return badRequest(strings.TrimPrefix(err.Error(), store.ErrDataInvalidArgument.Error()+": "))
	}
	return mapIdentityDataStoreError(operation, err)
}

func toFavoriteTitle(title string) (string, error) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "", badRequest("title must not be empty")
	}
	runes := []rune(trimmed)
	if len(runes) > store.FavoriteTitleMaxLength {
		runes = runes[:store.FavoriteTitleMaxLength]
	}
	return string(runes), nil
}

func validateFavoriteTypeValue(value string) error {
	if value == "" {
		return badRequest("type is required")
	}
	if !store.IsFavoriteType(value) {
		return badRequest("invalid favorite type")
	}
	return nil
}

func validateFavoritePath(path string) error {
	if path == "" {
		return badRequest("path is required")
	}
	if utf8.RuneCountInString(path) > favoritePathMaxLength {
		return badRequest("path is too long")
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(path, `/\`) {
		return badRequest("Favorites must link to a page inside the app")
	}
	return nil
}

func validateFavoriteTargetID(targetID string) error {
	if targetID == "" {
		return badRequest("targetId is required")
	}
	if utf8.RuneCountInString(targetID) > favoriteTargetIDMaxLength {
		return badRequest("targetId is too long")
	}
	return nil
}

func validateFavoriteIcon(icon *string) error {
	if icon != nil && utf8.RuneCountInString(*icon) > favoriteIconMaxLength {
		return badRequest("icon is too long")
	}
	return nil
}

// AddFavoriteInput carries one add request.
type AddFavoriteInput struct {
	Type     string
	TargetID string
	Path     string
	Title    string
	Icon     *string
}

// ListFavoritesInput carries list filters and pagination.
type ListFavoritesInput struct {
	Type   *string
	Limit  *int
	Offset *int
}

// AddFavorite upserts a favorite in the caller's sidebar.
func (s *FavoriteService) AddFavorite(ctx context.Context, actor FavoriteActor, input AddFavoriteInput) (*store.FavoriteRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := validateFavoriteTypeValue(input.Type); err != nil {
		return nil, err
	}
	if err := validateFavoriteTargetID(input.TargetID); err != nil {
		return nil, err
	}
	if err := validateFavoritePath(input.Path); err != nil {
		return nil, err
	}
	title, err := toFavoriteTitle(input.Title)
	if err != nil {
		return nil, err
	}
	if err := validateFavoriteIcon(input.Icon); err != nil {
		return nil, err
	}
	record, err := s.storeFor(normalized).Add(ctx, store.AddFavoriteParams{
		Type:     input.Type,
		TargetID: input.TargetID,
		Path:     input.Path,
		Title:    title,
		Icon:     input.Icon,
	})
	if err != nil {
		return nil, mapFavoriteStoreError("add favorite", err)
	}
	return record, nil
}

// RemoveFavorite deletes one favorite by id in the caller's sidebar.
func (s *FavoriteService) RemoveFavorite(ctx context.Context, actor FavoriteActor, id string) (bool, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return false, err
	}
	if id == "" {
		return false, badRequest("id is required")
	}
	if _, parseErr := uuid.Parse(id); parseErr != nil {
		return false, badRequest("id must be a valid uuid")
	}
	deleted, err := s.storeFor(normalized).Remove(ctx, id)
	if err != nil {
		return false, mapFavoriteStoreError("remove favorite", err)
	}
	return deleted, nil
}

// RemoveFavoriteByTarget deletes the caller's favorite for one target.
func (s *FavoriteService) RemoveFavoriteByTarget(ctx context.Context, actor FavoriteActor, favoriteType, targetID string) (bool, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return false, err
	}
	if err := validateFavoriteTypeValue(favoriteType); err != nil {
		return false, err
	}
	if err := validateFavoriteTargetID(targetID); err != nil {
		return false, err
	}
	deleted, err := s.storeFor(normalized).RemoveByTarget(ctx, favoriteType, targetID)
	if err != nil {
		return false, mapFavoriteStoreError("remove favorite by target", err)
	}
	return deleted, nil
}

// ListFavorites lists favorites in the caller's sidebar.
func (s *FavoriteService) ListFavorites(ctx context.Context, actor FavoriteActor, input ListFavoritesInput) ([]store.FavoriteRecord, int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	if input.Type != nil && *input.Type != "" {
		if err := validateFavoriteTypeValue(*input.Type); err != nil {
			return nil, 0, err
		}
	}
	limit := 0
	if input.Limit != nil {
		if *input.Limit < 1 || *input.Limit > store.FavoriteLimit {
			return nil, 0, badRequest("limit must be between 1 and 1000")
		}
		limit = *input.Limit
	}
	offset := 0
	if input.Offset != nil {
		if *input.Offset < 0 {
			return nil, 0, badRequest("offset must not be negative")
		}
		offset = *input.Offset
	}
	records, total, err := s.storeFor(normalized).List(ctx, store.FavoriteListOptions{
		Type:   input.Type,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, mapFavoriteStoreError("list favorites", err)
	}
	return records, total, nil
}

// CheckFavorite returns the caller's favorite for one target, or nil.
func (s *FavoriteService) CheckFavorite(ctx context.Context, actor FavoriteActor, favoriteType, targetID string) (*store.FavoriteRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := validateFavoriteTypeValue(favoriteType); err != nil {
		return nil, err
	}
	if err := validateFavoriteTargetID(targetID); err != nil {
		return nil, err
	}
	record, err := s.storeFor(normalized).Check(ctx, favoriteType, targetID)
	if err != nil {
		return nil, mapFavoriteStoreError("check favorite", err)
	}
	return record, nil
}

// CountFavorites counts favorites in the caller's sidebar.
func (s *FavoriteService) CountFavorites(ctx context.Context, actor FavoriteActor, favoriteType *string) (int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return 0, err
	}
	if favoriteType != nil && *favoriteType != "" {
		if err := validateFavoriteTypeValue(*favoriteType); err != nil {
			return 0, err
		}
	}
	count, err := s.storeFor(normalized).Count(ctx, favoriteType)
	if err != nil {
		return 0, mapFavoriteStoreError("count favorites", err)
	}
	return count, nil
}
