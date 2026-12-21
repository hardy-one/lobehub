package auth

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func TestChatAuthDecrypterUsesKeyVaultsAndExtractsUser(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	keeper, err := crypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	ciphertext, err := keeper.Encrypt(`{"userId":"user_1"}`)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	decrypter, err := NewChatAuthDecrypter(keeper)
	if err != nil {
		t.Fatalf("NewChatAuthDecrypter: %v", err)
	}
	userID, err := decrypter.DecryptChatAuth(t.Context(), ciphertext)
	if err != nil || userID != "user_1" {
		t.Fatalf("DecryptChatAuth = %q, %v", userID, err)
	}
	if _, err := decrypter.DecryptChatAuth(t.Context(), "invalid"); err == nil {
		t.Fatal("invalid ciphertext was accepted")
	}
}

func TestWebhookVerifierWiring(t *testing.T) {
	secretBytes := []byte("standard-webhook-secret")
	secret := base64.StdEncoding.EncodeToString(secretBytes)
	now := time.Date(2026, 12, 22, 5, 0, 0, 0, time.UTC)
	wiring := &Wiring{
		Webhooks: WebhookVerifiers(WebhookSecrets{
			Standard: secret,
			Clock:    func() time.Time { return now },
		}),
	}
	body := []byte(`{"event":"test"}`)
	timestamp := strconv.FormatInt(now.Unix(), 10)
	id := "delivery_1"
	mac := hmac.New(sha256.New, secretBytes)
	mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/webhooks/standard", bytes.NewReader(body))
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", timestamp)
	req.Header.Set("webhook-signature", "v1,"+signature)
	result, err := wiring.VerifyWebhook(req.Context(), "standard", req)
	if err != nil || result == nil || result.WebhookID != id || string(result.Payload) != string(body) {
		t.Fatalf("VerifyWebhook = %+v, %v", result, err)
	}
	if _, err := wiring.VerifyWebhook(req.Context(), "unknown", req); err == nil {
		t.Fatal("unknown webhook platform was accepted")
	}
}
