package wiring

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.AsyncTaskStore = (*AsyncTaskStore)(nil)

// AsyncTaskStore adapts the request-scoped store.AsyncTaskStore to
// app.AsyncTaskStore for the chunk orchestration.
//
// Create/FindByID/Update map the app-layer payloads onto the store primitives
// with the caller's user/workspace scope. FindByID decodes the stored error
// jsonb object into app.AsyncTaskError; SQL NULL, JSON null and non-object
// JSON values map to a nil error. Out-of-scope reads return (nil, nil) and
// out-of-scope updates return store.ErrAsyncTaskNotFound.
//
// The adapter is immutable after construction and safe for concurrent use.
// Build one per authenticated request so the caller and workspace scope are
// never shared across requests.
type AsyncTaskStore struct {
	db    *sql.DB
	actor app.Actor
}

// NewAsyncTaskStore builds an async-task store bound to actor's request scope.
// actor.WorkspaceID empty or whitespace-only selects personal mode, matching
// the baseline AsyncTaskModel constructor.
func NewAsyncTaskStore(db *sql.DB, actor app.Actor) *AsyncTaskStore {
	return &AsyncTaskStore{
		db:    db,
		actor: actor,
	}
}

func (s *AsyncTaskStore) newStore() *store.AsyncTaskStore {
	return store.NewAsyncTaskStore(s.db, store.AsyncTaskStoreOptions{
		UserID:      s.actor.UserID,
		WorkspaceID: workspaceIDPtr(s.actor.WorkspaceID),
	})
}

// Create inserts an async task in the caller's scope and returns its
// database-generated id.
func (s *AsyncTaskStore) Create(
	ctx context.Context,
	params app.AsyncTaskCreateParams,
) (string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s == nil || s.db == nil {
		return "", store.ErrNilDB
	}

	input := store.AsyncTaskCreate{
		Type:     store.AsyncTaskType(params.Type),
		Status:   store.AsyncTaskStatus(params.Status),
		Metadata: params.Metadata,
	}
	if params.ParentID != nil {
		input.ParentID = copyStringPtr(params.ParentID)
	}
	return s.newStore().CreateTask(ctx, input)
}

// FindByID returns the visible async task, or (nil, nil) when it does not
// exist or is outside the caller's scope.
func (s *AsyncTaskStore) FindByID(
	ctx context.Context,
	taskID string,
) (*app.AsyncTaskRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}

	record, err := s.newStore().FindTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	return &app.AsyncTaskRecord{
		ID:     record.ID,
		Status: app.AsyncTaskStatus(record.Status),
		Type:   app.AsyncTaskType(record.Type),
		Error:  mapAsyncTaskError(record.Error),
	}, nil
}

// Update patches the visible async task. Nil fields are not written; a non-nil
// Error is stored as the baseline `{name, body: {detail}}` jsonb object and a
// non-nil Metadata replaces the jsonb metadata map.
func (s *AsyncTaskStore) Update(
	ctx context.Context,
	taskID string,
	params app.AsyncTaskUpdateParams,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.db == nil {
		return store.ErrNilDB
	}

	patch := store.AsyncTaskUpdate{}
	if params.Status != nil {
		patch.Status = store.SetOptional(store.AsyncTaskStatus(*params.Status))
	}
	if params.Error != nil {
		patch.Error = store.SetOptionalAny(params.Error)
	}
	if params.Metadata != nil {
		patch.Metadata = store.SetOptional(params.Metadata)
	}
	if params.Duration != nil {
		duration := *params.Duration
		patch.Duration = store.SetOptional(&duration)
	}
	return s.newStore().UpdateTask(ctx, taskID, patch)
}

// mapAsyncTaskError decodes the store's jsonb error value. Only JSON objects
// represent an AsyncTaskError; SQL NULL, JSON null and scalar/array values map
// to nil. The baseline IAsyncTaskError allows either a structured
// `{detail}` body or a legacy string body; both are accepted.
func mapAsyncTaskError(value any) *app.AsyncTaskError {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	result := &app.AsyncTaskError{}
	if name, ok := object["name"].(string); ok {
		result.Name = name
	}
	switch body := object["body"].(type) {
	case map[string]any:
		if detail, ok := body["detail"].(string); ok {
			result.Body.Detail = detail
		}
	case string:
		result.Body.Detail = body
	}
	return result
}
