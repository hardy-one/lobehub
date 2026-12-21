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

func startOauthAppClient(
	t *testing.T,
	svc *app.OAuthAppService,
	actor *kernel.ActorContext,
) identityv1connect.OauthAppServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, actor, func(mux *http.ServeMux) {
		api.NewOauthAppHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewOauthAppServiceClient(httpClient, url)
}

func TestOauthAppHandlerPGPersonalSecretsAndLifecycle(t *testing.T) {
	setApiKeyTestSecret(t)
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "other_1")
	ctx := sessionTestContext(t)
	clock := newMutableClock(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	svc := app.NewOAuthAppService(testDB,
		app.WithOAuthAppClock(clock.Now),
		app.WithOAuthAppAPIScopesEnabled(false))
	owner := startOauthAppClient(t, svc, testActor(t, "owner_1", ""))
	other := startOauthAppClient(t, svc, testActor(t, "other_1", ""))

	created, err := owner.CreateOauthApp(ctx, connect.NewRequest(&identityv1.CreateOauthAppRequest{
		Name:         "Develop Center",
		Description:  sptr("The developer center"),
		LogoUri:      sptr("https://cdn.example.com/logo.png"),
		RedirectUris: []string{"https://dc.example.com/callback", "http://localhost:3022/callback"},
		Scopes:       []string{"openid", "profile", "email"},
		Type:         identityv1.OauthAppType_OAUTH_APP_TYPE_WEB,
	}))
	if err != nil {
		t.Fatalf("CreateOauthApp web: %v", err)
	}
	web := created.Msg.GetApp()
	sessionSecret := created.Msg.GetClientSecret()
	if web == nil || !strings.HasPrefix(web.GetId(), "lca_") || len(web.GetId()) != 28 ||
		web.GetName() != "Develop Center" || !web.GetHasSecret() ||
		web.GetTokenEndpointAuthMethod() != "client_secret_post" ||
		web.GetApplicationType() != "web" ||
		web.GetUserId() != "owner_1" || web.WorkspaceId != nil ||
		web.Enabled == nil || !web.GetEnabled() || web.GetIsFirstParty() ||
		len(web.GetRedirectUris()) != 2 || len(web.GetResponseTypes()) != 1 ||
		web.GetResponseTypes()[0] != "code" || len(web.GetGrants()) != 2 ||
		web.GetGrants()[0] != "authorization_code" ||
		len(web.GetScopes()) != 3 || !web.GetCreatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("created web app = %+v", web)
	}
	if sessionSecret == "" || !strings.HasPrefix(sessionSecret, "lcs_") {
		t.Fatalf("one-time client secret = %q", sessionSecret)
	}
	var storedSecret string
	if err := testDB.QueryRowContext(ctx,
		`SELECT client_secret FROM oidc_clients WHERE id = $1`, web.GetId()).Scan(&storedSecret); err != nil {
		t.Fatalf("query stored secret: %v", err)
	}
	if storedSecret == sessionSecret || strings.Contains(storedSecret, sessionSecret) ||
		!strings.Contains(storedSecret, ":") {
		t.Fatalf("stored secret is not encrypted: %q", storedSecret)
	}
	appJSON, err := protojson.Marshal(web)
	if err != nil {
		t.Fatalf("marshal app: %v", err)
	}
	if strings.Contains(string(appJSON), sessionSecret) || strings.Contains(string(appJSON), storedSecret) {
		t.Fatal("read app payload leaked a secret")
	}

	// List/Get never return the secret or the encrypted column.
	listed, err := owner.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{}))
	if err != nil || len(listed.Msg.GetItems()) != 1 {
		t.Fatalf("ListOauthApps = %+v, %v", listed, err)
	}
	listJSON, _ := protojson.Marshal(listed.Msg)
	if strings.Contains(string(listJSON), sessionSecret) || strings.Contains(string(listJSON), storedSecret) {
		t.Fatal("ListOauthApps leaked a secret")
	}
	got, err := owner.GetOauthAppById(ctx, connect.NewRequest(&identityv1.GetOauthAppByIdRequest{Id: web.GetId()}))
	if err != nil || got.Msg.GetApp().GetName() != "Develop Center" ||
		!got.Msg.GetApp().GetHasSecret() || got.Msg.GetApp().GetDescription() != "The developer center" {
		t.Fatalf("GetOauthAppById = %+v, %v", got, err)
	}
	if _, err := other.GetOauthAppById(ctx, connect.NewRequest(&identityv1.GetOauthAppByIdRequest{Id: web.GetId()})); err == nil {
		t.Fatal("cross-user GetOauthAppById unexpectedly succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if otherList, err := other.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{})); err != nil ||
		len(otherList.Msg.GetItems()) != 0 {
		t.Fatalf("other user ListOauthApps = %+v, %v", otherList, err)
	}

	// Web app created with issue_secret=false has no secret until rotation.
	clock.Advance(time.Minute)
	deferred, err := owner.CreateOauthApp(ctx, connect.NewRequest(&identityv1.CreateOauthAppRequest{
		Name:        "Deferred",
		Type:        identityv1.OauthAppType_OAUTH_APP_TYPE_WEB,
		IssueSecret: bptr(false),
	}))
	if err != nil || deferred.Msg.GetApp().GetHasSecret() || deferred.Msg.ClientSecret != nil ||
		len(deferred.Msg.GetApp().GetRedirectUris()) != 0 {
		t.Fatalf("CreateOauthApp deferred = %+v, %v", deferred, err)
	}
	rotated, err := owner.RotateOauthAppSecret(ctx, connect.NewRequest(
		&identityv1.RotateOauthAppSecretRequest{Id: deferred.Msg.GetApp().GetId()}))
	if err != nil || !strings.HasPrefix(rotated.Msg.GetClientSecret(), "lcs_") {
		t.Fatalf("RotateOauthAppSecret = %+v, %v", rotated, err)
	}
	if gotDeferred, err := owner.GetOauthAppById(ctx, connect.NewRequest(
		&identityv1.GetOauthAppByIdRequest{Id: deferred.Msg.GetApp().GetId()})); err != nil ||
		!gotDeferred.Msg.GetApp().GetHasSecret() {
		t.Fatalf("deferred app after rotate = %+v, %v", gotDeferred, err)
	}

	// Unspecified type selects a public device client.
	clock.Advance(time.Minute)
	device, err := owner.CreateOauthApp(ctx, connect.NewRequest(&identityv1.CreateOauthAppRequest{
		Name:         "CLI",
		RedirectUris: []string{"https://ignored.example.com/callback"},
		Type:         identityv1.OauthAppType_OAUTH_APP_TYPE_UNSPECIFIED,
	}))
	if err != nil {
		t.Fatalf("CreateOauthApp device: %v", err)
	}
	deviceApp := device.Msg.GetApp()
	if device.Msg.ClientSecret != nil || deviceApp.GetHasSecret() ||
		deviceApp.GetTokenEndpointAuthMethod() != "none" ||
		deviceApp.GetApplicationType() != "native" ||
		len(deviceApp.GetRedirectUris()) != 0 || len(deviceApp.GetResponseTypes()) != 0 ||
		len(deviceApp.GetGrants()) != 2 ||
		deviceApp.GetGrants()[0] != "urn:ietf:params:oauth:grant-type:device_code" {
		t.Fatalf("device app = %+v", device)
	}
	if _, err := owner.RotateOauthAppSecret(ctx, connect.NewRequest(
		&identityv1.RotateOauthAppSecretRequest{Id: deviceApp.GetId()})); err == nil {
		t.Fatal("device app rotation unexpectedly succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Update validation and tri-state patches.
	clock.Advance(time.Minute)
	newName := "Renamed Center"
	newLogo := "https://cdn.example.com/new.png"
	updateResp, err := owner.UpdateOauthApp(ctx, connect.NewRequest(&identityv1.UpdateOauthAppRequest{
		Id: web.GetId(),
		Value: &identityv1.UpdateOauthAppValue{
			Name:        &newName,
			Description: &identityv1.OauthAppStringPatch{},
			LogoUri:     &identityv1.OauthAppStringPatch{Value: &newLogo},
			RedirectUris: &identityv1.OauthAppRedirectUrisPatch{
				Values: []string{"https://dc.example.com/new-callback"},
			},
			Scopes: &identityv1.OauthAppScopesPatch{Values: []string{"openid"}},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateOauthApp: %v", err)
	}
	updated := updateResp.Msg.GetApp()
	if updated.GetName() != newName || updated.Description != nil ||
		updated.GetLogoUri() != newLogo ||
		len(updated.GetRedirectUris()) != 1 ||
		updated.GetRedirectUris()[0] != "https://dc.example.com/new-callback" ||
		len(updated.GetScopes()) != 1 || updated.GetScopes()[0] != "openid" ||
		!updated.GetUpdatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("updated app = %+v", updated)
	}
	for name, req := range map[string]*identityv1.UpdateOauthAppRequest{
		"empty": {Id: web.GetId(), Value: &identityv1.UpdateOauthAppValue{}},
		"bad redirect": {
			Id: web.GetId(),
			Value: &identityv1.UpdateOauthAppValue{
				RedirectUris: &identityv1.OauthAppRedirectUrisPatch{
					Values: []string{"http://public.example.com/callback"},
				},
			},
		},
		"bad logo": {
			Id: web.GetId(),
			Value: &identityv1.UpdateOauthAppValue{
				LogoUri: &identityv1.OauthAppStringPatch{Value: sptr("data:image/png;base64,abc")},
			},
		},
		"bad scope": {
			Id: web.GetId(),
			Value: &identityv1.UpdateOauthAppValue{
				Scopes: &identityv1.OauthAppScopesPatch{Values: []string{"*"}},
			},
		},
		"missing": {
			Id: "missing",
			Value: &identityv1.UpdateOauthAppValue{
				Name: sptr("Nope"),
			},
		},
	} {
		_, err := owner.UpdateOauthApp(ctx, connect.NewRequest(req))
		if name == "missing" {
			requireCode(t, err, connect.CodeNotFound)
		} else {
			requireCode(t, err, connect.CodeInvalidArgument)
		}
	}
	deviceAfterUpdate, err := owner.UpdateOauthApp(ctx, connect.NewRequest(&identityv1.UpdateOauthAppRequest{
		Id: deviceApp.GetId(),
		Value: &identityv1.UpdateOauthAppValue{
			RedirectUris: &identityv1.OauthAppRedirectUrisPatch{
				Values: []string{"https://ignored.example.com/callback"},
			},
		},
	}))
	if err != nil || len(deviceAfterUpdate.Msg.GetApp().GetRedirectUris()) != 0 {
		t.Fatalf("device redirect update = %+v, %v", deviceAfterUpdate, err)
	}

	// Enable/disable lifecycle and delete cascade.
	disabled, err := owner.SetOauthAppEnabled(ctx, connect.NewRequest(
		&identityv1.SetOauthAppEnabledRequest{Id: web.GetId(), Enabled: false}))
	if err != nil || disabled.Msg.GetApp().GetEnabled() {
		t.Fatalf("SetOauthAppEnabled(false) = %+v, %v", disabled, err)
	}
	enabled, err := owner.SetOauthAppEnabled(ctx, connect.NewRequest(
		&identityv1.SetOauthAppEnabledRequest{Id: web.GetId(), Enabled: true}))
	if err != nil || !enabled.Msg.GetApp().GetEnabled() {
		t.Fatalf("SetOauthAppEnabled(true) = %+v, %v", enabled, err)
	}
	execSQL(t, `INSERT INTO oidc_consents (user_id, client_id, scopes)
		VALUES ('owner_1', $1, ARRAY['openid'])`, web.GetId())
	execSQL(t, `INSERT INTO oidc_authorization_codes
		(id, data, expires_at, user_id, client_id)
		VALUES ('auth_code_hash', '{}'::jsonb, now() + interval '5 minutes', 'owner_1', $1)`, web.GetId())
	deleted, err := owner.DeleteOauthApp(ctx, connect.NewRequest(
		&identityv1.DeleteOauthAppRequest{Id: web.GetId()}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteOauthApp = %+v, %v", deleted, err)
	}
	deletedAgain, err := owner.DeleteOauthApp(ctx, connect.NewRequest(
		&identityv1.DeleteOauthAppRequest{Id: web.GetId()}))
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteOauthApp = %+v, %v", deletedAgain, err)
	}
	for _, table := range []string{"oidc_consents", "oidc_authorization_codes"} {
		var childCount int
		if err := testDB.QueryRowContext(ctx,
			`SELECT count(*) FROM `+table+` WHERE client_id = $1`, web.GetId()).Scan(&childCount); err != nil ||
			childCount != 0 {
			t.Fatalf("%s count = %d, %v", table, childCount, err)
		}
	}

	// Unauthenticated requests fail before any database access.
	noActor := startOauthAppClient(t, svc, nil)
	_, err = noActor.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
}

func TestOauthAppHandlerPGWorkspaceAdminAndMachineClientGuard(t *testing.T) {
	setApiKeyTestSecret(t)
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "admin_2")
	insertUser(t, "member_1")
	insertUser(t, "outsider_1")
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspace(t, "ws_2", "outsider_1")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "admin_2", "admin", false)
	insertWorkspaceMember(t, "ws_1", "member_1", "member", false)
	insertWorkspaceMember(t, "ws_2", "outsider_1", "owner", false)

	ctx := sessionTestContext(t)
	svc := app.NewOAuthAppService(testDB, app.WithOAuthAppAPIScopesEnabled(false))
	ownerWS := startOauthAppClient(t, svc, testActor(t, "owner_1", "ws_1"))
	adminWS := startOauthAppClient(t, svc, testActor(t, "admin_2", "ws_1"))
	memberWS := startOauthAppClient(t, svc, testActor(t, "member_1", "ws_1"))
	outsiderWS := startOauthAppClient(t, svc, testActor(t, "outsider_1", "ws_1"))
	ownerPersonal := startOauthAppClient(t, svc, testActor(t, "owner_1", ""))
	otherWS := startOauthAppClient(t, svc, testActor(t, "outsider_1", "ws_2"))

	created, err := ownerWS.CreateOauthApp(ctx, connect.NewRequest(&identityv1.CreateOauthAppRequest{
		Name:   "Workspace Client",
		Type:   identityv1.OauthAppType_OAUTH_APP_TYPE_WEB,
		Scopes: []string{"openid"},
	}))
	if err != nil {
		t.Fatalf("workspace CreateOauthApp: %v", err)
	}
	workspaceApp := created.Msg.GetApp()
	if workspaceApp.GetWorkspaceId() != "ws_1" || workspaceApp.GetUserId() != "owner_1" {
		t.Fatalf("workspace app scope = %+v", workspaceApp)
	}
	if _, err := ownerPersonal.CreateOauthApp(ctx, connect.NewRequest(&identityv1.CreateOauthAppRequest{
		Name: "Personal Client",
	})); err != nil {
		t.Fatalf("personal CreateOauthApp: %v", err)
	}

	// Every member may read workspace apps, but only owner/admin may write.
	memberList, err := memberWS.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{}))
	if err != nil || len(memberList.Msg.GetItems()) != 1 ||
		memberList.Msg.GetItems()[0].GetId() != workspaceApp.GetId() {
		t.Fatalf("member ListOauthApps = %+v, %v", memberList, err)
	}
	personalList, err := ownerPersonal.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{}))
	if err != nil || len(personalList.Msg.GetItems()) != 1 ||
		personalList.Msg.GetItems()[0].GetWorkspaceId() != "" {
		t.Fatalf("personal ListOauthApps = %+v, %v", personalList, err)
	}
	if otherList, err := otherWS.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{})); err != nil ||
		len(otherList.Msg.GetItems()) != 0 {
		t.Fatalf("other workspace ListOauthApps = %+v, %v", otherList, err)
	}
	_, err = outsiderWS.ListOauthApps(ctx, connect.NewRequest(&identityv1.ListOauthAppsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)

	for name, call := range map[string]func() error{
		"create": func() error {
			_, err := memberWS.CreateOauthApp(ctx, connect.NewRequest(&identityv1.CreateOauthAppRequest{Name: "Denied"}))
			return err
		},
		"update": func() error {
			_, err := memberWS.UpdateOauthApp(ctx, connect.NewRequest(&identityv1.UpdateOauthAppRequest{
				Id: workspaceApp.GetId(), Value: &identityv1.UpdateOauthAppValue{Name: sptr("Denied")},
			}))
			return err
		},
		"enable": func() error {
			_, err := memberWS.SetOauthAppEnabled(ctx, connect.NewRequest(
				&identityv1.SetOauthAppEnabledRequest{Id: workspaceApp.GetId(), Enabled: true}))
			return err
		},
		"delete": func() error {
			_, err := memberWS.DeleteOauthApp(ctx, connect.NewRequest(
				&identityv1.DeleteOauthAppRequest{Id: workspaceApp.GetId()}))
			return err
		},
	} {
		t.Run("member denied "+name, func(t *testing.T) {
			requireCode(t, call(), connect.CodePermissionDenied)
		})
	}

	// client_credentials apps can only be rotated/re-enabled by their creator.
	execSQL(t, `INSERT INTO oidc_clients
		(id, name, redirect_uris, grants, response_types, scopes,
		 token_endpoint_auth_method, application_type, is_first_party,
		 user_id, workspace_id, enabled)
		VALUES ('lca_machine', 'Machine', ARRAY[]::text[], ARRAY['client_credentials'],
			ARRAY[]::text[], ARRAY['openid'], 'client_secret_post', 'web', false,
			'owner_1', 'ws_1', true)`)
	_, err = adminWS.SetOauthAppEnabled(ctx, connect.NewRequest(
		&identityv1.SetOauthAppEnabledRequest{Id: "lca_machine", Enabled: true}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = adminWS.RotateOauthAppSecret(ctx, connect.NewRequest(
		&identityv1.RotateOauthAppSecretRequest{Id: "lca_machine"}))
	requireCode(t, err, connect.CodePermissionDenied)
	rotated, err := ownerWS.RotateOauthAppSecret(ctx, connect.NewRequest(
		&identityv1.RotateOauthAppSecretRequest{Id: "lca_machine"}))
	if err != nil || rotated.Msg.GetClientSecret() == "" {
		t.Fatalf("creator RotateOauthAppSecret = %+v, %v", rotated, err)
	}
	disabled, err := adminWS.SetOauthAppEnabled(ctx, connect.NewRequest(
		&identityv1.SetOauthAppEnabledRequest{Id: "lca_machine", Enabled: false}))
	if err != nil || disabled.Msg.GetApp().GetEnabled() {
		t.Fatalf("admin disable machine client = %+v, %v", disabled, err)
	}
}
