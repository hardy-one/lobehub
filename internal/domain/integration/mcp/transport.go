package mcp

import "context"

// Transport is a bidirectional MCP JSON-RPC message transport. Send transmits
// one complete JSON-RPC message; Receive returns the next inbound message as a
// raw JSON-RPC payload. Both methods must be safe for concurrent use.
type Transport interface {
	Send(ctx context.Context, message []byte) error
	Receive(ctx context.Context) ([]byte, error)
	Close() error
}

// protocolVersionSetter is implemented by HTTP transports that carry the
// MCP-Protocol-Version request header after negotiation.
type protocolVersionSetter interface {
	SetProtocolVersion(version string)
}

// sensitiveValueProvider exposes transport-level credentials so the MCP
// client can redact any echo from an error or log.
type sensitiveValueProvider interface {
	SensitiveValues() []string
}

func setTransportProtocolVersion(transport Transport, version string) {
	if setter, ok := transport.(protocolVersionSetter); ok {
		setter.SetProtocolVersion(version)
	}
}

func transportSensitiveValues(transport Transport) []string {
	if provider, ok := transport.(sensitiveValueProvider); ok {
		return provider.SensitiveValues()
	}
	return nil
}

// mergeCancel derives a context canceled when either parent or closed
// finishes. The returned release function must be called by the request owner.
func mergeCancel(parent, closed context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(closed, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}
