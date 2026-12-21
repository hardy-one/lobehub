package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// AgentHistoryJobStoreOptions configures a per-request history job store.
type AgentHistoryJobStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// AgentHistoryJobTopicInput is one per-topic work row accepted by Create.
type AgentHistoryJobTopicInput struct {
	TopicID    string
	Priority   bool
	ActivityAt time.Time
	Payload    map[string]any
}

// CreateAgentHistoryJobInput is the insert payload for
// public.agent_history_jobs and its junction tables.
type CreateAgentHistoryJobInput struct {
	ID                string
	Type              string
	Payload           map[string]any
	AgentIDs          []string
	SessionIDs        []string
	GroupIDs          []string
	TargetUserID      string
	TargetWorkspaceID *string
	TotalTopics       int
	Topics            []AgentHistoryJobTopicInput
}

// AgentHistoryJobAgentRecord mirrors one agent_history_job_agents row.
type AgentHistoryJobAgentRecord struct {
	ID      string
	JobID   string
	AgentID string
}

// AgentHistoryJobGroupRecord mirrors one agent_history_job_groups row.
type AgentHistoryJobGroupRecord struct {
	ID      string
	JobID   string
	GroupID string
}

// AgentHistoryJobTopicRecord mirrors one agent_history_job_topics row.
type AgentHistoryJobTopicRecord struct {
	ID         string
	JobID      string
	TopicID    string
	Priority   bool
	ActivityAt time.Time
	Payload    map[string]any
}

// AgentHistoryJobRecord mirrors one public.agent_history_jobs row plus its
// live junction associations.
type AgentHistoryJobRecord struct {
	ID                string
	Status            string
	Type              string
	Payload           map[string]any
	AgentIDs          []string
	SessionIDs        []string
	GroupIDs          []string
	SourceUserID      string
	SourceWorkspaceID *string
	TargetUserID      string
	TargetWorkspaceID *string
	TotalTopics       int
	CompletedTopics   int
	CompletedAt       *time.Time
	AccessedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
	Agents            []AgentHistoryJobAgentRecord
	Groups            []AgentHistoryJobGroupRecord
	Topics            []AgentHistoryJobTopicRecord
}

// ListAgentHistoryJobsParams filters and paginates visible history jobs.
type ListAgentHistoryJobsParams struct {
	Status      *string
	Type        *string
	AgentID     *string
	GroupID     *string
	TopicID     *string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	Limit       int
	Offset      int
}

// UpdateAgentHistoryJobStatusInput advances a job's persisted progress.
type UpdateAgentHistoryJobStatusInput struct {
	Status          string
	CompletedTopics *int
	CompletedAt     *time.Time
}

// AgentHistoryJobStore is the PostgreSQL store for public.agent_history_jobs
// and its agent/group/topic junction tables.
type AgentHistoryJobStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentHistoryJobStore creates a per-request history job store.
func NewAgentHistoryJobStore(db *sql.DB, opts AgentHistoryJobStoreOptions) *AgentHistoryJobStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentHistoryJobStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *AgentHistoryJobStore) workspaceIDPtr() *string {
	if s.workspaceID == "" {
		return nil
	}
	workspace := s.workspaceID
	return &workspace
}

func (s *AgentHistoryJobStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

const agentHistoryJobColumns = `j.id, j.status, j.type, j.payload, j.agent_ids,
	j.session_ids, j.group_ids, j.source_user_id, j.source_workspace_id,
	j.target_user_id, j.target_workspace_id, j.total_topics, j.completed_topics,
	j.completed_at, j.accessed_at, j.created_at, j.updated_at`

const agentHistoryJobReturningColumns = `id, status, type, payload, agent_ids,
	session_ids, group_ids, source_user_id, source_workspace_id,
	target_user_id, target_workspace_id, total_topics, completed_topics,
	completed_at, accessed_at, created_at, updated_at`

func scanAgentHistoryJob(row rowScanner) (*AgentHistoryJobRecord, error) {
	var (
		rec               AgentHistoryJobRecord
		payloadRaw        []byte
		agentIDsRaw       []byte
		sessionIDsRaw     []byte
		groupIDsRaw       []byte
		sourceWorkspaceID sql.NullString
		targetWorkspaceID sql.NullString
		completedAt       sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.Status, &rec.Type, &payloadRaw, &agentIDsRaw,
		&sessionIDsRaw, &groupIDsRaw, &rec.SourceUserID, &sourceWorkspaceID,
		&rec.TargetUserID, &targetWorkspaceID, &rec.TotalTopics, &rec.CompletedTopics,
		&completedAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	payload, err := decodeJSONObject(payloadRaw)
	if err != nil {
		return nil, err
	}
	rec.Payload = payload
	if rec.AgentIDs, err = decodeStringList(agentIDsRaw); err != nil {
		return nil, err
	}
	if rec.SessionIDs, err = decodeStringList(sessionIDsRaw); err != nil {
		return nil, err
	}
	if rec.GroupIDs, err = decodeStringList(groupIDsRaw); err != nil {
		return nil, err
	}
	rec.SourceWorkspaceID = nullableString(sourceWorkspaceID)
	rec.TargetWorkspaceID = nullableString(targetWorkspaceID)
	rec.CompletedAt = nullableTime(completedAt)
	return &rec, nil
}

func historyJobScopeCondition(
	b *queryBuilder,
	alias, userID, workspaceID string,
) string {
	userPlaceholder := b.add(userID)
	if workspaceID == "" {
		return "(" + alias + ".source_workspace_id IS NULL OR " + alias +
			".target_workspace_id IS NULL) AND (" + alias + ".source_user_id = " +
			userPlaceholder + " OR " + alias + ".target_user_id = " + userPlaceholder + ")"
	}
	workspacePlaceholder := b.add(workspaceID)
	return "(" + alias + ".source_workspace_id = " + workspacePlaceholder +
		" OR " + alias + ".target_workspace_id = " + workspacePlaceholder + ") AND (" +
		alias + ".source_user_id = " + userPlaceholder + " OR " + alias +
		".target_user_id = " + userPlaceholder + ")"
}

func (s *AgentHistoryJobStore) requireTargetAgent(
	ctx context.Context,
	db dbTX,
	op, agentID, targetUser, targetWorkspace string,
) error {
	b := &queryBuilder{}
	idPlaceholder := b.add(agentID)
	condition := agentScopeCondition(b, targetUser, targetWorkspace, "ag")
	query := `SELECT 1 FROM agents ag WHERE ag.id = ` + idPlaceholder + ` AND ` + condition
	var one int
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "target agent not found in target scope")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentHistoryJobStore) requireTargetGroup(
	ctx context.Context,
	db dbTX,
	op, groupID, targetUser, targetWorkspace string,
) error {
	b := &queryBuilder{}
	idPlaceholder := b.add(groupID)
	condition := scopedVisibilityCondition(b, "cg", targetUser, targetWorkspace)
	query := `SELECT 1 FROM chat_groups cg WHERE cg.id = ` + idPlaceholder +
		` AND ` + condition + ` AND ` + scopedLiveCondition("cg")
	var one int
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "target group not found in target scope")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentHistoryJobStore) requireTargetTopic(
	ctx context.Context,
	db dbTX,
	op, topicID, targetUser, targetWorkspace string,
) error {
	b := &queryBuilder{}
	idPlaceholder := b.add(topicID)
	condition := scopedVisibilityCondition(b, "t", targetUser, targetWorkspace)
	query := `SELECT 1 FROM topics t WHERE t.id = ` + idPlaceholder +
		` AND ` + condition + ` AND ` + scopedLiveCondition("t")
	var one int
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "target topic not found in target scope")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentHistoryJobStore) requireTargetSession(
	ctx context.Context,
	db dbTX,
	op, sessionID, targetUser, targetWorkspace string,
) error {
	b := &queryBuilder{}
	idPlaceholder := b.add(sessionID)
	condition := scopedRowCondition(b, "s", targetUser, targetWorkspace)
	query := `SELECT 1 FROM sessions s WHERE s.id = ` + idPlaceholder + ` AND ` + condition
	var one int
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "target session not found in target scope")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func normalizeUniqueValues(op, field string, values []string) ([]string, error) {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return nil, invalidInputError(op, field+" must not contain a blank value")
		}
		if _, exists := seen[value]; exists {
			return nil, invalidInputError(op, "duplicate "+field+" value")
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

func normalizeSessionIDs(op string, values []string) ([]string, error) {
	normalized := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return nil, invalidInputError(op, "session ids must not contain a blank value")
		}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

// Create inserts one pending history job and all of its associations in a
// single transaction. Target references are validated against the target
// scope before anything is written.
func (s *AgentHistoryJobStore) Create(
	ctx context.Context,
	input CreateAgentHistoryJobInput,
) (*AgentHistoryJobRecord, error) {
	const op = "create agent history job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return nil, invalidInputError(op, "history job id is required")
	}
	jobType := strings.TrimSpace(input.Type)
	if err := core.ValidateHistoryJobType(jobType); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if err := core.ValidateHistoryJobPayload(jobType, input.Payload); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	targetUser := strings.TrimSpace(input.TargetUserID)
	if targetUser == "" {
		return nil, invalidInputError(op, "target user id is required")
	}
	targetWorkspace := normalizeOptionalID(input.TargetWorkspaceID)
	targetWorkspaceValue := ""
	if targetWorkspace != nil {
		targetWorkspaceValue = *targetWorkspace
	}
	agentIDs, err := normalizeUniqueValues(op, "agent id", input.AgentIDs)
	if err != nil {
		return nil, err
	}
	groupIDs, err := normalizeUniqueValues(op, "group id", input.GroupIDs)
	if err != nil {
		return nil, err
	}
	sessionIDs, err := normalizeSessionIDs(op, input.SessionIDs)
	if err != nil {
		return nil, err
	}
	topics := make([]AgentHistoryJobTopicInput, len(input.Topics))
	seenTopics := make(map[string]struct{}, len(input.Topics))
	for index, topic := range input.Topics {
		topicID := strings.TrimSpace(topic.TopicID)
		if topicID == "" {
			return nil, invalidInputError(op, "topic id is required")
		}
		if _, exists := seenTopics[topicID]; exists {
			return nil, invalidInputError(op, "duplicate topic id value")
		}
		seenTopics[topicID] = struct{}{}
		if topic.ActivityAt.IsZero() {
			return nil, invalidInputError(op, "topic activity_at is required")
		}
		topics[index] = AgentHistoryJobTopicInput{
			TopicID:    topicID,
			Priority:   topic.Priority,
			ActivityAt: topic.ActivityAt.UTC(),
			Payload:    topic.Payload,
		}
	}
	totalTopics := input.TotalTopics
	if totalTopics < 0 {
		return nil, invalidInputError(op, "total_topics must not be negative")
	}
	if len(topics) > 0 {
		if totalTopics > 0 && totalTopics != len(topics) {
			return nil, invalidInputError(op, "total_topics must match topics length")
		}
		totalTopics = len(topics)
	}
	if err := core.ValidateHistoryJobProgress(0, totalTopics); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	payloadArg, err := encodeJSONObjectArg(input.Payload)
	if err != nil {
		return nil, invalidInputError(op, "payload must be a JSON object")
	}
	agentIDsArg, err := encodeJSONValueArg(agentIDs)
	if err != nil {
		return nil, invalidInputError(op, "agent ids must be valid JSON")
	}
	sessionIDsArg, err := encodeJSONValueArg(sessionIDs)
	if err != nil {
		return nil, invalidInputError(op, "session ids must be valid JSON")
	}
	groupIDsArg, err := encodeJSONValueArg(groupIDs)
	if err != nil {
		return nil, invalidInputError(op, "group ids must be valid JSON")
	}
	topicPayloads := make([]any, len(topics))
	for index, topic := range topics {
		topicPayload, encodeErr := encodeJSONObjectArg(topic.Payload)
		if encodeErr != nil {
			return nil, invalidInputError(op, "topic payload must be a JSON object")
		}
		topicPayloads[index] = topicPayload
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	for _, agentID := range agentIDs {
		if err := s.requireTargetAgent(ctx, tx, op, agentID, targetUser, targetWorkspaceValue); err != nil {
			return nil, err
		}
	}
	for _, groupID := range groupIDs {
		if err := s.requireTargetGroup(ctx, tx, op, groupID, targetUser, targetWorkspaceValue); err != nil {
			return nil, err
		}
	}
	for _, sessionID := range sessionIDs {
		if err := s.requireTargetSession(ctx, tx, op, sessionID, targetUser, targetWorkspaceValue); err != nil {
			return nil, err
		}
	}
	for _, topic := range topics {
		if err := s.requireTargetTopic(ctx, tx, op, topic.TopicID, targetUser, targetWorkspaceValue); err != nil {
			return nil, err
		}
	}

	now := s.now().UTC()
	b := &queryBuilder{}
	args := []string{
		b.add(id),
		b.add(jobType),
		b.add(payloadArg),
		b.add(agentIDsArg) + "::jsonb",
		b.add(sessionIDsArg) + "::jsonb",
		b.add(groupIDsArg) + "::jsonb",
		b.add(s.userID),
		b.add(nullableStringArg(s.workspaceIDPtr())),
		b.add(targetUser),
		b.add(nullableStringArg(targetWorkspace)),
		b.add(totalTopics),
		b.add(now),
		b.add(now),
		b.add(now),
	}
	query := `INSERT INTO agent_history_jobs AS j (
		id, status, type, payload, agent_ids, session_ids, group_ids,
		source_user_id, source_workspace_id, target_user_id, target_workspace_id,
		total_topics, completed_topics, accessed_at, created_at, updated_at
	) VALUES (` + strings.Join(args[:1], ", ") + `, 'pending', ` +
		strings.Join(args[1:3], ", ") + `, ` + strings.Join(args[3:11], ", ") +
		`, 0, ` + strings.Join(args[11:], ", ") + `) RETURNING ` + agentHistoryJobReturningColumns
	rec, err := scanAgentHistoryJob(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	for _, agentID := range agentIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO agent_history_job_agents (job_id, agent_id) VALUES ($1, $2)`,
			id, agentID,
		); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
	}
	for _, groupID := range groupIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO agent_history_job_groups (job_id, group_id) VALUES ($1, $2)`,
			id, groupID,
		); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
	}
	for index, topic := range topics {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO agent_history_job_topics
				(job_id, topic_id, priority, activity_at, payload)
				VALUES ($1, $2, $3, $4, $5)`,
			id, topic.TopicID, topic.Priority, topic.ActivityAt, topicPayloads[index],
		); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
	}
	if err := s.loadAssociations(ctx, tx, []*AgentHistoryJobRecord{rec}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentHistoryJobStore) getScopedJob(
	ctx context.Context,
	db dbTX,
	op, id string,
	forUpdate bool,
) (*AgentHistoryJobRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "history job id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"j.id = " + b.add(id),
		historyJobScopeCondition(b, "j", s.userID, s.workspaceID),
	}
	query := `SELECT ` + agentHistoryJobColumns + ` FROM agent_history_jobs j WHERE ` +
		strings.Join(conditions, " AND ")
	if forUpdate {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentHistoryJob(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "history job not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentHistoryJobStore) loadAssociations(
	ctx context.Context,
	db dbTX,
	jobs []*AgentHistoryJobRecord,
) error {
	const op = "load agent history job associations"
	if len(jobs) == 0 {
		return nil
	}
	jobIDs := make([]string, 0, len(jobs))
	byID := make(map[string]*AgentHistoryJobRecord, len(jobs))
	for _, job := range jobs {
		jobIDs = append(jobIDs, job.ID)
		byID[job.ID] = job
		job.Agents = make([]AgentHistoryJobAgentRecord, 0)
		job.Groups = make([]AgentHistoryJobGroupRecord, 0)
		job.Topics = make([]AgentHistoryJobTopicRecord, 0)
	}
	agentBuilder := &queryBuilder{}
	agentQuery := `SELECT id::text, job_id, agent_id FROM agent_history_job_agents
		WHERE ` + addInClause(agentBuilder, "job_id", jobIDs) + ` ORDER BY job_id ASC, agent_id ASC, id ASC`
	agentRows, err := db.QueryContext(ctx, agentQuery, agentBuilder.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	for agentRows.Next() {
		var record AgentHistoryJobAgentRecord
		if scanErr := agentRows.Scan(&record.ID, &record.JobID, &record.AgentID); scanErr != nil {
			agentRows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		if job := byID[record.JobID]; job != nil {
			job.Agents = append(job.Agents, record)
		}
	}
	if err := agentRows.Err(); err != nil {
		agentRows.Close()
		return mapDBError(op, ctx, err)
	}
	agentRows.Close()

	groupBuilder := &queryBuilder{}
	groupQuery := `SELECT id::text, job_id, group_id FROM agent_history_job_groups
		WHERE ` + addInClause(groupBuilder, "job_id", jobIDs) + ` ORDER BY job_id ASC, group_id ASC, id ASC`
	groupRows, err := db.QueryContext(ctx, groupQuery, groupBuilder.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	for groupRows.Next() {
		var record AgentHistoryJobGroupRecord
		if scanErr := groupRows.Scan(&record.ID, &record.JobID, &record.GroupID); scanErr != nil {
			groupRows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		if job := byID[record.JobID]; job != nil {
			job.Groups = append(job.Groups, record)
		}
	}
	if err := groupRows.Err(); err != nil {
		groupRows.Close()
		return mapDBError(op, ctx, err)
	}
	groupRows.Close()

	topicBuilder := &queryBuilder{}
	topicQuery := `SELECT id::text, job_id, topic_id, priority, activity_at, payload
		FROM agent_history_job_topics
		WHERE ` + addInClause(topicBuilder, "job_id", jobIDs) + `
		ORDER BY job_id ASC, priority DESC, activity_at DESC, id ASC`
	topicRows, err := db.QueryContext(ctx, topicQuery, topicBuilder.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	for topicRows.Next() {
		var (
			record     AgentHistoryJobTopicRecord
			payloadRaw []byte
		)
		if scanErr := topicRows.Scan(
			&record.ID, &record.JobID, &record.TopicID, &record.Priority,
			&record.ActivityAt, &payloadRaw,
		); scanErr != nil {
			topicRows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		payload, decodeErr := decodeJSONObject(payloadRaw)
		if decodeErr != nil {
			topicRows.Close()
			return decodeErr
		}
		record.Payload = payload
		if job := byID[record.JobID]; job != nil {
			job.Topics = append(job.Topics, record)
		}
	}
	if err := topicRows.Err(); err != nil {
		topicRows.Close()
		return mapDBError(op, ctx, err)
	}
	topicRows.Close()
	return nil
}

// Get returns one visible history job with its associations.
func (s *AgentHistoryJobStore) Get(ctx context.Context, id string) (*AgentHistoryJobRecord, error) {
	const op = "get agent history job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	rec, err := s.getScopedJob(ctx, s.db, op, id, false)
	if err != nil {
		return nil, err
	}
	if err := s.loadAssociations(ctx, s.db, []*AgentHistoryJobRecord{rec}); err != nil {
		return nil, err
	}
	return rec, nil
}

// List returns visible history jobs with their associations.
func (s *AgentHistoryJobStore) List(
	ctx context.Context,
	params ListAgentHistoryJobsParams,
) ([]*AgentHistoryJobRecord, int, error) {
	const op = "list agent history jobs"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{historyJobScopeCondition(b, "j", s.userID, s.workspaceID)}
	if params.Status != nil && strings.TrimSpace(*params.Status) != "" {
		status := strings.TrimSpace(*params.Status)
		if err := core.ValidateHistoryJobStatus(status); err != nil {
			return nil, 0, invalidInputError(op, err.Error())
		}
		conditions = append(conditions, "j.status = "+b.add(status))
	}
	if params.Type != nil && strings.TrimSpace(*params.Type) != "" {
		jobType := strings.TrimSpace(*params.Type)
		if err := core.ValidateHistoryJobType(jobType); err != nil {
			return nil, 0, invalidInputError(op, err.Error())
		}
		conditions = append(conditions, "j.type = "+b.add(jobType))
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, `EXISTS (
			SELECT 1 FROM agent_history_job_agents a
			WHERE a.job_id = j.id AND a.agent_id = `+b.add(strings.TrimSpace(*params.AgentID))+`)`)
	}
	if params.GroupID != nil && strings.TrimSpace(*params.GroupID) != "" {
		conditions = append(conditions, `EXISTS (
			SELECT 1 FROM agent_history_job_groups g
			WHERE g.job_id = j.id AND g.group_id = `+b.add(strings.TrimSpace(*params.GroupID))+`)`)
	}
	if params.TopicID != nil && strings.TrimSpace(*params.TopicID) != "" {
		conditions = append(conditions, `EXISTS (
			SELECT 1 FROM agent_history_job_topics t
			WHERE t.job_id = j.id AND t.topic_id = `+b.add(strings.TrimSpace(*params.TopicID))+`)`)
	}
	if params.CreatedFrom != nil {
		conditions = append(conditions, "j.created_at >= "+b.add(params.CreatedFrom.UTC()))
	}
	if params.CreatedTo != nil {
		conditions = append(conditions, "j.created_at <= "+b.add(params.CreatedTo.UTC()))
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_history_jobs j WHERE `+where, b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + agentHistoryJobColumns + ` FROM agent_history_jobs j WHERE ` +
		where + ` ORDER BY j.created_at DESC, j.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentHistoryJobRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentHistoryJob(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	if err := s.loadAssociations(ctx, s.db, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// UpdateStatus advances a visible job's status and completed topic progress.
func (s *AgentHistoryJobStore) UpdateStatus(
	ctx context.Context,
	id string,
	input UpdateAgentHistoryJobStatusInput,
) (*AgentHistoryJobRecord, error) {
	const op = "update agent history job status"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	status := strings.TrimSpace(input.Status)
	if err := core.ValidateHistoryJobStatus(status); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	existing, err := s.getScopedJob(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	completed := existing.CompletedTopics
	if input.CompletedTopics != nil {
		completed = *input.CompletedTopics
	}
	if err := core.ValidateHistoryJobProgress(completed, existing.TotalTopics); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	now := s.now().UTC()
	var completedAt *time.Time
	switch existing.Status {
	case core.HistoryJobStatusCompleted:
		if status != core.HistoryJobStatusCompleted {
			return nil, stateError(op, ErrHistoryJobInvalidState)
		}
		if completed < existing.CompletedTopics {
			return nil, stateError(op, ErrHistoryJobInvalidState)
		}
		completedAt = existing.CompletedAt
		if completedAt == nil {
			if input.CompletedAt != nil {
				value := input.CompletedAt.UTC()
				completedAt = &value
			} else {
				completedAt = &now
			}
		}
	case core.HistoryJobStatusPending:
		switch status {
		case core.HistoryJobStatusPending:
			if completed < existing.CompletedTopics {
				return nil, stateError(op, ErrHistoryJobInvalidState)
			}
			if input.CompletedAt != nil {
				return nil, invalidInputError(op, "completed_at is not allowed while pending")
			}
		case core.HistoryJobStatusCompleted:
			if input.CompletedTopics == nil {
				completed = existing.TotalTopics
			}
			if completed < existing.CompletedTopics {
				return nil, stateError(op, ErrHistoryJobInvalidState)
			}
			if input.CompletedAt != nil {
				value := input.CompletedAt.UTC()
				completedAt = &value
			} else {
				completedAt = &now
			}
		}
	default:
		return nil, stateError(op, ErrHistoryJobInvalidState)
	}
	b := &queryBuilder{}
	query := `UPDATE agent_history_jobs AS j
		SET status = ` + b.add(status) + `, completed_topics = ` + b.add(completed) +
		`, completed_at = ` + b.add(nullableTimeArg(completedAt)) +
		`, updated_at = ` + b.add(now) + `
		WHERE j.id = ` + b.add(strings.TrimSpace(id)) + `
		RETURNING ` + agentHistoryJobReturningColumns
	rec, err := scanAgentHistoryJob(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "history job not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := s.loadAssociations(ctx, tx, []*AgentHistoryJobRecord{rec}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// PrioritizeTopic marks one pending job's topic as prioritized.
func (s *AgentHistoryJobStore) PrioritizeTopic(
	ctx context.Context,
	jobID, topicID string,
) (*AgentHistoryJobTopicRecord, error) {
	const op = "prioritize agent history job topic"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	jobID = strings.TrimSpace(jobID)
	topicID = strings.TrimSpace(topicID)
	if jobID == "" || topicID == "" {
		return nil, invalidInputError(op, "job id and topic id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	job, err := s.getScopedJob(ctx, tx, op, jobID, true)
	if err != nil {
		return nil, err
	}
	if job.Status != core.HistoryJobStatusPending {
		return nil, stateError(op, ErrHistoryJobInvalidState)
	}
	var (
		record     AgentHistoryJobTopicRecord
		payloadRaw []byte
	)
	err = tx.QueryRowContext(ctx, `UPDATE agent_history_job_topics
		SET priority = true
		WHERE job_id = $1 AND topic_id = $2
		RETURNING id::text, job_id, topic_id, priority, activity_at, payload`,
		jobID, topicID,
	).Scan(
		&record.ID, &record.JobID, &record.TopicID, &record.Priority,
		&record.ActivityAt, &payloadRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "history job topic not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	payload, err := decodeJSONObject(payloadRaw)
	if err != nil {
		return nil, err
	}
	record.Payload = payload
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return &record, nil
}

// Delete hard-deletes one visible history job; junction rows cascade.
func (s *AgentHistoryJobStore) Delete(ctx context.Context, id string) (bool, error) {
	const op = "delete agent history job"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, invalidInputError(op, "history job id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"j.id = " + b.add(id),
		historyJobScopeCondition(b, "j", s.userID, s.workspaceID),
	}
	query := `DELETE FROM agent_history_jobs
		WHERE id IN (
			SELECT j.id FROM agent_history_jobs j WHERE ` + strings.Join(conditions, " AND ") + `
		) RETURNING id`
	var deletedID string
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return true, nil
}
