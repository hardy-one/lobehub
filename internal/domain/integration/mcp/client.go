package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

// NegotiationMode selects protocol version negotiation.
type NegotiationMode string

const (
	// NegotiationAuto probes server/discover on HTTP transports and falls back
	// to the legacy initialize handshake when the method is not found.
	NegotiationAuto NegotiationMode = "auto"
	// NegotiationLegacy runs initialize directly.
	NegotiationLegacy NegotiationMode = "legacy"
	// NegotiationModern requires the server/discover handshake.
	NegotiationModern NegotiationMode = "modern"
)

// ModernNegotiationTransport is implemented by HTTP transports that can run
// the server/discover probe before falling back to initialize.
type ModernNegotiationTransport interface {
	SupportsModernNegotiation() bool
}

// ClientOptions configures an MCP Client.
type ClientOptions struct {
	ClientInfo            Implementation
	NegotiationMode       NegotiationMode
	ElicitationEnabled    bool
	Elicitation           *ElicitationService
	DefaultPendingTimeout time.Duration
	Secrets               []string
	NotificationHandler   func(ctx context.Context, method string, params json.RawMessage)
}

// Client is the Go-native MCP JSON-RPC 2.0 client.
type Client struct {
	transport      Transport
	rpc            *rpcClient
	redactor       *Redactor
	opts           ClientOptions
	elicitation    *ElicitationService
	defaultTimeout time.Duration

	initMu  sync.Mutex
	stateMu sync.RWMutex

	initialized        bool
	era                string
	protocolVersion    string
	serverCapabilities core.ServerCapabilities
	serverInfo         core.Implementation
	instructions       string

	legacyMu     sync.Mutex
	legacySeq    uint64
	activeLegacy *activeLegacyCall
}

type activeLegacyCall struct {
	ctx        context.Context
	service    *ElicitationService
	deadline   time.Time
	toolCallID string
	binding    string
}

// NewClient constructs an MCP client over transport. The client owns the
// connection lifecycle; callers should invoke Close when finished.
func NewClient(transport Transport, opts ClientOptions) *Client {
	if opts.ClientInfo.Name == "" {
		opts.ClientInfo = Implementation{Name: "lobehub-mcp-client", Version: "1.0.0"}
	}
	if opts.DefaultPendingTimeout <= 0 {
		opts.DefaultPendingTimeout = DefaultElicitationTimeout
	}
	service := opts.Elicitation
	if service == nil {
		service = NewElicitationService(ElicitationServiceOptions{
			DefaultTimeout: opts.DefaultPendingTimeout,
		})
	}
	secrets := append([]string(nil), opts.Secrets...)
	secrets = append(secrets, transportSensitiveValues(transport)...)
	redactor := NewRedactor(secrets...)
	rpc := newRPCClient(transport)
	client := &Client{
		transport:      transport,
		rpc:            rpc,
		redactor:       redactor,
		opts:           opts,
		elicitation:    service,
		defaultTimeout: opts.DefaultPendingTimeout,
	}
	rpc.setRequestHandler("elicitation/create", client.handleLegacyElicitationRequest)
	if opts.NotificationHandler != nil {
		rpc.setNotificationHandler(opts.NotificationHandler)
	}
	return client
}

// Initialize negotiates the MCP protocol version and marks the client ready.
func (c *Client) Initialize(ctx context.Context) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	if c.Initialized() {
		return &Error{
			Kind:    ErrorKindFailedPrecondition,
			Op:      "initialize",
			Message: "MCP client is already initialized",
		}
	}
	mode := c.effectiveNegotiationMode()
	capabilities := c.clientCapabilities()

	if mode == NegotiationAuto || mode == NegotiationModern {
		modernVersion := core.LatestProtocolVersion
		envelope, err := json.Marshal(map[string]any{
			"_meta": map[string]any{
				core.ProtocolVersionMetaKey:    modernVersion,
				core.ClientInfoMetaKey:         c.opts.ClientInfo,
				core.ClientCapabilitiesMetaKey: capabilities,
			},
		})
		if err != nil {
			return internalError("initialize")
		}
		resultRaw, discoverErr := c.rpc.Request(ctx, "server/discover", envelope)
		if discoverErr != nil {
			if mode == NegotiationAuto && isLegacyDiscoverySignal(discoverErr) {
				return c.initializeLegacy(ctx, capabilities)
			}
			return c.mapError("server/discover", discoverErr)
		}
		discover, decodeErr := core.DecodeDiscoverResult(resultRaw)
		if decodeErr != nil {
			if mode == NegotiationAuto {
				return c.initializeLegacy(ctx, capabilities)
			}
			return protocolError("initialize", "invalid MCP server/discover result")
		}
		negotiated, ok := core.NegotiateModernVersion(discover.SupportedVersions)
		if !ok {
			if mode == NegotiationAuto {
				return c.initializeLegacy(ctx, capabilities)
			}
			return protocolError("initialize", "MCP protocol version negotiation failed")
		}
		c.commitInitialized("modern", negotiated, discover.Capabilities, Implementation{}, discover.Instructions)
		setTransportProtocolVersion(c.transport, negotiated)
		return nil
	}
	return c.initializeLegacy(ctx, capabilities)
}

func (c *Client) initializeLegacy(ctx context.Context, capabilities ClientCapabilities) error {
	paramsRaw, err := json.Marshal(core.InitializeParams{
		ProtocolVersion: core.LatestLegacyProtocolVersion,
		Capabilities:    capabilities,
		ClientInfo:      c.opts.ClientInfo,
	})
	if err != nil {
		return internalError("initialize")
	}
	resultRaw, requestErr := c.rpc.Request(ctx, "initialize", paramsRaw)
	if requestErr != nil {
		return c.mapError("initialize", requestErr)
	}
	result, decodeErr := core.DecodeInitializeResult(resultRaw)
	if decodeErr != nil {
		return protocolError("initialize", "invalid MCP initialize result")
	}
	negotiated, ok := core.NegotiateLegacyVersion(result.ProtocolVersion)
	if !ok {
		return protocolError("initialize", "MCP protocol version negotiation failed")
	}
	setTransportProtocolVersion(c.transport, negotiated)
	if notifyErr := c.rpc.Notify(ctx, "notifications/initialized", nil); notifyErr != nil {
		return c.mapError("initialize", notifyErr)
	}
	c.commitInitialized("legacy", negotiated, result.Capabilities, result.ServerInfo, result.Instructions)
	return nil
}

func (c *Client) commitInitialized(
	era string,
	version string,
	capabilities ServerCapabilities,
	serverInfo Implementation,
	instructions string,
) {
	c.stateMu.Lock()
	c.initialized = true
	c.era = era
	c.protocolVersion = version
	c.serverCapabilities = capabilities
	c.serverInfo = serverInfo
	c.instructions = instructions
	c.stateMu.Unlock()
}

func (c *Client) effectiveNegotiationMode() NegotiationMode {
	switch c.opts.NegotiationMode {
	case NegotiationAuto, NegotiationLegacy, NegotiationModern:
		return c.opts.NegotiationMode
	default:
		if marker, ok := c.transport.(ModernNegotiationTransport); ok && marker.SupportsModernNegotiation() {
			return NegotiationAuto
		}
		return NegotiationLegacy
	}
}

func (c *Client) clientCapabilities() ClientCapabilities {
	if !c.opts.ElicitationEnabled {
		return ClientCapabilities{}
	}
	return ClientCapabilities{
		Elicitation: &ElicitationCapability{
			Form: &core.FormCapability{},
			URL:  &core.URLCapability{},
		},
	}
}

// Initialized reports whether Initialize completed.
func (c *Client) Initialized() bool {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.initialized
}

// Era returns "modern", "legacy" or "" before initialization.
func (c *Client) Era() string {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.era
}

// ProtocolVersion returns the negotiated protocol version.
func (c *Client) ProtocolVersion() string {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.protocolVersion
}

// ServerCapabilities returns the negotiated server capabilities.
func (c *Client) ServerCapabilities() ServerCapabilities {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.serverCapabilities
}

// ServerInfo returns the server implementation reported by initialize.
func (c *Client) ServerInfo() Implementation {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.serverInfo
}

// Instructions returns the optional server instructions.
func (c *Client) Instructions() string {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.instructions
}

// Elicitation returns the elicitation service bound to this client.
func (c *Client) Elicitation() *ElicitationService {
	return c.elicitation
}

// Close closes the transport and fails all pending requests.
func (c *Client) Close() error {
	c.stateMu.Lock()
	c.initialized = false
	c.stateMu.Unlock()
	return c.rpc.Close()
}

func (c *Client) ensureInitialized(op string) error {
	if c.Initialized() {
		return nil
	}
	return &Error{
		Kind:    ErrorKindFailedPrecondition,
		Op:      op,
		Message: "MCP client is not initialized",
	}
}

// rawRequest sends a request, injecting the modern per-request _meta envelope
// when applicable, and returns raw JSON-RPC errors to the caller.
func (c *Client) rawRequest(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if err := c.ensureInitialized(method); err != nil {
		return nil, err
	}
	if c.Era() == "modern" {
		injected, err := c.injectModernEnvelope(params)
		if err != nil {
			return nil, err
		}
		params = injected
	}
	return c.rpc.Request(ctx, method, params)
}

func (c *Client) request(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	result, err := c.rawRequest(ctx, method, params)
	if err != nil {
		return nil, c.mapError(method, err)
	}
	return result, nil
}

func (c *Client) injectModernEnvelope(params json.RawMessage) (json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(params)) > 0 {
		decoded, err := core.DecodeObject(params)
		if err != nil {
			return nil, invalidArgumentError("request", "MCP request params must be a JSON object")
		}
		obj = decoded
	}
	meta := map[string]json.RawMessage{}
	if existing, ok := obj["_meta"]; ok && !core.IsNullRaw(existing) {
		decoded, err := core.DecodeObject(existing)
		if err != nil {
			return nil, invalidArgumentError("request", "MCP request _meta must be a JSON object")
		}
		meta = decoded
	}
	envelope := map[string]json.RawMessage{
		core.ProtocolVersionMetaKey:    mustMarshal(c.ProtocolVersion()),
		core.ClientInfoMetaKey:         mustMarshal(c.opts.ClientInfo),
		core.ClientCapabilitiesMetaKey: mustMarshal(c.clientCapabilities()),
	}
	for key, value := range envelope {
		if _, exists := meta[key]; !exists {
			meta[key] = value
		}
	}
	obj["_meta"] = mustMarshal(meta)
	encoded, err := json.Marshal(obj)
	if err != nil {
		return nil, internalError("request")
	}
	return encoded, nil
}

func mustMarshal(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("null")
	}
	return raw
}

func (c *Client) mapError(op string, err error) *Error {
	if err == nil {
		return nil
	}
	var mcpErr *Error
	if errors.As(err, &mcpErr) && mcpErr != nil {
		copied := *mcpErr
		if copied.Op == "" {
			copied.Op = op
		}
		return sanitizeError(&copied, c.redactor)
	}
	var rpcErr *jsonRPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return sanitizeError(&Error{
			Kind:    ErrorKindProtocol,
			Op:      op,
			Code:    rpcErr.code,
			Message: "MCP protocol error",
		}, c.redactor)
	}
	return sanitizeError(normalizeError(op, err), c.redactor)
}

func isLegacyDiscoverySignal(err error) bool {
	var rpcErr *jsonRPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return true
	}
	var mcpErr *Error
	return errors.As(err, &mcpErr) && mcpErr != nil &&
		mcpErr.Kind == ErrorKindProtocol && mcpErr.Code >= 400 && mcpErr.Code < 500
}
