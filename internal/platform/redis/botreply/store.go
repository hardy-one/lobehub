package botreply

import (
	"context"
	"encoding/json"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ExpiryMargin matches EXPIRY_MARGIN_MS = 30 * 1000 in
// apps/server/src/services/redis/botReply.ts:11.
const ExpiryMargin = 30 * time.Second

// DingTalkSessionWebhook mirrors DingTalkSessionWebhook in
// apps/server/src/services/redis/botReply.ts:13-17.
type DingTalkSessionWebhook struct {
	// ExpiresAt is DingTalk's sessionWebhookExpiredTime in Unix milliseconds.
	ExpiresAt int64  `json:"expiresAt"`
	URL       string `json:"url"`
}

// DingTalkSessionWebhookKey builds `dingtalk_session_webhook:v1:{applicationId}:{threadId}`
// under scope botReply (apps/server/src/modules/Redis/keys.ts:184-185).
func DingTalkSessionWebhookKey(applicationID, threadID string) string {
	return "dingtalk_session_webhook:v1:" + applicationID + ":" + threadID
}

// Store implements the botReply Redis domain
// (apps/server/src/services/redis/botReply.ts:29-81).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a botReply Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// RememberDingTalkSessionWebhook stores a DingTalk sessionWebhook with TTL = expiresAt - now - 30s.
// Skips writing when TTL <= 0 or Redis is unavailable; swallows write errors
// (apps/server/src/services/redis/botReply.ts:30-48).
func (s *Store) RememberDingTalkSessionWebhook(
	ctx context.Context,
	applicationID, threadID string,
	webhook DingTalkSessionWebhook,
) {
	ttlMs := webhook.ExpiresAt - s.mgr.Clock().Now().UnixMilli() - ExpiryMargin.Milliseconds()
	if ttlMs <= 0 {
		return
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotReply)
	if client == nil {
		return
	}
	encoded, err := json.Marshal(webhook)
	if err != nil {
		return
	}
	_ = client.Set(
		ctx,
		DingTalkSessionWebhookKey(applicationID, threadID),
		string(encoded),
		time.Duration(ttlMs)*time.Millisecond,
	)
}

// GetDingTalkSessionWebhook reads the stored DingTalk sessionWebhook if valid and still
// outside the 30s expiry margin. Returns (nil, false) on miss, error, or malformed payload
// (apps/server/src/services/redis/botReply.ts:50-70).
func (s *Store) GetDingTalkSessionWebhook(
	ctx context.Context,
	applicationID, threadID string,
) (*DingTalkSessionWebhook, bool) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotReply)
	if client == nil {
		return nil, false
	}
	raw, ok, err := client.Get(ctx, DingTalkSessionWebhookKey(applicationID, threadID))
	if err != nil || !ok || raw == "" {
		return nil, false
	}
	var parsed struct {
		ExpiresAt *int64  `json:"expiresAt"`
		URL       *string `json:"url"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, false
	}
	if parsed.URL == nil || parsed.ExpiresAt == nil {
		return nil, false
	}
	if *parsed.ExpiresAt-ExpiryMargin.Milliseconds() <= s.mgr.Clock().Now().UnixMilli() {
		return nil, false
	}
	return &DingTalkSessionWebhook{
		ExpiresAt: *parsed.ExpiresAt,
		URL:       *parsed.URL,
	}, true
}

// ForgetDingTalkSessionWebhook deletes a rejected DingTalk sessionWebhook route,
// swallowing errors (apps/server/src/services/redis/botReply.ts:73-80).
func (s *Store) ForgetDingTalkSessionWebhook(ctx context.Context, applicationID, threadID string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotReply)
	if client == nil {
		return
	}
	_, _ = client.Del(ctx, DingTalkSessionWebhookKey(applicationID, threadID))
}
