package wiring

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const deviceOnlineWindow = 5 * time.Minute

// DeviceAdapter exposes scoped devices for the builtin-project tool.
type DeviceAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewDeviceAdapter creates the device catalog adapter.
func NewDeviceAdapter(db *sql.DB, opts ...DeviceAdapterOption) *DeviceAdapter {
	adapter := &DeviceAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

// DeviceAdapterOption customizes DeviceAdapter.
type DeviceAdapterOption func(*DeviceAdapter)

// WithDeviceClock overrides the clock used to classify device presence.
func WithDeviceClock(now func() time.Time) DeviceAdapterOption {
	return func(a *DeviceAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

func (a *DeviceAdapter) storeFor(scope tools.Scope, workspaceOnly bool) (*store.DeviceStore, error) {
	if err := dbReady(a.db); err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if workspaceOnly {
		if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
			workspaceID = &ws
		}
	}
	return store.NewDeviceStore(a.db, store.DeviceStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func (a *DeviceAdapter) toProjectDevice(
	scope tools.Scope,
	rec *store.DeviceRecord,
	personal bool,
) tools.ProjectDevice {
	name := rec.DeviceID
	if rec.FriendlyName != nil && strings.TrimSpace(*rec.FriendlyName) != "" {
		name = *rec.FriendlyName
	} else if rec.Hostname != nil && strings.TrimSpace(*rec.Hostname) != "" {
		name = *rec.Hostname
	}
	platform := ""
	if rec.Platform != nil {
		platform = *rec.Platform
	}
	online := false
	if !rec.LastSeenAt.IsZero() {
		online = a.now().Sub(rec.LastSeenAt) <= deviceOnlineWindow
	}
	owned := rec.UserID == strings.TrimSpace(scope.UserID)
	return tools.ProjectDevice{
		DeviceID:      rec.ID,
		Name:          name,
		Online:        online,
		OwnedByCaller: &owned,
		Personal:      personal,
		Platform:      platform,
	}
}

// ListSelectableDevices returns workspace devices (when in a workspace) plus
// the caller's personal devices marked personal.
func (a *DeviceAdapter) ListSelectableDevices(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.ProjectDevice, error) {
	devices := make([]tools.ProjectDevice, 0)
	seen := make(map[string]struct{})
	if strings.TrimSpace(scope.WorkspaceID) != "" {
		workspaceStore, err := a.storeFor(scope, true)
		if err != nil {
			return nil, err
		}
		rows, err := workspaceStore.ListWorkspace(ctx)
		if err != nil {
			return nil, mapIntegrationToolError(err)
		}
		for _, rec := range rows {
			if rec == nil {
				continue
			}
			devices = append(devices, a.toProjectDevice(scope, rec, false))
			seen[rec.ID] = struct{}{}
		}
	}
	personalStore, err := a.storeFor(scope, false)
	if err != nil {
		return nil, err
	}
	personalRows, err := personalStore.ListPersonal(ctx)
	if err != nil {
		return nil, mapIntegrationToolError(err)
	}
	for _, rec := range personalRows {
		if rec == nil {
			continue
		}
		if _, exists := seen[rec.ID]; exists {
			continue
		}
		devices = append(devices, a.toProjectDevice(scope, rec, true))
	}
	return devices, nil
}
