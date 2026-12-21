package store

import (
	"context"
	"database/sql"
	"fmt"
)

// AgentSpaceRecord mirrors one item of AgentSpaceRepository.list in
// packages/database/src/repositories/agentSpace/index.ts.
type AgentSpaceRecord struct {
	ID              string
	AgentID         string
	Title           string
	Avatar          string
	Description     string
	BackgroundColor string
}

// AgentSpaces lists the dedicated knowledge-base spaces of every agent
// visible in the caller's scope, ordered by agents.updated_at DESC. It mirrors
// AgentSpaceRepository.list:
//   - the agent must be visible in the caller's scope and live;
//   - the space knowledge base must be visible in the caller's scope, carry
//     type = 'agent' and settings.owner.id = agents.id;
//   - trashed agents and spaces are excluded.
func (s *KnowledgeBaseStore) AgentSpaces(ctx context.Context) ([]AgentSpaceRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	agentsScopeSQL, agentsScopeArgs := s.scope.buildPredicate(
		1, "agents.user_id", "agents.workspace_id", "agents.visibility",
	)
	kbStart := 1 + len(agentsScopeArgs)
	kbScopeSQL, kbScopeArgs := s.scope.buildPredicate(
		kbStart, "knowledge_bases.user_id", "knowledge_bases.workspace_id",
		"knowledge_bases.visibility",
	)
	query := fmt.Sprintf(
		`SELECT
			knowledge_bases.id,
			agents.id,
			agents.title,
			agents.avatar,
			agents.description,
			agents.background_color
		 FROM agents_knowledge_bases
		 INNER JOIN knowledge_bases
			ON knowledge_bases.id = agents_knowledge_bases.knowledge_base_id
		 INNER JOIN agents
			ON agents.id = agents_knowledge_bases.agent_id
		 WHERE (%s)
			AND agents.is_deleted IS NOT TRUE
			AND (%s)
			AND knowledge_bases.is_deleted IS NOT TRUE
			AND knowledge_bases.type = 'agent'
			AND knowledge_bases.settings -> 'owner' ->> 'id' = agents.id
		 ORDER BY agents.updated_at DESC`,
		agentsScopeSQL, kbScopeSQL,
	)
	args := make([]any, 0, len(agentsScopeArgs)+len(kbScopeArgs))
	args = append(args, agentsScopeArgs...)
	args = append(args, kbScopeArgs...)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: list agent spaces: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]AgentSpaceRecord, 0)
	for rows.Next() {
		var (
			rec             AgentSpaceRecord
			title           sql.NullString
			avatar          sql.NullString
			description     sql.NullString
			backgroundColor sql.NullString
		)
		if scanErr := rows.Scan(
			&rec.ID, &rec.AgentID, &title, &avatar, &description, &backgroundColor,
		); scanErr != nil {
			return nil, fmt.Errorf("knowledge/store: scan agent space: %w", scanErr)
		}
		rec.Title = title.String
		rec.Avatar = avatar.String
		rec.Description = description.String
		rec.BackgroundColor = backgroundColor.String
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: iterate agent spaces: %w", err)
	}
	return result, nil
}
