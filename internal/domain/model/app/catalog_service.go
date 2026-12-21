package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

// Actor is the verified caller identity consumed by the model business
// services. It is built exclusively from kernel.ActorContext by the API layer.
type Actor struct {
	UserID      string
	WorkspaceID string
}

// Scope returns the store scope bound to this actor.
func (a Actor) Scope() store.Scope {
	return store.NewScope(a.UserID, a.WorkspaceID)
}

// ProviderView is a provider row plus its decrypted key vaults. Redacted is
// true when the caller is a restricted API key and key vaults were withheld.
type ProviderView struct {
	Record    store.ProviderRecord
	KeyVaults map[string]any
	Redacted  bool
}

// ModelFilter mirrors ListModelsRequest bounds.
type ModelFilter struct {
	ProviderID string
	Enabled    *bool
	Type       string
	Limit      *int32
	Offset     *int32
}

// ProviderCreateParams is the app-level create input.
type ProviderCreateParams struct {
	ID          string
	Name        string
	Description *string
	Logo        *string
	Source      string
	Settings    map[string]any
	Config      map[string]any
	KeyVaults   map[string]any
}

// ProviderUpdateParams is the app-level profile update input.
type ProviderUpdateParams struct {
	ID          string
	Name        string
	Description store.Optional[*string]
	Logo        store.Optional[*string]
	Settings    store.Optional[map[string]any]
	Config      store.Optional[map[string]any]
}

// ProviderConfigParams is the app-level config merge input.
type ProviderConfigParams struct {
	ID            string
	CheckModel    store.Optional[*string]
	Config        store.Optional[map[string]any]
	FetchOnClient store.Optional[bool]
	KeyVaults     map[string]any
	KeyVaultsSet  bool
}

// ProviderOrderItem is one provider ordering write.
type ProviderOrderItem struct {
	ID   string
	Sort int32
}

// ModelCreateParams is the app-level model create input.
type ModelCreateParams struct {
	ID                  string
	ProviderID          string
	DisplayName         *string
	Description         *string
	Organization        *string
	Type                *string
	ReleasedAt          *string
	ContextWindowTokens *int32
	Abilities           map[string]any
	Parameters          map[string]any
	Pricing             map[string]any
	Config              map[string]any
	Settings            map[string]any
}

// ModelUpdateParams is the app-level model update input.
type ModelUpdateParams struct {
	ID                  string
	ProviderID          string
	DisplayName         store.Optional[*string]
	Description         store.Optional[*string]
	Organization        store.Optional[*string]
	Type                store.Optional[*string]
	ReleasedAt          store.Optional[*string]
	ContextWindowTokens store.Optional[*int32]
	Abilities           store.Optional[map[string]any]
	Parameters          store.Optional[map[string]any]
	Pricing             store.Optional[map[string]any]
	Config              store.Optional[map[string]any]
	Settings            store.Optional[map[string]any]
}

// ModelToggleParams toggles one model.
type ModelToggleParams struct {
	ID         string
	ProviderID string
	Enabled    bool
	Source     *string
	Type       *string
}

// ModelBatchItem is one batch-update model input.
type ModelBatchItem struct {
	ID                  string
	DisplayName         *string
	Description         *string
	Organization        *string
	Enabled             *bool
	Type                *string
	Sort                *int32
	Source              *string
	ReleasedAt          *string
	ContextWindowTokens *int32
	Abilities           store.Optional[map[string]any]
	Parameters          store.Optional[map[string]any]
	Pricing             store.Optional[map[string]any]
	Config              store.Optional[map[string]any]
	Settings            store.Optional[map[string]any]
	SDKType             *string
}

// ModelOrderItem is one model ordering write.
type ModelOrderItem struct {
	ID   string
	Sort int32
	Type *string
}

// CatalogOption customizes CatalogService.
type CatalogOption func(*CatalogService)

// WithCatalogClock injects a deterministic clock.
func WithCatalogClock(now func() time.Time) CatalogOption {
	return func(s *CatalogService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithCatalogGateKeeper injects the KeyVaults cipher used to encrypt/decrypt
// provider credentials.
func WithCatalogGateKeeper(gateKeeper *crypto.KeyVaultsGateKeeper) CatalogOption {
	return func(s *CatalogService) { s.gateKeeper = gateKeeper }
}

// WithCatalogLogger injects a logger for decryption diagnostics.
func WithCatalogLogger(logger *slog.Logger) CatalogOption {
	return func(s *CatalogService) { s.logger = logger }
}

// CatalogService implements the provider/model catalog and user provider
// configuration business API over the frozen ai_providers / ai_models schema.
type CatalogService struct {
	db         *sql.DB
	now        func() time.Time
	gateKeeper *crypto.KeyVaultsGateKeeper
	registry   *providers.Registry
	logger     *slog.Logger
}

// NewCatalogService builds the catalog service over db.
func NewCatalogService(db *sql.DB, opts ...CatalogOption) *CatalogService {
	service := &CatalogService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	if registry, err := providers.Load(); err == nil {
		service.registry = registry
	} else if service.logger != nil {
		service.logger.Warn("model provider manifest registry unavailable", "error", err)
	}
	return service
}

func (s *CatalogService) providerStore(actor Actor) *store.ProviderStore {
	return store.NewProviderStore(s.db, actor.Scope(), store.WithClock(s.now))
}

func (s *CatalogService) modelStore(actor Actor) *store.ModelStore {
	return store.NewModelStore(s.db, actor.Scope(), store.WithClock(s.now))
}

func (s *CatalogService) isBuiltinProvider(id string) bool {
	if s.registry == nil {
		return false
	}
	_, ok := s.registry.Get(id)
	return ok
}

func (s *CatalogService) providerSource(id string) string {
	return core.ProviderSourceFor(id, s.isBuiltinProvider(id))
}

func (s *CatalogService) encryptKeyVaults(keyVaults map[string]any) (*string, error) {
	if keyVaults == nil {
		return nil, nil
	}
	cleaned := core.OmitNullKeyVaultValues(keyVaults)
	if err := core.ValidateKeyVaults(cleaned); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if s.gateKeeper == nil {
		return nil, failedPreconditionError("key vaults encryption is not configured")
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return nil, internalServiceError(err)
	}
	encrypted, err := s.gateKeeper.Encrypt(string(encoded))
	if err != nil {
		return nil, internalServiceError(err)
	}
	return &encrypted, nil
}

func (s *CatalogService) decryptKeyVaults(record *store.ProviderRecord, actor Actor) map[string]any {
	if record == nil || record.KeyVaults == nil || *record.KeyVaults == "" {
		return map[string]any{}
	}
	if s.gateKeeper == nil {
		return map[string]any{}
	}
	vaults, err := s.gateKeeper.DecryptUserKeyVaults(*record.KeyVaults, actor.UserID, s.logger)
	if err != nil {
		return map[string]any{}
	}
	if vaults == nil {
		return map[string]any{}
	}
	return vaults
}

func (s *CatalogService) providerView(
	record *store.ProviderRecord,
	actor Actor,
	includeKeyVaults bool,
) *ProviderView {
	if record == nil {
		return nil
	}
	view := &ProviderView{Record: *record}
	if includeKeyVaults {
		view.KeyVaults = s.decryptKeyVaults(record, actor)
	} else {
		view.Redacted = true
	}
	return view
}

// ListProviders returns the caller-scoped provider list projection.
func (s *CatalogService) ListProviders(
	ctx context.Context,
	actor Actor,
) ([]store.ProviderListItem, error) {
	items, err := s.providerStore(actor).List(ctx)
	if err != nil {
		return nil, mapStoreError("list providers", err)
	}
	return items, nil
}

// GetProvider returns one provider, auto-initializing a builtin provider row
// when absent (baseline getAiProviderById).
func (s *CatalogService) GetProvider(
	ctx context.Context,
	actor Actor,
	id string,
	includeKeyVaults bool,
) (*ProviderView, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError("id is required")
	}
	providersStore := s.providerStore(actor)
	record, err := providersStore.Get(ctx, id)
	if err != nil {
		return nil, mapStoreError("get provider", err)
	}
	if record == nil && s.isBuiltinProvider(id) {
		record, err = providersStore.Ensure(ctx, id, core.ProviderSourceBuiltin)
		if err != nil {
			return nil, mapStoreError("ensure builtin provider", err)
		}
	}
	if record == nil {
		return nil, notFoundError("Provider not found")
	}
	return s.providerView(record, actor, includeKeyVaults), nil
}

// CreateProvider creates one provider row in the caller scope.
func (s *CatalogService) CreateProvider(
	ctx context.Context,
	actor Actor,
	params ProviderCreateParams,
) (*ProviderView, error) {
	if err := core.ValidateProviderID(params.ID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	source := strings.TrimSpace(params.Source)
	if source == "" {
		source = s.providerSource(params.ID)
	}
	if source != core.ProviderSourceBuiltin && source != core.ProviderSourceCustom {
		return nil, invalidInputError("source must be builtin or custom")
	}
	encrypted, err := s.encryptKeyVaults(params.KeyVaults)
	if err != nil {
		return nil, err
	}
	record, err := s.providerStore(actor).Create(ctx, store.ProviderCreateInput{
		ID:          params.ID,
		Name:        params.Name,
		Description: params.Description,
		Logo:        params.Logo,
		Source:      source,
		KeyVaults:   encrypted,
		Settings:    params.Settings,
		Config:      params.Config,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, conflictError(fmt.Sprintf("Provider %q already exists", params.ID))
		}
		return nil, mapStoreError("create provider", err)
	}
	return s.providerView(record, actor, true), nil
}

// UpdateProvider patches the editable provider profile.
func (s *CatalogService) UpdateProvider(
	ctx context.Context,
	actor Actor,
	params ProviderUpdateParams,
) (*ProviderView, error) {
	if err := core.ValidateProviderID(params.ID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	record, err := s.providerStore(actor).Update(ctx, store.ProviderUpdateInput{
		ID:          params.ID,
		Name:        params.Name,
		Description: params.Description,
		Logo:        params.Logo,
		Settings:    params.Settings,
		Config:      params.Config,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFoundError("Provider not found")
		}
		return nil, mapStoreError("update provider", err)
	}
	return s.providerView(record, actor, true), nil
}

// UpdateProviderConfig merges key vaults/config and upserts the provider row.
func (s *CatalogService) UpdateProviderConfig(
	ctx context.Context,
	actor Actor,
	params ProviderConfigParams,
) (*ProviderView, error) {
	if err := core.ValidateProviderID(params.ID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	providersStore := s.providerStore(actor)
	existing, err := providersStore.Get(ctx, params.ID)
	if err != nil {
		return nil, mapStoreError("get provider for config", err)
	}
	mergedVaults := map[string]any{}
	if existing != nil {
		for key, value := range s.decryptKeyVaults(existing, actor) {
			mergedVaults[key] = value
		}
	}
	if params.KeyVaultsSet {
		for key, value := range params.KeyVaults {
			mergedVaults[key] = value
		}
	}
	encrypted, err := s.encryptKeyVaults(mergedVaults)
	if err != nil {
		return nil, err
	}
	record, err := providersStore.UpsertConfig(ctx, store.ProviderConfigInput{
		ID:            params.ID,
		Source:        s.providerSource(params.ID),
		CheckModel:    params.CheckModel,
		Config:        params.Config,
		FetchOnClient: params.FetchOnClient,
		KeyVaults:     encrypted,
	})
	if err != nil {
		return nil, mapStoreError("update provider config", err)
	}
	return s.providerView(record, actor, true), nil
}

// DeleteProvider deletes the provider and its models in the caller scope.
func (s *CatalogService) DeleteProvider(ctx context.Context, actor Actor, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError("id is required")
	}
	if err := s.providerStore(actor).Delete(ctx, id); err != nil {
		return mapStoreError("delete provider", err)
	}
	return nil
}

// ToggleProviderEnabled enables or disables one provider.
func (s *CatalogService) ToggleProviderEnabled(
	ctx context.Context,
	actor Actor,
	id string,
	enabled bool,
) (*ProviderView, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError("id is required")
	}
	if core.IsOfficialProvider(id) && !enabled {
		return nil, failedPreconditionError("The official provider cannot be disabled.")
	}
	record, err := s.providerStore(actor).ToggleEnabled(ctx, id, enabled, s.providerSource(id))
	if err != nil {
		return nil, mapStoreError("toggle provider", err)
	}
	return s.providerView(record, actor, true), nil
}

// UpdateProviderOrder persists provider sort positions.
func (s *CatalogService) UpdateProviderOrder(
	ctx context.Context,
	actor Actor,
	items []ProviderOrderItem,
) error {
	inputs := make([]store.ProviderSortInput, 0, len(items))
	for _, item := range items {
		if err := core.ValidateProviderID(item.ID); err != nil {
			return invalidInputError(err.Error())
		}
		inputs = append(inputs, store.ProviderSortInput{
			ID:     item.ID,
			Sort:   item.Sort,
			Source: s.providerSource(item.ID),
		})
	}
	if err := s.providerStore(actor).UpdateOrder(ctx, inputs); err != nil {
		return mapStoreError("update provider order", err)
	}
	return nil
}

// ListModels returns caller-scoped model rows.
func (s *CatalogService) ListModels(
	ctx context.Context,
	actor Actor,
	filter ModelFilter,
) ([]store.ModelRecord, error) {
	if filter.Limit != nil && (*filter.Limit < 1 || *filter.Limit > 200) {
		return nil, invalidInputError("limit must be between 1 and 200")
	}
	if filter.Offset != nil && *filter.Offset < 0 {
		return nil, invalidInputError("offset must be greater than or equal to 0")
	}
	if filter.Type != "" && !core.IsValidModelType(filter.Type) {
		return nil, invalidInputError("type is not a valid model type")
	}
	records, err := s.modelStore(actor).List(ctx, store.ModelFilter{
		ProviderID: filter.ProviderID,
		Enabled:    filter.Enabled,
		Type:       filter.Type,
		Limit:      filter.Limit,
		Offset:     filter.Offset,
	})
	if err != nil {
		return nil, mapStoreError("list models", err)
	}
	return records, nil
}

// GetModel returns one model by id.
func (s *CatalogService) GetModel(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.ModelRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError("id is required")
	}
	record, err := s.modelStore(actor).Get(ctx, id)
	if err != nil {
		return nil, mapStoreError("get model", err)
	}
	if record == nil {
		return nil, notFoundError("Model not found")
	}
	return record, nil
}

// CreateModel creates a custom model, promoting a preference-only shell when
// one exists (baseline createAiModel).
func (s *CatalogService) CreateModel(
	ctx context.Context,
	actor Actor,
	params ModelCreateParams,
) (*store.ModelRecord, error) {
	if err := core.ValidateModelID(params.ID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if err := core.ValidateProviderID(params.ProviderID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if params.Type != nil {
		normalized := core.NormalizeModelType(*params.Type)
		if !core.IsValidModelType(normalized) {
			return nil, invalidInputError("type is not a valid model type")
		}
		params.Type = &normalized
	}
	modelsStore := s.modelStore(actor)
	existing, err := modelsStore.FindByIDAndProvider(ctx, params.ID, params.ProviderID)
	if err != nil {
		return nil, mapStoreError("find model for create", err)
	}
	if existing != nil {
		if !core.IsPreferenceOnlyModel(core.PreferenceOnlyFields{
			Source:              existing.Source,
			Enabled:             existing.Enabled,
			DisplayName:         existing.DisplayName,
			ContextWindowTokens: existing.ContextWindowTokens,
			ReleasedAt:          existing.ReleasedAt,
		}) {
			return nil, conflictError(fmt.Sprintf("Model %q already exists", params.ID))
		}
		enabled := true
		source := core.ModelSourceCustom
		update := store.ModelUpdateInput{
			ID:         params.ID,
			ProviderID: params.ProviderID,
			Source:     store.Some(&source),
			Enabled:    store.Some(enabled),
		}
		if params.DisplayName != nil {
			update.DisplayName = store.Some(params.DisplayName)
		}
		if params.Description != nil {
			update.Description = store.Some(params.Description)
		}
		if params.Organization != nil {
			update.Organization = store.Some(params.Organization)
		}
		if params.Type != nil {
			update.Type = store.Some(params.Type)
		}
		if params.ReleasedAt != nil {
			update.ReleasedAt = store.Some(params.ReleasedAt)
		}
		if params.ContextWindowTokens != nil {
			update.ContextWindowTokens = store.Some(params.ContextWindowTokens)
		}
		if params.Abilities != nil {
			update.Abilities = store.Some(params.Abilities)
		}
		if params.Parameters != nil {
			update.Parameters = store.Some(params.Parameters)
		}
		if params.Pricing != nil {
			update.Pricing = store.Some(params.Pricing)
		}
		if params.Config != nil {
			update.Config = store.Some(params.Config)
		}
		if params.Settings != nil {
			update.Settings = store.Some(params.Settings)
		}
		record, updateErr := modelsStore.Upsert(ctx, update)
		if updateErr != nil {
			return nil, mapStoreError("promote preference model", updateErr)
		}
		return record, nil
	}
	record, err := modelsStore.Create(ctx, store.ModelCreateInput{
		ID:                  params.ID,
		ProviderID:          params.ProviderID,
		DisplayName:         params.DisplayName,
		Description:         params.Description,
		Organization:        params.Organization,
		Type:                params.Type,
		ReleasedAt:          params.ReleasedAt,
		ContextWindowTokens: params.ContextWindowTokens,
		Abilities:           params.Abilities,
		Parameters:          params.Parameters,
		Pricing:             params.Pricing,
		Config:              params.Config,
		Settings:            params.Settings,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, conflictError(fmt.Sprintf("Model %q already exists", params.ID))
		}
		return nil, mapStoreError("create model", err)
	}
	return record, nil
}

// UpdateModel updates (or upserts) one model row.
func (s *CatalogService) UpdateModel(
	ctx context.Context,
	actor Actor,
	params ModelUpdateParams,
) (*store.ModelRecord, error) {
	if err := core.ValidateModelID(params.ID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if err := core.ValidateProviderID(params.ProviderID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if params.Type.Set && params.Type.Value != nil {
		normalized := core.NormalizeModelType(*params.Type.Value)
		if !core.IsValidModelType(normalized) {
			return nil, invalidInputError("type is not a valid model type")
		}
		params.Type = store.Some(&normalized)
	}
	record, err := s.modelStore(actor).Upsert(ctx, store.ModelUpdateInput{
		ID:                  params.ID,
		ProviderID:          params.ProviderID,
		DisplayName:         params.DisplayName,
		Description:         params.Description,
		Organization:        params.Organization,
		Type:                params.Type,
		ReleasedAt:          params.ReleasedAt,
		ContextWindowTokens: params.ContextWindowTokens,
		Abilities:           params.Abilities,
		Parameters:          params.Parameters,
		Pricing:             params.Pricing,
		Config:              params.Config,
		Settings:            params.Settings,
	})
	if err != nil {
		return nil, mapStoreError("update model", err)
	}
	return record, nil
}

// DeleteModel removes one model row.
func (s *CatalogService) DeleteModel(
	ctx context.Context,
	actor Actor,
	id, providerID string,
) error {
	if err := core.ValidateModelID(id); err != nil {
		return invalidInputError(err.Error())
	}
	if err := core.ValidateProviderID(providerID); err != nil {
		return invalidInputError(err.Error())
	}
	if err := s.modelStore(actor).Delete(ctx, id, providerID); err != nil {
		return mapStoreError("delete model", err)
	}
	return nil
}

// ToggleModelEnabled toggles one model row.
func (s *CatalogService) ToggleModelEnabled(
	ctx context.Context,
	actor Actor,
	params ModelToggleParams,
) (*store.ModelRecord, error) {
	if err := core.ValidateModelID(params.ID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if err := core.ValidateProviderID(params.ProviderID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if params.Type != nil {
		normalized := core.NormalizeModelType(*params.Type)
		if !core.IsValidModelType(normalized) {
			return nil, invalidInputError("type is not a valid model type")
		}
		params.Type = &normalized
	}
	if params.Source != nil && !core.IsValidModelSource(*params.Source) {
		return nil, invalidInputError("source must be builtin, custom, or remote")
	}
	record, err := s.modelStore(actor).ToggleEnabled(ctx, store.ModelToggleInput{
		ID:         params.ID,
		ProviderID: params.ProviderID,
		Enabled:    params.Enabled,
		Source:     params.Source,
		Type:       params.Type,
	})
	if err != nil {
		return nil, mapStoreError("toggle model", err)
	}
	return record, nil
}

// BatchToggleModels toggles many models of one provider.
func (s *CatalogService) BatchToggleModels(
	ctx context.Context,
	actor Actor,
	providerID string,
	models []string,
	enabled bool,
) error {
	if err := core.ValidateProviderID(providerID); err != nil {
		return invalidInputError(err.Error())
	}
	if err := s.modelStore(actor).BatchToggle(ctx, providerID, models, enabled); err != nil {
		return mapStoreError("batch toggle models", err)
	}
	return nil
}

// BatchUpdateModels applies the baseline dedupe, settings migration, and
// builtin-protection rules before upserting.
func (s *CatalogService) BatchUpdateModels(
	ctx context.Context,
	actor Actor,
	providerID string,
	items []ModelBatchItem,
) ([]store.ModelRecord, error) {
	if err := core.ValidateProviderID(providerID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	deduped := dedupeBatchModels(items)
	inputs := make([]store.ModelBatchInput, 0, len(deduped))
	cardDeclaresEffort := providerID == core.BrandingProvider
	for _, item := range deduped {
		if err := core.ValidateModelID(item.ID); err != nil {
			return nil, invalidInputError(err.Error())
		}
		if item.Type != nil {
			normalized := core.NormalizeModelType(*item.Type)
			if !core.IsValidModelType(normalized) {
				return nil, invalidInputError("type is not a valid model type")
			}
			item.Type = &normalized
		}
		if item.Source != nil && !core.IsValidModelSource(*item.Source) {
			return nil, invalidInputError("source must be builtin, custom, or remote")
		}
		if item.Settings.Set {
			if migrated := core.MigrateModelSettings(item.Settings.Value, cardDeclaresEffort); migrated != nil {
				item.Settings = store.Some(migrated)
			}
		}
		inputs = append(inputs, store.ModelBatchInput{
			ID:                  item.ID,
			DisplayName:         item.DisplayName,
			Description:         item.Description,
			Organization:        item.Organization,
			Enabled:             item.Enabled,
			Type:                item.Type,
			Sort:                item.Sort,
			Source:              item.Source,
			ReleasedAt:          item.ReleasedAt,
			ContextWindowTokens: item.ContextWindowTokens,
			Abilities:           item.Abilities,
			Parameters:          item.Parameters,
			Pricing:             item.Pricing,
			Config:              item.Config,
			Settings:            item.Settings,
			SDKType:             item.SDKType,
		})
	}
	records, err := s.modelStore(actor).BatchUpdate(ctx, providerID, inputs)
	if err != nil {
		return nil, mapStoreError("batch update models", err)
	}
	return records, nil
}

func dedupeBatchModels(items []ModelBatchItem) []ModelBatchItem {
	sourceIDs := make(map[string]struct{}, len(items))
	for _, item := range items {
		sourceIDs[item.ID] = struct{}{}
	}
	order := make([]string, 0, len(items))
	unique := make(map[string]ModelBatchItem, len(items))
	for _, item := range items {
		if _, exists := unique[item.ID]; !exists {
			unique[item.ID] = item
			order = append(order, item.ID)
			continue
		}
		if sourceID, ok := core.GetAutoGeneratedModelSourceID(item.ID); ok {
			if _, hasSource := sourceIDs[sourceID]; hasSource {
				unique[item.ID] = item
			}
		}
	}
	out := make([]ModelBatchItem, 0, len(order))
	for _, id := range order {
		out = append(out, unique[id])
	}
	return out
}

// ClearModelsByProvider deletes every model of one provider.
func (s *CatalogService) ClearModelsByProvider(
	ctx context.Context,
	actor Actor,
	providerID string,
) error {
	if err := core.ValidateProviderID(providerID); err != nil {
		return invalidInputError(err.Error())
	}
	if err := s.modelStore(actor).ClearByProvider(ctx, providerID); err != nil {
		return mapStoreError("clear models by provider", err)
	}
	return nil
}

// ClearRemoteModels removes remote models, demoting preference-only shells.
func (s *CatalogService) ClearRemoteModels(
	ctx context.Context,
	actor Actor,
	providerID string,
) error {
	if err := core.ValidateProviderID(providerID); err != nil {
		return invalidInputError(err.Error())
	}
	if err := s.modelStore(actor).ClearRemote(ctx, providerID); err != nil {
		return mapStoreError("clear remote models", err)
	}
	return nil
}

// UpdateModelOrder persists model sort positions within one provider.
func (s *CatalogService) UpdateModelOrder(
	ctx context.Context,
	actor Actor,
	providerID string,
	items []ModelOrderItem,
) error {
	if err := core.ValidateProviderID(providerID); err != nil {
		return invalidInputError(err.Error())
	}
	inputs := make([]store.ModelSortInput, 0, len(items))
	for _, item := range items {
		if err := core.ValidateModelID(item.ID); err != nil {
			return invalidInputError(err.Error())
		}
		if item.Type != nil {
			normalized := core.NormalizeModelType(*item.Type)
			if !core.IsValidModelType(normalized) {
				return invalidInputError("type is not a valid model type")
			}
			item.Type = &normalized
		}
		inputs = append(inputs, store.ModelSortInput{ID: item.ID, Sort: item.Sort, Type: item.Type})
	}
	if err := s.modelStore(actor).UpdateOrder(ctx, providerID, inputs); err != nil {
		return mapStoreError("update model order", err)
	}
	return nil
}

// GetModelReasoningConfig returns the personal reasoning default for one model
// instance.
func (s *CatalogService) GetModelReasoningConfig(
	ctx context.Context,
	actor Actor,
	id, providerID string,
) (map[string]any, error) {
	if err := core.ValidateModelID(id); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if err := core.ValidateProviderID(providerID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	config, err := s.modelStore(actor).GetReasoningConfig(ctx, id, providerID)
	if err != nil {
		return nil, mapStoreError("get model reasoning config", err)
	}
	return config, nil
}

// UpdateModelReasoningConfig translates legacy effort keys and merges the
// personal reasoning default.
func (s *CatalogService) UpdateModelReasoningConfig(
	ctx context.Context,
	actor Actor,
	id, providerID string,
	value map[string]any,
) (map[string]any, error) {
	if err := core.ValidateModelID(id); err != nil {
		return nil, invalidInputError(err.Error())
	}
	if err := core.ValidateProviderID(providerID); err != nil {
		return nil, invalidInputError(err.Error())
	}
	translated := core.TranslateLegacyReasoningConfig(value, id, providerID)
	filtered, err := filterReasoningConfig(translated)
	if err != nil {
		return nil, err
	}
	_, hasEffort := filtered["reasoningEffort"]
	record, err := s.modelStore(actor).UpdateReasoningConfig(
		ctx, id, providerID, filtered, core.LegacyReasoningEffortKeys, hasEffort)
	if err != nil {
		return nil, mapStoreError("update model reasoning config", err)
	}
	if record.Config == nil {
		return map[string]any{}, nil
	}
	chatConfig, _ := record.Config["chatConfig"].(map[string]any)
	if chatConfig == nil {
		return map[string]any{}, nil
	}
	return chatConfig, nil
}

// GetAllModelReasoningConfigs returns every saved personal reasoning default.
func (s *CatalogService) GetAllModelReasoningConfigs(
	ctx context.Context,
	actor Actor,
) (map[string]map[string]any, error) {
	configs, err := s.modelStore(actor).GetAllReasoningConfigs(ctx)
	if err != nil {
		return nil, mapStoreError("get all model reasoning configs", err)
	}
	return configs, nil
}

func filterReasoningConfig(input map[string]any) (map[string]any, error) {
	out := make(map[string]any)
	if input == nil {
		return out, nil
	}
	if raw, ok := input["reasoningEffort"]; ok && raw != nil {
		level, isString := raw.(string)
		if !isString {
			return nil, invalidInputError("reasoningEffort must be a string")
		}
		valid := false
		for _, allowed := range core.ReasoningEffortLevels {
			if level == allowed {
				valid = true
				break
			}
		}
		if !valid {
			return nil, invalidInputError("reasoningEffort is not a supported level")
		}
		out["reasoningEffort"] = level
	}
	if raw, ok := input["reasoningMode"]; ok && raw != nil {
		mode, isString := raw.(string)
		if !isString || (mode != "standard" && mode != "pro") {
			return nil, invalidInputError("reasoningMode must be standard or pro")
		}
		out["reasoningMode"] = mode
	}
	return out, nil
}

func mapStoreError(operation string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrInvalidInput):
		message := strings.TrimPrefix(err.Error(), store.ErrInvalidInput.Error())
		message = strings.TrimPrefix(message, ": ")
		if message == "" {
			message = "invalid input"
		}
		return invalidInputError(message)
	case errors.Is(err, store.ErrNotFound):
		return notFoundError("record not found")
	case errors.Is(err, store.ErrConflict):
		return conflictError("record already exists")
	case errors.Is(err, store.ErrScopeRequired):
		return invalidInputError("user scope is required")
	default:
		return internalServiceError(fmt.Errorf("%s: %w", operation, err))
	}
}
