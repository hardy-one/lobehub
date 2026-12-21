package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// GenerationCreator mirrors the baseline topic/batch creator projection.
type GenerationCreator struct {
	ID       string
	Avatar   *string
	FullName *string
	Username *string
}

// GenerationTopicRecord mirrors one public.generation_topics row.
type GenerationTopicRecord struct {
	ID          string
	UserID      string
	Title       *string
	CoverURL    *string
	Type        string
	Visibility  string
	WorkspaceID *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	AccessedAt  time.Time
	Creator     *GenerationCreator
}

// GenerationTaskRecord mirrors the joined async task of one generation.
type GenerationTaskRecord struct {
	ID       *string
	Status   *string
	Error    map[string]any
	Metadata map[string]any
}

// GenerationRecord mirrors one public.generations row with its async task.
type GenerationRecord struct {
	ID                string
	UserID            string
	GenerationBatchID string
	AsyncTaskID       *string
	FileID            *string
	Seed              *int32
	Asset             map[string]any
	CreatedAt         time.Time
	Task              GenerationTaskRecord
}

// GenerationBatchRecord mirrors one public.generation_batches row with its
// creator and generations.
type GenerationBatchRecord struct {
	ID                string
	UserID            string
	GenerationTopicID string
	Provider          string
	Model             string
	Prompt            string
	Width             *int32
	Height            *int32
	Config            map[string]any
	CreatedAt         time.Time
	Creator           *GenerationCreator
	Generations       []GenerationRecord
}

// AsyncTaskRecord mirrors one public.async_tasks row.
type AsyncTaskRecord struct {
	ID          string
	Type        *string
	Status      *string
	Error       map[string]any
	UserID      string
	Duration    *int32
	ParentID    *string
	Metadata    map[string]any
	InferenceID *string
	WorkspaceID *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	AccessedAt  time.Time
}

// BatchCursor is the decoded (created_at, id) keyset for recent batches.
type BatchCursor struct {
	CreatedAt time.Time
	ID        string
}

// TopicCreateInput creates one generation topic.
type TopicCreateInput struct {
	Title      string
	Type       string
	Visibility string
}

// GenerationStore persists the generation / batch / topic / async-task tables
// in one caller scope.
type GenerationStore struct {
	db    *sql.DB
	scope Scope
	now   func() time.Time
}

// NewGenerationStore builds a generation store bound to scope.
func NewGenerationStore(db *sql.DB, scope Scope, opts ...Option) *GenerationStore {
	cfg := newStoreConfig(opts)
	return &GenerationStore{db: db, scope: scope.Normalize(), now: cfg.now}
}

// GetAsyncTask returns one caller-scoped async task.
func (s *GenerationStore) GetAsyncTask(ctx context.Context, id string) (*AsyncTaskRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return nil, fmt.Errorf("%w: async task id must be a valid uuid", ErrInvalidInput)
	}
	args := []any{normalized}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	record, err := scanAsyncTask(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id::text, type, status, error, user_id, duration, created_at,
			updated_at, accessed_at, parent_id::text, metadata, inference_id,
			workspace_id
		FROM async_tasks
		WHERE id = $1::uuid AND %s
		LIMIT 1`, condition), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get async task", err)
	}
	return record, nil
}

// ListAsyncTasksByType returns caller-scoped tasks of one type, newest first.
func (s *GenerationStore) ListAsyncTasksByType(
	ctx context.Context,
	taskType string,
) ([]AsyncTaskRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := []any{taskType}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id::text, type, status, error, user_id, duration, created_at,
			updated_at, accessed_at, parent_id::text, metadata, inference_id,
			workspace_id
		FROM async_tasks
		WHERE type = $1 AND %s
		ORDER BY created_at DESC`, condition), args...)
	if err != nil {
		return nil, mapDBError("list async tasks", err)
	}
	defer rows.Close()
	records := make([]AsyncTaskRecord, 0)
	for rows.Next() {
		record, scanErr := scanAsyncTask(rows)
		if scanErr != nil {
			return nil, mapDBError("scan async task", scanErr)
		}
		records = append(records, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate async tasks", err)
	}
	return records, nil
}

// CheckTimeoutTasks mirrors AsyncTaskModel.checkTimeoutTasks: pending/processing
// tasks older than AsyncTaskTimeout become error with a TaskTimeout payload.
func (s *GenerationStore) CheckTimeoutTasks(ctx context.Context, ids []string) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	normalized := make([]string, 0, len(ids))
	for _, id := range ids {
		parsed, err := normalizeUUID(id)
		if err != nil {
			continue
		}
		normalized = append(normalized, parsed)
	}
	if len(normalized) == 0 {
		return nil
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	cutoff := now.Add(-core.AsyncTaskTimeout)
	errorPayload := []byte(`{"name":"TaskTimeout","body":{"detail":"task is timeout, please try again"}}`)

	args := []any{errorPayload, normalized, cutoff}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE async_tasks
		SET status = 'error', error = $1::jsonb
		WHERE id = ANY($2::uuid[])
			AND status IN ('pending', 'processing')
			AND created_at < $3
			AND %s`, condition), args...); err != nil {
		return mapDBError("check timeout tasks", err)
	}
	return nil
}

// FindGenerationByID returns one caller-scoped generation joined with its async
// task. Ownership requires the generation, its batch and its topic to all be in
// scope (baseline GenerationModel.ownership).
func (s *GenerationStore) FindGenerationByID(
	ctx context.Context,
	id string,
) (*GenerationRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	args := []any{id}
	generationScope := s.scope.condition("g.user_id", "g.workspace_id", &args)
	batchScope := s.scope.condition("b.user_id", "b.workspace_id", &args)
	topicScope := s.scope.visibilityCondition("t.user_id", "t.workspace_id", "t.visibility", &args)
	record, err := scanGeneration(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT g.id, g.user_id, g.generation_batch_id, g.async_task_id::text,
			g.file_id, g.seed, g.asset, g.created_at,
			a.id::text, a.status, a.error, a.metadata
		FROM generations g
		LEFT JOIN async_tasks a ON a.id = g.async_task_id
		WHERE g.id = $1
			AND g.is_deleted IS NOT TRUE
			AND %s
			AND EXISTS (
				SELECT 1 FROM generation_batches b
				JOIN generation_topics t ON t.id = b.generation_topic_id
				WHERE b.id = g.generation_batch_id
					AND b.is_deleted IS NOT TRUE
					AND %s
					AND t.is_deleted IS NOT TRUE
					AND %s
			)
		LIMIT 1`, generationScope, batchScope, topicScope), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find generation", err)
	}
	return record, nil
}

// ListGenerationBatchesByTopic returns the batches of one topic with their
// generations, ordered by created_at ASC (baseline
// queryGenerationBatchesByTopicIdWithGenerations).
func (s *GenerationStore) ListGenerationBatchesByTopic(
	ctx context.Context,
	topicID string,
) ([]GenerationBatchRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return []GenerationBatchRecord{}, nil
	}
	batches, err := s.listBatches(ctx, func(args *[]any) string {
		*args = append(*args, topicID)
		return fmt.Sprintf(" AND b.generation_topic_id = $%d", len(*args))
	}, "b.created_at ASC", nil)
	if err != nil {
		return nil, err
	}
	if len(batches) == 0 {
		return []GenerationBatchRecord{}, nil
	}
	ids := make([]string, len(batches))
	for index, batch := range batches {
		ids[index] = batch.ID
	}
	generations, err := s.listGenerationsByBatchIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for index := range batches {
		batches[index].Generations = generations[batches[index].ID]
		if batches[index].Generations == nil {
			batches[index].Generations = []GenerationRecord{}
		}
	}
	return batches, nil
}

// ListRecentGenerationBatches returns one newest-first page across all topics
// (baseline GenerationBatchModel.queryRecentWithGenerations).
func (s *GenerationStore) ListRecentGenerationBatches(
	ctx context.Context,
	cursor *BatchCursor,
	limit int32,
	topicType string,
) ([]GenerationBatchRecord, *BatchCursor, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, nil, err
	}
	if limit <= 0 {
		limit = core.DefaultRecentBatchLimit
	}
	buildFilter := func(args *[]any) string {
		filter := ""
		if topicType != "" {
			*args = append(*args, topicType)
			filter += fmt.Sprintf(" AND EXISTS (SELECT 1 FROM generation_topics ft WHERE ft.id = b.generation_topic_id AND ft.is_deleted IS NOT TRUE AND ft.type = $%d)", len(*args))
		}
		if cursor != nil {
			*args = append(*args, cursor.CreatedAt.UTC().Truncate(time.Millisecond))
			atPlaceholder := len(*args)
			*args = append(*args, cursor.ID)
			idPlaceholder := len(*args)
			filter += fmt.Sprintf(
				" AND (date_trunc('milliseconds', b.created_at) < $%d OR (date_trunc('milliseconds', b.created_at) = $%d AND b.id < $%d))",
				atPlaceholder, atPlaceholder, idPlaceholder,
			)
		}
		return filter
	}
	batches, err := s.listBatches(ctx, buildFilter,
		"date_trunc('milliseconds', b.created_at) DESC, b.id DESC",
		&limit)
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *BatchCursor
	if int32(len(batches)) > limit {
		batches = batches[:limit]
		last := batches[len(batches)-1]
		nextCursor = &BatchCursor{
			CreatedAt: last.CreatedAt.UTC().Truncate(time.Millisecond),
			ID:        last.ID,
		}
	}
	if len(batches) == 0 {
		return []GenerationBatchRecord{}, nextCursor, nil
	}
	ids := make([]string, len(batches))
	for index, batch := range batches {
		ids[index] = batch.ID
	}
	generations, err := s.listGenerationsByBatchIDs(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	for index := range batches {
		batches[index].Generations = generations[batches[index].ID]
		if batches[index].Generations == nil {
			batches[index].Generations = []GenerationRecord{}
		}
	}
	return batches, nextCursor, nil
}

// ListGenerationTopics returns caller-scoped topics ordered by updated_at DESC.
func (s *GenerationStore) ListGenerationTopics(
	ctx context.Context,
	topicType string,
) ([]GenerationTopicRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := make([]any, 0, 4)
	condition := s.scope.visibilityCondition("t.user_id", "t.workspace_id", "t.visibility", &args)
	typeFilter := ""
	if topicType != "" {
		args = append(args, topicType)
		typeFilter = fmt.Sprintf(" AND t.type = $%d", len(args))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.user_id, t.title, t.cover_url, t.type, t.visibility,
			t.workspace_id, t.created_at, t.updated_at,
			u.id, u.avatar, u.full_name, u.username
		FROM generation_topics t
		LEFT JOIN users u ON u.id = t.user_id
		WHERE t.is_deleted IS NOT TRUE
			AND %s%s
		ORDER BY t.updated_at DESC`, condition, typeFilter), args...)
	if err != nil {
		return nil, mapDBError("list generation topics", err)
	}
	defer rows.Close()
	topics := make([]GenerationTopicRecord, 0)
	for rows.Next() {
		topic, scanErr := scanGenerationTopic(rows)
		if scanErr != nil {
			return nil, mapDBError("scan generation topic", scanErr)
		}
		topics = append(topics, *topic)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate generation topics", err)
	}
	return topics, nil
}

// GetGenerationTopic returns one caller-scoped topic.
func (s *GenerationStore) GetGenerationTopic(
	ctx context.Context,
	id string,
) (*GenerationTopicRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := []any{strings.TrimSpace(id)}
	condition := s.scope.visibilityCondition("t.user_id", "t.workspace_id", "t.visibility", &args)
	topic, err := scanGenerationTopic(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT t.id, t.user_id, t.title, t.cover_url, t.type, t.visibility,
			t.workspace_id, t.created_at, t.updated_at,
			u.id, u.avatar, u.full_name, u.username
		FROM generation_topics t
		LEFT JOIN users u ON u.id = t.user_id
		WHERE t.id = $1 AND t.is_deleted IS NOT TRUE AND %s
		LIMIT 1`, condition), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get generation topic", err)
	}
	return topic, nil
}

// CreateGenerationTopic inserts one topic with a baseline gt_<12> id.
func (s *GenerationStore) CreateGenerationTopic(
	ctx context.Context,
	input TopicCreateInput,
) (*GenerationTopicRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	prefixed, err := kernel.NewPrefixedID(kernel.NamespaceGenerationTopics)
	if err != nil {
		return nil, fmt.Errorf("generate generation topic id: %w", err)
	}
	visibility := input.Visibility
	if visibility == "" {
		if s.scope.IsTeam() {
			visibility = core.VisibilityPrivate
		} else {
			visibility = core.VisibilityPublic
		}
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	topic, err := scanGenerationTopic(s.db.QueryRowContext(ctx, `
		INSERT INTO generation_topics (
			id, user_id, workspace_id, title, type, visibility,
			accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7)
		RETURNING id, user_id, title, cover_url, type, visibility,
			workspace_id, created_at, updated_at,
			NULL::text, NULL::text, NULL::text, NULL::text`,
		string(prefixed), s.scope.UserID, s.scope.workspaceValue(), input.Title,
		core.NormalizeTopicType(input.Type), visibility, now))
	if err != nil {
		return nil, mapDBError("create generation topic", err)
	}
	return topic, nil
}

// UpdateGenerationTopic patches the topic title.
func (s *GenerationStore) UpdateGenerationTopic(
	ctx context.Context,
	id string,
	title Optional[*string],
) (*GenerationTopicRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	args := []any{now}
	sets := []string{"updated_at = $1"}
	if title.Set {
		args = append(args, stringArg(title.Value))
		sets = append(sets, fmt.Sprintf("title = $%d", len(args)))
	}
	args = append(args, strings.TrimSpace(id))
	idPlaceholder := len(args)
	condition := s.scope.visibilityCondition("user_id", "workspace_id", "visibility", &args)
	topic, err := scanGenerationTopic(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE generation_topics
		SET %s
		WHERE id = $%d AND is_deleted IS NOT TRUE AND %s
		RETURNING id, user_id, title, cover_url, type, visibility,
			workspace_id, created_at, updated_at,
			NULL::text, NULL::text, NULL::text, NULL::text`,
		strings.Join(sets, ", "), idPlaceholder, condition), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update generation topic", err)
	}
	return topic, nil
}

// SetGenerationTopicVisibility flips visibility for the creator's row, guarded
// by the previous visibility so concurrent calls stay idempotent.
func (s *GenerationStore) SetGenerationTopicVisibility(
	ctx context.Context,
	id, visibility, fromVisibility string,
) (bool, error) {
	if err := s.prepare(ctx); err != nil {
		return false, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	args := []any{visibility, now, strings.TrimSpace(id), s.scope.UserID, fromVisibility}
	condition := s.scope.visibilityCondition("user_id", "workspace_id", "visibility", &args)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE generation_topics
		SET visibility = $1, updated_at = $2
		WHERE id = $3 AND user_id = $4 AND visibility = $5
			AND is_deleted IS NOT TRUE AND %s`, condition), args...)
	if err != nil {
		return false, mapDBError("set generation topic visibility", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read visibility rows affected", err)
	}
	return affected > 0, nil
}

// IsWorkspaceOwner reports whether userID is the workspace's primary owner.
// The baseline workspace owner role resolves to the primary owner (legacy
// non-primary "owner" labels normalize to admin in workspace core).
func (s *GenerationStore) IsWorkspaceOwner(
	ctx context.Context,
	workspaceID, userID string,
) (bool, error) {
	if err := requireDB(s.db); err != nil {
		return false, err
	}
	if err := checkContext(ctx); err != nil {
		return false, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return false, nil
	}
	var ownerID string
	err := s.db.QueryRowContext(ctx,
		`SELECT primary_owner_id FROM workspaces WHERE id = $1`, workspaceID).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check workspace owner", err)
	}
	return ownerID == userID, nil
}

func (s *GenerationStore) listBatches(
	ctx context.Context,
	buildFilter func(args *[]any) string,
	orderBy string,
	limit *int32,
) ([]GenerationBatchRecord, error) {
	args := make([]any, 0, 8)
	batchScope := s.scope.condition("b.user_id", "b.workspace_id", &args)
	topicScope := s.scope.visibilityCondition("t.user_id", "t.workspace_id", "t.visibility", &args)
	extraFilter := buildFilter(&args)
	query := fmt.Sprintf(`
		SELECT b.id, b.user_id, b.generation_topic_id, b.provider, b.model,
			b.prompt, b.width, b.height, b.config, b.created_at,
			u.id, u.avatar, u.full_name, u.username
		FROM generation_batches b
		LEFT JOIN users u ON u.id = b.user_id
		WHERE b.is_deleted IS NOT TRUE
			AND %s
			AND EXISTS (
				SELECT 1 FROM generation_topics t
				WHERE t.id = b.generation_topic_id
					AND t.is_deleted IS NOT TRUE
					AND %s
			)%s
		ORDER BY %s`, batchScope, topicScope, extraFilter, orderBy)
	if limit != nil {
		args = append(args, *limit+1)
		query += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("list generation batches", err)
	}
	defer rows.Close()
	batches := make([]GenerationBatchRecord, 0)
	for rows.Next() {
		batch, scanErr := scanGenerationBatch(rows)
		if scanErr != nil {
			return nil, mapDBError("scan generation batch", scanErr)
		}
		batches = append(batches, *batch)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate generation batches", err)
	}
	return batches, nil
}

func (s *GenerationStore) listGenerationsByBatchIDs(
	ctx context.Context,
	batchIDs []string,
) (map[string][]GenerationRecord, error) {
	if len(batchIDs) == 0 {
		return map[string][]GenerationRecord{}, nil
	}
	args := []any{batchIDs}
	generationScope := s.scope.condition("g.user_id", "g.workspace_id", &args)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT g.id, g.user_id, g.generation_batch_id, g.async_task_id::text,
			g.file_id, g.seed, g.asset, g.created_at,
			a.id::text, a.status, a.error, a.metadata
		FROM generations g
		LEFT JOIN async_tasks a ON a.id = g.async_task_id
		WHERE g.generation_batch_id = ANY($1::text[])
			AND g.is_deleted IS NOT TRUE
			AND %s
		ORDER BY g.created_at ASC, g.id ASC`, generationScope), args...)
	if err != nil {
		return nil, mapDBError("list generations", err)
	}
	defer rows.Close()
	byBatch := make(map[string][]GenerationRecord)
	for rows.Next() {
		generation, scanErr := scanGeneration(rows)
		if scanErr != nil {
			return nil, mapDBError("scan generation", scanErr)
		}
		byBatch[generation.GenerationBatchID] = append(
			byBatch[generation.GenerationBatchID], *generation)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate generations", err)
	}
	return byBatch, nil
}

func (s *GenerationStore) prepare(ctx context.Context) error {
	if err := requireDB(s.db); err != nil {
		return err
	}
	if err := checkContext(ctx); err != nil {
		return err
	}
	return s.scope.Validate()
}

func scanAsyncTask(row rowScanner) (*AsyncTaskRecord, error) {
	var (
		record      AsyncTaskRecord
		taskType    sql.NullString
		status      sql.NullString
		errorRaw    []byte
		duration    sql.NullInt32
		parentID    sql.NullString
		metadataRaw []byte
		inferenceID sql.NullString
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&record.ID, &taskType, &status, &errorRaw, &record.UserID, &duration,
		&record.CreatedAt, &record.UpdatedAt, &record.AccessedAt, &parentID,
		&metadataRaw, &inferenceID, &workspaceID,
	); err != nil {
		return nil, err
	}
	var err error
	if record.Error, err = decodeJSONObject(errorRaw); err != nil {
		return nil, fmt.Errorf("decode async task error: %w", err)
	}
	if record.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, fmt.Errorf("decode async task metadata: %w", err)
	}
	record.Type = nullableString(taskType)
	record.Status = nullableString(status)
	record.Duration = nullableInt32(duration)
	record.ParentID = nullableString(parentID)
	record.InferenceID = nullableString(inferenceID)
	record.WorkspaceID = nullableString(workspaceID)
	record.CreatedAt = record.CreatedAt.UTC()
	record.UpdatedAt = record.UpdatedAt.UTC()
	record.AccessedAt = record.AccessedAt.UTC()
	return &record, nil
}

func scanGeneration(row rowScanner) (*GenerationRecord, error) {
	var (
		record       GenerationRecord
		asyncTaskID  sql.NullString
		fileID       sql.NullString
		seed         sql.NullInt32
		assetRaw     []byte
		taskID       sql.NullString
		taskStatus   sql.NullString
		taskErrorRaw []byte
		taskMetaRaw  []byte
	)
	if err := row.Scan(
		&record.ID, &record.UserID, &record.GenerationBatchID, &asyncTaskID,
		&fileID, &seed, &assetRaw, &record.CreatedAt,
		&taskID, &taskStatus, &taskErrorRaw, &taskMetaRaw,
	); err != nil {
		return nil, err
	}
	var err error
	if record.Asset, err = decodeJSONObject(assetRaw); err != nil {
		return nil, fmt.Errorf("decode generation asset: %w", err)
	}
	if record.Task.Error, err = decodeJSONObject(taskErrorRaw); err != nil {
		return nil, fmt.Errorf("decode generation task error: %w", err)
	}
	if record.Task.Metadata, err = decodeJSONObject(taskMetaRaw); err != nil {
		return nil, fmt.Errorf("decode generation task metadata: %w", err)
	}
	record.AsyncTaskID = nullableString(asyncTaskID)
	record.FileID = nullableString(fileID)
	record.Seed = nullableInt32(seed)
	record.Task.ID = nullableString(taskID)
	record.Task.Status = nullableString(taskStatus)
	record.CreatedAt = record.CreatedAt.UTC()
	return &record, nil
}

func scanGenerationBatch(row rowScanner) (*GenerationBatchRecord, error) {
	var (
		record    GenerationBatchRecord
		width     sql.NullInt32
		height    sql.NullInt32
		configRaw []byte
		creatorID sql.NullString
		avatar    sql.NullString
		fullName  sql.NullString
		username  sql.NullString
	)
	if err := row.Scan(
		&record.ID, &record.UserID, &record.GenerationTopicID, &record.Provider,
		&record.Model, &record.Prompt, &width, &height, &configRaw,
		&record.CreatedAt, &creatorID, &avatar, &fullName, &username,
	); err != nil {
		return nil, err
	}
	var err error
	if record.Config, err = decodeJSONObject(configRaw); err != nil {
		return nil, fmt.Errorf("decode generation batch config: %w", err)
	}
	record.Width = nullableInt32(width)
	record.Height = nullableInt32(height)
	record.CreatedAt = record.CreatedAt.UTC()
	record.Creator = &GenerationCreator{
		ID:       stringValue(creatorID),
		Avatar:   nullableString(avatar),
		FullName: nullableString(fullName),
		Username: nullableString(username),
	}
	if record.Creator.ID == "" {
		record.Creator.ID = record.UserID
	}
	return &record, nil
}

func scanGenerationTopic(row rowScanner) (*GenerationTopicRecord, error) {
	var (
		record      GenerationTopicRecord
		title       sql.NullString
		coverURL    sql.NullString
		workspaceID sql.NullString
		creatorID   sql.NullString
		avatar      sql.NullString
		fullName    sql.NullString
		username    sql.NullString
	)
	if err := row.Scan(
		&record.ID, &record.UserID, &title, &coverURL, &record.Type,
		&record.Visibility, &workspaceID, &record.CreatedAt, &record.UpdatedAt,
		&creatorID, &avatar, &fullName, &username,
	); err != nil {
		return nil, err
	}
	record.Title = nullableString(title)
	record.CoverURL = nullableString(coverURL)
	record.WorkspaceID = nullableString(workspaceID)
	record.CreatedAt = record.CreatedAt.UTC()
	record.UpdatedAt = record.UpdatedAt.UTC()
	record.Creator = &GenerationCreator{
		ID:       stringValue(creatorID),
		Avatar:   nullableString(avatar),
		FullName: nullableString(fullName),
		Username: nullableString(username),
	}
	if record.Creator.ID == "" {
		record.Creator.ID = record.UserID
	}
	return &record, nil
}

func normalizeUUID(raw string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	return parsed.String(), nil
}
