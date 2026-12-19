package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AsyncTaskStatus mirrors AsyncTaskStatus in packages/types/src/asyncTask.ts.
type AsyncTaskStatus string

const (
	AsyncTaskStatusError      AsyncTaskStatus = "error"
	AsyncTaskStatusPending    AsyncTaskStatus = "pending"
	AsyncTaskStatusProcessing AsyncTaskStatus = "processing"
	AsyncTaskStatusSuccess    AsyncTaskStatus = "success"
)

// AsyncTaskType mirrors AsyncTaskType in packages/types/src/asyncTask.ts.
type AsyncTaskType string

const (
	AsyncTaskTypeChunking                 AsyncTaskType = "chunk"
	AsyncTaskTypeDataExport               AsyncTaskType = "data_export"
	AsyncTaskTypeEmbedding                AsyncTaskType = "embedding"
	AsyncTaskTypeImageGeneration          AsyncTaskType = "image_generation"
	AsyncTaskTypeLinearIssueSync          AsyncTaskType = "linear_issue_sync"
	AsyncTaskTypeMusicGeneration          AsyncTaskType = "music_generation"
	AsyncTaskTypeUserMemoryExtractionHour AsyncTaskType = "user_memory_extraction:hourly"
	AsyncTaskTypeUserMemoryExtractionChat AsyncTaskType = "user_memory_extraction:chat_topic"
	AsyncTaskTypeVideoGeneration          AsyncTaskType = "video_generation"
)

// ErrAsyncTaskNotFound reports that an async task does not exist or is
// outside the caller's read/write scope.
var ErrAsyncTaskNotFound = fmt.Errorf("%w: async task", ErrNotFound)

// AsyncTaskStoreOptions configures a per-request AsyncTaskStore.
type AsyncTaskStoreOptions struct {
	// UserID is the authenticated caller. It is always written as user_id.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// Clock supplies timestamps written by CreateTask/UpdateTask. It defaults
	// to time.Now.
	Clock func() time.Time
}

// AsyncTaskStore reads and writes public.async_tasks for one caller and
// scope.
//
// An AsyncTaskStore is immutable after construction and safe for concurrent
// use. Construct one per request so caller and workspace options never leak
// across requests.
type AsyncTaskStore struct {
	db    *sql.DB
	scope readScope
	clock func() time.Time
}

// NewAsyncTaskStore creates a per-request async task store. A nil db is
// accepted so callers can build a store unconditionally; all operations then
// return ErrNilDB.
func NewAsyncTaskStore(db *sql.DB, opts AsyncTaskStoreOptions) *AsyncTaskStore {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	return &AsyncTaskStore{
		db:    db,
		scope: makeReadScope(opts.UserID, opts.WorkspaceID, CallerAgentVisibilityPrivate),
		clock: clock,
	}
}

const asyncTaskColumns = `id, user_id, workspace_id, type, status, error,
	parent_id, metadata, inference_id, duration, created_at, updated_at, accessed_at`

// AsyncTaskRecord is the full projection of a public.async_tasks row.
//
// SQL NULL string columns map to "". Error and Metadata decode the stored
// jsonb value: SQL NULL and JSON null both yield nil, while JSON objects yield
// maps. Duration is nil for SQL NULL. type/status are text columns in the
// schema; their constant types are defined above alongside the baseline enums.
type AsyncTaskRecord struct {
	ID          string
	UserID      string
	WorkspaceID string
	Type        AsyncTaskType
	Status      AsyncTaskStatus
	Error       any
	ParentID    string
	Metadata    map[string]any
	InferenceID string
	Duration    *int
	CreatedAt   time.Time
	UpdatedAt   time.Time
	AccessedAt  time.Time
}

// AsyncTaskCreate mirrors AsyncTaskModel.create's accepted fields
// (type | status | metadata | parentId). UserID and WorkspaceID always come
// from the store scope.
type AsyncTaskCreate struct {
	Type     AsyncTaskType
	Status   AsyncTaskStatus
	Metadata map[string]any
	ParentID *string
}

// AsyncTaskUpdate is the patch accepted by AsyncTaskStore.UpdateTask.
//
// Optional distinguishes an omitted field from an explicit NULL/clear. Empty
// Type/Status write SQL NULL to the nullable text columns. Set Error with
// SetOptionalAny and clear it with ClearOptionalAny. Metadata is NOT NULL in
// the baseline schema, so ClearOptional metadata surfaces as a WriteError.
type AsyncTaskUpdate struct {
	Type        Optional[AsyncTaskType]
	Status      Optional[AsyncTaskStatus]
	Error       Optional[any]
	ParentID    Optional[*string]
	Metadata    Optional[map[string]any]
	InferenceID Optional[*string]
	Duration    Optional[*int]
	AccessedAt  Optional[*time.Time]
	CreatedAt   Optional[*time.Time]
}

// CreateTask inserts an async task in the caller's scope and returns the
// database-generated uuid. Metadata defaults to {} when omitted, matching the
// schema default and AsyncTaskModel.create. Timestamps are taken from the
// injected clock.
func (s *AsyncTaskStore) CreateTask(
	ctx context.Context,
	input AsyncTaskCreate,
) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}

	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadataArg, err := encodeJSONArg("metadata", metadata)
	if err != nil {
		return "", err
	}

	var workspaceArg any
	if s.scope.kind != scopePersonal {
		workspaceArg = s.scope.workspaceID
	}
	now := s.clock().UTC()

	var id string
	err = s.db.QueryRowContext(
		ctx,
		`INSERT INTO async_tasks (
			type, status, user_id, workspace_id, parent_id, metadata,
			created_at, updated_at, accessed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id`,
		nullableText(string(input.Type)),
		nullableText(string(input.Status)),
		s.scope.userID,
		workspaceArg,
		nullableString(input.ParentID),
		metadataArg,
		now,
		now,
		now,
	).Scan(&id)
	if err != nil {
		return "", mapWriteError("create async task", ctx, err)
	}
	return id, nil
}

// FindTaskByID returns the async task in the caller's ownership scope, or
// (nil, nil) when it does not exist or is outside scope. Database and context
// errors are wrapped with %w and are never converted into not-found.
func (s *AsyncTaskStore) FindTaskByID(
	ctx context.Context,
	taskID string,
) (*AsyncTaskRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, taskID)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM async_tasks
		 WHERE id = $1
			AND (%s)
		 LIMIT 1`,
		asyncTaskColumns, scopeSQL,
	)

	rec, err := scanAsyncTask(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find async task by id: %w", err)
	}
	return rec, nil
}

// FindActiveTaskByType returns the newest pending/processing task of one type
// in the caller's scope, or (nil, nil) when none exists.
func (s *AsyncTaskStore) FindActiveTaskByType(
	ctx context.Context,
	taskType AsyncTaskType,
) (*AsyncTaskRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}

	scopeSQL, scopeArgs := s.scope.buildPredicate(2, "user_id", "workspace_id", "")
	args := append([]any{string(taskType)}, scopeArgs...)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM async_tasks
		 WHERE type = $1
			AND status IN ('pending', 'processing')
			AND (%s)
		 ORDER BY created_at DESC
		 LIMIT 1`,
		asyncTaskColumns, scopeSQL,
	)

	rec, err := scanAsyncTask(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: find active async task by type: %w", err)
	}
	return rec, nil
}

// UpdateTask applies patch within the caller's ownership scope and always
// refreshes updated_at. Missing and out-of-scope tasks return
// ErrAsyncTaskNotFound instead of being reported as success.
func (s *AsyncTaskStore) UpdateTask(
	ctx context.Context,
	taskID string,
	patch AsyncTaskUpdate,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}

	sets := make([]string, 0, 10)
	args := []any{taskID}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}

	if patch.Type.Set {
		add("type", nullableText(string(patch.Type.Value)))
	}
	if patch.Status.Set {
		add("status", nullableText(string(patch.Status.Value)))
	}
	if patch.Error.Set {
		encoded, err := encodeJSONArg("error", patch.Error.Value)
		if err != nil {
			return err
		}
		add("error", encoded)
	}
	if patch.ParentID.Set {
		add("parent_id", nullableString(patch.ParentID.Value))
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONArg("metadata", patch.Metadata.Value)
		if err != nil {
			return err
		}
		add("metadata", encoded)
	}
	if patch.InferenceID.Set {
		add("inference_id", nullableString(patch.InferenceID.Value))
	}
	if patch.Duration.Set {
		var duration any
		if patch.Duration.Value != nil {
			duration = *patch.Duration.Value
		}
		add("duration", duration)
	}
	if patch.AccessedAt.Set {
		add("accessed_at", nullableTime(patch.AccessedAt.Value))
	}
	if patch.CreatedAt.Set {
		add("created_at", nullableTime(patch.CreatedAt.Value))
	}
	add("updated_at", s.clock().UTC())

	scopeSQL, scopeArgs := s.scope.buildPredicate(
		len(args)+1,
		"user_id",
		"workspace_id",
		"",
	)
	args = append(args, scopeArgs...)
	query := fmt.Sprintf(
		`UPDATE async_tasks
		 SET %s
		 WHERE id = $1
			AND (%s)
		 RETURNING id`,
		strings.Join(sets, ", "), scopeSQL,
	)

	var updatedID string
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAsyncTaskNotFound
	}
	if err != nil {
		return mapWriteError("update async task", ctx, err)
	}
	return nil
}

func scanAsyncTask(row rowScanner) (*AsyncTaskRecord, error) {
	var (
		rec         AsyncTaskRecord
		workspaceID sql.NullString
		taskType    sql.NullString
		status      sql.NullString
		errorRaw    []byte
		parentID    sql.NullString
		metadataRaw []byte
		inferenceID sql.NullString
		duration    sql.NullInt64
	)
	err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&workspaceID,
		&taskType,
		&status,
		&errorRaw,
		&parentID,
		&metadataRaw,
		&inferenceID,
		&duration,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.AccessedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rec.WorkspaceID = workspaceID.String
	rec.Type = AsyncTaskType(taskType.String)
	rec.Status = AsyncTaskStatus(status.String)
	rec.Error = decodeJSONValue(errorRaw)
	rec.ParentID = parentID.String
	rec.Metadata = decodeMetadata(metadataRaw)
	rec.InferenceID = inferenceID.String
	if duration.Valid {
		value := int(duration.Int64)
		rec.Duration = &value
	}
	return &rec, nil
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}
