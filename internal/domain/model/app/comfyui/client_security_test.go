package comfyui

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestClientSSRFBoundaryAllEndpoints(t *testing.T) {
	blockedBaseURLs := []string{
		"http://169.254.169.254:8188",
		"http://127.0.0.1:8188",
		"http://10.0.0.1:8188",
		"http://192.168.1.1:8188",
		"http://[::1]:8188",
		"http://localhost:8188",
	}
	for _, baseURL := range blockedBaseURLs {
		t.Run(baseURL, func(t *testing.T) {
			client, err := NewClient(ClientOptions{
				BaseURL:    baseURL,
				SSRFClient: denySSRF(t),
			})
			if err != nil {
				t.Fatalf("NewClient error = %v", err)
			}
			ctx := context.Background()
			calls := map[string]func() error{
				"GetCheckpoints": func() error {
					_, err := client.GetCheckpoints(ctx)
					return err
				},
				"GetLoras": func() error {
					_, err := client.GetLoras(ctx)
					return err
				},
				"GetNodeDefs": func() error {
					_, err := client.GetNodeDefs(ctx, "")
					return err
				},
				"GetSamplerInfo": func() error {
					_, err := client.GetSamplerInfo(ctx)
					return err
				},
				"UploadImage": func() error {
					_, err := client.UploadImage(ctx, []byte("x"), "x.png", nil)
					return err
				},
				"QueuePrompt": func() error {
					_, err := client.QueuePrompt(ctx, Graph{})
					return err
				},
				"ExecuteWorkflow": func() error {
					_, err := client.ExecuteWorkflow(ctx, executionTestWorkflow(), nil)
					return err
				},
				"ValidateConnection": func() error {
					_, err := client.ValidateConnection(ctx)
					return err
				},
			}
			for name, call := range calls {
				err := call()
				if err == nil {
					t.Errorf("%s succeeded for blocked base URL", name)
					continue
				}
				if !strings.Contains(err.Error(), "SSRF blocked") &&
					!strings.Contains(err.Error(), "not allowed") {
					t.Errorf("%s error = %v, want SSRF block", name, err)
				}
				if !errors.Is(err, ssrf.ErrBlocked) {
					t.Errorf("%s error = %v, want wrapped ssrf.ErrBlocked", name, err)
				}
			}
		})
	}
}

func TestClientBlocksRedirectToMetadata(t *testing.T) {
	var hits atomic.Int64
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		http.Redirect(writer, request, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	client := newTestClient(t, server.URL)
	_, err := client.GetNodeDefs(context.Background(), "")
	if err == nil {
		t.Fatal("expected redirect SSRF error")
	}
	if !strings.Contains(err.Error(), "SSRF blocked") {
		t.Fatalf("error = %v, want SSRF blocked", err)
	}
	if !errors.Is(err, ssrf.ErrBlocked) {
		t.Fatalf("error = %v, want wrapped ssrf.ErrBlocked", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hostile server hits = %d, want 1", hits.Load())
	}
}

func TestClientRedirectHopLimit(t *testing.T) {
	var hits atomic.Int64
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		http.Redirect(writer, request, "/loop", http.StatusFound)
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.MaxRedirects = 2
	})
	_, err := client.FetchAPI(context.Background(), "/loop", &FetchOptions{Method: http.MethodGet})
	if err == nil {
		t.Fatal("expected redirect limit error")
	}
	if !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("error = %v, want redirect limit", err)
	}
	if hits.Load() != 3 {
		t.Fatalf("hits = %d, want 3 (initial + 2 redirects)", hits.Load())
	}
}

func TestClientStripsCredentialsAcrossOrigins(t *testing.T) {
	var (
		mu                sync.Mutex
		sourceAuth        string
		sourceAPIKey      string
		targetAuth        string
		targetAPIKey      string
		targetAccept      string
		targetContentType string
	)
	target := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		targetAuth = request.Header.Get("Authorization")
		targetAPIKey = request.Header.Get("X-API-Key")
		targetAccept = request.Header.Get("Accept")
		targetContentType = request.Header.Get("Content-Type")
		mu.Unlock()
		writeJSON(t, writer, http.StatusOK, map[string]any{})
	})
	source := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		sourceAuth = request.Header.Get("Authorization")
		sourceAPIKey = request.Header.Get("X-API-Key")
		mu.Unlock()
		http.Redirect(writer, request, target.URL+"/object_info", http.StatusFound)
	})
	client := newTestClient(t, source.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{
			AuthType: AuthTypeCustom,
			CustomHeaders: map[string]string{
				"Authorization": "Bearer source-secret",
				"X-API-Key":     "custom-secret",
				"Accept":        "application/json",
			},
		}
	})
	if _, err := client.GetNodeDefs(context.Background(), ""); err != nil {
		t.Fatalf("GetNodeDefs redirect error = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if sourceAuth != "Bearer source-secret" || sourceAPIKey != "custom-secret" {
		t.Errorf("source headers auth=%q apiKey=%q", sourceAuth, sourceAPIKey)
	}
	if targetAuth != "" {
		t.Errorf("Authorization leaked cross-origin: %q", targetAuth)
	}
	if targetAPIKey != "" {
		t.Errorf("X-API-Key leaked cross-origin: %q", targetAPIKey)
	}
	if targetAccept != "application/json" {
		t.Errorf("safe Accept header not preserved: %q", targetAccept)
	}
	if targetContentType != "" {
		t.Errorf("Content-Type leaked onto bodyless redirect target: %q", targetContentType)
	}
}

func TestClientPreservesAudienceOnSameOriginRedirect(t *testing.T) {
	var redirectAuth string
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/object_info":
			http.Redirect(writer, request, "/object_info/redirected", http.StatusFound)
		case "/object_info/redirected":
			redirectAuth = request.Header.Get("Authorization")
			writeJSON(t, writer, http.StatusOK, map[string]any{})
		}
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: "same-origin-token"}
	})
	if _, err := client.GetNodeDefs(context.Background(), ""); err != nil {
		t.Fatalf("GetNodeDefs same-origin redirect error = %v", err)
	}
	if redirectAuth != "Bearer same-origin-token" {
		t.Errorf("Authorization = %q, want preserved on same origin", redirectAuth)
	}
}

func TestClientRequestTimeoutAndCancellation(t *testing.T) {
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		select {
		case <-request.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})

	t.Run("request timeout", func(t *testing.T) {
		client := newTestClient(t, server.URL, func(options *ClientOptions) {
			options.RequestTimeout = 25 * time.Millisecond
		})
		start := time.Now()
		_, err := client.GetSystemStats(context.Background())
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if time.Since(start) > time.Second {
			t.Fatalf("timeout took too long: %v", time.Since(start))
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want context.DeadlineExceeded", err)
		}
		if !strings.Contains(err.Error(), "timed out") {
			t.Errorf("error = %v, want timed out", err)
		}
		if runtimeErr, ok := AsRuntimeError(err); !ok ||
			runtimeErr.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
			t.Fatalf("error type = %v", err)
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		client := newTestClient(t, server.URL, func(options *ClientOptions) {
			options.RequestTimeout = 2 * time.Second
		})
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(20 * time.Millisecond)
			cancel()
		}()
		_, err := client.GetSystemStats(ctx)
		if err == nil {
			t.Fatal("expected cancellation error")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if !strings.Contains(err.Error(), "canceled") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestClientResponseSizeCap(t *testing.T) {
	exact := []byte("{" + strings.Repeat(" ", 62) + "}")
	if len(exact) != 64 {
		t.Fatalf("test fixture length = %d", len(exact))
	}
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/exact":
			writer.WriteHeader(http.StatusOK)
			_, _ = writer.Write(exact)
		case "/object_info":
			writer.WriteHeader(http.StatusOK)
			_, _ = writer.Write([]byte(`{"node":"` + strings.Repeat("x", 256) + `"}`))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.MaxResponseBytes = 64
	})

	if response, err := client.FetchAPI(context.Background(), "/exact", nil); err != nil {
		t.Fatalf("exact-size response error = %v", err)
	} else if len(response.Body) != 64 {
		t.Fatalf("exact-size body = %d bytes", len(response.Body))
	}

	_, err := client.GetNodeDefs(context.Background(), "")
	if err == nil {
		t.Fatal("expected size cap error")
	}
	if !strings.Contains(err.Error(), "exceeds the maximum size") {
		t.Fatalf("error = %v", err)
	}
	if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIBizError {
		t.Fatalf("error = %T %v", err, err)
	}
}

func TestClientErrorRedactsSecrets(t *testing.T) {
	const token = "sk-client-secret-9f8e7d"
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(t, writer, http.StatusInternalServerError, map[string]any{
			"message": "upstream rejected token " + token,
			"details": map[string]any{
				"Authorization": "Bearer " + token,
			},
		})
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: token}
	})
	_, err := client.GetNodeDefs(context.Background(), "")
	if err == nil {
		t.Fatal("expected server error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("error leaked token: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Errorf("error = %v, want redaction marker", err)
	}
}

func TestClientFetchProtected(t *testing.T) {
	pngData := testImageBytes(t, 4, 4, "png")
	var (
		mu           sync.Mutex
		lastAuth     string
		responseBody = pngData
		responseCode = http.StatusOK
	)
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/redirect" {
			http.Redirect(writer, request, "http://169.254.169.254/meta", http.StatusFound)
			return
		}
		mu.Lock()
		lastAuth = request.Header.Get("Authorization")
		body := responseBody
		code := responseCode
		mu.Unlock()
		if code != http.StatusOK {
			writer.WriteHeader(code)
			return
		}
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(body)
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: "reference-secret"}
	})

	// Reference downloads are protected and do not forward ComfyUI credentials.
	data, contentType, err := client.FetchProtected(context.Background(), server.URL+"/image.png", 1024)
	if err != nil {
		t.Fatalf("FetchProtected error = %v", err)
	}
	if !bytes.Equal(data, pngData) || contentType != "image/png" {
		t.Fatalf("FetchProtected data = %d bytes, %q", len(data), contentType)
	}
	mu.Lock()
	if lastAuth != "" {
		t.Errorf("reference fetch forwarded Authorization: %q", lastAuth)
	}
	mu.Unlock()

	// SSRF on the initial URL.
	_, _, err = client.FetchProtected(context.Background(), "http://169.254.169.254/image.png", 1024)
	if err == nil || !errors.Is(err, ssrf.ErrBlocked) || !strings.Contains(err.Error(), "SSRF blocked") {
		t.Fatalf("initial SSRF error = %v", err)
	}
	// SSRF on a redirect hop.
	_, _, err = client.FetchProtected(context.Background(), server.URL+"/redirect", 1024)
	if err == nil || !errors.Is(err, ssrf.ErrBlocked) || !strings.Contains(err.Error(), "SSRF blocked") {
		t.Fatalf("redirect SSRF error = %v", err)
	}

	// Non-2xx maps to an image fetch failure.
	mu.Lock()
	responseCode = http.StatusNotFound
	mu.Unlock()
	_, _, err = client.FetchProtected(context.Background(), server.URL+"/missing.png", 1024)
	if err == nil || !strings.Contains(err.Error(), "Failed to fetch image: 404") {
		t.Fatalf("404 error = %v", err)
	}
	if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIBizError {
		t.Fatalf("404 type = %v", err)
	}

	// Oversize body.
	mu.Lock()
	responseCode = http.StatusOK
	responseBody = bytes.Repeat([]byte("a"), 128)
	mu.Unlock()
	_, _, err = client.FetchProtected(context.Background(), server.URL+"/large.png", 32)
	if err == nil || !strings.Contains(err.Error(), "exceeds the maximum size") {
		t.Fatalf("oversize error = %v", err)
	}

	// Empty body.
	mu.Lock()
	responseBody = []byte{}
	mu.Unlock()
	_, _, err = client.FetchProtected(context.Background(), server.URL+"/empty.png", 32)
	if err == nil || !strings.Contains(err.Error(), "Invalid image data") {
		t.Fatalf("empty error = %v", err)
	}
}
