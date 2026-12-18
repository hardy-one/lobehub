// Package authn implements the native Go authentication and authorization
// verification layer for the five principal classes in
// docs/development/native-backend-migration-spec.md §5.1.
//
// Every verifier is pure logic with injectable ports: it never opens a
// database connection, Redis connection or outbound network socket. Request
// inputs are limited to method, path, headers, query and body; server-trusted
// edge facts (client IP/geo) and token verification keys are supplied
// explicitly by the caller.
package authn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// HeaderAPIKey is the tRPC scoped API key header (LOBE_CHAT_API_KEY_HEADER).
	HeaderAPIKey = "X-API-Key"
	// HeaderOIDCAuth is the tRPC/route-handler OIDC header (LOBE_CHAT_OIDC_AUTH_HEADER).
	HeaderOIDCAuth = "Oidc-Auth"
	// HeaderAuthorization carries Bearer API keys / OIDC tokens on OpenAPI and
	// device endpoints, and the internal JWT on async routes.
	HeaderAuthorization = "Authorization"
	// HeaderWorkspaceID is the caller-supplied workspace selector header.
	HeaderWorkspaceID = "X-Workspace-Id"
	// HeaderLobeChatAuth carries the KeyVaults-encrypted {userId} on async calls.
	HeaderLobeChatAuth = "X-lobe-chat-auth"
)

// Sentinel authentication errors. Verifiers wrap them with context so callers
// can use errors.Is while still reporting the specific failure.
var (
	ErrUnauthenticated    = errors.New("authn: unauthenticated")
	ErrInvalidCredential  = errors.New("authn: invalid credential")
	ErrExpired            = errors.New("authn: credential expired")
	ErrUserInactive       = errors.New("authn: user inactive")
	ErrForbidden          = errors.New("authn: forbidden")
	ErrMisconfigured      = errors.New("authn: misconfigured")
	ErrMissingSignature   = errors.New("authn: missing webhook signature")
	ErrStaleTimestamp     = errors.New("authn: stale webhook timestamp")
	ErrInvalidSignature   = errors.New("authn: invalid webhook signature")
	ErrReplayDetected     = errors.New("authn: replay detected")
	ErrUnsupportedSurface = errors.New("authn: credential type unsupported on this surface")
)

// Transport identifies the HTTP surface a credential arrived on. The Node
// baseline deliberately differs between them (header names, fallback order,
// allowed token kinds), so verifiers take the transport explicitly instead of
// collapsing everything into one generic middleware.
type Transport string

const (
	// TransportTRPC is /trpc/* (lambda / mobile / tools).
	TransportTRPC Transport = "trpc"
	// TransportRouteHandler is Hono /api/agent/webapi style route handlers.
	TransportRouteHandler Transport = "route_handler"
	// TransportOpenAPI is /api/v1/* and /mcp.
	TransportOpenAPI Transport = "openapi"
	// TransportDevice is /api/device/managed/*.
	TransportDevice Transport = "device"
	// TransportAsync is the server-to-server async tRPC surface.
	TransportAsync Transport = "async"
)

// Request is the transport-neutral view of an inbound request. Query, Params
// and Body are client-controlled input and must never be trusted for identity
// or server-only attribution fields.
type Request struct {
	Method string
	Path   string
	Header http.Header
	Query  url.Values
	Params map[string]string
	Body   []byte
}

// NewRequest builds a Request with defensive copies of mutable maps.
func NewRequest(method, path string, header http.Header, body []byte) Request {
	copiedHeader := make(http.Header, len(header))
	for k, values := range header {
		copiedHeader[k] = append([]string(nil), values...)
	}
	return Request{
		Method: method,
		Path:   path,
		Header: copiedHeader,
		Body:   append([]byte(nil), body...),
	}
}

// HeaderValue returns the trimmed first value of a request header.
func (r Request) HeaderValue(name string) string {
	return strings.TrimSpace(r.Header.Get(name))
}

// Cookie returns the named cookie from the Cookie header. Encoding is left to
// the caller/port; malformed cookie headers yield no cookie.
func (r Request) Cookie(name string) (string, bool) {
	httpReq := &http.Request{Header: r.Header}
	cookie, err := httpReq.Cookie(name)
	if err != nil || cookie == nil || cookie.Value == "" {
		return "", false
	}
	return cookie.Value, true
}

// BearerToken extracts a case-insensitive "Bearer <token>" Authorization value.
func (r Request) BearerToken() (string, bool) {
	raw := r.HeaderValue(HeaderAuthorization)
	if raw == "" {
		return "", false
	}
	const prefix = "bearer "
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(raw[len(prefix):])
	if token == "" {
		return "", false
	}
	return token, true
}

// TruncateForAudit limits untrusted input used in error messages.
func TruncateForAudit(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "..."
}

// EdgeInfo holds request-origin facts located by a trusted server edge. It is
// passed to verifiers separately from Request so client-controlled body,
// query, params or headers can never populate ClientIP or ClientGeo.
type EdgeInfo struct {
	ClientIP  string
	ClientGeo *kernel.ClientGeo
}

func (e EdgeInfo) actorOptions() []kernel.ActorOption {
	if e.ClientIP == "" && e.ClientGeo == nil {
		return nil
	}
	return []kernel.ActorOption{kernel.WithEdgeClientInfo(e.ClientIP, e.ClientGeo)}
}

// NewActor builds a kernel.ActorContext from a verified principal and trusted
// edge information. It intentionally has no parameters for actingAgentId,
// spendOrigin or heteroOperationCapabilities: those are injected only by the
// server-side callers / verified token parsers that build their own options.
func NewActor(principal kernel.AuthenticatedPrincipal, edge EdgeInfo) (*kernel.ActorContext, error) {
	return kernel.NewActorContext(principal, edge.actorOptions()...)
}

// TrustedProxyConfig controls which peer addresses may supply forwarded client
// IP headers. When no trusted proxy matches, X-Forwarded-For and X-Real-IP are
// ignored entirely and only the TCP peer address is used.
type TrustedProxyConfig struct {
	TrustedCIDRs       []netip.Prefix
	ForwardedForHeader string
	RealIPHeader       string
}

// NewTrustedProxyConfig parses CIDR strings (single IPs become /32 or /128).
func NewTrustedProxyConfig(cidrs ...string) (TrustedProxyConfig, error) {
	cfg := TrustedProxyConfig{
		ForwardedForHeader: "X-Forwarded-For",
		RealIPHeader:       "X-Real-IP",
	}
	for _, raw := range cidrs {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			addr, addrErr := netip.ParseAddr(value)
			if addrErr != nil {
				return TrustedProxyConfig{}, fmt.Errorf("authn: invalid trusted proxy %q: %w", raw, addrErr)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		cfg.TrustedCIDRs = append(cfg.TrustedCIDRs, prefix.Masked())
	}
	return cfg, nil
}

// isTrustedPeer reports whether peer is within the configured proxy ranges.
func (c TrustedProxyConfig) isTrustedPeer(peer netip.Addr) bool {
	for _, prefix := range c.TrustedCIDRs {
		if prefix.Contains(peer) {
			return true
		}
	}
	return false
}

// ResolveClientIP returns the client IP seen by the server.
//   - With no trusted proxy matching peerAddr, forwarded headers are ignored.
//   - With a trusted peer, the left-most valid X-Forwarded-For entry wins, then
//     X-Real-IP, then the peer address, mirroring requestClientIP.ts but only
//     behind configured trusted proxies.
func (c TrustedProxyConfig) ResolveClientIP(peerAddr string, header http.Header) string {
	peer, err := parseIP(peerAddr)
	if err != nil {
		return ""
	}
	if !c.isTrustedPeer(peer) {
		return peer.String()
	}
	forwardedForHeader := c.ForwardedForHeader
	if forwardedForHeader == "" {
		forwardedForHeader = "X-Forwarded-For"
	}
	if raw := header.Get(forwardedForHeader); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if addr, parseErr := parseIP(part); parseErr == nil {
				return addr.String()
			}
		}
	}
	realIPHeader := c.RealIPHeader
	if realIPHeader == "" {
		realIPHeader = "X-Real-IP"
	}
	if raw := header.Get(realIPHeader); raw != "" {
		if addr, parseErr := parseIP(raw); parseErr == nil {
			return addr.String()
		}
	}
	return peer.String()
}

func parseIP(raw string) (netip.Addr, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return netip.Addr{}, errors.New("empty ip")
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.Trim(value, "[]")
	return netip.ParseAddr(value)
}

// GeoResolver is a trusted-edge port. Implementations may derive geography
// from a CDN/proxy integration the server trusts; it must never read a
// client-settable geo header itself.
type GeoResolver interface {
	ResolveClientGeo(ctx context.Context, req Request, clientIP string) (*kernel.ClientGeo, error)
}

// EdgeResolver assembles EdgeInfo from the TCP peer address, configured
// trusted proxies and an optional trusted geo port.
type EdgeResolver struct {
	Proxies TrustedProxyConfig
	Geo     GeoResolver
}

// Resolve computes trusted edge facts for a request.
func (r EdgeResolver) Resolve(ctx context.Context, req Request, peerAddr string) (EdgeInfo, error) {
	info := EdgeInfo{ClientIP: r.Proxies.ResolveClientIP(peerAddr, req.Header)}
	if r.Geo != nil {
		geo, err := r.Geo.ResolveClientGeo(ctx, req, info.ClientIP)
		if err != nil {
			return EdgeInfo{}, fmt.Errorf("authn: resolve client geo: %w", err)
		}
		info.ClientGeo = geo
	}
	return info, nil
}
