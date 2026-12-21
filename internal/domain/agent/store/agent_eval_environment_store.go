package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
)

const agentEvalEnvironmentColumns = `e.id::text, e.user_id, e.workspace_id,
	e.identifier, e.name, e.description, e.config, e.metadata, e.accessed_at,
	e.created_at, e.updated_at`

func scanAgentEvalEnvironment(row rowScanner) (*AgentEvalEnvironmentRecord, error) {
	var (
		rec         AgentEvalEnvironmentRecord
		userID      sql.NullString
		workspaceID sql.NullString
		identifier  sql.NullString
		description sql.NullString
		configRaw   []byte
		metadataRaw []byte
	)
	if err := row.Scan(
		&rec.ID, &userID, &workspaceID, &identifier, &rec.Name, &description,
		&configRaw, &metadataRaw, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Identifier = nullableString(identifier)
	rec.Description = nullableString(description)
	var err error
	if rec.Config, err = decodeJSONValue(configRaw); err != nil {
		return nil, err
	}
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) getEnvironment(
	ctx context.Context,
	db dbTX,
	op, rawID string,
	mutable bool,
) (*AgentEvalEnvironmentRecord, error) {
	id, err := normalizeUUID(rawID)
	if err != nil {
		return nil, invalidInputError(op, "environment id must be a valid uuid")
	}
	b := &queryBuilder{}
	var scope string
	if mutable {
		scope = evalMutableScopeCondition(b, "e", s.userID, s.workspaceID)
	} else {
		scope = evalReadableScopeCondition(b, "e", s.userID, s.workspaceID)
	}
	query := `SELECT ` + agentEvalEnvironmentColumns +
		` FROM agent_eval_environments e WHERE e.id = ` + b.add(id) +
		`::uuid AND ` + scope
	if mutable {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalEnvironment(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "environment not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateEnvironment inserts one reusable case environment.
func (s *AgentEvalStore) CreateEnvironment(
	ctx context.Context,
	input CreateAgentEvalEnvironmentInput,
) (*AgentEvalEnvironmentRecord, error) {
	const op = "create eval environment"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = newUUIDString()
	} else {
		normalized, err := normalizeUUID(id)
		if err != nil {
			return nil, invalidInputError(op, "environment id must be a valid uuid")
		}
		id = normalized
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, invalidInputError(op, "environment name is required")
	}
	if input.Config == nil {
		return nil, invalidInputError(op, "environment config is required")
	}
	identifier := input.Identifier
	if identifier != nil {
		trimmed := strings.TrimSpace(*identifier)
		if trimmed == "" {
			return nil, invalidInputError(op, "environment identifier must not be blank")
		}
		identifier = &trimmed
	}
	configArg, err := encodeEvalJSON(input.Config)
	if err != nil {
		return nil, err
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, err
	}
	now := s.nowUTC()
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_environments AS e (
		id, user_id, workspace_id, identifier, name, description, config,
		metadata, accessed_at, created_at, updated_at
	) VALUES (
		` + b.add(id) + `::uuid, ` + b.add(s.userID) + `, ` +
		b.add(nullableStringArg(s.workspaceIDPtr())) + `, ` +
		b.add(nullableStringArg(identifier)) + `, ` + b.add(name) + `, ` +
		b.add(nullableStringArg(input.Description)) + `, ` + b.add(configArg) + `, ` +
		b.add(metadataArg) + `, ` + b.add(now) + `, ` + b.add(now) + `, ` +
		b.add(now) + `
	) RETURNING ` + agentEvalEnvironmentColumns
	rec, err := scanAgentEvalEnvironment(s.db.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetEnvironment returns one scoped or system environment.
func (s *AgentEvalStore) GetEnvironment(
	ctx context.Context,
	id string,
) (*AgentEvalEnvironmentRecord, error) {
	const op = "get eval environment"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getEnvironment(ctx, s.db, op, id, false)
}

// ListEnvironments lists visible environments with keyword and pagination.
func (s *AgentEvalStore) ListEnvironments(
	ctx context.Context,
	params ListAgentEvalEnvironmentsParams,
) ([]*AgentEvalEnvironmentRecord, int, error) {
	const op = "list eval environments"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	var scope string
	if params.IncludeSystem {
		scope = evalReadableScopeCondition(b, "e", s.userID, s.workspaceID)
	} else {
		scope = evalScopeCondition(b, "e", s.userID, s.workspaceID)
	}
	conditions := []string{scope}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		conditions = append(conditions,
			"(COALESCE(e.identifier, '') ILIKE "+b.add(pattern)+
				" OR e.name ILIKE "+b.add(pattern)+
				" OR COALESCE(e.description, '') ILIKE "+b.add(pattern)+")",
		)
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_environments e WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalEnvironmentColumns +
		` FROM agent_eval_environments e WHERE ` + where +
		` ORDER BY e.created_at DESC, e.id ASC`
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
	items := make([]*AgentEvalEnvironmentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalEnvironment(rows)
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

// UpdateEnvironment patches one mutable scoped environment.
func (s *AgentEvalStore) UpdateEnvironment(
	ctx context.Context,
	id string,
	input UpdateAgentEvalEnvironmentInput,
) (*AgentEvalEnvironmentRecord, error) {
	const op = "update eval environment"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getEnvironment(ctx, tx, op, id, true)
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
			return nil, invalidInputError(op, "environment name must not be blank")
		}
		sets = append(sets, "name = "+b.add(name))
	}
	if input.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(input.Description.Value)))
	}
	if input.Identifier.Set {
		identifier := input.Identifier.Value
		if identifier != nil {
			trimmed := strings.TrimSpace(*identifier)
			if trimmed == "" {
				return nil, invalidInputError(op, "environment identifier must not be blank")
			}
			identifier = &trimmed
		}
		sets = append(sets, "identifier = "+b.add(nullableStringArg(identifier)))
	}
	if input.Config != nil {
		configArg, encodeErr := encodeEvalJSON(input.Config)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "config = "+b.add(configArg))
	}
	if input.Metadata.Set {
		metadataArg, encodeErr := encodeJSONObjectArg(input.Metadata.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "metadata = "+b.add(metadataArg))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "e.id = " + b.add(current.ID) + "::uuid AND " +
		evalMutableScopeCondition(b, "e", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_environments AS e SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalEnvironmentColumns
	rec, err := scanAgentEvalEnvironment(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "environment not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteEnvironment removes one mutable scoped environment; referencing test
// cases have environment_id cleared by the foreign key.
func (s *AgentEvalStore) DeleteEnvironment(ctx context.Context, id string) error {
	const op = "delete eval environment"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	normalized, err := normalizeUUID(id)
	if err != nil {
		return invalidInputError(op, "environment id must be a valid uuid")
	}
	b := &queryBuilder{}
	where := "e.id = " + b.add(normalized) + "::uuid AND " +
		evalMutableScopeCondition(b, "e", s.userID, s.workspaceID)
	var deleted string
	err = s.db.QueryRowContext(ctx,
		`DELETE FROM agent_eval_environments e WHERE `+where+` RETURNING e.id::text`,
		b.args...,
	).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundError(op, "environment not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

const agentEvalTestCaseColumns = `tc.id, tc.user_id, tc.workspace_id,
	tc.dataset_id, tc.content, tc.eval_mode, tc.eval_config, tc.metadata,
	tc.sort_order, tc.accessed_at, tc.created_at, tc.updated_at,
	tc.environment_id::text`

func scanAgentEvalTestCase(row rowScanner) (*AgentEvalTestCaseRecord, error) {
	var (
		rec           AgentEvalTestCaseRecord
		userID        sql.NullString
		workspaceID   sql.NullString
		contentRaw    []byte
		evalMode      sql.NullString
		evalConfigRaw []byte
		metadataRaw   []byte
		sortOrder     sql.NullInt64
		environmentID sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &userID, &workspaceID, &rec.DatasetID, &contentRaw,
		&evalMode, &evalConfigRaw, &metadataRaw, &sortOrder, &rec.AccessedAt,
		&rec.CreatedAt, &rec.UpdatedAt, &environmentID,
	); err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.EvalMode = nullableString(evalMode)
	rec.EnvironmentID = nullableString(environmentID)
	rec.SortOrder = nullableInt(sortOrder)
	var err error
	if rec.Content, err = decodeJSONValue(contentRaw); err != nil {
		return nil, err
	}
	if rec.EvalConfig, err = decodeJSONObject(evalConfigRaw); err != nil {
		return nil, err
	}
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) getTestCase(
	ctx context.Context,
	db dbTX,
	op, id string,
	mutable bool,
) (*AgentEvalTestCaseRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidInputError(op, "test case id is required")
	}
	b := &queryBuilder{}
	var scope string
	if mutable {
		scope = evalMutableScopeCondition(b, "tc", s.userID, s.workspaceID)
	} else {
		scope = evalReadableScopeCondition(b, "tc", s.userID, s.workspaceID)
	}
	query := `SELECT ` + agentEvalTestCaseColumns +
		` FROM agent_eval_test_cases tc WHERE tc.id = ` + b.add(id) +
		` AND ` + scope
	if mutable {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalTestCase(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "test case not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *AgentEvalStore) normalizeEnvironmentID(
	ctx context.Context,
	db dbTX,
	op string,
	value *string,
) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, invalidInputError(op, "environment id must not be blank")
	}
	normalized, err := s.requireVisibleEnvironment(ctx, db, op, trimmed)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

// CreateTestCase inserts one case into a writable dataset.
func (s *AgentEvalStore) CreateTestCase(
	ctx context.Context,
	input CreateAgentEvalTestCaseInput,
) (*AgentEvalTestCaseRecord, error) {
	const op = "create eval test case"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	recs, err := s.createTestCases(ctx, op, input.DatasetID,
		[]CreateAgentEvalTestCaseInput{input}, true)
	if err != nil {
		return nil, err
	}
	return recs[0], nil
}

// BatchCreateTestCases inserts several cases into one writable dataset in a
// single transaction.
func (s *AgentEvalStore) BatchCreateTestCases(
	ctx context.Context,
	datasetID string,
	inputs []CreateAgentEvalTestCaseInput,
) ([]*AgentEvalTestCaseRecord, error) {
	const op = "batch create eval test cases"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return []*AgentEvalTestCaseRecord{}, nil
	}
	return s.createTestCases(ctx, op, datasetID, inputs, false)
}

func (s *AgentEvalStore) createTestCases(
	ctx context.Context,
	op, datasetID string,
	inputs []CreateAgentEvalTestCaseInput,
	autoSortOrder bool,
) ([]*AgentEvalTestCaseRecord, error) {
	datasetID = strings.TrimSpace(datasetID)
	if datasetID == "" {
		return nil, invalidInputError(op, "dataset id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if err := s.requireTestCasesMutable(ctx, tx, op, datasetID, true); err != nil {
		return nil, err
	}
	nextSortOrder := 0
	if autoSortOrder && len(inputs) == 1 && inputs[0].SortOrder == nil {
		var maxOrder int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(sort_order), 0) FROM agent_eval_test_cases WHERE dataset_id = $1`,
			datasetID,
		).Scan(&maxOrder); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		nextSortOrder = maxOrder + 1
	}
	results := make([]*AgentEvalTestCaseRecord, 0, len(inputs))
	now := s.nowUTC()
	for _, input := range inputs {
		id := strings.TrimSpace(input.ID)
		if id == "" {
			return nil, invalidInputError(op, "test case id is required")
		}
		if input.DatasetID != "" && strings.TrimSpace(input.DatasetID) != datasetID {
			return nil, invalidInputError(op, "all test cases must target the same dataset")
		}
		if input.Content == nil {
			return nil, invalidInputError(op, "test case content is required")
		}
		envID, envErr := s.normalizeEnvironmentID(ctx, tx, op, input.EnvironmentID)
		if envErr != nil {
			return nil, envErr
		}
		contentArg, encodeErr := encodeEvalJSON(input.Content)
		if encodeErr != nil {
			return nil, encodeErr
		}
		evalConfigArg, encodeErr := encodeJSONObjectArg(input.EvalConfig)
		if encodeErr != nil {
			return nil, encodeErr
		}
		metadataArg, encodeErr := encodeJSONObjectArg(input.Metadata)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sortOrder := input.SortOrder
		if autoSortOrder && len(inputs) == 1 && sortOrder == nil && nextSortOrder > 0 {
			sortOrder = &nextSortOrder
		}
		b := &queryBuilder{}
		query := `INSERT INTO agent_eval_test_cases AS tc (
			id, user_id, workspace_id, dataset_id, environment_id, content,
			eval_mode, eval_config, metadata, sort_order, accessed_at,
			created_at, updated_at
		) VALUES (
			` + b.add(id) + `, ` + b.add(s.userID) + `, ` +
			b.add(nullableStringArg(s.workspaceIDPtr())) + `, ` + b.add(datasetID) + `, ` +
			b.add(nullableStringArg(envID)) + `::uuid, ` + b.add(contentArg) + `, ` +
			b.add(nullableStringArg(input.EvalMode)) + `, ` + b.add(evalConfigArg) + `, ` +
			b.add(metadataArg) + `, ` + b.add(nullableIntPointerArg(sortOrder)) + `, ` +
			b.add(now) + `, ` + b.add(now) + `, ` + b.add(now) + `
		) RETURNING ` + agentEvalTestCaseColumns
		rec, insertErr := scanAgentEvalTestCase(tx.QueryRowContext(ctx, query, b.args...))
		if insertErr != nil {
			return nil, mapDBError(op, ctx, insertErr)
		}
		results = append(results, rec)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return results, nil
}

// GetTestCase returns one scoped or system test case.
func (s *AgentEvalStore) GetTestCase(
	ctx context.Context,
	id string,
) (*AgentEvalTestCaseRecord, error) {
	const op = "get eval test case"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getTestCase(ctx, s.db, op, id, false)
}

// ListTestCases lists cases for one dataset with retired filtering and
// pagination.
func (s *AgentEvalStore) ListTestCases(
	ctx context.Context,
	params ListAgentEvalTestCasesParams,
) ([]*AgentEvalTestCaseRecord, int, error) {
	const op = "list eval test cases"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	datasetID := strings.TrimSpace(params.DatasetID)
	if datasetID == "" {
		return nil, 0, invalidInputError(op, "dataset id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"tc.dataset_id = " + b.add(datasetID),
		evalReadableScopeCondition(b, "tc", s.userID, s.workspaceID),
	}
	if !params.IncludeRetired {
		conditions = append(conditions, "COALESCE(tc.metadata ->> 'retired', '') <> 'true'")
	}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		conditions = append(conditions,
			"(COALESCE(tc.content ->> 'input', '') ILIKE "+b.add(pattern)+
				" OR COALESCE(tc.content ->> 'expected', '') ILIKE "+b.add(pattern)+
				" OR COALESCE(tc.metadata ->> 'caseId', '') ILIKE "+b.add(pattern)+")",
		)
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_test_cases tc WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalTestCaseColumns +
		` FROM agent_eval_test_cases tc WHERE ` + where +
		` ORDER BY tc.sort_order ASC NULLS LAST, tc.created_at ASC, tc.id ASC`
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
	items := make([]*AgentEvalTestCaseRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalTestCase(rows)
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

// UpdateTestCase patches one mutable scoped case. Supplied content is shallow
// merged into the persisted JSON object, matching the Node model.
func (s *AgentEvalStore) UpdateTestCase(
	ctx context.Context,
	id string,
	input UpdateAgentEvalTestCaseInput,
) (*AgentEvalTestCaseRecord, error) {
	const op = "update eval test case"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getTestCase(ctx, tx, op, id, true)
	if err != nil {
		return nil, err
	}
	if input.Empty() {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		return current, nil
	}
	if err := s.requireTestCasesMutable(ctx, tx, op, current.DatasetID, false); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 8)
	if input.EnvironmentID.Set {
		envID, envErr := s.normalizeEnvironmentID(ctx, tx, op, input.EnvironmentID.Value)
		if envErr != nil {
			return nil, envErr
		}
		sets = append(sets, "environment_id = "+b.add(nullableStringArg(envID))+"::uuid")
	}
	if input.Content != nil {
		contentArg, encodeErr := encodeEvalJSON(input.Content)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets,
			"content = COALESCE(tc.content, '{}'::jsonb) || "+b.add(contentArg)+"::jsonb")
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
	if input.SortOrder.Set {
		sets = append(sets, "sort_order = "+b.add(nullableIntPointerArg(input.SortOrder.Value)))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "tc.id = " + b.add(current.ID) + " AND " +
		evalMutableScopeCondition(b, "tc", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_test_cases AS tc SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalTestCaseColumns
	rec, err := scanAgentEvalTestCase(tx.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "test case not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteTestCase removes one mutable scoped case; run-topic associations
// cascade through the foreign key.
func (s *AgentEvalStore) DeleteTestCase(ctx context.Context, id string) error {
	const op = "delete eval test case"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getTestCase(ctx, tx, op, id, true)
	if err != nil {
		return err
	}
	if err := s.requireTestCasesMutable(ctx, tx, op, current.DatasetID, false); err != nil {
		return err
	}
	b := &queryBuilder{}
	where := "tc.id = " + b.add(current.ID) + " AND " +
		evalMutableScopeCondition(b, "tc", s.userID, s.workspaceID)
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM agent_eval_test_cases tc WHERE `+where,
		b.args...,
	); err != nil {
		return mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func nullableIntPointerArg(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func newUUIDString() string {
	return uuid.NewString()
}
