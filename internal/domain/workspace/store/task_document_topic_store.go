package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const taskDocumentColumns = `id, task_id, document_id, user_id, workspace_id,
	pinned_by, visibility, created_at`

const taskTopicColumns = `id, task_id, topic_id, user_id, seq, operation_id,
	status, handoff, review_passed, review_score, review_scores,
	review_iteration, reviewed_at, visibility, trigger, accessed_at,
	created_at, updated_at, workspace_id`

// TaskDocumentRecord mirrors one public.task_documents row.
type TaskDocumentRecord struct {
	ID          string
	TaskID      string
	DocumentID  string
	UserID      string
	WorkspaceID *string
	PinnedBy    string
	Visibility  string
	CreatedAt   time.Time
}

// TaskTopicRecord mirrors one public.task_topics row.
type TaskTopicRecord struct {
	ID              string
	TaskID          string
	TopicID         *string
	UserID          string
	WorkspaceID     *string
	Seq             int32
	OperationID     *string
	Status          string
	Handoff         any
	ReviewPassed    *int32
	ReviewScore     *int32
	ReviewScores    any
	ReviewIteration *int32
	ReviewedAt      *time.Time
	Visibility      string
	Trigger         *string
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// AddTaskTopicInput is the payload accepted by AddTopic.
type AddTaskTopicInput struct {
	TaskID      string
	TopicID     string
	Seq         int32
	OperationID *string
	Status      string
	Trigger     *string
	Handoff     any
}

func scanTaskDocument(row rowScanner) (*TaskDocumentRecord, error) {
	var (
		rec         TaskDocumentRecord
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&rec.DocumentID,
		&rec.UserID,
		&workspaceID,
		&rec.PinnedBy,
		&rec.Visibility,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func scanTaskTopic(row rowScanner) (*TaskTopicRecord, error) {
	var (
		rec             TaskTopicRecord
		topicID         sql.NullString
		operationID     sql.NullString
		handoffRaw      []byte
		reviewPassed    sql.NullInt32
		reviewScore     sql.NullInt32
		reviewScoresRaw []byte
		reviewIter      sql.NullInt32
		reviewedAt      sql.NullTime
		trigger         sql.NullString
		workspaceID     sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&topicID,
		&rec.UserID,
		&rec.Seq,
		&operationID,
		&rec.Status,
		&handoffRaw,
		&reviewPassed,
		&reviewScore,
		&reviewScoresRaw,
		&reviewIter,
		&reviewedAt,
		&rec.Visibility,
		&trigger,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&workspaceID,
	); err != nil {
		return nil, err
	}
	handoff, err := decodeJSONValue(handoffRaw)
	if err != nil {
		return nil, err
	}
	reviewScores, err := decodeJSONValue(reviewScoresRaw)
	if err != nil {
		return nil, err
	}
	rec.TopicID = nullableString(topicID)
	rec.OperationID = nullableString(operationID)
	rec.Handoff = handoff
	rec.ReviewPassed = nullableInt32(reviewPassed)
	rec.ReviewScore = nullableInt32(reviewScore)
	rec.ReviewScores = reviewScores
	rec.ReviewIteration = nullableInt32(reviewIter)
	rec.ReviewedAt = nullableTime(reviewedAt)
	rec.Trigger = nullableString(trigger)
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func (s *TaskStore) requireDocumentAccessible(
	ctx context.Context,
	q queryRower,
	documentID string,
) error {
	if strings.TrimSpace(documentID) == "" {
		return ErrTaskDocumentNotFound
	}
	var one int
	var err error
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM documents
			WHERE id = $1
				AND workspace_id = $2
				AND is_deleted IS NOT TRUE
				AND (visibility IS NULL OR visibility = 'public' OR user_id = $3)
			LIMIT 1`,
			documentID, s.workspaceID, s.userID,
		).Scan(&one)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM documents
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			documentID, s.userID,
		).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskDocumentNotFound
	}
	return err
}

func (s *TaskStore) requireTopicAccessible(
	ctx context.Context,
	q queryRower,
	topicID string,
) error {
	if strings.TrimSpace(topicID) == "" {
		return ErrTaskTopicNotFound
	}
	var one int
	var err error
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM topics
			WHERE id = $1
				AND workspace_id = $2
				AND is_deleted IS NOT TRUE
				AND (visibility IS NULL OR visibility = 'public' OR user_id = $3)
			LIMIT 1`,
			topicID, s.workspaceID, s.userID,
		).Scan(&one)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM topics
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			topicID, s.userID,
		).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskTopicNotFound
	}
	return err
}

// ListTaskDocuments returns documents pinned to one visible task.
func (s *TaskStore) ListTaskDocuments(
	ctx context.Context,
	taskID string,
) ([]*TaskDocumentRecord, error) {
	if err := s.ready("list task documents"); err != nil {
		return nil, err
	}
	if err := contextError("list task documents", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownError("authorize list task documents", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	if _, err := s.requireTaskReadable(ctx, s.db, taskID); err != nil {
		return nil, mapKnownError("load task for documents", ctx, err)
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "d")
	taskExpr := b.bind(strings.TrimSpace(taskID))
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_documents d
		WHERE d.task_id = %s AND %s
		ORDER BY d.created_at ASC, d.id ASC`, taskDocumentColumns, taskExpr, scope),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownError("list task documents", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TaskDocumentRecord, 0)
	for rows.Next() {
		doc, scanErr := scanTaskDocument(rows)
		if scanErr != nil {
			return nil, mapKnownError("scan task document", ctx, scanErr)
		}
		items = append(items, doc)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate task documents", ctx, err)
	}
	return items, nil
}

// PinDocument pins an accessible document to a task. The insert is idempotent
// on (task_id, document_id) and mirrors the task's visibility.
func (s *TaskStore) PinDocument(
	ctx context.Context,
	taskID string,
	documentID string,
	pinnedBy string,
) (*TaskDocumentRecord, error) {
	if err := s.ready("pin task document"); err != nil {
		return nil, err
	}
	if err := contextError("pin task document", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	documentID = strings.TrimSpace(documentID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if documentID == "" {
		return nil, ErrTaskDocumentNotFound
	}
	pinnedBy = strings.TrimSpace(pinnedBy)
	if pinnedBy == "" {
		pinnedBy = "agent"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin pin task document transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize pin task document", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return nil, mapKnownError("lock task for document pin", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project for document pin", ctx, err)
		}
	}
	if err := s.requireDocumentAccessible(ctx, tx, documentID); err != nil {
		return nil, mapKnownError("load task document", ctx, err)
	}

	now := s.now()
	insertBuilder := &taskSQLBuilder{}
	record, err := scanTaskDocument(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_documents (
			id, task_id, document_id, user_id, workspace_id, pinned_by,
			visibility, created_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (task_id, document_id) DO NOTHING
		RETURNING %s`, taskDocumentColumns),
		uuid.NewString(),
		task.ID,
		documentID,
		s.userID,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		pinnedBy,
		task.Visibility,
		now,
	))
	if errors.Is(err, sql.ErrNoRows) {
		scope := s.childScopeSQL(insertBuilder, "")
		taskExpr := insertBuilder.bind(task.ID)
		docExpr := insertBuilder.bind(documentID)
		record, err = scanTaskDocument(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM task_documents
			WHERE task_id = %s AND document_id = %s AND %s
			LIMIT 1`, taskDocumentColumns, taskExpr, docExpr, scope),
			insertBuilder.args...,
		))
	}
	if err != nil {
		return nil, mapKnownError("pin task document", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit pin task document", ctx, err)
	}
	return record, nil
}

// UnpinDocument removes one document association from a visible task.
func (s *TaskStore) UnpinDocument(
	ctx context.Context,
	taskID string,
	documentID string,
) (bool, error) {
	if err := s.ready("unpin task document"); err != nil {
		return false, err
	}
	if err := contextError("unpin task document", ctx); err != nil {
		return false, err
	}
	taskID = strings.TrimSpace(taskID)
	documentID = strings.TrimSpace(documentID)
	if taskID == "" {
		return false, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if documentID == "" {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin unpin task document transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize unpin task document", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return false, mapKnownError("lock task for document unpin", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return false, mapKnownError("authorize task project for document unpin", ctx, err)
		}
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "")
	taskExpr := b.bind(task.ID)
	docExpr := b.bind(documentID)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM task_documents
		WHERE task_id = %s AND document_id = %s AND %s`,
		taskExpr, docExpr, scope), b.args...)
	if err != nil {
		return false, mapKnownError("unpin task document", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read unpinned document count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit unpin task document", ctx, err)
	}
	return affected > 0, nil
}

// ListTaskTopics returns run associations of one visible task.
func (s *TaskStore) ListTaskTopics(
	ctx context.Context,
	taskID string,
) ([]*TaskTopicRecord, error) {
	if err := s.ready("list task topics"); err != nil {
		return nil, err
	}
	if err := contextError("list task topics", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownError("authorize list task topics", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	if _, err := s.requireTaskReadable(ctx, s.db, taskID); err != nil {
		return nil, mapKnownError("load task for topics", ctx, err)
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "t")
	taskExpr := b.bind(strings.TrimSpace(taskID))
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_topics t
		WHERE t.task_id = %s AND %s
		ORDER BY t.created_at ASC, t.seq ASC, t.id ASC`, taskTopicColumns, taskExpr, scope),
		b.args...,
	)
	if err != nil {
		return nil, mapKnownError("list task topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TaskTopicRecord, 0)
	for rows.Next() {
		item, scanErr := scanTaskTopic(rows)
		if scanErr != nil {
			return nil, mapKnownError("scan task topic", ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate task topics", ctx, err)
	}
	return items, nil
}

func normalizeTaskTopicTrigger(trigger *string) (*string, error) {
	trimmed := trimOptionalString(trigger)
	if trimmed == nil {
		return nil, nil
	}
	switch *trimmed {
	case "manual", "schedule", "heartbeat", "goal":
		return trimmed, nil
	default:
		return nil, fmt.Errorf("%w: topic trigger must be manual, schedule, heartbeat or goal", ErrInvalidInput)
	}
}

// AddTopic associates an accessible topic with a visible task. The insert is
// idempotent on (task_id, topic_id) and increments tasks.total_topics only
// when a new row is inserted.
func (s *TaskStore) AddTopic(
	ctx context.Context,
	input AddTaskTopicInput,
) (*TaskTopicRecord, error) {
	if err := s.ready("add task topic"); err != nil {
		return nil, err
	}
	if err := contextError("add task topic", ctx); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	topicID := strings.TrimSpace(input.TopicID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if topicID == "" {
		return nil, ErrTaskTopicNotFound
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "running"
	}
	trigger, err := normalizeTaskTopicTrigger(input.Trigger)
	if err != nil {
		return nil, err
	}
	operationID := trimOptionalString(input.OperationID)
	if input.Seq < 0 {
		return nil, fmt.Errorf("%w: topic seq must be non-negative", ErrInvalidInput)
	}
	handoffArg, err := encodeJSONValue(input.Handoff)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add task topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize add task topic", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return nil, mapKnownError("lock task for topic add", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task project for topic add", ctx, err)
		}
	}
	if err := s.requireTopicAccessible(ctx, tx, topicID); err != nil {
		return nil, mapKnownError("load task topic", ctx, err)
	}

	seq := input.Seq
	if seq == 0 {
		seqBuilder := &taskSQLBuilder{}
		scope := s.childScopeSQL(seqBuilder, "")
		taskExpr := seqBuilder.bind(task.ID)
		var maxSeq int32
		if err := tx.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT COALESCE(MAX(seq), 0) FROM task_topics WHERE task_id = %s AND %s`,
			taskExpr, scope,
		), seqBuilder.args...).Scan(&maxSeq); err != nil {
			return nil, mapDBError("allocate task topic seq", ctx, err)
		}
		seq = maxSeq + 1
	}

	now := s.now()
	existingBuilder := &taskSQLBuilder{}
	record, err := scanTaskTopic(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_topics (
			id, task_id, topic_id, user_id, seq, operation_id, status, handoff,
			visibility, trigger, accessed_at, created_at, updated_at,
			workspace_id
		) VALUES (
			$1::uuid, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10,
			$11, $11, $11, $12
		)
		ON CONFLICT (task_id, topic_id) DO NOTHING
		RETURNING %s`, taskTopicColumns),
		uuid.NewString(),
		task.ID,
		topicID,
		s.userID,
		seq,
		nullableStringArg(operationID),
		status,
		handoffArg,
		task.Visibility,
		nullableStringArg(trigger),
		now,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
	))
	inserted := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		scope := s.childScopeSQL(existingBuilder, "")
		taskExpr := existingBuilder.bind(task.ID)
		topicExpr := existingBuilder.bind(topicID)
		record, err = scanTaskTopic(tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT %s FROM task_topics
			WHERE task_id = %s AND topic_id = %s AND %s
			LIMIT 1`, taskTopicColumns, taskExpr, topicExpr, scope),
			existingBuilder.args...,
		))
	}
	if err != nil {
		return nil, mapKnownError("add task topic", ctx, err)
	}
	if inserted {
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET total_topics = COALESCE(total_topics, 0) + 1, updated_at = $2
			WHERE id = $1`, task.ID, now); err != nil {
			return nil, mapKnownError("increment task topic count", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add task topic", ctx, err)
	}
	return record, nil
}

// RemoveTopic removes a topic association from a visible task and decrements
// tasks.total_topics when a row was deleted.
func (s *TaskStore) RemoveTopic(
	ctx context.Context,
	taskID string,
	topicID string,
) (bool, error) {
	if err := s.ready("remove task topic"); err != nil {
		return false, err
	}
	if err := contextError("remove task topic", ctx); err != nil {
		return false, err
	}
	taskID = strings.TrimSpace(taskID)
	topicID = strings.TrimSpace(topicID)
	if taskID == "" {
		return false, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if topicID == "" {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin remove task topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize remove task topic", ctx, s.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	task, err := s.lockTaskInScope(ctx, tx, taskID)
	if err != nil {
		return false, mapKnownError("lock task for topic removal", ctx, err)
	}
	if task.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *task.ProjectID, true); err != nil {
			return false, mapKnownError("authorize task project for topic removal", ctx, err)
		}
	}
	b := &taskSQLBuilder{}
	scope := s.childScopeSQL(b, "")
	taskExpr := b.bind(task.ID)
	topicExpr := b.bind(topicID)
	result, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM task_topics
		WHERE task_id = %s AND topic_id = %s AND %s`,
		taskExpr, topicExpr, scope), b.args...)
	if err != nil {
		return false, mapKnownError("remove task topic", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read removed task topic count", ctx, err)
	}
	if affected > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET total_topics = GREATEST(COALESCE(total_topics, 0) - 1, 0), updated_at = $2
			WHERE id = $1`, task.ID, s.now()); err != nil {
			return false, mapKnownError("decrement task topic count", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit remove task topic", ctx, err)
	}
	return affected > 0, nil
}
