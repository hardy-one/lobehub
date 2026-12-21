package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const oauthAPITestSecret = "oauth-server-api-test-hmac-secret"

func insertOAuthAPIClient(t *testing.T, id, ownerUserID string, workspaceID any, enabled, firstParty bool) {
	t.Helper()
	execSQL(t, `INSERT INTO oidc_clients
		(id, name, redirect_uris, grants, response_types, scopes, token_endpoint_auth_method,
		 application_type, is_first_party, user_id, workspace_id, enabled, accessed_at, created_at, updated_at)
		VALUES ($1::varchar, $1::text, '{}', '{authorization_code,refresh_token}', '{code}', '{openid,profile,email}',
		 'none', 'native', $2, $3, $4, $5, now(), now(), now())`,
		id, firstParty, ownerUserID, workspaceID, enabled)
}

func newOAuthAPIService(t *testing.T, clock *mutableClock) *app.OAuthServerService {
	t.Helper()
	return app.NewOAuthServerService(testDB,
		app.WithOAuthServerClock(clock.Now),
		app.WithOAuthServerHashSecrets(store.HashSecrets{Active: oauthAPITestSecret}))
}

func startOAuthAPIClient(
	t *testing.T,
	svc *app.OAuthServerService,
	actor *kernel.ActorContext,
) identityv1connect.OauthServerServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, actor, func(mux *http.ServeMux) {
		api.NewOauthServerHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewOauthServerServiceClient(httpClient, url)
}

func oauthAPITimestamp(value time.Time) *timestamppb.Timestamp {
	return timestamppb.New(value.UTC())
}

func countOAuthAPIRows(t *testing.T, table, column, value string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE "+column+" = $1", value).Scan(&count); err != nil {
		t.Fatalf("count %s.%s: %v", table, column, err)
	}
	return count
}

func requireOAuthAPICode(t *testing.T, err error, want connect.Code) *connect.Error {
	t.Helper()
	return requireCode(t, err, want)
}
