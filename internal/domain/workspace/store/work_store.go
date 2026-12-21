package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const maxWorkVersionCreateRetries = 5

// WorkStore is the PostgreSQL store for public.works and public.work_versions.
// It is immutable after construction and safe for concurrent use; construct
// one per request from the verified actor scope.
type WorkStore struct {
	db    *sql.DB
	scope workScope
	now   func() time.Time
}

// NewWorkStore creates a per-request WorkStore. A nil db is accepted; every
// operation then returns ErrNilDB.
func NewWorkStore(db *sql.DB, opts WorkStoreOptions) *WorkStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &WorkStore{
		db:    db,
		scope: newWorkScope(opts.UserID, opts.WorkspaceID),
		now:   now,
	}
}

func (s *WorkStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func nullableWorkspaceArg(workspaceID string) any {
	if workspaceID == "" {
		return nil
	}
	return workspaceID
}

func validateCreateWorkInput(input *CreateWorkInput) error {
	input.ID = strings.TrimSpace(input.ID)
	input.Type = strings.TrimSpace(input.Type)
	input.ResourceType = strings.TrimSpace(input.ResourceType)
	input.ToolName = strings.TrimSpace(input.ToolName)
	input.ToolIdentifier = strings.TrimSpace(input.ToolIdentifier)
	switch {
	case input.Type == "":
		return fmt.Errorf("%w: work type is required", ErrInvalidInput)
	case !core.WithinRuneLimit(input.Type, core.WorkMaxTypeLength):
		return fmt.Errorf("%w: work type is too long", ErrInvalidInput)
	case input.ResourceType == "":
		return fmt.Errorf("%w: resource type is required", ErrInvalidInput)
	case !core.WithinRuneLimit(input.ResourceType, core.WorkMaxResourceTypeLength):
		return fmt.Errorf("%w: resource type is too long", ErrInvalidInput)
	case input.ToolName == "":
		return fmt.Errorf("%w: tool name is required", ErrInvalidInput)
	case !core.WithinRuneLimit(input.ToolName, core.WorkMaxToolNameLength):
		return fmt.Errorf("%w: tool name is too long", ErrInvalidInput)
	case input.ToolIdentifier == "":
		return fmt.Errorf("%w: tool identifier is required", ErrInvalidInput)
	case !core.WithinRuneLimit(input.ToolIdentifier, core.WorkMaxToolIdentifierLength):
		return fmt.Errorf("%w: tool identifier is too long", ErrInvalidInput)
	}

	input.ResourceID = trimCreateString(input.ResourceID)
	if input.ResourceID != nil && !core.WithinRuneLimit(*input.ResourceID, core.WorkMaxResourceIDLength) {
		return fmt.Errorf("%w: resource id is too long", ErrInvalidInput)
	}
	input.Identifier = trimCreateString(input.Identifier)
	if input.Identifier != nil && !core.WithinRuneLimit(*input.Identifier, core.WorkMaxIdentifierLength) {
		return fmt.Errorf("%w: identifier is too long", ErrInvalidInput)
	}
	input.Status = trimCreateString(input.Status)
	input.URL = trimCreateString(input.URL)
	if input.URL != nil && !core.WithinRuneLimit(*input.URL, core.WorkMaxURLLength) {
		return fmt.Errorf("%w: url is too long", ErrInvalidInput)
	}
	input.OriginTopicID = trimCreateString(input.OriginTopicID)
	input.OriginThreadID = trimCreateString(input.OriginThreadID)
	input.OriginAgentID = trimCreateString(input.OriginAgentID)
	input.Visibility = core.NormalizeWorkVisibility(input.Visibility)
	if !core.IsWorkVisibility(input.Visibility) {
		return fmt.Errorf("%w: work visibility must be private or public", ErrInvalidInput)
	}
	return nil
}

func validateCreateWorkVersionInput(input *CreateWorkVersionInput) error {
	input.WorkID = strings.TrimSpace(input.WorkID)
	if input.WorkID == "" {
		return fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	input.ChangeType = core.NormalizeWorkVersionChangeType(input.ChangeType)
	if !core.IsWorkVersionChangeType(input.ChangeType) {
		return fmt.Errorf("%w: change type must be created or updated", ErrInvalidInput)
	}
	input.ToolName = strings.TrimSpace(input.ToolName)
	input.ToolIdentifier = strings.TrimSpace(input.ToolIdentifier)
	switch {
	case input.ToolName == "":
		return fmt.Errorf("%w: tool name is required", ErrInvalidInput)
	case !core.WithinRuneLimit(input.ToolName, core.WorkMaxToolNameLength):
		return fmt.Errorf("%w: tool name is too long", ErrInvalidInput)
	case input.ToolIdentifier == "":
		return fmt.Errorf("%w: tool identifier is required", ErrInvalidInput)
	case !core.WithinRuneLimit(input.ToolIdentifier, core.WorkMaxToolIdentifierLength):
		return fmt.Errorf("%w: tool identifier is too long", ErrInvalidInput)
	}
	input.Identifier = trimCreateString(input.Identifier)
	if input.Identifier != nil && !core.WithinRuneLimit(*input.Identifier, core.WorkMaxIdentifierLength) {
		return fmt.Errorf("%w: identifier is too long", ErrInvalidInput)
	}
	input.Status = trimCreateString(input.Status)
	input.URL = trimCreateString(input.URL)
	if input.URL != nil && !core.WithinRuneLimit(*input.URL, core.WorkMaxURLLength) {
		return fmt.Errorf("%w: url is too long", ErrInvalidInput)
	}
	input.TopicID = trimCreateString(input.TopicID)
	input.ThreadID = trimCreateString(input.ThreadID)
	input.MessageID = trimCreateString(input.MessageID)
	input.RootOperationID = trimCreateString(input.RootOperationID)
	input.ToolCallID = trimCreateString(input.ToolCallID)
	input.AgentID = trimCreateString(input.AgentID)
	input.CumulativeCost = trimCreateString(input.CumulativeCost)
	if input.CumulativeCost != nil &&
		!core.WithinRuneLimit(*input.CumulativeCost, core.WorkMaxCumulativeCostLength) {
		return fmt.Errorf("%w: cumulative cost is too long", ErrInvalidInput)
	}
	return nil
}

// Create inserts one Work identity in caller scope.
func (s *WorkStore) Create(ctx context.Context, input CreateWorkInput) (*WorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("create work", ctx); err != nil {
		return nil, err
	}
	if err := validateCreateWorkInput(&input); err != nil {
		return nil, err
	}
	if err := mapWorkError("authorize create work", ctx, s.scope.authorize(ctx, s.db, true)); err != nil {
		return nil, err
	}
	id := input.ID
	if id == "" {
		generated, err := kernel.NewPrefixedID(kernel.NamespaceWorks)
		if err != nil {
			return nil, fmt.Errorf("workspace/store: generate work id: %w", err)
		}
		id = generated.String()
	}
	metadataArg, err := optionalJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	now := s.now()
	record, err := scanWork(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO works (
			id, type, resource_type, resource_id, title, description, identifier,
			status, url, tool_name, tool_identifier, origin_topic_id,
			origin_thread_id, origin_agent_id, user_id, workspace_id, visibility,
			metadata, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
			$16, $17, $18::jsonb, $19, $19
		)
		RETURNING %s`, workColumns),
		id,
		input.Type,
		input.ResourceType,
		nullableStringArg(input.ResourceID),
		nullableStringArg(input.Title),
		nullableStringArg(input.Description),
		nullableStringArg(input.Identifier),
		nullableStringArg(input.Status),
		nullableStringArg(input.URL),
		input.ToolName,
		input.ToolIdentifier,
		nullableStringArg(input.OriginTopicID),
		nullableStringArg(input.OriginThreadID),
		nullableStringArg(input.OriginAgentID),
		s.scope.userID,
		nullableWorkspaceArg(s.scope.workspaceID),
		input.Visibility,
		metadataArg,
		now,
	))
	if err != nil {
		return nil, mapWorkError("create work", ctx, err)
	}
	return record, nil
}

// FindByID returns one visible live Work, or (nil, nil) when it is missing,
// trashed or outside the caller's scope/visibility.
func (s *WorkStore) FindByID(ctx context.Context, id string) (*WorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find work", ctx); err != nil {
		return nil, err
	}
	if err := mapWorkError("authorize find work", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	record, err := s.scope.findWork(ctx, s.db, id, false, false)
	if err != nil {
		return nil, mapWorkError("find work", ctx, err)
	}
	return record, nil
}

func normalizeListFilter(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// List returns one keyset page of visible live Works ordered by updated_at DESC
// and id DESC.
func (s *WorkStore) List(ctx context.Context, params WorkListParams) (*WorkListPage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("list works", ctx); err != nil {
		return nil, err
	}
	if params.Limit < 0 || params.Limit > core.WorkMaxPageLimit {
		return nil, fmt.Errorf("%w: limit must be between 0 and %d", ErrInvalidInput, core.WorkMaxPageLimit)
	}
	limit := int(params.Limit)
	if limit == 0 {
		limit = core.WorkDefaultPageLimit
	}
	if params.Visibility != nil {
		visibility := core.NormalizeWorkVisibility(*params.Visibility)
		if !core.IsWorkVisibility(visibility) {
			return nil, fmt.Errorf("%w: work visibility must be private or public", ErrInvalidInput)
		}
		params.Visibility = &visibility
	}
	params.Type = normalizeListFilter(params.Type)
	params.ResourceType = normalizeListFilter(params.ResourceType)
	params.Status = normalizeListFilter(params.Status)
	params.OriginTopicID = normalizeListFilter(params.OriginTopicID)
	params.OriginAgentID = normalizeListFilter(params.OriginAgentID)
	if err := mapWorkError("authorize list works", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}

	b := &workSQLBuilder{}
	clauses := []string{s.scope.ownershipSQL(b, "", true)}
	allowedTypes := core.ResolveAllowedWorkTypes(
		params.IncludeFileWorks,
		params.IncludeArtboardWorks,
		params.IncludeLiveReportWorks,
	)
	allowedArgs := make([]any, 0, len(allowedTypes))
	for _, workType := range allowedTypes {
		allowedArgs = append(allowedArgs, workType)
	}
	clauses = append(clauses, "type = ANY("+b.bind(allowedArgs)+")")
	clauses = append(clauses, workResourceLiveFilterSQL())
	if params.Type != nil {
		clauses = append(clauses, "type = "+b.bind(*params.Type))
	}
	if params.ResourceType != nil {
		clauses = append(clauses, "resource_type = "+b.bind(*params.ResourceType))
	}
	if params.Visibility != nil {
		clauses = append(clauses, "visibility = "+b.bind(*params.Visibility))
	}
	if params.Status != nil {
		clauses = append(clauses, "status = "+b.bind(*params.Status))
	}
	if params.OriginTopicID != nil {
		clauses = append(clauses, "origin_topic_id = "+b.bind(*params.OriginTopicID))
	}
	if params.OriginAgentID != nil {
		clauses = append(clauses, "origin_agent_id = "+b.bind(*params.OriginAgentID))
	}
	if search := strings.TrimSpace(params.Search); search != "" {
		pattern := "%" + escapeLikePattern(search) + "%"
		patternArg := b.bind(pattern)
		clauses = append(clauses, fmt.Sprintf(
			"(COALESCE(title, '') ILIKE %[1]s OR COALESCE(description, '') ILIKE %[1]s OR COALESCE(identifier, '') ILIKE %[1]s)",
			patternArg,
		))
	}
	if cursorTime, cursorID, ok := decodeWorkCursor(params.Cursor); ok {
		timeArg := b.bind(cursorTime)
		idArg := b.bind(cursorID)
		clauses = append(clauses, fmt.Sprintf(
			"(updated_at < %s OR (updated_at = %s AND id < %s))",
			timeArg, timeArg, idArg,
		))
	}
	limitArg := b.bind(int64(limit) + 1)

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works
		WHERE %s
		ORDER BY updated_at DESC, id DESC
		LIMIT %s`,
		workColumns, strings.Join(clauses, " AND "), limitArg,
	), b.args...)
	if err != nil {
		return nil, mapWorkError("list works", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]WorkRecord, 0, limit+1)
	for rows.Next() {
		record, scanErr := scanWork(rows)
		if scanErr != nil {
			return nil, mapWorkError("scan work", ctx, scanErr)
		}
		items = append(items, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWorkError("iterate works", ctx, err)
	}

	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	nextCursor := ""
	if hasMore && len(items) > 0 {
		nextCursor = encodeWorkCursor(&items[len(items)-1])
	}
	return &WorkListPage{Items: items, NextCursor: nextCursor}, nil
}

// workResourceLiveFilterSQL mirrors WorkModel's resourceLiveFilter: orphaned
// Works whose backing task/document/file/artboard/live report is gone are
// hidden from the workspace gallery instead of rendering as dead cards.
func workResourceLiveFilterSQL() string {
	return `CASE resource_type
		WHEN 'task' THEN EXISTS (
			SELECT 1 FROM tasks t
			WHERE t.id = works.resource_id AND t.is_deleted IS NOT TRUE
		)
		WHEN 'artboard' THEN EXISTS (
			SELECT 1 FROM artboards a WHERE a.id = works.resource_id
		)
		WHEN 'live_report' THEN EXISTS (
			SELECT 1 FROM live_surfaces ls WHERE ls.id = works.resource_id
		)
		WHEN 'document' THEN EXISTS (
			SELECT 1 FROM documents d
			WHERE d.id = works.resource_id
				AND d.is_deleted IS NOT TRUE AND d.deleted_at IS NULL
		)
		WHEN 'file' THEN COALESCE(
			(SELECT metadata ->> 'fileId' FROM work_versions wv WHERE wv.id = works.current_version_id),
			''
		) = '' OR EXISTS (
			SELECT 1 FROM files f
			WHERE f.id = (
				SELECT metadata ->> 'fileId' FROM work_versions wv WHERE wv.id = works.current_version_id
			)
			AND f.is_deleted IS NOT TRUE AND f.deleted_at IS NULL
		)
		ELSE TRUE
	END`
}

// Update patches one visible live Work.
func (s *WorkStore) Update(
	ctx context.Context,
	id string,
	patch WorkUpdate,
) (*WorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update work", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	if patch.Visibility.Set {
		visibility := core.NormalizeWorkVisibility(patch.Visibility.Value)
		if !core.IsWorkVisibility(visibility) {
			return nil, fmt.Errorf("%w: work visibility must be private or public", ErrInvalidInput)
		}
		patch.Visibility.Value = visibility
	}
	var metadataArg any
	if patch.Metadata.Set {
		encoded, err := optionalJSONObjectArg(patch.Metadata.Value)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		metadataArg = encoded
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin update work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize update work", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", true)
	idArg := b.bind(id)
	if _, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works
		WHERE id = %s AND %s
		FOR UPDATE`, workColumns, idArg, where),
		b.args...,
	)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkNotFound
		}
		return nil, mapWorkError("lock work for update", ctx, err)
	}

	now := s.now()
	set := []string{"updated_at = " + b.bind(now)}
	if patch.Title.Set {
		set = append(set, "title = "+b.bind(nullableStringArg(patch.Title.Value)))
	}
	if patch.Description.Set {
		set = append(set, "description = "+b.bind(nullableStringArg(patch.Description.Value)))
	}
	if patch.Identifier.Set {
		set = append(set, "identifier = "+b.bind(nullableStringArg(patch.Identifier.Value)))
	}
	if patch.Status.Set {
		set = append(set, "status = "+b.bind(nullableStringArg(patch.Status.Value)))
	}
	if patch.URL.Set {
		set = append(set, "url = "+b.bind(nullableStringArg(patch.URL.Value)))
	}
	if patch.Visibility.Set {
		set = append(set, "visibility = "+b.bind(patch.Visibility.Value))
	}
	if patch.Metadata.Set {
		set = append(set, "metadata = "+b.bind(metadataArg)+"::jsonb")
	}

	record, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE works SET %s
		WHERE id = %s AND %s
		RETURNING %s`, strings.Join(set, ", "), idArg, where, workColumns),
		b.args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkNotFound
		}
		return nil, mapWorkError("update work", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit update work", ctx, err)
	}
	return record, nil
}

// UpdateStatus sets or clears works.status on one visible live Work.
func (s *WorkStore) UpdateStatus(
	ctx context.Context,
	id string,
	status Optional[*string],
) (*WorkRecord, error) {
	if !status.Set {
		return nil, fmt.Errorf("%w: status is required", ErrInvalidInput)
	}
	if status.Value != nil {
		trimmed := strings.TrimSpace(*status.Value)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: status must not be blank", ErrInvalidInput)
		}
		status.Value = &trimmed
	}
	return s.Update(ctx, id, WorkUpdate{Status: status})
}

// SoftDelete stamps the recycle-bin columns on one visible live Work. Version
// rows and project bindings stay intact so RestoreWork can bring the Work back.
func (s *WorkStore) SoftDelete(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("delete work", ctx); err != nil {
		return false, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWorkError("begin delete work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize delete work", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", true)
	idArg := b.bind(id)
	nowArg := b.bind(s.now())
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		UPDATE works
		SET is_deleted = true, deleted_at = %s, updated_at = %s
		WHERE id = %s AND %s`,
		nowArg, nowArg, idArg, where),
		b.args...,
	)
	if err != nil {
		return false, mapWorkError("delete work", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapWorkError("delete work rows affected", ctx, err)
	}
	if affected == 0 {
		return false, ErrWorkNotFound
	}
	if err := tx.Commit(); err != nil {
		return false, mapWorkError("commit delete work", ctx, err)
	}
	return true, nil
}

// Restore clears the recycle-bin stamps on one trashed Work in caller scope.
func (s *WorkStore) Restore(ctx context.Context, id string) (*WorkRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("restore work", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin restore work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize restore work", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", false)
	idArg := b.bind(id)
	if _, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works
		WHERE id = %s AND %s
		FOR UPDATE`, workColumns, idArg, where),
		b.args...,
	)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkNotFound
		}
		return nil, mapWorkError("lock work for restore", ctx, err)
	}
	nowArg := b.bind(s.now())
	record, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE works
		SET is_deleted = NULL, deleted_at = NULL, updated_at = %s
		WHERE id = %s AND %s
		RETURNING %s`, nowArg, idArg, where, workColumns),
		b.args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkNotFound
		}
		return nil, mapWorkError("restore work", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit restore work", ctx, err)
	}
	return record, nil
}

// Purge hard-deletes one Work in caller scope; foreign-key cascades remove its
// versions and project bindings.
func (s *WorkStore) Purge(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("purge work", ctx); err != nil {
		return false, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWorkError("begin purge work transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize purge work", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	var referenced bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_delivery_works WHERE work_id = $1
		) OR EXISTS (
			SELECT 1
			FROM goal_node_work_versions l
			INNER JOIN work_versions v ON v.id = l.work_version_id
			WHERE v.work_id = $1
		)`, id).Scan(&referenced); err != nil {
		return false, mapWorkError("check work references", ctx, err)
	}
	if referenced {
		return false, ErrWorkReferenced
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", false)
	idArg := b.bind(id)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM works WHERE id = %s AND %s`, idArg, where),
		b.args...,
	)
	if err != nil {
		return false, mapWorkError("purge work", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapWorkError("purge work rows affected", ctx, err)
	}
	if affected == 0 {
		return false, ErrWorkNotFound
	}
	if err := tx.Commit(); err != nil {
		return false, mapWorkError("commit purge work", ctx, err)
	}
	return true, nil
}

// CreateVersion appends one immutable version to a visible live Work, updating
// the Work's current projection and allocating the next 1-based version in the
// same transaction. A repeated tool_call_id returns the existing version
// without creating a new row.
func (s *WorkStore) CreateVersion(
	ctx context.Context,
	input CreateWorkVersionInput,
) (*CreateWorkVersionResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("create work version", ctx); err != nil {
		return nil, err
	}
	if err := validateCreateWorkVersionInput(&input); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < maxWorkVersionCreateRetries; attempt++ {
		result, retry, err := s.createVersionOnce(ctx, input)
		if retry {
			continue
		}
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	return nil, ErrWorkVersionConflict
}

func (s *WorkStore) createVersionOnce(
	ctx context.Context,
	input CreateWorkVersionInput,
) (*CreateWorkVersionResult, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapWorkError("begin create work version transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize create work version", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return nil, false, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", true)
	workArg := b.bind(input.WorkID)
	work, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works
		WHERE id = %s AND %s
		FOR UPDATE`, workColumns, workArg, where),
		b.args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrWorkNotFound
		}
		return nil, false, mapWorkError("lock work for version", ctx, err)
	}

	if input.ToolCallID != nil {
		dedupeArgs := []any{work.ID, *input.ToolCallID}
		existing, dedupeErr := scanWorkVersion(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM work_versions
			WHERE work_id = $1 AND tool_call_id = $2
			LIMIT 1`, workVersionColumns),
			dedupeArgs...,
		))
		if dedupeErr == nil {
			if err := tx.Commit(); err != nil {
				return nil, false, mapWorkError("commit deduped work version", ctx, err)
			}
			return &CreateWorkVersionResult{Version: existing, Work: work, Created: false}, false, nil
		}
		if !errors.Is(dedupeErr, sql.ErrNoRows) {
			return nil, false, mapWorkError("find deduped work version", ctx, dedupeErr)
		}
	}

	var nextVersion int32
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0) + 1
		FROM work_versions
		WHERE work_id = $1`,
		work.ID,
	).Scan(&nextVersion); err != nil {
		return nil, false, mapWorkError("allocate work version", ctx, err)
	}

	metadataArg, err := optionalJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	usageArg, err := optionalJSONObjectArg(input.CumulativeUsage)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	now := s.now()
	version, err := scanWorkVersion(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO work_versions (
			work_id, version, title, description, content, identifier, status,
			url, change_type, tool_name, tool_identifier, topic_id, thread_id,
			message_id, root_operation_id, tool_call_id, agent_id, metadata,
			cumulative_cost, cumulative_usage, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
			$16, $17, $18::jsonb, $19::numeric, $20::jsonb, $21
		)
		RETURNING %s`, workVersionColumns),
		work.ID,
		nextVersion,
		nullableStringArg(input.Title),
		nullableStringArg(input.Description),
		nullableStringArg(input.Content),
		nullableStringArg(input.Identifier),
		nullableStringArg(input.Status),
		nullableStringArg(input.URL),
		input.ChangeType,
		input.ToolName,
		input.ToolIdentifier,
		nullableStringArg(input.TopicID),
		nullableStringArg(input.ThreadID),
		nullableStringArg(input.MessageID),
		nullableStringArg(input.RootOperationID),
		nullableStringArg(input.ToolCallID),
		nullableStringArg(input.AgentID),
		metadataArg,
		nullableStringArg(input.CumulativeCost),
		usageArg,
		now,
	))
	if err != nil {
		if isUniqueViolationError(err) {
			return nil, true, nil
		}
		return nil, false, mapWorkError("insert work version", ctx, err)
	}

	updatedWork, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE works
		SET current_version_id = $1::uuid,
			title = $2,
			description = $3,
			identifier = $4,
			status = $5,
			url = $6,
			tool_name = $7,
			tool_identifier = $8,
			updated_at = $9
		WHERE id = $10
		RETURNING %s`, workColumns),
		version.ID,
		nullableStringArg(version.Title),
		nullableStringArg(version.Description),
		nullableStringArg(version.Identifier),
		nullableStringArg(version.Status),
		nullableStringArg(version.URL),
		version.ToolName,
		version.ToolIdentifier,
		now,
		work.ID,
	))
	if err != nil {
		return nil, false, mapWorkError("update work current version", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapWorkError("commit create work version", ctx, err)
	}
	return &CreateWorkVersionResult{Version: version, Work: updatedWork, Created: true}, false, nil
}

// FindVersion resolves one version of a visible live Work by version row id or
// 1-based version number.
func (s *WorkStore) FindVersion(
	ctx context.Context,
	workID string,
	versionID string,
	version int32,
) (*WorkVersionRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find work version", ctx); err != nil {
		return nil, err
	}
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return nil, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	normalizedVersionID, err := validateUUIDArg("version id", versionID)
	if err != nil {
		return nil, err
	}
	if normalizedVersionID == "" && version <= 0 {
		return nil, fmt.Errorf("%w: version id or version number is required", ErrInvalidInput)
	}
	if err := mapWorkError("authorize find work version", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "w", true)
	workArg := b.bind(workID)
	var lookup string
	if normalizedVersionID != "" {
		idArg := b.bind(normalizedVersionID)
		lookup = fmt.Sprintf("v.id = %s::uuid", idArg)
	} else {
		versionArg := b.bind(version)
		lookup = fmt.Sprintf("v.version = %s", versionArg)
	}
	record, err := scanWorkVersion(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM work_versions v
		INNER JOIN works w ON w.id = v.work_id
		WHERE v.work_id = %s AND %s AND %s
		LIMIT 1`, workVersionColumnsAliased, workArg, lookup, where),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWorkError("find work version", ctx, err)
	}
	return record, nil
}

// ListVersions returns a visible Work's immutable versions ordered newest
// version first with offset/limit paging and total count.
func (s *WorkStore) ListVersions(
	ctx context.Context,
	workID string,
	limit int32,
	offset int32,
) ([]WorkVersionRecord, int64, error) {
	if err := s.ready(); err != nil {
		return nil, 0, err
	}
	if err := contextError("list work versions", ctx); err != nil {
		return nil, 0, err
	}
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return nil, 0, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	if limit < 0 || limit > core.WorkVersionMaxPageLimit {
		return nil, 0, fmt.Errorf("%w: limit must be between 0 and %d",
			ErrInvalidInput, core.WorkVersionMaxPageLimit)
	}
	if limit == 0 {
		limit = core.WorkVersionDefaultPageLimit
	}
	if offset < 0 {
		return nil, 0, fmt.Errorf("%w: offset must be non-negative", ErrInvalidInput)
	}
	if err := mapWorkError("authorize list work versions", ctx, s.scope.authorize(ctx, s.db, false)); err != nil {
		return nil, 0, err
	}

	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", true)
	workArg := b.bind(workID)
	var exists int
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT 1 FROM works WHERE id = %s AND %s`, workArg, where),
		b.args...,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrWorkNotFound
	}
	if err != nil {
		return nil, 0, mapWorkError("check work for versions", ctx, err)
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM work_versions WHERE work_id = $1`,
		workID,
	).Scan(&total); err != nil {
		return nil, 0, mapWorkError("count work versions", ctx, err)
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM work_versions
		WHERE work_id = $1
		ORDER BY version DESC
		LIMIT $2 OFFSET $3`, workVersionColumns),
		workID, limit, offset,
	)
	if err != nil {
		return nil, 0, mapWorkError("list work versions", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]WorkVersionRecord, 0)
	for rows.Next() {
		record, scanErr := scanWorkVersion(rows)
		if scanErr != nil {
			return nil, 0, mapWorkError("scan work version", ctx, scanErr)
		}
		items = append(items, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapWorkError("iterate work versions", ctx, err)
	}
	return items, total, nil
}

// PublishVersion makes one historical version the Work's current projection
// and optionally overrides works.status. The version row itself stays
// immutable.
func (s *WorkStore) PublishVersion(
	ctx context.Context,
	workID string,
	versionNumber int32,
	status Optional[*string],
) (*PublishWorkVersionResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("publish work version", ctx); err != nil {
		return nil, err
	}
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return nil, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	if versionNumber <= 0 {
		return nil, fmt.Errorf("%w: version must be positive", ErrInvalidInput)
	}
	if status.Set && status.Value != nil {
		trimmed := strings.TrimSpace(*status.Value)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: status must not be blank", ErrInvalidInput)
		}
		status.Value = &trimmed
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapWorkError("begin publish work version transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize publish work version", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", true)
	workArg := b.bind(workID)
	if _, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works
		WHERE id = %s AND %s
		FOR UPDATE`, workColumns, workArg, where),
		b.args...,
	)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkNotFound
		}
		return nil, mapWorkError("lock work for publish", ctx, err)
	}

	version, err := scanWorkVersion(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM work_versions
		WHERE work_id = $1 AND version = $2
		LIMIT 1`, workVersionColumns),
		workID, versionNumber,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkVersionNotFound
		}
		return nil, mapWorkError("load work version for publish", ctx, err)
	}

	statusValue := version.Status
	if status.Set {
		statusValue = status.Value
	}
	now := s.now()
	updatedWork, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE works
		SET current_version_id = $1::uuid,
			title = $2,
			description = $3,
			identifier = $4,
			status = $5,
			url = $6,
			tool_name = $7,
			tool_identifier = $8,
			updated_at = $9
		WHERE id = $10
		RETURNING %s`, workColumns),
		version.ID,
		nullableStringArg(version.Title),
		nullableStringArg(version.Description),
		nullableStringArg(version.Identifier),
		nullableStringArg(statusValue),
		nullableStringArg(version.URL),
		version.ToolName,
		version.ToolIdentifier,
		now,
		workID,
	))
	if err != nil {
		return nil, mapWorkError("publish work version", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapWorkError("commit publish work version", ctx, err)
	}
	return &PublishWorkVersionResult{Work: updatedWork, Version: version}, nil
}

// DeleteVersion removes one non-current version from a visible live Work.
func (s *WorkStore) DeleteVersion(
	ctx context.Context,
	workID string,
	versionNumber int32,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("delete work version", ctx); err != nil {
		return false, err
	}
	workID = strings.TrimSpace(workID)
	if workID == "" {
		return false, fmt.Errorf("%w: work id is required", ErrInvalidInput)
	}
	if versionNumber <= 0 {
		return false, fmt.Errorf("%w: version must be positive", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWorkError("begin delete work version transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapWorkError("authorize delete work version", ctx, s.scope.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	b := &workSQLBuilder{}
	where := s.scope.ownershipSQL(b, "", true)
	workArg := b.bind(workID)
	work, err := scanWork(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM works
		WHERE id = %s AND %s
		FOR UPDATE`, workColumns, workArg, where),
		b.args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrWorkNotFound
		}
		return false, mapWorkError("lock work for version delete", ctx, err)
	}

	var versionID string
	err = tx.QueryRowContext(ctx, `
		SELECT id::text FROM work_versions
		WHERE work_id = $1 AND version = $2
		LIMIT 1`,
		workID, versionNumber,
	).Scan(&versionID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrWorkVersionNotFound
	}
	if err != nil {
		return false, mapWorkError("load work version for delete", ctx, err)
	}
	if work.CurrentVersionID != nil && *work.CurrentVersionID == versionID {
		return false, ErrWorkVersionCurrent
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_versions WHERE id = $1::uuid`, versionID); err != nil {
		return false, mapWorkError("delete work version", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapWorkError("commit delete work version", ctx, err)
	}
	return true, nil
}
