-- Reverse lookup of a workspace agent group's virtual (group-owned) agents:
-- supervisor + generated members. Standalone agents linked into the group keep
-- their own ACL and are excluded (agents.virtual IS NOT TRUE).
-- Mirrors getWorkspaceGroupVirtualAgentIds in
-- apps/server/src/routers/lambda/_helpers/workspaceAgentGuard.ts:47-71.

-- name: ListWorkspaceGroupVirtualAgentIDs :many
SELECT DISTINCT cga.agent_id AS agent_id
FROM chat_groups_agents AS cga
INNER JOIN agents AS a ON a.id = cga.agent_id
WHERE cga.chat_group_id = sqlc.arg(group_id)::text
  AND cga.workspace_id = sqlc.arg(workspace_id)::text
  AND a.virtual = true
  AND a.is_deleted IS NOT TRUE
ORDER BY cga.agent_id ASC;
