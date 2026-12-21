package store

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

func md5Prefix(value string, length int) string {
	sum := md5.Sum([]byte(value))
	encoded := hex.EncodeToString(sum[:])
	if length >= len(encoded) {
		return encoded
	}
	return encoded[:length]
}

// messageChildScopeSQL mirrors buildWorkspaceWhere({userId, workspaceId}, table)
// applied to the source message child tables: personal scope keeps the owner's
// personal rows, workspace scope keeps every row of the workspace regardless of
// which member created it.
func (s *TopicStore) messageChildScopeSQL(b *queryBuilder, alias string) string {
	if s.workspaceID == "" {
		userExpr := b.add(s.userID)
		return fmt.Sprintf("(%s.user_id = %s AND %s.workspace_id IS NULL)", alias, userExpr, alias)
	}
	wsExpr := b.add(s.workspaceID)
	return fmt.Sprintf("(%s.workspace_id = %s)", alias, wsExpr)
}

func copyMessageChildTablesV2Tx(
	ctx context.Context,
	tx *sql.Tx,
	s *TopicStore,
	messageIDMap map[string]string,
) error {
	if len(messageIDMap) == 0 {
		return nil
	}
	sourceIDs := make([]string, 0, len(messageIDMap))
	targetIDs := make([]string, 0, len(messageIDMap))
	for sourceID, targetID := range messageIDMap {
		sourceIDs = append(sourceIDs, sourceID)
		targetIDs = append(targetIDs, targetID)
	}
	pairsJSON, err := json.Marshal(pairList(sourceIDs, targetIDs))
	if err != nil {
		return invalidInputError("copy message children", err.Error())
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}

	// messages_files keeps pointing at the existing files row.
	b := &queryBuilder{}
	pairs := b.add(string(pairsJSON))
	user := b.add(s.userID)
	workspace := b.add(workspaceArg)
	scope := s.messageChildScopeSQL(b, "source")
	query := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO messages_files (file_id, message_id, user_id, workspace_id)
		SELECT source.file_id, map.new_id, %s, %s
		FROM messages_files source
		JOIN map ON map.source_id = source.message_id
		WHERE %s`,
		pairs, user, workspace, scope)
	if _, err := tx.ExecContext(ctx, query, b.args...); err != nil {
		return mapDBError("copy messages_files rows", ctx, err)
	}

	translateBuilder := &queryBuilder{}
	translatePairs := translateBuilder.add(string(pairsJSON))
	translateUser := translateBuilder.add(s.userID)
	translateWorkspace := translateBuilder.add(workspaceArg)
	translateScope := s.messageChildScopeSQL(translateBuilder, "source")
	translateQuery := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO message_translates (id, content, "from", "to", user_id, client_id, workspace_id)
		SELECT map.new_id, source.content, source."from", source."to", %s, NULL, %s
		FROM message_translates source
		JOIN map ON map.source_id = source.id
		WHERE %s`,
		translatePairs, translateUser, translateWorkspace, translateScope)
	if _, err := tx.ExecContext(ctx, translateQuery, translateBuilder.args...); err != nil {
		return mapDBError("copy message_translates rows", ctx, err)
	}

	ttsBuilder := &queryBuilder{}
	ttsPairs := ttsBuilder.add(string(pairsJSON))
	ttsUser := ttsBuilder.add(s.userID)
	ttsWorkspace := ttsBuilder.add(workspaceArg)
	ttsScope := s.messageChildScopeSQL(ttsBuilder, "source")
	ttsQuery := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO message_tts (id, content_md5, file_id, voice, user_id, client_id, workspace_id)
		SELECT map.new_id, source.content_md5, source.file_id, source.voice, %s, NULL, %s
		FROM message_tts source
		JOIN map ON map.source_id = source.id
		WHERE %s`,
		ttsPairs, ttsUser, ttsWorkspace, ttsScope)
	if _, err := tx.ExecContext(ctx, ttsQuery, ttsBuilder.args...); err != nil {
		return mapDBError("copy message_tts rows", ctx, err)
	}

	qb := &queryBuilder{}
	queryPairs := qb.add(string(pairsJSON))
	queryUser := qb.add(s.userID)
	queryWorkspace := qb.add(workspaceArg)
	queryScope := s.messageChildScopeSQL(qb, "source")
	queriesQuery := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO message_queries (id, message_id, rewrite_query, user_query, embeddings_id, user_id, client_id, workspace_id)
		SELECT md5(map.new_id || source.id::text)::uuid, map.new_id, source.rewrite_query,
			source.user_query, source.embeddings_id, %s, NULL, %s
		FROM message_queries source
		JOIN map ON map.source_id = source.message_id
		WHERE %s`,
		queryPairs, queryUser, queryWorkspace, queryScope)
	if _, err := tx.ExecContext(ctx, queriesQuery, qb.args...); err != nil {
		return mapDBError("copy message_queries rows", ctx, err)
	}

	chunkBuilder := &queryBuilder{}
	chunkPairs := chunkBuilder.add(string(pairsJSON))
	chunkUser := chunkBuilder.add(s.userID)
	chunkWorkspace := chunkBuilder.add(workspaceArg)
	chunkScope := s.messageChildScopeSQL(chunkBuilder, "source")
	chunkQuery := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO message_query_chunks (id, query_id, chunk_id, similarity, user_id, workspace_id)
		SELECT map.new_id, md5(map.new_id || source.query_id::text)::uuid, source.chunk_id,
			source.similarity, %s, %s
		FROM message_query_chunks source
		JOIN map ON map.source_id = source.id
		WHERE %s`,
		chunkPairs, chunkUser, chunkWorkspace, chunkScope)
	if _, err := tx.ExecContext(ctx, chunkQuery, chunkBuilder.args...); err != nil {
		return mapDBError("copy message_query_chunks rows", ctx, err)
	}

	mcb := &queryBuilder{}
	mcPairs := mcb.add(string(pairsJSON))
	mcUser := mcb.add(s.userID)
	mcWorkspace := mcb.add(workspaceArg)
	mcScope := s.messageChildScopeSQL(mcb, "source")
	mcQuery := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO message_chunks (message_id, chunk_id, user_id, workspace_id)
		SELECT map.new_id, source.chunk_id, %s, %s
		FROM message_chunks source
		JOIN map ON map.source_id = source.message_id
		WHERE %s`,
		mcPairs, mcUser, mcWorkspace, mcScope)
	if _, err := tx.ExecContext(ctx, mcQuery, mcb.args...); err != nil {
		return mapDBError("copy message_chunks rows", ctx, err)
	}
	return nil
}
