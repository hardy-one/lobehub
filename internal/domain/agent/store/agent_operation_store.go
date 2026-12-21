package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// AgentOperationStoreOptions configures a per-request operation store.
type AgentOperationStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// AgentOperationRecord mirrors one public.agent_operations row.
type AgentOperationRecord struct {
	ID                    string
	UserID                string
	WorkspaceID           *string
	AgentID               *string
	TopicID               *string
	ThreadID              *string
	TaskID                *string
	ChatGroupID           *string
	ParentOperationID     *string
	Status                string
	CompletionReason      *string
	StartedAt             *time.Time
	CompletedAt           *time.Time
	StepCount             *int
	MaxSteps              *int
	ForceFinish           *bool
	Interruption          map[string]any
	Error                 map[string]any
	TotalCost             *float64
	Currency              string
	TotalInputTokens      *int64
	TotalOutputTokens     *int64
	TotalTokens           *int64
	LLMCalls              *int
	ToolCalls             *int
	HumanInterventions    *int
	ProcessingTimeMs      *int
	HumanWaitingTimeMs    *int
	Cost                  map[string]any
	Usage                 map[string]any
	CostLimit             map[string]any
	Model                 *string
	Provider              *string
	ModelRuntimeConfig    map[string]any
	Trigger               *string
	AppContext            map[string]any
	TraceS3Key            *string
	Metadata              map[string]any
	AccessedAt            time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
	VerifyStatus          *string
	VerifyPlan            any
	VerifyPlanConfirmedAt *time.Time
}

// CreateAgentOperationInput is the insert payload for
// public.agent_operations.
type CreateAgentOperationInput struct {
	ID                    string
	Status                string
	AgentID               *string
	TopicID               *string
	ThreadID              *string
	TaskID                *string
	ChatGroupID           *string
	ParentOperationID     *string
	Model                 *string
	Provider              *string
	ModelRuntimeConfig    map[string]any
	Trigger               *string
	AppContext            map[string]any
	Metadata              map[string]any
	StartedAt             *time.Time
	StepCount             *int
	MaxSteps              *int
	ForceFinish           *bool
	Interruption          map[string]any
	Error                 map[string]any
	TotalCost             *float64
	Currency              string
	TotalInputTokens      *int64
	TotalOutputTokens     *int64
	TotalTokens           *int64
	LLMCalls              *int
	ToolCalls             *int
	HumanInterventions    *int
	ProcessingTimeMs      *int
	HumanWaitingTimeMs    *int
	Cost                  map[string]any
	Usage                 map[string]any
	CostLimit             map[string]any
	TraceS3Key            *string
	VerifyStatus          *string
	VerifyPlan            any
	VerifyPlanConfirmedAt *time.Time
}

// ListAgentOperationsParams filters and paginates scoped operations.
type ListAgentOperationsParams struct {
	Status            *string
	AgentID           *string
	TopicID           *string
	ThreadID          *string
	TaskID            *string
	ChatGroupID       *string
	ParentOperationID *string
	Trigger           *string
	Model             *string
	Provider          *string
	CreatedFrom       *time.Time
	CreatedTo         *time.Time
	UpdatedFrom       *time.Time
	UpdatedTo         *time.Time
	StartedFrom       *time.Time
	StartedTo         *time.Time
	CompletedFrom     *time.Time
	CompletedTo       *time.Time
	Limit             int
	Offset            int
}

// UpdateAgentOperationStatusInput patches status and run summary fields.
type UpdateAgentOperationStatusInput struct {
	Status             string
	ExpectedStatus     *string
	CompletionReason   *string
	StartedAt          *time.Time
	CompletedAt        *time.Time
	StepCount          *int
	MaxSteps           *int
	ForceFinish        *bool
	Interruption       map[string]any
	Error              map[string]any
	TotalCost          *float64
	Currency           *string
	TotalInputTokens   *int64
	TotalOutputTokens  *int64
	TotalTokens        *int64
	LLMCalls           *int
	ToolCalls          *int
	HumanInterventions *int
	ProcessingTimeMs   *int
	HumanWaitingTimeMs *int
	Cost               map[string]any
	Usage              map[string]any
	CostLimit          map[string]any
	Model              *string
	Provider           *string
	TraceS3Key         *string
	MetadataPatch      map[string]any
}

// AgentOperationStore is the PostgreSQL store for public.agent_operations.
type AgentOperationStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentOperationStore creates a per-request operation store.
func NewAgentOperationStore(
	db *sql.DB,
	opts AgentOperationStoreOptions,
) *AgentOperationStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentOperationStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *AgentOperationStore) requireReady(op string, ctx context.Context) error {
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

func (s *AgentOperationStore) workspaceIDPtr() *string {
	if s.workspaceID == "" {
		return nil
	}
	workspace := s.workspaceID
	return &workspace
}

func operationScopeCondition(
	b *queryBuilder,
	alias, userID, workspaceID string,
) string {
	if workspaceID == "" {
		user := b.add(userID)
		return alias + ".user_id = " + user + " AND " + alias + ".workspace_id IS NULL"
	}
	workspace := b.add(workspaceID)
	user := b.add(userID)
	return fmt.Sprintf(`%s.workspace_id = %s AND (%s.user_id = %s OR (
		%s.agent_id IS NOT NULL AND EXISTS (
			SELECT 1 FROM agents scope_agent
			WHERE scope_agent.id = %s.agent_id
				AND scope_agent.workspace_id = %s.workspace_id
				AND scope_agent.is_deleted IS NOT TRUE
				AND (scope_agent.visibility IS NULL
					OR scope_agent.visibility = 'public'
					OR scope_agent.user_id = %s)
		)
	))`, alias, workspace, alias, user, alias, alias, alias, user)
}

const agentOperationColumns = `o.id, o.user_id, o.workspace_id, o.agent_id,
	o.topic_id, o.thread_id, o.task_id, o.chat_group_id, o.parent_operation_id,
	o.status, o.completion_reason, o.started_at, o.completed_at, o.step_count,
	o.max_steps, o.force_finish, o.interruption, o.error,
	o.total_cost::double precision, o.currency, o.total_input_tokens,
	o.total_output_tokens, o.total_tokens, o.llm_calls, o.tool_calls,
	o.human_interventions, o.processing_time_ms, o.human_waiting_time_ms,
	o.cost, o.usage, o.cost_limit, o.model, o.provider, o.model_runtime_config,
	o.trigger, o.app_context, o.trace_s3_key, o.metadata, o.accessed_at,
	o.created_at, o.updated_at, o.verify_status, o.verify_plan,
	o.verify_plan_confirmed_at`

func scanAgentOperation(row rowScanner) (*AgentOperationRecord, error) {
	var (
		rec                   AgentOperationRecord
		workspaceID           sql.NullString
		agentID               sql.NullString
		topicID               sql.NullString
		threadID              sql.NullString
		taskID                sql.NullString
		chatGroupID           sql.NullString
		parentOperationID     sql.NullString
		completionReason      sql.NullString
		startedAt             sql.NullTime
		completedAt           sql.NullTime
		stepCount             sql.NullInt64
		maxSteps              sql.NullInt64
		forceFinish           sql.NullBool
		interruptionRaw       []byte
		errorRaw              []byte
		totalCost             sql.NullFloat64
		totalInputTokens      sql.NullInt64
		totalOutputTokens     sql.NullInt64
		totalTokens           sql.NullInt64
		llmCalls              sql.NullInt64
		toolCalls             sql.NullInt64
		humanInterventions    sql.NullInt64
		processingTimeMs      sql.NullInt64
		humanWaitingTimeMs    sql.NullInt64
		costRaw               []byte
		usageRaw              []byte
		costLimitRaw          []byte
		model                 sql.NullString
		provider              sql.NullString
		modelRuntimeConfigRaw []byte
		trigger               sql.NullString
		appContextRaw         []byte
		traceS3Key            sql.NullString
		metadataRaw           []byte
		verifyStatus          sql.NullString
		verifyPlanRaw         []byte
		verifyPlanConfirmedAt sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &agentID, &topicID, &threadID,
		&taskID, &chatGroupID, &parentOperationID, &rec.Status,
		&completionReason, &startedAt, &completedAt, &stepCount, &maxSteps,
		&forceFinish, &interruptionRaw, &errorRaw, &totalCost, &rec.Currency,
		&totalInputTokens, &totalOutputTokens, &totalTokens, &llmCalls,
		&toolCalls, &humanInterventions, &processingTimeMs,
		&humanWaitingTimeMs, &costRaw, &usageRaw, &costLimitRaw, &model,
		&provider, &modelRuntimeConfigRaw, &trigger, &appContextRaw,
		&traceS3Key, &metadataRaw, &rec.AccessedAt, &rec.CreatedAt,
		&rec.UpdatedAt, &verifyStatus, &verifyPlanRaw, &verifyPlanConfirmedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AgentID = nullableString(agentID)
	rec.TopicID = nullableString(topicID)
	rec.ThreadID = nullableString(threadID)
	rec.TaskID = nullableString(taskID)
	rec.ChatGroupID = nullableString(chatGroupID)
	rec.ParentOperationID = nullableString(parentOperationID)
	rec.CompletionReason = nullableString(completionReason)
	rec.StartedAt = nullableTime(startedAt)
	rec.CompletedAt = nullableTime(completedAt)
	rec.StepCount = nullableInt(stepCount)
	rec.MaxSteps = nullableInt(maxSteps)
	rec.ForceFinish = nullableBool(forceFinish)
	rec.TotalCost = nullableFloat64(totalCost)
	rec.TotalInputTokens = nullableInt64(totalInputTokens)
	rec.TotalOutputTokens = nullableInt64(totalOutputTokens)
	rec.TotalTokens = nullableInt64(totalTokens)
	rec.LLMCalls = nullableInt(llmCalls)
	rec.ToolCalls = nullableInt(toolCalls)
	rec.HumanInterventions = nullableInt(humanInterventions)
	rec.ProcessingTimeMs = nullableInt(processingTimeMs)
	rec.HumanWaitingTimeMs = nullableInt(humanWaitingTimeMs)
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	rec.Trigger = nullableString(trigger)
	rec.TraceS3Key = nullableString(traceS3Key)
	rec.VerifyStatus = nullableString(verifyStatus)
	rec.VerifyPlanConfirmedAt = nullableTime(verifyPlanConfirmedAt)
	for _, target := range []struct {
		raw []byte
		dst *map[string]any
	}{
		{interruptionRaw, &rec.Interruption},
		{errorRaw, &rec.Error},
		{costRaw, &rec.Cost},
		{usageRaw, &rec.Usage},
		{costLimitRaw, &rec.CostLimit},
		{modelRuntimeConfigRaw, &rec.ModelRuntimeConfig},
		{appContextRaw, &rec.AppContext},
		{metadataRaw, &rec.Metadata},
	} {
		decoded, err := decodeJSONObject(target.raw)
		if err != nil {
			return nil, err
		}
		*target.dst = decoded
	}
	verifyPlan, err := decodeJSONValue(verifyPlanRaw)
	if err != nil {
		return nil, err
	}
	rec.VerifyPlan = verifyPlan
	return &rec, nil
}

func (s *AgentOperationStore) getOperation(
	ctx context.Context,
	db dbTX,
	op, id string,
	forUpdate bool,
) (*AgentOperationRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "operation id is required")
	}
	b := &queryBuilder{}
	where := "o.id = " + b.add(id) + " AND " +
		operationScopeCondition(b, "o", s.userID, s.workspaceID)
	query := `SELECT ` + agentOperationColumns +
		` FROM agent_operations o WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentOperation(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "operation not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentOperationStore) getOperationByIDUnscoped(
	ctx context.Context,
	tx *sql.Tx,
	op, id string,
) (*AgentOperationRecord, error) {
	b := &queryBuilder{}
	query := `SELECT ` + agentOperationColumns +
		` FROM agent_operations o WHERE o.id = ` + b.add(id) + ` FOR UPDATE`
	rec, err := scanAgentOperation(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentOperationStore) requireReference(
	ctx context.Context,
	db dbTX,
	op, label, query string,
	args ...any,
) error {
	var one int
	err := db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, label+" not found in current scope")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentOperationStore) validateReferences(
	ctx context.Context,
	db dbTX,
	op string,
	input CreateAgentOperationInput,
) error {
	if input.AgentID != nil {
		b := &queryBuilder{}
		conditions := []string{"a.id = " + b.add(*input.AgentID), "a.is_deleted IS NOT TRUE"}
		if s.workspaceID == "" {
			conditions = append(conditions,
				"a.user_id = "+b.add(s.userID),
				"a.workspace_id IS NULL",
			)
		} else {
			conditions = append(conditions,
				"a.workspace_id = "+b.add(s.workspaceID),
				"(a.visibility IS NULL OR a.visibility = 'public' OR a.user_id = "+b.add(s.userID)+")",
			)
		}
		if err := s.requireReference(ctx, db, op, "agent",
			`SELECT 1 FROM agents a WHERE `+strings.Join(conditions, " AND "),
			b.args...,
		); err != nil {
			return err
		}
	}
	if input.TopicID != nil {
		if err := s.validateTopicReference(ctx, db, op, *input.TopicID); err != nil {
			return err
		}
	}
	if input.ChatGroupID != nil {
		if err := s.validateGroupReference(ctx, db, op, *input.ChatGroupID); err != nil {
			return err
		}
	}
	if input.ThreadID != nil {
		b := &queryBuilder{}
		conditions := []string{"th.id = " + b.add(*input.ThreadID), "th.is_deleted IS NOT TRUE"}
		if s.workspaceID == "" {
			conditions = append(conditions,
				"th.user_id = "+b.add(s.userID),
				"th.workspace_id IS NULL",
			)
		} else {
			workspace := b.add(s.workspaceID)
			user := b.add(s.userID)
			conditions = append(conditions,
				"th.workspace_id = "+workspace,
				`EXISTS (
					SELECT 1 FROM topics thread_topic
					WHERE thread_topic.id = th.topic_id
						AND thread_topic.workspace_id = `+workspace+`
						AND thread_topic.is_deleted IS NOT TRUE
						AND (thread_topic.visibility IS NULL
							OR thread_topic.visibility = 'public'
							OR thread_topic.user_id = `+user+`)
				)`,
			)
		}
		if err := s.requireReference(ctx, db, op, "thread",
			`SELECT 1 FROM threads th WHERE `+strings.Join(conditions, " AND "),
			b.args...,
		); err != nil {
			return err
		}
	}
	if input.TaskID != nil {
		b := &queryBuilder{}
		conditions := []string{"t.id = " + b.add(*input.TaskID), "t.is_deleted IS NOT TRUE"}
		if s.workspaceID == "" {
			conditions = append(conditions,
				"t.created_by_user_id = "+b.add(s.userID),
				"t.workspace_id IS NULL",
			)
		} else {
			conditions = append(conditions,
				"t.workspace_id = "+b.add(s.workspaceID),
				"(t.visibility IS NULL OR t.visibility = 'public' OR t.created_by_user_id = "+b.add(s.userID)+")",
			)
		}
		if err := s.requireReference(ctx, db, op, "task",
			`SELECT 1 FROM tasks t WHERE `+strings.Join(conditions, " AND "),
			b.args...,
		); err != nil {
			return err
		}
	}
	if input.ParentOperationID != nil {
		if *input.ParentOperationID == input.ID {
			return invalidInputError(op, "parent operation cannot reference itself")
		}
		b := &queryBuilder{}
		query := `SELECT 1 FROM agent_operations parent_op WHERE parent_op.id = ` +
			b.add(*input.ParentOperationID) + ` AND ` +
			operationScopeCondition(b, "parent_op", s.userID, s.workspaceID)
		if err := s.requireReference(ctx, db, op, "parent operation", query, b.args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *AgentOperationStore) validateTopicReference(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	b := &queryBuilder{}
	conditions := []string{"t.id = " + b.add(id), "t.is_deleted IS NOT TRUE"}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"t.user_id = "+b.add(s.userID),
			"t.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"t.workspace_id = "+b.add(s.workspaceID),
			"(t.visibility IS NULL OR t.visibility = 'public' OR t.user_id = "+b.add(s.userID)+")",
		)
	}
	return s.requireReference(ctx, db, op, "topic",
		`SELECT 1 FROM topics t WHERE `+strings.Join(conditions, " AND "),
		b.args...,
	)
}

func (s *AgentOperationStore) validateGroupReference(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	b := &queryBuilder{}
	conditions := []string{"g.id = " + b.add(id), "g.is_deleted IS NOT TRUE"}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"g.user_id = "+b.add(s.userID),
			"g.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"g.workspace_id = "+b.add(s.workspaceID),
			"(g.visibility IS NULL OR g.visibility = 'public' OR g.user_id = "+b.add(s.userID)+")",
		)
	}
	return s.requireReference(ctx, db, op, "chat group",
		`SELECT 1 FROM chat_groups g WHERE `+strings.Join(conditions, " AND "),
		b.args...,
	)
}

// Create inserts or idempotently reuses one operation row.
func (s *AgentOperationStore) Create(
	ctx context.Context,
	rawInput CreateAgentOperationInput,
) (*AgentOperationRecord, bool, error) {
	const op = "create agent operation"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	now := s.now().UTC()
	input, err := normalizeCreateOperationInput(op, rawInput, now)
	if err != nil {
		return nil, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)

	existing, err := s.getOperationByIDUnscoped(ctx, tx, op, input.ID)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		rec, created, matchErr := s.matchCreateRequest(ctx, tx, op, existing, input, now)
		if matchErr != nil {
			return nil, false, matchErr
		}
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return rec, created, nil
	}
	if err := s.validateReferences(ctx, tx, op, input); err != nil {
		return nil, false, err
	}
	args, err := operationInsertArgs(op, input, s.userID, s.workspaceIDPtr(), now)
	if err != nil {
		return nil, false, err
	}
	query := `INSERT INTO agent_operations (
		id, user_id, agent_id, topic_id, thread_id, task_id, chat_group_id,
		parent_operation_id, status, completion_reason, started_at, completed_at,
		step_count, max_steps, force_finish, interruption, error, total_cost,
		currency, total_input_tokens, total_output_tokens, total_tokens,
		llm_calls, tool_calls, human_interventions, processing_time_ms,
		human_waiting_time_ms, cost, usage, cost_limit, model, provider,
		model_runtime_config, trigger, app_context, trace_s3_key, metadata,
		accessed_at, created_at, updated_at, workspace_id, verify_status,
		verify_plan, verify_plan_confirmed_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, $10, NULL, $11, $12,
		$13, $14::jsonb, $15::jsonb, $16::numeric, $17, $18, $19, $20, $21,
		$22, $23, $24, $25, $26::jsonb, $27::jsonb, $28::jsonb, $29, $30,
		$31::jsonb, $32, $33::jsonb, $34, $35::jsonb, $36, $37, $38, $39,
		$40, $41::jsonb, $42
	) ON CONFLICT (id) DO NOTHING RETURNING id`
	var insertedID string
	insertErr := tx.QueryRowContext(ctx, query, args...).Scan(&insertedID)
	if errors.Is(insertErr, sql.ErrNoRows) {
		concurrent, loadErr := s.getOperationByIDUnscoped(ctx, tx, op, input.ID)
		if loadErr != nil {
			return nil, false, loadErr
		}
		if concurrent == nil {
			return nil, false, conflictError(op, ErrOperationConflict)
		}
		rec, created, matchErr := s.matchCreateRequest(ctx, tx, op, concurrent, input, now)
		if matchErr != nil {
			return nil, false, matchErr
		}
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return rec, created, nil
	}
	if insertErr != nil {
		return nil, false, mapDBError(op, ctx, insertErr)
	}
	rec, err := s.getOperation(ctx, tx, op, insertedID, false)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return rec, true, nil
}

func operationInsertArgs(
	op string,
	input CreateAgentOperationInput,
	userID string,
	workspaceID *string,
	now time.Time,
) ([]any, error) {
	encodeObject := func(field string, value map[string]any) (any, error) {
		if value == nil {
			return nil, nil
		}
		if err := core.ValidateJSONObject(field, value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		return encodeJSONObjectArg(value)
	}
	encoded := make(map[string]any, 9)
	for field, value := range map[string]map[string]any{
		"interruption":       input.Interruption,
		"error":              input.Error,
		"cost":               input.Cost,
		"usage":              input.Usage,
		"costLimit":          input.CostLimit,
		"modelRuntimeConfig": input.ModelRuntimeConfig,
		"appContext":         input.AppContext,
		"metadata":           input.Metadata,
	} {
		arg, err := encodeObject(field, value)
		if err != nil {
			return nil, err
		}
		encoded[field] = arg
	}
	verifyPlan, err := encodeJSONValueArg(input.VerifyPlan)
	if err != nil {
		return nil, invalidInputError(op, "verifyPlan must be valid JSON")
	}
	var totalCost any
	if input.TotalCost != nil {
		totalCost = strconv.FormatFloat(*input.TotalCost, 'f', 6, 64)
	}
	return []any{
		input.ID,
		userID,
		nullableStringArg(input.AgentID),
		nullableStringArg(input.TopicID),
		nullableStringArg(input.ThreadID),
		nullableStringArg(input.TaskID),
		nullableStringArg(input.ChatGroupID),
		nullableStringArg(input.ParentOperationID),
		input.Status,
		nullableTimeArg(input.StartedAt),
		nullableIntValue(input.StepCount),
		nullableIntValue(input.MaxSteps),
		nullableBoolArg(input.ForceFinish),
		encoded["interruption"],
		encoded["error"],
		totalCost,
		input.Currency,
		nullableInt64Value(input.TotalInputTokens),
		nullableInt64Value(input.TotalOutputTokens),
		nullableInt64Value(input.TotalTokens),
		nullableIntValue(input.LLMCalls),
		nullableIntValue(input.ToolCalls),
		nullableIntValue(input.HumanInterventions),
		nullableIntValue(input.ProcessingTimeMs),
		nullableIntValue(input.HumanWaitingTimeMs),
		encoded["cost"],
		encoded["usage"],
		encoded["costLimit"],
		nullableStringArg(input.Model),
		nullableStringArg(input.Provider),
		encoded["modelRuntimeConfig"],
		nullableStringArg(input.Trigger),
		encoded["appContext"],
		nullableStringArg(input.TraceS3Key),
		encoded["metadata"],
		now,
		now,
		now,
		nullableStringArg(workspaceID),
		nullableStringArg(input.VerifyStatus),
		verifyPlan,
		nullableTimeArg(input.VerifyPlanConfirmedAt),
	}, nil
}

// Get returns one operation visible in the caller's scope.
func (s *AgentOperationStore) Get(
	ctx context.Context,
	id string,
) (*AgentOperationRecord, error) {
	const op = "get agent operation"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getOperation(ctx, s.db, op, id, false)
}

// List returns scoped operations with filters and pagination.
func (s *AgentOperationStore) List(
	ctx context.Context,
	params ListAgentOperationsParams,
) ([]*AgentOperationRecord, int, error) {
	const op = "list agent operations"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{operationScopeCondition(b, "o", s.userID, s.workspaceID)}
	if params.Status != nil && strings.TrimSpace(*params.Status) != "" {
		status := strings.TrimSpace(*params.Status)
		if !core.IsOperationStatus(status) {
			return nil, 0, invalidInputError(op, "status is not supported")
		}
		conditions = append(conditions, "o.status = "+b.add(status))
	}
	for _, filter := range []struct {
		column string
		value  *string
	}{
		{"o.agent_id", params.AgentID},
		{"o.topic_id", params.TopicID},
		{"o.thread_id", params.ThreadID},
		{"o.task_id", params.TaskID},
		{"o.chat_group_id", params.ChatGroupID},
		{"o.parent_operation_id", params.ParentOperationID},
		{"o.trigger", params.Trigger},
		{"o.model", params.Model},
		{"o.provider", params.Provider},
	} {
		if filter.value != nil && strings.TrimSpace(*filter.value) != "" {
			conditions = append(conditions, filter.column+" = "+b.add(strings.TrimSpace(*filter.value)))
		}
	}
	for _, filter := range []struct {
		column string
		from   *time.Time
		to     *time.Time
	}{
		{"o.created_at", params.CreatedFrom, params.CreatedTo},
		{"o.updated_at", params.UpdatedFrom, params.UpdatedTo},
		{"o.started_at", params.StartedFrom, params.StartedTo},
		{"o.completed_at", params.CompletedFrom, params.CompletedTo},
	} {
		if filter.from != nil && filter.to != nil && filter.from.After(*filter.to) {
			return nil, 0, invalidInputError(op, "time range start must not follow its end")
		}
		if filter.from != nil {
			conditions = append(conditions, filter.column+" >= "+b.add(filter.from.UTC()))
		}
		if filter.to != nil {
			conditions = append(conditions, filter.column+" <= "+b.add(filter.to.UTC()))
		}
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_operations o WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, invalidInputError(op, err.Error())
	}
	query := `SELECT ` + agentOperationColumns + ` FROM agent_operations o WHERE ` +
		where + ` ORDER BY o.created_at DESC, o.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentOperationRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentOperation(rows)
		if scanErr != nil {
			return nil, 0, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	return items, total, nil
}

func operationStatusReplayMatches(
	existing *AgentOperationRecord,
	input UpdateAgentOperationStatusInput,
) bool {
	if input.CompletionReason != nil && !stringPtrEqual(existing.CompletionReason, input.CompletionReason) {
		return false
	}
	if input.StartedAt != nil {
		if existing.StartedAt == nil || !existing.StartedAt.Equal(*input.StartedAt) {
			return false
		}
	}
	if input.CompletedAt != nil {
		if existing.CompletedAt == nil || !existing.CompletedAt.Equal(*input.CompletedAt) {
			return false
		}
	}
	if input.StepCount != nil && !intPtrEqual(existing.StepCount, input.StepCount) {
		return false
	}
	if input.MaxSteps != nil && !intPtrEqual(existing.MaxSteps, input.MaxSteps) {
		return false
	}
	if input.ForceFinish != nil && !boolPtrEqual(existing.ForceFinish, input.ForceFinish) {
		return false
	}
	if input.TotalCost != nil && !float64PtrEqual(existing.TotalCost, input.TotalCost) {
		return false
	}
	if input.Currency != nil && existing.Currency != *input.Currency {
		return false
	}
	if input.TotalInputTokens != nil && !int64PtrEqual(existing.TotalInputTokens, input.TotalInputTokens) {
		return false
	}
	if input.TotalOutputTokens != nil && !int64PtrEqual(existing.TotalOutputTokens, input.TotalOutputTokens) {
		return false
	}
	if input.TotalTokens != nil && !int64PtrEqual(existing.TotalTokens, input.TotalTokens) {
		return false
	}
	if input.LLMCalls != nil && !intPtrEqual(existing.LLMCalls, input.LLMCalls) {
		return false
	}
	if input.ToolCalls != nil && !intPtrEqual(existing.ToolCalls, input.ToolCalls) {
		return false
	}
	if input.HumanInterventions != nil && !intPtrEqual(existing.HumanInterventions, input.HumanInterventions) {
		return false
	}
	if input.ProcessingTimeMs != nil && !intPtrEqual(existing.ProcessingTimeMs, input.ProcessingTimeMs) {
		return false
	}
	if input.HumanWaitingTimeMs != nil && !intPtrEqual(existing.HumanWaitingTimeMs, input.HumanWaitingTimeMs) {
		return false
	}
	if input.Interruption != nil && !jsonValuesEqual(existing.Interruption, input.Interruption) {
		return false
	}
	if input.Error != nil && !jsonValuesEqual(existing.Error, input.Error) {
		return false
	}
	if input.Cost != nil && !jsonValuesEqual(existing.Cost, input.Cost) {
		return false
	}
	if input.Usage != nil && !jsonValuesEqual(existing.Usage, input.Usage) {
		return false
	}
	if input.CostLimit != nil && !jsonValuesEqual(existing.CostLimit, input.CostLimit) {
		return false
	}
	if input.Model != nil && !stringPtrEqual(existing.Model, input.Model) {
		return false
	}
	if input.Provider != nil && !stringPtrEqual(existing.Provider, input.Provider) {
		return false
	}
	if input.TraceS3Key != nil && !stringPtrEqual(existing.TraceS3Key, input.TraceS3Key) {
		return false
	}
	if input.MetadataPatch != nil {
		merged := make(map[string]any, len(existing.Metadata)+len(input.MetadataPatch))
		for key, value := range existing.Metadata {
			merged[key] = value
		}
		for key, value := range input.MetadataPatch {
			merged[key] = value
		}
		if !jsonValuesEqual(existing.Metadata, merged) {
			return false
		}
	}
	return true
}

// UpdateStatus advances one visible operation through the state machine.
func (s *AgentOperationStore) UpdateStatus(
	ctx context.Context,
	id string,
	rawInput UpdateAgentOperationStatusInput,
) (*AgentOperationRecord, bool, error) {
	const op = "update agent operation status"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	input := rawInput
	input.Status = strings.TrimSpace(input.Status)
	if !core.IsOperationStatus(input.Status) {
		return nil, false, invalidInputError(op, "status is not supported")
	}
	if input.ExpectedStatus != nil {
		expected := strings.TrimSpace(*input.ExpectedStatus)
		if !core.IsOperationStatus(expected) {
			return nil, false, invalidInputError(op, "expectedStatus is not supported")
		}
		input.ExpectedStatus = &expected
	}
	if input.CompletionReason != nil {
		reason := strings.TrimSpace(*input.CompletionReason)
		if reason != "" && !core.IsOperationCompletionReason(reason) {
			return nil, false, invalidInputError(op, "completionReason is not supported")
		}
		if reason == "" {
			input.CompletionReason = nil
		} else {
			input.CompletionReason = &reason
		}
	}
	if input.Currency != nil {
		currency := strings.TrimSpace(*input.Currency)
		if currency == "" {
			return nil, false, invalidInputError(op, "currency must not be blank")
		}
		input.Currency = &currency
	}
	if input.StartedAt != nil {
		started := input.StartedAt.UTC()
		input.StartedAt = &started
	}
	if input.CompletedAt != nil {
		completed := input.CompletedAt.UTC()
		input.CompletedAt = &completed
	}
	if err := validateOperationNumericFields(
		op,
		input.TotalCost,
		input.StepCount,
		input.MaxSteps,
		input.TotalInputTokens,
		input.TotalOutputTokens,
		input.TotalTokens,
		input.LLMCalls,
		input.ToolCalls,
		input.HumanInterventions,
		input.ProcessingTimeMs,
		input.HumanWaitingTimeMs,
	); err != nil {
		return nil, false, err
	}
	for field, value := range map[string]map[string]any{
		"interruption":  input.Interruption,
		"error":         input.Error,
		"cost":          input.Cost,
		"usage":         input.Usage,
		"costLimit":     input.CostLimit,
		"metadataPatch": input.MetadataPatch,
	} {
		if value != nil {
			if err := core.ValidateJSONObject(field, value); err != nil {
				return nil, false, invalidInputError(op, err.Error())
			}
		}
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	existing, err := s.getOperation(ctx, tx, op, id, true)
	if err != nil {
		return nil, false, err
	}
	if input.ExpectedStatus != nil && existing.Status != *input.ExpectedStatus {
		return nil, false, stateError(op, ErrOperationInvalidState)
	}
	if !core.CanTransitionOperationStatus(existing.Status, input.Status) {
		return nil, false, stateError(op, ErrOperationInvalidState)
	}
	if existing.Status == input.Status && core.IsTerminalOperationStatus(input.Status) {
		if !operationStatusReplayMatches(existing, input) {
			return nil, false, stateError(op, ErrOperationInvalidState)
		}
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return existing, true, nil
	}
	if input.CompletedAt != nil && !core.IsTerminalOperationStatus(input.Status) {
		return nil, false, invalidInputError(op, "completedAt is only valid for terminal statuses")
	}
	if existing.Status == input.Status && !core.IsTerminalOperationStatus(input.Status) &&
		!operationStatusUpdateHasPayload(input) {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return existing, true, nil
	}
	b := &queryBuilder{}
	sets := []string{
		"status = " + b.add(input.Status),
		"updated_at = " + b.add(now),
		"accessed_at = " + b.add(now),
	}
	if input.CompletionReason != nil {
		sets = append(sets, "completion_reason = "+b.add(*input.CompletionReason))
	} else if core.IsTerminalOperationStatus(input.Status) && existing.CompletionReason == nil {
		sets = append(sets, "completion_reason = "+b.add(core.DefaultOperationCompletionReason(input.Status)))
	}
	if input.StartedAt != nil {
		sets = append(sets, "started_at = "+b.add(*input.StartedAt))
	} else if existing.Status == core.OperationStatusIdle &&
		input.Status == core.OperationStatusRunning && existing.StartedAt == nil {
		sets = append(sets, "started_at = "+b.add(now))
	}
	if input.CompletedAt != nil {
		sets = append(sets, "completed_at = "+b.add(*input.CompletedAt))
	} else if core.IsTerminalOperationStatus(input.Status) && existing.CompletedAt == nil {
		sets = append(sets, "completed_at = "+b.add(now))
	}
	appendInt := func(column string, value *int) {
		if value != nil {
			sets = append(sets, column+" = "+b.add(*value))
		}
	}
	appendInt64 := func(column string, value *int64) {
		if value != nil {
			sets = append(sets, column+" = "+b.add(*value))
		}
	}
	appendString := func(column string, value *string) {
		if value != nil {
			sets = append(sets, column+" = "+b.add(*value))
		}
	}
	if input.ForceFinish != nil {
		sets = append(sets, "force_finish = "+b.add(*input.ForceFinish))
	}
	if input.TotalCost != nil {
		sets = append(sets, "total_cost = "+b.add(strconv.FormatFloat(*input.TotalCost, 'f', 6, 64))+"::numeric")
	}
	appendInt("step_count", input.StepCount)
	appendInt("max_steps", input.MaxSteps)
	appendInt("llm_calls", input.LLMCalls)
	appendInt("tool_calls", input.ToolCalls)
	appendInt("human_interventions", input.HumanInterventions)
	appendInt("processing_time_ms", input.ProcessingTimeMs)
	appendInt("human_waiting_time_ms", input.HumanWaitingTimeMs)
	appendInt64("total_input_tokens", input.TotalInputTokens)
	appendInt64("total_output_tokens", input.TotalOutputTokens)
	appendInt64("total_tokens", input.TotalTokens)
	appendString("currency", input.Currency)
	appendString("model", input.Model)
	appendString("provider", input.Provider)
	appendString("trace_s3_key", input.TraceS3Key)
	for _, field := range []struct {
		column string
		value  map[string]any
	}{
		{"interruption", input.Interruption},
		{"error", input.Error},
		{"cost", input.Cost},
		{"usage", input.Usage},
		{"cost_limit", input.CostLimit},
	} {
		if field.value != nil {
			encoded, encodeErr := encodeJSONObjectArg(field.value)
			if encodeErr != nil {
				return nil, false, invalidInputError(op, encodeErr.Error())
			}
			sets = append(sets, field.column+" = "+b.add(encoded)+"::jsonb")
		}
	}
	if input.MetadataPatch != nil {
		encoded, encodeErr := encodeJSONObjectArg(input.MetadataPatch)
		if encodeErr != nil {
			return nil, false, invalidInputError(op, encodeErr.Error())
		}
		sets = append(sets, "metadata = coalesce(metadata, '{}'::jsonb) || "+
			b.add(encoded)+"::jsonb")
	}
	where := "id = " + b.add(existing.ID) + " AND status = " + b.add(existing.Status) +
		" AND " + operationScopeCondition(b, "agent_operations", s.userID, s.workspaceID)
	query := "UPDATE agent_operations SET " + strings.Join(sets, ", ") +
		" WHERE " + where + " RETURNING id"
	var updatedID string
	err = tx.QueryRowContext(ctx, query, b.args...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, stateError(op, ErrOperationInvalidState)
	}
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	updated, err := s.getOperation(ctx, tx, op, updatedID, false)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return updated, false, nil
}

func operationStatusUpdateHasPayload(input UpdateAgentOperationStatusInput) bool {
	return input.CompletionReason != nil ||
		input.StartedAt != nil ||
		input.CompletedAt != nil ||
		input.StepCount != nil ||
		input.MaxSteps != nil ||
		input.ForceFinish != nil ||
		input.Interruption != nil ||
		input.Error != nil ||
		input.TotalCost != nil ||
		input.Currency != nil ||
		input.TotalInputTokens != nil ||
		input.TotalOutputTokens != nil ||
		input.TotalTokens != nil ||
		input.LLMCalls != nil ||
		input.ToolCalls != nil ||
		input.HumanInterventions != nil ||
		input.ProcessingTimeMs != nil ||
		input.HumanWaitingTimeMs != nil ||
		input.Cost != nil ||
		input.Usage != nil ||
		input.CostLimit != nil ||
		input.Model != nil ||
		input.Provider != nil ||
		input.TraceS3Key != nil ||
		input.MetadataPatch != nil
}
