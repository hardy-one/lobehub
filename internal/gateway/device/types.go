// Package device implements the bidirectional device tunnel and its routing
// surface for the native lobe-gateway.
package device

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	DefaultQueueSize   = 32
	DefaultCallTimeout = 30 * time.Second
	DefaultAuthTimeout = 10 * time.Second
)

var (
	ErrUnauthorized       = errors.New("device: authentication failed")
	ErrOffline            = errors.New("device: device is offline")
	ErrClosed             = errors.New("device: tunnel is closed")
	ErrSlowConsumer       = errors.New("device: outbound queue is full")
	ErrInvalidRequest     = errors.New("device: invalid request")
	ErrRequestTimeout     = errors.New("device: request timed out")
	ErrForbidden          = errors.New("device: operation is forbidden")
	ErrUnsupportedMethod  = errors.New("device: unsupported method")
	ErrTicketInvalid      = errors.New("device: invalid ticket")
	ErrAmbiguousTransport = errors.New("device: ambiguous transport parameters")
)

// Identity is the trusted identity established by a device tunnel handshake.
// WorkspaceID is empty for personal connections.
type Identity struct {
	UserID        string
	WorkspaceID   string
	DeviceID      string
	ConnectionID  string
	Hostname      string
	Platform      string
	Channel       string
	ClientVersion string
	ConnectedAt   time.Time
	Capabilities  json.RawMessage
}

// ConnectParams comes from trusted connection metadata (WS query or the gRPC
// auth payload). Token claims still have to match these values.
type ConnectParams struct {
	UserID        string
	WorkspaceID   string
	DeviceID      string
	ConnectionID  string
	Hostname      string
	Platform      string
	Channel       string
	ClientVersion string
}

// Target selects one online tunnel. Empty ConnectionID or Channel widens the
// candidate set; the registry selects the newest matching connection.
type Target struct {
	UserID       string
	WorkspaceID  string
	DeviceID     string
	ConnectionID string
	Channel      string
	ClientKinds  []string
}

// RPCResult is the opaque result returned by a device-side RPC dispatcher.
type RPCResult struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// DeviceStatus is the public list entry for online devices.
type DeviceStatus struct {
	DeviceID string         `json:"deviceId"`
	Hostname string         `json:"hostname,omitempty"`
	Platform string         `json:"platform,omitempty"`
	Channels []ChannelState `json:"channels"`
}

// ChannelState describes one live channel on a device.
type ChannelState struct {
	Channel       string    `json:"channel,omitempty"`
	ConnectionID  string    `json:"connectionId"`
	ConnectedAt   time.Time `json:"connectedAt"`
	ClientVersion string    `json:"clientVersion,omitempty"`
}
