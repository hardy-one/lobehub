package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

// FileURLResolver turns stored object keys into URLs. The default resolver is
// identity (keys are returned verbatim); deployments with object storage can
// inject a signing/proxy resolver.
type FileURLResolver interface {
	FullURL(key string) string
	AccessURL(fileID, key string) string
}

type identityURLResolver struct{}

func (identityURLResolver) FullURL(key string) string      { return key }
func (identityURLResolver) AccessURL(_, key string) string { return key }

// GenerationTaskView mirrors Generation.task.
type GenerationTaskView struct {
	ID     string
	Status string
	Error  map[string]any
}

// GenerationView mirrors the baseline transformed Generation.
type GenerationView struct {
	ID                   string
	AsyncTaskID          *string
	FileID               *string
	Seed                 *int32
	Asset                map[string]any
	PreviousGenerationID string
	Task                 GenerationTaskView
	CreatedAt            time.Time
}

// GenerationBatchView mirrors the baseline GenerationBatch feed shape.
type GenerationBatchView struct {
	ID                string
	GenerationTopicID string
	Provider          string
	Model             string
	Prompt            string
	Width             *int32
	Height            *int32
	Config            map[string]any
	Creator           *store.GenerationCreator
	Generations       []GenerationView
	RequestedModelID  string
	CreatedAt         time.Time
}

// GenerationTopicView mirrors the baseline generation topic projection.
type GenerationTopicView struct {
	ID          string
	UserID      string
	Title       *string
	CoverURL    *string
	Type        string
	Visibility  string
	WorkspaceID *string
	Creator     *store.GenerationCreator
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GenerationStatusView mirrors GetGenerationStatusResult.
type GenerationStatusView struct {
	Status           string
	Error            map[string]any
	Generation       *GenerationView
	RequestedModelID string
}

// GenerationOption customizes GenerationService.
type GenerationOption func(*GenerationService)

// WithGenerationClock injects a deterministic clock.
func WithGenerationClock(now func() time.Time) GenerationOption {
	return func(s *GenerationService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithFileURLResolver injects the object-key → URL resolver.
func WithFileURLResolver(resolver FileURLResolver) GenerationOption {
	return func(s *GenerationService) {
		if resolver != nil {
			s.urls = resolver
		}
	}
}

// GenerationService implements the generation / batch / topic / async-task
// business API over the frozen PostgreSQL schema.
type GenerationService struct {
	db   *sql.DB
	now  func() time.Time
	urls FileURLResolver
}

// NewGenerationService builds the generation service over db.
func NewGenerationService(db *sql.DB, opts ...GenerationOption) *GenerationService {
	service := &GenerationService{db: db, now: time.Now, urls: identityURLResolver{}}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service
}

func (s *GenerationService) store(actor Actor) *store.GenerationStore {
	return store.NewGenerationStore(s.db, actor.Scope(), store.WithClock(s.now))
}

// GetGenerationStatus mirrors generation.getGenerationStatus.
func (s *GenerationService) GetGenerationStatus(
	ctx context.Context,
	actor Actor,
	asyncTaskID, generationID string,
) (*GenerationStatusView, error) {
	asyncTaskID = strings.TrimSpace(asyncTaskID)
	generationID = strings.TrimSpace(generationID)
	if asyncTaskID == "" {
		return nil, invalidInputError("asyncTaskId is required")
	}
	if generationID == "" {
		return nil, invalidInputError("generationId is required")
	}
	generationStore := s.store(actor)
	if err := generationStore.CheckTimeoutTasks(ctx, []string{asyncTaskID}); err != nil {
		return nil, mapStoreError("check timeout tasks", err)
	}
	task, err := generationStore.GetAsyncTask(ctx, asyncTaskID)
	if err != nil {
		return nil, mapStoreError("get async task", err)
	}
	if task == nil {
		return nil, notFoundError("Async task not found")
	}
	status := core.AsyncTaskStatusPending
	if task.Status != nil && *task.Status != "" {
		status = *task.Status
	}
	result := &GenerationStatusView{
		Status:           status,
		RequestedModelID: core.RequestedModelIDFromMetadata(task.Metadata),
	}
	switch status {
	case core.AsyncTaskStatusSuccess:
		generation, findErr := generationStore.FindGenerationByID(ctx, generationID)
		if findErr != nil {
			return nil, mapStoreError("find generation", findErr)
		}
		if generation == nil {
			return nil, notFoundError("Generation not found")
		}
		view := s.transformGeneration(*generation)
		result.Generation = &view
	case core.AsyncTaskStatusError:
		result.Error = task.Error
	}
	return result, nil
}

// ListGenerationBatches mirrors generationBatch.getGenerationBatches. The
// baseline `type` argument only gates video latency enrichment (deferred), so
// it is validated and otherwise ignored.
func (s *GenerationService) ListGenerationBatches(
	ctx context.Context,
	actor Actor,
	topicID, topicType string,
) ([]GenerationBatchView, error) {
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return nil, invalidInputError("topicId is required")
	}
	if topicType != "" && !core.IsValidTopicType(topicType) {
		return nil, invalidInputError("type must be image, music, or video")
	}
	batches, err := s.store(actor).ListGenerationBatchesByTopic(ctx, topicID)
	if err != nil {
		return nil, mapStoreError("list generation batches", err)
	}
	views := make([]GenerationBatchView, 0, len(batches))
	for _, batch := range batches {
		views = append(views, s.transformBatch(batch))
	}
	return views, nil
}

// ListRecentGenerationBatches mirrors generationBatch.listRecentBatches.
func (s *GenerationService) ListRecentGenerationBatches(
	ctx context.Context,
	actor Actor,
	cursor string,
	limit int32,
	topicType string,
) ([]GenerationBatchView, *string, error) {
	normalizedLimit, err := core.NormalizeRecentBatchLimit(limit)
	if err != nil {
		return nil, nil, invalidInputError(err.Error())
	}
	if topicType != "" && !core.IsValidTopicType(topicType) {
		return nil, nil, invalidInputError("type must be image, music, or video")
	}
	var decoded *store.BatchCursor
	if trimmed := strings.TrimSpace(cursor); trimmed != "" {
		createdAt, id, decodeErr := core.DecodeRecentBatchCursor(trimmed)
		if decodeErr != nil {
			return nil, nil, invalidInputError("invalid cursor")
		}
		decoded = &store.BatchCursor{CreatedAt: createdAt, ID: id}
	}
	batches, next, err := s.store(actor).ListRecentGenerationBatches(
		ctx, decoded, normalizedLimit, topicType)
	if err != nil {
		return nil, nil, mapStoreError("list recent generation batches", err)
	}
	views := make([]GenerationBatchView, 0, len(batches))
	for _, batch := range batches {
		views = append(views, s.transformBatch(batch))
	}
	var nextCursor *string
	if next != nil {
		encoded := core.EncodeRecentBatchCursor(next.CreatedAt, next.ID)
		nextCursor = &encoded
	}
	return views, nextCursor, nil
}

// ListGenerationTopics mirrors generationTopic.getAllGenerationTopics.
func (s *GenerationService) ListGenerationTopics(
	ctx context.Context,
	actor Actor,
	topicType string,
) ([]GenerationTopicView, error) {
	if topicType != "" && !core.IsValidTopicType(topicType) {
		return nil, invalidInputError("type must be image, music, or video")
	}
	topics, err := s.store(actor).ListGenerationTopics(ctx, topicType)
	if err != nil {
		return nil, mapStoreError("list generation topics", err)
	}
	views := make([]GenerationTopicView, 0, len(topics))
	for _, topic := range topics {
		views = append(views, s.transformTopic(topic))
	}
	return views, nil
}

// CreateGenerationTopic mirrors generationTopic.createTopic.
func (s *GenerationService) CreateGenerationTopic(
	ctx context.Context,
	actor Actor,
	title, topicType, visibility string,
) (*GenerationTopicView, error) {
	normalizedTitle, err := core.NormalizeCreateTopicTitle(title)
	if err != nil {
		return nil, invalidInputError(err.Error())
	}
	normalizedType := core.NormalizeTopicType(topicType)
	if !core.IsValidTopicType(normalizedType) {
		return nil, invalidInputError("type must be image, music, or video")
	}
	if visibility != "" && !core.IsValidVisibility(visibility) {
		return nil, invalidInputError("visibility must be private or public")
	}
	effectiveVisibility := ""
	if actor.WorkspaceID != "" {
		effectiveVisibility = visibility
	}
	topic, err := s.store(actor).CreateGenerationTopic(ctx, store.TopicCreateInput{
		Title:      normalizedTitle,
		Type:       normalizedType,
		Visibility: effectiveVisibility,
	})
	if err != nil {
		return nil, mapStoreError("create generation topic", err)
	}
	view := s.transformTopic(*topic)
	return &view, nil
}

// UpdateGenerationTopic mirrors generationTopic.updateTopic. In workspace mode
// only the creator or the workspace owner may mutate the row.
func (s *GenerationService) UpdateGenerationTopic(
	ctx context.Context,
	actor Actor,
	id string,
	title store.Optional[*string],
) (*GenerationTopicView, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError("id is required")
	}
	generationStore := s.store(actor)
	topic, err := generationStore.GetGenerationTopic(ctx, id)
	if err != nil {
		return nil, mapStoreError("get generation topic", err)
	}
	if topic == nil {
		return nil, notFoundError("Generation topic not found")
	}
	if actor.WorkspaceID != "" && topic.UserID != actor.UserID {
		owner, ownerErr := generationStore.IsWorkspaceOwner(ctx, actor.WorkspaceID, actor.UserID)
		if ownerErr != nil {
			return nil, mapStoreError("check workspace owner", ownerErr)
		}
		if !owner {
			return nil, forbiddenError("Only the creator or a workspace owner can modify this generation topic")
		}
	}
	updated, err := generationStore.UpdateGenerationTopic(ctx, id, title)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFoundError("Generation topic not found")
		}
		return nil, mapStoreError("update generation topic", err)
	}
	view := s.transformTopic(*updated)
	return &view, nil
}

// SetGenerationTopicVisibility mirrors generationTopic.setTopicVisibility.
func (s *GenerationService) SetGenerationTopicVisibility(
	ctx context.Context,
	actor Actor,
	id, visibility string,
) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, invalidInputError("id is required")
	}
	if !core.IsValidVisibility(visibility) {
		return false, invalidInputError("visibility must be private or public")
	}
	if actor.WorkspaceID == "" {
		return false, failedPreconditionError(
			"Generation topic visibility only applies inside a workspace")
	}
	generationStore := s.store(actor)
	topic, err := generationStore.GetGenerationTopic(ctx, id)
	if err != nil {
		return false, mapStoreError("get generation topic", err)
	}
	if topic == nil {
		return false, notFoundError("Generation topic not found")
	}
	if topic.UserID != actor.UserID {
		return false, forbiddenError("Only the creator can change a generation topic's visibility")
	}
	if topic.Visibility == visibility {
		return true, nil
	}
	fromVisibility := core.VisibilityPrivate
	if visibility == core.VisibilityPrivate {
		fromVisibility = core.VisibilityPublic
	}
	if _, err := generationStore.SetGenerationTopicVisibility(
		ctx, id, visibility, fromVisibility); err != nil {
		return false, mapStoreError("set generation topic visibility", err)
	}
	return true, nil
}

// GetAsyncTask returns one caller-scoped async task.
func (s *GenerationService) GetAsyncTask(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AsyncTaskRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError("id is required")
	}
	task, err := s.store(actor).GetAsyncTask(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			return nil, invalidInputError("async task id must be a valid uuid")
		}
		return nil, mapStoreError("get async task", err)
	}
	if task == nil {
		return nil, notFoundError("Async task not found")
	}
	return task, nil
}

// ListAsyncTasksByType returns caller-scoped async tasks of one type.
func (s *GenerationService) ListAsyncTasksByType(
	ctx context.Context,
	actor Actor,
	taskType string,
) ([]store.AsyncTaskRecord, error) {
	taskType = strings.TrimSpace(taskType)
	if taskType == "" {
		return nil, invalidInputError("type is required")
	}
	tasks, err := s.store(actor).ListAsyncTasksByType(ctx, taskType)
	if err != nil {
		return nil, mapStoreError("list async tasks", err)
	}
	return tasks, nil
}

func (s *GenerationService) transformGeneration(record store.GenerationRecord) GenerationView {
	taskID := ""
	if record.AsyncTaskID != nil {
		taskID = *record.AsyncTaskID
	}
	status := core.AsyncTaskStatusPending
	if record.Task.Status != nil && *record.Task.Status != "" {
		status = *record.Task.Status
	}
	return GenerationView{
		ID:                   record.ID,
		AsyncTaskID:          record.AsyncTaskID,
		FileID:               record.FileID,
		Seed:                 record.Seed,
		Asset:                s.transformAsset(record.Asset, record.FileID),
		PreviousGenerationID: core.PreviousGenerationIDFromMetadata(record.Task.Metadata),
		Task: GenerationTaskView{
			ID:     taskID,
			Status: status,
			Error:  record.Task.Error,
		},
		CreatedAt: record.CreatedAt,
	}
}

func (s *GenerationService) transformBatch(batch store.GenerationBatchRecord) GenerationBatchView {
	generations := make([]GenerationView, 0, len(batch.Generations))
	requestedModelID := ""
	for _, generation := range batch.Generations {
		generations = append(generations, s.transformGeneration(generation))
		if requestedModelID == "" {
			requestedModelID = core.RequestedModelIDFromMetadata(generation.Task.Metadata)
		}
	}
	return GenerationBatchView{
		ID:                batch.ID,
		GenerationTopicID: batch.GenerationTopicID,
		Provider:          batch.Provider,
		Model:             batch.Model,
		Prompt:            batch.Prompt,
		Width:             batch.Width,
		Height:            batch.Height,
		Config:            s.transformConfig(batch.Config),
		Creator:           batch.Creator,
		Generations:       generations,
		RequestedModelID:  requestedModelID,
		CreatedAt:         batch.CreatedAt,
	}
}

func (s *GenerationService) transformTopic(topic store.GenerationTopicRecord) GenerationTopicView {
	view := GenerationTopicView{
		ID:          topic.ID,
		UserID:      topic.UserID,
		Title:       topic.Title,
		CoverURL:    topic.CoverURL,
		Type:        topic.Type,
		Visibility:  topic.Visibility,
		WorkspaceID: topic.WorkspaceID,
		Creator:     topic.Creator,
		CreatedAt:   topic.CreatedAt,
		UpdatedAt:   topic.UpdatedAt,
	}
	if view.CoverURL != nil && *view.CoverURL != "" {
		resolved := s.urls.FullURL(*view.CoverURL)
		view.CoverURL = &resolved
	}
	return view
}

func (s *GenerationService) transformConfig(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	out := make(map[string]any, len(config))
	for key, value := range config {
		out[key] = value
	}
	for _, key := range []string{"imageUrl", "endImageUrl", "referenceAudioUrl"} {
		if raw, ok := out[key].(string); ok && raw != "" {
			out[key] = s.urls.FullURL(raw)
		}
	}
	if rawList, ok := out["imageUrls"].([]any); ok {
		resolved := make([]any, 0, len(rawList))
		for _, item := range rawList {
			if text, isString := item.(string); isString && text != "" {
				resolved = append(resolved, s.urls.FullURL(text))
				continue
			}
			resolved = append(resolved, item)
		}
		out["imageUrls"] = resolved
	}
	return out
}

func (s *GenerationService) transformAsset(asset map[string]any, fileID *string) map[string]any {
	if asset == nil {
		return nil
	}
	out := make(map[string]any, len(asset))
	for key, value := range asset {
		out[key] = value
	}
	assetType, _ := out["type"].(string)
	fileIDValue := ""
	if fileID != nil {
		fileIDValue = *fileID
	}
	if assetType == "audio" {
		if raw, ok := out["url"].(string); ok && raw != "" {
			out["url"] = s.urls.AccessURL(fileIDValue, raw)
		}
		if raw, ok := out["coverUrl"].(string); ok && raw != "" {
			out["coverUrl"] = s.urls.FullURL(raw)
		}
		return out
	}
	rawURL, hasURL := out["url"].(string)
	rawThumb, hasThumb := out["thumbnailUrl"].(string)
	if !hasURL || rawURL == "" || !hasThumb || rawThumb == "" {
		return out
	}
	out["url"] = s.urls.AccessURL(fileIDValue, rawURL)
	out["thumbnailUrl"] = s.urls.FullURL(rawThumb)
	if raw, ok := out["coverUrl"].(string); ok && raw != "" {
		out["coverUrl"] = s.urls.FullURL(raw)
	}
	if layers, ok := out["layers"].([]any); ok {
		resolved := make([]any, 0, len(layers))
		for _, layer := range layers {
			layerMap, isMap := layer.(map[string]any)
			if !isMap {
				resolved = append(resolved, layer)
				continue
			}
			copied := make(map[string]any, len(layerMap))
			for key, value := range layerMap {
				copied[key] = value
			}
			if raw, ok := copied["url"].(string); ok && raw != "" {
				copied["url"] = s.urls.FullURL(raw)
			}
			if raw, ok := copied["thumbnailUrl"].(string); ok && raw != "" {
				copied["thumbnailUrl"] = s.urls.FullURL(raw)
			}
			resolved = append(resolved, copied)
		}
		out["layers"] = resolved
	}
	return out
}
