package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type apiKeyTestServer struct {
	url    string
	client identityv1connect.ApiKeyServiceClient
	h2c    *http.Client
}

func startApiKeyServer(t *testing.T, svc *app.APIKeyService, actor *kernel.ActorContext, opts ...connect.ClientOption) apiKeyTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewApiKeyHandlerWithService(svc).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newH2CClient(t)
	client := identityv1connect.NewApiKeyServiceClient(httpClient, server.URL, opts...)
	return apiKeyTestServer{url: server.URL, client: client, h2c: httpClient}
}

func setApiKeyTestSecret(t *testing.T) string {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{6}, 32))
	t.Setenv(store.EnvKeyVaultsSecret, secret)
	t.Setenv(store.EnvKeyVaultsFallbackSecret, "")
	return secret
}

type mutableClock struct {
	mu  sync.Mutex
	now time.Time
}

func newMutableClock(now time.Time) *mutableClock {
	return &mutableClock{now: now}
}

func (c *mutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mutableClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *mutableClock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

type recordingLastUsed struct {
	ch chan string
}

func newRecordingLastUsed() *recordingLastUsed {
	return &recordingLastUsed{ch: make(chan string, 16)}
}

func (r *recordingLastUsed) UpdateLastUsed(_ context.Context, apiKeyID string) error {
	select {
	case r.ch <- apiKeyID:
	default:
	}
	return nil
}

func testAPIKeyActor(t *testing.T, userID, workspaceID string, scopes []string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAPIKeyPrincipal(userID, workspaceID, scopes)
	if err != nil {
		t.Fatalf("NewAPIKeyPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}
