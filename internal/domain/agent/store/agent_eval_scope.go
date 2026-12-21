package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func (s *AgentEvalStore) requireReady(op string, ctx context.Context) error {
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

func (s *AgentEvalStore) workspaceIDPtr() *string {
	if s.workspaceID == "" {
		return nil
	}
	workspace := s.workspaceID
	return &workspace
}

func (s *AgentEvalStore) nowUTC() time.Time {
	return s.now().UTC()
}

// evalScopeCondition adds the strict personal/workspace ownership predicate.
func evalScopeCondition(b *queryBuilder, alias, userID, workspaceID string) string {
	return scopedRowCondition(b, alias, userID, workspaceID)
}

// evalReadableScopeCondition returns the strict caller scope plus global
// system rows (user_id IS NULL AND workspace_id IS NULL).
func evalReadableScopeCondition(b *queryBuilder, alias, userID, workspaceID string) string {
	return "(" + evalScopeCondition(b, alias, userID, workspaceID) + " OR (" +
		alias + ".user_id IS NULL AND " + alias + ".workspace_id IS NULL))"
}

// evalMutableScopeCondition excludes global system rows from writes even when
// the caller's scope predicate would otherwise match.
func evalMutableScopeCondition(b *queryBuilder, alias, userID, workspaceID string) string {
	return "(" + evalScopeCondition(b, alias, userID, workspaceID) + " AND " +
		alias + ".user_id IS NOT NULL)"
}

func (s *AgentEvalStore) visibleAgentCondition(b *queryBuilder, alias, id string) string {
	conditions := []string{
		alias + ".id = " + b.add(id),
		alias + ".is_deleted IS NOT TRUE",
	}
	if s.workspaceID == "" {
		conditions = append(conditions,
			alias+".user_id = "+b.add(s.userID),
			alias+".workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			alias+".workspace_id = "+b.add(s.workspaceID),
			"("+alias+".visibility IS NULL OR "+alias+".visibility = 'public' OR "+
				alias+".user_id = "+b.add(s.userID)+")",
		)
	}
	return strings.Join(conditions, " AND ")
}

func (s *AgentEvalStore) visibleTopicCondition(b *queryBuilder, alias, id string) string {
	conditions := []string{
		alias + ".id = " + b.add(id),
		alias + ".is_deleted IS NOT TRUE",
	}
	if s.workspaceID == "" {
		conditions = append(conditions,
			alias+".user_id = "+b.add(s.userID),
			alias+".workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			alias+".workspace_id = "+b.add(s.workspaceID),
			"("+alias+".visibility IS NULL OR "+alias+".visibility = 'public' OR "+
				alias+".user_id = "+b.add(s.userID)+")",
		)
	}
	return strings.Join(conditions, " AND ")
}

func (s *AgentEvalStore) requireScopedRow(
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

func (s *AgentEvalStore) requireVisibleBenchmark(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "benchmark id is required")
	}
	b := &queryBuilder{}
	where := "b.id = " + b.add(id) + " AND " +
		evalReadableScopeCondition(b, "b", s.userID, s.workspaceID)
	return s.requireScopedRow(ctx, db, op, "benchmark",
		`SELECT 1 FROM agent_eval_benchmarks b WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleDataset(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "dataset id is required")
	}
	b := &queryBuilder{}
	where := "d.id = " + b.add(id) + " AND " +
		evalReadableScopeCondition(b, "d", s.userID, s.workspaceID)
	return s.requireScopedRow(ctx, db, op, "dataset",
		`SELECT 1 FROM agent_eval_datasets d WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleEnvironment(
	ctx context.Context,
	db dbTX,
	op, rawID string,
) (string, error) {
	id, err := normalizeUUID(rawID)
	if err != nil {
		return "", invalidInputError(op, "environment id must be a valid uuid")
	}
	b := &queryBuilder{}
	where := "e.id = " + b.add(id) + "::uuid AND " +
		evalReadableScopeCondition(b, "e", s.userID, s.workspaceID)
	if err := s.requireScopedRow(ctx, db, op, "environment",
		`SELECT 1 FROM agent_eval_environments e WHERE `+where, b.args...); err != nil {
		return "", err
	}
	return id, nil
}

func (s *AgentEvalStore) requireVisibleExperiment(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "experiment id is required")
	}
	b := &queryBuilder{}
	where := "x.id = " + b.add(id) + " AND " +
		evalScopeCondition(b, "x", s.userID, s.workspaceID)
	return s.requireScopedRow(ctx, db, op, "experiment",
		`SELECT 1 FROM agent_eval_experiments x WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleRun(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "run id is required")
	}
	b := &queryBuilder{}
	where := "r.id = " + b.add(id) + " AND " +
		evalScopeCondition(b, "r", s.userID, s.workspaceID)
	return s.requireScopedRow(ctx, db, op, "run",
		`SELECT 1 FROM agent_eval_runs r WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleTestCase(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "test case id is required")
	}
	b := &queryBuilder{}
	where := "tc.id = " + b.add(id) + " AND " +
		evalReadableScopeCondition(b, "tc", s.userID, s.workspaceID)
	return s.requireScopedRow(ctx, db, op, "test case",
		`SELECT 1 FROM agent_eval_test_cases tc WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleAgent(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "agent id is required")
	}
	b := &queryBuilder{}
	where := s.visibleAgentCondition(b, "a", id)
	return s.requireScopedRow(ctx, db, op, "agent",
		`SELECT 1 FROM agents a WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleTopic(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "topic id is required")
	}
	b := &queryBuilder{}
	where := s.visibleTopicCondition(b, "t", id)
	return s.requireScopedRow(ctx, db, op, "topic",
		`SELECT 1 FROM topics t WHERE `+where, b.args...)
}

func (s *AgentEvalStore) requireVisibleThread(
	ctx context.Context,
	db dbTX,
	op, id string,
) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidInputError(op, "thread id is required")
	}
	b := &queryBuilder{}
	conditions := []string{"th.id = " + b.add(id), "th.is_deleted IS NOT TRUE"}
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
	return s.requireScopedRow(ctx, db, op, "thread",
		`SELECT 1 FROM threads th WHERE `+strings.Join(conditions, " AND "),
		b.args...)
}

// datasetFixedState loads a writable dataset and reports whether it is a
// fixed Lobe Bench dataset (metadata kind on the dataset or its benchmark).
func (s *AgentEvalStore) datasetFixedState(
	ctx context.Context,
	db dbTX,
	op, datasetID string,
	forUpdate bool,
) (bool, error) {
	datasetID = strings.TrimSpace(datasetID)
	if datasetID == "" {
		return false, invalidInputError(op, "dataset id is required")
	}
	b := &queryBuilder{}
	where := "d.id = " + b.add(datasetID) + " AND " +
		evalMutableScopeCondition(b, "d", s.userID, s.workspaceID)
	query := `SELECT COALESCE(
		(d.metadata ->> 'kind') = 'lobe-bench'
		OR (b.metadata ->> 'kind') = 'lobe-bench',
		false
	)
	FROM agent_eval_datasets d
	LEFT JOIN agent_eval_benchmarks b ON b.id = d.benchmark_id
	WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE OF d`
	}
	var fixed bool
	err := db.QueryRowContext(ctx, query, b.args...).Scan(&fixed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, notFoundError(op, "dataset not found or not writable")
	}
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return fixed, nil
}

// requireTestCasesMutable enforces the fixed Lobe Bench dataset contract.
// allowEmptyFixed permits populating a fixed dataset once, matching Node's
// assertEvalDatasetCasesMutable.
func (s *AgentEvalStore) requireTestCasesMutable(
	ctx context.Context,
	db dbTX,
	op, datasetID string,
	allowEmptyFixed bool,
) error {
	fixed, err := s.datasetFixedState(ctx, db, op, datasetID, true)
	if err != nil {
		return err
	}
	if !fixed {
		return nil
	}
	if !allowEmptyFixed {
		return stateError(op, ErrEvalFixedDataset)
	}
	var count int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_test_cases WHERE dataset_id = $1`,
		datasetID,
	).Scan(&count); err != nil {
		return mapDBError(op, ctx, err)
	}
	if count > 0 {
		return stateError(op, ErrEvalFixedDataset)
	}
	return nil
}

func (s *AgentEvalStore) scopeMatches(userID, workspaceID *string) bool {
	if s.workspaceID == "" {
		return workspaceID == nil && userID != nil && *userID == s.userID
	}
	return workspaceID != nil && *workspaceID == s.workspaceID
}

func encodeEvalVector(values []float64) (any, error) {
	if len(values) == 0 {
		return nil, nil
	}
	parts := make([]string, len(values))
	for index, value := range values {
		parts[index] = strconv.FormatFloat(value, 'g', -1, 64)
	}
	return "[" + strings.Join(parts, ",") + "]", nil
}

func decodeEvalVector(raw sql.NullString) ([]float64, error) {
	if !raw.Valid {
		return nil, nil
	}
	text := strings.TrimSpace(raw.String)
	if text == "" || text == "[]" {
		return []float64{}, nil
	}
	text = strings.TrimPrefix(text, "[")
	text = strings.TrimSuffix(text, "]")
	parts := strings.Split(text, ",")
	values := make([]float64, 0, len(parts))
	for _, part := range parts {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return nil, fmt.Errorf("decode eval vector: %w", err)
		}
		values = append(values, parsed)
	}
	return values, nil
}

func encodeEvalJSON(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode eval json: %w", err)
	}
	if len(encoded) > 1<<20 {
		return nil, invalidInputError("encode eval json", "json value exceeds 1 MiB")
	}
	return string(encoded), nil
}
