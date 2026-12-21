package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// WorkService is the app-layer entry point for Works, their version history
// and project associations (project_works and project_knowledge_bases). It
// binds the verified actor scope and clock to per-request stores; every store
// keeps its own transaction boundary and authorization checks.
type WorkService struct {
	db  *sql.DB
	now func() time.Time
}

// NewWorkService creates a work service over db. ServiceOption is shared with
// LifecycleService so WithClock works identically for all workspace services.
func NewWorkService(db *sql.DB, opts ...ServiceOption) *WorkService {
	probe := &LifecycleService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(probe)
		}
	}
	return &WorkService{db: db, now: probe.now}
}

func validateWorkActor(actor Actor) error {
	if strings.TrimSpace(actor.UserID) == "" {
		return fmt.Errorf("%w: user id is required", store.ErrInvalidInput)
	}
	return nil
}

func (s *WorkService) workStore(actor Actor) *store.WorkStore {
	return store.NewWorkStore(s.db, store.WorkStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

func (s *WorkService) projectWorkStore(actor Actor) *store.ProjectWorkStore {
	return store.NewProjectWorkStore(s.db, store.ProjectWorkStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

func (s *WorkService) projectKnowledgeBaseStore(
	actor Actor,
) *store.ProjectKnowledgeBaseStore {
	return store.NewProjectKnowledgeBaseStore(
		s.db,
		store.ProjectKnowledgeBaseStoreOptions{
			UserID:      strings.TrimSpace(actor.UserID),
			WorkspaceID: projectActorOptions(actor),
			Clock:       s.now,
		},
	)
}

func validateWorkPageLimit(label string, limit, defaultLimit, max int32) (int32, error) {
	if limit < 0 || limit > max {
		return 0, fmt.Errorf("%w: %s limit must be between 0 and %d",
			store.ErrInvalidInput, label, max)
	}
	if limit == 0 {
		return defaultLimit, nil
	}
	return limit, nil
}

// CreateWork inserts one Work identity in caller scope.
func (s *WorkService) CreateWork(
	ctx context.Context,
	actor Actor,
	input store.CreateWorkInput,
) (*store.WorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).Create(ctx, input)
}

// GetWork returns one visible live Work by id.
func (s *WorkService) GetWork(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.WorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).FindByID(ctx, id)
}

// ListWorks lists visible live Works with filters and a keyset cursor.
func (s *WorkService) ListWorks(
	ctx context.Context,
	actor Actor,
	params store.WorkListParams,
) (*store.WorkListPage, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	limit, err := validateWorkPageLimit(
		"work", params.Limit, core.WorkDefaultPageLimit, core.WorkMaxPageLimit,
	)
	if err != nil {
		return nil, err
	}
	params.Limit = limit
	return s.workStore(actor).List(ctx, params)
}

// UpdateWork patches one visible live Work.
func (s *WorkService) UpdateWork(
	ctx context.Context,
	actor Actor,
	id string,
	patch store.WorkUpdate,
) (*store.WorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).Update(ctx, id, patch)
}

// UpdateWorkStatus sets or clears works.status on one visible live Work.
func (s *WorkService) UpdateWorkStatus(
	ctx context.Context,
	actor Actor,
	id string,
	status store.Optional[*string],
) (*store.WorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).UpdateStatus(ctx, id, status)
}

// DeleteWork soft-deletes one visible live Work.
func (s *WorkService) DeleteWork(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	if err := validateWorkActor(actor); err != nil {
		return false, err
	}
	return s.workStore(actor).SoftDelete(ctx, id)
}

// RestoreWork clears the recycle-bin stamps on one trashed Work.
func (s *WorkService) RestoreWork(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.WorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).Restore(ctx, id)
}

// PurgeWork hard-deletes one Work and cascades its versions and bindings.
func (s *WorkService) PurgeWork(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	if err := validateWorkActor(actor); err != nil {
		return false, err
	}
	return s.workStore(actor).Purge(ctx, id)
}

// CreateWorkVersion appends one immutable version to a visible live Work.
func (s *WorkService) CreateWorkVersion(
	ctx context.Context,
	actor Actor,
	input store.CreateWorkVersionInput,
) (*store.CreateWorkVersionResult, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).CreateVersion(ctx, input)
}

// GetWorkVersion resolves one visible Work version by row id or number.
func (s *WorkService) GetWorkVersion(
	ctx context.Context,
	actor Actor,
	workID string,
	versionID string,
	version int32,
) (*store.WorkVersionRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).FindVersion(ctx, workID, versionID, version)
}

// ListWorkVersions returns one visible Work's history with paging and total.
func (s *WorkService) ListWorkVersions(
	ctx context.Context,
	actor Actor,
	workID string,
	limit int32,
	offset int32,
) ([]store.WorkVersionRecord, int64, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, 0, err
	}
	normalized, err := validateWorkPageLimit(
		"work version", limit, core.WorkVersionDefaultPageLimit,
		core.WorkVersionMaxPageLimit,
	)
	if err != nil {
		return nil, 0, err
	}
	return s.workStore(actor).ListVersions(ctx, workID, normalized, offset)
}

// PublishWorkVersion makes one historical version the Work's current
// projection.
func (s *WorkService) PublishWorkVersion(
	ctx context.Context,
	actor Actor,
	workID string,
	version int32,
	status store.Optional[*string],
) (*store.PublishWorkVersionResult, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.workStore(actor).PublishVersion(ctx, workID, version, status)
}

// DeleteWorkVersion removes one non-current version of a visible Work.
func (s *WorkService) DeleteWorkVersion(
	ctx context.Context,
	actor Actor,
	workID string,
	version int32,
) (bool, error) {
	if err := validateWorkActor(actor); err != nil {
		return false, err
	}
	return s.workStore(actor).DeleteVersion(ctx, workID, version)
}

// ListProjectWorks lists the Works curated by one visible project.
func (s *WorkService) ListProjectWorks(
	ctx context.Context,
	actor Actor,
	projectID string,
	limit int32,
	offset int32,
) ([]store.ProjectWorkRecord, int64, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, 0, err
	}
	normalized, err := validateWorkPageLimit(
		"project work", limit, core.ProjectRelationDefaultPageLimit,
		core.ProjectRelationMaxPageLimit,
	)
	if err != nil {
		return nil, 0, err
	}
	return s.projectWorkStore(actor).List(ctx, projectID, normalized, offset)
}

// AddProjectWork associates one visible Work with a writable project.
func (s *WorkService) AddProjectWork(
	ctx context.Context,
	actor Actor,
	input store.AddProjectWorkInput,
) (*store.ProjectWorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.projectWorkStore(actor).Add(ctx, input)
}

// UpdateProjectWork patches one project Work binding's sort_order.
func (s *WorkService) UpdateProjectWork(
	ctx context.Context,
	actor Actor,
	projectID string,
	workID string,
	patch store.UpdateProjectWorkInput,
) (*store.ProjectWorkRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.projectWorkStore(actor).Update(ctx, projectID, workID, patch)
}

// RemoveProjectWork unbinds one Work from a project.
func (s *WorkService) RemoveProjectWork(
	ctx context.Context,
	actor Actor,
	projectID string,
	workID string,
) (bool, error) {
	if err := validateWorkActor(actor); err != nil {
		return false, err
	}
	return s.projectWorkStore(actor).Remove(ctx, projectID, workID)
}

// ListProjectKnowledgeBases lists the knowledge bases bound to one visible
// project.
func (s *WorkService) ListProjectKnowledgeBases(
	ctx context.Context,
	actor Actor,
	projectID string,
	limit int32,
	offset int32,
) ([]store.ProjectKnowledgeBaseRecord, int64, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, 0, err
	}
	normalized, err := validateWorkPageLimit(
		"project knowledge base", limit, core.ProjectRelationDefaultPageLimit,
		core.ProjectRelationMaxPageLimit,
	)
	if err != nil {
		return nil, 0, err
	}
	return s.projectKnowledgeBaseStore(actor).List(ctx, projectID, normalized, offset)
}

// AddProjectKnowledgeBase binds one visible user knowledge base to a writable
// project.
func (s *WorkService) AddProjectKnowledgeBase(
	ctx context.Context,
	actor Actor,
	input store.AddProjectKnowledgeBaseInput,
) (*store.ProjectKnowledgeBaseRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.projectKnowledgeBaseStore(actor).Add(ctx, input)
}

// UpdateProjectKnowledgeBase patches one project knowledge base binding.
func (s *WorkService) UpdateProjectKnowledgeBase(
	ctx context.Context,
	actor Actor,
	projectID string,
	knowledgeBaseID string,
	patch store.UpdateProjectKnowledgeBaseInput,
) (*store.ProjectKnowledgeBaseRecord, error) {
	if err := validateWorkActor(actor); err != nil {
		return nil, err
	}
	return s.projectKnowledgeBaseStore(actor).Update(
		ctx, projectID, knowledgeBaseID, patch,
	)
}

// RemoveProjectKnowledgeBase unbinds one knowledge base from a project.
func (s *WorkService) RemoveProjectKnowledgeBase(
	ctx context.Context,
	actor Actor,
	projectID string,
	knowledgeBaseID string,
) (bool, error) {
	if err := validateWorkActor(actor); err != nil {
		return false, err
	}
	return s.projectKnowledgeBaseStore(actor).Remove(
		ctx, projectID, knowledgeBaseID,
	)
}
