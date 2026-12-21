package api_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	apiQuotaAcctAlice     = "11111111-1111-4111-8111-111111111111"
	apiQuotaAcctBob       = "22222222-2222-4222-8222-222222222222"
	apiQuotaAcctWSPublic  = "33333333-3333-4333-8333-333333333333"
	apiQuotaAcctWSPrivate = "44444444-4444-4444-8444-444444444444"
	apiQuotaAcctWSTwo     = "55555555-5555-4555-8555-555555555555"
	apiQuotaDevAlice      = "66666666-6666-4666-8666-666666666666"
	apiQuotaDevBob        = "77777777-7777-4777-8777-777777777777"
	apiQuotaDevWS         = "88888888-8888-4888-8888-888888888888"
	apiQuotaDevWSPrivate  = "99999999-9999-4999-8999-999999999999"
)

type quotaAPIServer struct {
	quota   agentv1connect.AgentQuotaServiceClient
	cron    agentv1connect.AgentCronJobServiceClient
	history agentv1connect.AgentHistoryJobServiceClient
}

func startQuotaAPIServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...api.HandlerOption,
) quotaAPIServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewQuotaHandler(db, opts...).Mount(mux)
	api.NewCronJobHandler(db, opts...).Mount(mux)
	api.NewHistoryJobHandler(db, opts...).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTestH2CClient(t)
	return quotaAPIServer{
		quota:   agentv1connect.NewAgentQuotaServiceClient(httpClient, server.URL),
		cron:    agentv1connect.NewAgentCronJobServiceClient(httpClient, server.URL),
		history: agentv1connect.NewAgentHistoryJobServiceClient(httpClient, server.URL),
	}
}
