package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func mustBrowserActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("browser principal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("actor context: %v", err)
	}
	return actor
}

func mustAPIKeyActor(t *testing.T, userID, workspaceID string, scopes []string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAPIKeyPrincipal(userID, workspaceID, scopes)
	if err != nil {
		t.Fatalf("api key principal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("actor context: %v", err)
	}
	return actor
}

func mustAnonymousActor(t *testing.T) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("anonymous principal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("actor context: %v", err)
	}
	return actor
}

func mustWebhookActor(t *testing.T) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewWebhookPrincipal()
	if err != nil {
		t.Fatalf("webhook principal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("actor context: %v", err)
	}
	return actor
}

func startBusinessServer(
	t *testing.T,
	register func(*http.ServeMux),
	actor *kernel.ActorContext,
) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	register(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	return server
}

type fakeModelService struct {
	api.ModelService
	listProvidersResult []store.ProviderListItem
	listProvidersErr    error
	listProvidersActor  app.Actor

	getProviderID        string
	getProviderActor     app.Actor
	getProviderKeyVaults bool
	getProviderResult    *app.ProviderView
	getProviderErr       error

	createProviderParams app.ProviderCreateParams
	createProviderResult *app.ProviderView

	updateProviderParams app.ProviderUpdateParams
	updateProviderResult *app.ProviderView

	updateProviderConfigParams app.ProviderConfigParams
	updateProviderConfigResult *app.ProviderView

	updateProviderOrderItems []app.ProviderOrderItem

	listModelsFilter app.ModelFilter
	listModelsResult []store.ModelRecord

	createModelParams app.ModelCreateParams
	createModelResult *store.ModelRecord

	updateModelParams app.ModelUpdateParams
	updateModelResult *store.ModelRecord

	batchUpdateProviderID string
	batchUpdateItems      []app.ModelBatchItem
	batchUpdateResult     []store.ModelRecord

	toggleModelParams app.ModelToggleParams
	toggleModelResult *store.ModelRecord

	reasoningID         string
	reasoningProviderID string
	reasoningValue      map[string]any
	reasoningResult     map[string]any

	allReasoningResult map[string]map[string]any

	err error
}

func (f *fakeModelService) ListProviders(_ context.Context, actor app.Actor) ([]store.ProviderListItem, error) {
	f.listProvidersActor = actor
	return f.listProvidersResult, f.listProvidersErr
}

func (f *fakeModelService) GetProvider(
	_ context.Context, actor app.Actor, id string, includeKeyVaults bool,
) (*app.ProviderView, error) {
	f.getProviderActor = actor
	f.getProviderID = id
	f.getProviderKeyVaults = includeKeyVaults
	return f.getProviderResult, f.getProviderErr
}

func (f *fakeModelService) CreateProvider(
	_ context.Context, _ app.Actor, params app.ProviderCreateParams,
) (*app.ProviderView, error) {
	f.createProviderParams = params
	return f.createProviderResult, f.err
}

func (f *fakeModelService) UpdateProvider(
	_ context.Context, _ app.Actor, params app.ProviderUpdateParams,
) (*app.ProviderView, error) {
	f.updateProviderParams = params
	return f.updateProviderResult, f.err
}

func (f *fakeModelService) UpdateProviderConfig(
	_ context.Context, _ app.Actor, params app.ProviderConfigParams,
) (*app.ProviderView, error) {
	f.updateProviderConfigParams = params
	return f.updateProviderConfigResult, f.err
}

func (f *fakeModelService) UpdateProviderOrder(
	_ context.Context, _ app.Actor, items []app.ProviderOrderItem,
) error {
	f.updateProviderOrderItems = items
	return f.err
}

func (f *fakeModelService) ListModels(
	_ context.Context, _ app.Actor, filter app.ModelFilter,
) ([]store.ModelRecord, error) {
	f.listModelsFilter = filter
	return f.listModelsResult, f.err
}

func (f *fakeModelService) CreateModel(
	_ context.Context, _ app.Actor, params app.ModelCreateParams,
) (*store.ModelRecord, error) {
	f.createModelParams = params
	return f.createModelResult, f.err
}

func (f *fakeModelService) UpdateModel(
	_ context.Context, _ app.Actor, params app.ModelUpdateParams,
) (*store.ModelRecord, error) {
	f.updateModelParams = params
	return f.updateModelResult, f.err
}

func (f *fakeModelService) BatchUpdateModels(
	_ context.Context, _ app.Actor, providerID string, items []app.ModelBatchItem,
) ([]store.ModelRecord, error) {
	f.batchUpdateProviderID = providerID
	f.batchUpdateItems = items
	return f.batchUpdateResult, f.err
}

func (f *fakeModelService) ToggleModelEnabled(
	_ context.Context, _ app.Actor, params app.ModelToggleParams,
) (*store.ModelRecord, error) {
	f.toggleModelParams = params
	return f.toggleModelResult, f.err
}

func (f *fakeModelService) UpdateModelReasoningConfig(
	_ context.Context, _ app.Actor, id, providerID string, value map[string]any,
) (map[string]any, error) {
	f.reasoningID = id
	f.reasoningProviderID = providerID
	f.reasoningValue = value
	return f.reasoningResult, f.err
}

func (f *fakeModelService) GetAllModelReasoningConfigs(
	_ context.Context, _ app.Actor,
) (map[string]map[string]any, error) {
	return f.allReasoningResult, f.err
}

type fakeGenerationService struct {
	api.GenerationService
	statusView  *app.GenerationStatusView
	statusErr   error
	batches     []app.GenerationBatchView
	recentNext  *string
	recentLimit int32
	recentCur   string
	topics      []app.GenerationTopicView
	topicTitle  store.Optional[*string]
	visibility  string
	tasks       []store.AsyncTaskRecord
	err         error
}

func (f *fakeGenerationService) GetGenerationStatus(
	_ context.Context, _ app.Actor, _, _ string,
) (*app.GenerationStatusView, error) {
	return f.statusView, f.statusErr
}

func (f *fakeGenerationService) ListGenerationBatches(
	_ context.Context, _ app.Actor, _, _ string,
) ([]app.GenerationBatchView, error) {
	return f.batches, f.err
}

func (f *fakeGenerationService) ListRecentGenerationBatches(
	_ context.Context, _ app.Actor, cursor string, limit int32, _ string,
) ([]app.GenerationBatchView, *string, error) {
	f.recentCur = cursor
	f.recentLimit = limit
	return f.batches, f.recentNext, f.err
}

func (f *fakeGenerationService) ListGenerationTopics(
	_ context.Context, _ app.Actor, _ string,
) ([]app.GenerationTopicView, error) {
	return f.topics, f.err
}

func (f *fakeGenerationService) CreateGenerationTopic(
	_ context.Context, _ app.Actor, _, _, _ string,
) (*app.GenerationTopicView, error) {
	if len(f.topics) == 0 {
		return nil, f.err
	}
	return &f.topics[0], f.err
}

func (f *fakeGenerationService) UpdateGenerationTopic(
	_ context.Context, _ app.Actor, _ string, title store.Optional[*string],
) (*app.GenerationTopicView, error) {
	f.topicTitle = title
	if len(f.topics) == 0 {
		return nil, f.err
	}
	return &f.topics[0], f.err
}

func (f *fakeGenerationService) SetGenerationTopicVisibility(
	_ context.Context, _ app.Actor, _, visibility string,
) (bool, error) {
	f.visibility = visibility
	return true, f.err
}

func (f *fakeGenerationService) ListAsyncTasksByType(
	_ context.Context, _ app.Actor, _ string,
) ([]store.AsyncTaskRecord, error) {
	return f.tasks, f.err
}

type fakeUsageService struct {
	api.UsageService
	records []core.UsageRecord
	logs    []core.UsageLog
	startAt string
	endAt   string
	month   string
	agentID string
	err     error
}

func (f *fakeUsageService) FindUsageRecordsByDateRange(
	_ context.Context, _ app.Actor, startAt, endAt, agentID string,
) ([]core.UsageRecord, error) {
	f.startAt, f.endAt, f.agentID = startAt, endAt, agentID
	return f.records, f.err
}

func (f *fakeUsageService) FindByMonth(
	_ context.Context, _ app.Actor, month, agentID string,
) ([]core.UsageRecord, error) {
	f.month, f.agentID = month, agentID
	return f.records, f.err
}

func (f *fakeUsageService) FindAndGroupByDateRange(
	_ context.Context, _ app.Actor, startAt, endAt, agentID string,
) ([]core.UsageLog, error) {
	f.startAt, f.endAt, f.agentID = startAt, endAt, agentID
	return f.logs, f.err
}

func (f *fakeUsageService) FindAndGroupByDay(
	_ context.Context, _ app.Actor, month, agentID string,
) ([]core.UsageLog, error) {
	f.month, f.agentID = month, agentID
	return f.logs, f.err
}

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }

func TestBusinessServicesRequireVerifiedActor(t *testing.T) {
	modelSvc := &fakeModelService{}
	generationSvc := &fakeGenerationService{}
	usageSvc := &fakeUsageService{}

	for _, tc := range []struct {
		name  string
		actor *kernel.ActorContext
	}{
		{"missing", nil},
		{"anonymous", mustAnonymousActor(t)},
		{"webhook", mustWebhookActor(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modelServer := startBusinessServer(t, func(mux *http.ServeMux) {
				api.NewModelHandler(modelSvc).Mount(mux)
			}, tc.actor)
			modelClient := modelv1connect.NewModelServiceClient(newH2CClient(t), modelServer.URL)
			if _, err := modelClient.ListProviders(t.Context(), connect.NewRequest(&modelv1.ListProvidersRequest{})); err == nil {
				t.Fatal("ListProviders should require auth")
			} else {
				requireCode(t, err, connect.CodeUnauthenticated)
			}

			generationServer := startBusinessServer(t, func(mux *http.ServeMux) {
				api.NewGenerationHandler(generationSvc).Mount(mux)
			}, tc.actor)
			generationClient := modelv1connect.NewGenerationServiceClient(newH2CClient(t), generationServer.URL)
			_, err := generationClient.ListGenerationTopics(
				t.Context(), connect.NewRequest(&modelv1.ListGenerationTopicsRequest{}))
			requireCode(t, err, connect.CodeUnauthenticated)

			usageServer := startBusinessServer(t, func(mux *http.ServeMux) {
				api.NewUsageHandler(usageSvc).Mount(mux)
			}, tc.actor)
			usageClient := modelv1connect.NewUsageServiceClient(newH2CClient(t), usageServer.URL)
			_, err = usageClient.FindByMonth(
				t.Context(), connect.NewRequest(&modelv1.FindByMonthRequest{}))
			requireCode(t, err, connect.CodeUnauthenticated)
		})
	}
}

func TestModelHandlerContractMappingAndRedaction(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	svc := &fakeModelService{
		listProvidersResult: []store.ProviderListItem{{
			ID: "openai", Name: strPtr("OpenAI"), Description: strPtr("desc"),
			Logo: strPtr("logo.png"), Enabled: boolPtr(true), Sort: int32Ptr(2),
			Source: strPtr(core.ProviderSourceBuiltin),
		}},
		getProviderResult: &app.ProviderView{
			Record: store.ProviderRecord{
				ID: "openai", Name: strPtr("OpenAI"), Enabled: boolPtr(true),
				Settings: map[string]any{"s": "v"}, Config: map[string]any{"enableResponseApi": true},
				CreatedAt: now, UpdatedAt: now,
			},
			KeyVaults: map[string]any{"apiKey": "sk-secret"},
		},
		updateProviderResult: &app.ProviderView{Record: store.ProviderRecord{
			ID: "openai", Name: strPtr("OpenAI"), CreatedAt: now, UpdatedAt: now,
		}, KeyVaults: map[string]any{}},
		batchUpdateResult: []store.ModelRecord{{
			ID: "gpt-5", ProviderID: "openai", Type: "chat", Enabled: boolPtr(true),
			Abilities: map[string]any{"vision": true}, CreatedAt: now, UpdatedAt: now,
		}},
		allReasoningResult: map[string]map[string]any{
			"openai/gpt-5": {"reasoningEffort": "high"},
		},
		reasoningResult: map[string]any{"reasoningEffort": "high"},
	}

	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewModelHandler(svc).Mount(mux)
	}, mustBrowserActor(t, "user_a", "ws_1"))
	client := modelv1connect.NewModelServiceClient(newH2CClient(t), server.URL)

	list, err := client.ListProviders(t.Context(), connect.NewRequest(&modelv1.ListProvidersRequest{}))
	if err != nil {
		t.Fatalf("ListProviders: %v", err)
	}
	if len(list.Msg.GetProviders()) != 1 || list.Msg.GetProviders()[0].GetName() != "OpenAI" {
		t.Fatalf("ListProviders = %+v", list.Msg.GetProviders())
	}
	if svc.listProvidersActor != (app.Actor{UserID: "user_a", WorkspaceID: "ws_1"}) {
		t.Fatalf("actor = %+v", svc.listProvidersActor)
	}

	providerResp, err := client.GetProvider(t.Context(), connect.NewRequest(&modelv1.GetProviderRequest{Id: "openai"}))
	if err != nil {
		t.Fatalf("GetProvider: %v", err)
	}
	if !svc.getProviderKeyVaults {
		t.Fatal("browser session must be allowed to read key vaults")
	}
	if providerResp.Msg.GetProvider().GetKeyVaults().GetFields()["apiKey"].GetStringValue() != "sk-secret" {
		t.Fatalf("key vaults = %v", providerResp.Msg.GetProvider().GetKeyVaults())
	}
	if providerResp.Msg.GetProvider().GetCreatedAt().AsTime() != now {
		t.Fatalf("created_at = %v", providerResp.Msg.GetProvider().GetCreatedAt())
	}

	// Restricted API key: handler passes includeKeyVaults=false.
	restrictedServer := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewModelHandler(svc).Mount(mux)
	}, mustAPIKeyActor(t, "user_a", "ws_1", []string{"model:read"}))
	restrictedClient := modelv1connect.NewModelServiceClient(newH2CClient(t), restrictedServer.URL)
	redacted, err := restrictedClient.GetProvider(
		t.Context(), connect.NewRequest(&modelv1.GetProviderRequest{Id: "openai"}))
	if err != nil {
		t.Fatalf("restricted GetProvider: %v", err)
	}
	if svc.getProviderKeyVaults {
		t.Fatal("restricted API key must not request key vaults")
	}
	if redacted.Msg.GetProvider().GetKeyVaults() != nil {
		t.Fatalf("redacted key vaults leaked: %v", redacted.Msg.GetProvider().GetKeyVaults())
	}

	// UpdateProvider presence: empty description clears to NULL; unset logo stays unset.
	if _, err := client.UpdateProvider(t.Context(), connect.NewRequest(&modelv1.UpdateProviderRequest{
		Id: "openai", Name: "OpenAI", Description: strPtr(""),
	})); err != nil {
		t.Fatalf("UpdateProvider: %v", err)
	}
	if !svc.updateProviderParams.Description.Set || svc.updateProviderParams.Description.Value != nil {
		t.Fatalf("empty description should clear: %+v", svc.updateProviderParams.Description)
	}
	if svc.updateProviderParams.Logo.Set {
		t.Fatal("unset logo should stay unset")
	}

	// BatchUpdateModels maps Struct presence.
	emptyStruct, _ := structpb.NewStruct(map[string]any{})
	if _, err := client.BatchUpdateModels(t.Context(), connect.NewRequest(&modelv1.BatchUpdateModelsRequest{
		ProviderId: "openai",
		Models: []*modelv1.ModelWrite{{
			Id: "gpt-5", DisplayName: strPtr("GPT-5"), Abilities: emptyStruct,
			Settings: emptyStruct, SdkType: strPtr("openai"),
		}},
	})); err != nil {
		t.Fatalf("BatchUpdateModels: %v", err)
	}
	if len(svc.batchUpdateItems) != 1 {
		t.Fatalf("batch items = %d", len(svc.batchUpdateItems))
	}
	if !svc.batchUpdateItems[0].Abilities.Set || len(svc.batchUpdateItems[0].Abilities.Value) != 0 {
		t.Fatalf("abilities presence = %+v", svc.batchUpdateItems[0].Abilities)
	}
	if svc.batchUpdateItems[0].SDKType == nil || *svc.batchUpdateItems[0].SDKType != "openai" {
		t.Fatalf("sdkType = %v", svc.batchUpdateItems[0].SDKType)
	}

	// Reasoning config requires value and maps the response.
	if _, err := client.UpdateModelReasoningConfig(
		t.Context(), connect.NewRequest(&modelv1.UpdateModelReasoningConfigRequest{
			Id: "gpt-5", ProviderId: "openai",
		})); err == nil {
		t.Fatal("missing value should be rejected")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	value, _ := structpb.NewStruct(map[string]any{"reasoningEffort": "high"})
	updated, err := client.UpdateModelReasoningConfig(
		t.Context(), connect.NewRequest(&modelv1.UpdateModelReasoningConfigRequest{
			Id: "gpt-5", ProviderId: "openai", Value: value,
		}))
	if err != nil {
		t.Fatalf("UpdateModelReasoningConfig: %v", err)
	}
	if svc.reasoningValue["reasoningEffort"] != "high" ||
		updated.Msg.GetConfig().GetFields()["reasoningEffort"].GetStringValue() != "high" {
		t.Fatalf("reasoning config = %+v / %v", svc.reasoningValue, updated.Msg.GetConfig())
	}
	all, err := client.GetAllModelReasoningConfigs(
		t.Context(), connect.NewRequest(&modelv1.GetAllModelReasoningConfigsRequest{}))
	if err != nil {
		t.Fatalf("GetAllModelReasoningConfigs: %v", err)
	}
	if all.Msg.GetConfigs()["openai/gpt-5"].GetFields()["reasoningEffort"].GetStringValue() != "high" {
		t.Fatalf("all configs = %v", all.Msg.GetConfigs())
	}
}

func TestModelHandlerErrorMapping(t *testing.T) {
	svc := &fakeModelService{}
	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewModelHandler(svc).Mount(mux)
	}, mustBrowserActor(t, "user_a", ""))
	client := modelv1connect.NewModelServiceClient(newH2CClient(t), server.URL)

	cases := []struct {
		err  error
		code connect.Code
	}{
		{&app.ServiceError{Kind: app.ServiceErrorInvalidInput, Message: "bad"}, connect.CodeInvalidArgument},
		{&app.ServiceError{Kind: app.ServiceErrorNotFound, Message: "missing"}, connect.CodeNotFound},
		{&app.ServiceError{Kind: app.ServiceErrorConflict, Message: "dup"}, connect.CodeAlreadyExists},
		{&app.ServiceError{Kind: app.ServiceErrorForbidden, Message: "no"}, connect.CodePermissionDenied},
		{&app.ServiceError{Kind: app.ServiceErrorFailedPrecondition, Message: "pre"}, connect.CodeFailedPrecondition},
		{&app.ServiceError{Kind: app.ServiceErrorInternal, Message: "secret sql", Err: errors.New("sql: secret")}, connect.CodeInternal},
		{errors.New("raw sql error"), connect.CodeInternal},
	}
	for _, tc := range cases {
		svc.err = tc.err
		_, err := client.ListModels(t.Context(), connect.NewRequest(&modelv1.ListModelsRequest{}))
		connectErr := requireCode(t, err, tc.code)
		if tc.code == connect.CodeInternal && connectErr.Message() != "internal error" {
			t.Fatalf("internal error message leaked: %q", connectErr.Message())
		}
	}
}

func TestGenerationHandlerContractMapping(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	next := "next-cursor"
	svc := &fakeGenerationService{
		statusView: &app.GenerationStatusView{
			Status: "success",
			Generation: &app.GenerationView{
				ID: "gen_1", AsyncTaskID: strPtr("task-1"), Seed: int32Ptr(7),
				Asset:                map[string]any{"type": "image", "url": "u"},
				PreviousGenerationID: "gen_0",
				Task:                 app.GenerationTaskView{ID: "task-1", Status: "success"},
				CreatedAt:            now,
			},
			RequestedModelID: "routed-1",
		},
		batches: []app.GenerationBatchView{{
			ID: "gb_1", GenerationTopicID: "gt_1", Provider: "openai", Model: "gpt-image-1",
			Prompt: "cat", Config: map[string]any{"imageUrl": "files/x.png"},
			Creator: &store.GenerationCreator{ID: "user_a"},
			Generations: []app.GenerationView{{
				ID: "gen_1", Task: app.GenerationTaskView{ID: "task-1", Status: "success"},
				CreatedAt: now,
			}},
			RequestedModelID: "routed-1", CreatedAt: now,
		}},
		recentNext: &next,
		topics: []app.GenerationTopicView{{
			ID: "gt_1", UserID: "user_a", Title: strPtr("Topic"), CoverURL: strPtr("files/c.png"),
			Type: "image", Visibility: "public", CreatedAt: now, UpdatedAt: now,
		}},
		tasks: []store.AsyncTaskRecord{{
			ID: "task-1", Type: strPtr("image_generation"), Status: strPtr("success"),
			Metadata: map[string]any{"requestedModelId": "routed-1"}, CreatedAt: now,
			UpdatedAt: now, AccessedAt: now,
		}},
	}
	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewGenerationHandler(svc).Mount(mux)
	}, mustBrowserActor(t, "user_a", "ws_1"))
	client := modelv1connect.NewGenerationServiceClient(newH2CClient(t), server.URL)

	status, err := client.GetGenerationStatus(
		t.Context(), connect.NewRequest(&modelv1.GetGenerationStatusRequest{
			AsyncTaskId: "task-1", GenerationId: "gen_1",
		}))
	if err != nil {
		t.Fatalf("GetGenerationStatus: %v", err)
	}
	if status.Msg.GetStatus() != "success" || status.Msg.GetRequestedModelId() != "routed-1" ||
		status.Msg.GetGeneration().GetPreviousGenerationId() != "gen_0" {
		t.Fatalf("status = %+v", status.Msg)
	}

	recent, err := client.ListRecentGenerationBatches(
		t.Context(), connect.NewRequest(&modelv1.ListRecentGenerationBatchesRequest{
			Cursor: strPtr("cur"), Limit: int32Ptr(5), Type: strPtr("image"),
		}))
	if err != nil {
		t.Fatalf("ListRecentGenerationBatches: %v", err)
	}
	if svc.recentCur != "cur" || svc.recentLimit != 5 ||
		recent.Msg.GetNextCursor() != "next-cursor" {
		t.Fatalf("recent mapping = cur %q limit %d next %v", svc.recentCur, svc.recentLimit, recent.Msg.GetNextCursor())
	}
	if recent.Msg.GetItems()[0].GetRequestedModelId() != "routed-1" ||
		recent.Msg.GetItems()[0].GetCreator().GetId() != "user_a" {
		t.Fatalf("recent batch = %+v", recent.Msg.GetItems()[0])
	}

	// UpdateGenerationTopic: unset title leaves it; empty string clears it.
	if _, err := client.UpdateGenerationTopic(
		t.Context(), connect.NewRequest(&modelv1.UpdateGenerationTopicRequest{Id: "gt_1"})); err != nil {
		t.Fatalf("UpdateGenerationTopic unset: %v", err)
	}
	if svc.topicTitle.Set {
		t.Fatal("unset title should stay unset")
	}
	if _, err := client.UpdateGenerationTopic(
		t.Context(), connect.NewRequest(&modelv1.UpdateGenerationTopicRequest{
			Id: "gt_1", Title: strPtr(""),
		})); err != nil {
		t.Fatalf("UpdateGenerationTopic clear: %v", err)
	}
	if !svc.topicTitle.Set || svc.topicTitle.Value != nil {
		t.Fatalf("empty title should clear: %+v", svc.topicTitle)
	}

	if _, err := client.SetGenerationTopicVisibility(
		t.Context(), connect.NewRequest(&modelv1.SetGenerationTopicVisibilityRequest{
			Id: "gt_1", Visibility: "public",
		})); err != nil {
		t.Fatalf("SetGenerationTopicVisibility: %v", err)
	}
	if svc.visibility != "public" {
		t.Fatalf("visibility = %q", svc.visibility)
	}

	tasks, err := client.ListAsyncTasksByType(
		t.Context(), connect.NewRequest(&modelv1.ListAsyncTasksByTypeRequest{Type: "image_generation"}))
	if err != nil {
		t.Fatalf("ListAsyncTasksByType: %v", err)
	}
	if len(tasks.Msg.GetTasks()) != 1 || tasks.Msg.GetTasks()[0].GetId() != "task-1" {
		t.Fatalf("tasks = %+v", tasks.Msg.GetTasks())
	}
}

func TestUsageHandlerContractMapping(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	tokens := int64(15)
	credits := 2.0
	tps := 10.0
	svc := &fakeUsageService{
		records: []core.UsageRecord{{
			ID: "m1", UserID: "user_a", Provider: strPtr("openai"), Model: strPtr("gpt-5"),
			Type: "chat", Spend: 0.01, Credits: &credits,
			TotalInputTokens: int64Ptr(10), TotalOutputTokens: int64Ptr(5), TotalTokens: &tokens,
			TPS: &tps, TTFT: &tps, CreatedAt: now, UpdatedAt: now,
		}},
		logs: []core.UsageLog{{
			Date: now.UnixMilli(), Day: "2026-05-01", TotalRequests: 1,
			TotalSpend: 0.01, TotalTokens: 15,
			Records: []core.UsageRecord{{ID: "m1", UserID: "user_a", Type: "chat", CreatedAt: now, UpdatedAt: now}},
		}},
	}
	server := startBusinessServer(t, func(mux *http.ServeMux) {
		api.NewUsageHandler(svc).Mount(mux)
	}, mustBrowserActor(t, "user_a", "ws_1"))
	client := modelv1connect.NewUsageServiceClient(newH2CClient(t), server.URL)

	records, err := client.FindUsageRecordsByDateRange(
		t.Context(), connect.NewRequest(&modelv1.FindUsageRecordsByDateRangeRequest{
			StartAt: "2026-05-01", EndAt: "2026-05-31", AgentId: strPtr("agent_1"),
		}))
	if err != nil {
		t.Fatalf("FindUsageRecordsByDateRange: %v", err)
	}
	if svc.startAt != "2026-05-01" || svc.agentID != "agent_1" {
		t.Fatalf("args = %q %q", svc.startAt, svc.agentID)
	}
	record := records.Msg.GetRecords()[0]
	if record.GetSpend() != 0.01 || record.GetTotalTokens() != 15 || record.GetProvider() != "openai" {
		t.Fatalf("record = %+v", record)
	}

	logs, err := client.FindAndGroupByDay(
		t.Context(), connect.NewRequest(&modelv1.FindAndGroupByDayRequest{Month: strPtr("2026-05")}))
	if err != nil {
		t.Fatalf("FindAndGroupByDay: %v", err)
	}
	if svc.month != "2026-05" || logs.Msg.GetLogs()[0].GetDay() != "2026-05-01" ||
		logs.Msg.GetLogs()[0].GetTotalRequests() != 1 {
		t.Fatalf("logs = %+v", logs.Msg.GetLogs())
	}
}

func int64Ptr(value int64) *int64 { return &value }
