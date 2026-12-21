package mcp

import (
	"context"
	"io"
)

// DeviceStdioRequest identifies a remote device's MCP stdio process.
type DeviceStdioRequest struct {
	UserID      string
	WorkspaceID string
	DeviceID    string
	Command     string
	Args        []string
	Env         map[string]string
}

// DeviceStdioRelay is the reserved seam for a remote device Stdio Relay. A
// gateway adapter may open a duplex stream and hand it to NewStdioTransport.
// This package deliberately does not implement device tunnels, process
// management or gateway routing.
type DeviceStdioRelay interface {
	OpenStdio(ctx context.Context, request DeviceStdioRequest) (io.ReadWriteCloser, error)
}
