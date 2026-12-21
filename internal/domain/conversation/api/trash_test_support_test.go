package api_test

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type trashTestServer struct {
	url          string
	client       conversationv1connect.TrashServiceClient
	conversation conversationv1connect.ConversationServiceClient
	h2c          *http.Client
}

func newTrashH2CClient(t *testing.T) *http.Client {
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

func startTrashServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) trashTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewTrashHandler(db).Mount(mux)
	api.NewConversationHandler(db).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTrashH2CClient(t)
	return trashTestServer{
		url:          server.URL,
		client:       conversationv1connect.NewTrashServiceClient(httpClient, server.URL, opts...),
		conversation: conversationv1connect.NewConversationServiceClient(httpClient, server.URL, opts...),
		h2c:          httpClient,
	}
}
