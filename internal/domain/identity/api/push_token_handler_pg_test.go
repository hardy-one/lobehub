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
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func startPushTokenClient(
	t *testing.T,
	svc *app.PushTokenService,
	actor *kernel.ActorContext,
) identityv1connect.PushTokenServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, actor, func(mux *http.ServeMux) {
		api.NewPushTokenHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewPushTokenServiceClient(httpClient, url)
}

func TestPushTokenHandlerPGRegisterUpsertAndUnregister(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "other_1")
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC))
	svc := app.NewPushTokenService(testDB, app.WithPushTokenClock(clock.Now))
	owner := startPushTokenClient(t, svc, testActor(t, "owner_1", ""))
	other := startPushTokenClient(t, svc, testActor(t, "other_1", ""))

	expo := "ExponentPushToken[first-token]"
	live := "live-activity-token-1"
	appVersion := "1.0.0"
	locale := "en-US"
	sandbox := "sandbox"
	registered, err := owner.RegisterPushToken(ctx, connect.NewRequest(&identityv1.RegisterPushTokenRequest{
		DeviceId:                     "device-1",
		ExpoToken:                    expo,
		Platform:                     "ios",
		AppVersion:                   &appVersion,
		Locale:                       &locale,
		ApnsEnvironment:              &sandbox,
		LiveActivityPushToStartToken: &live,
	}))
	if err != nil {
		t.Fatalf("RegisterPushToken: %v", err)
	}
	token := registered.Msg.GetToken()
	if token.GetId() == "" || token.GetUserId() != "owner_1" ||
		token.GetDeviceId() != "device-1" || token.GetPlatform() != "ios" ||
		token.GetApp() != "lobehub" || token.GetApnsEnvironment() != sandbox ||
		token.GetAppVersion() != appVersion || token.GetLocale() != locale ||
		!token.GetCreatedAt().AsTime().Equal(clock.Now()) ||
		!token.GetLastSeenAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("registered token metadata = %+v", token)
	}
	registeredJSON, _ := protojson.Marshal(registered.Msg)
	if strings.Contains(string(registeredJSON), expo) ||
		strings.Contains(string(registeredJSON), live) ||
		strings.Contains(string(registeredJSON), "expoToken") {
		t.Fatalf("RegisterPushToken response leaked token data: %s", registeredJSON)
	}
	var storedExpo, storedLive string
	if err := testDB.QueryRowContext(ctx,
		`SELECT expo_token, live_activity_push_to_start_token FROM push_tokens WHERE id = $1`,
		token.GetId()).Scan(&storedExpo, &storedLive); err != nil {
		t.Fatalf("query stored token: %v", err)
	}
	if storedExpo != expo || storedLive != live {
		t.Fatalf("stored token columns = %q/%q", storedExpo, storedLive)
	}

	// Re-registering the same device refreshes fields in place.
	clock.Advance(time.Hour)
	newExpo := "ExponentPushToken[second-token]"
	newLive := "live-activity-token-2"
	newVersion := "2.0.0"
	newLocale := "zh-CN"
	production := "production"
	refreshed, err := owner.RegisterPushToken(ctx, connect.NewRequest(&identityv1.RegisterPushTokenRequest{
		DeviceId:                     "device-1",
		ExpoToken:                    newExpo,
		Platform:                     "android",
		App:                          sptr("lobehub"),
		AppVersion:                   &newVersion,
		Locale:                       &newLocale,
		ApnsEnvironment:              &production,
		LiveActivityPushToStartToken: &newLive,
	}))
	if err != nil {
		t.Fatalf("refresh RegisterPushToken: %v", err)
	}
	refreshedToken := refreshed.Msg.GetToken()
	if refreshedToken.GetId() != token.GetId() ||
		!refreshedToken.GetCreatedAt().AsTime().Equal(clock.Now().Add(-time.Hour)) ||
		!refreshedToken.GetLastSeenAt().AsTime().Equal(clock.Now()) ||
		refreshedToken.GetPlatform() != "android" ||
		refreshedToken.GetAppVersion() != newVersion ||
		refreshedToken.GetLocale() != newLocale ||
		refreshedToken.GetApnsEnvironment() != production {
		t.Fatalf("refreshed token = %+v", refreshedToken)
	}
	var deviceRows int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM push_tokens WHERE user_id = 'owner_1' AND device_id = 'device-1'`).
		Scan(&deviceRows); err != nil || deviceRows != 1 {
		t.Fatalf("upsert row count = %d, %v", deviceRows, err)
	}

	// Lobot requires an iOS APNs hex token plus its environment.
	lobotToken := strings.Repeat("ab", 32)
	lobot, err := owner.RegisterPushToken(ctx, connect.NewRequest(&identityv1.RegisterPushTokenRequest{
		DeviceId: "lobot-device", ExpoToken: lobotToken, Platform: "ios",
		App: sptr("lobot"), ApnsEnvironment: &sandbox,
	}))
	if err != nil || lobot.Msg.GetToken().GetApp() != "lobot" ||
		lobot.Msg.GetToken().GetApnsEnvironment() != sandbox {
		t.Fatalf("Lobot RegisterPushToken = %+v, %v", lobot, err)
	}
	invalidCases := map[string]*identityv1.RegisterPushTokenRequest{
		"missing device": {ExpoToken: "t", Platform: "ios"},
		"missing expo":   {DeviceId: "d", Platform: "ios"},
		"bad platform":   {DeviceId: "d", ExpoToken: "t", Platform: "web"},
		"bad app":        {DeviceId: "d", ExpoToken: "t", Platform: "ios", App: sptr("")},
		"bad apns": {
			DeviceId: "d", ExpoToken: "t", Platform: "ios", ApnsEnvironment: sptr("staging"),
		},
		"lobot android": {
			DeviceId: "d", ExpoToken: lobotToken, Platform: "android",
			App: sptr("lobot"), ApnsEnvironment: &sandbox,
		},
		"lobot no apns": {
			DeviceId: "d", ExpoToken: lobotToken, Platform: "ios", App: sptr("lobot"),
		},
		"lobot bad token": {
			DeviceId: "d", ExpoToken: "short", Platform: "ios",
			App: sptr("lobot"), ApnsEnvironment: &sandbox,
		},
		"empty live activity": {
			DeviceId: "d", ExpoToken: "t", Platform: "ios",
			LiveActivityPushToStartToken: sptr(""),
		},
	}
	for name, req := range invalidCases {
		_, err := owner.RegisterPushToken(ctx, connect.NewRequest(req))
		if err == nil {
			t.Fatalf("invalid case %s unexpectedly succeeded", name)
		}
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Same device on another user is an independent registration.
	otherRegistered, err := other.RegisterPushToken(ctx, connect.NewRequest(&identityv1.RegisterPushTokenRequest{
		DeviceId: "device-1", ExpoToken: "ExponentPushToken[other]", Platform: "android",
	}))
	if err != nil || otherRegistered.Msg.GetToken().GetId() == token.GetId() ||
		otherRegistered.Msg.GetToken().GetUserId() != "other_1" {
		t.Fatalf("other RegisterPushToken = %+v, %v", otherRegistered, err)
	}

	// Unregister is scoped, idempotent, and fences stale tokens.
	wrongExpo := "ExponentPushToken[stale]"
	removed, err := other.UnregisterPushToken(ctx, connect.NewRequest(
		&identityv1.UnregisterPushTokenRequest{DeviceId: "device-1"}))
	if err != nil || !removed.Msg.GetSuccess() {
		t.Fatalf("other UnregisterPushToken = %+v, %v", removed, err)
	}
	var ownerRow int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM push_tokens WHERE id = $1`, token.GetId()).Scan(&ownerRow); err != nil ||
		ownerRow != 1 {
		t.Fatalf("owner row after other unregister = %d, %v", ownerRow, err)
	}
	removed, err = owner.UnregisterPushToken(ctx, connect.NewRequest(
		&identityv1.UnregisterPushTokenRequest{DeviceId: "device-1", ExpoToken: &wrongExpo}))
	if err != nil || !removed.Msg.GetSuccess() {
		t.Fatalf("wrong-token UnregisterPushToken = %+v, %v", removed, err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM push_tokens WHERE id = $1`, token.GetId()).Scan(&ownerRow); err != nil ||
		ownerRow != 1 {
		t.Fatalf("owner row after stale unregister = %d, %v", ownerRow, err)
	}
	removed, err = owner.UnregisterPushToken(ctx, connect.NewRequest(
		&identityv1.UnregisterPushTokenRequest{DeviceId: "device-1", ExpoToken: &newExpo}))
	if err != nil || !removed.Msg.GetSuccess() {
		t.Fatalf("matching UnregisterPushToken = %+v, %v", removed, err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM push_tokens WHERE id = $1`, token.GetId()).Scan(&ownerRow); err != nil ||
		ownerRow != 0 {
		t.Fatalf("owner row after unregister = %d, %v", ownerRow, err)
	}
	removed, err = owner.UnregisterPushToken(ctx, connect.NewRequest(
		&identityv1.UnregisterPushTokenRequest{DeviceId: "device-1"}))
	if err != nil || !removed.Msg.GetSuccess() {
		t.Fatalf("idempotent UnregisterPushToken = %+v, %v", removed, err)
	}
	empty := ""
	_, err = owner.UnregisterPushToken(ctx, connect.NewRequest(
		&identityv1.UnregisterPushTokenRequest{DeviceId: "device-1", ExpoToken: &empty}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.UnregisterPushToken(ctx, connect.NewRequest(
		&identityv1.UnregisterPushTokenRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)

	_, err = startPushTokenClient(t, svc, nil).RegisterPushToken(ctx, connect.NewRequest(
		&identityv1.RegisterPushTokenRequest{
			DeviceId: "d", ExpoToken: "t", Platform: "ios",
		}))
	requireCode(t, err, connect.CodeUnauthenticated)
}
