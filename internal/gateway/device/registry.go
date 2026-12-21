package device

import (
	"sort"
	"sync"
	"time"
)

// Registry tracks online, authenticated device connections. Operations are
// safe for concurrent HTTP, WS, gRPC, and stream shutdown use.
type Registry struct {
	mu     sync.RWMutex
	conns  map[*Connection]struct{}
	now    func() time.Time
	closed bool
}

// RegistryOption customizes a Registry.
type RegistryOption func(*Registry)

// WithRegistryClock injects a clock for connection timestamps.
func WithRegistryClock(now func() time.Time) RegistryOption {
	return func(r *Registry) {
		if now != nil {
			r.now = now
		}
	}
}

// NewRegistry builds an empty online-device registry.
func NewRegistry(opts ...RegistryOption) *Registry {
	r := &Registry{
		conns: make(map[*Connection]struct{}),
		now:   time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

func samePrincipal(a, b Identity) bool {
	return a.UserID == b.UserID &&
		a.WorkspaceID == b.WorkspaceID
}

// Register adds conn and replaces an existing connection with the same device
// and connection id (for example after a client reconnect).
func (r *Registry) Register(conn *Connection) {
	if r == nil || conn == nil {
		return
	}
	if conn.identity.ConnectedAt.IsZero() {
		conn.identity.ConnectedAt = r.now().UTC()
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		conn.Close(ErrClosed)
		return
	}
	var replaced []*Connection
	for existing := range r.conns {
		if !samePrincipal(existing.identity, conn.identity) {
			continue
		}
		if existing.identity.ConnectionID != conn.identity.ConnectionID {
			continue
		}
		replaced = append(replaced, existing)
		delete(r.conns, existing)
	}
	r.conns[conn] = struct{}{}
	r.mu.Unlock()
	for _, old := range replaced {
		old.Close(ErrClosed)
	}
}

// Unregister removes conn. It is idempotent and is called on every tunnel exit.
func (r *Registry) Unregister(conn *Connection) {
	if r == nil || conn == nil {
		return
	}
	r.mu.Lock()
	delete(r.conns, conn)
	r.mu.Unlock()
}

func matchTarget(identity Identity, target Target) bool {
	if target.DeviceID == "" || identity.DeviceID != target.DeviceID {
		return false
	}
	if target.ConnectionID != "" && identity.ConnectionID != target.ConnectionID {
		return false
	}
	if target.Channel != "" && identity.Channel != target.Channel {
		return false
	}
	if len(target.ClientKinds) > 0 {
		matched := false
		for _, kind := range target.ClientKinds {
			if kind == identity.Channel {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if target.WorkspaceID != "" {
		return identity.WorkspaceID == target.WorkspaceID
	}
	return identity.WorkspaceID == "" && identity.UserID == target.UserID
}

// Find selects the newest online connection matching target.
func (r *Registry) Find(target Target) (*Connection, error) {
	if r == nil {
		return nil, ErrOffline
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var selected *Connection
	for conn := range r.conns {
		if !conn.isOpen() || !matchTarget(conn.identity, target) {
			continue
		}
		if selected == nil || conn.identity.ConnectedAt.After(selected.identity.ConnectedAt) {
			selected = conn
		}
	}
	if selected == nil {
		return nil, ErrOffline
	}
	return selected, nil
}

// List returns grouped online device status for the requested principal.
func (r *Registry) List(userID, workspaceID string) []DeviceStatus {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	byDevice := make(map[string]*DeviceStatus)
	for conn := range r.conns {
		if !conn.isOpen() {
			continue
		}
		if workspaceID != "" {
			if conn.identity.WorkspaceID != workspaceID {
				continue
			}
		} else if conn.identity.WorkspaceID != "" || conn.identity.UserID != userID {
			continue
		}
		status := byDevice[conn.identity.DeviceID]
		if status == nil {
			status = &DeviceStatus{
				DeviceID: conn.identity.DeviceID,
				Hostname: conn.identity.Hostname,
				Platform: conn.identity.Platform,
			}
			byDevice[conn.identity.DeviceID] = status
		}
		if status.Hostname == "" {
			status.Hostname = conn.identity.Hostname
		}
		if status.Platform == "" {
			status.Platform = conn.identity.Platform
		}
		status.Channels = append(status.Channels, ChannelState{
			Channel:       conn.identity.Channel,
			ConnectionID:  conn.identity.ConnectionID,
			ConnectedAt:   conn.identity.ConnectedAt,
			ClientVersion: conn.identity.ClientVersion,
		})
	}
	r.mu.RUnlock()

	result := make([]DeviceStatus, 0, len(byDevice))
	for _, status := range byDevice {
		sort.Slice(status.Channels, func(i, j int) bool {
			return status.Channels[i].ConnectedAt.After(status.Channels[j].ConnectedAt)
		})
		result = append(result, *status)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].DeviceID < result[j].DeviceID
	})
	return result
}

// CloseAll terminates every connection, used by graceful shutdown and tests.
func (r *Registry) CloseAll(err error) {
	if r == nil {
		return
	}
	if err == nil {
		err = ErrClosed
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	conns := make([]*Connection, 0, len(r.conns))
	for conn := range r.conns {
		conns = append(conns, conn)
	}
	r.conns = make(map[*Connection]struct{})
	r.mu.Unlock()
	for _, conn := range conns {
		conn.Close(err)
	}
}
