package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

// OAuthHandoffServiceOption configures an OAuthHandoffService.
type OAuthHandoffServiceOption func(*OAuthHandoffService)

// WithOAuthHandoffClock overrides the expiry/creation clock.
func WithOAuthHandoffClock(now func() time.Time) OAuthHandoffServiceOption {
	return func(s *OAuthHandoffService) {
		if now != nil {
			s.now = now
		}
	}
}

// OAuthHandoffService is the public app layer for short-lived OAuth handoffs.
type OAuthHandoffService struct {
	db  *sql.DB
	now func() time.Time
}

// NewOAuthHandoffService creates the service over db.
func NewOAuthHandoffService(db *sql.DB, opts ...OAuthHandoffServiceOption) *OAuthHandoffService {
	s := &OAuthHandoffService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *OAuthHandoffService) stores() *store.OAuthHandoffStore {
	now := time.Now
	if s != nil && s.now != nil {
		now = s.now
	}
	return store.NewOAuthHandoffStore(s.db, store.OAuthHandoffStoreOptions{Clock: now})
}

func (s *OAuthHandoffService) Create(
	ctx context.Context,
	id, client string,
	payload map[string]any,
) (*store.OAuthHandoffCreateResult, error) {
	if err := core.ValidateOAuthHandoffCreate(id, client, payload); err != nil {
		return nil, badRequest(err.Error())
	}
	result, err := s.stores().Create(ctx, id, client, payload)
	if err != nil {
		return nil, mapIdentityDataStoreError("create oauth handoff", err)
	}
	if result == nil || result.Record == nil {
		return nil, internalError("create oauth handoff", errNilStoreResult())
	}
	return result, nil
}

func (s *OAuthHandoffService) FetchAndConsume(
	ctx context.Context,
	id, client string,
) (*store.OAuthHandoffRecord, error) {
	if err := core.ValidateOAuthHandoffLookup(id, client); err != nil {
		return nil, badRequest(err.Error())
	}
	rec, err := s.stores().FetchAndConsume(ctx, id, client)
	if err != nil {
		return nil, mapIdentityDataStoreError("consume oauth handoff", err)
	}
	if rec == nil {
		return nil, notFoundMessage("oauth handoff not found or expired")
	}
	return rec, nil
}

func (s *OAuthHandoffService) Exists(ctx context.Context, id, client string) (bool, error) {
	if err := core.ValidateOAuthHandoffLookup(id, client); err != nil {
		return false, badRequest(err.Error())
	}
	exists, err := s.stores().Exists(ctx, id, client)
	if err != nil {
		return false, mapIdentityDataStoreError("check oauth handoff", err)
	}
	return exists, nil
}

func (s *OAuthHandoffService) CleanupExpired(ctx context.Context) (int64, error) {
	deleted, err := s.stores().CleanupExpired(ctx)
	if err != nil {
		return 0, mapIdentityDataStoreError("cleanup expired oauth handoffs", err)
	}
	return deleted, nil
}
