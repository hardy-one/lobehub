package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const agentEvalBenchmarkColumns = `b.id, b.identifier, b.name, b.description,
	b.rubrics, b.reference_url, b.metadata, b.is_system, b.accessed_at,
	b.created_at, b.updated_at, b.user_id, b.workspace_id`

func scanAgentEvalBenchmark(row rowScanner) (*AgentEvalBenchmarkRecord, error) {
	var (
		rec          AgentEvalBenchmarkRecord
		description  sql.NullString
		rubricsRaw   []byte
		referenceURL sql.NullString
		metadataRaw  []byte
		userID       sql.NullString
		workspaceID  sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.Identifier, &rec.Name, &description, &rubricsRaw,
		&referenceURL, &metadataRaw, &rec.IsSystem, &rec.AccessedAt,
		&rec.CreatedAt, &rec.UpdatedAt, &userID, &workspaceID,
	); err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.ReferenceURL = nullableString(referenceURL)
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	var err error
	if rec.Rubrics, err = decodeJSONValue(rubricsRaw); err != nil {
		return nil, err
	}
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) getBenchmark(
	ctx context.Context,
	db dbTX,
	op, id string,
	mutable bool,
) (*AgentEvalBenchmarkRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "benchmark id is required")
	}
	b := &queryBuilder{}
	var scope string
	if mutable {
		scope = evalMutableScopeCondition(b, "b", s.userID, s.workspaceID) +
			" AND b.is_system = false"
	} else {
		scope = evalReadableScopeCondition(b, "b", s.userID, s.workspaceID)
	}
	query := `SELECT ` + agentEvalBenchmarkColumns +
		` FROM agent_eval_benchmarks b WHERE b.id = ` + b.add(id) +
		` AND ` + scope
	if mutable {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalBenchmark(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "benchmark not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateBenchmark inserts one scoped benchmark row.
func (s *AgentEvalStore) CreateBenchmark(
	ctx context.Context,
	input CreateAgentEvalBenchmarkInput,
) (*AgentEvalBenchmarkRecord, error) {
	const op = "create eval benchmark"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	identifier := strings.TrimSpace(input.Identifier)
	name := strings.TrimSpace(input.Name)
	if id == "" {
		return nil, invalidInputError(op, "benchmark id is required")
	}
	if identifier == "" {
		return nil, invalidInputError(op, "benchmark identifier is required")
	}
	if name == "" {
		return nil, invalidInputError(op, "benchmark name is required")
	}
	rubrics := input.Rubrics
	if rubrics == nil {
		rubrics = []any{}
	}
	rubricsArg, err := encodeEvalJSON(rubrics)
	if err != nil {
		return nil, err
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, err
	}
	now := s.nowUTC()
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_benchmarks AS b (
		id, identifier, name, description, rubrics, reference_url, metadata,
		is_system, accessed_at, created_at, updated_at, user_id, workspace_id
	) VALUES (
		` + b.add(id) + `, ` + b.add(identifier) + `, ` + b.add(name) + `,
		` + b.add(nullableStringArg(input.Description)) + `, ` + b.add(rubricsArg) + `,
		` + b.add(nullableStringArg(input.ReferenceURL)) + `, ` + b.add(metadataArg) + `,
		` + b.add(input.IsSystem) + `, ` + b.add(now) + `, ` + b.add(now) + `, ` +
		b.add(now) + `, ` + b.add(s.userID) + `, ` + b.add(nullableStringArg(s.workspaceIDPtr())) + `
	) RETURNING ` + agentEvalBenchmarkColumns
	rec, err := scanAgentEvalBenchmark(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetBenchmark returns one scoped or system benchmark.
func (s *AgentEvalStore) GetBenchmark(
	ctx context.Context,
	id string,
) (*AgentEvalBenchmarkRecord, error) {
	const op = "get eval benchmark"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getBenchmark(ctx, s.db, op, id, false)
}

// ListBenchmarks lists visible benchmarks with keyword filtering and pagination.
func (s *AgentEvalStore) ListBenchmarks(
	ctx context.Context,
	params ListAgentEvalBenchmarksParams,
) ([]*AgentEvalBenchmarkRecord, int, error) {
	const op = "list eval benchmarks"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	var scope string
	if params.IncludeSystem {
		scope = evalReadableScopeCondition(b, "b", s.userID, s.workspaceID)
	} else {
		scope = evalScopeCondition(b, "b", s.userID, s.workspaceID)
	}
	conditions := []string{scope}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		conditions = append(conditions,
			"(b.identifier ILIKE "+b.add(pattern)+" OR b.name ILIKE "+b.add(pattern)+
				" OR COALESCE(b.description, '') ILIKE "+b.add(pattern)+")",
		)
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_benchmarks b WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalBenchmarkColumns +
		` FROM agent_eval_benchmarks b WHERE ` + where +
		` ORDER BY b.created_at DESC, b.id ASC`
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
	items := make([]*AgentEvalBenchmarkRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalBenchmark(rows)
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

// UpdateBenchmark patches one mutable scoped benchmark.
func (s *AgentEvalStore) UpdateBenchmark(
	ctx context.Context,
	id string,
	input UpdateAgentEvalBenchmarkInput,
) (*AgentEvalBenchmarkRecord, error) {
	const op = "update eval benchmark"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getBenchmark(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	if input.Empty() {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		return current, nil
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 6)
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, invalidInputError(op, "benchmark name must not be blank")
		}
		sets = append(sets, "name = "+b.add(name))
	}
	if input.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(input.Description.Value)))
	}
	if input.Rubrics != nil {
		rubricsArg, encodeErr := encodeEvalJSON(input.Rubrics)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "rubrics = "+b.add(rubricsArg))
	}
	if input.ReferenceURL.Set {
		sets = append(sets, "reference_url = "+b.add(nullableStringArg(input.ReferenceURL.Value)))
	}
	if input.Metadata.Set {
		metadataArg, encodeErr := encodeJSONObjectArg(input.Metadata.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "metadata = "+b.add(metadataArg))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "b.id = " + b.add(strings.TrimSpace(id)) + " AND " +
		evalMutableScopeCondition(b, "b", s.userID, s.workspaceID) +
		" AND b.is_system = false"
	query := `UPDATE agent_eval_benchmarks AS b SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalBenchmarkColumns
	rec, err := scanAgentEvalBenchmark(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "benchmark not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteBenchmark removes one mutable scoped benchmark. Fixed Lobe Bench
// benchmarks detach their datasets and refuse deletion while a run is active;
// other benchmarks rely on the schema's dataset cascade.
func (s *AgentEvalStore) DeleteBenchmark(ctx context.Context, id string) error {
	const op = "delete eval benchmark"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getBenchmark(ctx, tx, op, id, true)
	if err != nil {
		return err
	}
	if core.IsFixedLobeBenchMetadata(current.Metadata) {
		var active int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*)
			FROM agent_eval_runs r
			JOIN agent_eval_datasets d ON d.id = r.dataset_id
			WHERE d.benchmark_id = $1 AND r.status IN ('pending', 'running')`,
			current.ID,
		).Scan(&active); err != nil {
			return mapDBError(op, ctx, err)
		}
		if active > 0 {
			return stateError(op, ErrEvalInvalidState)
		}
		now := s.nowUTC()
		if _, err := tx.ExecContext(ctx,
			`UPDATE agent_eval_datasets SET benchmark_id = NULL, updated_at = $2
			WHERE benchmark_id = $1`,
			current.ID, now,
		); err != nil {
			return mapDBError(op, ctx, err)
		}
	}
	b := &queryBuilder{}
	where := "b.id = " + b.add(current.ID) + " AND " +
		evalMutableScopeCondition(b, "b", s.userID, s.workspaceID) +
		" AND b.is_system = false"
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM agent_eval_benchmarks AS b WHERE `+where,
		b.args...,
	); err != nil {
		return mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

const agentEvalDatasetColumns = `d.id, d.benchmark_id, d.identifier, d.user_id,
	d.name, d.description, d.eval_mode, d.eval_config, d.metadata, d.accessed_at,
	d.created_at, d.updated_at, d.source_experiment_id, d.workspace_id`

func scanAgentEvalDataset(row rowScanner) (*AgentEvalDatasetRecord, error) {
	var (
		rec                AgentEvalDatasetRecord
		benchmarkID        sql.NullString
		userID             sql.NullString
		description        sql.NullString
		evalMode           sql.NullString
		evalConfigRaw      []byte
		metadataRaw        []byte
		sourceExperimentID sql.NullString
		workspaceID        sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &benchmarkID, &rec.Identifier, &userID, &rec.Name,
		&description, &evalMode, &evalConfigRaw, &metadataRaw, &rec.AccessedAt,
		&rec.CreatedAt, &rec.UpdatedAt, &sourceExperimentID, &workspaceID,
	); err != nil {
		return nil, err
	}
	rec.BenchmarkID = nullableString(benchmarkID)
	rec.UserID = nullableString(userID)
	rec.Description = nullableString(description)
	rec.EvalMode = nullableString(evalMode)
	rec.SourceExperimentID = nullableString(sourceExperimentID)
	rec.WorkspaceID = nullableString(workspaceID)
	var err error
	if rec.EvalConfig, err = decodeJSONObject(evalConfigRaw); err != nil {
		return nil, err
	}
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) getDataset(
	ctx context.Context,
	db dbTX,
	op, id string,
	mutable bool,
) (*AgentEvalDatasetRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "dataset id is required")
	}
	b := &queryBuilder{}
	var scope string
	if mutable {
		scope = evalMutableScopeCondition(b, "d", s.userID, s.workspaceID)
	} else {
		scope = evalReadableScopeCondition(b, "d", s.userID, s.workspaceID)
	}
	query := `SELECT ` + agentEvalDatasetColumns +
		` FROM agent_eval_datasets d WHERE d.id = ` + b.add(id) + ` AND ` + scope
	if mutable {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalDataset(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "dataset not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateDataset inserts one scoped dataset after validating its references.
func (s *AgentEvalStore) CreateDataset(
	ctx context.Context,
	input CreateAgentEvalDatasetInput,
) (*AgentEvalDatasetRecord, error) {
	const op = "create eval dataset"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	identifier := strings.TrimSpace(input.Identifier)
	name := strings.TrimSpace(input.Name)
	if id == "" {
		return nil, invalidInputError(op, "dataset id is required")
	}
	if identifier == "" {
		return nil, invalidInputError(op, "dataset identifier is required")
	}
	if name == "" {
		return nil, invalidInputError(op, "dataset name is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if input.BenchmarkID != nil {
		if err := s.requireVisibleBenchmark(ctx, tx, op, *input.BenchmarkID); err != nil {
			return nil, err
		}
	}
	if input.SourceExperimentID != nil {
		if err := s.requireVisibleExperiment(ctx, tx, op, *input.SourceExperimentID); err != nil {
			return nil, err
		}
	}
	evalConfigArg, err := encodeJSONObjectArg(input.EvalConfig)
	if err != nil {
		return nil, err
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, err
	}
	now := s.nowUTC()
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_datasets AS d (
		id, benchmark_id, identifier, user_id, name, description, eval_mode,
		eval_config, metadata, accessed_at, created_at, updated_at,
		source_experiment_id, workspace_id
	) VALUES (
		` + b.add(id) + `, ` + b.add(nullableStringArg(input.BenchmarkID)) + `, ` +
		b.add(identifier) + `, ` + b.add(s.userID) + `, ` + b.add(name) + `, ` +
		b.add(nullableStringArg(input.Description)) + `, ` +
		b.add(nullableStringArg(input.EvalMode)) + `, ` + b.add(evalConfigArg) + `, ` +
		b.add(metadataArg) + `, ` + b.add(now) + `, ` + b.add(now) + `, ` +
		b.add(now) + `, ` + b.add(nullableStringArg(input.SourceExperimentID)) + `, ` +
		b.add(nullableStringArg(s.workspaceIDPtr())) + `
	) RETURNING ` + agentEvalDatasetColumns
	rec, err := scanAgentEvalDataset(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetDataset returns one scoped or system dataset.
func (s *AgentEvalStore) GetDataset(
	ctx context.Context, id string,
) (*AgentEvalDatasetRecord, error) {
	const op = "get eval dataset"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getDataset(ctx, s.db, op, id, false)
}

// ListDatasets lists visible datasets with filters and pagination.
func (s *AgentEvalStore) ListDatasets(
	ctx context.Context,
	params ListAgentEvalDatasetsParams,
) ([]*AgentEvalDatasetRecord, int, error) {
	const op = "list eval datasets"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	includeSystem := params.IncludeSystem
	if params.SourceExperimentID != nil {
		includeSystem = false
	}
	var scope string
	if includeSystem {
		scope = evalReadableScopeCondition(b, "d", s.userID, s.workspaceID)
	} else {
		scope = evalScopeCondition(b, "d", s.userID, s.workspaceID)
	}
	conditions := []string{scope}
	if id := trimmedOptional(params.BenchmarkID); id != "" {
		conditions = append(conditions, "d.benchmark_id = "+b.add(id))
	}
	if id := trimmedOptional(params.SourceExperimentID); id != "" {
		conditions = append(conditions, "d.source_experiment_id = "+b.add(id))
	}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		conditions = append(conditions,
			"(d.identifier ILIKE "+b.add(pattern)+" OR d.name ILIKE "+b.add(pattern)+
				" OR COALESCE(d.description, '') ILIKE "+b.add(pattern)+")",
		)
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_datasets d WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalDatasetColumns +
		` FROM agent_eval_datasets d WHERE ` + where +
		` ORDER BY d.created_at DESC, d.id ASC`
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
	items := make([]*AgentEvalDatasetRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalDataset(rows)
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

// UpdateDataset patches one mutable scoped dataset and guards fixed Lobe Bench
// configuration.
func (s *AgentEvalStore) UpdateDataset(
	ctx context.Context,
	id string,
	input UpdateAgentEvalDatasetInput,
) (*AgentEvalDatasetRecord, error) {
	const op = "update eval dataset"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getDataset(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	if input.Empty() {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		return current, nil
	}
	if input.BenchmarkID.Set && input.BenchmarkID.Value != nil {
		if err := s.requireVisibleBenchmark(ctx, tx, op, *input.BenchmarkID.Value); err != nil {
			return nil, err
		}
	}
	if input.SourceExperimentID.Set && input.SourceExperimentID.Value != nil {
		if err := s.requireVisibleExperiment(ctx, tx, op, *input.SourceExperimentID.Value); err != nil {
			return nil, err
		}
	}
	if core.IsFixedLobeBenchMetadata(current.Metadata) {
		if input.EvalMode.Set && !reflect.DeepEqual(input.EvalMode.Value, current.EvalMode) {
			return nil, stateError(op, ErrEvalFixedDataset)
		}
		if input.EvalConfig.Set && !reflect.DeepEqual(input.EvalConfig.Value, current.EvalConfig) {
			return nil, stateError(op, ErrEvalFixedDataset)
		}
		if input.Metadata.Set && !reflect.DeepEqual(input.Metadata.Value, current.Metadata) {
			return nil, stateError(op, ErrEvalFixedDataset)
		}
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 8)
	if input.BenchmarkID.Set {
		sets = append(sets, "benchmark_id = "+b.add(nullableStringArg(input.BenchmarkID.Value)))
	}
	if input.SourceExperimentID.Set {
		sets = append(sets,
			"source_experiment_id = "+b.add(nullableStringArg(input.SourceExperimentID.Value)))
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, invalidInputError(op, "dataset name must not be blank")
		}
		sets = append(sets, "name = "+b.add(name))
	}
	if input.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(input.Description.Value)))
	}
	if input.EvalMode.Set {
		sets = append(sets, "eval_mode = "+b.add(nullableStringArg(input.EvalMode.Value)))
	}
	if input.EvalConfig.Set {
		arg, encodeErr := encodeJSONObjectArg(input.EvalConfig.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "eval_config = "+b.add(arg))
	}
	if input.Metadata.Set {
		arg, encodeErr := encodeJSONObjectArg(input.Metadata.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "metadata = "+b.add(arg))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "d.id = " + b.add(strings.TrimSpace(id)) + " AND " +
		evalMutableScopeCondition(b, "d", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_datasets AS d SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalDatasetColumns
	rec, err := scanAgentEvalDataset(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "dataset not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteDataset removes one mutable scoped dataset; test cases, runs, run
// topics and eval memories cascade through their foreign keys.
func (s *AgentEvalStore) DeleteDataset(ctx context.Context, id string) error {
	const op = "delete eval dataset"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	b := &queryBuilder{}
	where := "d.id = " + b.add(strings.TrimSpace(id)) + " AND " +
		evalMutableScopeCondition(b, "d", s.userID, s.workspaceID)
	var deleted string
	err = tx.QueryRowContext(ctx,
		`DELETE FROM agent_eval_datasets d WHERE `+where+` RETURNING d.id`,
		b.args...,
	).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundError(op, "dataset not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func trimmedOptional(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
