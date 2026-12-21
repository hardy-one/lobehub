package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }
func int32Ptr(value int32) *int32 { return &value }

func resetCatalogTables(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, table := range []string{
		"ai_models", "ai_providers", "workspaces", "users",
	} {
		if _, err := storeTestPool.Exec(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("delete %s: %v", table, err)
		}
	}
}

func seedUser(t *testing.T, id string) {
	t.Helper()
	if _, err := storeTestPool.Exec(context.Background(),
		`INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, id); err != nil {
		t.Fatalf("insert user %s: %v", id, err)
	}
}

func seedWorkspace(t *testing.T, id, ownerID string) {
	t.Helper()
	seedUser(t, ownerID)
	if _, err := storeTestPool.Exec(context.Background(),
		`INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, id, id, ownerID); err != nil {
		t.Fatalf("insert workspace %s: %v", id, err)
	}
}

func TestProviderStoreLifecycleAndScope(t *testing.T) {
	resetCatalogTables(t)
	seedUser(t, "user_a")
	seedUser(t, "user_b")
	seedWorkspace(t, "ws_1", "user_a")

	personal := store.NewProviderStore(storeTestSQLDB, store.NewScope("user_a", ""))
	otherPersonal := store.NewProviderStore(storeTestSQLDB, store.NewScope("user_b", ""))
	team := store.NewProviderStore(storeTestSQLDB, store.NewScope("user_a", "ws_1"))

	created, err := personal.Create(t.Context(), store.ProviderCreateInput{
		ID: "openai", Name: "OpenAI", Description: strPtr("desc"),
		Logo: strPtr("logo.png"), Source: core.ProviderSourceBuiltin,
		KeyVaults: strPtr("ciphertext"), Settings: map[string]any{"a": 1},
		Config: map[string]any{"enableResponseApi": true},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if created.ID != "openai" || created.Enabled == nil || !*created.Enabled {
		t.Fatalf("created provider = %+v", created)
	}
	if created.WorkspaceID != nil {
		t.Fatalf("personal provider workspace = %v, want nil", created.WorkspaceID)
	}

	if _, err := personal.Create(t.Context(), store.ProviderCreateInput{
		ID: "openai", Name: "Dup", Source: core.ProviderSourceCustom,
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}
	if got, err := otherPersonal.Get(t.Context(), "openai"); err != nil || got != nil {
		t.Fatalf("other user's get = (%v, %v), want nil", got, err)
	}
	if got, err := team.Get(t.Context(), "openai"); err != nil || got != nil {
		t.Fatalf("team get = (%v, %v), want nil", got, err)
	}

	// List ordering: sort ASC, updated_at DESC.
	if _, err := personal.Create(t.Context(), store.ProviderCreateInput{
		ID: "anthropic", Name: "Anthropic", Source: core.ProviderSourceBuiltin,
	}); err != nil {
		t.Fatalf("create anthropic: %v", err)
	}
	if err := personal.UpdateOrder(t.Context(), []store.ProviderSortInput{
		{ID: "anthropic", Sort: 1, Source: core.ProviderSourceBuiltin},
		{ID: "openai", Sort: 2, Source: core.ProviderSourceBuiltin},
	}); err != nil {
		t.Fatalf("update provider order: %v", err)
	}
	items, err := personal.List(t.Context())
	if err != nil {
		t.Fatalf("list providers: %v", err)
	}
	if len(items) != 2 || items[0].ID != "anthropic" || items[1].ID != "openai" {
		t.Fatalf("provider order = %+v", items)
	}

	// Update clears description when set to nil, keeps name.
	updated, err := personal.Update(t.Context(), store.ProviderUpdateInput{
		ID: "openai", Name: "OpenAI Updated",
		Description: store.Some[*string](nil),
		Settings:    store.Some(map[string]any{"b": 2}),
	})
	if err != nil {
		t.Fatalf("update provider: %v", err)
	}
	if updated.Name == nil || *updated.Name != "OpenAI Updated" {
		t.Fatalf("name = %v", updated.Name)
	}
	if updated.Description != nil {
		t.Fatalf("description = %v, want nil", *updated.Description)
	}
	if updated.Settings["b"] != float64(2) {
		t.Fatalf("settings = %v", updated.Settings)
	}
	if updated.KeyVaults == nil || *updated.KeyVaults != "ciphertext" {
		t.Fatalf("key vaults were clobbered: %v", updated.KeyVaults)
	}

	// UpsertConfig creates a new team row and updates only provided fields.
	if _, err := team.UpsertConfig(t.Context(), store.ProviderConfigInput{
		ID: "openai", Source: core.ProviderSourceBuiltin,
		CheckModel:    store.Some[*string](strPtr("gpt-5")),
		FetchOnClient: store.Some(true),
		Config:        store.Some(map[string]any{"enableResponseApi": false}),
		KeyVaults:     strPtr("team-cipher"),
	}); err != nil {
		t.Fatalf("upsert team provider config: %v", err)
	}
	teamProvider, err := team.Get(t.Context(), "openai")
	if err != nil || teamProvider == nil {
		t.Fatalf("get team provider: (%v, %v)", teamProvider, err)
	}
	if teamProvider.CheckModel == nil || *teamProvider.CheckModel != "gpt-5" {
		t.Fatalf("check model = %v", teamProvider.CheckModel)
	}
	if teamProvider.WorkspaceID == nil || *teamProvider.WorkspaceID != "ws_1" {
		t.Fatalf("team workspace = %v", teamProvider.WorkspaceID)
	}

	// Toggle creates/updates enabled and leaves other columns intact.
	toggled, err := team.ToggleEnabled(t.Context(), "anthropic", false, core.ProviderSourceBuiltin)
	if err != nil {
		t.Fatalf("toggle provider: %v", err)
	}
	if toggled.Enabled == nil || *toggled.Enabled {
		t.Fatalf("toggled enabled = %v", toggled.Enabled)
	}

	// Delete cascades models in the same scope only.
	modelStore := store.NewModelStore(storeTestSQLDB, store.NewScope("user_a", "ws_1"))
	if _, err := modelStore.Create(t.Context(), store.ModelCreateInput{
		ID: "gpt-5", ProviderID: "openai",
	}); err != nil {
		t.Fatalf("seed team model: %v", err)
	}
	if err := team.Delete(t.Context(), "openai"); err != nil {
		t.Fatalf("delete provider: %v", err)
	}
	if got, err := modelStore.Get(t.Context(), "gpt-5"); err != nil || got != nil {
		t.Fatalf("model survived provider delete: (%v, %v)", got, err)
	}
	if got, err := personal.Get(t.Context(), "openai"); err != nil || got == nil {
		t.Fatalf("personal provider was deleted by team delete: (%v, %v)", got, err)
	}

	// Nil DB and blank scope fail closed.
	nilStore := store.NewProviderStore(nil, store.NewScope("user_a", ""))
	if _, err := nilStore.List(t.Context()); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v, want ErrNilDB", err)
	}
	noScope := store.NewProviderStore(storeTestSQLDB, store.NewScope("", ""))
	if _, err := noScope.List(t.Context()); !errors.Is(err, store.ErrScopeRequired) {
		t.Fatalf("empty scope err = %v, want ErrScopeRequired", err)
	}
}

func TestModelStoreLifecycleAndBatchSemantics(t *testing.T) {
	resetCatalogTables(t)
	seedUser(t, "user_a")
	seedUser(t, "user_b")
	seedWorkspace(t, "ws_1", "user_a")

	personal := store.NewModelStore(storeTestSQLDB, store.NewScope("user_a", ""))
	other := store.NewModelStore(storeTestSQLDB, store.NewScope("user_b", ""))
	team := store.NewModelStore(storeTestSQLDB, store.NewScope("user_a", "ws_1"))

	created, err := personal.Create(t.Context(), store.ModelCreateInput{
		ID: "gpt-5", ProviderID: "openai", DisplayName: strPtr("GPT-5"),
		Type: strPtr("stt"), ReleasedAt: strPtr("2025-01-01T00:00:00Z"),
		ContextWindowTokens: int32Ptr(128000),
		Abilities:           map[string]any{"vision": true},
		Config:              map[string]any{"deploymentName": "d1", "chatConfig": map[string]any{"reasoningEffort": "low"}},
		Settings:            map[string]any{"sdkType": "openai"},
	})
	if err != nil {
		t.Fatalf("create model: %v", err)
	}
	if created.Type != "asr" {
		t.Fatalf("type = %q, want normalized asr", created.Type)
	}
	if created.ReleasedAt == nil || *created.ReleasedAt != "2025-01-01" {
		t.Fatalf("released_at = %v", created.ReleasedAt)
	}
	if created.Source == nil || *created.Source != core.ModelSourceCustom {
		t.Fatalf("source = %v, want custom", created.Source)
	}
	if created.Enabled == nil || !*created.Enabled {
		t.Fatalf("enabled = %v, want true", created.Enabled)
	}
	if created.SDKType == nil || *created.SDKType != "openai" {
		t.Fatalf("sdk type = %v", created.SDKType)
	}
	if _, err := personal.Create(t.Context(), store.ModelCreateInput{
		ID: "gpt-5", ProviderID: "openai",
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}
	if got, err := other.Get(t.Context(), "gpt-5"); err != nil || got != nil {
		t.Fatalf("other user's model = (%v, %v)", got, err)
	}

	// Upsert shallow-merges config and preserves untouched fields.
	updated, err := personal.Upsert(t.Context(), store.ModelUpdateInput{
		ID: "gpt-5", ProviderID: "openai",
		DisplayName: store.Some[*string](strPtr("GPT-5.1")),
		Config:      store.Some(map[string]any{"deploymentName": "d2"}),
		Enabled:     store.Some(false),
	})
	if err != nil {
		t.Fatalf("upsert model: %v", err)
	}
	if updated.Config["deploymentName"] != "d2" {
		t.Fatalf("config deploymentName = %v", updated.Config["deploymentName"])
	}
	if _, ok := updated.Config["chatConfig"]; !ok {
		t.Fatalf("config chatConfig was lost: %v", updated.Config)
	}
	if updated.Enabled == nil || *updated.Enabled {
		t.Fatalf("enabled = %v, want false", updated.Enabled)
	}
	if updated.DisplayName == nil || *updated.DisplayName != "GPT-5.1" {
		t.Fatalf("display name = %v", updated.DisplayName)
	}

	// List ordering and filters.
	if _, err := personal.Create(t.Context(), store.ModelCreateInput{
		ID: "gpt-4", ProviderID: "openai", Type: strPtr("chat"), Sort: int32Ptr(1),
	}); err != nil {
		t.Fatalf("create second model: %v", err)
	}
	enabled := true
	list, err := personal.List(t.Context(), store.ModelFilter{
		ProviderID: "openai", Enabled: &enabled, Type: "chat",
	})
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(list) != 1 || list[0].ID != "gpt-4" {
		t.Fatalf("filtered models = %+v", list)
	}

	// Toggle upserts and updates enabled + type.
	toggled, err := personal.ToggleEnabled(t.Context(), store.ModelToggleInput{
		ID: "gpt-5", ProviderID: "openai", Enabled: true,
		Source: strPtr(core.ModelSourceBuiltin), Type: strPtr("chat"),
	})
	if err != nil {
		t.Fatalf("toggle model: %v", err)
	}
	if toggled.Enabled == nil || !*toggled.Enabled || toggled.Type != "chat" {
		t.Fatalf("toggled model = %+v", toggled)
	}

	// Batch toggle creates missing rows as builtin.
	if err := personal.BatchToggle(t.Context(), "openai", []string{"o3", "o4-mini"}, true); err != nil {
		t.Fatalf("batch toggle: %v", err)
	}
	o3, err := personal.FindByIDAndProvider(t.Context(), "o3", "openai")
	if err != nil || o3 == nil {
		t.Fatalf("o3 = (%v, %v)", o3, err)
	}
	if o3.Source == nil || *o3.Source != core.ModelSourceBuiltin {
		t.Fatalf("batch toggle source = %v", o3.Source)
	}

	// Batch update protects builtin display names, refreshes remote ones, and
	// preserves user toggle state.
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO ai_models (id, provider_id, user_id, workspace_id, type, display_name, enabled, source, abilities)
		VALUES ('builtin-model', 'openai', 'user_a', NULL, 'chat', 'Builtin Name', false, 'builtin', '{"search":true}'::jsonb),
		       ('remote-model', 'openai', 'user_a', NULL, 'chat', 'remote-model', true, 'remote', '{"vision":false}'::jsonb)`); err != nil {
		t.Fatalf("seed batch rows: %v", err)
	}
	records, err := personal.BatchUpdate(t.Context(), "openai", []store.ModelBatchInput{
		{
			ID: "builtin-model", DisplayName: strPtr("Overwrite Attempt"),
			Enabled: boolPtr(true), Type: strPtr("chat"),
			Abilities: store.Some(map[string]any{"vision": true}),
		},
		{
			ID: "remote-model", DisplayName: strPtr("Remote Renamed"),
			Enabled: boolPtr(false), Type: strPtr("chat"),
			Abilities: store.Some(map[string]any{"vision": true}),
			Settings:  store.Some(map[string]any{"temperature": 0.5}),
			SDKType:   strPtr("openai"),
		},
	})
	if err != nil {
		t.Fatalf("batch update: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("batch update records = %d, want 2", len(records))
	}
	builtinAfter, err := personal.Get(t.Context(), "builtin-model")
	if err != nil || builtinAfter == nil {
		t.Fatalf("builtin after batch update: (%v, %v)", builtinAfter, err)
	}
	if builtinAfter.DisplayName == nil || *builtinAfter.DisplayName != "Builtin Name" {
		t.Fatalf("builtin display name was overwritten: %v", builtinAfter.DisplayName)
	}
	if builtinAfter.Enabled == nil || *builtinAfter.Enabled {
		t.Fatalf("builtin enabled should stay false: %v", builtinAfter.Enabled)
	}
	if builtinAfter.Abilities["search"] != true {
		t.Fatalf("builtin abilities were overwritten: %v", builtinAfter.Abilities)
	}
	remoteAfter, err := personal.Get(t.Context(), "remote-model")
	if err != nil || remoteAfter == nil {
		t.Fatalf("remote after batch update: (%v, %v)", remoteAfter, err)
	}
	if remoteAfter.DisplayName == nil || *remoteAfter.DisplayName != "Remote Renamed" {
		t.Fatalf("remote display name = %v", remoteAfter.DisplayName)
	}
	if remoteAfter.Enabled == nil || !*remoteAfter.Enabled {
		t.Fatalf("remote enabled should stay true: %v", remoteAfter.Enabled)
	}
	if remoteAfter.Abilities["vision"] != true {
		t.Fatalf("remote abilities not refreshed: %v", remoteAfter.Abilities)
	}
	if remoteAfter.Settings["sdkType"] != "openai" {
		t.Fatalf("remote settings = %v", remoteAfter.Settings)
	}

	// Clear remote: demote a remote row with chatConfig, delete plain remote rows.
	if _, err := storeTestPool.Exec(context.Background(), `
		INSERT INTO ai_models (id, provider_id, user_id, workspace_id, type, display_name, enabled, source, config)
		VALUES ('remote-pref', 'openai', 'user_a', NULL, 'chat', 'Pref', true, 'remote',
		        '{"chatConfig":{"reasoningEffort":"high"},"deploymentName":"d"}'::jsonb)`); err != nil {
		t.Fatalf("seed remote preference row: %v", err)
	}
	if err := personal.ClearRemote(t.Context(), "openai"); err != nil {
		t.Fatalf("clear remote: %v", err)
	}
	if got, err := personal.Get(t.Context(), "remote-model"); err != nil || got != nil {
		t.Fatalf("remote-model survived clear remote: (%v, %v)", got, err)
	}
	pref, err := personal.Get(t.Context(), "remote-pref")
	if err != nil || pref == nil {
		t.Fatalf("remote-pref should be demoted, not deleted: (%v, %v)", pref, err)
	}
	if pref.Source != nil || pref.Enabled != nil || pref.DisplayName != nil {
		t.Fatalf("demoted row kept identity: %+v", pref)
	}
	if _, ok := pref.Config["chatConfig"]; !ok {
		t.Fatalf("demoted row lost chatConfig: %v", pref.Config)
	}
	if _, ok := pref.Config["deploymentName"]; ok {
		t.Fatalf("demoted row kept deploymentName: %v", pref.Config)
	}

	// ClearByProvider deletes only the caller scope.
	if _, err := team.Create(t.Context(), store.ModelCreateInput{
		ID: "team-model", ProviderID: "openai",
	}); err != nil {
		t.Fatalf("seed team model: %v", err)
	}
	if err := personal.ClearByProvider(t.Context(), "openai"); err != nil {
		t.Fatalf("clear by provider: %v", err)
	}
	if items, err := personal.List(t.Context(), store.ModelFilter{ProviderID: "openai"}); err != nil || len(items) != 0 {
		t.Fatalf("personal models after clear = (%v, %v)", items, err)
	}
	if got, err := team.Get(t.Context(), "team-model"); err != nil || got == nil {
		t.Fatalf("team model was deleted by personal clear: (%v, %v)", got, err)
	}

	// UpdateOrder upserts sort and type.
	if err := team.UpdateOrder(t.Context(), "openai", []store.ModelSortInput{
		{ID: "team-model", Sort: 7, Type: strPtr("image")},
	}); err != nil {
		t.Fatalf("update model order: %v", err)
	}
	ordered, err := team.Get(t.Context(), "team-model")
	if err != nil || ordered == nil {
		t.Fatalf("get ordered model: (%v, %v)", ordered, err)
	}
	if ordered.Sort == nil || *ordered.Sort != 7 || ordered.Type != "image" {
		t.Fatalf("ordered model = %+v", ordered)
	}
}

func TestModelStoreReasoningConfig(t *testing.T) {
	resetCatalogTables(t)
	seedUser(t, "user_a")
	seedWorkspace(t, "ws_1", "user_a")
	personal := store.NewModelStore(storeTestSQLDB, store.NewScope("user_a", ""))
	team := store.NewModelStore(storeTestSQLDB, store.NewScope("user_a", "ws_1"))

	updated, err := personal.UpdateReasoningConfig(
		t.Context(), "gpt-5", "openai",
		map[string]any{"reasoningEffort": "high"},
		core.LegacyReasoningEffortKeys, true,
	)
	if err != nil {
		t.Fatalf("update reasoning config: %v", err)
	}
	if updated.Config == nil {
		t.Fatalf("updated config = %v", updated.Config)
	}
	chatConfig, ok := updated.Config["chatConfig"].(map[string]any)
	if !ok || chatConfig["reasoningEffort"] != "high" {
		t.Fatalf("chatConfig = %v", updated.Config["chatConfig"])
	}
	if updated.WorkspaceID != nil || updated.Enabled != nil || updated.Source != nil {
		t.Fatalf("preference shell should stay personal and invisible: %+v", updated)
	}

	// Personal scope is shared across workspaces: the team-scoped store reads it.
	got, err := team.GetReasoningConfig(t.Context(), "gpt-5", "openai")
	if err != nil {
		t.Fatalf("get reasoning config: %v", err)
	}
	if got["reasoningEffort"] != "high" {
		t.Fatalf("team-read reasoning config = %v", got)
	}

	// A second partial write merges and preserves sibling fields.
	if _, err := personal.UpdateReasoningConfig(
		t.Context(), "gpt-5", "openai",
		map[string]any{"reasoningMode": "pro"},
		core.LegacyReasoningEffortKeys, false,
	); err != nil {
		t.Fatalf("merge reasoning config: %v", err)
	}
	got, err = personal.GetReasoningConfig(t.Context(), "gpt-5", "openai")
	if err != nil {
		t.Fatalf("get merged reasoning config: %v", err)
	}
	if got["reasoningEffort"] != "high" || got["reasoningMode"] != "pro" {
		t.Fatalf("merged reasoning config = %v", got)
	}

	// GetAllModelReasoningConfigs returns only rows with chatConfig, keyed by
	// provider/model.
	all, err := personal.GetAllReasoningConfigs(t.Context())
	if err != nil {
		t.Fatalf("get all reasoning configs: %v", err)
	}
	if len(all) != 1 || all["openai/gpt-5"]["reasoningMode"] != "pro" {
		t.Fatalf("all reasoning configs = %v", all)
	}
}
