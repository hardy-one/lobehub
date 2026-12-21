package store_test

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func oidcClock(start time.Time) (*time.Time, func() time.Time) {
	current := start
	return &current, func() time.Time { return current }
}

func TestOIDCClientStorePersonalLifecycleAndSecrets(t *testing.T) {
	ctx := testContext(t)
	setAPIKeyTestSecret(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")

	start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	current, clock := oidcClock(start)
	clients := store.NewOIDCClientStore(testDB, store.OIDCClientStoreOptions{
		UserID: "user_1",
		Clock:  clock,
	})
	other := store.NewOIDCClientStore(testDB, store.OIDCClientStoreOptions{
		UserID: "user_2",
		Clock:  clock,
	})

	webSecret := "client_secret_post"
	webType := "web"
	logo := "https://cdn.example.com/logo.png"
	desc := "Develop center"
	createdSecret, err := clients.Create(ctx, store.OIDCClientCreateParams{
		Name:                    "Develop Center",
		Description:             &desc,
		LogoURI:                 &logo,
		RedirectURIs:            []string{"https://dc.example.com/callback"},
		Grants:                  []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		Scopes:                  []string{"openid", "profile", "email", "offline_access"},
		TokenEndpointAuthMethod: &webSecret,
		ApplicationType:         &webType,
		IssueSecret:             true,
	})
	if err != nil {
		t.Fatalf("Create web client: %v", err)
	}
	web := createdSecret.Client
	if web == nil || !web.HasSecret || !strings.HasPrefix(web.ID, store.OIDCClientIDPrefix) ||
		len(web.ID) != len(store.OIDCClientIDPrefix)+store.OIDCClientIDSize {
		t.Fatalf("created web client = %+v", web)
	}
	if createdSecret.Secret == nil || !strings.HasPrefix(*createdSecret.Secret, store.OIDCClientSecretPrefix) {
		t.Fatalf("plaintext secret = %v", createdSecret.Secret)
	}
	plaintext := *createdSecret.Secret
	if len(plaintext) != len(store.OIDCClientSecretPrefix)+43 {
		t.Fatalf("plaintext secret length = %d, want %d", len(plaintext), len(store.OIDCClientSecretPrefix)+43)
	}
	if web.Enabled == nil || !*web.Enabled || web.UserID == nil || *web.UserID != "user_1" ||
		web.WorkspaceID != nil || !web.CreatedAt.Equal(start) || !web.UpdatedAt.Equal(start) ||
		web.AccessedAt.Equal(time.Time{}) {
		t.Fatalf("created web metadata = %+v", web)
	}
	if len(web.RedirectURIs) != 1 || web.RedirectURIs[0] != "https://dc.example.com/callback" ||
		len(web.Grants) != 2 || len(web.Scopes) != 4 || web.Description == nil ||
		*web.Description != desc || web.LogoURI == nil || *web.LogoURI != logo {
		t.Fatalf("created web arrays/fields = %+v", web)
	}

	var storedSecret string
	var enabled bool
	if err := testDB.QueryRowContext(ctx,
		`SELECT client_secret, enabled FROM oidc_clients WHERE id = $1`, web.ID).
		Scan(&storedSecret, &enabled); err != nil {
		t.Fatalf("query stored secret: %v", err)
	}
	if storedSecret == plaintext || strings.Contains(storedSecret, plaintext) || !strings.Contains(storedSecret, ":") {
		t.Fatalf("stored secret is not encrypted: %q", storedSecret)
	}
	if !enabled {
		t.Fatal("enabled column should be true on create")
	}

	// A confidential client can be created without issuing a secret yet.
	*current = current.Add(time.Minute)
	noSecret, err := clients.Create(ctx, store.OIDCClientCreateParams{
		Name:                    "Deferred Secret",
		RedirectURIs:            []string{},
		Grants:                  []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		Scopes:                  []string{"openid"},
		TokenEndpointAuthMethod: &webSecret,
		ApplicationType:         &webType,
		IssueSecret:             false,
	})
	if err != nil {
		t.Fatalf("Create web without secret: %v", err)
	}
	if noSecret.Secret != nil || noSecret.Client.HasSecret {
		t.Fatalf("deferred web client = %+v secret=%v", noSecret.Client, noSecret.Secret)
	}

	// A device client is a public client with no secret.
	*current = current.Add(time.Minute)
	noneAuth := "none"
	nativeType := "native"
	device, err := clients.Create(ctx, store.OIDCClientCreateParams{
		Name:                    "CLI",
		RedirectURIs:            []string{},
		Grants:                  []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"},
		ResponseTypes:           []string{},
		Scopes:                  []string{"openid"},
		TokenEndpointAuthMethod: &noneAuth,
		ApplicationType:         &nativeType,
		IssueSecret:             false,
	})
	if err != nil || device.Secret != nil || device.Client.HasSecret {
		t.Fatalf("Create device = %+v secret=%v err=%v", device, device.Secret, err)
	}

	// List ordering: newest first, id desc tie-breaker.
	list, err := clients.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 || list[0].ID != device.Client.ID || list[1].ID != noSecret.Client.ID ||
		list[2].ID != web.ID {
		t.Fatalf("list order/ids = %+v", list)
	}
	if records, err := other.List(ctx); err != nil || len(records) != 0 {
		t.Fatalf("cross-user List = %+v, %v", records, err)
	}
	if rec, err := other.FindByID(ctx, web.ID); err != nil || rec != nil {
		t.Fatalf("cross-user FindByID = %+v, %v", rec, err)
	}

	// Update patches arrays, tri-state nullable columns and updated_at.
	*current = current.Add(time.Hour)
	newName := "Renamed Center"
	newLogo := "https://cdn.example.com/new.png"
	redirectPatch := []string{"https://dc.example.com/new-callback"}
	scopePatch := []string{"openid", "email"}
	updated, err := clients.Update(ctx, web.ID, store.OIDCClientUpdateParams{
		Name:         &newName,
		Description:  store.SetOptional[*string](nil),
		LogoURI:      store.SetOptional(&newLogo),
		RedirectURIs: &redirectPatch,
		Scopes:       &scopePatch,
	})
	if err != nil || updated == nil {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	if updated.Name != newName || updated.Description != nil || updated.LogoURI == nil ||
		*updated.LogoURI != newLogo || updated.RedirectURIs[0] != redirectPatch[0] ||
		len(updated.Scopes) != 2 || !updated.UpdatedAt.Equal(*current) ||
		!updated.CreatedAt.Equal(start) || !updated.HasSecret {
		t.Fatalf("updated web = %+v", updated)
	}
	if rec, err := other.Update(ctx, web.ID, store.OIDCClientUpdateParams{Name: &newName}); err != nil || rec != nil {
		t.Fatalf("cross-user Update = %+v, %v", rec, err)
	}
	if _, err := clients.Update(ctx, web.ID, store.OIDCClientUpdateParams{}); !errors.Is(err, store.ErrDataEmptyUpdate) {
		t.Fatalf("empty update err = %v", err)
	}
	if rec, err := clients.Update(ctx, "missing", store.OIDCClientUpdateParams{Name: &newName}); err != nil || rec != nil {
		t.Fatalf("missing Update = %+v, %v", rec, err)
	}
	deviceRedirectPatch := []string{"https://ignored.example.com/callback"}
	deviceUpdated, err := clients.Update(ctx, device.Client.ID, store.OIDCClientUpdateParams{
		RedirectURIs: &deviceRedirectPatch,
	})
	if err != nil || deviceUpdated == nil || len(deviceUpdated.RedirectURIs) != 0 {
		t.Fatalf("device redirect patch = %+v, %v", deviceUpdated, err)
	}

	// Enable/disable is stateful and scoped.
	*current = current.Add(time.Minute)
	disabled, err := clients.SetEnabled(ctx, web.ID, false)
	if err != nil || disabled == nil || disabled.Enabled == nil || *disabled.Enabled ||
		!disabled.UpdatedAt.Equal(*current) {
		t.Fatalf("SetEnabled(false) = %+v, %v", disabled, err)
	}
	if rec, err := clients.SetEnabled(ctx, web.ID, true); err != nil || rec == nil ||
		rec.Enabled == nil || !*rec.Enabled {
		t.Fatalf("SetEnabled(true) = %+v, %v", rec, err)
	}
	if rec, err := other.SetEnabled(ctx, web.ID, false); err != nil || rec != nil {
		t.Fatalf("cross-user SetEnabled = %+v, %v", rec, err)
	}
	if rec, err := clients.SetEnabled(ctx, "missing", true); err != nil || rec != nil {
		t.Fatalf("missing SetEnabled = %+v, %v", rec, err)
	}

	// Rotate secret issues a new encrypted secret and never flips public clients.
	var beforeSecret string
	if err := testDB.QueryRowContext(ctx,
		`SELECT client_secret FROM oidc_clients WHERE id = $1`, web.ID).Scan(&beforeSecret); err != nil {
		t.Fatalf("query secret before rotate: %v", err)
	}
	rotated1, found, err := clients.RotateSecret(ctx, web.ID)
	if err != nil || !found || !strings.HasPrefix(rotated1, store.OIDCClientSecretPrefix) || rotated1 == plaintext {
		t.Fatalf("RotateSecret web = %q, %v, %v", rotated1, found, err)
	}
	var afterSecret string
	if err := testDB.QueryRowContext(ctx,
		`SELECT client_secret FROM oidc_clients WHERE id = $1`, web.ID).Scan(&afterSecret); err != nil {
		t.Fatalf("query secret after rotate: %v", err)
	}
	if afterSecret == rotated1 || afterSecret == beforeSecret || !strings.Contains(afterSecret, ":") {
		t.Fatal("rotated secret was not freshly encrypted")
	}
	rotated2, found, err := clients.RotateSecret(ctx, noSecret.Client.ID)
	if err != nil || !found || rotated2 == "" {
		t.Fatalf("RotateSecret deferred web = %q, %v, %v", rotated2, found, err)
	}
	if secret, found, err := clients.RotateSecret(ctx, device.Client.ID); err != nil || found || secret != "" {
		t.Fatalf("RotateSecret device = %q, %v, %v", secret, found, err)
	}
	if secret, found, err := other.RotateSecret(ctx, web.ID); err != nil || found || secret != "" {
		t.Fatalf("cross-user RotateSecret = %q, %v, %v", secret, found, err)
	}

	// Delete cascades the baseline OIDC child tables and stays scoped.
	for _, query := range []string{
		`INSERT INTO oidc_grants (id, data, expires_at, user_id, client_id)
		 VALUES ('g1', '{}'::jsonb, now(), 'user_1', $1)`,
		`INSERT INTO oidc_refresh_tokens (id, data, expires_at, user_id, client_id)
		 VALUES ('rt1', '{}'::jsonb, now(), 'user_1', $1)`,
		`INSERT INTO oidc_access_tokens (id, data, expires_at, user_id, client_id)
		 VALUES ('at1', '{}'::jsonb, now(), 'user_1', $1)`,
		`INSERT INTO oidc_device_codes (id, data, expires_at, client_id)
		 VALUES ('dc1', '{}'::jsonb, now(), $1)`,
		`INSERT INTO oidc_consents (user_id, client_id, scopes)
		 VALUES ('user_1', $1, ARRAY['openid'])`,
	} {
		if _, err := testDB.ExecContext(ctx, query, web.ID); err != nil {
			t.Fatalf("insert OIDC child: %v", err)
		}
	}
	if deleted, err := other.Delete(ctx, web.ID); err != nil || deleted {
		t.Fatalf("cross-user Delete = %v, %v", deleted, err)
	}
	if deleted, err := clients.Delete(ctx, web.ID); err != nil || !deleted {
		t.Fatalf("Delete web = %v, %v", deleted, err)
	}
	if deleted, err := clients.Delete(ctx, web.ID); err != nil || deleted {
		t.Fatalf("second Delete = %v, %v", deleted, err)
	}
	for _, table := range []string{
		"oidc_clients", "oidc_grants", "oidc_refresh_tokens", "oidc_access_tokens",
		"oidc_device_codes", "oidc_consents",
	} {
		var count int
		query := fmt.Sprintf("SELECT count(*) FROM %s", table)
		if table != "oidc_clients" {
			query += " WHERE client_id = $1"
		} else {
			query += " WHERE id = $1"
		}
		if err := testDB.QueryRowContext(ctx, query, web.ID).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s still has %d rows after delete", table, count)
		}
	}
}

func TestOIDCClientStoreWorkspaceScopeAndRoles(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "owner_1")
	insertUser(t, "admin_1")
	insertUser(t, "member_1")
	insertUser(t, "removed_1")
	insertUser(t, "outsider")
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspace(t, "ws_2", "outsider")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "admin_1", "admin", false)
	insertWorkspaceMember(t, "ws_1", "member_1", "member", false)
	insertWorkspaceMember(t, "ws_1", "removed_1", "admin", true)

	wsID := "ws_1"
	none := "none"
	native := "native"
	ownerWS := store.NewOIDCClientStore(testDB, store.OIDCClientStoreOptions{
		UserID: "owner_1", WorkspaceID: &wsID,
	})
	memberWS := store.NewOIDCClientStore(testDB, store.OIDCClientStoreOptions{
		UserID: "member_1", WorkspaceID: &wsID,
	})
	otherWSID := "ws_2"
	otherWS := store.NewOIDCClientStore(testDB, store.OIDCClientStoreOptions{
		UserID: "outsider", WorkspaceID: &otherWSID,
	})
	personal := store.NewOIDCClientStore(testDB, store.OIDCClientStoreOptions{UserID: "owner_1"})

	create := func(s *store.OIDCClientStore, name string) *store.OIDCClientRecord {
		t.Helper()
		result, err := s.Create(ctx, store.OIDCClientCreateParams{
			Name:                    name,
			RedirectURIs:            []string{},
			Grants:                  []string{"urn:ietf:params:oauth:grant-type:device_code"},
			ResponseTypes:           []string{},
			Scopes:                  []string{"openid"},
			TokenEndpointAuthMethod: &none,
			ApplicationType:         &native,
		})
		if err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		return result.Client
	}
	wsOwnerClient := create(ownerWS, "Owner client")
	wsMemberClient := create(memberWS, "Member client")
	wsOtherClient := create(otherWS, "Other workspace client")
	personalClient := create(personal, "Personal client")

	for name, s := range map[string]*store.OIDCClientStore{
		"owner": ownerWS, "member": memberWS,
	} {
		items, err := s.List(ctx)
		if err != nil || len(items) != 2 {
			t.Fatalf("%s workspace List = %+v, %v", name, items, err)
		}
		for _, item := range items {
			if item.WorkspaceID == nil || *item.WorkspaceID != wsID || item.UserID == nil {
				t.Fatalf("%s workspace visible row = %+v", name, item)
			}
		}
	}
	if items, err := otherWS.List(ctx); err != nil || len(items) != 1 ||
		items[0].ID != wsOtherClient.ID {
		t.Fatalf("other workspace List = %+v, %v", items, err)
	}
	if items, err := personal.List(ctx); err != nil || len(items) != 1 ||
		items[0].ID != personalClient.ID {
		t.Fatalf("personal List = %+v, %v", items, err)
	}
	if rec, err := otherWS.FindByID(ctx, wsOwnerClient.ID); err != nil || rec != nil {
		t.Fatalf("cross-workspace FindByID = %+v, %v", rec, err)
	}
	if rec, err := memberWS.FindByID(ctx, wsOwnerClient.ID); err != nil || rec == nil {
		t.Fatalf("member FindByID = %+v, %v", rec, err)
	}
	if rec, err := ownerWS.FindByID(ctx, personalClient.ID); err != nil || rec != nil {
		t.Fatalf("workspace to personal FindByID = %+v, %v", rec, err)
	}
	if rec, err := personal.FindByID(ctx, wsOwnerClient.ID); err != nil || rec != nil {
		t.Fatalf("personal to workspace FindByID = %+v, %v", rec, err)
	}
	if rec, err := personal.FindByID(ctx, wsMemberClient.ID); err != nil || rec != nil {
		t.Fatalf("personal to member client FindByID = %+v, %v", rec, err)
	}

	for _, tc := range []struct {
		name   string
		userID string
		want   string
		found  bool
	}{
		{"owner", "owner_1", "owner", true},
		{"admin", "admin_1", "admin", true},
		{"member", "member_1", "member", true},
		{"removed", "removed_1", "", false},
		{"outsider", "outsider", "", false},
		{"missing user", "ghost", "", false},
	} {
		role, found, err := store.ActiveWorkspaceRole(ctx, testDB, tc.userID, wsID)
		if err != nil || role != tc.want || found != tc.found {
			t.Fatalf("ActiveWorkspaceRole(%s) = %q, %v, %v; want %q, %v",
				tc.name, role, found, err, tc.want, tc.found)
		}
	}
	if role, found, err := store.ActiveWorkspaceRole(ctx, nil, "owner_1", wsID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("ActiveWorkspaceRole nil db = %q, %v, %v", role, found, err)
	}

	var nullable sql.NullString
	if err := testDB.QueryRowContext(ctx,
		`SELECT workspace_id FROM oidc_clients WHERE id = $1`, wsOwnerClient.ID).Scan(&nullable); err != nil ||
		!nullable.Valid || nullable.String != wsID {
		t.Fatalf("stored workspace_id = %v, %v", nullable, err)
	}
}
