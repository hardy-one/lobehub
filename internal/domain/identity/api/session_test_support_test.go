package api_test

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"

	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type sessionTestServer struct {
	url    string
	client identityv1connect.IdentityServiceClient
	h2c    *http.Client
}

func newSessionH2CClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func startSessionServer(t *testing.T, db *sql.DB, actor *kernel.ActorContext, opts ...connect.ClientOption) sessionTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewSessionHandler(db).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newSessionH2CClient(t)
	client := identityv1connect.NewIdentityServiceClient(httpClient, server.URL, opts...)
	return sessionTestServer{url: server.URL, client: client, h2c: httpClient}
}

func sessionTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func sptr(value string) *string { return &value }
func bptr(value bool) *bool     { return &value }
func i32ptr(value int32) *int32 { return &value }

func mustStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	converted, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return converted
}

func mustValue(t *testing.T, value any) *structpb.Value {
	t.Helper()
	converted, err := structpb.NewValue(value)
	if err != nil {
		t.Fatalf("structpb.NewValue: %v", err)
	}
	return converted
}

func requireGenericInternal(t *testing.T, err error) {
	t.Helper()
	connectErr := requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("internal message = %q, want generic message", connectErr.Message())
	}
}
