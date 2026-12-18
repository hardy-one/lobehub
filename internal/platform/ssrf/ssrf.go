// Package ssrf provides an HTTP client that blocks requests to loopback,
// private, link-local, cloud metadata, and otherwise non-public destinations.
//
// The protection mirrors the frozen TypeScript baseline in
// packages/ssrf-safe-fetch/policy.ts, packages/ssrf-safe-fetch/guardedFetch.ts,
// and apps/server/src/services/bot/platforms/publicUrlFetch.ts:
//
//   - every resolved address is validated before a connection is attempted;
//   - connections are pinned to the validated IP so DNS cannot be rebound
//     between validation and connect;
//   - every redirect hop is re-validated;
//   - schemes, timeout, redirect count, and response size are configurable.
//
// The safe transport deliberately ignores HTTP(S)_PROXY environment variables:
// routing through a proxy would hand DNS resolution to the proxy and defeat the
// connect-time address check. Deployments that require egress through a proxy
// should enforce the same policy at the proxy.
package ssrf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultTimeout               = 30 * time.Second
	defaultResponseHeaderTimeout = 15 * time.Second
	defaultDialTimeout           = 10 * time.Second
	defaultKeepAlive             = 30 * time.Second
	defaultMaxRedirects          = 5
)

// Environment variable names matching packages/ssrf-safe-fetch/policy.ts.
const (
	EnvAllowPrivateIP = "SSRF_ALLOW_PRIVATE_IP_ADDRESS"
	EnvAllowIPList    = "SSRF_ALLOW_IP_ADDRESS_LIST"
	EnvDenyIPList     = "SSRF_DENY_IP_ADDRESS_LIST"
)

var (
	// ErrBlocked is wrapped by every policy rejection, so callers can detect
	// an SSRF refusal with errors.Is(err, ssrf.ErrBlocked).
	ErrBlocked = errors.New("ssrf: request blocked")

	// ErrResponseTooLarge is returned when a response body exceeds
	// Config.MaxResponseBytes.
	ErrResponseTooLarge = errors.New("ssrf: response body exceeds maximum size")
)

// BlockedError describes a destination rejected by the SSRF policy.
type BlockedError struct {
	Host    string
	Address string
	Reason  string
}

func (e *BlockedError) Error() string {
	target := e.Host
	if e.Address != "" && e.Address != e.Host {
		if target == "" {
			target = e.Address
		} else {
			target = fmt.Sprintf("%s (%s)", target, e.Address)
		}
	}
	if target == "" {
		return fmt.Sprintf("ssrf: blocked: %s", e.Reason)
	}
	return fmt.Sprintf("ssrf: blocked %s: %s", target, e.Reason)
}

// Unwrap lets errors.Is(err, ErrBlocked) match.
func (e *BlockedError) Unwrap() error { return ErrBlocked }

// Config controls the SSRF policy and the underlying HTTP transport.
// Zero values select safe defaults: http/https only, 30s timeout, 5 redirects,
// no response body limit, and all non-public addresses denied.
type Config struct {
	// AllowedSchemes restricts URL schemes. Defaults to http and https.
	AllowedSchemes []string
	// Timeout applies to the entire request, including reading the response
	// body. Defaults to 30s.
	Timeout time.Duration
	// ResponseHeaderTimeout bounds waiting for response headers. Defaults to 15s.
	ResponseHeaderTimeout time.Duration
	// MaxRedirects is the number of redirects followed before failing.
	// Defaults to 5.
	MaxRedirects int
	// MaxResponseBytes caps the response body. Zero means unlimited.
	// Exceeding the cap fails reads with ErrResponseTooLarge.
	MaxResponseBytes int64
	// AllowPrivateIP permits loopback, RFC1918, CGNAT, unique-local and other
	// reserved destinations. Link-local and cloud metadata ranges still need
	// AllowLinkLocal (or an explicit AllowPrefixes entry).
	AllowPrivateIP bool
	// AllowLinkLocal permits 169.254.0.0/16, fe80::/10 and NAT64 forms of them.
	AllowLinkLocal bool
	// AllowPrefixes is checked before the policy and permits matching
	// destinations (for own infrastructure or tests).
	AllowPrefixes []netip.Prefix
	// DenyPrefixes is checked after AllowPrefixes and rejects matching
	// destinations even when AllowPrivateIP is set.
	DenyPrefixes []netip.Prefix
	// Lookup resolves hostnames. Defaults to net.DefaultResolver.LookupNetIP.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	// Dial opens the TCP connection to an already validated IP address.
	// Defaults to a net.Dialer with a 10s timeout.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// ConfigFromEnv reads the SSRF overrides used by the TypeScript baseline:
// SSRF_ALLOW_PRIVATE_IP_ADDRESS=1, SSRF_ALLOW_IP_ADDRESS_LIST and
// SSRF_DENY_IP_ADDRESS_LIST (comma-separated IPs or CIDRs).
func ConfigFromEnv() Config {
	return Config{
		AllowPrivateIP: os.Getenv(EnvAllowPrivateIP) == "1",
		AllowPrefixes:  parsePrefixList(os.Getenv(EnvAllowIPList)),
		DenyPrefixes:   parsePrefixList(os.Getenv(EnvDenyIPList)),
	}
}

// Client is a safe HTTP client. Use Do or Get for requests, or HTTPClient when
// an SDK requires an *http.Client. Both paths use the pinned dialer and the
// per-hop redirect validation.
type Client struct {
	cfg        Config
	httpClient *http.Client
}

// New creates a safe client from cfg.
func New(cfg Config) (*Client, error) {
	cfg = withDefaults(cfg)

	dialer := &net.Dialer{Timeout: defaultDialTimeout, KeepAlive: defaultKeepAlive}
	dial := cfg.Dial
	if dial == nil {
		dial = dialer.DialContext
	}
	lookup := cfg.Lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}

	c := &Client{cfg: cfg}
	c.cfg.Lookup = lookup
	c.cfg.Dial = dial

	transport := &http.Transport{
		// Never route through an environment proxy: the proxy would perform
		// DNS resolution and the pinned destination check would validate the
		// proxy instead of the target.
		Proxy:                 nil,
		DialContext:           c.dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: cfg.ResponseHeaderTimeout,
	}

	var roundTripper http.RoundTripper = transport
	if cfg.MaxResponseBytes > 0 {
		roundTripper = &limitTransport{
			base: transport,
			max:  cfg.MaxResponseBytes,
		}
	}

	c.httpClient = &http.Client{
		Transport:     roundTripper,
		Timeout:       cfg.Timeout,
		CheckRedirect: c.checkRedirect,
	}

	return c, nil
}

// NewFromEnv creates a safe client with the environment overrides understood
// by the TypeScript baseline.
func NewFromEnv() (*Client, error) {
	return New(ConfigFromEnv())
}

// HTTPClient returns the configured *http.Client. Its transport pins connections
// to validated IPs, enforces the response body cap, and CheckRedirect validates
// every redirect hop. Callers bypassing Do should still validate the initial
// scheme themselves if they care about the configured scheme policy.
func (c *Client) HTTPClient() *http.Client { return c.httpClient }

// Do validates req's destination and performs it with redirects re-validated
// hop by hop.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("ssrf: nil request")
	}
	if err := c.validateURL(req.Context(), req.URL); err != nil {
		return nil, err
	}
	return c.httpClient.Do(req)
}

// Get performs a GET request against rawURL.
func (c *Client) Get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("ssrf: build request: %w", err)
	}
	return c.Do(req)
}

// ValidateURL resolves rawURL's host and applies the SSRF policy to every
// returned address. It is useful as a pre-flight check for transports that
// cannot use this client's dialer (for example WebSocket clients).
func (c *Client) ValidateURL(ctx context.Context, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("ssrf: parse url: %w", err)
	}
	return c.validateURL(ctx, u)
}

// ValidateIP applies the SSRF policy to a single address.
func (c *Client) ValidateIP(addr netip.Addr) error {
	return c.validateAddr(addr, "")
}

func (c *Client) validateURL(ctx context.Context, u *url.URL) error {
	if u == nil {
		return &BlockedError{Reason: "missing URL"}
	}
	scheme := strings.ToLower(u.Scheme)
	if !c.schemeAllowed(scheme) {
		return &BlockedError{Host: u.Hostname(), Reason: fmt.Sprintf("scheme %q is not allowed", u.Scheme)}
	}
	if u.User != nil {
		return &BlockedError{Host: u.Hostname(), Reason: "URL must not contain credentials"}
	}

	host := u.Hostname()
	if host == "" {
		return &BlockedError{Reason: "missing host"}
	}
	if err := c.validateHostname(host); err != nil {
		return err
	}

	if addr, err := netip.ParseAddr(host); err == nil {
		return c.validateAddr(addr, host)
	}

	addrs, err := c.cfg.Lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("ssrf: resolve %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return &BlockedError{Host: host, Reason: "resolved to no addresses"}
	}

	// Match the baseline: a hostname is rejected when ANY resolved address is
	// disallowed, so multi-homed names cannot smuggle a private address.
	for _, addr := range addrs {
		if err := c.validateAddr(addr, host); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) schemeAllowed(scheme string) bool {
	for _, allowed := range c.cfg.AllowedSchemes {
		if strings.EqualFold(allowed, scheme) {
			return true
		}
	}
	return false
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > c.cfg.MaxRedirects {
		return fmt.Errorf("ssrf: stopped after %d redirects", c.cfg.MaxRedirects)
	}
	return c.validateURL(req.Context(), req.URL)
}

func (c *Client) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("ssrf: invalid dial address %q: %w", address, err)
	}

	// IP literals are validated directly and never resolved.
	if addr, err := netip.ParseAddr(host); err == nil {
		if err := c.validateAddr(addr, host); err != nil {
			return nil, err
		}
		return c.cfg.Dial(ctx, network, net.JoinHostPort(addr.Unmap().String(), port))
	}

	if err := c.validateHostname(host); err != nil {
		return nil, err
	}

	addrs, err := c.cfg.Lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("ssrf: resolve %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, &BlockedError{Host: host, Reason: "resolved to no addresses"}
	}

	// Validate every answer, then connect to one of those exact addresses.
	// The hostname is never resolved a second time, which closes the DNS
	// rebinding window between validation and connect.
	for _, addr := range addrs {
		if err := c.validateAddr(addr, host); err != nil {
			return nil, err
		}
	}

	var lastErr error
	for _, addr := range addrs {
		conn, err := c.cfg.Dial(ctx, network, net.JoinHostPort(addr.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func (c *Client) validateAddr(addr netip.Addr, host string) error {
	if !addr.IsValid() {
		return &BlockedError{Host: host, Reason: "invalid IP address"}
	}

	clean := addr.WithZone("")
	unmapped := clean.Unmap()

	if prefixMatches(c.cfg.AllowPrefixes, clean) || prefixMatches(c.cfg.AllowPrefixes, unmapped) {
		return nil
	}
	if prefixMatches(c.cfg.DenyPrefixes, clean) || prefixMatches(c.cfg.DenyPrefixes, unmapped) {
		return blocked(host, unmapped, "address matches deny list")
	}

	if unmapped.Is4() {
		switch {
		case isLinkLocalV4(unmapped):
			reason := "link-local address"
			if unmapped == metadataV4 {
				reason = "cloud metadata address"
			}
			if c.cfg.AllowLinkLocal {
				return nil
			}
			return blocked(host, unmapped, reason)
		case isPrivateOrReservedV4(unmapped):
			if c.cfg.AllowPrivateIP {
				return nil
			}
			return blocked(host, unmapped, "private or reserved network")
		default:
			return nil
		}
	}

	// IPv6, including IPv4-mapped addresses (already unwrapped above).
	if isLinkLocalV6(clean) {
		if c.cfg.AllowLinkLocal {
			return nil
		}
		return blocked(host, unmapped, "link-local address")
	}
	if nat64WellKnownPrefix.Contains(clean) {
		embedded := nat64EmbeddedV4(clean)
		if err := c.validateAddr(embedded, host); err != nil {
			return err
		}
		return nil
	}
	if isPrivateOrReservedV6(clean) || !clean.IsGlobalUnicast() {
		if c.cfg.AllowPrivateIP {
			return nil
		}
		return blocked(host, unmapped, "private or reserved network")
	}
	return nil
}

func withDefaults(cfg Config) Config {
	if len(cfg.AllowedSchemes) == 0 {
		cfg.AllowedSchemes = []string{"http", "https"}
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.ResponseHeaderTimeout <= 0 {
		cfg.ResponseHeaderTimeout = defaultResponseHeaderTimeout
	}
	if cfg.MaxRedirects <= 0 {
		cfg.MaxRedirects = defaultMaxRedirects
	}
	if cfg.MaxResponseBytes < 0 {
		cfg.MaxResponseBytes = 0
	}
	return cfg
}

func blocked(host string, addr netip.Addr, reason string) error {
	return &BlockedError{Host: host, Address: addr.String(), Reason: reason}
}

func (c *Client) validateHostname(host string) error {
	normalized := strings.TrimSuffix(strings.ToLower(host), ".")
	if normalized == "" {
		return &BlockedError{Host: host, Reason: "empty hostname"}
	}
	if normalized == "localhost" || strings.HasSuffix(normalized, ".localhost") {
		if c.cfg.AllowPrivateIP || c.allowLoopbackPrefix() {
			return nil
		}
		return &BlockedError{Host: host, Reason: "localhost is not allowed"}
	}
	switch normalized {
	case "metadata.google.internal", "metadata.goog", "instance-data", "instance-data.ec2.internal":
		if !c.cfg.AllowLinkLocal {
			return &BlockedError{Host: host, Reason: "cloud metadata hostname"}
		}
	}
	return nil
}

func (c *Client) allowLoopbackPrefix() bool {
	return prefixMatches(c.cfg.AllowPrefixes, netip.MustParseAddr("127.0.0.1")) ||
		prefixMatches(c.cfg.AllowPrefixes, netip.MustParseAddr("::1"))
}

func prefixMatches(prefixes []netip.Prefix, addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range prefixes {
		if prefix.IsValid() && prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func parsePrefixList(raw string) []netip.Prefix {
	var prefixes []netip.Prefix
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			addr = addr.WithZone("").Unmap()
			bits := 128
			if addr.Is4() {
				bits = 32
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits))
		}
		// Invalid entries are ignored, matching the baseline policy parser.
	}
	return prefixes
}

func mustPrefix(cidr string) netip.Prefix {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		panic(err)
	}
	return prefix
}

var (
	metadataV4 = netip.MustParseAddr("169.254.169.254")

	linkLocalV4Prefix = mustPrefix("169.254.0.0/16")
	linkLocalV6Prefix = mustPrefix("fe80::/10")

	// Loopback, RFC1918, CGNAT, documentation / benchmarking ranges, multicast
	// and reserved space. Link-local is handled separately so its rejection
	// reason and AllowLinkLocal switch remain distinct.
	privateOrReservedV4 = []netip.Prefix{
		mustPrefix("0.0.0.0/8"),
		mustPrefix("10.0.0.0/8"),
		mustPrefix("100.64.0.0/10"),
		mustPrefix("127.0.0.0/8"),
		mustPrefix("172.16.0.0/12"),
		mustPrefix("192.0.0.0/24"),
		mustPrefix("192.0.2.0/24"),
		mustPrefix("192.88.99.0/24"),
		mustPrefix("192.168.0.0/16"),
		mustPrefix("198.18.0.0/15"),
		mustPrefix("198.51.100.0/24"),
		mustPrefix("203.0.113.0/24"),
		mustPrefix("224.0.0.0/4"),
		mustPrefix("240.0.0.0/4"),
	}

	privateOrReservedV6 = []netip.Prefix{
		mustPrefix("::/128"),        // unspecified
		mustPrefix("::1/128"),       // loopback
		mustPrefix("100::/64"),      // discard-only
		mustPrefix("2001::/23"),     // IETF protocol assignments, Teredo, benchmarking
		mustPrefix("2001:db8::/32"), // documentation
		mustPrefix("2002::/16"),     // 6to4
		mustPrefix("fc00::/7"),      // unique local
	}

	nat64WellKnownPrefix = mustPrefix("64:ff9b::/96")
	nat64LocalPrefix     = mustPrefix("64:ff9b:1::/48")
)

func isLinkLocalV4(addr netip.Addr) bool {
	return addr.Is4() && linkLocalV4Prefix.Contains(addr)
}

func isLinkLocalV6(addr netip.Addr) bool {
	return addr.Is6() && (addr.IsLinkLocalUnicast() || linkLocalV6Prefix.Contains(addr))
}

func isPrivateOrReservedV4(addr netip.Addr) bool {
	for _, prefix := range privateOrReservedV4 {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isPrivateOrReservedV6(addr netip.Addr) bool {
	if nat64LocalPrefix.Contains(addr) {
		return true
	}
	for _, prefix := range privateOrReservedV6 {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func nat64EmbeddedV4(addr netip.Addr) netip.Addr {
	bytes := addr.As16()
	return netip.AddrFrom4([4]byte{bytes[12], bytes[13], bytes[14], bytes[15]})
}

type limitTransport struct {
	base http.RoundTripper
	max  int64
}

func (t *limitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &maxBytesReadCloser{rc: resp.Body, max: t.max}
	return resp, nil
}

// maxBytesReadCloser allows exactly max bytes and returns ErrResponseTooLarge
// when the underlying stream still has data after that. A response of exactly
// max bytes reads successfully and ends with io.EOF.
type maxBytesReadCloser struct {
	rc  io.ReadCloser
	max int64
	n   int64
}

func (r *maxBytesReadCloser) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.n >= r.max {
		var probe [1]byte
		n, err := r.rc.Read(probe[:])
		if n > 0 {
			return 0, ErrResponseTooLarge
		}
		if err == nil {
			return 0, io.EOF
		}
		return 0, err
	}

	remaining := r.max - r.n
	if int64(len(p)) > remaining {
		p = p[:remaining]
	}
	n, err := r.rc.Read(p)
	r.n += int64(n)
	return n, err
}

func (r *maxBytesReadCloser) Close() error { return r.rc.Close() }
