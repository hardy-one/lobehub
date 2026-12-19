package comfyui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func loopbackSSRF(t *testing.T) *ssrf.Client {
	t.Helper()
	client, err := ssrf.New(ssrf.Config{
		AllowPrefixes: []netip.Prefix{
			netip.MustParsePrefix("127.0.0.0/8"),
			netip.MustParsePrefix("::1/128"),
		},
	})
	if err != nil {
		t.Fatalf("create loopback SSRF client: %v", err)
	}
	return client
}

func denySSRF(t *testing.T) *ssrf.Client {
	t.Helper()
	client, err := ssrf.New(ssrf.Config{})
	if err != nil {
		t.Fatalf("create default SSRF client: %v", err)
	}
	return client
}

func newTestClient(t *testing.T, baseURL string, adjust ...func(*ClientOptions)) *Client {
	t.Helper()
	options := ClientOptions{
		BaseURL:        baseURL,
		SSRFClient:     loopbackSSRF(t),
		ClientID:       "test-client-id",
		PollInterval:   5 * time.Millisecond,
		PollTimeout:    500 * time.Millisecond,
		RequestTimeout: 2 * time.Second,
	}
	for _, mutate := range adjust {
		mutate(&options)
	}
	client, err := NewClient(options)
	if err != nil {
		t.Fatalf("NewClient error = %v", err)
	}
	return client
}

func newTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func writeJSON(t *testing.T, writer http.ResponseWriter, status int, value any) {
	t.Helper()
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		t.Errorf("encode JSON response: %v", err)
	}
}
