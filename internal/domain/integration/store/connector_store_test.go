package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestConnectorStorePersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	clock := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	connectors := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return clock },
	})
	ctx := context.Background()
	created, err := connectors.Create(ctx, store.CreateConnectorInput{
		Identifier:            "linear",
		Name:                  "Linear",
		SourceType:            "custom",
		MCPServerURL:          strPtr("https://mcp.linear.app/sse"),
		MCPConnectionType:     strPtr("http"),
		MCPStdioConfig:        map[string]any{"command": "npx", "args": []any{"linear"}},
		Status:                "disconnected",
		IsEnabled:             true,
		OIDCConfig:            map[string]any{"clientId": "cid", "clientSecret": "top-secret"},
		CredentialsCiphertext: strPtr("cipher-1"),
		Metadata:              map[string]any{"avatar": "https://cdn/linear.svg"},
		Visibility:            "public",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.UserID != "alice" || created.WorkspaceID != nil || created.AgentID != nil ||
		!created.HasCredentials || !created.IsEnabled || created.Status != "disconnected" ||
		created.Visibility != "public" {
		t.Fatalf("created connector = %#v", created)
	}
	if created.MCPStdioConfig["command"] != "npx" || created.Metadata["avatar"] == nil ||
		created.OIDCConfig["clientSecret"] != "top-secret" {
		t.Fatalf("json columns = stdio=%v metadata=%v oidc=%v",
			created.MCPStdioConfig, created.Metadata, created.OIDCConfig)
	}
	ciphertext, ok, err := connectors.GetCredentialsCiphertext(ctx, created.ID)
	if err != nil || !ok || ciphertext != "cipher-1" {
		t.Fatalf("GetCredentialsCiphertext = %q/%v, %v", ciphertext, ok, err)
	}

	found, err := connectors.FindBaseByIdentifier(ctx, "linear", nil, "")
	if err != nil || found.ID != created.ID {
		t.Fatalf("FindBaseByIdentifier = %#v, %v", found, err)
	}
	if _, err := connectors.FindBaseByIdentifier(ctx, "linear", nil, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("FindBaseByIdentifier exclude err = %v", err)
	}
	items, err := connectors.List(ctx)
	if err != nil || len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("List = %v, %v", items, err)
	}
	fetched, err := connectors.GetByID(ctx, created.ID)
	if err != nil || fetched.ID != created.ID || fetched.HasCredentials != true {
		t.Fatalf("GetByID = %#v, %v", fetched, err)
	}

	clock = clock.Add(time.Hour)
	tokenExpires := clock.Add(24 * time.Hour)
	updated, err := connectors.Update(ctx, created.ID, store.ConnectorUpdate{
		Name:                  store.SetOptional("Linear Team"),
		MCPServerURL:          store.SetOptional(strPtr("https://mcp.linear.app/v2")),
		MCPConnectionType:     store.SetOptional(strPtr("cloud")),
		MCPStdioConfig:        store.ClearOptional[map[string]any](),
		OIDCConfig:            store.SetOptional(map[string]any{"clientId": "cid-2"}),
		CredentialsCiphertext: store.SetOptional(strPtr("cipher-2")),
		TokenExpiresAt:        store.SetOptional(&tokenExpires),
		Metadata:              store.SetOptional(map[string]any{"description": "issue tracker"}),
		IsEnabled:             store.SetOptional(false),
		Status:                store.SetOptional("connected"),
		Visibility:            store.SetOptional("private"),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "Linear Team" || updated.MCPServerURL == nil ||
		*updated.MCPServerURL != "https://mcp.linear.app/v2" ||
		updated.MCPConnectionType == nil || *updated.MCPConnectionType != "cloud" ||
		updated.MCPStdioConfig != nil || updated.OIDCConfig["clientId"] != "cid-2" ||
		updated.IsEnabled || updated.Status != "connected" ||
		updated.Visibility != "private" || updated.TokenExpiresAt == nil ||
		!updated.TokenExpiresAt.Equal(tokenExpires) || !updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated connector = %#v", updated)
	}
	ciphertext, ok, err = connectors.GetCredentialsCiphertext(ctx, created.ID)
	if err != nil || !ok || ciphertext != "cipher-2" {
		t.Fatalf("updated ciphertext = %q/%v, %v", ciphertext, ok, err)
	}

	if _, err := connectors.Update(ctx, created.ID, store.ConnectorUpdate{
		CredentialsCiphertext: store.ClearOptional[*string](),
	}); err != nil {
		t.Fatalf("clear credentials update: %v", err)
	}
	if _, ok, err := connectors.GetCredentialsCiphertext(ctx, created.ID); err != nil || ok {
		t.Fatalf("credentials not cleared: ok=%v err=%v", ok, err)
	}

	statusUpdated, err := connectors.UpdateStatus(ctx, created.ID, "error")
	if err != nil || statusUpdated.Status != "error" {
		t.Fatalf("UpdateStatus = %#v, %v", statusUpdated, err)
	}
	if _, err := connectors.UpdateStatus(ctx, "not-a-uuid", "error"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid uuid err = %v", err)
	}
	if _, err := connectors.GetByID(ctx, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing connector err = %v", err)
	}

	if err := connectors.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := connectors.Delete(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete err = %v", err)
	}
}

func TestConnectorStoreWorkspaceVisibilityAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)

	ctx := context.Background()
	alice := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})
	bob := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne),
	})
	carol := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "carol", WorkspaceID: strPtr(wsOne),
	})
	otherWorkspace := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo),
	})
	alicePersonal := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{UserID: "alice"})

	alicePrivate, err := alice.Create(ctx, store.CreateConnectorInput{
		Identifier: "notion", Name: "Alice Notion", SourceType: "custom",
		Status: "disconnected", IsEnabled: true, Visibility: "private",
		CredentialsCiphertext: strPtr("alice-cipher"),
	})
	if err != nil {
		t.Fatalf("alice Create private: %v", err)
	}
	bobPublic, err := bob.Create(ctx, store.CreateConnectorInput{
		Identifier: "notion", Name: "Shared Notion", SourceType: "custom",
		Status: "disconnected", IsEnabled: true, Visibility: "public",
	})
	if err != nil {
		t.Fatalf("bob Create public: %v", err)
	}
	alicePersonalRow, err := alicePersonal.Create(ctx, store.CreateConnectorInput{
		Identifier: "notion", Name: "Personal Notion", SourceType: "custom",
		Status: "disconnected", IsEnabled: true, Visibility: "public",
	})
	if err != nil {
		t.Fatalf("alice personal Create: %v", err)
	}

	aliceItems, err := alice.List(ctx)
	if err != nil || len(aliceItems) != 2 {
		t.Fatalf("alice workspace list = %d, %v; want 2", len(aliceItems), err)
	}
	carolItems, err := carol.List(ctx)
	if err != nil || len(carolItems) != 1 || carolItems[0].ID != bobPublic.ID {
		t.Fatalf("carol workspace list = %v, %v; want only public", carolItems, err)
	}
	if _, err := carol.GetByID(ctx, alicePrivate.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol GetByID(private) err = %v", err)
	}
	if _, err := bob.GetByID(ctx, alicePrivate.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID(other private) err = %v", err)
	}
	if _, err := alice.GetByID(ctx, bobPublic.ID); err != nil {
		t.Fatalf("alice GetByID(public): %v", err)
	}
	if _, _, err := carol.GetCredentialsCiphertext(ctx, alicePrivate.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol read private ciphertext err = %v", err)
	}

	publicMatches, err := alice.FindBaseByIdentifier(ctx, "notion", strPtr("public"), "")
	if err != nil || publicMatches.ID != bobPublic.ID {
		t.Fatalf("FindBaseByIdentifier public = %#v, %v", publicMatches, err)
	}
	privateMatches, err := alice.FindBaseByIdentifier(ctx, "notion", strPtr("private"), "")
	if err != nil || privateMatches.ID != alicePrivate.ID {
		t.Fatalf("FindBaseByIdentifier private = %#v, %v", privateMatches, err)
	}
	if _, err := otherWorkspace.FindBaseByIdentifier(ctx, "notion", nil, ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace FindBaseByIdentifier err = %v", err)
	}

	// Personal rows never leak into workspace scope and vice versa.
	if items, err := alicePersonal.List(ctx); err != nil || len(items) != 1 ||
		items[0].ID != alicePersonalRow.ID {
		t.Fatalf("personal list = %v, %v", items, err)
	}
	if _, err := alice.GetByID(ctx, alicePersonalRow.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("workspace store read personal row err = %v", err)
	}
	if items, err := otherWorkspace.List(ctx); err != nil || len(items) != 0 {
		t.Fatalf("other workspace list = %v, %v", items, err)
	}

	// FK/reference and nil-db errors.
	if _, err := alice.Create(ctx, store.CreateConnectorInput{
		Identifier: "x", Name: "X", SourceType: "custom", Status: "disconnected",
		IsEnabled: true, Visibility: "public",
	}); err != nil {
		t.Fatalf("valid insert check: %v", err)
	}
	if _, err := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "ghost",
	}).Create(ctx, store.CreateConnectorInput{
		Identifier: "ghost", Name: "Ghost", SourceType: "custom",
		Status: "disconnected", IsEnabled: true, Visibility: "public",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing user err = %v, want ErrReferenceViolation", err)
	}
	if _, err := store.NewConnectorStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID: "alice", WorkspaceID: strPtr("missing-workspace"),
	}).Create(ctx, store.CreateConnectorInput{
		Identifier: "orphan", Name: "Orphan", SourceType: "custom",
		Status: "disconnected", IsEnabled: true, Visibility: "public",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing workspace err = %v, want ErrReferenceViolation", err)
	}
	if _, err := store.NewConnectorStore(nil, store.ConnectorStoreOptions{UserID: "alice"}).List(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v, want ErrNilDB", err)
	}
}
