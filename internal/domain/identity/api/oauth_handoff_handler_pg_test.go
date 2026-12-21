package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func startOauthHandoffClient(
	t *testing.T,
	svc *app.OAuthHandoffService,
) identityv1connect.OauthHandoffServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, nil, func(mux *http.ServeMux) {
		api.NewOauthHandoffHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewOauthHandoffServiceClient(httpClient, url)
}

func TestOauthHandoffHandlerPGPublicLifecycle(t *testing.T) {
	resetDatabase(t)
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC))
	svc := app.NewOAuthHandoffService(testDB, app.WithOAuthHandoffClock(clock.Now))
	client := startOauthHandoffClient(t, svc)

	payload := mustStruct(t, map[string]any{"code": "auth-code", "state": "state-value"})
	created, err := client.CreateOauthHandoff(ctx, connect.NewRequest(&identityv1.CreateOauthHandoffRequest{
		Id: "handoff-1", Client: "desktop", Payload: payload,
	}))
	if err != nil {
		t.Fatalf("CreateOauthHandoff: %v", err)
	}
	if !created.Msg.GetCreated() || created.Msg.GetId() != "handoff-1" ||
		created.Msg.GetClient() != "desktop" ||
		!created.Msg.GetCreatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("created handoff = %+v", created.Msg)
	}
	createdJSON, _ := protojson.Marshal(created.Msg)
	if string(createdJSON) == "" || containsAny(string(createdJSON), "auth-code", "state-value") {
		t.Fatalf("CreateOauthHandoff echoed payload: %s", createdJSON)
	}

	// Same (id, client) is idempotent and keeps the first payload.
	replay, err := client.CreateOauthHandoff(ctx, connect.NewRequest(&identityv1.CreateOauthHandoffRequest{
		Id: "handoff-1", Client: "desktop",
		Payload: mustStruct(t, map[string]any{"code": "replacement"}),
	}))
	if err != nil || replay.Msg.GetCreated() {
		t.Fatalf("idempotent CreateOauthHandoff = %+v, %v", replay, err)
	}
	_, err = client.CreateOauthHandoff(ctx, connect.NewRequest(&identityv1.CreateOauthHandoffRequest{
		Id: "handoff-1", Client: "browser-extension", Payload: payload,
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = client.CreateOauthHandoff(ctx, connect.NewRequest(&identityv1.CreateOauthHandoffRequest{
		Id: "handoff-bad", Client: "desktop",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	exists, err := client.OauthHandoffExists(ctx, connect.NewRequest(
		&identityv1.OauthHandoffExistsRequest{Id: "handoff-1", Client: "desktop"}))
	if err != nil || !exists.Msg.GetExists() {
		t.Fatalf("OauthHandoffExists = %+v, %v", exists, err)
	}
	wrongExists, err := client.OauthHandoffExists(ctx, connect.NewRequest(
		&identityv1.OauthHandoffExistsRequest{Id: "handoff-1", Client: "mobile"}))
	if err != nil || wrongExists.Msg.GetExists() {
		t.Fatalf("wrong-client exists = %+v, %v", wrongExists, err)
	}

	_, err = client.FetchAndConsumeOauthHandoff(ctx, connect.NewRequest(
		&identityv1.FetchAndConsumeOauthHandoffRequest{Id: "handoff-1", Client: "mobile"}))
	requireCode(t, err, connect.CodeNotFound)
	consumed, err := client.FetchAndConsumeOauthHandoff(ctx, connect.NewRequest(
		&identityv1.FetchAndConsumeOauthHandoffRequest{Id: "handoff-1", Client: "desktop"}))
	if err != nil {
		t.Fatalf("FetchAndConsumeOauthHandoff: %v", err)
	}
	if consumed.Msg.GetId() != "handoff-1" || consumed.Msg.GetClient() != "desktop" ||
		consumed.Msg.GetPayload().AsMap()["code"] != "auth-code" ||
		consumed.Msg.GetPayload().AsMap()["state"] != "state-value" {
		t.Fatalf("consumed = %+v", consumed.Msg)
	}
	_, err = client.FetchAndConsumeOauthHandoff(ctx, connect.NewRequest(
		&identityv1.FetchAndConsumeOauthHandoffRequest{Id: "handoff-1", Client: "desktop"}))
	requireCode(t, err, connect.CodeNotFound)

	// Expiry and cleanup follow the baseline five-minute boundary.
	execSQL(t, `TRUNCATE TABLE oauth_handoffs`)
	base := clock.Now()
	createAt := func(id string, at time.Time) {
		clock.Set(at)
		_, err := client.CreateOauthHandoff(ctx, connect.NewRequest(&identityv1.CreateOauthHandoffRequest{
			Id: id, Client: "desktop", Payload: mustStruct(t, map[string]any{"id": id}),
		}))
		if err != nil {
			t.Fatalf("CreateOauthHandoff %s: %v", id, err)
		}
	}
	createAt("expired", base)
	createAt("cutoff", base.Add(time.Minute))
	createAt("live", base.Add(4*time.Minute))
	clock.Set(base.Add(6 * time.Minute))

	cutoffExists, err := client.OauthHandoffExists(ctx, connect.NewRequest(
		&identityv1.OauthHandoffExistsRequest{Id: "cutoff", Client: "desktop"}))
	if err != nil || cutoffExists.Msg.GetExists() {
		t.Fatalf("cutoff OauthHandoffExists = %+v, %v", cutoffExists, err)
	}
	_, err = client.FetchAndConsumeOauthHandoff(ctx, connect.NewRequest(
		&identityv1.FetchAndConsumeOauthHandoffRequest{Id: "cutoff", Client: "desktop"}))
	requireCode(t, err, connect.CodeNotFound)
	live, err := client.FetchAndConsumeOauthHandoff(ctx, connect.NewRequest(
		&identityv1.FetchAndConsumeOauthHandoffRequest{Id: "live", Client: "desktop"}))
	if err != nil || live.Msg.GetId() != "live" {
		t.Fatalf("live FetchAndConsume = %+v, %v", live, err)
	}
	cleanup, err := client.CleanupExpiredOauthHandoffs(ctx, connect.NewRequest(
		&identityv1.CleanupExpiredOauthHandoffsRequest{}))
	if err != nil || cleanup.Msg.GetDeleted() != 1 {
		t.Fatalf("CleanupExpiredOauthHandoffs = %+v, %v", cleanup, err)
	}
	var cutoffCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM oauth_handoffs WHERE id = 'cutoff'`).Scan(&cutoffCount); err != nil ||
		cutoffCount != 1 {
		t.Fatalf("cutoff count = %d, %v", cutoffCount, err)
	}
	_, err = client.FetchAndConsumeOauthHandoff(ctx, connect.NewRequest(
		&identityv1.FetchAndConsumeOauthHandoffRequest{Id: "expired", Client: "desktop"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = client.OauthHandoffExists(ctx, connect.NewRequest(
		&identityv1.OauthHandoffExistsRequest{Id: "", Client: "desktop"}))
	requireCode(t, err, connect.CodeInvalidArgument)
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && strings.Contains(value, needle) {
			return true
		}
	}
	return false
}
