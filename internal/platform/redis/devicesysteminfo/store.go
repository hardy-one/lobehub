package devicesysteminfo

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// DefaultMaxAge matches `maxAgeMs = 3 * 60 * 1000` in apps/server/src/services/redis/deviceSystemInfo.ts.
const DefaultMaxAge = 3 * time.Minute

// Scope identifies one routed device in a personal or workspace pool.
type Scope struct {
	UserID      string
	WorkspaceID string
	DeviceID    string
}

// DeviceSystemInfo mirrors DeviceSystemInfo in packages/device-gateway-client/src/types.ts.
type DeviceSystemInfo struct {
	Arch                   string   `json:"arch"`
	CPUCount               *int     `json:"cpuCount,omitempty"`
	CPUModel               string   `json:"cpuModel,omitempty"`
	DefaultShell           string   `json:"defaultShell,omitempty"`
	DesktopPath            string   `json:"desktopPath"`
	DiskTotalBytes         *int64   `json:"diskTotalBytes,omitempty"`
	DocumentsPath          string   `json:"documentsPath"`
	DownloadsPath          string   `json:"downloadsPath,omitempty"`
	HomePath               string   `json:"homePath"`
	MemoryTotalBytes       *int64   `json:"memoryTotalBytes,omitempty"`
	MusicPath              string   `json:"musicPath,omitempty"`
	PicturesPath           string   `json:"picturesPath,omitempty"`
	SupportedAgentRuntimes []string `json:"supportedAgentRuntimes,omitempty"`
	SupportedMcpFeatures   []string `json:"supportedMcpFeatures,omitempty"`
	SupportedToolCallTypes []string `json:"supportedToolCallTypes,omitempty"`
	SupportedTools         []string `json:"supportedTools,omitempty"`
	UserDataPath           string   `json:"userDataPath"`
	VideosPath             string   `json:"videosPath,omitempty"`
	WorkingDirectory       string   `json:"workingDirectory"`
}

func poolOf(workspaceID string) string {
	if workspaceID == "" {
		return "personal"
	}
	return workspaceID
}

// Key builds `device_system_info:v1:{userId}:{pool}:{deviceId}` under scope sendPathCache.
func Key(scope Scope) string {
	return "device_system_info:v1:" + scope.UserID + ":" + poolOf(scope.WorkspaceID) + ":" + scope.DeviceID
}

// Store implements the deviceSystemInfo Redis domain (apps/server/src/services/redis/deviceSystemInfo.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a deviceSystemInfo Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Remember serves fetch(ctx) from Redis for maxAge (defaults to 3m when <= 0).
// A nil *DeviceSystemInfo result (mirroring TS undefined) is never cached.
func (s *Store) Remember(
	ctx context.Context,
	scope Scope,
	fetch func(context.Context) (*DeviceSystemInfo, error),
	maxAge time.Duration,
) (*DeviceSystemInfo, error) {
	if maxAge <= 0 {
		maxAge = DefaultMaxAge
	}
	return platformredis.ReadThrough(
		ctx,
		s.mgr.ServiceClient(ctx, platformredis.ScopeSendPathCache),
		Key(scope),
		fetch,
		platformredis.ReadThroughOptions[*DeviceSystemInfo]{
			ShouldCache: func(v *DeviceSystemInfo) bool { return v != nil },
			TTL:         maxAge,
		},
	)
}
