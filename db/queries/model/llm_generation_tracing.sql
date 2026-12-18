-- llm_generation_tracing queries.
--
-- Column types follow db/schema.sql exactly: uuid ids, numeric(12,8)
-- cost_usd / numeric(3,2) feedback_score (kept in pgtype.Numeric at this
-- generated layer and converted to decimal strings by the repository),
-- jsonb metadata/feedback_data, and timestamptz timestamps.
--
-- Ownership mirrors packages/database/src/utils/workspace.ts::buildWorkspaceWhere:
--   * personal scope (workspace_id NULL/blank): user_id = caller AND workspace_id IS NULL
--   * team scope (workspace_id set): workspace_id = caller's workspace (the
--     table has no visibility column, so buildScopeWhere returns only the
--     workspace match; user_id is not filtered in team scope)

-- name: InsertTracing :one
INSERT INTO llm_generation_tracing (
    id, scenario, prompt_version, prompt_hash, schema_name, user_id, agent_id,
    topic_id, trigger, parent_tracing_id, provider, model, success, error_code,
    error_detail, validation_failed, input_hash, input_hint, latency_ms,
    input_tokens, output_tokens, cost_usd, storage_key, trace_id, span_id,
    metadata, workspace_id
) VALUES (
    sqlc.arg(id), sqlc.arg(scenario), sqlc.arg(prompt_version), sqlc.arg(prompt_hash),
    sqlc.arg(schema_name), sqlc.arg(user_id), sqlc.arg(agent_id), sqlc.arg(topic_id),
    sqlc.arg(trigger), sqlc.arg(parent_tracing_id), sqlc.arg(provider), sqlc.arg(model),
    sqlc.arg(success), sqlc.arg(error_code), sqlc.arg(error_detail),
    sqlc.arg(validation_failed), sqlc.arg(input_hash), sqlc.arg(input_hint),
    sqlc.arg(latency_ms), sqlc.arg(input_tokens), sqlc.arg(output_tokens),
    sqlc.arg(cost_usd), sqlc.arg(storage_key), sqlc.arg(trace_id), sqlc.arg(span_id),
    sqlc.arg(metadata), sqlc.arg(workspace_id)
)
RETURNING id, created_at;

-- name: UpdateTracingStorage :execrows
UPDATE llm_generation_tracing
SET storage_key = sqlc.arg(storage_key),
    metadata = sqlc.arg(metadata)
WHERE id = sqlc.arg(id);

-- baseline updateFeedback sets feedback_data only when the caller supplied it
-- (Drizzle ignores undefined values); COALESCE keeps the previous jsonb while
-- a supplied object replaces it. feedback_score is always assigned (NULL when
-- omitted), matching `params.score ?? null`.
-- name: UpdateTracingFeedback :execrows
UPDATE llm_generation_tracing
SET feedback_data = COALESCE(sqlc.narg(feedback_data)::jsonb, feedback_data),
    feedback_score = sqlc.narg(feedback_score),
    feedback_signal = sqlc.arg(feedback_signal),
    feedback_source = sqlc.arg(feedback_source),
    feedback_updated_at = sqlc.arg(feedback_updated_at)
WHERE id = sqlc.arg(id)
  AND (
    (sqlc.narg(workspace_id)::text IS NULL AND user_id = sqlc.arg(user_id) AND workspace_id IS NULL)
    OR (sqlc.narg(workspace_id)::text IS NOT NULL AND workspace_id = sqlc.narg(workspace_id)::text)
  );

-- name: FindTracingByID :one
SELECT
    id, scenario, prompt_version, prompt_hash, schema_name, user_id, agent_id,
    topic_id, trigger, parent_tracing_id, provider, model, success, error_code,
    error_detail, validation_failed, input_hash, input_hint, latency_ms,
    input_tokens, output_tokens, cost_usd, storage_key, feedback_signal,
    feedback_score, feedback_source, feedback_data, feedback_updated_at,
    trace_id, span_id, metadata, created_at, workspace_id
FROM llm_generation_tracing
WHERE id = sqlc.arg(id)
  AND (
    (sqlc.narg(workspace_id)::text IS NULL AND user_id = sqlc.arg(user_id) AND workspace_id IS NULL)
    OR (sqlc.narg(workspace_id)::text IS NOT NULL AND workspace_id = sqlc.narg(workspace_id)::text)
  )
LIMIT 1;

-- name: ListRecentTracing :many
SELECT
    id, scenario, prompt_version, prompt_hash, schema_name, user_id, agent_id,
    topic_id, trigger, parent_tracing_id, provider, model, success, error_code,
    error_detail, validation_failed, input_hash, input_hint, latency_ms,
    input_tokens, output_tokens, cost_usd, storage_key, feedback_signal,
    feedback_score, feedback_source, feedback_data, feedback_updated_at,
    trace_id, span_id, metadata, created_at, workspace_id
FROM llm_generation_tracing
WHERE (
    (sqlc.narg(workspace_id)::text IS NULL AND user_id = sqlc.arg(user_id) AND workspace_id IS NULL)
    OR (sqlc.narg(workspace_id)::text IS NOT NULL AND workspace_id = sqlc.narg(workspace_id)::text)
  )
ORDER BY created_at DESC
LIMIT sqlc.arg(limit_count);
