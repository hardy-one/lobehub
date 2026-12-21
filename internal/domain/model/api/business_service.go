package api

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

// ModelService is the app-layer contract consumed by ModelHandler.
// *app.CatalogService is the production implementation.
type ModelService interface {
	ListProviders(ctx context.Context, actor app.Actor) ([]store.ProviderListItem, error)
	GetProvider(ctx context.Context, actor app.Actor, id string, includeKeyVaults bool) (*app.ProviderView, error)
	CreateProvider(ctx context.Context, actor app.Actor, params app.ProviderCreateParams) (*app.ProviderView, error)
	UpdateProvider(ctx context.Context, actor app.Actor, params app.ProviderUpdateParams) (*app.ProviderView, error)
	UpdateProviderConfig(ctx context.Context, actor app.Actor, params app.ProviderConfigParams) (*app.ProviderView, error)
	DeleteProvider(ctx context.Context, actor app.Actor, id string) error
	ToggleProviderEnabled(ctx context.Context, actor app.Actor, id string, enabled bool) (*app.ProviderView, error)
	UpdateProviderOrder(ctx context.Context, actor app.Actor, items []app.ProviderOrderItem) error
	ListModels(ctx context.Context, actor app.Actor, filter app.ModelFilter) ([]store.ModelRecord, error)
	GetModel(ctx context.Context, actor app.Actor, id string) (*store.ModelRecord, error)
	CreateModel(ctx context.Context, actor app.Actor, params app.ModelCreateParams) (*store.ModelRecord, error)
	UpdateModel(ctx context.Context, actor app.Actor, params app.ModelUpdateParams) (*store.ModelRecord, error)
	DeleteModel(ctx context.Context, actor app.Actor, id, providerID string) error
	ToggleModelEnabled(ctx context.Context, actor app.Actor, params app.ModelToggleParams) (*store.ModelRecord, error)
	BatchToggleModels(ctx context.Context, actor app.Actor, providerID string, models []string, enabled bool) error
	BatchUpdateModels(ctx context.Context, actor app.Actor, providerID string, items []app.ModelBatchItem) ([]store.ModelRecord, error)
	ClearModelsByProvider(ctx context.Context, actor app.Actor, providerID string) error
	ClearRemoteModels(ctx context.Context, actor app.Actor, providerID string) error
	UpdateModelOrder(ctx context.Context, actor app.Actor, providerID string, items []app.ModelOrderItem) error
	GetModelReasoningConfig(ctx context.Context, actor app.Actor, id, providerID string) (map[string]any, error)
	UpdateModelReasoningConfig(ctx context.Context, actor app.Actor, id, providerID string, value map[string]any) (map[string]any, error)
	GetAllModelReasoningConfigs(ctx context.Context, actor app.Actor) (map[string]map[string]any, error)
}

var _ ModelService = (*app.CatalogService)(nil)

// GenerationService is the app-layer contract consumed by GenerationHandler.
// *app.GenerationService is the production implementation.
type GenerationService interface {
	GetGenerationStatus(ctx context.Context, actor app.Actor, asyncTaskID, generationID string) (*app.GenerationStatusView, error)
	ListGenerationBatches(ctx context.Context, actor app.Actor, topicID, topicType string) ([]app.GenerationBatchView, error)
	ListRecentGenerationBatches(ctx context.Context, actor app.Actor, cursor string, limit int32, topicType string) ([]app.GenerationBatchView, *string, error)
	ListGenerationTopics(ctx context.Context, actor app.Actor, topicType string) ([]app.GenerationTopicView, error)
	CreateGenerationTopic(ctx context.Context, actor app.Actor, title, topicType, visibility string) (*app.GenerationTopicView, error)
	UpdateGenerationTopic(ctx context.Context, actor app.Actor, id string, title store.Optional[*string]) (*app.GenerationTopicView, error)
	SetGenerationTopicVisibility(ctx context.Context, actor app.Actor, id, visibility string) (bool, error)
	GetAsyncTask(ctx context.Context, actor app.Actor, id string) (*store.AsyncTaskRecord, error)
	ListAsyncTasksByType(ctx context.Context, actor app.Actor, taskType string) ([]store.AsyncTaskRecord, error)
}

var _ GenerationService = (*app.GenerationService)(nil)

// UsageService is the app-layer contract consumed by UsageHandler.
// *app.UsageService is the production implementation.
type UsageService interface {
	FindUsageRecordsByDateRange(ctx context.Context, actor app.Actor, startAt, endAt, agentID string) ([]core.UsageRecord, error)
	FindByMonth(ctx context.Context, actor app.Actor, month, agentID string) ([]core.UsageRecord, error)
	FindAndGroupByDateRange(ctx context.Context, actor app.Actor, startAt, endAt, agentID string) ([]core.UsageLog, error)
	FindAndGroupByDay(ctx context.Context, actor app.Actor, month, agentID string) ([]core.UsageLog, error)
}

var _ UsageService = (*app.UsageService)(nil)
