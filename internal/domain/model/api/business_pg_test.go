package api_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

type prefixURLResolver struct{}

func (prefixURLResolver) FullURL(key string) string {
	return "https://cdn.test/" + key
}

func (prefixURLResolver) AccessURL(fileID, key string) string {
	if fileID != "" {
		return "https://files.test/" + fileID
	}
	return "https://cdn.test/" + key
}

func resetBusinessTables(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, table := range []string{
		"messages", "generations", "files", "generation_batches",
		"generation_topics", "async_tasks", "agents", "topics",
		"ai_models", "ai_providers", "workspaces", "users",
	} {
		if _, err := apiTestPool.Exec(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("delete %s: %v", table, err)
		}
	}
}

func seedBusinessUser(t *testing.T, id string) {
	t.Helper()
	if _, err := apiTestPool.Exec(context.Background(),
		`INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, id); err != nil {
		t.Fatalf("seed user %s: %v", id, err)
	}
}

func seedBusinessWorkspace(t *testing.T, id, ownerID string) {
	t.Helper()
	seedBusinessUser(t, ownerID)
	if _, err := apiTestPool.Exec(context.Background(),
		`INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, id, id, ownerID); err != nil {
		t.Fatalf("seed workspace %s: %v", id, err)
	}
}

func newTestGateKeeper(t *testing.T) *crypto.KeyVaultsGateKeeper {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("new key vaults gatekeeper: %v", err)
	}
	return gateKeeper
}

func mustStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	encoded, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("struct: %v", err)
	}
	return encoded
}

func TestModelServicePGProviderAndModelLifecycle(t *testing.T) {
	resetBusinessTables(t)
	seedBusinessUser(t, "user_a")
	seedBusinessWorkspace(t, "ws_1", "user_a")
	clock := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	gateKeeper := newTestGateKeeper(t)

	catalog := app.NewCatalogService(
		apiTestSQLDB,
		app.WithCatalogClock(now),
		app.WithCatalogGateKeeper(gateKeeper),
	)
	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewModelHandler(catalog).Mount(mux)
	}, mustBrowserActor(t, "user_a", ""))
	client := modelv1connect.NewModelServiceClient(newH2CClient(t), server.URL)

	// Create provider with encrypted key vaults.
	createdProvider, err := client.CreateProvider(t.Context(), connect.NewRequest(&modelv1.CreateProviderRequest{
		Id: "openai", Name: "OpenAI", Description: strPtr("desc"), Logo: strPtr("logo.png"),
		Source:    strPtr("builtin"),
		Settings:  mustStruct(t, map[string]any{"showApiKey": true}),
		Config:    mustStruct(t, map[string]any{"enableResponseApi": true}),
		KeyVaults: mustStruct(t, map[string]any{"apiKey": "sk-1", "baseURL": "https://api.example.com", "organization": "org-1"}),
	}))
	if err != nil {
		t.Fatalf("CreateProvider: %v", err)
	}
	provider := createdProvider.Msg.GetProvider()
	if provider.GetId() != "openai" || provider.GetName() != "OpenAI" ||
		provider.GetKeyVaults().GetFields()["apiKey"].GetStringValue() != "sk-1" {
		t.Fatalf("created provider = %+v", provider)
	}
	// Ensure the DB stores ciphertext, not plaintext.
	var stored string
	if err := apiTestPool.QueryRow(context.Background(),
		`SELECT key_vaults FROM ai_providers WHERE id = 'openai'`).Scan(&stored); err != nil {
		t.Fatalf("read stored key vaults: %v", err)
	}
	if stored == "" || strings.Contains(stored, "sk-1") {
		t.Fatalf("key vaults were stored unencrypted: %q", stored)
	}

	// Duplicate create conflicts.
	_, err = client.CreateProvider(t.Context(), connect.NewRequest(&modelv1.CreateProviderRequest{
		Id: "openai", Name: "Dup",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Restricted API key gets no key vaults.
	restrictedServer := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewModelHandler(catalog).Mount(mux)
	}, mustAPIKeyActor(t, "user_a", "", []string{"model:read"}))
	restrictedClient := modelv1connect.NewModelServiceClient(newH2CClient(t), restrictedServer.URL)
	redacted, err := restrictedClient.GetProvider(
		t.Context(), connect.NewRequest(&modelv1.GetProviderRequest{Id: "openai"}))
	if err != nil {
		t.Fatalf("restricted GetProvider: %v", err)
	}
	if redacted.Msg.GetProvider().GetKeyVaults() != nil {
		t.Fatalf("restricted GetProvider leaked key vaults: %v", redacted.Msg.GetProvider().GetKeyVaults())
	}

	// UpdateProvider clears description and keeps key vaults.
	updatedProvider, err := client.UpdateProvider(t.Context(), connect.NewRequest(&modelv1.UpdateProviderRequest{
		Id: "openai", Name: "OpenAI 2", Description: strPtr(""),
	}))
	if err != nil {
		t.Fatalf("UpdateProvider: %v", err)
	}
	if updatedProvider.Msg.GetProvider().GetName() != "OpenAI 2" ||
		updatedProvider.Msg.GetProvider().GetDescription() != "" {
		t.Fatalf("updated provider = %+v", updatedProvider.Msg.GetProvider())
	}
	if updatedProvider.Msg.GetProvider().GetKeyVaults().GetFields()["apiKey"].GetStringValue() != "sk-1" {
		t.Fatalf("update clobbered key vaults: %v", updatedProvider.Msg.GetProvider().GetKeyVaults())
	}

	// UpdateProviderConfig merges key vaults and drops null values.
	mergedProvider, err := client.UpdateProviderConfig(t.Context(), connect.NewRequest(&modelv1.UpdateProviderConfigRequest{
		Id:            "openai",
		CheckModel:    strPtr("gpt-5"),
		FetchOnClient: boolPtr(true),
		Config:        mustStruct(t, map[string]any{"enableResponseApi": false}),
		KeyVaults:     mustStruct(t, map[string]any{"apiKey": "sk-2", "baseURL": nil}),
	}))
	if err != nil {
		t.Fatalf("UpdateProviderConfig: %v", err)
	}
	vaults := mergedProvider.Msg.GetProvider().GetKeyVaults().GetFields()
	if vaults["apiKey"].GetStringValue() != "sk-2" || vaults["organization"].GetStringValue() != "org-1" {
		t.Fatalf("merged key vaults = %v", vaults)
	}
	if _, exists := vaults["baseURL"]; exists {
		t.Fatalf("null baseURL was not dropped: %v", vaults)
	}
	if mergedProvider.Msg.GetProvider().GetCheckModel() != "gpt-5" ||
		!mergedProvider.Msg.GetProvider().GetFetchOnClient() {
		t.Fatalf("config fields = %+v", mergedProvider.Msg.GetProvider())
	}

	// Ordering.
	if _, err := client.CreateProvider(t.Context(), connect.NewRequest(&modelv1.CreateProviderRequest{
		Id: "anthropic", Name: "Anthropic", Source: strPtr("builtin"),
	})); err != nil {
		t.Fatalf("create anthropic: %v", err)
	}
	if _, err := client.UpdateProviderOrder(t.Context(), connect.NewRequest(&modelv1.UpdateProviderOrderRequest{
		SortMap: []*modelv1.ProviderSort{{Id: "anthropic", Sort: 1}, {Id: "openai", Sort: 2}},
	})); err != nil {
		t.Fatalf("UpdateProviderOrder: %v", err)
	}
	listed, err := client.ListProviders(t.Context(), connect.NewRequest(&modelv1.ListProvidersRequest{}))
	if err != nil {
		t.Fatalf("ListProviders: %v", err)
	}
	if len(listed.Msg.GetProviders()) != 2 || listed.Msg.GetProviders()[0].GetId() != "anthropic" {
		t.Fatalf("provider order = %+v", listed.Msg.GetProviders())
	}

	// Model create normalizes type/releasedAt and returns fields.
	createdModel, err := client.CreateModel(t.Context(), connect.NewRequest(&modelv1.CreateModelRequest{
		Id: "gpt-5", ProviderId: "openai", DisplayName: strPtr("GPT-5"),
		Type: strPtr("stt"), ReleasedAt: strPtr("2025-01-01T00:00:00Z"),
		ContextWindowTokens: int32Ptr(128000),
		Abilities:           mustStruct(t, map[string]any{"vision": true}),
		Config:              mustStruct(t, map[string]any{"deploymentName": "d1"}),
		Settings:            mustStruct(t, map[string]any{"sdkType": "openai"}),
	}))
	if err != nil {
		t.Fatalf("CreateModel: %v", err)
	}
	model := createdModel.Msg.GetModel()
	if createdModel.Msg.GetId() != "gpt-5" || model.GetType() != "asr" ||
		model.GetReleasedAt() != "2025-01-01" || model.GetSdkType() != "openai" ||
		model.GetContextWindowTokens() != 128000 || model.GetSource() != core.ModelSourceCustom {
		t.Fatalf("created model = %+v", model)
	}
	if _, err := client.CreateModel(t.Context(), connect.NewRequest(&modelv1.CreateModelRequest{
		Id: "gpt-5", ProviderId: "openai",
	})); err == nil {
		t.Fatal("duplicate model should conflict")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}

	// UpdateModel shallow-merges config.
	updatedModel, err := client.UpdateModel(t.Context(), connect.NewRequest(&modelv1.UpdateModelRequest{
		Id: "gpt-5", ProviderId: "openai",
		Config: mustStruct(t, map[string]any{"deploymentName": "d2"}),
	}))
	if err != nil {
		t.Fatalf("UpdateModel: %v", err)
	}
	if updatedModel.Msg.GetModel().GetConfig().GetFields()["deploymentName"].GetStringValue() != "d2" {
		t.Fatalf("updated model = %+v", updatedModel.Msg.GetModel())
	}

	// Reasoning config translates a legacy effort key.
	reasoning, err := client.UpdateModelReasoningConfig(
		t.Context(), connect.NewRequest(&modelv1.UpdateModelReasoningConfigRequest{
			Id: "gpt-5", ProviderId: "openai",
			Value: mustStruct(t, map[string]any{"gpt5_2ReasoningEffort": "high", "unknown": "dropped"}),
		}))
	if err != nil {
		t.Fatalf("UpdateModelReasoningConfig: %v", err)
	}
	if reasoning.Msg.GetConfig().GetFields()["reasoningEffort"].GetStringValue() != "high" {
		t.Fatalf("reasoning = %v", reasoning.Msg.GetConfig())
	}
	if _, exists := reasoning.Msg.GetConfig().GetFields()["unknown"]; exists {
		t.Fatalf("unknown reasoning key persisted: %v", reasoning.Msg.GetConfig())
	}
	gotReasoning, err := client.GetModelReasoningConfig(
		t.Context(), connect.NewRequest(&modelv1.GetModelReasoningConfigRequest{
			Id: "gpt-5", ProviderId: "openai",
		}))
	if err != nil {
		t.Fatalf("GetModelReasoningConfig: %v", err)
	}
	if gotReasoning.Msg.GetConfig().GetFields()["reasoningEffort"].GetStringValue() != "high" {
		t.Fatalf("got reasoning = %v", gotReasoning.Msg.GetConfig())
	}
	allReasoning, err := client.GetAllModelReasoningConfigs(
		t.Context(), connect.NewRequest(&modelv1.GetAllModelReasoningConfigsRequest{}))
	if err != nil {
		t.Fatalf("GetAllModelReasoningConfigs: %v", err)
	}
	if allReasoning.Msg.GetConfigs()["openai/gpt-5"].GetFields()["reasoningEffort"].GetStringValue() != "high" {
		t.Fatalf("all reasoning = %v", allReasoning.Msg.GetConfigs())
	}

	// Toggle, list, batch update, clear, delete.
	toggled, err := client.ToggleModelEnabled(
		t.Context(), connect.NewRequest(&modelv1.ToggleModelEnabledRequest{
			Id: "gpt-5", ProviderId: "openai", Enabled: true,
		}))
	if err != nil || !toggled.Msg.GetModel().GetEnabled() {
		t.Fatalf("ToggleModelEnabled = (%v, %v)", toggled, err)
	}
	if _, err := client.BatchToggleModels(t.Context(), connect.NewRequest(&modelv1.BatchToggleModelsRequest{
		ProviderId: "openai", Models: []string{"o3"}, Enabled: true,
	})); err != nil {
		t.Fatalf("BatchToggleModels: %v", err)
	}
	batchUpdated, err := client.BatchUpdateModels(t.Context(), connect.NewRequest(&modelv1.BatchUpdateModelsRequest{
		ProviderId: "openai",
		Models: []*modelv1.ModelWrite{{
			Id: "o3", DisplayName: strPtr("O3"), Type: strPtr("chat"),
			Abilities: mustStruct(t, map[string]any{"reasoning": true}),
		}},
	}))
	if err != nil || len(batchUpdated.Msg.GetModels()) != 1 {
		t.Fatalf("BatchUpdateModels = (%v, %v)", batchUpdated, err)
	}
	if _, err := client.UpdateModelOrder(t.Context(), connect.NewRequest(&modelv1.UpdateModelOrderRequest{
		ProviderId: "openai", SortMap: []*modelv1.ModelSort{{Id: "o3", Sort: 3}},
	})); err != nil {
		t.Fatalf("UpdateModelOrder: %v", err)
	}
	listedModels, err := client.ListModels(t.Context(), connect.NewRequest(&modelv1.ListModelsRequest{
		ProviderId: strPtr("openai"), Limit: int32Ptr(10), Offset: int32Ptr(0),
	}))
	if err != nil || len(listedModels.Msg.GetModels()) != 2 {
		t.Fatalf("ListModels = (%v, %v)", listedModels, err)
	}
	if _, err := client.ClearRemoteModels(t.Context(), connect.NewRequest(&modelv1.ClearRemoteModelsRequest{
		ProviderId: "openai",
	})); err != nil {
		t.Fatalf("ClearRemoteModels: %v", err)
	}
	if _, err := client.DeleteModel(t.Context(), connect.NewRequest(&modelv1.DeleteModelRequest{
		Id: "o3", ProviderId: "openai",
	})); err != nil {
		t.Fatalf("DeleteModel: %v", err)
	}
	if _, err := client.ClearModelsByProvider(t.Context(), connect.NewRequest(&modelv1.ClearModelsByProviderRequest{
		ProviderId: "openai",
	})); err != nil {
		t.Fatalf("ClearModelsByProvider: %v", err)
	}
	remaining, err := client.ListModels(t.Context(), connect.NewRequest(&modelv1.ListModelsRequest{
		ProviderId: strPtr("openai"),
	}))
	if err != nil || len(remaining.Msg.GetModels()) != 0 {
		t.Fatalf("remaining models = (%v, %v)", remaining, err)
	}
	if _, err := client.DeleteProvider(t.Context(), connect.NewRequest(&modelv1.DeleteProviderRequest{
		Id: "openai",
	})); err != nil {
		t.Fatalf("DeleteProvider: %v", err)
	}
	// Builtin providers auto-initialize on read (baseline getAiProviderById).
	reinitialized, err := client.GetProvider(t.Context(), connect.NewRequest(&modelv1.GetProviderRequest{Id: "openai"}))
	if err != nil {
		t.Fatalf("reinitialized GetProvider: %v", err)
	}
	if reinitialized.Msg.GetProvider().GetSource() != "builtin" ||
		reinitialized.Msg.GetProvider().GetName() != "" {
		t.Fatalf("reinitialized provider = %+v", reinitialized.Msg.GetProvider())
	}
	if _, err := client.CreateProvider(t.Context(), connect.NewRequest(&modelv1.CreateProviderRequest{
		Id: "custom-x", Name: "Custom", Source: strPtr("custom"),
	})); err != nil {
		t.Fatalf("create custom provider: %v", err)
	}
	if _, err := client.DeleteProvider(t.Context(), connect.NewRequest(&modelv1.DeleteProviderRequest{
		Id: "custom-x",
	})); err != nil {
		t.Fatalf("delete custom provider: %v", err)
	}
	_, err = client.GetProvider(t.Context(), connect.NewRequest(&modelv1.GetProviderRequest{Id: "custom-x"}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestGenerationServicePGFlow(t *testing.T) {
	resetBusinessTables(t)
	seedBusinessUser(t, "user_a")
	seedBusinessUser(t, "user_b")
	seedBusinessWorkspace(t, "ws_1", "user_a")

	clock := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	service := app.NewGenerationService(
		apiTestSQLDB,
		app.WithGenerationClock(now),
		app.WithFileURLResolver(prefixURLResolver{}),
	)
	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewGenerationHandler(service).Mount(mux)
	}, mustBrowserActor(t, "user_a", "ws_1"))
	client := modelv1connect.NewGenerationServiceClient(newH2CClient(t), server.URL)

	// Create topic defaults: team visibility private, type image.
	createdTopic, err := client.CreateGenerationTopic(
		t.Context(), connect.NewRequest(&modelv1.CreateGenerationTopicRequest{Title: strPtr("My topic")}))
	if err != nil {
		t.Fatalf("CreateGenerationTopic: %v", err)
	}
	topic := createdTopic.Msg.GetTopic()
	if !strings.HasPrefix(createdTopic.Msg.GetId(), "gt_") || topic.GetType() != "image" ||
		topic.GetVisibility() != "private" {
		t.Fatalf("created topic = %+v", topic)
	}
	if _, err := client.UpdateGenerationTopic(
		t.Context(), connect.NewRequest(&modelv1.UpdateGenerationTopicRequest{
			Id: topic.GetId(), Title: strPtr("Renamed"),
		})); err != nil {
		t.Fatalf("UpdateGenerationTopic: %v", err)
	}

	// Seed async tasks, batch, generation, and a file.
	successTaskID := "44444444-4444-4444-4444-444444444444"
	errorTaskID := "55555555-5555-5555-5555-555555555555"
	if _, err := apiTestPool.Exec(context.Background(), `
		INSERT INTO async_tasks (id, type, status, user_id, workspace_id, error, metadata, created_at)
		VALUES
			($1, 'image_generation', 'success', 'user_a', 'ws_1', NULL,
			 '{"requestedModelId":"routed-1","previousGenerationId":"gen_prev"}', $3),
			($2, 'image_generation', 'error', 'user_a', 'ws_1',
			 '{"name":"TaskTimeout","body":{"detail":"timeout"}}', '{}', $3)`,
		successTaskID, errorTaskID, clock); err != nil {
		t.Fatalf("seed async tasks: %v", err)
	}
	if _, err := apiTestPool.Exec(context.Background(), `
		INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url)
		VALUES ('file_1', 'user_a', 'ws_1', 'image/png', 'out.png', 10, 'files/out.png')`); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	if _, err := apiTestPool.Exec(context.Background(), `
		INSERT INTO generation_batches (
			id, user_id, workspace_id, generation_topic_id, provider, model, prompt,
			width, height, config, created_at, updated_at
		) VALUES (
			'gb_1', 'user_a', 'ws_1', $1, 'openai', 'gpt-image-1', 'cat', 512, 512,
			'{"imageUrl":"files/ref.png"}', $2, $2
		)`, topic.GetId(), clock); err != nil {
		t.Fatalf("seed batch: %v", err)
	}
	if _, err := apiTestPool.Exec(context.Background(), `
		INSERT INTO generations (
			id, user_id, workspace_id, generation_batch_id, async_task_id, file_id,
			seed, asset, created_at, updated_at
		) VALUES (
			'gen_1', 'user_a', 'ws_1', 'gb_1', $1, 'file_1', 7,
			'{"type":"image","url":"files/out.png","thumbnailUrl":"files/thumb.png"}', $2, $2
		)`, successTaskID, clock); err != nil {
		t.Fatalf("seed generation: %v", err)
	}

	status, err := client.GetGenerationStatus(
		t.Context(), connect.NewRequest(&modelv1.GetGenerationStatusRequest{
			AsyncTaskId: successTaskID, GenerationId: "gen_1",
		}))
	if err != nil {
		t.Fatalf("GetGenerationStatus: %v", err)
	}
	if status.Msg.GetStatus() != "success" ||
		status.Msg.GetRequestedModelId() != "routed-1" ||
		status.Msg.GetGeneration().GetPreviousGenerationId() != "gen_prev" {
		t.Fatalf("status = %+v", status.Msg)
	}
	asset := status.Msg.GetGeneration().GetAsset().GetFields()
	if asset["url"].GetStringValue() != "https://files.test/file_1" ||
		asset["thumbnailUrl"].GetStringValue() != "https://cdn.test/files/thumb.png" {
		t.Fatalf("asset urls = %v", asset)
	}

	errorStatus, err := client.GetGenerationStatus(
		t.Context(), connect.NewRequest(&modelv1.GetGenerationStatusRequest{
			AsyncTaskId: errorTaskID, GenerationId: "gen_1",
		}))
	if err != nil {
		t.Fatalf("error status: %v", err)
	}
	if errorStatus.Msg.GetStatus() != "error" ||
		errorStatus.Msg.GetError().GetFields()["name"].GetStringValue() != "TaskTimeout" {
		t.Fatalf("error status = %+v", errorStatus.Msg)
	}

	batches, err := client.ListGenerationBatches(
		t.Context(), connect.NewRequest(&modelv1.ListGenerationBatchesRequest{TopicId: topic.GetId()}))
	if err != nil {
		t.Fatalf("ListGenerationBatches: %v", err)
	}
	if len(batches.Msg.GetBatches()) != 1 ||
		batches.Msg.GetBatches()[0].GetConfig().GetFields()["imageUrl"].GetStringValue() != "https://cdn.test/files/ref.png" {
		t.Fatalf("batches = %+v", batches.Msg.GetBatches())
	}

	recent, err := client.ListRecentGenerationBatches(
		t.Context(), connect.NewRequest(&modelv1.ListRecentGenerationBatchesRequest{Limit: int32Ptr(10)}))
	if err != nil {
		t.Fatalf("ListRecentGenerationBatches: %v", err)
	}
	if len(recent.Msg.GetItems()) != 1 || recent.Msg.GetItems()[0].GetGenerationTopicId() != topic.GetId() {
		t.Fatalf("recent = %+v", recent.Msg.GetItems())
	}

	topics, err := client.ListGenerationTopics(
		t.Context(), connect.NewRequest(&modelv1.ListGenerationTopicsRequest{}))
	if err != nil || len(topics.Msg.GetTopics()) != 1 {
		t.Fatalf("ListGenerationTopics = (%v, %v)", topics, err)
	}

	// Visibility flip: creator succeeds, non-creator forbidden, personal fails.
	if _, err := client.SetGenerationTopicVisibility(
		t.Context(), connect.NewRequest(&modelv1.SetGenerationTopicVisibilityRequest{
			Id: topic.GetId(), Visibility: "public",
		})); err != nil {
		t.Fatalf("SetGenerationTopicVisibility: %v", err)
	}
	memberServer := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewGenerationHandler(service).Mount(mux)
	}, mustBrowserActor(t, "user_b", "ws_1"))
	memberClient := modelv1connect.NewGenerationServiceClient(newH2CClient(t), memberServer.URL)
	_, err = memberClient.SetGenerationTopicVisibility(
		t.Context(), connect.NewRequest(&modelv1.SetGenerationTopicVisibilityRequest{
			Id: topic.GetId(), Visibility: "private",
		}))
	requireCode(t, err, connect.CodePermissionDenied)

	personalServer := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewGenerationHandler(service).Mount(mux)
	}, mustBrowserActor(t, "user_a", ""))
	personalClient := modelv1connect.NewGenerationServiceClient(newH2CClient(t), personalServer.URL)
	_, err = personalClient.SetGenerationTopicVisibility(
		t.Context(), connect.NewRequest(&modelv1.SetGenerationTopicVisibilityRequest{
			Id: topic.GetId(), Visibility: "public",
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)

	task, err := client.GetAsyncTask(
		t.Context(), connect.NewRequest(&modelv1.GetAsyncTaskRequest{Id: successTaskID}))
	if err != nil || task.Msg.GetTask().GetStatus() != "success" {
		t.Fatalf("GetAsyncTask = (%v, %v)", task, err)
	}
	tasks, err := client.ListAsyncTasksByType(
		t.Context(), connect.NewRequest(&modelv1.ListAsyncTasksByTypeRequest{Type: "image_generation"}))
	if err != nil || len(tasks.Msg.GetTasks()) != 2 {
		t.Fatalf("ListAsyncTasksByType = (%v, %v)", tasks, err)
	}
}

func TestUsageServicePGQueries(t *testing.T) {
	resetBusinessTables(t)
	seedBusinessUser(t, "user_a")
	seedBusinessWorkspace(t, "ws_1", "user_a")
	if _, err := apiTestPool.Exec(context.Background(), `
		INSERT INTO agents (id, user_id) VALUES ('agent_1', 'user_a')`); err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	if _, err := apiTestPool.Exec(context.Background(), `
		INSERT INTO messages (id, role, user_id, agent_id, model, provider, usage, metadata, created_at, updated_at)
		VALUES
			('m1', 'assistant', 'user_a', NULL, 'gpt-5', 'openai',
			 '{"totalInputTokens":10,"totalOutputTokens":5,"cost":0.01,"credits":2}'::jsonb,
			 '{"tps":10,"ttft":100}'::jsonb, '2026-05-01T12:00:00Z', '2026-05-01T12:00:00Z'),
			('m2', 'assistant', 'user_a', 'agent_1', 'gpt-5', 'openai',
			 NULL, '{"usage":{"totalInputTokens":20,"totalOutputTokens":7,"cost":0.02},"performance":{"tps":5,"ttft":50}}'::jsonb,
			 '2026-05-31T12:00:00Z', '2026-05-31T12:00:00Z')`); err != nil {
		t.Fatalf("seed messages: %v", err)
	}

	clock := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	service := app.NewUsageService(apiTestSQLDB, app.WithUsageClock(func() time.Time { return clock }))
	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewUsageHandler(service).Mount(mux)
	}, mustBrowserActor(t, "user_a", ""))
	client := modelv1connect.NewUsageServiceClient(newH2CClient(t), server.URL)

	records, err := client.FindUsageRecordsByDateRange(
		t.Context(), connect.NewRequest(&modelv1.FindUsageRecordsByDateRangeRequest{
			StartAt: "2026-05-01", EndAt: "2026-05-31",
		}))
	if err != nil || len(records.Msg.GetRecords()) != 2 {
		t.Fatalf("FindUsageRecordsByDateRange = (%v, %v)", records, err)
	}
	if records.Msg.GetRecords()[0].GetId() != "m2" ||
		records.Msg.GetRecords()[0].GetTotalTokens() != 27 {
		t.Fatalf("records = %+v", records.Msg.GetRecords())
	}

	monthRecords, err := client.FindByMonth(
		t.Context(), connect.NewRequest(&modelv1.FindByMonthRequest{Month: strPtr("2026-05")}))
	if err != nil || len(monthRecords.Msg.GetRecords()) != 2 {
		t.Fatalf("FindByMonth = (%v, %v)", monthRecords, err)
	}

	grouped, err := client.FindAndGroupByDay(
		t.Context(), connect.NewRequest(&modelv1.FindAndGroupByDayRequest{Month: strPtr("2026-05")}))
	if err != nil {
		t.Fatalf("FindAndGroupByDay: %v", err)
	}
	if len(grouped.Msg.GetLogs()) != 31 {
		t.Fatalf("padded logs = %d, want 31", len(grouped.Msg.GetLogs()))
	}
	if grouped.Msg.GetLogs()[0].GetDay() != "2026-05-01" ||
		grouped.Msg.GetLogs()[0].GetTotalSpend() != 0.01 ||
		grouped.Msg.GetLogs()[30].GetDay() != "2026-05-31" ||
		grouped.Msg.GetLogs()[30].GetTotalTokens() != 27 {
		t.Fatalf("grouped logs = first %+v last %+v",
			grouped.Msg.GetLogs()[0], grouped.Msg.GetLogs()[30])
	}

	groupedRange, err := client.FindAndGroupByDateRange(
		t.Context(), connect.NewRequest(&modelv1.FindAndGroupByDateRangeRequest{
			StartAt: "2026-05-01", EndAt: "2026-05-31",
		}))
	if err != nil || len(groupedRange.Msg.GetLogs()) != 2 {
		t.Fatalf("FindAndGroupByDateRange = (%v, %v)", groupedRange, err)
	}
}
