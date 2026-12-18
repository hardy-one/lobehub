-- Workspace membership state for one (workspace, user) pair.
-- workspace_members.deleted_at is a tombstone: NULL = active, non-NULL = removed.
-- No row = non-member. The caller distinguishes that from a failed query.
-- Owner is bound to workspaces.primary_owner_id (baseline RbacModel).

-- name: GetWorkspaceMembership :one
SELECT
    wm.role::text AS role,
    wm.deleted_at,
    w.primary_owner_id
FROM workspace_members AS wm
INNER JOIN workspaces AS w ON w.id = wm.workspace_id
WHERE wm.workspace_id = @workspace_id
  AND wm.user_id = @user_id
LIMIT 1;
