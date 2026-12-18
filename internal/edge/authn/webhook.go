package authn

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// DefaultStandardWebhookTolerance is the Standard Webhooks replay window.
	DefaultStandardWebhookTolerance = 5 * time.Minute
	// DefaultSlackTolerance is the Slack timestamp tolerance.
	DefaultSlackTolerance = 300 * time.Second
	// DefaultDingTalkTolerance mirrors CALLBACK_MAX_SKEW_MS.
	DefaultDingTalkTolerance = time.Hour
	// DefaultWeComTolerance mirrors WECOM_SIGNATURE_MAX_SKEW_MS.
	DefaultWeComTolerance = 5 * time.Minute
	// DefaultLobeHubWebhookTolerance mirrors BOT_WEBHOOK_TOLERANCE_SECONDS.
	DefaultLobeHubWebhookTolerance = 300 * time.Second
)

// WebhookVerifier is the common interface for externally signed webhook
// verification.
type WebhookVerifier interface {
	Verify(ctx context.Context, req Request) (*WebhookResult, error)
}

// WebhookResult is the typed result of a verified webhook. The ActorContext
// carries only the webhook principal: webhook requests never get user
// attribution or server-only actor fields.
type WebhookResult struct {
	Actor     *kernel.ActorContext
	Platform  string
	WebhookID string
	Timestamp time.Time
	Payload   []byte
}

func newWebhookResult(platform, webhookID string, payload []byte, timestamp time.Time) (*WebhookResult, error) {
	principal, err := kernel.NewWebhookPrincipal()
	if err != nil {
		return nil, err
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		return nil, err
	}
	return &WebhookResult{
		Actor:     actor,
		Platform:  platform,
		WebhookID: webhookID,
		Timestamp: timestamp,
		Payload:   append([]byte(nil), payload...),
	}, nil
}

func constantTimeEqualString(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func hmacSHA256(key []byte, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, key)
	for _, part := range parts {
		mac.Write(part)
	}
	return mac.Sum(nil)
}

func nowOf(clock func() time.Time) time.Time {
	if clock != nil {
		return clock()
	}
	return time.Now()
}

// StandardWebhookVerifier verifies Inbound Webhook HMAC (Standard Webhooks)
// requests, also used by the Linq messenger webhook.
type StandardWebhookVerifier struct {
	Secret    string
	Tolerance time.Duration
	Clock     func() time.Time
	Platform  string // defaults to "standard_webhooks"
}

// Verify validates webhook-id, webhook-timestamp and webhook-signature over
// the exact raw request bytes.
func (v *StandardWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	if v == nil || v.Secret == "" {
		return nil, fmt.Errorf("%w: webhook secret missing", ErrMissingSignature)
	}
	id := req.HeaderValue("webhook-id")
	signatureHeader := req.HeaderValue("webhook-signature")
	timestampHeader := req.HeaderValue("webhook-timestamp")
	if id == "" || signatureHeader == "" || timestampHeader == "" {
		return nil, fmt.Errorf("%w: standard webhook headers missing", ErrMissingSignature)
	}
	timestamp, err := strconv.ParseInt(timestampHeader, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid webhook timestamp", ErrStaleTimestamp)
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = DefaultStandardWebhookTolerance
	}
	now := nowOf(v.Clock)
	if absDuration(now.Sub(time.Unix(timestamp, 0))) > tolerance {
		return nil, fmt.Errorf("%w: webhook timestamp outside tolerance", ErrStaleTimestamp)
	}
	rawSecret := strings.TrimPrefix(v.Secret, "whsec_")
	secretBytes, err := base64.StdEncoding.DecodeString(rawSecret)
	if err != nil {
		secretBytes, err = base64.RawStdEncoding.DecodeString(rawSecret)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid standard webhook secret", ErrMisconfigured)
		}
	}
	signingContent := id + "." + timestampHeader + "." + string(req.Body)
	expected := base64.StdEncoding.EncodeToString(hmacSHA256(secretBytes, []byte(signingContent)))
	for _, candidate := range strings.Fields(signatureHeader) {
		value := candidate
		if idx := strings.IndexByte(candidate, ','); idx >= 0 {
			if candidate[:idx] != "v1" {
				continue
			}
			value = candidate[idx+1:]
		} else {
			continue
		}
		if constantTimeEqualString(expected, value) {
			platform := v.Platform
			if platform == "" {
				platform = "standard_webhooks"
			}
			return newWebhookResult(platform, id, req.Body, time.Unix(timestamp, 0))
		}
	}
	return nil, fmt.Errorf("%w: standard webhook signature mismatch", ErrInvalidSignature)
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

// SlackWebhookVerifier verifies Slack request signatures (v0).
type SlackWebhookVerifier struct {
	SigningSecret string
	Tolerance     time.Duration
	Clock         func() time.Time
}

// Verify checks x-slack-request-timestamp and x-slack-signature.
func (v *SlackWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	timestamp := req.HeaderValue("x-slack-request-timestamp")
	signature := req.HeaderValue("x-slack-signature")
	if v.SigningSecret == "" || timestamp == "" || signature == "" {
		return nil, fmt.Errorf("%w: slack signature headers missing", ErrMissingSignature)
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid slack timestamp", ErrStaleTimestamp)
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = DefaultSlackTolerance
	}
	if absDuration(nowOf(v.Clock).Sub(time.Unix(ts, 0))) > tolerance {
		return nil, fmt.Errorf("%w: slack timestamp outside tolerance", ErrStaleTimestamp)
	}
	base := "v0:" + timestamp + ":"
	expected := "v0=" + hex.EncodeToString(hmacSHA256([]byte(v.SigningSecret), []byte(base), req.Body))
	if !constantTimeEqualString(expected, signature) {
		return nil, fmt.Errorf("%w: slack signature mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("slack", "", req.Body, time.Unix(ts, 0))
}

// FeishuWebhookVerifier verifies Feishu / Lark event webhooks, including
// optional AES-256-CBC encrypted bodies and verification-token checks.
type FeishuWebhookVerifier struct {
	VerificationToken string
	AppSecret         string
	EncryptKey        string
	Clock             func() time.Time
}

const feishuForwardTokenContext = "lobehub:feishu-webhook"

// ComputeFeishuForwardToken derives the long-connection forward token.
func ComputeFeishuForwardToken(appSecret string) string {
	return hex.EncodeToString(hmacSHA256([]byte(appSecret), []byte(feishuForwardTokenContext)))
}

// Verify decrypts the body if needed and checks the verification token.
func (v *FeishuWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	payload := req.Body
	var envelope map[string]any
	if err := json.Unmarshal(req.Body, &envelope); err != nil {
		return nil, fmt.Errorf("%w: feishu body is not JSON", ErrInvalidCredential)
	}
	if encrypted, ok := envelope["encrypt"].(string); ok && encrypted != "" {
		if v.EncryptKey == "" {
			return nil, fmt.Errorf("%w: encrypted event but no encrypt key configured", ErrInvalidCredential)
		}
		decrypted, err := decryptFeishuEvent(encrypted, v.EncryptKey)
		if err != nil {
			return nil, fmt.Errorf("%w: feishu decryption failed", ErrInvalidCredential)
		}
		payload = decrypted
		envelope = nil
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return nil, fmt.Errorf("%w: decrypted feishu body is not JSON", ErrInvalidCredential)
		}
	}
	expected := v.VerificationToken
	if expected == "" {
		if v.AppSecret == "" {
			return nil, fmt.Errorf("%w: feishu verification token is not configured", ErrMisconfigured)
		}
		expected = ComputeFeishuForwardToken(v.AppSecret)
	}
	actual := ""
	if header, ok := envelope["header"].(map[string]any); ok {
		if token, ok := header["token"].(string); ok {
			actual = token
		}
	}
	if actual == "" {
		if token, ok := envelope["token"].(string); ok {
			actual = token
		}
	}
	if actual == "" {
		return nil, fmt.Errorf("%w: feishu verification token missing", ErrInvalidSignature)
	}
	if !constantTimeEqualString(expected, actual) {
		return nil, fmt.Errorf("%w: feishu verification token mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("feishu", "", payload, nowOf(v.Clock))
}

func decryptFeishuEvent(encrypted, encryptKey string) ([]byte, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < aes.BlockSize || (len(ciphertext)-aes.BlockSize)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("invalid ciphertext length")
	}
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := ciphertext[:aes.BlockSize]
	body := ciphertext[aes.BlockSize:]
	plaintext := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plaintext, body)
	return pkcs7Unpad(plaintext, aes.BlockSize)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty padded data")
	}
	padding := int(data[len(data)-1])
	if padding < 1 || padding > blockSize || padding > len(data) {
		return nil, fmt.Errorf("invalid padding")
	}
	for _, value := range data[len(data)-padding:] {
		if int(value) != padding {
			return nil, fmt.Errorf("invalid padding")
		}
	}
	return data[:len(data)-padding], nil
}

// DingTalkWebhookVerifier verifies DingTalk callback signatures.
type DingTalkWebhookVerifier struct {
	ClientSecret string
	Tolerance    time.Duration
	Clock        func() time.Time
}

// Verify checks timestamp and sign headers.
func (v *DingTalkWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	timestamp := req.HeaderValue("timestamp")
	sign := req.HeaderValue("sign")
	if v.ClientSecret == "" || timestamp == "" || sign == "" {
		return nil, fmt.Errorf("%w: dingtalk signature headers missing", ErrMissingSignature)
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid dingtalk timestamp", ErrStaleTimestamp)
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = DefaultDingTalkTolerance
	}
	now := nowOf(v.Clock)
	if absDuration(now.Sub(time.UnixMilli(ts))) > tolerance {
		return nil, fmt.Errorf("%w: dingtalk timestamp outside tolerance", ErrStaleTimestamp)
	}
	digest := hmacSHA256([]byte(v.ClientSecret), []byte(timestamp+"\n"+v.ClientSecret))
	expected := base64.StdEncoding.EncodeToString(digest)
	if !constantTimeEqualString(expected, sign) {
		return nil, fmt.Errorf("%w: dingtalk signature mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("dingtalk", "", req.Body, time.UnixMilli(ts))
}

// WeComWebhookVerifier verifies forwarded WeCom gateway frames.
type WeComWebhookVerifier struct {
	Secret    string
	Tolerance time.Duration
	Clock     func() time.Time
}

// Verify checks x-lobehub-wecom-timestamp and x-lobehub-wecom-signature.
func (v *WeComWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	timestamp := req.HeaderValue("x-lobehub-wecom-timestamp")
	signature := req.HeaderValue("x-lobehub-wecom-signature")
	if v.Secret == "" || timestamp == "" || signature == "" {
		return nil, fmt.Errorf("%w: wecom signature headers missing", ErrMissingSignature)
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid wecom timestamp", ErrStaleTimestamp)
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = DefaultWeComTolerance
	}
	now := nowOf(v.Clock)
	if absDuration(now.Sub(time.UnixMilli(ts))) > tolerance {
		return nil, fmt.Errorf("%w: wecom timestamp outside tolerance", ErrStaleTimestamp)
	}
	actual, err := hex.DecodeString(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid wecom signature encoding", ErrInvalidSignature)
	}
	expected := hmacSHA256([]byte(v.Secret), []byte(timestamp+"."), req.Body)
	if len(actual) != len(expected) || subtle.ConstantTimeCompare(actual, expected) != 1 {
		return nil, fmt.Errorf("%w: wecom signature mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("wecom", "", req.Body, time.UnixMilli(ts))
}

// TelegramWebhookVerifier verifies the Telegram secret token header.
type TelegramWebhookVerifier struct {
	SecretToken string
	Clock       func() time.Time
}

// Verify checks X-Telegram-Bot-Api-Secret-Token.
func (v *TelegramWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	actual := req.HeaderValue("X-Telegram-Bot-Api-Secret-Token")
	if v.SecretToken == "" || actual == "" {
		return nil, fmt.Errorf("%w: telegram secret token missing", ErrMissingSignature)
	}
	if !constantTimeEqualString(v.SecretToken, actual) {
		return nil, fmt.Errorf("%w: telegram secret token mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("telegram", "", req.Body, nowOf(v.Clock))
}

// LineWebhookVerifier verifies LINE X-Line-Signature.
type LineWebhookVerifier struct {
	ChannelSecret string
	Clock         func() time.Time
}

// Verify checks base64 HMAC-SHA256 over the raw body.
func (v *LineWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	signature := req.HeaderValue("X-Line-Signature")
	if v.ChannelSecret == "" || signature == "" {
		return nil, fmt.Errorf("%w: line signature missing", ErrMissingSignature)
	}
	expected := base64.StdEncoding.EncodeToString(hmacSHA256([]byte(v.ChannelSecret), req.Body))
	if !constantTimeEqualString(expected, signature) {
		return nil, fmt.Errorf("%w: line signature mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("line", "", req.Body, nowOf(v.Clock))
}

var (
	qqSignaturePattern = regexp.MustCompile(`^[\da-fA-F]{128}$`)
	qqTimestampPattern = regexp.MustCompile(`^\d+$`)
)

// QQWebhookVerifier verifies QQ Ed25519 webhook signatures.
type QQWebhookVerifier struct {
	ClientSecret string
	Clock        func() time.Time
}

// Verify checks X-Signature-Timestamp and X-Signature-Ed25519.
func (v *QQWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	timestamp := req.HeaderValue("X-Signature-Timestamp")
	signature := req.HeaderValue("X-Signature-Ed25519")
	if v.ClientSecret == "" || timestamp == "" || signature == "" || !qqTimestampPattern.MatchString(timestamp) {
		return nil, fmt.Errorf("%w: qq signature headers invalid", ErrMissingSignature)
	}
	if !qqSignaturePattern.MatchString(signature) {
		return nil, fmt.Errorf("%w: qq signature format invalid", ErrInvalidSignature)
	}
	sigBytes, err := hex.DecodeString(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: qq signature encoding invalid", ErrInvalidSignature)
	}
	publicKey := qqWebhookPublicKey(v.ClientSecret)
	message := append([]byte(timestamp), req.Body...)
	if !ed25519.Verify(publicKey, message, sigBytes) {
		return nil, fmt.Errorf("%w: qq signature mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("qq", "", req.Body, nowOf(v.Clock))
}

// qqWebhookPublicKey mirrors webhookKey in packages/chat-adapter-qq/src/crypto.ts:
// the 32-byte seed is Buffer.alloc(32, clientSecret), repeated to 32 bytes.
func qqWebhookPublicKey(clientSecret string) ed25519.PublicKey {
	secretBytes := []byte(clientSecret)
	seed := make([]byte, ed25519.SeedSize)
	if len(secretBytes) == 0 {
		return nil
	}
	for i := range seed {
		seed[i] = secretBytes[i%len(secretBytes)]
	}
	private := ed25519.NewKeyFromSeed(seed)
	return private.Public().(ed25519.PublicKey)
}

// DiscordWebhookVerifier verifies Discord interaction Ed25519 signatures.
type DiscordWebhookVerifier struct {
	PublicKeyHex string
	Clock        func() time.Time
}

// Verify checks X-Signature-Ed25519 / X-Signature-Timestamp over
// timestamp||body.
func (v *DiscordWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	signature := req.HeaderValue("X-Signature-Ed25519")
	timestamp := req.HeaderValue("X-Signature-Timestamp")
	if v.PublicKeyHex == "" || signature == "" || timestamp == "" {
		return nil, fmt.Errorf("%w: discord signature headers missing", ErrMissingSignature)
	}
	publicKeyBytes, err := hex.DecodeString(v.PublicKeyHex)
	if err != nil || len(publicKeyBytes) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: invalid discord public key", ErrMisconfigured)
	}
	if !qqSignaturePattern.MatchString(signature) || !qqTimestampPattern.MatchString(timestamp) {
		return nil, fmt.Errorf("%w: discord signature format invalid", ErrInvalidSignature)
	}
	sigBytes, err := hex.DecodeString(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: discord signature encoding invalid", ErrInvalidSignature)
	}
	message := append([]byte(timestamp), req.Body...)
	if !ed25519.Verify(ed25519.PublicKey(publicKeyBytes), message, sigBytes) {
		return nil, fmt.Errorf("%w: discord signature mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("discord", "", req.Body, nowOf(v.Clock))
}

// LobeHubWebhookVerifier verifies the custom Webhook Bot signature:
// X-LobeHub-Signature: v1=<hex HMAC(secret, "<timestamp>.<raw body>")>
// with X-LobeHub-Timestamp (Unix seconds) inside the replay window.
type LobeHubWebhookVerifier struct {
	Secret    string
	Tolerance time.Duration
	Clock     func() time.Time
}

// Verify checks the custom bot webhook signature.
func (v *LobeHubWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	timestamp := req.HeaderValue("X-LobeHub-Timestamp")
	signature := req.HeaderValue("X-LobeHub-Signature")
	if v.Secret == "" || timestamp == "" || signature == "" {
		return nil, fmt.Errorf("%w: missing signature", ErrMissingSignature)
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid timestamp", ErrStaleTimestamp)
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = DefaultLobeHubWebhookTolerance
	}
	now := nowOf(v.Clock)
	if absDuration(now.Sub(time.Unix(seconds, 0))) > tolerance {
		return nil, fmt.Errorf("%w: stale timestamp", ErrStaleTimestamp)
	}
	expected := "v1=" + hex.EncodeToString(hmacSHA256([]byte(v.Secret), []byte(timestamp+"."), req.Body))
	matched := false
	for _, candidate := range regexp.MustCompile(`[\s,]+`).Split(signature, -1) {
		if candidate == "" {
			continue
		}
		if constantTimeEqualString(expected, candidate) {
			matched = true
			break
		}
	}
	if !matched {
		return nil, fmt.Errorf("%w: invalid signature", ErrInvalidSignature)
	}
	return newWebhookResult("webhook", "", req.Body, time.Unix(seconds, 0))
}

// WeChatServiceWebhookVerifier verifies Messenger WeChat gateway requests
// authenticated with a shared service bearer token.
type WeChatServiceWebhookVerifier struct {
	ServiceToken string
	Clock        func() time.Time
}

// Verify checks Authorization: Bearer <MESSAGE_GATEWAY_SERVICE_TOKEN>.
func (v *WeChatServiceWebhookVerifier) Verify(_ context.Context, req Request) (*WebhookResult, error) {
	if v.ServiceToken == "" {
		return nil, fmt.Errorf("%w: wechat service token is not configured", ErrMisconfigured)
	}
	token, ok := req.BearerToken()
	if !ok {
		return nil, fmt.Errorf("%w: wechat bearer token missing", ErrMissingSignature)
	}
	if !constantTimeEqualString(v.ServiceToken, token) {
		return nil, fmt.Errorf("%w: wechat service token mismatch", ErrInvalidSignature)
	}
	return newWebhookResult("wechat", "", req.Body, nowOf(v.Clock))
}

// LinqWebhookVerifier verifies Linq's Standard Webhooks delivery signature.
type LinqWebhookVerifier struct {
	Secret    string
	Tolerance time.Duration
	Clock     func() time.Time
}

// Verify delegates to StandardWebhookVerifier with Platform "linq".
func (v *LinqWebhookVerifier) Verify(ctx context.Context, req Request) (*WebhookResult, error) {
	inner := StandardWebhookVerifier{
		Secret:    v.Secret,
		Tolerance: v.Tolerance,
		Clock:     v.Clock,
		Platform:  "linq",
	}
	return inner.Verify(ctx, req)
}
