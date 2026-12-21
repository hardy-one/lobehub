package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const agentEvalExperimentColumns = `x.id, x.user_id, x.name, x.description,
	x.metadata, x.accessed_at, x.created_at, x.updated_at, x.workspace_id`

func scanAgentEvalExperiment(row rowScanner) (*AgentEvalExperimentRecord, error) {
	var (
		rec         AgentEvalExperimentRecord
		description sql.NullString
		metadataRaw []byte
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &rec.Name, &description, &metadataRaw,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt, &workspaceID,
	); err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.WorkspaceID = nullableString(workspaceID)
	var err error
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func scanAgentEvalExperimentBenchmark(
	row rowScanner,
) (*AgentEvalExperimentBenchmarkRecord, error) {
	var (
		rec         AgentEvalExperimentBenchmarkRecord
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.ExperimentID, &rec.BenchmarkID, &rec.UserID, &rec.CreatedAt, &workspaceID,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func (s *AgentEvalStore) getExperiment(
	ctx context.Context,
	db dbTX,
	op, id string,
	forUpdate bool,
) (*AgentEvalExperimentRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "experiment id is required")
	}
	b := &queryBuilder{}
	where := "x.id = " + b.add(id) + " AND " +
		evalScopeCondition(b, "x", s.userID, s.workspaceID)
	query := `SELECT ` + agentEvalExperimentColumns +
		` FROM agent_eval_experiments x WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalExperiment(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "experiment not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentEvalStore) experimentBenchmarks(
	ctx context.Context,
	db dbTX,
	op, experimentID string,
) ([]*AgentEvalExperimentBenchmarkRecord, error) {
	b := &queryBuilder{}
	where := "eb.experiment_id = " + b.add(experimentID) + " AND " +
		evalScopeCondition(b, "eb", s.userID, s.workspaceID) + " AND " +
		evalReadableScopeCondition(b, "b", s.userID, s.workspaceID)
	query := `SELECT eb.experiment_id, eb.benchmark_id, eb.user_id,
		eb.created_at, eb.workspace_id
		FROM agent_eval_experiment_benchmarks eb
		JOIN agent_eval_benchmarks b ON b.id = eb.benchmark_id
		WHERE ` + where + ` ORDER BY b.name ASC, eb.benchmark_id ASC`
	rows, err := db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentEvalExperimentBenchmarkRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalExperimentBenchmark(rows)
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

// CreateExperiment inserts one experiment and its benchmark links. A supplied
// id that already exists in the same scope is returned idempotently.
func (s *AgentEvalStore) CreateExperiment(
	ctx context.Context,
	input CreateAgentEvalExperimentInput,
) (*AgentEvalExperimentRecord, []*AgentEvalExperimentBenchmarkRecord, bool, error) {
	const op = "create eval experiment"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, nil, false, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return nil, nil, false, invalidInputError(op, "experiment id is required")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, nil, false, invalidInputError(op, "experiment name is required")
	}
	benchmarkIDs, err := core.NormalizeExperimentBenchmarkIDs(input.BenchmarkIDs, true)
	if err != nil {
		return nil, nil, false, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	existing, err := s.getExperimentByIDUnscoped(ctx, tx, op, id)
	if err != nil {
		return nil, nil, false, err
	}
	if existing != nil {
		if !s.scopeMatches(&existing.UserID, existing.WorkspaceID) {
			return nil, nil, false, conflictError(op, ErrEvalIDConflict)
		}
		links, linkErr := s.experimentBenchmarks(ctx, tx, op, existing.ID)
		if linkErr != nil {
			return nil, nil, false, linkErr
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, false, mapDBError(op, ctx, err)
		}
		return existing, links, false, nil
	}
	for _, benchmarkID := range benchmarkIDs {
		if err := s.requireVisibleBenchmark(ctx, tx, op, benchmarkID); err != nil {
			return nil, nil, false, err
		}
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, nil, false, err
	}
	now := s.nowUTC()
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_experiments AS x (
		id, user_id, name, description, metadata, accessed_at, created_at,
		updated_at, workspace_id
	) VALUES (
		` + b.add(id) + `, ` + b.add(s.userID) + `, ` + b.add(name) + `, ` +
		b.add(nullableStringArg(input.Description)) + `, ` + b.add(metadataArg) + `, ` +
		b.add(now) + `, ` + b.add(now) + `, ` + b.add(now) + `, ` +
		b.add(nullableStringArg(s.workspaceIDPtr())) + `
	) RETURNING ` + agentEvalExperimentColumns
	rec, err := scanAgentEvalExperiment(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		mapped := mapDBError(op, ctx, err)
		if errors.Is(mapped, ErrEvalIDConflict) {
			existing, lookupErr := s.getExperimentByIDUnscoped(ctx, tx, op, id)
			if lookupErr == nil && existing != nil &&
				s.scopeMatches(&existing.UserID, existing.WorkspaceID) {
				links, linkErr := s.experimentBenchmarks(ctx, tx, op, existing.ID)
				if linkErr != nil {
					return nil, nil, false, linkErr
				}
				if commitErr := tx.Commit(); commitErr != nil {
					return nil, nil, false, mapDBError(op, ctx, commitErr)
				}
				return existing, links, false, nil
			}
		}
		return nil, nil, false, mapped
	}
	links := make([]*AgentEvalExperimentBenchmarkRecord, 0, len(benchmarkIDs))
	for _, benchmarkID := range benchmarkIDs {
		linkBuilder := &queryBuilder{}
		linkQuery := `INSERT INTO agent_eval_experiment_benchmarks AS eb (
			experiment_id, benchmark_id, user_id, created_at, workspace_id
		) VALUES (
			` + linkBuilder.add(rec.ID) + `, ` + linkBuilder.add(benchmarkID) + `, ` +
			linkBuilder.add(s.userID) + `, ` + linkBuilder.add(now) + `, ` +
			linkBuilder.add(nullableStringArg(s.workspaceIDPtr())) + `
		) RETURNING eb.experiment_id, eb.benchmark_id, eb.user_id, eb.created_at,
			eb.workspace_id`
		link, linkErr := scanAgentEvalExperimentBenchmark(
			tx.QueryRowContext(ctx, linkQuery, linkBuilder.args...))
		if linkErr != nil {
			return nil, nil, false, mapDBError(op, ctx, linkErr)
		}
		links = append(links, link)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, false, mapDBError(op, ctx, err)
	}
	return rec, links, true, nil
}

func (s *AgentEvalStore) getExperimentByIDUnscoped(
	ctx context.Context,
	db dbTX,
	op, id string,
) (*AgentEvalExperimentRecord, error) {
	b := &queryBuilder{}
	query := `SELECT ` + agentEvalExperimentColumns +
		` FROM agent_eval_experiments x WHERE x.id = ` + b.add(id)
	rec, err := scanAgentEvalExperiment(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetExperiment returns an experiment plus its readable benchmark links,
// datasets across those benchmarks, and experiment-scoped runs.
func (s *AgentEvalStore) GetExperiment(
	ctx context.Context,
	id string,
) (
	*AgentEvalExperimentRecord,
	[]*AgentEvalExperimentBenchmarkRecord,
	[]*AgentEvalDatasetRecord,
	[]*AgentEvalRunRecord,
	error,
) {
	const op = "get eval experiment"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, nil, nil, nil, err
	}
	rec, err := s.getExperiment(ctx, s.db, op, id, false)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	links, err := s.experimentBenchmarks(ctx, s.db, op, rec.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	datasets := make([]*AgentEvalDatasetRecord, 0)
	if len(links) > 0 {
		benchmarkIDs := make([]string, 0, len(links))
		for _, link := range links {
			benchmarkIDs = append(benchmarkIDs, link.BenchmarkID)
		}
		b := &queryBuilder{}
		conditions := []string{
			addInClause(b, "d.benchmark_id", benchmarkIDs),
			evalReadableScopeCondition(b, "d", s.userID, s.workspaceID),
		}
		rows, queryErr := s.db.QueryContext(ctx,
			`SELECT `+agentEvalDatasetColumns+` FROM agent_eval_datasets d WHERE `+
				strings.Join(conditions, " AND ")+` ORDER BY d.created_at DESC, d.id ASC`,
			b.args...)
		if queryErr != nil {
			return nil, nil, nil, nil, mapDBError(op, ctx, queryErr)
		}
		for rows.Next() {
			dataset, scanErr := scanAgentEvalDataset(rows)
			if scanErr != nil {
				rows.Close()
				return nil, nil, nil, nil, mapDBError(op, ctx, scanErr)
			}
			datasets = append(datasets, dataset)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			return nil, nil, nil, nil, mapDBError(op, ctx, rowsErr)
		}
		rows.Close()
	}
	runs, err := s.listRunsByExperiment(ctx, rec.ID, op)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return rec, links, datasets, runs, nil
}

// ListExperiments lists scoped experiments with keyword filtering and
// pagination, ordered by recency.
func (s *AgentEvalStore) ListExperiments(
	ctx context.Context,
	params ListAgentEvalExperimentsParams,
) ([]*AgentEvalExperimentRecord, int, error) {
	const op = "list eval experiments"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{evalScopeCondition(b, "x", s.userID, s.workspaceID)}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		conditions = append(conditions,
			"(x.name ILIKE "+b.add(pattern)+
				" OR COALESCE(x.description, '') ILIKE "+b.add(pattern)+")",
		)
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_experiments x WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalExperimentColumns +
		` FROM agent_eval_experiments x WHERE ` + where +
		` ORDER BY x.accessed_at DESC, x.updated_at DESC, x.id ASC`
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
	items := make([]*AgentEvalExperimentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalExperiment(rows)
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

// UpdateExperiment patches one scoped experiment and optionally replaces its
// benchmark associations.
func (s *AgentEvalStore) UpdateExperiment(
	ctx context.Context,
	id string,
	input UpdateAgentEvalExperimentInput,
) (*AgentEvalExperimentRecord, []*AgentEvalExperimentBenchmarkRecord, error) {
	const op = "update eval experiment"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getExperiment(ctx, tx, op, id, true)
	if err != nil {
		return nil, nil, err
	}
	if input.Empty() {
		links, linkErr := s.experimentBenchmarks(ctx, tx, op, current.ID)
		if linkErr != nil {
			return nil, nil, linkErr
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, mapDBError(op, ctx, err)
		}
		return current, links, nil
	}
	var normalizedIDs []string
	if input.BenchmarkIDs.Set {
		normalizedIDs, err = core.NormalizeExperimentBenchmarkIDs(input.BenchmarkIDs.Value, false)
		if err != nil {
			return nil, nil, invalidInputError(op, err.Error())
		}
		for _, benchmarkID := range normalizedIDs {
			if err := s.requireVisibleBenchmark(ctx, tx, op, benchmarkID); err != nil {
				return nil, nil, err
			}
		}
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 4)
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, nil, invalidInputError(op, "experiment name must not be blank")
		}
		sets = append(sets, "name = "+b.add(name))
	}
	if input.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(input.Description.Value)))
	}
	if input.Metadata.Set {
		metadataArg, encodeErr := encodeJSONObjectArg(input.Metadata.Value)
		if encodeErr != nil {
			return nil, nil, encodeErr
		}
		sets = append(sets, "metadata = "+b.add(metadataArg))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "x.id = " + b.add(current.ID) + " AND " +
		evalScopeCondition(b, "x", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_experiments AS x SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalExperimentColumns
	rec, err := scanAgentEvalExperiment(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	if input.BenchmarkIDs.Set {
		deleteBuilder := &queryBuilder{}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM agent_eval_experiment_benchmarks eb
			WHERE eb.experiment_id = `+deleteBuilder.add(current.ID)+
				` AND `+evalScopeCondition(
				deleteBuilder, "eb", s.userID, s.workspaceID,
			),
			deleteBuilder.args...,
		); err != nil {
			return nil, nil, mapDBError(op, ctx, err)
		}
		now := s.nowUTC()
		for _, benchmarkID := range normalizedIDs {
			linkBuilder := &queryBuilder{}
			linkQuery := `INSERT INTO agent_eval_experiment_benchmarks AS eb (
				experiment_id, benchmark_id, user_id, created_at, workspace_id
			) VALUES (
				` + linkBuilder.add(current.ID) + `, ` + linkBuilder.add(benchmarkID) + `, ` +
				linkBuilder.add(s.userID) + `, ` + linkBuilder.add(now) + `, ` +
				linkBuilder.add(nullableStringArg(s.workspaceIDPtr())) + `
			)`
			if _, err := tx.ExecContext(ctx, linkQuery, linkBuilder.args...); err != nil {
				return nil, nil, mapDBError(op, ctx, err)
			}
		}
	}
	links, err := s.experimentBenchmarks(ctx, tx, op, rec.ID)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, mapDBError(op, ctx, err)
	}
	return rec, links, nil
}

// DeleteExperiment detaches or deletes its runs and detaches datasets before
// deleting the experiment row. Links cascade through the foreign key.
func (s *AgentEvalStore) DeleteExperiment(
	ctx context.Context,
	id string,
	deleteRuns bool,
) error {
	const op = "delete eval experiment"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getExperiment(ctx, tx, op, id, true)
	if err != nil {
		return err
	}
	now := s.nowUTC()
	if deleteRuns {
		checkBuilder := &queryBuilder{}
		activeWhere := "r.experiment_id = " + checkBuilder.add(current.ID) +
			" AND " + evalScopeCondition(checkBuilder, "r", s.userID, s.workspaceID) +
			" AND r.status IN ('pending', 'running')"
		var active int
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM agent_eval_runs r WHERE `+activeWhere,
			checkBuilder.args...,
		).Scan(&active); err != nil {
			return mapDBError(op, ctx, err)
		}
		if active > 0 {
			return stateError(op, ErrEvalInvalidState)
		}
		deleteBuilder := &queryBuilder{}
		deleteWhere := "r.experiment_id = " + deleteBuilder.add(current.ID) +
			" AND " + evalScopeCondition(deleteBuilder, "r", s.userID, s.workspaceID)
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM agent_eval_runs r WHERE `+deleteWhere,
			deleteBuilder.args...,
		); err != nil {
			return mapDBError(op, ctx, err)
		}
	} else {
		runBuilder := &queryBuilder{}
		runWhere := "r.experiment_id = " + runBuilder.add(current.ID) +
			" AND " + evalScopeCondition(runBuilder, "r", s.userID, s.workspaceID)
		if _, err := tx.ExecContext(ctx,
			`UPDATE agent_eval_runs r SET experiment_id = NULL, updated_at = `+
				runBuilder.add(now)+` WHERE `+runWhere,
			runBuilder.args...,
		); err != nil {
			return mapDBError(op, ctx, err)
		}
	}
	datasetBuilder := &queryBuilder{}
	datasetWhere := "d.source_experiment_id = " + datasetBuilder.add(current.ID) +
		" AND " + evalScopeCondition(datasetBuilder, "d", s.userID, s.workspaceID)
	if _, err := tx.ExecContext(ctx,
		`UPDATE agent_eval_datasets d SET source_experiment_id = NULL, updated_at = `+
			datasetBuilder.add(now)+` WHERE `+datasetWhere,
		datasetBuilder.args...,
	); err != nil {
		return mapDBError(op, ctx, err)
	}
	deleteBuilder := &queryBuilder{}
	deleteWhere := "x.id = " + deleteBuilder.add(current.ID) +
		" AND " + evalScopeCondition(deleteBuilder, "x", s.userID, s.workspaceID)
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM agent_eval_experiments x WHERE `+deleteWhere,
		deleteBuilder.args...,
	); err != nil {
		return mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// AddExperimentBenchmark idempotently links a readable benchmark to a scoped
// experiment.
func (s *AgentEvalStore) AddExperimentBenchmark(
	ctx context.Context,
	experimentID, benchmarkID string,
) (*AgentEvalExperimentBenchmarkRecord, bool, error) {
	const op = "add eval experiment benchmark"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	experimentID = strings.TrimSpace(experimentID)
	benchmarkID = strings.TrimSpace(benchmarkID)
	if experimentID == "" || benchmarkID == "" {
		return nil, false, invalidInputError(op, "experiment id and benchmark id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.getExperiment(ctx, tx, op, experimentID, true); err != nil {
		return nil, false, err
	}
	if err := s.requireVisibleBenchmark(ctx, tx, op, benchmarkID); err != nil {
		return nil, false, err
	}
	b := &queryBuilder{}
	query := `SELECT eb.experiment_id, eb.benchmark_id, eb.user_id, eb.created_at,
		eb.workspace_id
		FROM agent_eval_experiment_benchmarks eb
		WHERE eb.experiment_id = ` + b.add(experimentID) +
		` AND eb.benchmark_id = ` + b.add(benchmarkID) +
		` AND ` + evalScopeCondition(b, "eb", s.userID, s.workspaceID)
	existing, err := scanAgentEvalExperimentBenchmark(tx.QueryRowContext(ctx, query, b.args...))
	if err == nil {
		if err := tx.Commit(); err != nil {
			return nil, false, mapDBError(op, ctx, err)
		}
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, mapDBError(op, ctx, err)
	}
	insertBuilder := &queryBuilder{}
	insert := `INSERT INTO agent_eval_experiment_benchmarks AS eb (
		experiment_id, benchmark_id, user_id, created_at, workspace_id
	) VALUES (
		` + insertBuilder.add(experimentID) + `, ` + insertBuilder.add(benchmarkID) + `, ` +
		insertBuilder.add(s.userID) + `, ` + insertBuilder.add(s.nowUTC()) + `, ` +
		insertBuilder.add(nullableStringArg(s.workspaceIDPtr())) + `
	) RETURNING eb.experiment_id, eb.benchmark_id, eb.user_id, eb.created_at,
		eb.workspace_id`
	rec, err := scanAgentEvalExperimentBenchmark(
		tx.QueryRowContext(ctx, insert, insertBuilder.args...))
	if err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	return rec, true, nil
}

// RemoveExperimentBenchmark detaches one benchmark from a scoped experiment.
func (s *AgentEvalStore) RemoveExperimentBenchmark(
	ctx context.Context,
	experimentID, benchmarkID string,
) (bool, error) {
	const op = "remove eval experiment benchmark"
	if err := s.requireReady(op, ctx); err != nil {
		return false, err
	}
	experimentID = strings.TrimSpace(experimentID)
	benchmarkID = strings.TrimSpace(benchmarkID)
	if experimentID == "" || benchmarkID == "" {
		return false, invalidInputError(op, "experiment id and benchmark id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if _, err := s.getExperiment(ctx, tx, op, experimentID, true); err != nil {
		return false, err
	}
	b := &queryBuilder{}
	where := "eb.experiment_id = " + b.add(experimentID) +
		" AND eb.benchmark_id = " + b.add(benchmarkID) +
		" AND " + evalScopeCondition(b, "eb", s.userID, s.workspaceID)
	result, err := tx.ExecContext(ctx,
		`DELETE FROM agent_eval_experiment_benchmarks eb WHERE `+where,
		b.args...,
	)
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return affected > 0, nil
}
