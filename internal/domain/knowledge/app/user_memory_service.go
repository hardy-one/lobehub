package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// UserMemoryRepository is the persistence port consumed by UserMemoryService.
// *store.UserMemoryStore implements it for one authenticated scope.
type UserMemoryRepository interface {
	CreateMemory(ctx context.Context, input store.CreateUserMemoryInput) (*store.UserMemoryRecord, error)
	FindMemoryByID(ctx context.Context, id string) (*store.UserMemoryRecord, error)
	QueryMemories(ctx context.Context, query store.UserMemoryQuery) (store.UserMemoryQueryResult, error)
	UpdateMemory(ctx context.Context, id string, patch store.UserMemoryUpdate) (*store.UserMemoryRecord, error)
	DeleteMemory(ctx context.Context, id string) (bool, error)
	TrashMemory(ctx context.Context, id string) (*store.UserMemoryRecord, error)
	RestoreMemory(ctx context.Context, id string) (*store.UserMemoryRecord, error)

	CreateIdentityMemory(ctx context.Context, input store.CreateUserMemoryIdentityInput) (string, string, error)
	CreateContextMemory(ctx context.Context, input store.CreateUserMemoryContextInput) (*store.UserMemoryRecord, *store.UserMemoryContextRecord, error)
	CreateActivityMemory(ctx context.Context, input store.CreateUserMemoryActivityInput) (*store.UserMemoryRecord, *store.UserMemoryActivityRecord, error)
	CreatePreferenceMemory(ctx context.Context, input store.CreateUserMemoryPreferenceInput) (*store.UserMemoryRecord, *store.UserMemoryPreferenceRecord, error)
	CreateExperienceMemory(ctx context.Context, input store.CreateUserMemoryExperienceInput) (*store.UserMemoryRecord, *store.UserMemoryExperienceRecord, error)
	FindMemoryDetail(ctx context.Context, layer string, id string) (*store.UserMemoryDetailRecord, error)
	ListActivities(ctx context.Context, limit int) ([]store.UserMemoryActivityRecord, error)
	ListContexts(ctx context.Context, limit int) ([]store.UserMemoryContextRecord, error)
	ListIdentities(ctx context.Context, limit int) ([]store.UserMemoryIdentityRecord, error)
	ListPreferences(ctx context.Context, limit int) ([]store.UserMemoryPreferenceRecord, error)
	ListExperiences(ctx context.Context, limit int) ([]store.UserMemoryExperienceRecord, error)

	UpdateActivity(ctx context.Context, id string, patch store.UserMemoryActivityUpdate) (bool, error)
	UpdateContext(ctx context.Context, id string, patch store.UserMemoryContextUpdate) (bool, error)
	UpdateIdentity(ctx context.Context, id string, patch store.UserMemoryIdentityUpdate) (bool, error)
	UpdatePreference(ctx context.Context, id string, patch store.UserMemoryPreferenceUpdate) (bool, error)
	UpdateExperience(ctx context.Context, id string, patch store.UserMemoryExperienceUpdate) (bool, error)
	DeleteActivity(ctx context.Context, id string) (bool, error)
	DeleteContext(ctx context.Context, id string) (bool, error)
	DeleteIdentity(ctx context.Context, id string) (bool, error)
	DeletePreference(ctx context.Context, id string) (bool, error)
	DeleteExperience(ctx context.Context, id string) (bool, error)
	DeleteAllMemories(ctx context.Context) (int64, error)

	GetPersona(ctx context.Context, profile string) (*store.UserPersonaDocumentRecord, error)
	ListPersonaVersions(ctx context.Context, limit int, profile string) ([]*store.UserPersonaDocumentHistoryRecord, error)
	UpsertPersona(ctx context.Context, params store.UpsertPersonaParams) (*store.UserPersonaUpsertResult, error)
	RestorePersonaVersion(ctx context.Context, historyID string) (*store.UserPersonaDocumentRecord, error)
	DeletePersona(ctx context.Context, profile string) (bool, error)

	ListContextStories(ctx context.Context) (*store.UserMemoryContextStoryList, error)
	GetContextStory(ctx context.Context, id string) (*store.UserMemoryContextStory, error)

	FindMemoryExtractionTask(ctx context.Context, taskID string) (*store.AsyncTaskRecord, error)
	UpdateMemoryExtractionTask(ctx context.Context, taskID string, status store.AsyncTaskStatus, errValue any) error
}

// MemoryExtractionTask is the caller-safe projection returned by
// GetMemoryExtractionTask.
type MemoryExtractionTask struct {
	ID       string
	Status   string
	Metadata map[string]any
	Error    any
}

// UserMemoryService applies pure validation and orchestration rules around the
// user memory repository. Actor identity is fixed when the service is built.
type UserMemoryService struct {
	repo  UserMemoryRepository
	actor Actor
	now   func() time.Time
}

// NewUserMemoryService builds a request-scoped user memory service.
func NewUserMemoryService(repo UserMemoryRepository, actor Actor) *UserMemoryService {
	return &UserMemoryService{repo: repo, actor: actor, now: time.Now}
}

// WithClock overrides the clock used for extraction-task timeout checks.
func (s *UserMemoryService) WithClock(now func() time.Time) *UserMemoryService {
	if now != nil {
		s.now = now
	}
	return s
}

// CreateMemory validates and inserts one parent memory row.
func (s *UserMemoryService) CreateMemory(
	ctx context.Context,
	input store.CreateUserMemoryInput,
) (*store.UserMemoryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	base, err := normalizeBaseMemory(input, "")
	if err != nil {
		return nil, err
	}
	if base.MemoryLayer == nil || *base.MemoryLayer == "" {
		return nil, NewBadRequestError("memory_layer is required")
	}
	rec, err := s.repo.CreateMemory(ctx, base)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, NewInternalError(errors.New("user memory create returned no row"))
	}
	return rec, nil
}

// GetMemory returns one visible memory or NotFound.
func (s *UserMemoryService) GetMemory(
	ctx context.Context,
	id string,
) (*store.UserMemoryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.FindMemoryByID(ctx, id)
	if err != nil {
		return nil, mapUserMemoryNotFound(err, "user memory not found")
	}
	if rec == nil {
		return nil, NewNotFoundError("user memory not found")
	}
	return rec, nil
}

// QueryMemories validates query parameters and returns one page.
func (s *UserMemoryService) QueryMemories(
	ctx context.Context,
	query store.UserMemoryQuery,
) (store.UserMemoryQueryResult, error) {
	if err := s.ready(); err != nil {
		return store.UserMemoryQueryResult{}, err
	}
	layer, ok := core.NormalizeUserMemoryLayer(query.Layer)
	if !ok {
		return store.UserMemoryQueryResult{}, NewBadRequestError("invalid memory layer")
	}
	if layer == "" {
		layer = core.UserMemoryLayerContext
	}
	if query.Page < 0 {
		return store.UserMemoryQueryResult{}, NewBadRequestError("page must be at least 1")
	}
	if query.PageSize < 0 {
		return store.UserMemoryQueryResult{}, NewBadRequestError("pageSize must be at least 1")
	}
	if query.PageSize > core.UserMemoryPageSizeMax {
		return store.UserMemoryQueryResult{}, NewBadRequestError("pageSize must be at most 100")
	}
	order := strings.ToLower(strings.TrimSpace(query.Order))
	if order == "" {
		order = "desc"
	}
	if order != "asc" && order != "desc" {
		return store.UserMemoryQueryResult{}, NewBadRequestError("order must be asc or desc")
	}
	sortKey := strings.ToLower(strings.TrimSpace(query.Sort))
	switch sortKey {
	case "", "capturedat", "updatedat", "scoreimpact", "scorepriority",
		"scoreurgency", "startsat", "type":
	default:
		return store.UserMemoryQueryResult{}, NewBadRequestError("invalid memory sort")
	}
	states := make([]string, 0, len(query.States))
	for _, state := range query.States {
		normalized, ok := core.NormalizeUserMemoryState(state)
		if !ok || normalized == "" {
			return store.UserMemoryQueryResult{}, NewBadRequestError("invalid memory state")
		}
		states = append(states, normalized)
	}

	page, pageSize := core.NormalizeUserMemoryPaging(query.Page, query.PageSize)
	query.Layer = layer
	query.Order = order
	query.States = states
	query.Page = page
	query.PageSize = pageSize
	result, err := s.repo.QueryMemories(ctx, query)
	if err != nil {
		return store.UserMemoryQueryResult{}, err
	}
	return result, nil
}

// UpdateMemory validates and applies a partial parent memory patch.
func (s *UserMemoryService) UpdateMemory(
	ctx context.Context,
	id string,
	patch store.UserMemoryUpdate,
) (*store.UserMemoryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return nil, err
	}
	if patch.MemoryLayer.Set && patch.MemoryLayer.Value != nil {
		normalized, ok := core.NormalizeUserMemoryLayer(*patch.MemoryLayer.Value)
		if !ok || normalized == "" {
			return nil, NewBadRequestError("invalid memory layer")
		}
		patch.MemoryLayer.Value = &normalized
	}
	if patch.State.Set {
		if patch.State.Value == nil {
			patch.State.Value = nil
		} else {
			normalized, ok := core.NormalizeUserMemoryState(*patch.State.Value)
			if !ok {
				return nil, NewBadRequestError("invalid memory state")
			}
			if normalized == "" {
				patch.State.Value = nil
			} else {
				patch.State.Value = &normalized
			}
		}
	}
	rec, err := s.repo.UpdateMemory(ctx, id, patch)
	if err != nil {
		return nil, mapUserMemoryNotFound(err, "user memory not found")
	}
	if rec == nil {
		return nil, NewNotFoundError("user memory not found")
	}
	return rec, nil
}

// DeleteMemory hard-deletes one owned memory.
func (s *UserMemoryService) DeleteMemory(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return s.repo.DeleteMemory(ctx, id)
}

// TrashMemory soft-deletes one memory.
func (s *UserMemoryService) TrashMemory(
	ctx context.Context,
	id string,
) (*store.UserMemoryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.TrashMemory(ctx, id)
	if err != nil {
		return nil, mapUserMemoryNotFound(err, "user memory not found")
	}
	if rec == nil {
		return nil, NewNotFoundError("user memory not found")
	}
	return rec, nil
}

// RestoreMemory restores one soft-deleted memory.
func (s *UserMemoryService) RestoreMemory(
	ctx context.Context,
	id string,
) (*store.UserMemoryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.RestoreMemory(ctx, id)
	if err != nil {
		return nil, mapUserMemoryNotFound(err, "user memory not found")
	}
	if rec == nil {
		return nil, NewNotFoundError("user memory not found")
	}
	return rec, nil
}

// CreateIdentity normalizes the base layer and creates the identity pair.
func (s *UserMemoryService) CreateIdentity(
	ctx context.Context,
	input store.CreateUserMemoryIdentityInput,
) (string, string, error) {
	if err := s.ready(); err != nil {
		return "", "", err
	}
	base, err := normalizeBaseMemoryForLayer(input.Base, core.UserMemoryLayerIdentity)
	if err != nil {
		return "", "", err
	}
	input.Base = base
	if input.CapturedAt == nil {
		input.CapturedAt = base.CapturedAt
	}
	return s.repo.CreateIdentityMemory(ctx, input)
}

// CreateContextMemory creates a context memory pair.
func (s *UserMemoryService) CreateContextMemory(
	ctx context.Context,
	input store.CreateUserMemoryContextInput,
) (*store.UserMemoryRecord, *store.UserMemoryContextRecord, error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	base, err := normalizeBaseMemoryForLayer(input.Base, core.UserMemoryLayerContext)
	if err != nil {
		return nil, nil, err
	}
	input.Base = base
	return s.repo.CreateContextMemory(ctx, input)
}

// CreateActivityMemory creates an activity memory pair.
func (s *UserMemoryService) CreateActivityMemory(
	ctx context.Context,
	input store.CreateUserMemoryActivityInput,
) (*store.UserMemoryRecord, *store.UserMemoryActivityRecord, error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	base, err := normalizeBaseMemoryForLayer(input.Base, core.UserMemoryLayerActivity)
	if err != nil {
		return nil, nil, err
	}
	input.Base = base
	return s.repo.CreateActivityMemory(ctx, input)
}

// CreatePreferenceMemory creates a preference memory pair.
func (s *UserMemoryService) CreatePreferenceMemory(
	ctx context.Context,
	input store.CreateUserMemoryPreferenceInput,
) (*store.UserMemoryRecord, *store.UserMemoryPreferenceRecord, error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	base, err := normalizeBaseMemoryForLayer(input.Base, core.UserMemoryLayerPreference)
	if err != nil {
		return nil, nil, err
	}
	input.Base = base
	return s.repo.CreatePreferenceMemory(ctx, input)
}

// CreateExperienceMemory creates a legacy experience memory pair.
func (s *UserMemoryService) CreateExperienceMemory(
	ctx context.Context,
	input store.CreateUserMemoryExperienceInput,
) (*store.UserMemoryRecord, *store.UserMemoryExperienceRecord, error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	base, err := normalizeBaseMemoryForLayer(input.Base, core.UserMemoryLayerExperience)
	if err != nil {
		return nil, nil, err
	}
	input.Base = base
	return s.repo.CreateExperienceMemory(ctx, input)
}

// GetMemoryDetail returns one child detail and its parent memory.
func (s *UserMemoryService) GetMemoryDetail(
	ctx context.Context,
	id string,
	layer string,
) (*store.UserMemoryDetailRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return nil, err
	}
	normalized, ok := core.NormalizeUserMemoryLayer(layer)
	if !ok || normalized == "" {
		return nil, NewBadRequestError("invalid memory layer")
	}
	detail, err := s.repo.FindMemoryDetail(ctx, normalized, id)
	if err != nil {
		return nil, mapUserMemoryNotFound(err, "user memory detail not found")
	}
	if detail == nil {
		return nil, NewNotFoundError("user memory detail not found")
	}
	return detail, nil
}

// GetActivities returns recent activities, defaulting to five rows.
func (s *UserMemoryService) GetActivities(
	ctx context.Context,
	limit int,
) ([]store.UserMemoryActivityRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	resolved, err := normalizeListLimit(limit, 5)
	if err != nil {
		return nil, err
	}
	return s.repo.ListActivities(ctx, resolved)
}

// GetContexts returns recent contexts, defaulting to five rows.
func (s *UserMemoryService) GetContexts(
	ctx context.Context,
	limit int,
) ([]store.UserMemoryContextRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	resolved, err := normalizeListLimit(limit, 5)
	if err != nil {
		return nil, err
	}
	return s.repo.ListContexts(ctx, resolved)
}

// GetIdentities returns visible identities; zero limit means no limit.
func (s *UserMemoryService) GetIdentities(
	ctx context.Context,
	limit int,
) ([]store.UserMemoryIdentityRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if limit < 0 || limit > core.UserMemoryListLimitMax {
		return nil, NewBadRequestError("limit must be between 0 and 100")
	}
	return s.repo.ListIdentities(ctx, limit)
}

// GetPreferences returns recent preferences, defaulting to five rows.
func (s *UserMemoryService) GetPreferences(
	ctx context.Context,
	limit int,
) ([]store.UserMemoryPreferenceRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	resolved, err := normalizeListLimit(limit, 5)
	if err != nil {
		return nil, err
	}
	return s.repo.ListPreferences(ctx, resolved)
}

// GetExperiences returns recent legacy experiences, defaulting to fifty rows.
func (s *UserMemoryService) GetExperiences(
	ctx context.Context,
	limit int,
) ([]store.UserMemoryExperienceRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	resolved, err := normalizeListLimit(limit, 50)
	if err != nil {
		return nil, err
	}
	return s.repo.ListExperiences(ctx, resolved)
}

// UpdateActivity patches activity narrative, notes or status.
func (s *UserMemoryService) UpdateActivity(
	ctx context.Context,
	id string,
	patch store.UserMemoryActivityUpdate,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return s.repo.UpdateActivity(ctx, id, patch)
}

// UpdateContext patches context title, description or current status.
func (s *UserMemoryService) UpdateContext(
	ctx context.Context,
	id string,
	patch store.UserMemoryContextUpdate,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return s.repo.UpdateContext(ctx, id, patch)
}

// UpdateIdentity patches identity fields.
func (s *UserMemoryService) UpdateIdentity(
	ctx context.Context,
	id string,
	patch store.UserMemoryIdentityUpdate,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return s.repo.UpdateIdentity(ctx, id, patch)
}

// UpdatePreference patches preference directives or suggestions.
func (s *UserMemoryService) UpdatePreference(
	ctx context.Context,
	id string,
	patch store.UserMemoryPreferenceUpdate,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return s.repo.UpdatePreference(ctx, id, patch)
}

// UpdateExperience patches legacy experience fields.
func (s *UserMemoryService) UpdateExperience(
	ctx context.Context,
	id string,
	patch store.UserMemoryExperienceUpdate,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return s.repo.UpdateExperience(ctx, id, patch)
}

// DeleteActivity deletes the activity's parent memory.
func (s *UserMemoryService) DeleteActivity(ctx context.Context, id string) (bool, error) {
	return s.deleteChild(ctx, id, s.repo.DeleteActivity)
}

// DeleteContext deletes one context and its parent memories.
func (s *UserMemoryService) DeleteContext(ctx context.Context, id string) (bool, error) {
	return s.deleteChild(ctx, id, s.repo.DeleteContext)
}

// DeleteIdentity deletes the identity's parent memory.
func (s *UserMemoryService) DeleteIdentity(ctx context.Context, id string) (bool, error) {
	return s.deleteChild(ctx, id, s.repo.DeleteIdentity)
}

// DeletePreference deletes the preference's parent memory.
func (s *UserMemoryService) DeletePreference(ctx context.Context, id string) (bool, error) {
	return s.deleteChild(ctx, id, s.repo.DeletePreference)
}

// DeleteExperience deletes the experience's parent memory.
func (s *UserMemoryService) DeleteExperience(ctx context.Context, id string) (bool, error) {
	return s.deleteChild(ctx, id, s.repo.DeleteExperience)
}

func (s *UserMemoryService) deleteChild(
	ctx context.Context,
	id string,
	fn func(context.Context, string) (bool, error),
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return false, err
	}
	return fn(ctx, id)
}

// DeleteAll deletes every memory/persona and resets extraction topic state.
func (s *UserMemoryService) DeleteAll(ctx context.Context) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	return s.repo.DeleteAllMemories(ctx)
}

// GetPersona returns the latest persona document; nil means no persona.
func (s *UserMemoryService) GetPersona(
	ctx context.Context,
	profile string,
) (*store.UserPersonaDocumentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.GetPersona(ctx, core.NormalizePersonaProfile(profile))
}

// ListPersonaVersions returns personal-scope persona history versions.
func (s *UserMemoryService) ListPersonaVersions(
	ctx context.Context,
	limit int,
) ([]*store.UserPersonaDocumentHistoryRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.ensurePersonalPersonaScope(); err != nil {
		return nil, err
	}
	resolved, err := normalizeListLimit(limit, 50)
	if err != nil {
		return nil, err
	}
	return s.repo.ListPersonaVersions(ctx, resolved, "default")
}

// UpsertPersona exposes the store primitive used by persona writers and tests.
func (s *UserMemoryService) UpsertPersona(
	ctx context.Context,
	params store.UpsertPersonaParams,
) (*store.UserPersonaUpsertResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.ensurePersonalPersonaScope(); err != nil {
		return nil, err
	}
	return s.repo.UpsertPersona(ctx, params)
}

// RestorePersonaVersion restores one persona history snapshot.
func (s *UserMemoryService) RestorePersonaVersion(
	ctx context.Context,
	historyID string,
) (*store.UserPersonaDocumentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.ensurePersonalPersonaScope(); err != nil {
		return nil, err
	}
	historyID, err := core.ValidatePersonaHistoryID(historyID)
	if err != nil {
		return nil, NewBadRequestError(err.Error())
	}
	doc, err := s.repo.RestorePersonaVersion(ctx, historyID)
	if err != nil {
		if errors.Is(err, store.ErrPersonaVersionNotFound) {
			return nil, NewNotFoundError("Persona version was not found")
		}
		if errors.Is(err, store.ErrPersonaSnapshotMissing) {
			return nil, NewPreconditionFailedError("Persona version snapshot is unavailable")
		}
		return nil, err
	}
	if doc == nil {
		return nil, NewNotFoundError("Persona version was not found")
	}
	return doc, nil
}

// DeletePersona deletes the caller's persona; it is idempotent.
func (s *UserMemoryService) DeletePersona(ctx context.Context) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := s.ensurePersonalPersonaScope(); err != nil {
		return err
	}
	_, err := s.repo.DeletePersona(ctx, "default")
	return err
}

// GetContextStories returns consolidated context cards.
func (s *UserMemoryService) GetContextStories(
	ctx context.Context,
) (*store.UserMemoryContextStoryList, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.ListContextStories(ctx)
}

// GetContextStory returns one story, or nil when it is not a consolidated story.
func (s *UserMemoryService) GetContextStory(
	ctx context.Context,
	id string,
) (*store.UserMemoryContextStory, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	id, err := requireID(id, "id")
	if err != nil {
		return nil, err
	}
	return s.repo.GetContextStory(ctx, id)
}

// GetMemoryExtractionTask mirrors the baseline task lookup, metadata
// normalization and dynamic timeout transition.
func (s *UserMemoryService) GetMemoryExtractionTask(
	ctx context.Context,
	taskID string,
) (*MemoryExtractionTask, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID != "" {
		if _, err := uuid.Parse(taskID); err != nil {
			return nil, NewBadRequestError("taskId must be a valid UUID")
		}
	}
	task, err := s.repo.FindMemoryExtractionTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, nil
	}

	metadata := core.NormalizeMemoryExtractionMetadata(task.Metadata)
	status := string(task.Status)
	errValue := task.Error
	totalTopics, hasTotal := core.MemoryExtractionTotalTopics(task.Metadata)
	if core.IsActiveAsyncTaskStatus(status) && hasTotal && totalTopics > 0 {
		timeout := core.UserMemoryExtractionTimeout(totalTopics)
		if s.now().UTC().Sub(task.CreatedAt.UTC()) > timeout {
			name, detail := core.BuildMemoryExtractionTimeoutError(totalTopics)
			timeoutError := map[string]any{
				"name": name,
				"body": map[string]any{"detail": detail},
			}
			if err := s.repo.UpdateMemoryExtractionTask(
				ctx,
				task.ID,
				store.AsyncTaskStatusError,
				timeoutError,
			); err != nil {
				return nil, err
			}
			status = string(store.AsyncTaskStatusError)
			errValue = timeoutError
		}
	}
	return &MemoryExtractionTask{
		ID:       task.ID,
		Status:   status,
		Metadata: metadata,
		Error:    errValue,
	}, nil
}

// RequestMemoryFromChatTopic validates the date range and reports the
// deliberately deferred background workflow capability.
func (s *UserMemoryService) RequestMemoryFromChatTopic(
	_ context.Context,
	from, to *time.Time,
) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := core.ValidateMemoryExtractionRange(from, to); err != nil {
		return NewBadRequestError(err.Error())
	}
	return NewUnimplementedError("memory extraction workflow is not available in native layer 3")
}

func (s *UserMemoryService) ready() error {
	if s == nil || s.repo == nil {
		return NewInternalError(errors.New("user memory service repository is required"))
	}
	return nil
}

func (s *UserMemoryService) ensurePersonalPersonaScope() error {
	if s.actor.HasWorkspace() {
		return NewForbiddenError("Persona is available only in personal scope")
	}
	return nil
}

func normalizeBaseMemoryForLayer(
	base store.CreateUserMemoryInput,
	expectedLayer string,
) (store.CreateUserMemoryInput, error) {
	if base.MemoryLayer != nil {
		normalized, ok := core.NormalizeUserMemoryLayer(*base.MemoryLayer)
		if !ok || normalized == "" {
			return store.CreateUserMemoryInput{}, NewBadRequestError("invalid memory layer")
		}
		if normalized != expectedLayer {
			return store.CreateUserMemoryInput{}, NewBadRequestError(
				"memory_layer must be " + expectedLayer)
		}
		base.MemoryLayer = &normalized
	} else {
		layer := expectedLayer
		base.MemoryLayer = &layer
	}
	normalized, err := normalizeBaseMemory(base, expectedLayer)
	if err != nil {
		return store.CreateUserMemoryInput{}, err
	}
	return normalized, nil
}

func normalizeBaseMemory(
	base store.CreateUserMemoryInput,
	_ string,
) (store.CreateUserMemoryInput, error) {
	if base.MemoryLayer != nil {
		normalized, ok := core.NormalizeUserMemoryLayer(*base.MemoryLayer)
		if !ok {
			return store.CreateUserMemoryInput{}, NewBadRequestError("invalid memory layer")
		}
		if normalized == "" {
			base.MemoryLayer = nil
		} else {
			base.MemoryLayer = &normalized
		}
	}
	if base.State != nil {
		normalized, ok := core.NormalizeUserMemoryState(*base.State)
		if !ok {
			return store.CreateUserMemoryInput{}, NewBadRequestError("invalid memory state")
		}
		if normalized == "" {
			base.State = nil
		} else {
			base.State = &normalized
		}
	}
	return base, nil
}

func normalizeListLimit(limit, fallback int) (int, error) {
	resolved, err := core.NormalizeUserMemoryListLimit(limit, fallback)
	if err != nil {
		return 0, NewBadRequestError(err.Error())
	}
	return resolved, nil
}

func requireID(id, field string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "", NewBadRequestError(field + " is required")
	}
	return trimmed, nil
}

func mapUserMemoryNotFound(err error, message string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return NewNotFoundError(message)
	}
	return err
}
