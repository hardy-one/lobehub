// Package auth connects the native gateway to the reusable edge authn
// verifiers without duplicating their credential logic or SQL.
package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	identitystore "github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

// SessionStore adapts the L3 identity AuthSessionStore to authn.SessionStore.
type SessionStore struct {
	db    *sql.DB
	clock func() time.Time
}

// NewSessionStore builds the gateway browser-session lookup adapter.
func NewSessionStore(db *sql.DB, clock func() time.Time) (*SessionStore, error) {
	if db == nil {
		return nil, errors.New("gateway/auth: database is required")
	}
	if clock == nil {
		clock = time.Now
	}
	return &SessionStore{db: db, clock: clock}, nil
}

// GetSession resolves a Better Auth token and its joined user ban state through
// the existing identity store. The raw session token is never logged.
func (s *SessionStore) GetSession(ctx context.Context, cookieValue string) (*authn.SessionRecord, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("gateway/auth: session store is not configured")
	}
	lookup, err := identitystore.NewAuthSessionStore(
		s.db,
		identitystore.AuthStoreOptions{Clock: s.clock},
	).FindByToken(ctx, strings.TrimSpace(cookieValue))
	if err != nil || lookup == nil {
		return nil, err
	}
	banned := false
	if lookup.UserBanned != nil {
		banned = *lookup.UserBanned
	}
	return &authn.SessionRecord{
		ID:          lookup.Session.ID,
		UserID:      lookup.Session.UserID,
		WorkspaceID: "",
		ExpiresAt:   lookup.Session.ExpiresAt,
		User: authn.UserStatus{
			Exists:       lookup.UserExists,
			Banned:       banned,
			BanExpiresAt: lookup.UserBanExpiresAt,
		},
	}, nil
}

// ActiveUsers adapts the L3 user profile store to authn.ActiveUserChecker.
type ActiveUsers struct {
	db    *sql.DB
	clock func() time.Time
}

// NewActiveUsers builds the gateway runtime user-status adapter.
func NewActiveUsers(db *sql.DB, clock func() time.Time) (*ActiveUsers, error) {
	if db == nil {
		return nil, errors.New("gateway/auth: database is required")
	}
	if clock == nil {
		clock = time.Now
	}
	return &ActiveUsers{db: db, clock: clock}, nil
}

// IsUserActive mirrors the baseline ban comparison by reusing
// authn.UserStatus.IsActive rather than reimplementing it.
func (u *ActiveUsers) IsUserActive(ctx context.Context, userID string) (bool, error) {
	if u == nil || u.db == nil {
		return false, errors.New("gateway/auth: user store is not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, nil
	}
	record, err := identitystore.NewUserProfileStore(
		u.db,
		identitystore.AuthStoreOptions{UserID: userID, Clock: u.clock},
	).Get(ctx)
	if err != nil || record == nil {
		return false, err
	}
	banned := false
	if record.Banned != nil {
		banned = *record.Banned
	}
	return authn.UserStatus{
		Exists:       true,
		Banned:       banned,
		BanExpiresAt: record.BanExpires,
	}.IsActive(u.clock()), nil
}

// ChatAuthDecrypter decrypts the KeyVaults-encrypted X-lobe-chat-auth payload
// used by internal server-to-server calls.
type ChatAuthDecrypter struct {
	gateKeeper *crypto.KeyVaultsGateKeeper
}

// NewChatAuthDecrypter constructs the internal-call auth adapter.
func NewChatAuthDecrypter(gateKeeper *crypto.KeyVaultsGateKeeper) (*ChatAuthDecrypter, error) {
	if gateKeeper == nil {
		return nil, errors.New("gateway/auth: KeyVaults gatekeeper is required")
	}
	return &ChatAuthDecrypter{gateKeeper: gateKeeper}, nil
}

// DecryptChatAuth validates AES-GCM authenticity and extracts {userId}.
func (d *ChatAuthDecrypter) DecryptChatAuth(_ context.Context, ciphertext string) (string, error) {
	if d == nil || d.gateKeeper == nil {
		return "", errors.New("gateway/auth: chat auth decrypter is not configured")
	}
	result, err := d.gateKeeper.Decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	if !result.WasAuthentic {
		return "", errors.New("gateway/auth: chat auth ciphertext is not authentic")
	}
	var payload struct {
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal([]byte(result.Plaintext), &payload); err != nil {
		return "", errors.New("gateway/auth: chat auth payload is invalid")
	}
	if strings.TrimSpace(payload.UserID) == "" {
		return "", errors.New("gateway/auth: chat auth user id is missing")
	}
	return strings.TrimSpace(payload.UserID), nil
}
