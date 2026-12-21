package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// AgentCronJobStoreOptions configures a per-request cron job store.
type AgentCronJobStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// CreateAgentCronJobInput is the insert payload for public.agent_cron_jobs.
type CreateAgentCronJobInput struct {
	ID                  string
	AgentID             string
	GroupID             *string
	Name                *string
	Description         *string
	Enabled             *bool
	CronPattern         string
	Timezone            *string
	Content             string
	EditData            any
	MaxExecutions       *int
	ExecutionConditions map[string]any
}

// AgentCronJobUpdate is the tri-state patch accepted by Update.
type AgentCronJobUpdate struct {
	Name                Optional[*string]
	Description         Optional[*string]
	Enabled             Optional[bool]
	CronPattern         Optional[string]
	Timezone            Optional[*string]
	Content             Optional[string]
	EditData            Optional[any]
	MaxExecutions       Optional[*int]
	ExecutionConditions Optional[map[string]any]
}

// Empty reports whether the patch carries no field updates.
func (u AgentCronJobUpdate) Empty() bool {
	return !u.Name.Set && !u.Description.Set && !u.Enabled.Set && !u.CronPattern.Set &&
		!u.Timezone.Set && !u.Content.Set && !u.EditData.Set && !u.MaxExecutions.Set &&
		!u.ExecutionConditions.Set
}

// ListAgentCronJobsParams filters and paginates scoped cron jobs.
type ListAgentCronJobsParams struct {
	AgentID *string
	GroupID *string
	Enabled *bool
	Keyword *string
	Limit   int
	Offset  int
}

// AgentCronJobRecord mirrors one public.agent_cron_jobs row.
type AgentCronJobRecord struct {
	ID                  string
	AgentID             string
	GroupID             *string
	UserID              string
	WorkspaceID         *string
	Name                *string
	Description         *string
	Enabled             bool
	CronPattern         string
	Timezone            *string
	Content             string
	EditData            any
	MaxExecutions       *int
	RemainingExecutions *int
	ExecutionConditions map[string]any
	LastExecutedAt      *time.Time
	TotalExecutions     int
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
	DeletedAt           *time.Time
	IsDeleted           *bool
}

// AgentCronJobStore is the PostgreSQL store for public.agent_cron_jobs.
type AgentCronJobStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentCronJobStore creates a per-request cron job store.
func NewAgentCronJobStore(db *sql.DB, opts AgentCronJobStoreOptions) *AgentCronJobStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentCronJobStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *AgentCronJobStore) workspaceIDPtr() *string {
	if s.workspaceID == "" {
		return nil
	}
	workspace := s.workspaceID
	return &workspace
}

func (s *AgentCronJobStore) requireReady(op string, ctx context.Context) error {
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

const agentCronJobColumns = `c.id, c.agent_id, c.group_id, c.user_id, c.workspace_id,
	c.name, c.description, c.enabled, c.cron_pattern, c.timezone, c.content, c.edit_data,
	c.max_executions, c.remaining_executions, c.execution_conditions,
	c.last_executed_at, c.total_executions, c.accessed_at, c.created_at, c.updated_at,
	c.deleted_at, c.is_deleted`

const agentCronJobReturningColumns = `id, agent_id, group_id, user_id, workspace_id,
	name, description, enabled, cron_pattern, timezone, content, edit_data,
	max_executions, remaining_executions, execution_conditions,
	last_executed_at, total_executions, accessed_at, created_at, updated_at,
	deleted_at, is_deleted`

func scanAgentCronJob(row rowScanner) (*AgentCronJobRecord, error) {
	var (
		rec             AgentCronJobRecord
		groupID         sql.NullString
		workspaceID     sql.NullString
		name            sql.NullString
		description     sql.NullString
		enabled         sql.NullBool
		timezone        sql.NullString
		editData        []byte
		maxExecutions   sql.NullInt64
		remaining       sql.NullInt64
		conditions      []byte
		lastExecutedAt  sql.NullTime
		totalExecutions sql.NullInt64
		deletedAt       sql.NullTime
		isDeleted       sql.NullBool
	)
	if err := row.Scan(
		&rec.ID, &rec.AgentID, &groupID, &rec.UserID, &workspaceID,
		&name, &description, &enabled, &rec.CronPattern, &timezone, &rec.Content, &editData,
		&maxExecutions, &remaining, &conditions,
		&lastExecutedAt, &totalExecutions, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
		&deletedAt, &isDeleted,
	); err != nil {
		return nil, err
	}
	rec.GroupID = nullableString(groupID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Name = nullableString(name)
	rec.Description = nullableString(description)
	if enabled.Valid {
		rec.Enabled = enabled.Bool
	} else {
		rec.Enabled = true
	}
	rec.Timezone = nullableString(timezone)
	value, err := decodeJSONValue(editData)
	if err != nil {
		return nil, err
	}
	rec.EditData = value
	rec.MaxExecutions = nullableInt(maxExecutions)
	rec.RemainingExecutions = nullableInt(remaining)
	executionConditions, err := decodeJSONObject(conditions)
	if err != nil {
		return nil, err
	}
	rec.ExecutionConditions = executionConditions
	rec.LastExecutedAt = nullableTime(lastExecutedAt)
	if totalExecutions.Valid {
		rec.TotalExecutions = int(totalExecutions.Int64)
	}
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	return &rec, nil
}

func (s *AgentCronJobStore) requireVisibleAgent(
	ctx context.Context,
	db dbTX,
	op, agentID string,
) error {
	if strings.TrimSpace(agentID) == "" {
		return invalidInputError(op, "agent id is required")
	}
	b := &queryBuilder{}
	idPlaceholder := b.add(strings.TrimSpace(agentID))
	condition := agentScopeCondition(b, s.userID, s.workspaceID, "ag")
	query := `SELECT 1 FROM agents ag WHERE ag.id = ` + idPlaceholder + ` AND ` + condition
	var one int
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "agent not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentCronJobStore) requireVisibleGroup(
	ctx context.Context,
	db dbTX,
	op string,
	groupID *string,
) error {
	if groupID == nil || strings.TrimSpace(*groupID) == "" {
		return nil
	}
	b := &queryBuilder{}
	idPlaceholder := b.add(strings.TrimSpace(*groupID))
	condition := scopedVisibilityCondition(b, "cg", s.userID, s.workspaceID)
	query := `SELECT 1 FROM chat_groups cg WHERE cg.id = ` + idPlaceholder +
		` AND ` + condition + ` AND ` + scopedLiveCondition("cg")
	var one int
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "chat group not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// Create inserts one scoped cron job for a visible live agent.
func (s *AgentCronJobStore) Create(
	ctx context.Context,
	input CreateAgentCronJobInput,
) (*AgentCronJobRecord, error) {
	const op = "create agent cron job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return nil, invalidInputError(op, "cron job id is required")
	}
	agentID := strings.TrimSpace(input.AgentID)
	cronPattern := strings.TrimSpace(input.CronPattern)
	if err := core.ValidateCronPattern(cronPattern); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, invalidInputError(op, "content is required")
	}
	if err := core.ValidateCronMaxExecutions(input.MaxExecutions); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if err := core.ValidateExecutionConditions(input.ExecutionConditions); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	timezone := core.DefaultCronTimezone
	if input.Timezone != nil && strings.TrimSpace(*input.Timezone) != "" {
		timezone = strings.TrimSpace(*input.Timezone)
	}
	if err := core.ValidateCronTimezone(timezone); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	groupID := normalizeOptionalID(input.GroupID)
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	editDataArg, err := encodeJSONValueArg(input.EditData)
	if err != nil {
		return nil, invalidInputError(op, "edit data must be valid JSON")
	}
	conditionsArg, err := encodeJSONObjectArg(input.ExecutionConditions)
	if err != nil {
		return nil, invalidInputError(op, "execution conditions must be a JSON object")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if err := s.requireVisibleAgent(ctx, tx, op, agentID); err != nil {
		return nil, err
	}
	if err := s.requireVisibleGroup(ctx, tx, op, groupID); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	b := &queryBuilder{}
	maxExecutionsArg := nullableIntValue(input.MaxExecutions)
	args := []string{
		b.add(id),
		b.add(agentID),
		b.add(nullableStringArg(groupID)),
		b.add(s.userID),
		b.add(nullableStringArg(s.workspaceIDPtr())),
		b.add(nullableStringArg(input.Name)),
		b.add(nullableStringArg(input.Description)),
		b.add(enabled),
		b.add(cronPattern),
		b.add(timezone),
		b.add(input.Content),
		b.add(editDataArg),
		b.add(maxExecutionsArg),
		b.add(maxExecutionsArg),
		b.add(conditionsArg),
		b.add(0),
		b.add(now),
		b.add(now),
		b.add(now),
	}
	query := `INSERT INTO agent_cron_jobs AS c (
		id, agent_id, group_id, user_id, workspace_id, name, description, enabled,
		cron_pattern, timezone, content, edit_data, max_executions, remaining_executions,
		execution_conditions, total_executions, accessed_at, created_at, updated_at
	) VALUES (` + strings.Join(args, ", ") + `) RETURNING ` + agentCronJobReturningColumns
	rec, err := scanAgentCronJob(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentCronJobStore) getScoped(
	ctx context.Context,
	db dbTX,
	op, id string,
	forUpdate bool,
) (*AgentCronJobRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "cron job id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"c.id = " + b.add(id),
		scopedRowCondition(b, "c", s.userID, s.workspaceID),
		agentScopeCondition(b, s.userID, s.workspaceID, "ag"),
		scopedLiveCondition("c"),
	}
	query := `SELECT ` + agentCronJobColumns + `
		FROM agent_cron_jobs c
		JOIN agents ag ON ag.id = c.agent_id
		WHERE ` + strings.Join(conditions, " AND ")
	if forUpdate {
		query += ` FOR UPDATE OF c`
	}
	rec, err := scanAgentCronJob(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "cron job not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Get returns one live scoped cron job.
func (s *AgentCronJobStore) Get(ctx context.Context, id string) (*AgentCronJobRecord, error) {
	const op = "get agent cron job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getScoped(ctx, s.db, op, id, false)
}

// List returns scoped cron jobs for visible live agents.
func (s *AgentCronJobStore) List(
	ctx context.Context,
	params ListAgentCronJobsParams,
) ([]*AgentCronJobRecord, int, error) {
	const op = "list agent cron jobs"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{
		scopedRowCondition(b, "c", s.userID, s.workspaceID),
		agentScopeCondition(b, s.userID, s.workspaceID, "ag"),
		scopedLiveCondition("c"),
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		conditions = append(conditions, "c.agent_id = "+b.add(strings.TrimSpace(*params.AgentID)))
	}
	if params.GroupID != nil && strings.TrimSpace(*params.GroupID) != "" {
		conditions = append(conditions, "c.group_id = "+b.add(strings.TrimSpace(*params.GroupID)))
	}
	if params.Enabled != nil {
		conditions = append(conditions, "c.enabled = "+b.add(*params.Enabled))
	}
	if params.Keyword != nil && strings.TrimSpace(*params.Keyword) != "" {
		pattern := b.add("%" + strings.TrimSpace(*params.Keyword) + "%")
		conditions = append(conditions, fmt.Sprintf(
			"(c.name ILIKE %s OR COALESCE(c.description, '') ILIKE %s OR c.content ILIKE %s)",
			pattern, pattern, pattern,
		))
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_cron_jobs c JOIN agents ag ON ag.id = c.agent_id WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	limitClause, err := appendLimitOffset(b, params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + agentCronJobColumns + `
		FROM agent_cron_jobs c
		JOIN agents ag ON ag.id = c.agent_id
		WHERE ` + where + ` ORDER BY c.created_at DESC, c.id ASC` + limitClause
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentCronJobRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentCronJob(rows)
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

// Update patches configuration fields of one scoped live cron job.
func (s *AgentCronJobStore) Update(
	ctx context.Context,
	id string,
	update AgentCronJobUpdate,
) (*AgentCronJobRecord, error) {
	const op = "update agent cron job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if update.Empty() {
		return nil, invalidInputError(op, "at least one updatable field is required")
	}
	if update.CronPattern.Set {
		if err := core.ValidateCronPattern(update.CronPattern.Value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	if update.Timezone.Set && update.Timezone.Value != nil {
		if err := core.ValidateCronTimezone(*update.Timezone.Value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	if update.Content.Set && strings.TrimSpace(update.Content.Value) == "" {
		return nil, invalidInputError(op, "content must not be blank")
	}
	if update.MaxExecutions.Set {
		if err := core.ValidateCronMaxExecutions(update.MaxExecutions.Value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	if update.ExecutionConditions.Set {
		if err := core.ValidateExecutionConditions(update.ExecutionConditions.Value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	existing, err := s.getScoped(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 12)
	resetLastExecuted := false
	if update.Name.Set {
		sets = append(sets, "name = "+b.add(nullableStringArg(update.Name.Value)))
	}
	if update.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(update.Description.Value)))
	}
	if update.Enabled.Set {
		sets = append(sets, "enabled = "+b.add(update.Enabled.Value))
	}
	if update.CronPattern.Set {
		pattern := strings.TrimSpace(update.CronPattern.Value)
		sets = append(sets, "cron_pattern = "+b.add(pattern))
		if pattern != existing.CronPattern {
			resetLastExecuted = true
		}
	}
	if update.Timezone.Set {
		var timezone *string
		if update.Timezone.Value != nil {
			trimmed := strings.TrimSpace(*update.Timezone.Value)
			timezone = &trimmed
		}
		sets = append(sets, "timezone = "+b.add(nullableStringArg(timezone)))
		changed := (existing.Timezone == nil) != (timezone == nil)
		if !changed && timezone != nil && *existing.Timezone != *timezone {
			changed = true
		}
		if changed {
			resetLastExecuted = true
		}
	}
	if update.Content.Set {
		sets = append(sets, "content = "+b.add(update.Content.Value))
	}
	if update.EditData.Set {
		arg, encodeErr := encodeJSONValueArg(update.EditData.Value)
		if encodeErr != nil {
			return nil, invalidInputError(op, "edit data must be valid JSON")
		}
		sets = append(sets, "edit_data = "+b.add(arg))
	}
	if update.MaxExecutions.Set {
		arg := nullableIntValue(update.MaxExecutions.Value)
		placeholder := b.add(arg)
		sets = append(sets, "max_executions = "+placeholder)
		sets = append(sets, "remaining_executions = "+placeholder)
	}
	if update.ExecutionConditions.Set {
		arg, encodeErr := encodeJSONObjectArg(update.ExecutionConditions.Value)
		if encodeErr != nil {
			return nil, invalidInputError(op, "execution conditions must be a JSON object")
		}
		sets = append(sets, "execution_conditions = "+b.add(arg))
	}
	if resetLastExecuted {
		sets = append(sets, "last_executed_at = NULL")
	}
	sets = append(sets, "updated_at = "+b.add(s.now().UTC()))
	query := `UPDATE agent_cron_jobs AS c SET ` + strings.Join(sets, ", ") +
		` WHERE c.id = ` + b.add(strings.TrimSpace(id)) +
		` AND c.is_deleted IS NOT TRUE RETURNING ` + agentCronJobReturningColumns
	rec, err := scanAgentCronJob(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "cron job not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Delete soft-deletes one scoped live cron job and disables it.
func (s *AgentCronJobStore) Delete(
	ctx context.Context,
	id string,
) (bool, *time.Time, error) {
	const op = "delete agent cron job"
	if err := s.requireReady(op, ctx); err != nil {
		return false, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.getScoped(ctx, tx, op, id, true); err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil, nil
		}
		return false, nil, err
	}
	now := s.now().UTC()
	var deletedAt time.Time
	err = tx.QueryRowContext(ctx, `UPDATE agent_cron_jobs c
		SET deleted_at = $1, is_deleted = true, enabled = false, updated_at = $1
		WHERE c.id = $2 AND c.is_deleted IS NOT TRUE
		RETURNING c.deleted_at`,
		now, strings.TrimSpace(id),
	).Scan(&deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, nil, mapDBError(op, ctx, err)
	}
	return true, &deletedAt, nil
}

// Pause sets enabled=false on one scoped live cron job.
func (s *AgentCronJobStore) Pause(ctx context.Context, id string) (*AgentCronJobRecord, error) {
	const op = "pause agent cron job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.getScoped(ctx, tx, op, id, true); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	query := `UPDATE agent_cron_jobs AS c SET enabled = false, updated_at = $1
		WHERE c.id = $2 AND c.is_deleted IS NOT TRUE RETURNING ` + agentCronJobReturningColumns
	rec, err := scanAgentCronJob(tx.QueryRowContext(ctx, query, now, strings.TrimSpace(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "cron job not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// Resume enables one scoped live cron job. Without ResetExecutions an
// exhausted finite job fails with ErrCronJobExhausted.
func (s *AgentCronJobStore) Resume(
	ctx context.Context,
	id string,
	resetExecutions bool,
	maxExecutions *int,
) (*AgentCronJobRecord, error) {
	const op = "resume agent cron job"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if maxExecutions != nil {
		if err := core.ValidateCronMaxExecutions(maxExecutions); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	existing, err := s.getScoped(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	var (
		rec   *AgentCronJobRecord
		query string
		args  []any
	)
	if resetExecutions {
		nextMax := existing.MaxExecutions
		if maxExecutions != nil {
			value := *maxExecutions
			nextMax = &value
		}
		maxArg := nullableIntValue(nextMax)
		remainingArg := nullableIntValue(nextMax)
		query = `UPDATE agent_cron_jobs AS c
			SET enabled = true, last_executed_at = NULL, total_executions = 0,
				max_executions = $1, remaining_executions = $2, updated_at = $3
			WHERE c.id = $4 AND c.is_deleted IS NOT TRUE RETURNING ` + agentCronJobReturningColumns
		args = []any{maxArg, remainingArg, now, strings.TrimSpace(id)}
	} else {
		if existing.RemainingExecutions != nil && *existing.RemainingExecutions == 0 {
			return nil, stateError(op, ErrCronJobExhausted)
		}
		query = `UPDATE agent_cron_jobs AS c SET enabled = true, updated_at = $1
			WHERE c.id = $2 AND c.is_deleted IS NOT TRUE RETURNING ` + agentCronJobReturningColumns
		args = []any{now, strings.TrimSpace(id)}
	}
	rec, err = scanAgentCronJob(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "cron job not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}
