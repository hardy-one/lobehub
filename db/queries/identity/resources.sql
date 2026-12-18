-- Resource metadata reads for the four permission resource types.
-- Tables follow the baseline getResourceMeta mapping:
--   agent         -> agents
--   agentGroup    -> chat_groups
--   document      -> documents
--   knowledgeBase -> knowledge_bases
-- Rows are returned regardless of recycle-bin state so the loader can tell
-- "not found" apart from "soft-deleted". Active rows satisfy
-- is_deleted IS NOT TRUE (live rows store NULL); deleted rows satisfy
-- is_deleted IS TRUE.

-- name: GetAgentResourceMeta :one
SELECT
    id,
    user_id,
    workspace_id,
    COALESCE(visibility, '')::text AS visibility,
    slug,
    virtual,
    is_deleted,
    deleted_at
FROM agents
WHERE id = @resource_id
LIMIT 1;

-- name: GetAgentGroupResourceMeta :one
SELECT
    id,
    user_id,
    workspace_id,
    COALESCE(visibility, '')::text AS visibility,
    is_deleted,
    deleted_at
FROM chat_groups
WHERE id = @resource_id
LIMIT 1;

-- name: GetDocumentResourceMeta :one
SELECT
    id,
    user_id,
    workspace_id,
    COALESCE(visibility, '')::text AS visibility,
    is_deleted,
    deleted_at
FROM documents
WHERE id = @resource_id
LIMIT 1;

-- name: GetKnowledgeBaseResourceMeta :one
SELECT
    id,
    user_id,
    workspace_id,
    COALESCE(visibility, '')::text AS visibility,
    is_deleted,
    deleted_at
FROM knowledge_bases
WHERE id = @resource_id
LIMIT 1;
