package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const agentEvalRunColumns = `r.id, r.dataset_id, r.target_agent_id, r.user_id,
	r.name, r.status, r.config, r.metrics, r.started_at, r.accessed_at,
	r.created_at, r.updated_at, r.experiment_id, r.parent_run_id, r.workspace_id`

func scanAgentEvalRun(row rowScanner) (*AgentEvalRunRecord, error) {
	var (
		rec           AgentEvalRunRecord
		targetAgentID sql.NullString
		name          sql.NullString
		configRaw     []byte
		metricsRaw    []byte
		startedAt     sql.NullTime
		experimentID  sql.NullString
		parentRunID   sql.NullString
		workspaceID   sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.DatasetID, &targetAgentID, &rec.UserID, &name, &rec.Status,
		&configRaw, &metricsRaw, &startedAt, &rec.AccessedAt, &rec.CreatedAt,
		&rec.UpdatedAt, &experimentID, &parentRunID, &workspaceID,
	); err != nil {
		return nil, err
	}
	rec.TargetAgentID = nullableString(targetAgentID)
	rec.Name = nullableString(name)
	rec.StartedAt = nullableTime(startedAt)
	rec.ExperimentID = nullableString(experimentID)
	rec.ParentRunID = nullableString(parentRunID)
	rec.WorkspaceID = nullableString(workspaceID)
	var err error
	if rec.Config, err = decodeJSONValue(configRaw); err != nil {
		return nil, err
	}
	if rec.Metrics, err = decodeJSONValue(metricsRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) getRun(
	ctx context.Context,
	db dbTX,
	op, id string,
	forUpdate bool,
) (*AgentEvalRunRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "run id is required")
	}
	b := &queryBuilder{}
	where := "r.id = " + b.add(id) + " AND " +
		evalScopeCondition(b, "r", s.userID, s.workspaceID)
	query := `SELECT ` + agentEvalRunColumns +
		` FROM agent_eval_runs r WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalRun(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "run not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentEvalStore) getRunByIDUnscoped(
	ctx context.Context,
	db dbTX,
	op, id string,
) (*AgentEvalRunRecord, error) {
	b := &queryBuilder{}
	query := `SELECT ` + agentEvalRunColumns +
		` FROM agent_eval_runs r WHERE r.id = ` + b.add(id)
	rec, err := scanAgentEvalRun(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func optionalStringEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func agentEvalRunMatchesCreate(
	existing *AgentEvalRunRecord,
	input CreateAgentEvalRunInput,
	status string,
) bool {
	return existing.DatasetID == input.DatasetID &&
		optionalStringEqual(existing.TargetAgentID, input.TargetAgentID) &&
		optionalStringEqual(existing.ExperimentID, input.ExperimentID) &&
		optionalStringEqual(existing.ParentRunID, input.ParentRunID) &&
		existing.Status == status &&
		evalJSONEqual(existing.Config, input.Config)
}

func evalJSONEqual(left, right any) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return reflect.DeepEqual(left, right)
	}
	return string(leftJSON) == string(rightJSON)
}

// CreateRun inserts one run. A supplied id is idempotent when the immutable
// create parameters match an existing run in the same scope.
func (s *AgentEvalStore) CreateRun(
	ctx context.Context,
	input CreateAgentEvalRunInput,
) (*AgentEvalRunRecord, bool, error) {
	const op = "create eval run"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return nil, false, invalidInputError(op, "run id is required")
	}
	input.ID = id
	input.DatasetID = strings.TrimSpace(input.DatasetID)
	if input.DatasetID == "" {
		return nil, false, invalidInputError(op, "dataset id is required")
	}
	status, err := core.NormalizeEvalRunInitialStatus(input.Status)
	if err != nil {
		return nil, false, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if input.ParentRunID != nil {
		parent, parentErr := s.getRun(ctx, tx, op, strings.TrimSpace(*input.ParentRunID), false)
		if errors.Is(parentErr, ErrNotFound) {
			return nil, false, referenceError(op, "parent run not found in current scope")
		}
		if parentErr != nil {
			return nil, false, parentErr
		}
		if input.DatasetID != parent.DatasetID {
			return nil, false, invalidInputError(
				op, "cannot override dataset when forking a run")
		}
		if input.TargetAgentID != nil &&
			!optionalStringEqual(input.TargetAgentID, parent.TargetAgentID) {
			return nil, false, invalidInputError(
				op, "cannot override target agent when forking a run")
		}
		if input.Config != nil {
			if configMap, ok := input.Config.(map[string]any); !ok || len(configMap) > 0 {
				return nil, false, invalidInputError(
					op, "cannot override config when forking a run")
			}
		}
		input.TargetAgentID = parent.TargetAgentID
		input.Config = parent.Config
	} else {
		if err := s.requireVisibleDataset(ctx, tx, op, input.DatasetID); err != nil {
			return nil, false, err
		}
		if input.TargetAgentID != nil {
			if err := s.requireVisibleAgent(ctx, tx, op, *input.TargetAgentID); err != nil {
				return nil, false, err
			}
		}
	}
	if input.ExperimentID != nil {
		if err := s.requireVisibleExperiment(ctx, tx, op, *input.ExperimentID); err != nil {
			return nil, false, err
		}
	}
	existing, err := s.getRunByIDUnscoped(ctx, tx, op, id)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		if !s.scopeMatches(&existing.UserID, existing.WorkspaceID) {
			return nil, false, conflictError(op, ErrEvalIDConflict)
		}
		if !agentEvalRunMatchesCreate(existing, input, status) {
			return nil, false, conflictError(op, ErrEvalIDConflict)
		}
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return existing, false, nil
	}
	configArg, err := encodeEvalJSON(input.Config)
	if err != nil {
		return nil, false, err
	}
	now := s.nowUTC()
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_runs AS r (
		id, dataset_id, target_agent_id, user_id, name, status, config, metrics,
		started_at, accessed_at, created_at, updated_at, experiment_id,
		parent_run_id, workspace_id
	) VALUES (
		` + b.add(id) + `, ` + b.add(input.DatasetID) + `, ` +
		b.add(nullableStringArg(input.TargetAgentID)) + `, ` + b.add(s.userID) + `, ` +
		b.add(nullableStringArg(input.Name)) + `, ` + b.add(status) + `, ` +
		b.add(configArg) + `, NULL, NULL, ` + b.add(now) + `, ` + b.add(now) + `, ` +
		b.add(now) + `, ` + b.add(nullableStringArg(input.ExperimentID)) + `, ` +
		b.add(nullableStringArg(input.ParentRunID)) + `, ` +
		b.add(nullableStringArg(s.workspaceIDPtr())) + `
	) RETURNING ` + agentEvalRunColumns
	rec, err := scanAgentEvalRun(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		mapped := mapDBError(op, ctx, err)
		if errors.Is(mapped, ErrEvalIDConflict) {
			winner, lookupErr := s.getRunByIDUnscoped(ctx, tx, op, id)
			if lookupErr == nil && winner != nil &&
				s.scopeMatches(&winner.UserID, winner.WorkspaceID) &&
				agentEvalRunMatchesCreate(winner, input, status) {
				if commitErr := tx.Commit(); commitErr != nil {
					return nil, false, mapDBError(op, ctx, commitErr)
				}
				return winner, false, nil
			}
		}
		return nil, false, mapped
	}
	if rec.ExperimentID != nil {
		touchBuilder := &queryBuilder{}
		touchWhere := "x.id = " + touchBuilder.add(*rec.ExperimentID) + " AND " +
			evalScopeCondition(touchBuilder, "x", s.userID, s.workspaceID)
		if _, touchErr := tx.ExecContext(ctx,
			`UPDATE agent_eval_experiments x SET accessed_at = `+
				touchBuilder.add(now)+`, updated_at = `+touchBuilder.add(now)+
				` WHERE `+touchWhere,
			touchBuilder.args...,
		); touchErr != nil {
			return nil, false, mapDBError(op, ctx, touchErr)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return rec, true, nil
}

// GetRun returns one scoped run.
func (s *AgentEvalStore) GetRun(
	ctx context.Context,
	id string,
) (*AgentEvalRunRecord, error) {
	const op = "get eval run"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getRun(ctx, s.db, op, id, false)
}

func (s *AgentEvalStore) listRunsByExperiment(
	ctx context.Context,
	experimentID, op string,
) ([]*AgentEvalRunRecord, error) {
	b := &queryBuilder{}
	where := "r.experiment_id = " + b.add(experimentID) + " AND " +
		evalScopeCondition(b, "r", s.userID, s.workspaceID)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+agentEvalRunColumns+` FROM agent_eval_runs r WHERE `+
			where+` ORDER BY r.created_at DESC, r.id DESC`,
		b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentEvalRunRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalRun(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// ListRuns lists scoped runs with filters and pagination.
func (s *AgentEvalStore) ListRuns(
	ctx context.Context,
	params ListAgentEvalRunsParams,
) ([]*AgentEvalRunRecord, int, error) {
	const op = "list eval runs"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{evalScopeCondition(b, "r", s.userID, s.workspaceID)}
	if id := trimmedOptional(params.DatasetID); id != "" {
		conditions = append(conditions, "r.dataset_id = "+b.add(id))
	}
	if id := trimmedOptional(params.ExperimentID); id != "" {
		conditions = append(conditions, "r.experiment_id = "+b.add(id))
	}
	if id := trimmedOptional(params.TargetAgentID); id != "" {
		conditions = append(conditions, "r.target_agent_id = "+b.add(id))
	}
	if status := trimmedOptional(params.Status); status != "" {
		conditions = append(conditions, "r.status = "+b.add(status))
	}
	if id := trimmedOptional(params.BenchmarkID); id != "" {
		conditions = append(conditions,
			"EXISTS (SELECT 1 FROM agent_eval_datasets d WHERE d.id = r.dataset_id AND d.benchmark_id = "+
				b.add(id)+")")
	}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		conditions = append(conditions,
			"COALESCE(r.name, '') ILIKE "+b.add("%"+keyword+"%"))
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_runs r WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalRunColumns +
		` FROM agent_eval_runs r WHERE ` + where +
		` ORDER BY r.created_at DESC, r.id DESC`
	if params.Limit > 0 {
		query += ` LIMIT ` + b.add(params.Limit)
		if params.Offset > 0 {
			query += ` OFFSET ` + b.add(params.Offset)
		}
	} else if params.Offset > 0 {
		query += ` OFFSET ` + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentEvalRunRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalRun(rows)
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

// UpdateRun patches one scoped run. Dataset, target agent and experiment
// identity may only change while the run is still idle.
func (s *AgentEvalStore) UpdateRun(
	ctx context.Context,
	id string,
	input UpdateAgentEvalRunInput,
) (*AgentEvalRunRecord, error) {
	const op = "update eval run"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getRun(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	if input.Empty() {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		return current, nil
	}
	identityChange := input.DatasetID != nil || input.TargetAgentID.Set || input.ExperimentID.Set
	if identityChange && current.Status != core.EvalRunStatusIdle {
		return nil, stateError(op, ErrEvalInvalidState)
	}
	if input.DatasetID != nil {
		datasetID := strings.TrimSpace(*input.DatasetID)
		if datasetID == "" {
			return nil, invalidInputError(op, "dataset id must not be blank")
		}
		if err := s.requireVisibleDataset(ctx, tx, op, datasetID); err != nil {
			return nil, err
		}
	}
	if input.TargetAgentID.Set && input.TargetAgentID.Value != nil {
		if err := s.requireVisibleAgent(ctx, tx, op, *input.TargetAgentID.Value); err != nil {
			return nil, err
		}
	}
	if input.ExperimentID.Set && input.ExperimentID.Value != nil {
		if err := s.requireVisibleExperiment(ctx, tx, op, *input.ExperimentID.Value); err != nil {
			return nil, err
		}
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 6)
	if input.Name.Set {
		sets = append(sets, "name = "+b.add(nullableStringArg(input.Name.Value)))
	}
	if input.DatasetID != nil {
		sets = append(sets, "dataset_id = "+b.add(strings.TrimSpace(*input.DatasetID)))
	}
	if input.TargetAgentID.Set {
		sets = append(sets,
			"target_agent_id = "+b.add(nullableStringArg(input.TargetAgentID.Value)))
	}
	if input.ExperimentID.Set {
		sets = append(sets,
			"experiment_id = "+b.add(nullableStringArg(input.ExperimentID.Value)))
	}
	if input.Config.Set {
		configArg, encodeErr := encodeEvalJSON(input.Config.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "config = "+b.add(configArg))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "r.id = " + b.add(current.ID) + " AND " +
		evalScopeCondition(b, "r", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_runs AS r SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalRunColumns
	rec, err := scanAgentEvalRun(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// UpdateRunStatus applies the run state machine. Repeating the same status
// without other changes is idempotent.
func (s *AgentEvalStore) UpdateRunStatus(
	ctx context.Context,
	id string,
	input UpdateAgentEvalRunStatusInput,
) (*AgentEvalRunRecord, bool, error) {
	const op = "update eval run status"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	if !core.IsEvalRunStatus(input.Status) {
		return nil, false, invalidInputError(op, "invalid run status")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getRun(ctx, tx, op, id, true)
	if err != nil {
		return nil, false, err
	}
	if input.ExpectedStatus != nil && current.Status != *input.ExpectedStatus {
		return nil, false, stateError(op, ErrEvalInvalidState)
	}
	if !core.CanTransitionEvalRunStatus(current.Status, input.Status) {
		return nil, false, stateError(op, ErrEvalInvalidState)
	}
	if current.Status == input.Status && !input.Metrics.Set && input.StartedAt == nil {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return current, true, nil
	}
	b := &queryBuilder{}
	sets := []string{
		"status = " + b.add(input.Status),
	}
	if input.Metrics.Set {
		metricsArg, encodeErr := encodeEvalJSON(input.Metrics.Value)
		if encodeErr != nil {
			return nil, false, encodeErr
		}
		sets = append(sets, "metrics = "+b.add(metricsArg))
	}
	if input.StartedAt != nil {
		sets = append(sets, "started_at = "+b.add(input.StartedAt.UTC()))
	} else if input.Status == core.EvalRunStatusRunning {
		candidate := s.nowUTC()
		if current.StartedAt != nil && !candidate.After(*current.StartedAt) {
			candidate = current.StartedAt.Add(time.Millisecond)
		}
		sets = append(sets, "started_at = "+b.add(candidate))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "r.id = " + b.add(current.ID) + " AND " +
		evalScopeCondition(b, "r", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_runs AS r SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalRunColumns
	rec, err := scanAgentEvalRun(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return rec, false, nil
}

// DeleteRun removes one scoped run. Run-topic associations and eval memories
// cascade through their foreign keys; conversation topics are left intact.
func (s *AgentEvalStore) DeleteRun(ctx context.Context, id string) error {
	const op = "delete eval run"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	b := &queryBuilder{}
	where := "r.id = " + b.add(strings.TrimSpace(id)) + " AND " +
		evalScopeCondition(b, "r", s.userID, s.workspaceID)
	var deleted string
	err := s.db.QueryRowContext(ctx,
		`DELETE FROM agent_eval_runs r WHERE `+where+` RETURNING r.id`,
		b.args...,
	).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundError(op, "run not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

const agentEvalRunTopicColumns = `rt.user_id, rt.workspace_id, rt.run_id,
	rt.topic_id, rt.test_case_id, rt.status, rt.score::double precision,
	rt.passed, rt.eval_result, rt.created_at`

func scanAgentEvalRunTopic(row rowScanner) (*AgentEvalRunTopicRecord, error) {
	var (
		rec         AgentEvalRunTopicRecord
		workspaceID sql.NullString
		status      sql.NullString
		score       sql.NullFloat64
		passed      sql.NullBool
		evalRaw     []byte
	)
	if err := row.Scan(
		&rec.UserID, &workspaceID, &rec.RunID, &rec.TopicID, &rec.TestCaseID,
		&status, &score, &passed, &evalRaw, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Status = nullableString(status)
	rec.Score = nullableFloat64(score)
	rec.Passed = nullableBool(passed)
	var err error
	if rec.EvalResult, err = decodeJSONValue(evalRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) runTopicScopeCondition(b *queryBuilder, alias string) string {
	scope := evalScopeCondition(b, alias, s.userID, s.workspaceID)
	runScope := evalScopeCondition(b, "scope_run", s.userID, s.workspaceID)
	return scope + " AND EXISTS (SELECT 1 FROM agent_eval_runs scope_run WHERE scope_run.id = " +
		alias + ".run_id AND " + runScope + ")"
}

func (s *AgentEvalStore) getRunTopic(
	ctx context.Context,
	db dbTX,
	op, runID, topicID string,
	forUpdate bool,
) (*AgentEvalRunTopicRecord, error) {
	runID = strings.TrimSpace(runID)
	topicID = strings.TrimSpace(topicID)
	if runID == "" || topicID == "" {
		return nil, invalidInputError(op, "run id and topic id are required")
	}
	b := &queryBuilder{}
	where := "rt.run_id = " + b.add(runID) +
		" AND rt.topic_id = " + b.add(topicID) +
		" AND " + s.runTopicScopeCondition(b, "rt")
	query := `SELECT ` + agentEvalRunTopicColumns +
		` FROM agent_eval_run_topics rt WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE OF rt`
	}
	rec, err := scanAgentEvalRunTopic(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "run topic not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateRunTopic links one visible topic and dataset case to a scoped run.
func (s *AgentEvalStore) CreateRunTopic(
	ctx context.Context,
	input CreateAgentEvalRunTopicInput,
) (*AgentEvalRunTopicRecord, error) {
	const op = "create eval run topic"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	runID := strings.TrimSpace(input.RunID)
	topicID := strings.TrimSpace(input.TopicID)
	testCaseID := strings.TrimSpace(input.TestCaseID)
	if runID == "" || topicID == "" || testCaseID == "" {
		return nil, invalidInputError(op, "run id, topic id and test case id are required")
	}
	status, err := core.NormalizeEvalRunTopicInitialStatus(input.Status)
	if err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	run, err := s.getRun(ctx, tx, op, runID, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireVisibleTopic(ctx, tx, op, topicID); err != nil {
		return nil, err
	}
	caseBuilder := &queryBuilder{}
	caseWhere := "tc.id = " + caseBuilder.add(testCaseID) + " AND " +
		evalReadableScopeCondition(caseBuilder, "tc", s.userID, s.workspaceID)
	var caseDatasetID string
	err = tx.QueryRowContext(ctx,
		`SELECT tc.dataset_id FROM agent_eval_test_cases tc WHERE `+caseWhere,
		caseBuilder.args...,
	).Scan(&caseDatasetID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, referenceError(op, "test case not found in current scope")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if caseDatasetID != run.DatasetID {
		return nil, invalidInputError(op, "test case does not belong to the run dataset")
	}
	evalResultArg, err := encodeEvalJSON(input.EvalResult)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_run_topics AS rt (
		user_id, workspace_id, run_id, topic_id, test_case_id, status, score,
		passed, eval_result, created_at
	) VALUES (
		` + b.add(s.userID) + `, ` + b.add(nullableStringArg(s.workspaceIDPtr())) + `, ` +
		b.add(runID) + `, ` + b.add(topicID) + `, ` + b.add(testCaseID) + `, ` +
		b.add(status) + `, ` + b.add(nullableFloat64Arg(input.Score)) + `, ` +
		b.add(nullableBoolArg(input.Passed)) + `, ` + b.add(evalResultArg) + `, ` +
		b.add(s.nowUTC()) + `
	) RETURNING ` + agentEvalRunTopicColumns
	rec, err := scanAgentEvalRunTopic(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetRunTopic returns one scoped run-topic association.
func (s *AgentEvalStore) GetRunTopic(
	ctx context.Context,
	runID, topicID string,
) (*AgentEvalRunTopicRecord, error) {
	const op = "get eval run topic"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getRunTopic(ctx, s.db, op, runID, topicID, false)
}

// ListRunTopics lists run-topic associations by run or test case with filters
// and pagination.
func (s *AgentEvalStore) ListRunTopics(
	ctx context.Context,
	params ListAgentEvalRunTopicsParams,
) ([]*AgentEvalRunTopicRecord, int, error) {
	const op = "list eval run topics"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	runID := trimmedOptional(params.RunID)
	testCaseID := trimmedOptional(params.TestCaseID)
	if runID == "" && testCaseID == "" {
		return nil, 0, invalidInputError(op, "run id or test case id is required")
	}
	b := &queryBuilder{}
	conditions := []string{s.runTopicScopeCondition(b, "rt")}
	if runID != "" {
		conditions = append(conditions, "rt.run_id = "+b.add(runID))
	}
	if testCaseID != "" {
		conditions = append(conditions, "rt.test_case_id = "+b.add(testCaseID))
	}
	if topicID := trimmedOptional(params.TopicID); topicID != "" {
		conditions = append(conditions, "rt.topic_id = "+b.add(topicID))
	}
	if status := trimmedOptional(params.Status); status != "" {
		conditions = append(conditions, "rt.status = "+b.add(status))
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_run_topics rt WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalRunTopicColumns +
		` FROM agent_eval_run_topics rt
		LEFT JOIN agent_eval_test_cases tc ON tc.id = rt.test_case_id
		WHERE ` + where +
		` ORDER BY tc.sort_order ASC NULLS LAST, rt.created_at ASC, rt.topic_id ASC`
	if params.Limit > 0 {
		query += ` LIMIT ` + b.add(params.Limit)
		if params.Offset > 0 {
			query += ` OFFSET ` + b.add(params.Offset)
		}
	} else if params.Offset > 0 {
		query += ` OFFSET ` + b.add(params.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentEvalRunTopicRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalRunTopic(rows)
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

// UpdateRunTopic patches a case result and advances its state machine.
func (s *AgentEvalStore) UpdateRunTopic(
	ctx context.Context,
	runID, topicID string,
	input UpdateAgentEvalRunTopicInput,
) (*AgentEvalRunTopicRecord, bool, error) {
	const op = "update eval run topic"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	if input.Status != nil && !core.IsEvalRunTopicStatus(*input.Status) {
		return nil, false, invalidInputError(op, "invalid run topic status")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getRunTopic(ctx, tx, op, runID, topicID, true)
	if err != nil {
		return nil, false, err
	}
	if input.Empty() {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return current, true, nil
	}
	if input.ExpectedStatus != nil {
		if current.Status == nil || *current.Status != *input.ExpectedStatus {
			return nil, false, stateError(op, ErrEvalInvalidState)
		}
	}
	if input.Status != nil && current.Status != nil &&
		!core.CanTransitionEvalRunTopicStatus(*current.Status, *input.Status) {
		return nil, false, stateError(op, ErrEvalInvalidState)
	}
	if input.Status != nil && current.Status != nil && *input.Status == *current.Status &&
		!input.Score.Set && !input.Passed.Set && !input.EvalResult.Set {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return current, true, nil
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 5)
	if input.Status != nil {
		sets = append(sets, "status = "+b.add(*input.Status))
	}
	if input.Score.Set {
		sets = append(sets, "score = "+b.add(nullableFloat64Arg(input.Score.Value)))
	}
	if input.Passed.Set {
		sets = append(sets, "passed = "+b.add(nullableBoolArg(input.Passed.Value)))
	}
	if input.EvalResult.Set {
		arg, encodeErr := encodeEvalJSON(input.EvalResult.Value)
		if encodeErr != nil {
			return nil, false, encodeErr
		}
		sets = append(sets, "eval_result = "+b.add(arg))
	}
	if len(sets) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return current, true, nil
	}
	where := "rt.run_id = " + b.add(current.RunID) +
		" AND rt.topic_id = " + b.add(current.TopicID) +
		" AND " + s.runTopicScopeCondition(b, "rt")
	query := `UPDATE agent_eval_run_topics AS rt SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalRunTopicColumns
	rec, err := scanAgentEvalRunTopic(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return rec, false, nil
}

// DeleteRunTopic removes one scoped run-topic association.
func (s *AgentEvalStore) DeleteRunTopic(ctx context.Context, runID, topicID string) error {
	const op = "delete eval run topic"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	runID = strings.TrimSpace(runID)
	topicID = strings.TrimSpace(topicID)
	if runID == "" || topicID == "" {
		return invalidInputError(op, "run id and topic id are required")
	}
	b := &queryBuilder{}
	where := "rt.run_id = " + b.add(runID) +
		" AND rt.topic_id = " + b.add(topicID) +
		" AND " + s.runTopicScopeCondition(b, "rt")
	var deleted string
	err := s.db.QueryRowContext(ctx,
		`DELETE FROM agent_eval_run_topics rt WHERE `+where+` RETURNING rt.run_id`,
		b.args...,
	).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundError(op, "run topic not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// GetRunResults returns one scoped run and all of its run-topic results.
func (s *AgentEvalStore) GetRunResults(
	ctx context.Context,
	id string,
) (*AgentEvalRunRecord, []*AgentEvalRunTopicRecord, error) {
	const op = "get eval run results"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, nil, err
	}
	run, err := s.getRun(ctx, s.db, op, id, false)
	if err != nil {
		return nil, nil, err
	}
	items, _, err := s.ListRunTopics(ctx, ListAgentEvalRunTopicsParams{RunID: &run.ID})
	if err != nil {
		return nil, nil, err
	}
	return run, items, nil
}

func nullableFloat64Arg(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}
