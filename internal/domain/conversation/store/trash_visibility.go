package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// ResolveWorkspaceRole returns the caller's active role in workspaceID. A
// blank role means the caller is not an active member; callers treat only
// "owner" and "admin" as workspace managers.
func ResolveWorkspaceRole(
	ctx context.Context,
	db *sql.DB,
	workspaceID string,
	userID string,
) (string, error) {
	if db == nil {
		return "", ErrNilDB
	}
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return "", nil
	}
	var role sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT role FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&role)
	if err == sql.ErrNoRows {
		return "", permissionDeniedError(
			"resolve workspace role", "caller is not an active member of the workspace",
		)
	}
	if err != nil {
		return "", mapDBError("resolve workspace role", ctx, err)
	}
	return normalizeWorkspaceRole(role.String), nil
}

func privateAgentExpr(agentIDExpr string) string {
	return "EXISTS (SELECT 1 FROM agents vis_agent WHERE vis_agent.id = " + agentIDExpr +
		" AND COALESCE(vis_agent.visibility, 'public') IN ('private', 'owner'))"
}

func privateGroupExpr(groupIDExpr string) string {
	return "EXISTS (SELECT 1 FROM chat_groups vis_group WHERE vis_group.id = " + groupIDExpr +
		" AND COALESCE(vis_group.visibility, 'public') IN ('private', 'owner'))"
}

func privateProjectExpr(projectIDExpr string) string {
	return "EXISTS (SELECT 1 FROM projects vis_project WHERE vis_project.id = " + projectIDExpr +
		" AND COALESCE(vis_project.visibility, 'public') = 'private')"
}

func privateTopicExpr(topicIDExpr string) string {
	return "EXISTS (SELECT 1 FROM topics vis_topic WHERE vis_topic.id = " + topicIDExpr + " AND (" +
		privateAgentExpr("vis_topic.agent_id") + " OR " +
		privateGroupExpr("vis_topic.group_id") + " OR " +
		privateProjectExpr("vis_topic.project_id") + "))"
}

// trashPrivateRootSQL evaluates whether the trash_items row aliased as
// trash_items sits on the private side of its workspace bin. A root keeps the
// side snapshotted in meta.private when it was trashed; rows without a
// snapshot fall back to the live parent visibility, and a row whose source,
// agent, group or project disappeared fails closed as private.
func trashPrivateRootSQL() string {
	const ti = "trash_items"
	liveOrMissing := `CASE ` + ti + `.resource_type
		WHEN 'agent' THEN (
			NOT EXISTS (SELECT 1 FROM agents src WHERE src.id = ` + ti + `.resource_id)
			OR ` + privateAgentExpr(ti+".resource_id") + `
		)
		WHEN 'topic' THEN (
			NOT EXISTS (SELECT 1 FROM topics src WHERE src.id = ` + ti + `.resource_id)
			OR ` + privateTopicExpr(ti+".resource_id") + `
		)
		WHEN 'message' THEN (
			NOT EXISTS (SELECT 1 FROM messages src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM messages vis_msg
				WHERE vis_msg.id = ` + ti + `.resource_id AND (
					` + privateAgentExpr("vis_msg.agent_id") + ` OR
					` + privateGroupExpr("vis_msg.group_id") + ` OR
					` + privateTopicExpr("vis_msg.topic_id") + `
				)
			)
		)
		WHEN 'thread' THEN (
			NOT EXISTS (SELECT 1 FROM threads src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM threads vis_thread
				WHERE vis_thread.id = ` + ti + `.resource_id AND (
					` + privateAgentExpr("vis_thread.agent_id") + ` OR
					` + privateGroupExpr("vis_thread.group_id") + ` OR
					` + privateTopicExpr("vis_thread.topic_id") + `
				)
			)
		)
		WHEN 'topicComment' THEN (
			NOT EXISTS (SELECT 1 FROM topic_comments src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM topic_comments vis_comment
				WHERE vis_comment.id = ` + ti + `.resource_id AND
					` + privateTopicExpr("vis_comment.topic_id") + `
			)
		)
		WHEN 'topicDocument' THEN (
			NOT EXISTS (
				SELECT 1 FROM topics src
				WHERE src.id = ` + ti + `.resource_id
					OR src.id = split_part(` + ti + `.resource_id, ':', 1)
			)
			OR ` + privateTopicExpr("split_part("+ti+".resource_id, ':', 1)") + `
		)
		WHEN 'document' THEN (
			NOT EXISTS (SELECT 1 FROM documents src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM documents vis_doc
				WHERE vis_doc.id = ` + ti + `.resource_id AND (
					COALESCE(vis_doc.visibility, 'public') IN ('private', 'owner')
					OR EXISTS (
						SELECT 1 FROM knowledge_bases vis_kb
						WHERE vis_kb.id = vis_doc.knowledge_base_id
							AND COALESCE(vis_kb.visibility, 'public') IN ('private', 'owner')
					)
				)
			)
		)
		WHEN 'file' THEN (
			NOT EXISTS (SELECT 1 FROM files src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM files vis_file
				WHERE vis_file.id = ` + ti + `.resource_id
					AND COALESCE(vis_file.visibility, 'public') IN ('private', 'owner')
			)
		)
		WHEN 'knowledgeBase' THEN (
			NOT EXISTS (SELECT 1 FROM knowledge_bases src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM knowledge_bases vis_kb
				WHERE vis_kb.id = ` + ti + `.resource_id
					AND COALESCE(vis_kb.visibility, 'public') IN ('private', 'owner')
			)
		)
		WHEN 'channel' THEN (
			NOT EXISTS (SELECT 1 FROM channels src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM channels vis_ch
				WHERE vis_ch.id = ` + ti + `.resource_id AND (
					vis_ch.visibility = 'private'
					OR ` + privateAgentExpr("vis_ch.agent_id") + `
					OR ` + privateProjectExpr("vis_ch.project_id") + `
				)
			)
		)
		WHEN 'channelThread' THEN (
			NOT EXISTS (SELECT 1 FROM channel_threads src WHERE src.id = ` + ti + `.resource_id)
			OR EXISTS (
				SELECT 1 FROM channel_threads vis_thread
				JOIN channels vis_ch ON vis_ch.id = vis_thread.channel_id
				WHERE vis_thread.id = ` + ti + `.resource_id AND (
					vis_ch.visibility = 'private'
					OR ` + privateAgentExpr("vis_ch.agent_id") + `
					OR ` + privateProjectExpr("vis_ch.project_id") + `
				)
			)
		)
		ELSE false
	END`
	projectMissingOrPrivate := `(` + ti + `.project_id IS NOT NULL AND (
		NOT EXISTS (SELECT 1 FROM projects vis_proj WHERE vis_proj.id = ` + ti + `.project_id)
		OR EXISTS (
			SELECT 1 FROM projects vis_proj
			WHERE vis_proj.id = ` + ti + `.project_id
				AND COALESCE(vis_proj.visibility, 'public') = 'private'
		)
	))`
	explicitPrivate := `COALESCE(` + ti + `.meta->>'private', '') = 'true'`
	hasSnapshot := `COALESCE(` + ti + `.meta ? 'private', false)`
	return `(COALESCE(` + explicitPrivate + `, false)
		OR (NOT ` + hasSnapshot + ` AND COALESCE(` + liveOrMissing + `, false))
		OR ` + projectMissingOrPrivate + `)`
}

func normalizeTrashVisibility(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", nil
	case core.TrashVisibilityPublic:
		return core.TrashVisibilityPublic, nil
	case core.TrashVisibilityPrivate:
		return core.TrashVisibilityPrivate, nil
	default:
		return "", invalidInputError("validate trash visibility", "visibility must be public, private or empty")
	}
}

// trashVisibilityScopeSQL renders the list/count/empty scope for one side of
// a recycle bin. Personal bins ignore visibility and contain only the
// caller's own deletions. Workspace bins:
//   - empty visibility: the caller's own deletions (both sides);
//   - public: every public-side root regardless of who deleted it;
//   - private: the caller's own private-side deletions.
func trashVisibilityScopeSQL(
	b *queryBuilder,
	userID string,
	workspaceID string,
	visibility string,
) string {
	if workspaceID == "" {
		return "(" + trashItemScopeSQL(b, userID, workspaceID) + ")"
	}
	wsExpr := b.add(workspaceID)
	switch visibility {
	case core.TrashVisibilityPublic:
		return "(trash_items.workspace_id = " + wsExpr + " AND NOT " + trashPrivateRootSQL() + ")"
	case core.TrashVisibilityPrivate:
		callerExpr := b.add(userID)
		ownExpr := "COALESCE(trash_items.deleted_by_user_id, trash_items.user_id) = " + callerExpr
		return "(trash_items.workspace_id = " + wsExpr + " AND " + ownExpr +
			" AND " + trashPrivateRootSQL() + ")"
	default:
		callerExpr := b.add(userID)
		ownExpr := "COALESCE(trash_items.deleted_by_user_id, trash_items.user_id) = " + callerExpr
		return "(trash_items.workspace_id = " + wsExpr + " AND " + ownExpr + ")"
	}
}

// trashManageScopeSQL renders the scope for restoring or purging roots. The
// deleter can always manage their own rows; workspace owners/admins can also
// manage public roots other members deleted. Private roots stay with their
// deleter.
func trashManageScopeSQL(
	b *queryBuilder,
	userID string,
	workspaceID string,
	role string,
) string {
	if workspaceID == "" {
		return "(" + trashItemScopeSQL(b, userID, workspaceID) + ")"
	}
	wsExpr := b.add(workspaceID)
	callerExpr := b.add(userID)
	ownExpr := "COALESCE(trash_items.deleted_by_user_id, trash_items.user_id) = " + callerExpr
	if role == "owner" || role == "admin" {
		return "(trash_items.workspace_id = " + wsExpr + " AND (" + ownExpr +
			" OR NOT " + trashPrivateRootSQL() + "))"
	}
	return "(trash_items.workspace_id = " + wsExpr + " AND " + ownExpr + ")"
}

func (s *TrashStore) normalizeVisibility(value string) (string, error) {
	return normalizeTrashVisibility(value)
}
