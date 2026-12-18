-- Effective RBAC permission codes granted by database roles.
-- Mirrors packages/database/src/models/rbac.ts:
--   * roles.is_active = true and permissions.is_active = true
--   * assignment expired when expires_at <= now (NULL never expires)
--   * workspace context: only globally scoped assignments
--     (rbac_user_roles.workspace_id IS NULL) are read, exactly like
--     RbacModel.loadWorkspacePermissions / getUserPermissions({ workspaceId }).
--   * non-workspace context (empty workspace_id): every assignment for the user.
-- DISTINCT + C-collation ORDER BY keeps the result deterministic.

-- name: ListEffectivePermissionCodes :many
SELECT code
FROM (
    SELECT DISTINCT p.code::text AS code
    FROM rbac_user_roles AS ur
    INNER JOIN rbac_roles AS r ON r.id = ur.role_id
    INNER JOIN rbac_role_permissions AS rp ON rp.role_id = r.id
    INNER JOIN rbac_permissions AS p ON p.id = rp.permission_id
    WHERE ur.user_id = sqlc.arg(user_id)::text
      AND (
          sqlc.arg(workspace_id)::text = ''
          OR ur.workspace_id IS NULL
      )
      AND r.is_active = true
      AND p.is_active = true
      AND (
          ur.expires_at IS NULL
          OR ur.expires_at > sqlc.arg(at_time)::timestamptz
      )
) AS effective_codes
ORDER BY code COLLATE "C";
