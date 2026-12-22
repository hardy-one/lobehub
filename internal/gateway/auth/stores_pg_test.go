package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/gateway/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(m, "lobe_native_gateway_auth_", "gateway-auth"))
}

func TestBrowserSessionAndOIDCUserAdaptersUseRealSQL(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	if _, err := pgtest.DB.ExecContext(ctx,
		`INSERT INTO users (id, banned, ban_expires) VALUES
		 ('user_active', false, NULL),
		 ('user_banned', true, $1),
		 ('user_ban_expired', true, $2)`,
		now.Add(time.Hour), now.Add(-time.Hour),
	); err != nil {
		t.Fatalf("seed users: %v", err)
	}
	if _, err := pgtest.DB.ExecContext(ctx,
		`INSERT INTO auth_sessions
		 (id, token, user_id, expires_at, created_at, updated_at)
		 VALUES ('sess_active', 'token-active', 'user_active', $1, $2, $2),
		        ('sess_banned', 'token-banned', 'user_banned', $1, $2, $2)`,
		now.Add(time.Hour), now,
	); err != nil {
		t.Fatalf("seed auth_sessions: %v", err)
	}

	sessions, err := NewSessionStore(pgtest.DB, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	active, err := sessions.GetSession(ctx, "token-active")
	if err != nil || active == nil || active.UserID != "user_active" ||
		!active.User.Exists || active.User.Banned || active.ExpiresAt.IsZero() {
		t.Fatalf("active session = %+v, %v", active, err)
	}
	banned, err := sessions.GetSession(ctx, "token-banned")
	if err != nil || banned == nil || !banned.User.Banned ||
		banned.User.BanExpiresAt == nil || !banned.User.BanExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("banned session = %+v, %v", banned, err)
	}
	if missing, err := sessions.GetSession(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("missing session = %+v, %v", missing, err)
	}

	users, err := NewActiveUsers(pgtest.DB, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewActiveUsers: %v", err)
	}
	for userID, want := range map[string]bool{
		"user_active":      true,
		"user_banned":      false,
		"user_ban_expired": true,
		"missing":          false,
	} {
		got, checkErr := users.IsUserActive(ctx, userID)
		if checkErr != nil || got != want {
			t.Fatalf("IsUserActive(%s) = %t, %v; want %t", userID, got, checkErr, want)
		}
	}
}

func TestWiringInternalTokenUsesJWKSAndKeyVaultsChatAuth(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 4, 30, 0, 0, time.UTC)
	activeSecret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	secrets := crypto.KeyVaultsSecrets{Active: activeSecret}
	keeper, err := crypto.NewKeyVaultsGateKeeper(activeSecret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	jwks := authn.NewJWKS(authn.JWKKey{KID: "wiring", Public: &key.PublicKey})
	wiring, err := New(Config{
		DB:               pgtest.DB,
		Clock:            func() time.Time { return now },
		KeyVaultsSecrets: secrets,
		GateKeeper:       keeper,
		JWKS:             jwks,
		EnableInternal:   true,
	})
	if err != nil {
		t.Fatalf("New wiring: %v", err)
	}
	token := signAuthTestJWT(t, key, "wiring", map[string]any{
		"sub":     "internal",
		"purpose": authn.InternalCallJWTPurpose,
		"exp":     now.Add(time.Hour).Unix(),
	})
	chatAuth, err := keeper.Encrypt(`{"userId":"user_active"}`)
	if err != nil {
		t.Fatalf("Encrypt chat auth: %v", err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/internal/device", nil)
	req.Header.Set(authn.HeaderAuthorization, token)
	req.Header.Set(authn.HeaderLobeChatAuth, chatAuth)
	actor, err := wiring.AuthenticateHTTP(ctx, req)
	if err != nil || actor == nil || actor.UserID() != "user_active" {
		t.Fatalf("AuthenticateHTTP = %+v, %v", actor, err)
	}
	req.Header.Set(authn.HeaderLobeChatAuth, strings.Repeat("0", 32))
	if _, err := wiring.AuthenticateHTTP(ctx, req); err == nil {
		t.Fatal("tampered chat auth header was accepted")
	}
}
