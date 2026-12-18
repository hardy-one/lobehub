-- Serialise collaborator grants with membership removal.
-- removeMember locks the same workspace_members row before revoking grants, so
-- addCollaborators takes this FOR UPDATE lock inside the transaction that
-- writes the grants: either the add commits first and the removal sweep deletes
-- what it wrote, or the removal commits first and this query sees no active row
-- (deleted_at IS NOT NULL) and refuses the whole add.

-- name: LockActiveWorkspaceMember :one
SELECT wm.user_id::text AS user_id
FROM workspace_members AS wm
WHERE wm.workspace_id = sqlc.arg(workspace_id)::text
  AND wm.user_id = sqlc.arg(user_id)::text
  AND wm.deleted_at IS NULL
FOR UPDATE;
