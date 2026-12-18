package mcpdevicerelay

import (
	"context"
	"slices"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// FeaturesTTL matches FEATURES_TTL_MS = 60s in apps/server/src/services/redis/mcpDeviceRelay.ts.
	FeaturesTTL = 60 * time.Second
	// TargetTTL matches TARGET_TTL_MS = 15s in mcpDeviceRelay.ts.
	TargetTTL = 15 * time.Second
)

// FeaturesScope identifies a device client's reported MCP features cache entry.
type FeaturesScope struct {
	UserID      string
	WorkspaceID string
	DeviceID    string
	ClientKinds []string
}

// TargetScope identifies a connector's resolved MCP App view relay target.
type TargetScope struct {
	UserID      string
	WorkspaceID string
	ConnectorID string
	DeviceID    string
}

// RelayTargetEntry mirrors McpRelayTargetEntry in mcpDeviceRelay.ts.
type RelayTargetEntry struct {
	Apps        bool     `json:"apps"`
	ClientKinds []string `json:"clientKinds"`
	DeviceID    string   `json:"deviceId"`
	WorkspaceID string   `json:"workspaceId,omitempty"`
}

func poolOf(workspaceID string) string {
	if workspaceID == "" {
		return "personal"
	}
	return workspaceID
}

// FeaturesKey builds `mcp_device_features:v1:{userId}:{pool}:{deviceId}:{sortedClientKinds}`.
func FeaturesKey(scope FeaturesScope) string {
	sorted := slices.Clone(scope.ClientKinds)
	slices.Sort(sorted)
	return "mcp_device_features:v1:" + scope.UserID + ":" + poolOf(scope.WorkspaceID) + ":" + scope.DeviceID + ":" + strings.Join(sorted, ",")
}

// TargetKey builds `mcp_relay_target:v1:{userId}:{pool}:{connectorId}:{deviceId}`.
func TargetKey(scope TargetScope) string {
	return "mcp_relay_target:v1:" + scope.UserID + ":" + poolOf(scope.WorkspaceID) + ":" + scope.ConnectorID + ":" + scope.DeviceID
}

// Store implements the mcpDeviceRelay Redis domain (apps/server/src/services/redis/mcpDeviceRelay.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an mcpDeviceRelay Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// RememberFeatures caches a device client's MCP features for 60s.
// A nil *[]string (mirroring TS undefined) is not cached; an empty non-nil slice IS cached.
func (s *Store) RememberFeatures(
	ctx context.Context,
	scope FeaturesScope,
	fetch func(context.Context) (*[]string, error),
) (*[]string, error) {
	return platformredis.ReadThrough(
		ctx,
		s.mgr.ServiceClient(ctx, platformredis.ScopeSendPathCache),
		FeaturesKey(scope),
		fetch,
		platformredis.ReadThroughOptions[*[]string]{
			ShouldCache: func(v *[]string) bool { return v != nil },
			TTL:         FeaturesTTL,
		},
	)
}

// RememberTarget caches a connector's resolved relay target for 15s.
func (s *Store) RememberTarget(
	ctx context.Context,
	scope TargetScope,
	fetch func(context.Context) (RelayTargetEntry, error),
) (RelayTargetEntry, error) {
	return platformredis.ReadThrough(
		ctx,
		s.mgr.ServiceClient(ctx, platformredis.ScopeSendPathCache),
		TargetKey(scope),
		fetch,
		platformredis.ReadThroughOptions[RelayTargetEntry]{
			TTL: TargetTTL,
		},
	)
}
