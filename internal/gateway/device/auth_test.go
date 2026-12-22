package device

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

type testAPIKeyStore struct {
	record *authn.APIKeyRecord
}

func (s testAPIKeyStore) FindByKey(context.Context, string) (*authn.APIKeyRecord, error) {
	return s.record, nil
}

type testWorkspacePort struct {
	allowed bool
}

func (p testWorkspacePort) HasActiveWorkspaceMembership(context.Context, string, string) (bool, error) {
	return p.allowed, nil
}

func (p testWorkspacePort) CanUseWorkspaceAPIKeys(context.Context, string) (bool, error) {
	return p.allowed, nil
}

func TestAuthenticatorAPIKeyAndIdentityBinding(t *testing.T) {
	key := "sk-" + "lh-" + "1234567890abcdef"
	authenticator := &Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store: testAPIKeyStore{record: &authn.APIKeyRecord{
				ID:      "key_1",
				UserID:  "user_1",
				Enabled: true,
			}},
			Workspace: testWorkspacePort{allowed: true},
		},
	}
	identity, err := authenticator.Authenticate(context.Background(), authMessage{
		Token:     key,
		TokenType: "apiKey",
	}, ConnectParams{
		UserID:       "user_1",
		DeviceID:     "dev_1",
		ConnectionID: "conn_1",
	})
	if err != nil || identity.UserID != "user_1" || identity.DeviceID != "dev_1" || identity.ConnectionID != "conn_1" {
		t.Fatalf("Authenticate = %+v, %v", identity, err)
	}
	if _, err := authenticator.Authenticate(context.Background(), authMessage{
		Token:     key,
		TokenType: "apiKey",
	}, ConnectParams{
		UserID:   "other_user",
		DeviceID: "dev_1",
	}); err == nil {
		t.Fatal("API key authenticated a mismatched query user")
	}
}

func TestAuthenticatorManagedDeviceJWT(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	jwks := authn.NewJWKS(authn.JWKKey{KID: "test", Public: &privateKey.PublicKey})
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	token := signTestJWT(t, privateKey, "test", map[string]any{
		"sub":       "user_1",
		"purpose":   authn.ManagedDeviceJWTPurpose,
		"device_id": "dev_jwt",
		"exp":       now.Add(time.Hour).Unix(),
	})
	authenticator := &Authenticator{
		ManagedDevice: &authn.ManagedDeviceVerifier{
			Keys: jwks,
			Now:  func() time.Time { return now },
		},
		JWKS:  jwks,
		Clock: func() time.Time { return now },
	}
	identity, err := authenticator.Authenticate(context.Background(), authMessage{
		Token:     token,
		TokenType: "jwt",
	}, ConnectParams{
		UserID:   "user_1",
		DeviceID: "dev_jwt",
	})
	if err != nil || identity.UserID != "user_1" || identity.DeviceID != "dev_jwt" {
		t.Fatalf("Authenticate managed JWT = %+v, %v", identity, err)
	}
	if _, err := authenticator.Authenticate(context.Background(), authMessage{
		Token:     token,
		TokenType: "jwt",
	}, ConnectParams{
		UserID:   "user_1",
		DeviceID: "other_device",
	}); err == nil {
		t.Fatal("managed JWT authenticated a mismatched device")
	}
}

func TestTicketServiceIssueConsumeAndAuthenticator(t *testing.T) {
	env := redistest.NewEnv(t)
	tickets, err := NewTicketService(env.Manager)
	if err != nil {
		t.Fatalf("NewTicketService: %v", err)
	}
	ctx := context.Background()
	ticket, issued, err := tickets.Issue(ctx, DeviceTicketGrant{
		DeviceID: "dev_1",
		UserID:   "user_1",
	})
	if err != nil || !issued || ticket == "" {
		t.Fatalf("Issue = %q %t %v", ticket, issued, err)
	}
	authenticator := &Authenticator{Tickets: tickets}
	identity, err := authenticator.Authenticate(ctx, authMessage{
		Token:     ticket,
		TokenType: "ticket",
	}, ConnectParams{
		DeviceID:     "dev_1",
		UserID:       "user_1",
		ConnectionID: "conn_1",
	})
	if err != nil || identity.UserID != "user_1" || identity.DeviceID != "dev_1" {
		t.Fatalf("ticket Authenticate = %+v, %v", identity, err)
	}
	if _, err := authenticator.Authenticate(ctx, authMessage{
		Token:     ticket,
		TokenType: "ticket",
	}, ConnectParams{
		DeviceID: "dev_1",
		UserID:   "user_1",
	}); err == nil {
		t.Fatal("one-use ticket was accepted twice")
	}
}

func signTestJWT(
	t *testing.T,
	key *rsa.PrivateKey,
	kid string,
	claims map[string]any,
) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	encodedHeader := base64.RawURLEncoding.EncodeToString(header)
	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	signingInput := encodedHeader + "." + encodedPayload
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("SignPKCS1v15: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}
