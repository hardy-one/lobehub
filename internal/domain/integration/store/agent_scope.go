package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func agentColumn(alias, column string) string {
	if alias == "" {
		return column
	}
	return alias + "." + column
}

// appendAgentScopeConditions appends the baseline agent usability predicates
// (packages/database/src/utils/workspace.ts + agent-access.ts): personal agents
// require ownership and a NULL workspace; workspace agents must live in the
// same workspace and be public (or legacy NULL visibility) or owned by the
// caller. Trashed agents are never usable.
func appendAgentScopeConditions(
	b *queryBuilder,
	conditions []string,
	alias, userID, workspaceID string,
) []string {
	conditions = append(conditions, agentColumn(alias, "is_deleted")+" IS NOT TRUE")
	if workspaceID == "" {
		return append(conditions,
			agentColumn(alias, "user_id")+" = "+b.add(userID),
			agentColumn(alias, "workspace_id")+" IS NULL",
		)
	}
	return append(conditions,
		agentColumn(alias, "workspace_id")+" = "+b.add(workspaceID),
		"("+agentColumn(alias, "visibility")+" IS NULL OR "+
			agentColumn(alias, "visibility")+" = 'public' OR ("+
			agentColumn(alias, "visibility")+" IN ('private', 'owner') AND "+
			agentColumn(alias, "user_id")+" = "+b.add(userID)+"))",
	)
}

// agentUsableExistsSQL builds a correlated EXISTS predicate for a table column
// holding an agent id.
func agentUsableExistsSQL(
	b *queryBuilder,
	agentIDExpr, userID, workspaceID string,
) string {
	conditions := []string{"a.id = " + agentIDExpr}
	conditions = appendAgentScopeConditions(b, conditions, "a", userID, workspaceID)
	return "EXISTS (SELECT 1 FROM agents a WHERE " + strings.Join(conditions, " AND ") + ")"
}

func validateAgentUsable(
	ctx context.Context,
	q dbTX,
	op, userID, workspaceID, agentID string,
) error {
	if strings.TrimSpace(agentID) == "" {
		return invalidInputError(op, "agent id is required")
	}
	b := &queryBuilder{}
	conditions := []string{"id = " + b.add(agentID)}
	conditions = appendAgentScopeConditions(b, conditions, "", userID, workspaceID)
	var found int
	err := q.QueryRowContext(ctx,
		"SELECT 1 FROM agents WHERE "+strings.Join(conditions, " AND "),
		b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "agent is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate agent reference", ctx, err)
	}
	return nil
}

func validateTopicUsable(
	ctx context.Context,
	q dbTX,
	op, workspaceID, agentID, ownerUserID, topicID string,
) error {
	conditions := []string{
		"id = $1",
		"agent_id = $2",
		"user_id = $3",
		"is_deleted IS NOT TRUE",
	}
	args := []any{topicID, agentID, ownerUserID}
	if workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		args = append(args, workspaceID)
		conditions = append(conditions, "workspace_id = $4")
	}
	var found int
	err := q.QueryRowContext(ctx,
		"SELECT 1 FROM topics WHERE "+strings.Join(conditions, " AND "), args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "topic is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate topic reference", ctx, err)
	}
	return nil
}

func validateAccountUsable(
	ctx context.Context,
	q dbTX,
	op, workspaceID, agentID, accountID string,
) error {
	conditions := []string{
		"id = $1::uuid",
		"agent_id = $2",
	}
	args := []any{accountID, agentID}
	if workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		args = append(args, workspaceID)
		conditions = append(conditions, "workspace_id = $3")
	}
	var found int
	err := q.QueryRowContext(ctx,
		"SELECT 1 FROM agent_accounts WHERE "+strings.Join(conditions, " AND "), args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "agent account is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate agent account reference", ctx, err)
	}
	return nil
}
