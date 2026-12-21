package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func startDataTestServer(
	t *testing.T,
	actor *kernel.ActorContext,
	mount func(*http.ServeMux),
) (string, *http.Client) {
	t.Helper()
	mux := http.NewServeMux()
	mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	return server.URL, newH2CClient(t)
}
