package mcpbridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	ConnectionHTTP  = "http"
	ConnectionStdio = "stdio"
	ConnectionCloud = "cloud"
)

// CloudTarget identifies a cloud-hosted MCP connector endpoint.
type CloudTarget struct {
	ConnectorID string
	Endpoint    string
	Headers     map[string]string
}

// CloudEndpoint is the resolved cloud MCP endpoint and auth headers.
type CloudEndpoint struct {
	Endpoint string
	Headers  http.Header
}

// CloudResolver resolves cloud MCP connector configuration.
type CloudResolver interface {
	ResolveCloud(ctx context.Context, target CloudTarget) (CloudEndpoint, error)
}

// HandshakeRequest asks the bridge to open a transport and complete the MCP
// initialize/server/discover negotiation plus tools/list.
type HandshakeRequest struct {
	ConnectionType  string
	Endpoint        string
	Headers         map[string]string
	Secrets         []string
	Stdio           *mcp.DeviceStdioRequest
	StdioRelay      mcp.DeviceStdioRelay
	Cloud           *CloudTarget
	CloudResolver   CloudResolver
	SSRFConfig      *ssrf.Config
	NegotiationMode mcp.NegotiationMode
	MaxPages        int
	ClientInfo      mcp.Implementation
}

// HandshakeResult is the negotiated remote MCP server description.
type HandshakeResult struct {
	Era             string                  `json:"era,omitempty"`
	ProtocolVersion string                  `json:"protocolVersion,omitempty"`
	ServerInfo      core.Implementation     `json:"serverInfo"`
	Capabilities    core.ServerCapabilities `json:"capabilities"`
	Instructions    string                  `json:"instructions,omitempty"`
	Tools           []core.Tool             `json:"tools"`
}

// Session owns the negotiated MCP client and underlying transport.
type Session struct {
	Client *mcp.Client
	Result HandshakeResult
}

// Close closes the MCP session/transport.
func (s *Session) Close() error {
	if s == nil || s.Client == nil {
		return nil
	}
	return s.Client.Close()
}

// Handshake opens the requested transport, initializes the MCP client using
// the existing L3 mcp.Client implementation and lists the server tools.
func Handshake(ctx context.Context, req HandshakeRequest) (*Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	connType := strings.ToLower(strings.TrimSpace(req.ConnectionType))
	if connType == "" {
		connType = ConnectionHTTP
	}
	var (
		transport mcp.Transport
		mode      = req.NegotiationMode
		err       error
	)
	switch connType {
	case ConnectionStdio:
		if req.StdioRelay == nil {
			return nil, fmt.Errorf("%w: stdio relay is not configured", ErrDeviceTunnelUnavailable)
		}
		if req.Stdio == nil {
			return nil, fmt.Errorf("%w: stdio request is required", ErrInvalidStdioRequest)
		}
		stream, openErr := req.StdioRelay.OpenStdio(ctx, *req.Stdio)
		if openErr != nil {
			return nil, openErr
		}
		transport = mcp.NewStdioTransport(stream)
		if mode == "" {
			mode = mcp.NegotiationLegacy
		}
	case ConnectionCloud:
		target := CloudTarget{}
		if req.Cloud != nil {
			target = *req.Cloud
		}
		endpoint := strings.TrimSpace(target.Endpoint)
		headers := cloneHeaders(target.Headers)
		if req.CloudResolver != nil {
			resolved, resolveErr := req.CloudResolver.ResolveCloud(ctx, target)
			if resolveErr != nil {
				return nil, resolveErr
			}
			if strings.TrimSpace(resolved.Endpoint) == "" {
				return nil, fmt.Errorf("%w: cloud MCP resolver returned an empty endpoint", ErrDeviceTunnelUnavailable)
			}
			endpoint = resolved.Endpoint
			headers = resolved.Headers
		}
		if endpoint == "" {
			return nil, fmt.Errorf("%w: cloud MCP endpoint is required", ErrInvalidStdioRequest)
		}
		transport, mode, err = buildHTTPTransport(ctx, endpoint, headers, req.SSRFConfig, mode)
	case ConnectionHTTP:
		transport, mode, err = buildHTTPTransport(ctx, req.Endpoint, cloneHeaders(req.Headers), req.SSRFConfig, mode)
	default:
		return nil, fmt.Errorf("%w: unsupported connection type %q", ErrInvalidStdioRequest, req.ConnectionType)
	}
	if err != nil {
		return nil, err
	}
	info := req.ClientInfo
	if info.Name == "" {
		info = mcp.Implementation{Name: "lobehub-native-gateway", Version: "1.0.0"}
	}
	client := mcp.NewClient(transport, mcp.ClientOptions{
		ClientInfo:      info,
		NegotiationMode: mode,
		Secrets:         append([]string(nil), req.Secrets...),
	})
	if err := client.Initialize(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	tools, err := client.ListAllTools(ctx, req.MaxPages)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	return &Session{
		Client: client,
		Result: HandshakeResult{
			Era:             client.Era(),
			ProtocolVersion: client.ProtocolVersion(),
			ServerInfo:      client.ServerInfo(),
			Capabilities:    client.ServerCapabilities(),
			Instructions:    client.Instructions(),
			Tools:           tools,
		},
	}, nil
}

func buildHTTPTransport(
	ctx context.Context,
	endpoint string,
	headers http.Header,
	cfg *ssrf.Config,
	mode mcp.NegotiationMode,
) (mcp.Transport, mcp.NegotiationMode, error) {
	endpoint = strings.TrimSpace(endpoint)
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, mode, fmt.Errorf("%w: invalid MCP endpoint URL", ErrInvalidStdioRequest)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, mode, fmt.Errorf("%w: MCP endpoint must use http or https", ErrInvalidStdioRequest)
	}
	if parsed.User != nil {
		return nil, mode, fmt.Errorf("%w: MCP endpoint must not contain credentials", ErrInvalidStdioRequest)
	}
	ssrfConfig := ssrf.ConfigFromEnv()
	if cfg != nil {
		ssrfConfig = *cfg
	}
	ssrfClient, err := ssrf.New(ssrfConfig)
	if err != nil {
		return nil, mode, err
	}
	if err := ssrfClient.ValidateURL(ctx, endpoint); err != nil {
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, mode, fmt.Errorf("mcp endpoint blocked by SSRF policy: %w", err)
		}
		return nil, mode, err
	}
	if strings.HasSuffix(strings.ToLower(parsed.Path), "/sse") {
		transport, err := mcp.NewSSETransport(mcp.SSETransportOptions{
			Endpoint: endpoint,
			Client:   ssrfClient.HTTPClient(),
			Headers:  headers,
		})
		if err != nil {
			return nil, mode, err
		}
		if mode == "" {
			mode = mcp.NegotiationLegacy
		}
		return transport, mode, nil
	}
	transport, err := mcp.NewStreamableHTTPTransport(mcp.HTTPTransportOptions{
		Endpoint: endpoint,
		Client:   ssrfClient.HTTPClient(),
		Headers:  headers,
	})
	if err != nil {
		return nil, mode, err
	}
	if mode == "" {
		mode = mcp.NegotiationAuto
	}
	return transport, mode, nil
}

func cloneHeaders(input map[string]string) http.Header {
	headers := make(http.Header, len(input))
	for key, value := range input {
		if strings.TrimSpace(key) != "" {
			headers.Set(key, value)
		}
	}
	return headers
}
