package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// lockCompressionGroupsTx locks visible compression groups of topicID, checks
// every requested id exists, and validates source-group members belong to the
// same conversation when requireMembers is set.
func (s *MessageStore) lockCompressionGroupsTx(
	ctx context.Context,
	tx *sql.Tx,
	op, topicID string,
	thread compressionThreadMatcher,
	ids []string,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	scope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
	topicExpr := b.add(topicID)
	query := fmt.Sprintf(`
		SELECT message_groups.id
		FROM message_groups
		WHERE message_groups.id IN (%s) AND %s AND message_groups.topic_id = %s
			AND message_groups.type = 'compression'
		ORDER BY message_groups.id ASC
		FOR UPDATE`,
		placeholders, scope, topicExpr,
	)
	rows, err := tx.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError(op+" lock groups", ctx, err)
	}
	locked := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return mapDBError(op+" scan group", ctx, scanErr)
		}
		locked[id] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op+" iterate groups", ctx, err)
	}
	_ = rows.Close()
	for _, id := range ids {
		if !locked[id] {
			return messageStoreError(op, ErrMessageGroupNotFound, "compression group is unavailable")
		}
	}

	memberBuilder := &queryBuilder{}
	memberPlaceholders := addStringPlaceholders(memberBuilder, ids)
	memberScope := s.messageOwnershipSQL(memberBuilder)
	memberQuery := fmt.Sprintf(`
		SELECT messages.topic_id, messages.thread_id
		FROM messages
		WHERE messages.message_group_id IN (%s) AND %s`,
		memberPlaceholders, memberScope,
	)
	memberRows, err := tx.QueryContext(ctx, memberQuery, memberBuilder.args...)
	if err != nil {
		return mapDBError(op+" lock members", ctx, err)
	}
	for memberRows.Next() {
		var memberTopic, memberThread sql.NullString
		if scanErr := memberRows.Scan(&memberTopic, &memberThread); scanErr != nil {
			_ = memberRows.Close()
			return mapDBError(op+" scan member", ctx, scanErr)
		}
		if !memberTopic.Valid || memberTopic.String != topicID || !thread.matches(memberThread) {
			_ = memberRows.Close()
			return messageStoreError(op, ErrMessageGroupScope, "compression source group belongs to another conversation")
		}
	}
	if err := memberRows.Err(); err != nil {
		_ = memberRows.Close()
		return mapDBError(op+" iterate members", ctx, err)
	}
	_ = memberRows.Close()
	return nil
}

// FinalizeCompression mirrors CompressionRepository.finalizeCompressionGroup:
// it updates the target group content, moves source-group members onto it and
// deletes the superseded source groups atomically.
func (s *MessageStore) FinalizeCompression(
	ctx context.Context,
	topicID string,
	threadID *string,
	groupID string,
	content string,
	sourceGroupIDs []string,
) (*FinalizeCompressionGroup, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("finalize compression", ctx); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	groupID = strings.TrimSpace(groupID)
	if topicID == "" || groupID == "" {
		return nil, invalidInputError("finalize compression", "topic id and message_group_id are required")
	}
	if strings.TrimSpace(content) == "" {
		return nil, invalidInputError("finalize compression", "compression summary is empty")
	}
	thread := compressionThreadMatcher{threadID: normalizeMessageRef(threadID)}
	requestedSourceIDs := make([]string, 0)
	for _, id := range dedupeNonEmptyStrings(sourceGroupIDs) {
		if id != groupID {
			requestedSourceIDs = append(requestedSourceIDs, id)
		}
	}
	allIDs := append([]string{groupID}, requestedSourceIDs...)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin finalize compression transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.lockCompressionGroupsTx(ctx, tx, "finalize compression", topicID, thread, allIDs); err != nil {
		return nil, err
	}

	updateBuilder := &queryBuilder{}
	contentExpr := updateBuilder.add(content)
	nowExpr := updateBuilder.add(s.now())
	updateID := updateBuilder.add(groupID)
	updateTopic := updateBuilder.add(topicID)
	updateScope := updateBuilder.messageGroupScopeSQL(s.userID, s.workspaceID)
	updateQuery := fmt.Sprintf(`
		UPDATE message_groups SET content = %s, updated_at = %s
		WHERE message_groups.id = %s AND message_groups.topic_id = %s
			AND message_groups.type = 'compression' AND %s
		RETURNING %s`,
		contentExpr, nowExpr, updateID, updateTopic, updateScope, messageGroupReturningColumns,
	)
	group, err := scanMessageGroup(tx.QueryRowContext(ctx, updateQuery, updateBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("finalize compression", ErrMessageGroupNotFound, "compression group is unavailable")
	}
	if err != nil {
		return nil, mapDBError("update compression group", ctx, err)
	}

	if len(requestedSourceIDs) > 0 {
		moveBuilder := &queryBuilder{}
		sourcePlaceholders := addStringPlaceholders(moveBuilder, requestedSourceIDs)
		targetGroupExpr := moveBuilder.add(groupID)
		moveScope := s.messageOwnershipSQL(moveBuilder)
		moveTopic := moveBuilder.add(topicID)
		moveQuery := fmt.Sprintf(`
			UPDATE messages SET message_group_id = %s
			WHERE messages.topic_id = %s AND %s AND messages.message_group_id IN (%s)`,
			targetGroupExpr, moveTopic, moveScope, sourcePlaceholders,
		)
		if _, err := tx.ExecContext(ctx, moveQuery, moveBuilder.args...); err != nil {
			return nil, mapDBError("move compression members", ctx, err)
		}
		deleteBuilder := &queryBuilder{}
		deletePlaceholders := addStringPlaceholders(deleteBuilder, requestedSourceIDs)
		deleteScope := deleteBuilder.messageGroupScopeSQL(s.userID, s.workspaceID)
		deleteQuery := fmt.Sprintf(
			`DELETE FROM message_groups WHERE %s AND message_groups.id IN (%s)`,
			deleteScope, deletePlaceholders,
		)
		if _, err := tx.ExecContext(ctx, deleteQuery, deleteBuilder.args...); err != nil {
			return nil, mapDBError("delete source compression groups", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit finalize compression", ctx, err)
	}
	return &FinalizeCompressionGroup{Group: group}, nil
}

// CancelCompression clears member message_group_id links and deletes the
// compression group.
func (s *MessageStore) CancelCompression(
	ctx context.Context,
	topicID string,
	threadID *string,
	groupID string,
) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("cancel compression", ctx); err != nil {
		return err
	}
	topicID = strings.TrimSpace(topicID)
	groupID = strings.TrimSpace(groupID)
	if topicID == "" || groupID == "" {
		return invalidInputError("cancel compression", "topic id and message_group_id are required")
	}
	thread := compressionThreadMatcher{threadID: normalizeMessageRef(threadID)}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin cancel compression transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.lockCompressionGroupsTx(ctx, tx, "cancel compression", topicID, thread, []string{groupID}); err != nil {
		return err
	}
	clearBuilder := &queryBuilder{}
	clearGroup := clearBuilder.add(groupID)
	clearScope := s.messageOwnershipSQL(clearBuilder)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`UPDATE messages SET message_group_id = NULL WHERE messages.message_group_id = %s AND %s`,
			clearGroup, clearScope),
		clearBuilder.args...,
	); err != nil {
		return mapDBError("unmark compressed messages", ctx, err)
	}
	deleteBuilder := &queryBuilder{}
	deleteID := deleteBuilder.add(groupID)
	deleteScope := deleteBuilder.messageGroupScopeSQL(s.userID, s.workspaceID)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM message_groups WHERE message_groups.id = %s AND %s`, deleteID, deleteScope),
		deleteBuilder.args...,
	); err != nil {
		return mapDBError("delete compression group", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit cancel compression", ctx, err)
	}
	return nil
}
