package bot

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

const (
	maxWebhookBodyBytes  = 5 << 20
	maxResponseBodyBytes = 4 << 20
	defaultHTTPTimeout   = 15 * time.Second
	defaultAPITimeout    = 30 * time.Second
)

type adapterHooks struct {
	verify       func(ctx context.Context, req *http.Request) (*VerifiedWebhook, error)
	parse        func(ctx context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error)
	probe        func(ctx context.Context) error
	sendReply    func(ctx context.Context, reply Reply) (*SendResult, error)
	streamUpdate func(ctx context.Context, update StreamUpdate) (*SendResult, error)
	close        func(ctx context.Context) error
}

type baseAdapter struct {
	cfg    Config
	client *http.Client
	clock  func() time.Time
	hooks  adapterHooks
}

func newBaseAdapter(cfg Config, hooks adapterHooks) baseAdapter {
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return baseAdapter{cfg: cfg.clone(), client: client, clock: clock, hooks: hooks}
}

func (a *baseAdapter) Platform() string { return a.cfg.Platform }
func (a *baseAdapter) Config() Config   { return a.cfg.clone() }

func (a *baseAdapter) Connect(ctx context.Context, handler InboundHandler) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if a.hooks.probe != nil {
		if err := a.hooks.probe(ctx); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return nil
}

func (a *baseAdapter) VerifyWebhook(ctx context.Context, req *http.Request) (*VerifiedWebhook, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is nil", ErrVerification)
	}
	if a.hooks.verify == nil {
		return nil, fmt.Errorf("%w: %s webhook verification is not configured", ErrVerification, a.cfg.Platform)
	}
	verified, err := a.hooks.verify(ctx, req)
	if err != nil {
		return nil, err
	}
	if verified == nil {
		return nil, fmt.Errorf("%w: empty verification result", ErrVerification)
	}
	if verified.Platform == "" {
		verified.Platform = a.cfg.Platform
	}
	return verified, nil
}

func (a *baseAdapter) ParseInbound(ctx context.Context, webhook *VerifiedWebhook) ([]InboundMessage, error) {
	if webhook == nil {
		return nil, fmt.Errorf("%w: webhook is nil", ErrBadWebhook)
	}
	if a.hooks.parse == nil {
		return nil, fmt.Errorf("%w: %s parser is not configured", ErrBadWebhook, a.cfg.Platform)
	}
	msgs, err := a.hooks.parse(ctx, webhook)
	if err != nil {
		return nil, err
	}
	for i := range msgs {
		if msgs[i].Platform == "" {
			msgs[i].Platform = a.cfg.Platform
		}
		if msgs[i].ApplicationID == "" {
			msgs[i].ApplicationID = a.cfg.ApplicationID
		}
		if msgs[i].TenantID == "" {
			msgs[i].TenantID = a.cfg.TenantID
		}
	}
	return msgs, nil
}

func (a *baseAdapter) SendReply(ctx context.Context, reply Reply) (*SendResult, error) {
	if a.hooks.sendReply == nil {
		return nil, fmt.Errorf("%w: %s send is not configured", ErrUnsupported, a.cfg.Platform)
	}
	result, err := a.hooks.sendReply(ctx, reply)
	if err != nil {
		return nil, err
	}
	if result != nil && result.Platform == "" {
		result.Platform = a.cfg.Platform
	}
	return result, nil
}

func (a *baseAdapter) StreamUpdate(ctx context.Context, update StreamUpdate) (*SendResult, error) {
	if a.hooks.streamUpdate != nil {
		result, err := a.hooks.streamUpdate(ctx, update)
		if err != nil {
			return nil, err
		}
		if result != nil && result.Platform == "" {
			result.Platform = a.cfg.Platform
		}
		return result, nil
	}
	return a.SendReply(ctx, Reply{
		Target:  update.Target,
		Content: firstNonEmpty(update.Content, update.Delta),
	})
}

func (a *baseAdapter) Close(ctx context.Context) error {
	if a.hooks.close != nil {
		return a.hooks.close(ctx)
	}
	return nil
}

// NewAdapter builds the platform adapter for cfg.Platform.
func NewAdapter(cfg Config) (Adapter, error) {
	cfg.Platform = strings.ToLower(strings.TrimSpace(cfg.Platform))
	cfg.ApplicationID = strings.TrimSpace(cfg.ApplicationID)
	if cfg.ApplicationID == "" {
		return nil, fmt.Errorf("%w: application id is required", ErrInvalidConfig)
	}
	switch cfg.Platform {
	case PlatformDiscord:
		return newDiscordAdapter(cfg), nil
	case PlatformSlack:
		return newSlackAdapter(cfg), nil
	case PlatformTelegram:
		return newTelegramAdapter(cfg), nil
	case PlatformFeishu:
		return newFeishuAdapter(cfg), nil
	case PlatformDingTalk:
		return newDingTalkAdapter(cfg), nil
	case PlatformWeChat:
		return newWeChatAdapter(cfg), nil
	case PlatformWeCom:
		return newWeComAdapter(cfg), nil
	case PlatformQQ:
		return newQQAdapter(cfg), nil
	case PlatformLine:
		return newLineAdapter(cfg), nil
	case PlatformIMessage:
		return newIMessageAdapter(cfg), nil
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedPlatform, cfg.Platform)
	}
}

func readRequestBody(req *http.Request) ([]byte, error) {
	if req == nil || req.Body == nil {
		return nil, fmt.Errorf("%w: request body is missing", ErrVerification)
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxWebhookBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxWebhookBodyBytes {
		return nil, fmt.Errorf("%w: body is too large", ErrVerification)
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

func verifyWithAuthn(
	ctx context.Context,
	req *http.Request,
	platform string,
	verifier authn.WebhookVerifier,
) (*VerifiedWebhook, error) {
	if verifier == nil {
		return nil, fmt.Errorf("%w: %s verifier is not configured", ErrVerification, platform)
	}
	body, err := readRequestBody(req)
	if err != nil {
		return nil, err
	}
	result, err := verifier.Verify(ctx, authn.NewRequest(req.Method, req.URL.Path, req.Header, body))
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrVerification, err.Error())
	}
	payload := body
	if result != nil && len(result.Payload) > 0 {
		payload = result.Payload
	}
	return &VerifiedWebhook{
		Platform:  platform,
		Payload:   append([]byte(nil), payload...),
		Timestamp: result.Timestamp,
		Headers:   req.Header.Clone(),
		Query:     cloneValues(req.URL.Query()),
		Method:    req.Method,
		Path:      req.URL.Path,
	}, nil
}

func cloneValues(in url.Values) url.Values {
	if in == nil {
		return nil
	}
	out := make(url.Values, len(in))
	for key, values := range in {
		out[key] = append([]string(nil), values...)
	}
	return out
}

func baseURL(cfg Config, fallback string) string {
	if raw := strings.TrimSpace(cfg.APIBaseURL); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return strings.TrimRight(fallback, "/")
}

func doJSON(
	ctx context.Context,
	client *http.Client,
	method, targetURL string,
	headers map[string]string,
	body any,
) (int, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		if strings.TrimSpace(key) != "" {
			req.Header.Set(key, value)
		}
	}
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if len(payload) > maxResponseBodyBytes {
		return resp.StatusCode, nil, fmt.Errorf("%w: response body is too large", ErrSendFailed)
	}
	return resp.StatusCode, payload, nil
}

func jsonObject(raw []byte) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return nil, fmt.Errorf("%w: payload is not a JSON object", ErrBadWebhook)
	}
	return out, nil
}

func stringAt(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			if text, ok := value.(string); ok && text != "" {
				return text
			}
			if number, ok := value.(float64); ok {
				return trimFloat(number)
			}
		}
	}
	return ""
}

func objectAt(m map[string]any, keys ...string) map[string]any {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			if obj, ok := value.(map[string]any); ok {
				return obj
			}
		}
	}
	return nil
}

func arrayAt(m map[string]any, keys ...string) []any {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			if arr, ok := value.([]any); ok {
				return arr
			}
		}
	}
	return nil
}

func boolAt(m map[string]any, key string) bool {
	if value, ok := m[key]; ok {
		if b, ok := value.(bool); ok {
			return b
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func trimFloat(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%g", value)
}

func responseJSON(payload any) ([]byte, error) { return json.Marshal(payload) }

func errorFromStatus(platform string, status int, raw []byte) error {
	detail := strings.TrimSpace(string(raw))
	if len(detail) > 200 {
		detail = detail[:200]
	}
	return fmt.Errorf("%w: %s returned HTTP %d: %s", ErrSendFailed, platform, status, detail)
}

func deriveWechatWebhookToken(botToken string) string {
	mac := hmac.New(sha256.New, []byte(botToken))
	mac.Write([]byte("lobehub:wechat-webhook"))
	return hex.EncodeToString(mac.Sum(nil))
}

// tokenCache caches a bearer token with expiry for platform APIs.
type tokenCache struct {
	mu      sync.Mutex
	value   string
	expires time.Time
	fetch   func(ctx context.Context) (token string, ttl time.Duration, err error)
	clock   func() time.Time
}

func newTokenCache(clock func() time.Time, fetch func(ctx context.Context) (string, time.Duration, error)) *tokenCache {
	if clock == nil {
		clock = time.Now
	}
	return &tokenCache{clock: clock, fetch: fetch}
}

func (c *tokenCache) get(ctx context.Context) (string, error) {
	if c == nil || c.fetch == nil {
		return "", fmt.Errorf("%w: token fetch is not configured", ErrInvalidConfig)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	if c.value != "" && (c.expires.IsZero() || now.Before(c.expires)) {
		return c.value, nil
	}
	token, ttl, err := c.fetch(ctx)
	if err != nil {
		return "", err
	}
	c.value = token
	if ttl > 0 {
		c.expires = now.Add(ttl)
	}
	return token, nil
}

// DesktopBridge models the iMessage desktop bridge calls used by the adapter.
type DesktopBridge interface {
	Call(ctx context.Context, config Config, apiName string, payload map[string]any) (json.RawMessage, error)
}

// ErrDesktopUnavailable is returned when no desktop bridge is configured.
var ErrDesktopUnavailable = errors.New("gateway/bot: iMessage desktop bridge is not configured")

// signQQWebhookResponse mirrors packages/chat-adapter-qq/src/crypto.ts: the
// Ed25519 seed is the 32-byte repeat of the client secret and the signed
// message is event_ts || plain_token.
func signQQWebhookResponse(eventTS, plainToken, clientSecret string) string {
	if clientSecret == "" {
		return ""
	}
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = clientSecret[i%len(clientSecret)]
	}
	private := ed25519.NewKeyFromSeed(seed)
	return hex.EncodeToString(ed25519.Sign(private, []byte(eventTS+plainToken)))
}
