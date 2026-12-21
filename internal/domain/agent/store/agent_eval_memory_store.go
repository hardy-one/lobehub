package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

const agentEvalMemoryColumns = `m.id::text, m.user_id, m.workspace_id, m.run_id,
	m.topic_id, m.thread_id, m.attempt_id, m.layer, m.source, m.fixture_hash,
	m.title, m.summary, m.details, m.memory_category, m.memory_type, m.tags,
	m.payload, m.embedding::text, m.captured_at, m.removed_reason, m.metadata,
	m.accessed_at, m.created_at, m.updated_at`

func scanAgentEvalMemory(row rowScanner) (*AgentEvalMemoryRecord, error) {
	var (
		rec            AgentEvalMemoryRecord
		workspaceID    sql.NullString
		topicID        sql.NullString
		threadID       sql.NullString
		fixtureHash    sql.NullString
		title          sql.NullString
		summary        sql.NullString
		details        sql.NullString
		memoryCategory sql.NullString
		memoryType     sql.NullString
		tagsRaw        []byte
		payloadRaw     []byte
		embeddingText  sql.NullString
		removedReason  sql.NullString
		metadataRaw    []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &rec.RunID, &topicID, &threadID,
		&rec.AttemptID, &rec.Layer, &rec.Source, &fixtureHash, &title, &summary,
		&details, &memoryCategory, &memoryType, &tagsRaw, &payloadRaw,
		&embeddingText, &rec.CapturedAt, &removedReason, &metadataRaw,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.TopicID = nullableString(topicID)
	rec.ThreadID = nullableString(threadID)
	rec.FixtureHash = nullableString(fixtureHash)
	rec.Title = nullableString(title)
	rec.Summary = nullableString(summary)
	rec.Details = nullableString(details)
	rec.MemoryCategory = nullableString(memoryCategory)
	rec.MemoryType = nullableString(memoryType)
	rec.RemovedReason = nullableString(removedReason)
	var err error
	if rec.Tags, err = decodeStringList(tagsRaw); err != nil {
		return nil, err
	}
	if rec.Payload, err = decodeJSONValue(payloadRaw); err != nil {
		return nil, err
	}
	if rec.Embedding, err = decodeEvalVector(embeddingText); err != nil {
		return nil, err
	}
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *AgentEvalStore) getMemory(
	ctx context.Context,
	db dbTX,
	op, rawID string,
	forUpdate bool,
) (*AgentEvalMemoryRecord, error) {
	id, err := normalizeUUID(rawID)
	if err != nil {
		return nil, invalidInputError(op, "memory id must be a valid uuid")
	}
	b := &queryBuilder{}
	where := "m.id = " + b.add(id) + "::uuid AND " +
		evalScopeCondition(b, "m", s.userID, s.workspaceID)
	query := `SELECT ` + agentEvalMemoryColumns +
		` FROM agent_eval_memories m WHERE ` + where
	if forUpdate {
		query += ` FOR UPDATE`
	}
	rec, err := scanAgentEvalMemory(db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFoundError(op, "memory not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateMemory inserts one eval memory row after checking its run and
// conversation references remain visible in the caller's scope.
func (s *AgentEvalStore) CreateMemory(
	ctx context.Context,
	input CreateAgentEvalMemoryInput,
) (*AgentEvalMemoryRecord, error) {
	const op = "create eval memory"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = newUUIDString()
	} else {
		normalized, err := normalizeUUID(id)
		if err != nil {
			return nil, invalidInputError(op, "memory id must be a valid uuid")
		}
		id = normalized
	}
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		return nil, invalidInputError(op, "run id is required")
	}
	attemptID := strings.TrimSpace(input.AttemptID)
	if attemptID == "" {
		return nil, invalidInputError(op, "attempt id is required")
	}
	if err := core.ValidateEvalMemoryLayer(input.Layer); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if err := core.ValidateEvalMemorySource(input.Source); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	if input.Payload == nil {
		return nil, invalidInputError(op, "memory payload is required")
	}
	if err := core.ValidateEvalEmbedding(input.Embedding); err != nil {
		return nil, invalidInputError(op, err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	if err := s.requireVisibleRun(ctx, tx, op, runID); err != nil {
		return nil, err
	}
	if input.TopicID != nil {
		if err := s.requireVisibleTopic(ctx, tx, op, strings.TrimSpace(*input.TopicID)); err != nil {
			return nil, err
		}
	}
	if input.ThreadID != nil {
		if err := s.requireVisibleThread(ctx, tx, op, strings.TrimSpace(*input.ThreadID)); err != nil {
			return nil, err
		}
	}
	tagsArg, err := encodeEvalJSON(input.Tags)
	if err != nil {
		return nil, err
	}
	payloadArg, err := encodeEvalJSON(input.Payload)
	if err != nil {
		return nil, err
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, err
	}
	embeddingArg, err := encodeEvalVector(input.Embedding)
	if err != nil {
		return nil, err
	}
	capturedAt := input.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = s.nowUTC()
	} else {
		capturedAt = capturedAt.UTC()
	}
	now := s.nowUTC()
	b := &queryBuilder{}
	query := `INSERT INTO agent_eval_memories AS m (
		id, user_id, workspace_id, run_id, topic_id, thread_id, attempt_id,
		layer, source, fixture_hash, title, summary, details, memory_category,
		memory_type, tags, payload, embedding, captured_at, removed_reason,
		metadata, accessed_at, created_at, updated_at
	) VALUES (
		` + b.add(id) + `::uuid, ` + b.add(s.userID) + `, ` +
		b.add(nullableStringArg(s.workspaceIDPtr())) + `, ` + b.add(runID) + `, ` +
		b.add(nullableStringArg(input.TopicID)) + `, ` +
		b.add(nullableStringArg(input.ThreadID)) + `, ` + b.add(attemptID) + `, ` +
		b.add(input.Layer) + `, ` + b.add(input.Source) + `, ` +
		b.add(nullableStringArg(input.FixtureHash)) + `, ` +
		b.add(nullableStringArg(input.Title)) + `, ` +
		b.add(nullableStringArg(input.Summary)) + `, ` +
		b.add(nullableStringArg(input.Details)) + `, ` +
		b.add(nullableStringArg(input.MemoryCategory)) + `, ` +
		b.add(nullableStringArg(input.MemoryType)) + `, ` + b.add(tagsArg) + `, ` +
		b.add(payloadArg) + `, ` + b.add(embeddingArg) + `::vector, ` +
		b.add(capturedAt) + `, ` + b.add(nullableStringArg(input.RemovedReason)) + `, ` +
		b.add(metadataArg) + `, ` + b.add(now) + `, ` + b.add(now) + `, ` +
		b.add(now) + `
	) RETURNING ` + agentEvalMemoryColumns
	rec, err := scanAgentEvalMemory(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// GetMemory returns one scoped eval memory.
func (s *AgentEvalStore) GetMemory(
	ctx context.Context,
	id string,
) (*AgentEvalMemoryRecord, error) {
	const op = "get eval memory"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	return s.getMemory(ctx, s.db, op, id, false)
}

// ListMemories lists scoped eval memories with run/attempt/layer filters and
// pagination.
func (s *AgentEvalStore) ListMemories(
	ctx context.Context,
	params ListAgentEvalMemoriesParams,
) ([]*AgentEvalMemoryRecord, int, error) {
	const op = "list eval memories"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, 0, err
	}
	b := &queryBuilder{}
	conditions := []string{evalScopeCondition(b, "m", s.userID, s.workspaceID)}
	if id := trimmedOptional(params.RunID); id != "" {
		conditions = append(conditions, "m.run_id = "+b.add(id))
	}
	if id := trimmedOptional(params.TopicID); id != "" {
		conditions = append(conditions, "m.topic_id = "+b.add(id))
	}
	if id := trimmedOptional(params.ThreadID); id != "" {
		conditions = append(conditions, "m.thread_id = "+b.add(id))
	}
	if id := trimmedOptional(params.AttemptID); id != "" {
		conditions = append(conditions, "m.attempt_id = "+b.add(id))
	}
	if layer := trimmedOptional(params.Layer); layer != "" {
		conditions = append(conditions, "m.layer = "+b.add(layer))
	}
	if source := trimmedOptional(params.Source); source != "" {
		conditions = append(conditions, "m.source = "+b.add(source))
	}
	if !params.IncludeRemoved {
		conditions = append(conditions, "m.removed_reason IS NULL")
	}
	if keyword := trimmedOptional(params.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		conditions = append(conditions,
			"(COALESCE(m.title, '') ILIKE "+b.add(pattern)+
				" OR COALESCE(m.summary, '') ILIKE "+b.add(pattern)+
				" OR COALESCE(m.details, '') ILIKE "+b.add(pattern)+")",
		)
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_eval_memories m WHERE `+where,
		b.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError(op, ctx, err)
	}
	query := `SELECT ` + agentEvalMemoryColumns +
		` FROM agent_eval_memories m WHERE ` + where +
		` ORDER BY m.captured_at ASC, m.created_at ASC, m.id ASC`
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
	items := make([]*AgentEvalMemoryRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentEvalMemory(rows)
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

// UpdateMemory patches one scoped eval memory.
func (s *AgentEvalStore) UpdateMemory(
	ctx context.Context,
	id string,
	input UpdateAgentEvalMemoryInput,
) (*AgentEvalMemoryRecord, error) {
	const op = "update eval memory"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rollbackTx(tx)
	current, err := s.getMemory(ctx, tx, op, id, true)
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
	sets := make([]string, 0, 12)
	if input.FixtureHash.Set {
		sets = append(sets,
			"fixture_hash = "+b.add(nullableStringArg(input.FixtureHash.Value)))
	}
	if input.Title.Set {
		sets = append(sets, "title = "+b.add(nullableStringArg(input.Title.Value)))
	}
	if input.Summary.Set {
		sets = append(sets, "summary = "+b.add(nullableStringArg(input.Summary.Value)))
	}
	if input.Details.Set {
		sets = append(sets, "details = "+b.add(nullableStringArg(input.Details.Value)))
	}
	if input.MemoryCategory.Set {
		sets = append(sets,
			"memory_category = "+b.add(nullableStringArg(input.MemoryCategory.Value)))
	}
	if input.MemoryType.Set {
		sets = append(sets,
			"memory_type = "+b.add(nullableStringArg(input.MemoryType.Value)))
	}
	if input.Tags.Set {
		tagsArg, encodeErr := encodeEvalJSON(input.Tags.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "tags = "+b.add(tagsArg))
	}
	if input.Payload.Set {
		if input.Payload.Value == nil {
			return nil, invalidInputError(op, "memory payload must not be null")
		}
		payloadArg, encodeErr := encodeEvalJSON(input.Payload.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "payload = "+b.add(payloadArg))
	}
	if input.Embedding.Set {
		if err := core.ValidateEvalEmbedding(input.Embedding.Value); err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		embeddingArg, encodeErr := encodeEvalVector(input.Embedding.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "embedding = "+b.add(embeddingArg)+"::vector")
	}
	if input.RemovedReason.Set {
		sets = append(sets,
			"removed_reason = "+b.add(nullableStringArg(input.RemovedReason.Value)))
	}
	if input.Metadata.Set {
		metadataArg, encodeErr := encodeJSONObjectArg(input.Metadata.Value)
		if encodeErr != nil {
			return nil, encodeErr
		}
		sets = append(sets, "metadata = "+b.add(metadataArg))
	}
	sets = append(sets, "updated_at = "+b.add(s.nowUTC()))
	where := "m.id = " + b.add(current.ID) + "::uuid AND " +
		evalScopeCondition(b, "m", s.userID, s.workspaceID)
	query := `UPDATE agent_eval_memories AS m SET ` + strings.Join(sets, ", ") +
		` WHERE ` + where + ` RETURNING ` + agentEvalMemoryColumns
	rec, err := scanAgentEvalMemory(tx.QueryRowContext(ctx, query, b.args...))
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// DeleteMemory removes one scoped eval memory.
func (s *AgentEvalStore) DeleteMemory(ctx context.Context, rawID string) error {
	const op = "delete eval memory"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	id, err := normalizeUUID(rawID)
	if err != nil {
		return invalidInputError(op, "memory id must be a valid uuid")
	}
	b := &queryBuilder{}
	where := "m.id = " + b.add(id) + "::uuid AND " +
		evalScopeCondition(b, "m", s.userID, s.workspaceID)
	var deleted string
	err = s.db.QueryRowContext(ctx,
		`DELETE FROM agent_eval_memories m WHERE `+where+` RETURNING m.id::text`,
		b.args...,
	).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundError(op, "memory not found")
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}
