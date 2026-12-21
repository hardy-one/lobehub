package store_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

type testSecretCodec struct{}

func (testSecretCodec) Encrypt(plaintext string) (string, error) {
	return "enc:" + base64.RawStdEncoding.EncodeToString([]byte(plaintext)), nil
}

func (testSecretCodec) Decrypt(ciphertext string) (string, error) {
	if !strings.HasPrefix(ciphertext, "enc:") {
		return "", errors.New("invalid ciphertext")
	}
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(ciphertext, "enc:"))
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}

func linkCipher() store.SecretCodec { return testSecretCodec{} }

func linkStoreFor(userID string, workspaceID *string, clock *time.Time) *store.ConnectorLinkStore {
	var now func() time.Time
	if clock != nil {
		now = func() time.Time { return *clock }
	}
	return store.NewConnectorLinkStore(pgtest.DB, store.ConnectorLinkStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Cipher:      linkCipher(),
		Clock:       now,
	})
}

func createOAuthConnector(
	t *testing.T,
	userID string,
	workspaceID *string,
	identifier string,
	visibility string,
) *store.ConnectorRecord {
	t.Helper()
	connectors := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: userID, WorkspaceID: workspaceID,
	})
	ctx := context.Background()
	rec, err := connectors.Create(ctx, store.CreateConnectorInput{
		Identifier: identifier,
		Name:       "Connector " + identifier,
		SourceType: core.ConnectorSourceTypeCustom,
		Status:     core.ConnectorStatusConnected,
		IsEnabled:  true,
		OIDCConfig: map[string]any{"scheme": "dcr", "clientId": "client"},
		Visibility: visibility,
	})
	if err != nil {
		t.Fatalf("create connector: %v", err)
	}
	return rec
}

func rawConnectorCredentials(t *testing.T, id string) (credentials *string, expiresAt *time.Time, status string) {
	t.Helper()
	var (
		raw   *string
		rawTS *time.Time
	)
	if err := pgtest.DB.QueryRow(`
		SELECT credentials, token_expires_at, status FROM user_connectors WHERE id = $1::uuid`,
		id,
	).Scan(&raw, &rawTS, &status); err != nil {
		t.Fatalf("query raw connector credentials: %v", err)
	}
	return raw, rawTS, status
}

func oauthCredentials(accessToken string, expiresAt *int64, refreshToken string) map[string]any {
	credentials := map[string]any{
		"type":        "oauth2",
		"accessToken": accessToken,
	}
	if refreshToken != "" {
		credentials["refreshToken"] = refreshToken
	}
	if expiresAt != nil {
		credentials["expiresAt"] = float64(*expiresAt)
	}
	return credentials
}

func TestConnectorLinkStoreEncryptedAccountsAndAuthorizers(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	ctx := context.Background()
	connector := createOAuthConnector(t, "alice", nil, "gmail", "public")
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	links := linkStoreFor("alice", nil, &clock)
	expiresAt := clock.Add(2 * time.Hour).UnixMilli()

	created, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Target:       store.ConnectorLinkTargetNew,
		Credentials: map[string]any{
			"type":         "oauth2",
			"accessToken":  "alice-token",
			"refreshToken": "alice-refresh",
			"idToken":      "transient-id-token",
			"expiresAt":    float64(expiresAt),
		},
		ExternalAccountID: strPtr("issuer/alice"),
		Profile:           map[string]any{"email": "alice@example.com", "name": "Alice"},
	})
	if err != nil {
		t.Fatalf("ApplyAuthorization: %v", err)
	}
	if created.Outcome != "created" || !strings.HasPrefix(created.LinkID, "lnk_") ||
		created.Link == nil || created.Link.Name != "alice@example.com" ||
		created.Link.Status != core.ConnectorLinkStatusConnected ||
		created.Link.TokenExpiresAt == nil ||
		!created.Link.TokenExpiresAt.Equal(time.UnixMilli(expiresAt).UTC()) {
		t.Fatalf("created link = %#v", created)
	}

	raw, rawExpiry, status := rawConnectorCredentials(t, connector.ID)
	if raw == nil || !strings.HasPrefix(*raw, "enc:") {
		t.Fatalf("raw credentials not encrypted: %v", raw)
	}
	for _, secret := range []string{"alice-token", "alice-refresh", "transient-id-token"} {
		if strings.Contains(*raw, secret) {
			t.Fatalf("raw ciphertext leaked %q", secret)
		}
	}
	if rawExpiry == nil || !rawExpiry.Equal(time.UnixMilli(expiresAt).UTC()) {
		t.Fatalf("token_expires_at = %v, want %v", rawExpiry, time.UnixMilli(expiresAt).UTC())
	}
	if status != core.ConnectorStatusConnected {
		t.Fatalf("status = %q", status)
	}
	plaintext, err := linkCipher().Decrypt(*raw)
	if err != nil {
		t.Fatalf("decrypt raw credentials: %v", err)
	}
	if strings.Contains(plaintext, "transient-id-token") || strings.Contains(plaintext, "idToken") {
		t.Fatalf("stored plaintext retained idToken: %s", plaintext)
	}
	var stored struct {
		Type     string `json:"type"`
		Accounts []struct {
			ID          string         `json:"id"`
			Credentials map[string]any `json:"credentials"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(plaintext), &stored); err != nil {
		t.Fatalf("decode stored payload: %v", err)
	}
	if stored.Type != "oauth2" || len(stored.Accounts) != 1 ||
		stored.Accounts[0].Credentials["accessToken"] != "alice-token" {
		t.Fatalf("stored payload = %#v", stored)
	}

	clock = clock.Add(time.Minute)
	second, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      "bob",
		Target:            store.ConnectorLinkTargetNew,
		Credentials:       oauthCredentials("bob-token", nil, ""),
		ExternalAccountID: strPtr("issuer/bob"),
		Profile:           map[string]any{"email": "bob@example.com"},
	})
	if err != nil {
		t.Fatalf("second ApplyAuthorization: %v", err)
	}
	if second.Outcome != "created" || second.Link.Name != "bob@example.com" ||
		second.Link.UserID != "bob" || second.Link.TokenExpiresAt != nil {
		t.Fatalf("second link = %#v", second)
	}

	items, err := links.ListByConnectorIDs(ctx, []string{connector.ID})
	if err != nil || len(items) != 2 {
		t.Fatalf("ListByConnectorIDs = %d, %v", len(items), err)
	}
	if items[0].ID != created.LinkID || items[0].AuthorizedByName == nil ||
		*items[0].AuthorizedByName != "Full alice" ||
		items[0].AuthorizedByAvatar == nil || *items[0].AuthorizedByAvatar != "https://avatar/alice" {
		t.Fatalf("first link authorizer = %#v", items[0])
	}
	if items[1].ID != second.LinkID || items[1].AuthorizedByName == nil ||
		*items[1].AuthorizedByName != "Full bob" {
		t.Fatalf("second link authorizer = %#v", items[1])
	}
	if items[0].TokenExpiresAt == nil || items[1].TokenExpiresAt != nil {
		t.Fatalf("link expiries = %v / %v", items[0].TokenExpiresAt, items[1].TokenExpiresAt)
	}

	// A different user's scope never sees the personal connector's accounts.
	otherLinks := linkStoreFor("bob", nil, &clock)
	if items, err := otherLinks.ListByConnectorIDs(ctx, []string{connector.ID}); err != nil || len(items) != 0 {
		t.Fatalf("other user links = %v, %v", items, err)
	}
	if _, err := otherLinks.FindByID(ctx, connector.ID, created.LinkID); !errors.Is(err, store.ErrConnectorLinkNotFound) {
		t.Fatalf("other user FindByID err = %v", err)
	}
	if _, err := otherLinks.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "bob",
		Credentials:  oauthCredentials("stolen", nil, ""),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other user ApplyAuthorization err = %v", err)
	}
}

func TestConnectorLinkStoreLegacyStaticAndLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	connector := createOAuthConnector(t, "alice", nil, "legacy", "public")
	expiresAt := int64(4102444800000) // 2100-01-01T00:00:00Z
	legacyJSON := `{"type":"oauth2","accessToken":"legacy-token","idToken":"legacy-id","expiresAt":4102444800000}`
	ciphertext, err := linkCipher().Encrypt(legacyJSON)
	if err != nil {
		t.Fatalf("encrypt legacy: %v", err)
	}
	if _, err := pgtest.DB.Exec(`
		UPDATE user_connectors SET credentials = $1, status = 'error' WHERE id = $2::uuid`,
		ciphertext, connector.ID); err != nil {
		t.Fatalf("seed legacy connector: %v", err)
	}

	links := linkStoreFor("alice", nil, &clock)
	items, err := links.ListByConnectorIDs(ctx, []string{connector.ID})
	if err != nil || len(items) != 1 {
		t.Fatalf("legacy list = %d, %v", len(items), err)
	}
	legacy := items[0]
	if legacy.ID != core.LegacyConnectorLinkID || legacy.Name != "Default" ||
		legacy.Status != core.ConnectorLinkStatusError || legacy.TokenExpiresAt == nil ||
		legacy.TokenExpiresAt.UnixMilli() != expiresAt {
		t.Fatalf("legacy link = %#v", legacy)
	}
	if raw, _, _ := rawConnectorCredentials(t, connector.ID); raw == nil || *raw != ciphertext {
		t.Fatalf("reading legacy link rewrote credentials: %v", raw)
	}

	clock = clock.Add(time.Minute)
	refreshed, found, err := links.UpdateCredentials(
		ctx, connector.ID, core.LegacyConnectorLinkID,
		oauthCredentials("refreshed-token", nil, ""),
		strPtr(core.ConnectorLinkStatusConnected),
	)
	if err != nil || !found || refreshed == nil || refreshed.ID != core.LegacyConnectorLinkID ||
		refreshed.Status != core.ConnectorLinkStatusConnected || refreshed.TokenExpiresAt != nil {
		t.Fatalf("update legacy credentials = %#v/%v/%v", refreshed, found, err)
	}
	raw, _, _ := rawConnectorCredentials(t, connector.ID)
	plaintext, err := linkCipher().Decrypt(*raw)
	if err != nil || !strings.Contains(plaintext, "refreshed-token") {
		t.Fatalf("refreshed stored payload = %q, %v", plaintext, err)
	}

	// Static credentials read as no accounts and stay untouched by link writes.
	static := createOAuthConnector(t, "alice", nil, "static", "public")
	staticJSON := `{"type":"bearer","token":"static-token"}`
	staticCipher, _ := linkCipher().Encrypt(staticJSON)
	if _, err := pgtest.DB.Exec(`
		UPDATE user_connectors SET credentials = $1, status = 'connected' WHERE id = $2::uuid`,
		staticCipher, static.ID); err != nil {
		t.Fatalf("seed static connector: %v", err)
	}
	if items, err := links.ListByConnectorIDs(ctx, []string{static.ID}); err != nil || len(items) != 0 {
		t.Fatalf("static list = %v, %v", items, err)
	}
	if _, found, err := links.UpdateStatus(ctx, static.ID, core.LegacyConnectorLinkID, core.ConnectorLinkStatusError); err != nil || found {
		t.Fatalf("static updateStatus = found %v, err %v", found, err)
	}
	if _, err := links.Rename(ctx, static.ID, core.LegacyConnectorLinkID, "Name"); !errors.Is(err, store.ErrConnectorLinkNotFound) {
		t.Fatalf("static rename err = %v", err)
	}
	if _, removed, err := links.Remove(ctx, static.ID, core.LegacyConnectorLinkID); err != nil || removed {
		t.Fatalf("static remove = %v, %v", removed, err)
	}
	if raw, _, _ := rawConnectorCredentials(t, static.ID); raw == nil || *raw != staticCipher {
		t.Fatalf("static credentials changed: %v", raw)
	}

	// The first OAuth authorization replaces static credentials.
	replaced, err := links.ApplyAuthorization(ctx, static.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Credentials:  oauthCredentials("oauth-after-static", nil, ""),
	})
	if err != nil || replaced.Outcome != "created" {
		t.Fatalf("apply over static = %#v, %v", replaced, err)
	}
	if items, err := links.ListByConnectorIDs(ctx, []string{static.ID}); err != nil || len(items) != 1 {
		t.Fatalf("after static replacement = %v, %v", items, err)
	}
}

func TestConnectorLinkStoreReauthorizeRenameRemoveAndRevoke(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	connector := createOAuthConnector(t, "alice", nil, "linear", "public")
	links := linkStoreFor("alice", nil, &clock)

	first, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      "alice",
		Target:            store.ConnectorLinkTargetNew,
		Credentials:       oauthCredentials("token-a", nil, ""),
		ExternalAccountID: strPtr("issuer/a"),
		Profile:           map[string]any{"name": "Alice"},
	})
	if err != nil {
		t.Fatalf("apply first: %v", err)
	}
	if first.Link.Name != "Alice" {
		t.Fatalf("first name = %q", first.Link.Name)
	}
	clock = clock.Add(time.Second)
	matched, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      "bob",
		Target:            store.ConnectorLinkTargetNew,
		Credentials:       oauthCredentials("token-a2", nil, ""),
		ExternalAccountID: strPtr("issuer/a"),
	})
	if err != nil || matched.Outcome != "matchedExisting" || matched.LinkID != first.LinkID {
		t.Fatalf("matched reapply = %#v, %v", matched, err)
	}
	// Reauthorizing without identity clears the old identity and profile.
	cleared, found, err := links.UpdateCredentials(
		ctx, connector.ID, first.LinkID, oauthCredentials("token-a3", nil, ""), nil,
	)
	if err != nil || !found || cleared.Status != core.ConnectorLinkStatusConnected {
		t.Fatalf("update credentials = %#v/%v/%v", cleared, found, err)
	}
	clock = clock.Add(time.Second)
	second, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      "bob",
		Target:            store.ConnectorLinkTargetNew,
		Credentials:       oauthCredentials("token-b", nil, ""),
		ExternalAccountID: strPtr("issuer/b"),
		Profile:           map[string]any{"username": "bob"},
	})
	if err != nil || second.Link.Name != "bob" {
		t.Fatalf("second = %#v, %v", second, err)
	}

	// Existing account targeted with a different identity is reauthorized in place.
	reauthorized, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      "alice",
		Target:            store.ConnectorLinkTargetExisting,
		TargetLinkID:      second.LinkID,
		Credentials:       oauthCredentials("token-b2", nil, ""),
		ExternalAccountID: strPtr("issuer/alice"),
		Profile:           map[string]any{"name": "Alice"},
	})
	if err != nil || reauthorized.Outcome != "reauthorized" || reauthorized.LinkID != second.LinkID {
		t.Fatalf("reauthorized = %#v, %v", reauthorized, err)
	}
	if reauthorized.Link.Name != "Alice (2)" {
		t.Fatalf("colliding reauthorization name = %q, want Alice (2)", reauthorized.Link.Name)
	}
	if _, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Target:       store.ConnectorLinkTargetExisting,
		TargetLinkID: "lnk_gone",
		Credentials:  oauthCredentials("x", nil, ""),
	}); !errors.Is(err, store.ErrConnectorLinkNotFound) {
		t.Fatalf("missing target err = %v", err)
	}

	// Rename enforces trimmed 1-64 characters and uniqueness.
	if _, err := links.Rename(ctx, connector.ID, first.LinkID, "  "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank rename err = %v", err)
	}
	if _, err := links.Rename(ctx, connector.ID, first.LinkID, strings.Repeat("x", 65)); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long rename err = %v", err)
	}
	if _, err := links.Rename(ctx, connector.ID, first.LinkID, "Alice Work"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := links.Rename(ctx, connector.ID, second.LinkID, "Alice"); err != nil {
		t.Fatalf("rename second to free name: %v", err)
	}
	if _, err := links.Rename(ctx, connector.ID, second.LinkID, "Alice Work"); !errors.Is(err, store.ErrConnectorLinkNameTaken) {
		t.Fatalf("conflicting rename err = %v", err)
	}
	// A matching profile display name follows a reauthorization.
	followed, err := links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      "alice",
		Target:            store.ConnectorLinkTargetExisting,
		TargetLinkID:      second.LinkID,
		Credentials:       oauthCredentials("token-b3", nil, ""),
		ExternalAccountID: strPtr("issuer/alice"),
		Profile:           map[string]any{"email": "new@example.com"},
	})
	if err != nil || followed.Link.Name != "new@example.com" {
		t.Fatalf("name follow = %#v, %v", followed, err)
	}

	// Removing accounts; the last one clears credentials and disconnects.
	remaining, removed, err := links.Remove(ctx, connector.ID, first.LinkID)
	if err != nil || !removed || remaining != 1 {
		t.Fatalf("remove first = %d/%v/%v", remaining, removed, err)
	}
	if _, removed, err := links.Remove(ctx, connector.ID, first.LinkID); err != nil || removed {
		t.Fatalf("remove missing = %v, %v", removed, err)
	}
	remaining, removed, err = links.Remove(ctx, connector.ID, second.LinkID)
	if err != nil || !removed || remaining != 0 {
		t.Fatalf("remove last = %d/%v/%v", remaining, removed, err)
	}
	raw, rawExpiry, status := rawConnectorCredentials(t, connector.ID)
	if raw != nil || rawExpiry != nil || status != core.ConnectorStatusDisconnected {
		t.Fatalf("connector after removing last account = raw %v expiry %v status %q", raw, rawExpiry, status)
	}

	// Revoke clears every OAuth account at once; static creds are untouched.
	clock = clock.Add(time.Minute)
	_, _ = links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Credentials:  oauthCredentials("revoke-a", nil, ""),
	})
	_, _ = links.ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "bob",
		Credentials:  oauthCredentials("revoke-b", nil, ""),
	})
	if removedCount, err := links.RemoveAll(ctx, connector.ID); err != nil || removedCount != 2 {
		t.Fatalf("RemoveAll = %d, %v", removedCount, err)
	}
	if removedCount, err := links.RemoveAll(ctx, connector.ID); err != nil || removedCount != 0 {
		t.Fatalf("second RemoveAll = %d, %v", removedCount, err)
	}
	if raw, rawExpiry, status := rawConnectorCredentials(t, connector.ID); raw != nil ||
		rawExpiry != nil || status != core.ConnectorStatusDisconnected {
		t.Fatalf("connector after revoke = raw %v expiry %v status %q", raw, rawExpiry, status)
	}
}

func TestConnectorLinkStoreScopeCipherAndExpiry(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	alicePrivate := createOAuthConnector(t, "alice", strPtr(wsOne), "notion", "private")
	bobPublic := createOAuthConnector(t, "bob", strPtr(wsOne), "linear", "public")
	aliceLinks := linkStoreFor("alice", strPtr(wsOne), &clock)
	bobLinks := linkStoreFor("bob", strPtr(wsOne), &clock)
	otherWorkspaceLinks := linkStoreFor("alice", strPtr(wsTwo), &clock)

	privateLink, err := aliceLinks.ApplyAuthorization(ctx, alicePrivate.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Credentials:  oauthCredentials("private-token", nil, ""),
	})
	if err != nil {
		t.Fatalf("apply private: %v", err)
	}
	publicLink, err := bobLinks.ApplyAuthorization(ctx, bobPublic.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "bob",
		Credentials:  oauthCredentials("public-token", nil, ""),
	})
	if err != nil {
		t.Fatalf("apply public: %v", err)
	}
	if items, err := bobLinks.ListByConnectorIDs(ctx, []string{alicePrivate.ID}); err != nil || len(items) != 0 {
		t.Fatalf("bob private list = %v, %v", items, err)
	}
	if _, err := bobLinks.FindByID(ctx, alicePrivate.ID, privateLink.LinkID); !errors.Is(err, store.ErrConnectorLinkNotFound) {
		t.Fatalf("bob private find err = %v", err)
	}
	if _, _, err := bobLinks.Remove(ctx, alicePrivate.ID, privateLink.LinkID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob private remove err = %v", err)
	}
	if items, err := aliceLinks.ListByConnectorIDs(ctx, []string{bobPublic.ID}); err != nil || len(items) != 1 ||
		items[0].ID != publicLink.LinkID {
		t.Fatalf("alice public list = %v, %v", items, err)
	}
	if items, err := otherWorkspaceLinks.ListByConnectorIDs(ctx, []string{bobPublic.ID}); err != nil || len(items) != 0 {
		t.Fatalf("other workspace list = %v, %v", items, err)
	}

	// Missing link mutations report found=false; invalid payloads are rejected.
	if _, found, err := aliceLinks.UpdateCredentials(
		ctx, alicePrivate.ID, "lnk_missing", oauthCredentials("x", nil, ""), nil,
	); err != nil || found {
		t.Fatalf("missing update credentials = %v, %v", found, err)
	}
	if _, found, err := aliceLinks.UpdateStatus(
		ctx, alicePrivate.ID, "lnk_missing", core.ConnectorLinkStatusError,
	); err != nil || found {
		t.Fatalf("missing update status = %v, %v", found, err)
	}
	if _, _, err := aliceLinks.UpdateCredentials(
		ctx, alicePrivate.ID, privateLink.LinkID, map[string]any{"type": "bearer"}, nil,
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid credentials err = %v", err)
	}
	if _, _, err := aliceLinks.UpdateStatus(
		ctx, alicePrivate.ID, privateLink.LinkID, "revoked",
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid status err = %v", err)
	}

	// Earliest expiry among accounts drives token_expires_at; refresh rotates
	// tokens under the row lock without dropping sibling accounts.
	expiryOne := clock.Add(3 * time.Hour).UnixMilli()
	expiryTwo := clock.Add(1 * time.Hour).UnixMilli()
	_, _ = aliceLinks.ApplyAuthorization(ctx, alicePrivate.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Credentials:  oauthCredentials("exp-1", &expiryOne, ""),
	})
	expiring, err := aliceLinks.ApplyAuthorization(ctx, alicePrivate.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID: "alice",
		Credentials:  oauthCredentials("exp-2", &expiryTwo, ""),
	})
	if err != nil {
		t.Fatalf("apply expiring: %v", err)
	}
	_, rawExpiry, _ := rawConnectorCredentials(t, alicePrivate.ID)
	if rawExpiry == nil || !rawExpiry.Equal(time.UnixMilli(expiryTwo).UTC()) {
		t.Fatalf("earliest expiry = %v, want %v", rawExpiry, time.UnixMilli(expiryTwo).UTC())
	}

	if items, err := aliceLinks.ListByConnectorIDs(ctx, []string{alicePrivate.ID}); err != nil || len(items) != 3 {
		t.Fatalf("accounts before concurrent refresh = %v, %v", items, err)
	}
	accounts, err := aliceLinks.ListByConnectorIDs(ctx, []string{alicePrivate.ID})
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	rotatedExpiry := clock.Add(30 * time.Minute).UnixMilli()
	var wg sync.WaitGroup
	errs := make(chan error, len(accounts))
	for index, account := range accounts {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			_, _, err := aliceLinks.UpdateCredentials(
				ctx, alicePrivate.ID, id,
				oauthCredentials("rotated-"+id, &rotatedExpiry, "refresh-"+id),
				nil,
			)
			errs <- err
		}(index, account.ID)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent update credentials: %v", err)
		}
	}
	raw, rawExpiry, _ := rawConnectorCredentials(t, alicePrivate.ID)
	plaintext, err := linkCipher().Decrypt(*raw)
	if err != nil {
		t.Fatalf("decrypt rotated payload: %v", err)
	}
	var stored struct {
		Accounts []struct {
			Credentials map[string]any `json:"credentials"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(plaintext), &stored); err != nil {
		t.Fatalf("decode rotated payload: %v", err)
	}
	if len(stored.Accounts) != len(accounts) {
		t.Fatalf("rotated account count = %d, want %d", len(stored.Accounts), len(accounts))
	}
	for _, account := range stored.Accounts {
		token, _ := account.Credentials["accessToken"].(string)
		if !strings.HasPrefix(token, "rotated-") {
			t.Fatalf("rotated token = %q", token)
		}
	}
	if rawExpiry == nil || !rawExpiry.Equal(time.UnixMilli(rotatedExpiry).UTC()) {
		t.Fatalf("rotated earliest expiry = %v", rawExpiry)
	}
	if expiring.LinkID == "" {
		t.Fatal("expiring link id missing")
	}

	// Nil DB and missing cipher are explicit errors.
	if _, err := store.NewConnectorLinkStore(nil, store.ConnectorLinkStoreOptions{
		UserID: "alice", Cipher: linkCipher(),
	}).ListByConnectorIDs(ctx, nil); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
	if _, err := store.NewConnectorLinkStore(pgtest.DB, store.ConnectorLinkStoreOptions{
		UserID: "alice",
	}).ListByConnectorIDs(ctx, []string{alicePrivate.ID}); !errors.Is(err, store.ErrCipherUnavailable) {
		t.Fatalf("missing cipher err = %v", err)
	}
}
