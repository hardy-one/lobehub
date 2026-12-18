package ssrf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mustPrefixes(t *testing.T, values ...string) []netip.Prefix {
	t.Helper()
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			t.Fatalf("parse prefix %q: %v", value, err)
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

func loopbackAllowedConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		AllowPrefixes: mustPrefixes(t, "127.0.0.0/8"),
		Timeout:       2 * time.Second,
	}
}

func TestValidateIPBlocksNonPublicRanges(t *testing.T) {
	t.Parallel()

	client, err := New(Config{})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"10.0.0.1",
		"10.255.255.255",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.0.1",
		"169.254.169.254",
		"169.254.170.2",
		"0.0.0.0",
		"100.64.0.1",
		"198.18.0.1",
		"224.0.0.1",
		"240.0.0.1",
		"::1",
		"::",
		"fc00::1",
		"fd12:3456:789a::1",
		"fe80::1",
		"ff02::1",
		"::ffff:169.254.169.254",
		"::ffff:10.0.0.1",
		"64:ff9b::a9fe:a9fe",
		"64:ff9b:1::1",
		"2001:db8::1",
		"2002:7f00:1::",
	}

	for _, raw := range blocked {
		raw := raw
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			err := client.ValidateIP(netip.MustParseAddr(raw))
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("ValidateIP(%s) = %v, want ErrBlocked", raw, err)
			}
		})
	}
}

func TestValidateIPAllowsPublicAddresses(t *testing.T) {
	t.Parallel()

	client, err := New(Config{})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"2606:4700:4700::1111",
		"2001:4860:4860::8888",
	}
	for _, raw := range allowed {
		if err := client.ValidateIP(netip.MustParseAddr(raw)); err != nil {
			t.Fatalf("ValidateIP(%s) = %v, want nil", raw, err)
		}
	}
}

func TestValidateURLRejectsSchemeCredentialsAndMetadataHosts(t *testing.T) {
	t.Parallel()

	client, err := New(Config{})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	ctx := context.Background()

	cases := []string{
		"ftp://example.com/file",
		"file:///etc/passwd",
		"http://alice:example@example.com/",
		"http://localhost:8080/",
		"http://service.localhost/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://instance-data/latest/meta-data/",
	}
	for _, raw := range cases {
		raw := raw
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			if err := client.ValidateURL(ctx, raw); !errors.Is(err, ErrBlocked) {
				t.Fatalf("ValidateURL(%q) = %v, want ErrBlocked", raw, err)
			}
		})
	}

	httpsOnly, err := New(Config{AllowedSchemes: []string{"https"}})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if err := httpsOnly.ValidateURL(ctx, "http://example.com/"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("http scheme should be blocked when only https is allowed, got %v", err)
	}
}

func TestPrivateLiteralIsRejectedWithoutConnecting(t *testing.T) {
	t.Parallel()

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "should not be reached")
	}))
	defer server.Close()

	client, err := New(Config{Timeout: time.Second})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Get(context.Background(), server.URL)
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("Get(%s) = %v, want ErrBlocked", server.URL, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("private server was contacted %d times", hits.Load())
	}

	// Other well-known private and metadata literals are refused before any
	// connection attempt as well.
	for _, raw := range []string{
		"http://10.0.0.1/",
		"http://172.16.0.1/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]/",
		"http://[fc00::1]/",
		"http://[fe80::1]/",
	} {
		if err := client.ValidateURL(context.Background(), raw); !errors.Is(err, ErrBlocked) {
			t.Fatalf("ValidateURL(%s) = %v, want ErrBlocked", raw, err)
		}
	}
}

func TestResolvedPrivateAddressIsRejected(t *testing.T) {
	t.Parallel()

	var dials atomic.Int32
	client, err := New(Config{
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			switch host {
			case "internal.example":
				return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
			case "mixed.example":
				return []netip.Addr{
					netip.MustParseAddr("93.184.216.34"),
					netip.MustParseAddr("10.0.0.6"),
				}, nil
			default:
				return nil, fmt.Errorf("unexpected host %q", host)
			}
		},
		Dial: func(_ context.Context, _, _ string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("dial must not happen")
		},
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	for _, raw := range []string{"http://internal.example/", "http://mixed.example/"} {
		if err := client.ValidateURL(context.Background(), raw); !errors.Is(err, ErrBlocked) {
			t.Fatalf("ValidateURL(%s) = %v, want ErrBlocked", raw, err)
		}
		if _, err := client.Get(context.Background(), raw); !errors.Is(err, ErrBlocked) {
			t.Fatalf("Get(%s) = %v, want ErrBlocked", raw, err)
		}
	}
	if dials.Load() != 0 {
		t.Fatalf("dial was called %d times for blocked hosts", dials.Load())
	}
}

func TestRedirectToPrivateDestinationIsRejected(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-metadata":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/to-private-host":
			http.Redirect(w, r, "http://evil.example/secret", http.StatusFound)
		case "/to-loopback":
			http.Redirect(w, r, serverURL(r), http.StatusFound)
		default:
			_, _ = io.WriteString(w, "ok")
		}
	}))
	defer server.Close()

	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "evil.example" {
			return []netip.Addr{netip.MustParseAddr("10.0.0.7")}, nil
		}
		return nil, fmt.Errorf("unexpected host %q", host)
	}

	client, err := New(Config{
		AllowPrefixes: mustPrefixes(t, "127.0.0.0/8"),
		Lookup:        lookup,
		Timeout:       time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	for _, path := range []string{"/to-metadata", "/to-private-host"} {
		resp, err := client.Get(context.Background(), server.URL+path)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrBlocked) {
			t.Fatalf("Get(%s) = %v, want ErrBlocked", path, err)
		}
	}

	// A redirect to an allowed address is followed normally.
	resp, err := client.Get(context.Background(), server.URL+"/to-loopback")
	if err != nil {
		t.Fatalf("allowed redirect failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("body = %q, want %q", body, "ok")
	}
}

func serverURL(r *http.Request) string {
	return "http://" + r.Host + "/"
}

func TestAllowedPathWithWhitelistedLoopback(t *testing.T) {
	t.Parallel()

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "hello from local test server")
	}))
	defer server.Close()

	client, err := New(loopbackAllowedConfig(t))
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	resp, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "hello from local test server" {
		t.Fatalf("body = %q", body)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hits = %d, want 1", hits.Load())
	}
}

func TestPublicHostResolvesAndDialsPinnedIP(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "public.example" {
			t.Errorf("Host = %q, want public.example", r.Host)
		}
		_, _ = io.WriteString(w, "public ok")
	}))
	defer server.Close()

	var dialed atomic.Value
	client, err := New(Config{
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host != "public.example" {
				return nil, fmt.Errorf("unexpected host %q", host)
			}
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			dialed.Store(address)
			// Redirect the real socket to the local test server while still
			// proving the client dialed the validated IP, not the hostname.
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, server.Listener.Addr().String())
		},
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	resp, err := client.Get(context.Background(), "http://public.example/ok")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "public ok" {
		t.Fatalf("body = %q", body)
	}
	if got := dialed.Load(); got != "93.184.216.34:80" {
		t.Fatalf("dialed address = %v, want 93.184.216.34:80", got)
	}
}

func TestDNSRebindingIsBlockedAtDialTime(t *testing.T) {
	t.Parallel()

	var lookups atomic.Int32
	var dials atomic.Int32
	client, err := New(Config{
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host != "rebind.example" {
				return nil, fmt.Errorf("unexpected host %q", host)
			}
			// First lookup (pre-flight validation) is public; the lookup made
			// when connecting answers with a private address.
			if lookups.Add(1) == 1 {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		Dial: func(_ context.Context, _, _ string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("dial must not happen")
		},
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Get(context.Background(), "http://rebind.example/")
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("Get = %v, want ErrBlocked", err)
	}
	if dials.Load() != 0 {
		t.Fatalf("dial was called %d times after rebinding", dials.Load())
	}
}

func TestTimeout(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer server.Close()

	cfg := loopbackAllowedConfig(t)
	cfg.Timeout = 50 * time.Millisecond
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Get(context.Background(), server.URL)
	if err == nil {
		t.Fatal("Get unexpectedly succeeded")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("error = %v, want a timeout", err)
	}
}

func TestResponseSizeLimit(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exact":
			_, _ = io.WriteString(w, "0123456789")
		case "/too-large":
			_, _ = io.WriteString(w, strings.Repeat("x", 100))
		default:
			_, _ = io.WriteString(w, "ok")
		}
	}))
	defer server.Close()

	cfg := loopbackAllowedConfig(t)
	cfg.MaxResponseBytes = 10
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	for _, path := range []string{"/exact", "/ok"} {
		resp, err := client.Get(context.Background(), server.URL+path)
		if err != nil {
			t.Fatalf("Get(%s): %v", path, err)
		}
		if _, err := io.ReadAll(resp.Body); err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		_ = resp.Body.Close()
	}

	resp, err := client.Get(context.Background(), server.URL+"/too-large")
	if err != nil {
		t.Fatalf("Get(/too-large): %v", err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("read large body = %v, want ErrResponseTooLarge", err)
	}
}

func TestMaxRedirects(t *testing.T) {
	t.Parallel()

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+"/loop", http.StatusFound)
	}))
	defer server.Close()

	cfg := loopbackAllowedConfig(t)
	cfg.MaxRedirects = 2
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Get(context.Background(), server.URL)
	if err == nil {
		t.Fatal("Get unexpectedly succeeded")
	}
	if !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("error = %v, want redirect limit error", err)
	}
}

func TestOverrides(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "private allowed")
	}))
	defer server.Close()

	privateAllowed, err := New(Config{AllowPrivateIP: true, Timeout: time.Second})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	resp, err := privateAllowed.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Get with AllowPrivateIP: %v", err)
	}
	_ = resp.Body.Close()

	// Link-local and metadata stay blocked even when private is allowed.
	if err := privateAllowed.ValidateIP(netip.MustParseAddr("169.254.169.254")); !errors.Is(err, ErrBlocked) {
		t.Fatalf("metadata should stay blocked with AllowPrivateIP, got %v", err)
	}
	linkLocalAllowed, err := New(Config{AllowPrivateIP: true, AllowLinkLocal: true})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if err := linkLocalAllowed.ValidateIP(netip.MustParseAddr("169.254.169.254")); err != nil {
		t.Fatalf("AllowLinkLocal should permit link-local, got %v", err)
	}

	denied, err := New(Config{
		AllowPrivateIP: true,
		DenyPrefixes:   mustPrefixes(t, "10.0.0.0/8"),
		AllowPrefixes:  mustPrefixes(t, "10.1.0.0/16"),
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if err := denied.ValidateIP(netip.MustParseAddr("10.2.0.1")); !errors.Is(err, ErrBlocked) {
		t.Fatalf("deny prefix should block 10.2.0.1, got %v", err)
	}
	if err := denied.ValidateIP(netip.MustParseAddr("10.1.2.3")); err != nil {
		t.Fatalf("allow prefix should win over deny prefix, got %v", err)
	}
	if err := denied.ValidateIP(netip.MustParseAddr("192.168.1.1")); err != nil {
		t.Fatalf("AllowPrivateIP should permit 192.168.1.1, got %v", err)
	}

	// The localhost hostname follows the same switch as loopback addresses.
	localhostLookup := func(_ context.Context, _ string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	strict, err := New(Config{Lookup: localhostLookup})
	if err != nil {
		t.Fatalf("new strict client: %v", err)
	}
	if err := strict.ValidateURL(context.Background(), "http://localhost/"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("localhost should be blocked by default, got %v", err)
	}
	relaxed, err := New(Config{AllowPrivateIP: true, Lookup: localhostLookup})
	if err != nil {
		t.Fatalf("new relaxed client: %v", err)
	}
	if err := relaxed.ValidateURL(context.Background(), "http://localhost/"); err != nil {
		t.Fatalf("AllowPrivateIP should permit localhost, got %v", err)
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv(EnvAllowPrivateIP, "1")
	t.Setenv(EnvAllowIPList, "127.0.0.1, 10.0.0.0/8, not-an-ip")
	t.Setenv(EnvDenyIPList, "169.254.169.254")

	cfg := ConfigFromEnv()
	if !cfg.AllowPrivateIP {
		t.Fatal("AllowPrivateIP = false, want true")
	}
	if len(cfg.AllowPrefixes) != 2 {
		t.Fatalf("AllowPrefixes = %v, want 2 entries", cfg.AllowPrefixes)
	}
	if cfg.AllowPrefixes[0] != netip.MustParsePrefix("127.0.0.1/32") {
		t.Fatalf("AllowPrefixes[0] = %v", cfg.AllowPrefixes[0])
	}
	if cfg.AllowPrefixes[1] != netip.MustParsePrefix("10.0.0.0/8") {
		t.Fatalf("AllowPrefixes[1] = %v", cfg.AllowPrefixes[1])
	}
	if len(cfg.DenyPrefixes) != 1 || cfg.DenyPrefixes[0] != netip.MustParsePrefix("169.254.169.254/32") {
		t.Fatalf("DenyPrefixes = %v", cfg.DenyPrefixes)
	}
}

func TestClientImplementsHTTPDoWithValidation(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()

	client, err := New(loopbackAllowedConfig(t))
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("body = %q", body)
	}
}
