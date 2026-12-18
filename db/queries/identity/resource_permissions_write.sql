-- Write-side resource_permissions operations.
--
-- Workspace-wide (General access) rows are strictly user_id IS NULL; member
-- collaborator grants are strictly user_id = target. db/schema.sql gives each
-- subject its own partial unique index, so both upserts repeat the matching
-- predicate in the conflict target.
--
-- On conflict, the baseline updates access_level + created_by + updated_at
-- (apps/server/src/routers/lambda/resourcePermission.ts and
-- packages/database/src/models/resourcePermission.ts setAccessLevel /
-- upsertCollaborators); created_at and id are preserved.

-- name: UpsertGeneralAccessLevel :exec
INSERT INTO resource_permissions (
    resource_type,
    resource_id,
    workspace_id,
    user_id,
    access_level,
    created_by
) VALUES (
    sqlc.arg(resource_type)::text,
    sqlc.arg(resource_id)::text,
    sqlc.arg(workspace_id)::text,
    NULL,
    sqlc.arg(access_level)::text,
    sqlc.arg(created_by)::text
)
ON CONFLICT (workspace_id, resource_type, resource_id) WHERE user_id IS NULL
DO UPDATE SET
    access_level = EXCLUDED.access_level,
    created_by = EXCLUDED.created_by,
    updated_at = now();

-- name: UpsertCollaboratorGrant :exec
INSERT INTO resource_permissions (
    resource_type,
    resource_id,
    workspace_id,
    user_id,
    access_level,
    created_by
) VALUES (
    sqlc.arg(resource_type)::text,
    sqlc.arg(resource_id)::text,
    sqlc.arg(workspace_id)::text,
    sqlc.arg(user_id)::text,
    sqlc.arg(access_level)::text,
    sqlc.arg(created_by)::text
)
ON CONFLICT (workspace_id, resource_type, resource_id, user_id) WHERE user_id IS NOT NULL
DO UPDATE SET
    access_level = EXCLUDED.access_level,
    created_by = EXCLUDED.created_by,
    updated_at = now();

-- name: DeleteCollaboratorGrant :exec
DELETE FROM resource_permissions
WHERE workspace_id = sqlc.arg(workspace_id)::text
  AND resource_type = sqlc.arg(resource_type)::text
  AND resource_id = sqlc.arg(resource_id)::text
  AND user_id = sqlc.arg(user_id)::text;

-- Member grants of one resource with each member's display profile.
-- LEFT JOIN keeps a grant visible when its user row is missing (profile NULL).
-- Ordering mirrors ResourcePermissionModel.listCollaborators:
-- created_at ASC, user_id ASC (a batch shares one created_at, user_id breaks
-- the tie deterministically).
-- name: ListCollaboratorGrants :many
SELECT
    rp.user_id::text AS user_id,
    rp.access_level::text AS access_level,
    rp.created_at,
    u.id AS profile_id,
    u.avatar AS profile_avatar,
    u.email AS profile_email,
    u.full_name AS profile_full_name,
    u.username AS profile_username
FROM resource_permissions AS rp
LEFT JOIN users AS u ON u.id = rp.user_id
WHERE rp.workspace_id = sqlc.arg(workspace_id)::text
  AND rp.resource_type = sqlc.arg(resource_type)::text
  AND rp.resource_id = sqlc.arg(resource_id)::text
  AND rp.user_id IS NOT NULL
ORDER BY rp.created_at ASC, rp.user_id ASC;
