-- Per-resource access policy rows. Workspace-wide rows are strictly
-- user_id IS NULL; collaborator grants are strictly user_id = actor so a
-- per-member grant can never leak into the workspace-wide read.

-- name: GetWorkspaceResourcePermissionLevel :one
SELECT access_level::text AS access_level
FROM resource_permissions
WHERE workspace_id = @workspace_id
  AND resource_type = @resource_type
  AND resource_id = @resource_id
  AND user_id IS NULL
LIMIT 1;

-- name: GetCollaboratorResourcePermissionLevel :one
SELECT access_level::text AS access_level
FROM resource_permissions
WHERE workspace_id = @workspace_id
  AND resource_type = @resource_type
  AND resource_id = @resource_id
  AND user_id = @user_id
LIMIT 1;
