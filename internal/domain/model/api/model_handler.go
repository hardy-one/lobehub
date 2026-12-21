package api

import (
	"context"
	"net/http"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ModelHandler adapts ModelService to app.CatalogService. Actor and workspace
// come exclusively from the verified kernel.ActorContext.
type ModelHandler struct {
	service ModelService
}

var _ modelv1connect.ModelServiceHandler = (*ModelHandler)(nil)

// NewModelHandler builds a ModelService handler over service.
func NewModelHandler(service ModelService) *ModelHandler {
	return &ModelHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *ModelHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return modelv1connect.NewModelServiceHandler(h, opts...)
}

// Mount registers ModelService on mux at its generated path.
func (h *ModelHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ModelHandler) actor(ctx context.Context) (*actorPair, error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	raw, err := resolveBusinessActor(ctx)
	if err != nil {
		return nil, err
	}
	return &actorPair{raw: raw, app: toAppActor(raw)}, nil
}

type actorPair struct {
	raw *kernel.ActorContext
	app app.Actor
}

// ListProviders returns caller-scoped provider rows.
func (h *ModelHandler) ListProviders(
	ctx context.Context,
	req *connect.Request[modelv1.ListProvidersRequest],
) (*connect.Response[modelv1.ListProvidersResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.service.ListProviders(ctx, actor.app)
	if err != nil {
		return nil, mapAppError(err)
	}
	providers := make([]*modelv1.ProviderListItem, 0, len(items))
	for _, item := range items {
		providers = append(providers, mapProviderListItem(item))
	}
	return connect.NewResponse(&modelv1.ListProvidersResponse{Providers: providers}), nil
}

// GetProvider returns one provider, redacting key vaults for restricted keys.
func (h *ModelHandler) GetProvider(
	ctx context.Context,
	req *connect.Request[modelv1.GetProviderRequest],
) (*connect.Response[modelv1.GetProviderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	includeKeyVaults := actorMayReadKeyVaults(actor.raw)
	view, err := h.service.GetProvider(ctx, actor.app, req.Msg.GetId(), includeKeyVaults)
	if err != nil {
		return nil, mapAppError(err)
	}
	if !includeKeyVaults && view != nil {
		view = &app.ProviderView{Record: view.Record, Redacted: true}
	}
	provider, err := mapProviderView(view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.GetProviderResponse{Provider: provider}), nil
}

// CreateProvider creates one provider row.
func (h *ModelHandler) CreateProvider(
	ctx context.Context,
	req *connect.Request[modelv1.CreateProviderRequest],
) (*connect.Response[modelv1.CreateProviderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := app.ProviderCreateParams{
		ID:          msg.GetId(),
		Name:        msg.GetName(),
		Description: msg.Description,
		Logo:        msg.Logo,
		Source:      msg.GetSource(),
	}
	if msg.Settings != nil {
		params.Settings = msg.Settings.AsMap()
	}
	if msg.Config != nil {
		params.Config = msg.Config.AsMap()
	}
	if msg.KeyVaults != nil {
		params.KeyVaults = msg.KeyVaults.AsMap()
	}
	view, err := h.service.CreateProvider(ctx, actor.app, params)
	if err != nil {
		return nil, mapAppError(err)
	}
	if !actorMayReadKeyVaults(actor.raw) && view != nil {
		view = &app.ProviderView{Record: view.Record, Redacted: true}
	}
	provider, err := mapProviderView(view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.CreateProviderResponse{Provider: provider}), nil
}

// UpdateProvider patches the editable provider profile.
func (h *ModelHandler) UpdateProvider(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateProviderRequest],
) (*connect.Response[modelv1.UpdateProviderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := app.ProviderUpdateParams{
		ID:          msg.GetId(),
		Name:        msg.GetName(),
		Description: optionalNullableText(msg.Description),
		Logo:        optionalNullableText(msg.Logo),
	}
	if msg.Settings != nil {
		params.Settings = store.Some(msg.Settings.AsMap())
	}
	if msg.Config != nil {
		params.Config = store.Some(msg.Config.AsMap())
	}
	view, err := h.service.UpdateProvider(ctx, actor.app, params)
	if err != nil {
		return nil, mapAppError(err)
	}
	if !actorMayReadKeyVaults(actor.raw) && view != nil {
		view = &app.ProviderView{Record: view.Record, Redacted: true}
	}
	provider, err := mapProviderView(view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.UpdateProviderResponse{Provider: provider}), nil
}

// UpdateProviderConfig merges provider config/key vaults.
func (h *ModelHandler) UpdateProviderConfig(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateProviderConfigRequest],
) (*connect.Response[modelv1.UpdateProviderConfigResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := app.ProviderConfigParams{ID: msg.GetId()}
	if msg.CheckModel != nil {
		params.CheckModel = store.Some(msg.CheckModel)
	}
	if msg.Config != nil {
		params.Config = store.Some(msg.Config.AsMap())
	}
	if msg.FetchOnClient != nil {
		params.FetchOnClient = store.Some(msg.GetFetchOnClient())
	}
	if msg.KeyVaults != nil {
		params.KeyVaults = msg.KeyVaults.AsMap()
		params.KeyVaultsSet = true
	}
	view, err := h.service.UpdateProviderConfig(ctx, actor.app, params)
	if err != nil {
		return nil, mapAppError(err)
	}
	if !actorMayReadKeyVaults(actor.raw) && view != nil {
		view = &app.ProviderView{Record: view.Record, Redacted: true}
	}
	provider, err := mapProviderView(view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.UpdateProviderConfigResponse{Provider: provider}), nil
}

// DeleteProvider deletes one provider and its models.
func (h *ModelHandler) DeleteProvider(
	ctx context.Context,
	req *connect.Request[modelv1.DeleteProviderRequest],
) (*connect.Response[modelv1.DeleteProviderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteProvider(ctx, actor.app, req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.DeleteProviderResponse{}), nil
}

// ToggleProviderEnabled enables or disables one provider.
func (h *ModelHandler) ToggleProviderEnabled(
	ctx context.Context,
	req *connect.Request[modelv1.ToggleProviderEnabledRequest],
) (*connect.Response[modelv1.ToggleProviderEnabledResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	view, err := h.service.ToggleProviderEnabled(
		ctx, actor.app, req.Msg.GetId(), req.Msg.GetEnabled())
	if err != nil {
		return nil, mapAppError(err)
	}
	if !actorMayReadKeyVaults(actor.raw) && view != nil {
		view = &app.ProviderView{Record: view.Record, Redacted: true}
	}
	provider, err := mapProviderView(view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.ToggleProviderEnabledResponse{Provider: provider}), nil
}

// UpdateProviderOrder persists provider ordering.
func (h *ModelHandler) UpdateProviderOrder(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateProviderOrderRequest],
) (*connect.Response[modelv1.UpdateProviderOrderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.UpdateProviderOrder(
		ctx, actor.app, mapProviderSorts(req.Msg.GetSortMap())); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.UpdateProviderOrderResponse{}), nil
}

// ListModels returns caller-scoped model rows.
func (h *ModelHandler) ListModels(
	ctx context.Context,
	req *connect.Request[modelv1.ListModelsRequest],
) (*connect.Response[modelv1.ListModelsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	filter := app.ModelFilter{
		ProviderID: msg.GetProviderId(),
		Enabled:    msg.Enabled,
		Type:       msg.GetType(),
		Limit:      msg.Limit,
		Offset:     msg.Offset,
	}
	records, err := h.service.ListModels(ctx, actor.app, filter)
	if err != nil {
		return nil, mapAppError(err)
	}
	models := make([]*modelv1.Model, 0, len(records))
	for index := range records {
		mapped, mapErr := mapModelRecord(&records[index])
		if mapErr != nil {
			return nil, internalError()
		}
		models = append(models, mapped)
	}
	return connect.NewResponse(&modelv1.ListModelsResponse{Models: models}), nil
}

// GetModel returns one model by id.
func (h *ModelHandler) GetModel(
	ctx context.Context,
	req *connect.Request[modelv1.GetModelRequest],
) (*connect.Response[modelv1.GetModelResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.GetModel(ctx, actor.app, req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	model, err := mapModelRecord(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.GetModelResponse{Model: model}), nil
}

// CreateModel creates (or promotes) one model row.
func (h *ModelHandler) CreateModel(
	ctx context.Context,
	req *connect.Request[modelv1.CreateModelRequest],
) (*connect.Response[modelv1.CreateModelResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := app.ModelCreateParams{
		ID:                  msg.GetId(),
		ProviderID:          msg.GetProviderId(),
		DisplayName:         msg.DisplayName,
		Description:         msg.Description,
		Organization:        msg.Organization,
		Type:                msg.Type,
		ReleasedAt:          msg.ReleasedAt,
		ContextWindowTokens: msg.ContextWindowTokens,
	}
	if msg.Abilities != nil {
		params.Abilities = msg.Abilities.AsMap()
	}
	if msg.Parameters != nil {
		params.Parameters = msg.Parameters.AsMap()
	}
	if msg.Pricing != nil {
		params.Pricing = msg.Pricing.AsMap()
	}
	if msg.Config != nil {
		params.Config = msg.Config.AsMap()
	}
	if msg.Settings != nil {
		params.Settings = msg.Settings.AsMap()
	}
	record, err := h.service.CreateModel(ctx, actor.app, params)
	if err != nil {
		return nil, mapAppError(err)
	}
	model, err := mapModelRecord(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.CreateModelResponse{Id: record.ID, Model: model}), nil
}

// UpdateModel updates (or upserts) one model row.
func (h *ModelHandler) UpdateModel(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateModelRequest],
) (*connect.Response[modelv1.UpdateModelResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := app.ModelUpdateParams{
		ID:                  msg.GetId(),
		ProviderID:          msg.GetProviderId(),
		DisplayName:         optionalNullableText(msg.DisplayName),
		Description:         optionalNullableText(msg.Description),
		Organization:        optionalNullableText(msg.Organization),
		ReleasedAt:          store.None[*string](),
		ContextWindowTokens: store.None[*int32](),
	}
	if msg.Type != nil {
		params.Type = store.Some(msg.Type)
	}
	if msg.ReleasedAt != nil {
		params.ReleasedAt = store.Some(msg.ReleasedAt)
	}
	if msg.ContextWindowTokens != nil {
		params.ContextWindowTokens = store.Some(msg.ContextWindowTokens)
	}
	if msg.Abilities != nil {
		params.Abilities = store.Some(msg.Abilities.AsMap())
	}
	if msg.Parameters != nil {
		params.Parameters = store.Some(msg.Parameters.AsMap())
	}
	if msg.Pricing != nil {
		params.Pricing = store.Some(msg.Pricing.AsMap())
	}
	if msg.Config != nil {
		params.Config = store.Some(msg.Config.AsMap())
	}
	if msg.Settings != nil {
		params.Settings = store.Some(msg.Settings.AsMap())
	}
	record, err := h.service.UpdateModel(ctx, actor.app, params)
	if err != nil {
		return nil, mapAppError(err)
	}
	model, err := mapModelRecord(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.UpdateModelResponse{Model: model}), nil
}

// DeleteModel deletes one model row.
func (h *ModelHandler) DeleteModel(
	ctx context.Context,
	req *connect.Request[modelv1.DeleteModelRequest],
) (*connect.Response[modelv1.DeleteModelResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteModel(
		ctx, actor.app, req.Msg.GetId(), req.Msg.GetProviderId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.DeleteModelResponse{}), nil
}

// ToggleModelEnabled toggles one model.
func (h *ModelHandler) ToggleModelEnabled(
	ctx context.Context,
	req *connect.Request[modelv1.ToggleModelEnabledRequest],
) (*connect.Response[modelv1.ToggleModelEnabledResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	record, err := h.service.ToggleModelEnabled(ctx, actor.app, app.ModelToggleParams{
		ID:         msg.GetId(),
		ProviderID: msg.GetProviderId(),
		Enabled:    msg.GetEnabled(),
		Source:     msg.Source,
		Type:       msg.Type,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	model, err := mapModelRecord(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.ToggleModelEnabledResponse{Model: model}), nil
}

// BatchToggleModels toggles many models of one provider.
func (h *ModelHandler) BatchToggleModels(
	ctx context.Context,
	req *connect.Request[modelv1.BatchToggleModelsRequest],
) (*connect.Response[modelv1.BatchToggleModelsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := h.service.BatchToggleModels(
		ctx, actor.app, msg.GetProviderId(), msg.GetModels(), msg.GetEnabled()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.BatchToggleModelsResponse{}), nil
}

// BatchUpdateModels upserts many models of one provider.
func (h *ModelHandler) BatchUpdateModels(
	ctx context.Context,
	req *connect.Request[modelv1.BatchUpdateModelsRequest],
) (*connect.Response[modelv1.BatchUpdateModelsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items := make([]app.ModelBatchItem, 0, len(msg.GetModels()))
	for _, raw := range msg.GetModels() {
		item, mapErr := mapModelWrite(raw)
		if mapErr != nil {
			return nil, invalidArgument(mapErr.Error())
		}
		items = append(items, item)
	}
	records, err := h.service.BatchUpdateModels(ctx, actor.app, msg.GetProviderId(), items)
	if err != nil {
		return nil, mapAppError(err)
	}
	models := make([]*modelv1.Model, 0, len(records))
	for index := range records {
		mapped, mapErr := mapModelRecord(&records[index])
		if mapErr != nil {
			return nil, internalError()
		}
		models = append(models, mapped)
	}
	return connect.NewResponse(&modelv1.BatchUpdateModelsResponse{Models: models}), nil
}

// ClearModelsByProvider deletes every model of one provider.
func (h *ModelHandler) ClearModelsByProvider(
	ctx context.Context,
	req *connect.Request[modelv1.ClearModelsByProviderRequest],
) (*connect.Response[modelv1.ClearModelsByProviderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.ClearModelsByProvider(ctx, actor.app, req.Msg.GetProviderId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.ClearModelsByProviderResponse{}), nil
}

// ClearRemoteModels removes remote models of one provider.
func (h *ModelHandler) ClearRemoteModels(
	ctx context.Context,
	req *connect.Request[modelv1.ClearRemoteModelsRequest],
) (*connect.Response[modelv1.ClearRemoteModelsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.ClearRemoteModels(ctx, actor.app, req.Msg.GetProviderId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.ClearRemoteModelsResponse{}), nil
}

// UpdateModelOrder persists model ordering within one provider.
func (h *ModelHandler) UpdateModelOrder(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateModelOrderRequest],
) (*connect.Response[modelv1.UpdateModelOrderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.UpdateModelOrder(
		ctx, actor.app, req.Msg.GetProviderId(), mapModelSorts(req.Msg.GetSortMap())); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.UpdateModelOrderResponse{}), nil
}

// GetModelReasoningConfig returns the personal reasoning default.
func (h *ModelHandler) GetModelReasoningConfig(
	ctx context.Context,
	req *connect.Request[modelv1.GetModelReasoningConfigRequest],
) (*connect.Response[modelv1.GetModelReasoningConfigResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	config, err := h.service.GetModelReasoningConfig(
		ctx, actor.app, req.Msg.GetId(), req.Msg.GetProviderId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := mapJSONStruct(config)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.GetModelReasoningConfigResponse{Config: mapped}), nil
}

// UpdateModelReasoningConfig merges the personal reasoning default.
func (h *ModelHandler) UpdateModelReasoningConfig(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateModelReasoningConfigRequest],
) (*connect.Response[modelv1.UpdateModelReasoningConfigResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	config, err := h.service.UpdateModelReasoningConfig(
		ctx, actor.app, req.Msg.GetId(), req.Msg.GetProviderId(), req.Msg.Value.AsMap())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := mapJSONStruct(config)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.UpdateModelReasoningConfigResponse{Config: mapped}), nil
}

// GetAllModelReasoningConfigs returns every saved personal reasoning default.
func (h *ModelHandler) GetAllModelReasoningConfigs(
	ctx context.Context,
	req *connect.Request[modelv1.GetAllModelReasoningConfigsRequest],
) (*connect.Response[modelv1.GetAllModelReasoningConfigsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	configs, err := h.service.GetAllModelReasoningConfigs(ctx, actor.app)
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped := make(map[string]*structpb.Struct, len(configs))
	for key, value := range configs {
		encoded, mapErr := mapJSONStruct(value)
		if mapErr != nil {
			return nil, internalError()
		}
		mapped[key] = encoded
	}
	return connect.NewResponse(&modelv1.GetAllModelReasoningConfigsResponse{Configs: mapped}), nil
}
