package inboundwebhook

import (
	"context"
	"strconv"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// DeliveryWindowSeconds matches DELIVERY_WINDOW_SECONDS = 60 in inboundWebhook.ts.
	DeliveryWindowSeconds = 60
	// DeliveryKeyTTL is DELIVERY_WINDOW_SECONDS * 2 = 120s.
	DeliveryKeyTTL = 2 * DeliveryWindowSeconds * time.Second
	// MemberCountTTL matches MEMBER_COUNT_TTL_MS = 5min in inboundWebhook.ts.
	MemberCountTTL = 5 * time.Minute

	WakeWindowTTL  = 10 * time.Second
	CheckTTL       = 30 * time.Second
	MaintenanceTTL = 60 * time.Second
	SweepTTL       = 60 * time.Second
)

// Key builders under scope inboundWebhook (namespace inbound-webhook).
func WakeKey(id string) string        { return "wake:v1:" + id }
func CheckKey(id string) string       { return "check:v1:" + id }
func MaintenanceKey(id string) string { return "maintenance:v1:" + id }
func SweepKey() string                { return "sweep:v1:slot" }
func MembersKey(workspaceID string) string {
	return "members:v1:" + workspaceID
}
func DeliveriesKey(scope string, minute int64) string {
	return "deliveries:v2:" + scope + ":" + strconv.FormatInt(minute, 10)
}

// Store implements the inboundWebhook Redis domain (apps/server/src/services/redis/inboundWebhook.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an inboundWebhook Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// CountDelivery increments the scope's fixed 1-minute delivery counter, setting a 120s TTL
// via SET 0 EX 120 NX before INCR so a crash never leaves the counter without an expiry.
// Returns (0, false, nil) when Redis is unavailable.
func (s *Store) CountDelivery(ctx context.Context, scope string) (int64, bool, error) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeInboundWebhook)
	if client == nil {
		return 0, false, nil
	}
	minute := s.mgr.Clock().Now().UnixMilli() / (DeliveryWindowSeconds * 1000)
	key := DeliveriesKey(scope, minute)
	if _, err := client.SetNX(ctx, key, "0", DeliveryKeyTTL); err != nil {
		return 0, false, err
	}
	count, err := client.Incr(ctx, key)
	if err != nil {
		return 0, false, err
	}
	return count, true, nil
}

// WorkspaceMemberCount caches the workspace's active member count for 5 minutes.
func (s *Store) WorkspaceMemberCount(
	ctx context.Context,
	workspaceID string,
	read func(context.Context) (int, error),
) (int, error) {
	return platformredis.ReadThrough(
		ctx,
		s.mgr.ServiceClient(ctx, platformredis.ScopeInboundWebhook),
		MembersKey(workspaceID),
		read,
		platformredis.ReadThroughOptions[int]{
			TTL: MemberCountTTL,
		},
	)
}

// ClaimWakeWindow claims a 10s wake debounce lease (falls back to process-local claim).
func (s *Store) ClaimWakeWindow(ctx context.Context, id string) bool {
	return s.mgr.ClaimOnce(ctx, platformredis.ScopeInboundWebhook, WakeKey(id), WakeWindowTTL)
}

// ClaimCheck claims a 30s manual check lease.
func (s *Store) ClaimCheck(ctx context.Context, id string) bool {
	return s.mgr.ClaimOnce(ctx, platformredis.ScopeInboundWebhook, CheckKey(id), CheckTTL)
}

// ClaimMaintenance claims a 60s maintenance lease.
func (s *Store) ClaimMaintenance(ctx context.Context, id string) bool {
	return s.mgr.ClaimOnce(ctx, platformredis.ScopeInboundWebhook, MaintenanceKey(id), MaintenanceTTL)
}

// ClaimSweep claims the 60s sweep slot lease.
func (s *Store) ClaimSweep(ctx context.Context) bool {
	return s.mgr.ClaimOnce(ctx, platformredis.ScopeInboundWebhook, SweepKey(), SweepTTL)
}
