package api_test

import (
	"context"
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
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type authTestServer struct {
	url    string
	client identityv1connect.AuthServiceClient
	h2c    *http.Client
}

func startAuthServer(
	t *testing.T,
	svc *app.AuthService,
	actor *kernel.ActorContext,
	now func() time.Time,
	opts ...connect.ClientOption,
) authTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewAuthHandlerWithService(svc, api.WithAuthHandlerClock(now)).Mount(mux)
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
	client := identityv1connect.NewAuthServiceClient(httpClient, server.URL, opts...)
	return authTestServer{url: server.URL, client: client, h2c: httpClient}
}

func resetAuthDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		two_factor,
		passkey,
		auth_sessions,
		accounts,
		verifications,
		users
		RESTART IDENTITY CASCADE`)
}

type authMutableClock struct {
	mu  sync.Mutex
	now time.Time
}

func newAuthMutableClock(now time.Time) *authMutableClock {
	return &authMutableClock{now: now}
}

func (c *authMutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *authMutableClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func authTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}
