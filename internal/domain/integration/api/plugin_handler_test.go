package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func pluginRPCCalls(
	t *testing.T,
	ctx context.Context,
	client integrationv1connect.PluginServiceClient,
) map[string]func() error {
	return map[string]func() error{
		"ListInstalledPlugins": func() error {
			_, err := client.ListInstalledPlugins(ctx, connect.NewRequest(
				&integrationv1.ListInstalledPluginsRequest{}))
			return err
		},
		"GetInstalledPlugin": func() error {
			_, err := client.GetInstalledPlugin(ctx, connect.NewRequest(
				&integrationv1.GetInstalledPluginRequest{Identifier: "missing"}))
			return err
		},
		"InstallPlugin": func() error {
			_, err := client.InstallPlugin(ctx, connect.NewRequest(
				&integrationv1.InstallPluginRequest{
					Identifier: "subject",
					Type:       integrationv1.PluginType_PLUGIN_TYPE_PLUGIN,
				}))
			return err
		},
		"UpdateInstalledPlugin": func() error {
			_, err := client.UpdateInstalledPlugin(ctx, connect.NewRequest(
				&integrationv1.UpdateInstalledPluginRequest{
					Identifier: "subject",
					Manifest:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
				}))
			return err
		},
		"SetInstalledPluginEnabled": func() error {
			_, err := client.SetInstalledPluginEnabled(ctx, connect.NewRequest(
				&integrationv1.SetInstalledPluginEnabledRequest{Identifier: "subject", Enabled: true}))
			return err
		},
		"UninstallPlugin": func() error {
			_, err := client.UninstallPlugin(ctx, connect.NewRequest(
				&integrationv1.UninstallPluginRequest{Identifier: "subject"}))
			return err
		},
	}
}

func TestPluginHandlerAuthAndNilDB(t *testing.T) {
	ctx := testContext(t)
	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil)
		for name, call := range pluginRPCCalls(t, ctx, server.plugin) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("anonymous", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t))
		for name, call := range pluginRPCCalls(t, ctx, server.plugin) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", ""))
		for name, call := range pluginRPCCalls(t, ctx, server.plugin) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestPluginHandlerPersonalLifecycleAndRedaction(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clockNow })}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{
			Identifier: "subject",
			Type:       integrationv1.PluginType_PLUGIN_TYPE_PLUGIN,
			Manifest:   mustStruct(t, map[string]any{"meta": map[string]any{"title": "Subject"}}),
			Settings:   mustStruct(t, map[string]any{"enabled": true, "mode": "auto"}),
			CustomParams: mustStruct(t, map[string]any{
				"foo":      "bar",
				"composio": map[string]any{"redirectUrl": "https://client-supplied"},
			}),
			Source: strPtr("market"),
		},
	))
	if err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}
	plugin := created.Msg.GetPlugin()
	if !created.Msg.GetCreated() || plugin.GetUserId() != "alice" ||
		plugin.GetIdentifier() != "subject" ||
		plugin.GetType() != integrationv1.PluginType_PLUGIN_TYPE_PLUGIN ||
		plugin.GetManifest().AsMap()["meta"] == nil ||
		plugin.GetSettings().AsMap()["mode"] != "auto" || !plugin.GetEnabled() ||
		plugin.GetSource() != "market" || plugin.WorkspaceId != nil ||
		plugin.GetAccessedAt() == nil || plugin.GetCreatedAt() == nil ||
		plugin.GetUpdatedAt() == nil {
		t.Fatalf("created plugin = %#v", plugin)
	}
	if _, exists := plugin.GetCustomParams().AsMap()["composio"]; exists {
		t.Fatalf("client composio block accepted: %#v", plugin.GetCustomParams().AsMap())
	}
	if plugin.GetCustomParams().AsMap()["foo"] != "bar" {
		t.Fatalf("customParams = %#v", plugin.GetCustomParams().AsMap())
	}
	if strings.Contains(marshalProtoString(t, created.Msg), "client-supplied") {
		t.Fatal("client redirect leaked into response")
	}

	// A server-stored composio block survives client updates.
	execSQL(t, `UPDATE user_installed_plugins SET custom_params = $1::jsonb
		WHERE user_id = 'alice' AND identifier = 'subject'`,
		`{"foo":"bar","composio":{"redirectUrl":"https://stored","linkedByUserId":"alice"}}`)
	clockNow = clockNow.Add(time.Minute)
	updated, err := alice.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.UpdateInstalledPluginRequest{
			Identifier: "subject",
			Manifest:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"title": "Patched"})},
			CustomParams: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
				"foo":      "v2",
				"composio": map[string]any{"redirectUrl": "https://client-overwrite"},
			})},
		},
	))
	if err != nil {
		t.Fatalf("UpdateInstalledPlugin: %v", err)
	}
	updatedPlugin := updated.Msg.GetPlugin()
	updatedParams := updatedPlugin.GetCustomParams().AsMap()
	composio, _ := updatedParams["composio"].(map[string]any)
	if updatedPlugin.GetManifest().AsMap()["title"] != "Patched" ||
		updatedParams["foo"] != "v2" || composio["redirectUrl"] != "https://stored" ||
		updatedPlugin.GetSettings().AsMap()["mode"] != "auto" {
		t.Fatalf("updated plugin = %#v", updatedPlugin)
	}
	if strings.Contains(marshalProtoString(t, updated.Msg), "client-overwrite") {
		t.Fatal("client composio overwrite leaked")
	}

	// Clearing settings writes NULL and enabled defaults to true.
	clockNow = clockNow.Add(time.Minute)
	cleared, err := alice.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.UpdateInstalledPluginRequest{
			Identifier: "subject",
			Settings:   &integrationv1.NullableStruct{},
		},
	))
	if err != nil || cleared.Msg.GetPlugin().Settings != nil || !cleared.Msg.GetPlugin().GetEnabled() {
		t.Fatalf("clear settings = %#v, %v", cleared, err)
	}
	if _, err := alice.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.UpdateInstalledPluginRequest{Identifier: "subject"},
	)); err == nil {
		t.Fatal("empty patch accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	clockNow = clockNow.Add(time.Minute)
	other, err := alice.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{
			Identifier: "other",
			Type:       integrationv1.PluginType_PLUGIN_TYPE_CUSTOM_PLUGIN,
			Manifest:   mustStruct(t, map[string]any{"title": "Alpha"}),
			Settings:   mustStruct(t, map[string]any{"enabled": false}),
			Source:     strPtr("custom"),
		},
	))
	if err != nil || !other.Msg.GetCreated() || other.Msg.GetPlugin().GetEnabled() {
		t.Fatalf("Install other = %#v, %v", other, err)
	}
	if _, err := alice.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{Identifier: "other"},
	)); err == nil {
		t.Fatal("missing plugin type accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	clockNow = clockNow.Add(time.Minute)
	reinstalled, err := alice.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{
			Identifier: "subject",
			Type:       integrationv1.PluginType_PLUGIN_TYPE_CUSTOM_PLUGIN,
			Settings:   mustStruct(t, map[string]any{"enabled": false}),
		},
	))
	if err != nil || reinstalled.Msg.GetCreated() ||
		reinstalled.Msg.GetPlugin().GetEnabled() ||
		reinstalled.Msg.GetPlugin().GetSettings().AsMap()["mode"] != nil {
		t.Fatalf("reinstall subject = %#v, %v", reinstalled, err)
	}

	enabled, err := alice.plugin.SetInstalledPluginEnabled(ctx, connect.NewRequest(
		&integrationv1.SetInstalledPluginEnabledRequest{Identifier: "subject", Enabled: true},
	))
	if err != nil || !enabled.Msg.GetPlugin().GetEnabled() {
		t.Fatalf("SetInstalledPluginEnabled = %#v, %v", enabled, err)
	}
	if _, err := alice.plugin.SetInstalledPluginEnabled(ctx, connect.NewRequest(
		&integrationv1.SetInstalledPluginEnabledRequest{Identifier: "missing", Enabled: true},
	)); err == nil {
		t.Fatal("enable missing plugin accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	listed, err := alice.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{},
	))
	if err != nil || listed.Msg.GetTotal() != 2 || len(listed.Msg.GetItems()) != 2 ||
		listed.Msg.GetLimit() != 50 || listed.Msg.GetOffset() != 0 {
		t.Fatalf("List all = %#v, %v", listed, err)
	}
	if listed.Msg.GetItems()[0].GetIdentifier() != "other" ||
		listed.Msg.GetItems()[1].GetIdentifier() != "subject" {
		t.Fatalf("List order = %#v", listed.Msg.GetItems())
	}
	filtered, err := alice.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{
			Type:   integrationv1.PluginType_PLUGIN_TYPE_CUSTOM_PLUGIN,
			Source: strPtr("custom"),
		},
	))
	if err != nil || filtered.Msg.GetTotal() != 1 || len(filtered.Msg.GetItems()) != 1 ||
		filtered.Msg.GetItems()[0].GetIdentifier() != "other" {
		t.Fatalf("List filtered = %#v, %v", filtered, err)
	}
	queried, err := alice.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{Query: strPtr("ALPHA")},
	))
	if err != nil || queried.Msg.GetTotal() != 1 ||
		queried.Msg.GetItems()[0].GetIdentifier() != "other" {
		t.Fatalf("List query = %#v, %v", queried, err)
	}
	page, err := alice.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{Limit: 1, Offset: 1},
	))
	if err != nil || page.Msg.GetTotal() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetIdentifier() != "subject" {
		t.Fatalf("List page = %#v, %v", page, err)
	}
	for _, req := range []*integrationv1.ListInstalledPluginsRequest{
		{Limit: 201},
		{Limit: -1},
		{Offset: -1},
		{Type: integrationv1.PluginType(99)},
	} {
		_, err := alice.plugin.ListInstalledPlugins(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	fetched, err := alice.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "subject"},
	))
	if err != nil || !fetched.Msg.GetPlugin().GetEnabled() {
		t.Fatalf("GetInstalledPlugin = %#v, %v", fetched, err)
	}
	if _, err := alice.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "missing"},
	)); err == nil {
		t.Fatal("missing GetInstalledPlugin accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Personal rows stay isolated from another user.
	if _, err := bob.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "subject"},
	)); err == nil {
		t.Fatal("bob read alice's plugin")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if bobList, err := bob.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{},
	)); err != nil || bobList.Msg.GetTotal() != 0 {
		t.Fatalf("bob List = %#v, %v", bobList, err)
	}
	if _, err := bob.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.UpdateInstalledPluginRequest{
			Identifier: "subject",
			Manifest:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
		},
	)); err == nil {
		t.Fatal("bob updated alice's plugin")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if removed, err := bob.plugin.UninstallPlugin(ctx, connect.NewRequest(
		&integrationv1.UninstallPluginRequest{Identifier: "subject"},
	)); err != nil || removed.Msg.GetDeleted() {
		t.Fatalf("bob Uninstall = %#v, %v", removed, err)
	}

	if removed, err := alice.plugin.UninstallPlugin(ctx, connect.NewRequest(
		&integrationv1.UninstallPluginRequest{Identifier: "subject"},
	)); err != nil || !removed.Msg.GetDeleted() {
		t.Fatalf("alice Uninstall = %#v, %v", removed, err)
	}
	if removed, err := alice.plugin.UninstallPlugin(ctx, connect.NewRequest(
		&integrationv1.UninstallPluginRequest{Identifier: "subject"},
	)); err != nil || removed.Msg.GetDeleted() {
		t.Fatalf("second Uninstall = %#v, %v", removed, err)
	}
}

func TestPluginHandlerWorkspacePermissionsAndRedaction(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "member")
	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clockNow })}
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	carolWS := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	aliceWS2 := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	aliceInstall, err := aliceWS.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{
			Identifier: "shared",
			Type:       integrationv1.PluginType_PLUGIN_TYPE_PLUGIN,
			Settings:   mustStruct(t, map[string]any{"mode": "alice"}),
		},
	))
	if err != nil {
		t.Fatalf("aliceWS Install: %v", err)
	}
	execSQL(t, `UPDATE user_installed_plugins SET custom_params = $1::jsonb
		WHERE user_id = 'alice' AND identifier = 'shared'`,
		`{"foo":"ws","composio":{"linkedByUserId":"alice","redirectUrl":"https://alice-link"}}`)

	// The linker sees its own pending redirect; a teammate reading the same
	// workspace row gets the rest without the live redirect URL.
	aliceView, err := aliceWS.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	))
	if err != nil {
		t.Fatalf("aliceWS Get: %v", err)
	}
	if aliceView.Msg.GetPlugin().GetCustomParams().AsMap()["composio"].(map[string]any)["redirectUrl"] != "https://alice-link" {
		t.Fatalf("owner view lost own redirect: %#v", aliceView.Msg.GetPlugin().GetCustomParams().AsMap())
	}
	teammateView, err := bobWS.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	))
	if err != nil {
		t.Fatalf("bob Read Get: %v", err)
	}
	teammateComposio, _ := teammateView.Msg.GetPlugin().GetCustomParams().AsMap()["composio"].(map[string]any)
	if _, exists := teammateComposio["redirectUrl"]; exists {
		t.Fatalf("teammate saw foreign redirect: %#v", teammateComposio)
	}
	if teammateComposio["linkedByUserId"] != "alice" ||
		teammateView.Msg.GetPlugin().GetCustomParams().AsMap()["foo"] != "ws" {
		t.Fatalf("sanitized view = %#v", teammateView.Msg.GetPlugin().GetCustomParams().AsMap())
	}
	listView, err := carolWS.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{},
	))
	if err != nil || listView.Msg.GetTotal() != 1 {
		t.Fatalf("carolWS List = %#v, %v", listView, err)
	}
	if composio, _ := listView.Msg.GetItems()[0].GetCustomParams().AsMap()["composio"].(map[string]any); composio["redirectUrl"] != nil {
		t.Fatalf("list leaked foreign redirect: %#v", composio)
	}

	// Viewers can read but cannot mutate.
	for name, call := range map[string]func() error{
		"Install": func() error {
			_, err := carolWS.plugin.InstallPlugin(ctx, connect.NewRequest(
				&integrationv1.InstallPluginRequest{
					Identifier: "viewer-plugin",
					Type:       integrationv1.PluginType_PLUGIN_TYPE_PLUGIN,
				}))
			return err
		},
		"Update": func() error {
			_, err := carolWS.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
				&integrationv1.UpdateInstalledPluginRequest{
					Identifier: "shared",
					Manifest:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
				}))
			return err
		},
		"Enable": func() error {
			_, err := carolWS.plugin.SetInstalledPluginEnabled(ctx, connect.NewRequest(
				&integrationv1.SetInstalledPluginEnabledRequest{Identifier: "shared", Enabled: false}))
			return err
		},
		"Uninstall": func() error {
			_, err := carolWS.plugin.UninstallPlugin(ctx, connect.NewRequest(
				&integrationv1.UninstallPluginRequest{Identifier: "shared"}))
			return err
		},
	} {
		t.Run("viewer "+name, func(t *testing.T) {
			requireCode(t, call(), connect.CodePermissionDenied)
		})
	}
	// Verify the viewer did not install anything.
	if list, err := aliceWS.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{},
	)); err != nil || list.Msg.GetTotal() != 1 {
		t.Fatalf("viewer mutated workspace: %#v, %v", list, err)
	}

	// A member without their own row cannot mutate a teammate's row.
	daveGet, err := daveWS.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	))
	if err != nil || daveGet.Msg.GetPlugin().GetUserId() != "alice" {
		t.Fatalf("dave Get = %#v, %v", daveGet, err)
	}
	for name, err := range map[string]error{
		"Update": func() error {
			_, err := daveWS.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
				&integrationv1.UpdateInstalledPluginRequest{
					Identifier: "shared",
					Manifest:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
				}))
			return err
		}(),
		"Enable": func() error {
			_, err := daveWS.plugin.SetInstalledPluginEnabled(ctx, connect.NewRequest(
				&integrationv1.SetInstalledPluginEnabledRequest{Identifier: "shared", Enabled: false}))
			return err
		}(),
		"Uninstall": func() error {
			_, err := daveWS.plugin.UninstallPlugin(ctx, connect.NewRequest(
				&integrationv1.UninstallPluginRequest{Identifier: "shared"}))
			return err
		}(),
	} {
		t.Run("member teammate "+name, func(t *testing.T) {
			requireCode(t, err, connect.CodePermissionDenied)
		})
	}

	// Bob installs his own row; Get prefers each caller's own row, while list
	// spans every member row.
	if _, err := bobWS.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{
			Identifier: "shared",
			Type:       integrationv1.PluginType_PLUGIN_TYPE_PLUGIN,
			Settings:   mustStruct(t, map[string]any{"mode": "bob"}),
		},
	)); err != nil {
		t.Fatalf("bobWS Install shared: %v", err)
	}
	bobOwn, err := bobWS.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	))
	if err != nil || bobOwn.Msg.GetPlugin().GetUserId() != "bob" ||
		bobOwn.Msg.GetPlugin().GetSettings().AsMap()["mode"] != "bob" {
		t.Fatalf("bob own Get = %#v, %v", bobOwn, err)
	}
	aliceOwn, err := aliceWS.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	))
	if err != nil || aliceOwn.Msg.GetPlugin().GetUserId() != "alice" {
		t.Fatalf("alice own Get = %#v, %v", aliceOwn, err)
	}
	carolList, err := carolWS.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{},
	))
	if err != nil || carolList.Msg.GetTotal() != 2 || len(carolList.Msg.GetItems()) != 2 {
		t.Fatalf("carol List = %#v, %v", carolList, err)
	}

	// A workspace owner can manage a teammate's row when no own row shadows it.
	if _, err := bobWS.plugin.InstallPlugin(ctx, connect.NewRequest(
		&integrationv1.InstallPluginRequest{
			Identifier: "bobonly",
			Type:       integrationv1.PluginType_PLUGIN_TYPE_CUSTOM_PLUGIN,
			Manifest:   mustStruct(t, map[string]any{"title": "Bob only"}),
		},
	)); err != nil {
		t.Fatalf("bobWS Install bobonly: %v", err)
	}
	ownerPatch, err := aliceWS.plugin.UpdateInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.UpdateInstalledPluginRequest{
			Identifier: "bobonly",
			Manifest:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"title": "Owner patch"})},
		},
	))
	if err != nil || ownerPatch.Msg.GetPlugin().GetUserId() != "bob" ||
		ownerPatch.Msg.GetPlugin().GetManifest().AsMap()["title"] != "Owner patch" {
		t.Fatalf("owner patch teammate = %#v, %v", ownerPatch, err)
	}

	// A workspace owner removes every visible workspace row for the identifier.
	removedAll, err := aliceWS.plugin.UninstallPlugin(ctx, connect.NewRequest(
		&integrationv1.UninstallPluginRequest{Identifier: "shared"},
	))
	if err != nil || !removedAll.Msg.GetDeleted() {
		t.Fatalf("owner Uninstall shared = %#v, %v", removedAll, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM user_installed_plugins WHERE workspace_id = $1 AND identifier = 'shared'`,
		wsOne); count != 0 {
		t.Fatalf("workspace shared rows after owner uninstall = %d", count)
	}
	if _, err := bobWS.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	)); err == nil {
		t.Fatal("bob Get after owner uninstall succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	// A member removes only their own row.
	if removed, err := bobWS.plugin.UninstallPlugin(ctx, connect.NewRequest(
		&integrationv1.UninstallPluginRequest{Identifier: "bobonly"},
	)); err != nil || !removed.Msg.GetDeleted() {
		t.Fatalf("member Uninstall own = %#v, %v", removed, err)
	}
	if removed, err := bobWS.plugin.UninstallPlugin(ctx, connect.NewRequest(
		&integrationv1.UninstallPluginRequest{Identifier: "bobonly"},
	)); err != nil || removed.Msg.GetDeleted() {
		t.Fatalf("missing Uninstall = %#v, %v", removed, err)
	}

	// Other workspaces do not see workspace rows.
	if list, err := aliceWS2.plugin.ListInstalledPlugins(ctx, connect.NewRequest(
		&integrationv1.ListInstalledPluginsRequest{},
	)); err != nil || list.Msg.GetTotal() != 0 {
		t.Fatalf("other workspace List = %#v, %v", list, err)
	}
	if _, err := aliceWS2.plugin.GetInstalledPlugin(ctx, connect.NewRequest(
		&integrationv1.GetInstalledPluginRequest{Identifier: "shared"},
	)); err == nil {
		t.Fatal("other workspace Get succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	// The unused createdAt of the first install is retained as an int64 check.
	if aliceInstall.Msg.GetPlugin().GetCreatedAt() == nil {
		t.Fatal("install missing created_at")
	}
}
