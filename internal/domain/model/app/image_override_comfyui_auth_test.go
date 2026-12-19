package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func comfyUITestEncryptVaults(t *testing.T, plaintext string) string {
	t.Helper()
	secretKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{13}, 32))
	t.Setenv(crypto.EnvKeyVaultsSecret, secretKey)
	t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")
	gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		t.Fatalf("create key vaults gate keeper: %v", err)
	}
	blob, err := gateKeeper.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("encrypt key vaults: %v", err)
	}
	return blob
}

func TestComfyUIImageGeneratorVaultsAuthFields(t *testing.T) {
	t.Run("basic credentials from key vaults", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		blob := comfyUITestEncryptVaults(t, fmt.Sprintf(
			`{"baseURL":%q,"authType":"basic","username":"vault-user","password":"vault-basic-secret-301"}`,
			harness.url,
		))
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, app.CreateImageRequest{
			Provider:           "comfyui",
			Model:              "flux-schnell",
			EncryptedKeyVaults: &blob,
			Params:             app.ImageParams{Prompt: "p"},
		}); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString(
			[]byte("vault-user:vault-basic-secret-301"),
		)
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.promptAuth != want || harness.state.viewAuth != want {
			t.Fatalf("promptAuth=%q viewAuth=%q, want %q",
				harness.state.promptAuth, harness.state.viewAuth, want)
		}
	})

	t.Run("inline basic credentials override vaults", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		blob := comfyUITestEncryptVaults(t, fmt.Sprintf(
			`{"baseURL":%q,"authType":"basic","username":"vault-user","password":"vault-old-pass"}`,
			harness.url,
		))
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, app.CreateImageRequest{
			Provider:           "comfyui",
			Model:              "flux-schnell",
			EncryptedKeyVaults: &blob,
			Credentials: model.Credential{
				Username: "inline-user",
				Password: "inline-basic-secret-302",
			},
			Params: app.ImageParams{Prompt: "p"},
		}); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString(
			[]byte("inline-user:inline-basic-secret-302"),
		)
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.promptAuth != want {
			t.Fatalf("promptAuth = %q, want %q", harness.state.promptAuth, want)
		}
	})

	t.Run("custom headers from key vaults", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		blob := comfyUITestEncryptVaults(t, fmt.Sprintf(
			`{"baseURL":%q,"authType":"custom","customHeaders":{"X-Vault-Auth":"vault-custom-303","X-Tenant":"tenant-a"}}`,
			harness.url,
		))
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, app.CreateImageRequest{
			Provider:           "comfyui",
			Model:              "flux-schnell",
			EncryptedKeyVaults: &blob,
			Params:             app.ImageParams{Prompt: "p"},
		}); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		for label, headers := range map[string]http.Header{
			"system_stats": harness.state.systemStatsHeaders[0],
			"prompt":       harness.state.promptHeaders,
			"view":         harness.state.viewHeaders,
		} {
			if got := headers.Get("X-Vault-Auth"); got != "vault-custom-303" {
				t.Fatalf("%s X-Vault-Auth = %q", label, got)
			}
			if got := headers.Get("X-Tenant"); got != "tenant-a" {
				t.Fatalf("%s X-Tenant = %q", label, got)
			}
			if got := headers.Get("Authorization"); got != "" {
				t.Fatalf("%s unexpected Authorization = %q", label, got)
			}
		}
	})

	t.Run("inline custom headers replace vault headers", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		blob := comfyUITestEncryptVaults(t, fmt.Sprintf(
			`{"baseURL":%q,"authType":"custom","customHeaders":{"X-Vault-Auth":"vault-custom-303"}}`,
			harness.url,
		))
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, app.CreateImageRequest{
			Provider:           "comfyui",
			Model:              "flux-schnell",
			EncryptedKeyVaults: &blob,
			Credentials: model.Credential{
				CustomHeaders: map[string]string{
					"X-Inline-Auth": "inline-custom-304",
				},
			},
			Params: app.ImageParams{Prompt: "p"},
		}); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if got := harness.state.promptHeaders.Get("X-Inline-Auth"); got != "inline-custom-304" {
			t.Fatalf("X-Inline-Auth = %q", got)
		}
		if got := harness.state.promptHeaders.Get("X-Vault-Auth"); got != "" {
			t.Fatalf("vault header leaked after inline override: %q", got)
		}
	})
}

type comfyUITestCountingTransport struct {
	base  http.RoundTripper
	count *atomic.Int64
}

func (t *comfyUITestCountingTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	t.count.Add(1)
	return t.base.RoundTrip(request)
}

func TestComfyUIImageGeneratorInjectedHTTPClient(t *testing.T) {
	harness := newComfyUITestHarness(t, nil)
	base := harness.server.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	var count atomic.Int64
	client := &http.Client{
		Transport: &comfyUITestCountingTransport{base: base, count: &count},
	}
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{HTTPClient: client})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
	if _, err := generator.CreateImage(ctx, req); err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}
	if count.Load() == 0 {
		t.Fatalf("injected HTTPClient was not used")
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.promptCalls != 1 || harness.state.viewCalls != 1 {
		t.Fatalf("calls prompt=%d view=%d", harness.state.promptCalls, harness.state.viewCalls)
	}
}

func TestComfyUIImageGeneratorComfyUIAuthHeaders(t *testing.T) {
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("none returns nil", func(t *testing.T) {
		headers, err := generator.ComfyUIAuthHeaders(context.Background(), app.CreateImageRequest{
			Provider: "comfyui",
			Model:    "flux-schnell",
			Credentials: model.Credential{
				AuthType: "none",
				APIKey:   "ignored-key",
			},
		})
		if err != nil {
			t.Fatalf("ComfyUIAuthHeaders error = %v", err)
		}
		if headers != nil {
			t.Fatalf("headers = %#v, want nil", headers)
		}
	})

	t.Run("basic, bearer and custom headers", func(t *testing.T) {
		basicHeaders, err := generator.ComfyUIAuthHeaders(
			context.Background(),
			app.CreateImageRequest{
				Provider: "comfyui",
				Model:    "flux-schnell",
				Credentials: model.Credential{
					AuthType: "basic",
					Username: "comfy-user",
					Password: "comfy-basic-secret-305",
				},
			},
		)
		if err != nil {
			t.Fatalf("basic auth headers error = %v", err)
		}
		wantBasic := "Basic " + base64.StdEncoding.EncodeToString(
			[]byte("comfy-user:comfy-basic-secret-305"),
		)
		if basicHeaders["Authorization"] != wantBasic {
			t.Fatalf("basic headers = %#v", basicHeaders)
		}

		bearerHeaders, err := generator.ComfyUIAuthHeaders(
			context.Background(),
			app.CreateImageRequest{
				Provider: "comfyui",
				Model:    "flux-schnell",
				Credentials: model.Credential{
					AuthType: "bearer",
					APIKey:   "comfy-bearer-secret-306",
				},
			},
		)
		if err != nil {
			t.Fatalf("bearer auth headers error = %v", err)
		}
		if bearerHeaders["Authorization"] != "Bearer comfy-bearer-secret-306" {
			t.Fatalf("bearer headers = %#v", bearerHeaders)
		}

		customHeaders, err := generator.ComfyUIAuthHeaders(
			context.Background(),
			app.CreateImageRequest{
				Provider: "comfyui",
				Model:    "flux-schnell",
				Credentials: model.Credential{
					AuthType:      "custom",
					CustomHeaders: map[string]string{"X-Auth": "comfy-custom-secret-307"},
				},
			},
		)
		if err != nil {
			t.Fatalf("custom auth headers error = %v", err)
		}
		if customHeaders["X-Auth"] != "comfy-custom-secret-307" {
			t.Fatalf("custom headers = %#v", customHeaders)
		}
		customHeaders["X-Auth"] = "mutated"
		again, err := generator.ComfyUIAuthHeaders(
			context.Background(),
			app.CreateImageRequest{
				Provider: "comfyui",
				Model:    "flux-schnell",
				Credentials: model.Credential{
					AuthType:      "custom",
					CustomHeaders: map[string]string{"X-Auth": "comfy-custom-secret-307"},
				},
			},
		)
		if err != nil || again["X-Auth"] != "comfy-custom-secret-307" {
			t.Fatalf("custom headers are not copied: %#v (%v)", again, err)
		}
	})

	t.Run("basic credentials from key vaults", func(t *testing.T) {
		blob := comfyUITestEncryptVaults(t, `{
			"authType":"basic",
			"username":"vault-user",
			"password":"vault-basic-secret-308"
		}`)
		headers, err := generator.ComfyUIAuthHeaders(
			context.Background(),
			app.CreateImageRequest{
				Provider:           "comfyui",
				Model:              "flux-schnell",
				EncryptedKeyVaults: &blob,
			},
		)
		if err != nil {
			t.Fatalf("headers error = %v", err)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString(
			[]byte("vault-user:vault-basic-secret-308"),
		)
		if headers["Authorization"] != want {
			t.Fatalf("headers = %#v", headers)
		}
	})

	t.Run("missing bearer api key is a typed error", func(t *testing.T) {
		_, err := generator.ComfyUIAuthHeaders(context.Background(), app.CreateImageRequest{
			Provider:    "comfyui",
			Model:       "flux-schnell",
			Credentials: model.Credential{AuthType: "bearer"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		if !strings.Contains(typed.Message, "Bearer token authentication requires API key") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}
