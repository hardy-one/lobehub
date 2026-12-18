package agentidentity

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// WebhookEventScope identifies one provider webhook delivery
// (apps/server/src/services/redis/agentIdentity.ts:13).
type WebhookEventScope struct {
	EventID  string
	Provider string
}

// WebhookEventKey builds `webhook_event:v1:{provider}:{eventId}` under scope agentIdentity
// (apps/server/src/modules/Redis/keys.ts:376-377).
func WebhookEventKey(provider, eventID string) string {
	return "webhook_event:v1:" + provider + ":" + eventID
}

// Store implements the agentIdentity Redis domain
// (apps/server/src/services/redis/agentIdentity.ts:11-28).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentIdentity Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// ClaimWebhookEvent claims one webhook delivery for ttl using SET NX PX, degrading to
// a process-local claim when Redis is unavailable or fails
// (apps/server/src/services/redis/agentIdentity.ts:13-19, cache.ts:85-99).
func (s *Store) ClaimWebhookEvent(ctx context.Context, scope WebhookEventScope, ttl time.Duration) bool {
	return s.mgr.ClaimOnce(
		ctx,
		platformredis.ScopeAgentIdentity,
		WebhookEventKey(scope.Provider, scope.EventID),
		ttl,
	)
}

// ReleaseWebhookEvent gives back a claim after failed processing so a provider retry
// is not dropped (apps/server/src/services/redis/agentIdentity.ts:22-27, cache.ts:107-115).
func (s *Store) ReleaseWebhookEvent(ctx context.Context, scope WebhookEventScope) {
	s.mgr.ReleaseClaim(
		ctx,
		platformredis.ScopeAgentIdentity,
		WebhookEventKey(scope.Provider, scope.EventID),
	)
}
