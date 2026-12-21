package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// CreateCompressionGroupResult is the outcome of CreateCompressionGroup.
type CreateCompressionGroupResult struct {
	MessageGroupID      string
	ExistingSummary     *string
	MessagesToSummarize []*MessageRecord
	Group               *MessageGroupRecord
}

// FinalizeCompressionGroup is the outcome of FinalizeCompression.
type FinalizeCompressionGroup struct {
	Group *MessageGroupRecord
}

type compressionThreadMatcher struct {
	threadID *string
}

func (m compressionThreadMatcher) matches(thread sql.NullString) bool {
	if m.threadID == nil {
		return !thread.Valid
	}
	return thread.Valid && thread.String == *m.threadID
}

func (m compressionThreadMatcher) sql(b *queryBuilder) string {
	if m.threadID == nil {
		return "messages.thread_id IS NULL"
	}
	return "messages.thread_id = " + b.add(*m.threadID)
}

// CreateCompressionGroup mirrors CompressionRepository.createCompressionGroup:
// it validates selected messages and source groups inside topic+thread scope,
// inserts a compression message_groups row dated at its newest member, and
// marks the selected messages compressed in one transaction.
func (s *MessageStore) CreateCompressionGroup(
	ctx context.Context,
	topicID string,
	threadID *string,
	messageIDs []string,
	sourceGroupIDs []string,
) (*CreateCompressionGroupResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create compression group", ctx); err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return nil, invalidInputError("create compression group", "topic id is required")
	}
	thread := compressionThreadMatcher{threadID: normalizeMessageRef(threadID)}
	selectedIDs := dedupeNonEmptyStrings(messageIDs)
	sourceIDs := dedupeNonEmptyStrings(sourceGroupIDs)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create compression group transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var newest *time.Time
	updateNewest := func(value time.Time) {
		if newest == nil || value.After(*newest) {
			copied := value
			newest = &copied
		}
	}
	summaryParts := make([]string, 0)
	if len(sourceIDs) > 0 {
		b := &queryBuilder{}
		placeholders := addStringPlaceholders(b, sourceIDs)
		groupScope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
		topicExpr := b.add(topicID)
		query := fmt.Sprintf(`
			SELECT message_groups.id, coalesce(message_groups.content, '')
			FROM message_groups
			WHERE message_groups.id IN (%s) AND %s AND message_groups.topic_id = %s
				AND message_groups.type = 'compression'
			ORDER BY message_groups.id ASC
			FOR UPDATE`,
			placeholders, groupScope, topicExpr,
		)
		rows, err := tx.QueryContext(ctx, query, b.args...)
		if err != nil {
			return nil, mapDBError("lock compression source groups", ctx, err)
		}
		found := 0
		for rows.Next() {
			var id, content string
			if scanErr := rows.Scan(&id, &content); scanErr != nil {
				_ = rows.Close()
				return nil, mapDBError("scan compression source group", ctx, scanErr)
			}
			found++
			if strings.TrimSpace(content) != "" {
				summaryParts = append(summaryParts, content)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, mapDBError("iterate compression source groups", ctx, err)
		}
		_ = rows.Close()
		if found != len(sourceIDs) {
			return nil, messageStoreError("create compression group", ErrMessageGroupNotFound, "compression source group is unavailable")
		}

		memberBuilder := &queryBuilder{}
		memberPlaceholders := addStringPlaceholders(memberBuilder, sourceIDs)
		memberScope := s.messageOwnershipSQL(memberBuilder)
		memberQuery := fmt.Sprintf(`
			SELECT messages.created_at, messages.topic_id, messages.thread_id, messages.message_group_id
			FROM messages
			WHERE messages.message_group_id IN (%s) AND %s
			FOR UPDATE`,
			memberPlaceholders, memberScope,
		)
		memberRows, err := tx.QueryContext(ctx, memberQuery, memberBuilder.args...)
		if err != nil {
			return nil, mapDBError("lock compression source members", ctx, err)
		}
		membersByGroup := make(map[string]int, len(sourceIDs))
		for memberRows.Next() {
			var (
				createdAt                        time.Time
				memberTopic, memberThread, group sql.NullString
			)
			if scanErr := memberRows.Scan(&createdAt, &memberTopic, &memberThread, &group); scanErr != nil {
				_ = memberRows.Close()
				return nil, mapDBError("scan compression source member", ctx, scanErr)
			}
			if !memberTopic.Valid || memberTopic.String != topicID || !thread.matches(memberThread) {
				_ = memberRows.Close()
				return nil, messageStoreError("create compression group", ErrMessageGroupScope, "compression source group belongs to another conversation")
			}
			if group.Valid {
				membersByGroup[group.String]++
			}
			updateNewest(createdAt)
		}
		if err := memberRows.Err(); err != nil {
			_ = memberRows.Close()
			return nil, mapDBError("iterate compression source members", ctx, err)
		}
		_ = memberRows.Close()
		for _, id := range sourceIDs {
			if membersByGroup[id] == 0 {
				return nil, messageStoreError("create compression group", ErrMessageGroupNotFound, "compression source group is unavailable")
			}
		}
	}

	if len(selectedIDs) > 0 {
		b := &queryBuilder{}
		placeholders := addStringPlaceholders(b, selectedIDs)
		msgScope := s.messageOwnershipSQL(b)
		topicExpr := b.add(topicID)
		threadCondition := thread.sql(b)
		query := fmt.Sprintf(`
			SELECT messages.id, messages.created_at, messages.message_group_id
			FROM messages
			WHERE messages.id IN (%s) AND %s AND messages.topic_id = %s
				AND %s AND messages.is_deleted IS NOT TRUE
			ORDER BY messages.id ASC
			FOR UPDATE`,
			placeholders, msgScope, topicExpr, threadCondition,
		)
		rows, err := tx.QueryContext(ctx, query, b.args...)
		if err != nil {
			return nil, mapDBError("lock compression selection", ctx, err)
		}
		found := 0
		for rows.Next() {
			var (
				id        string
				createdAt time.Time
				groupID   sql.NullString
			)
			if scanErr := rows.Scan(&id, &createdAt, &groupID); scanErr != nil {
				_ = rows.Close()
				return nil, mapDBError("scan compression selection", ctx, scanErr)
			}
			if groupID.Valid && groupID.String != "" {
				_ = rows.Close()
				return nil, messageStoreError("create compression group", ErrMessageGroupScope, "compression selection is already grouped")
			}
			found++
			updateNewest(createdAt)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, mapDBError("iterate compression selection", ctx, err)
		}
		_ = rows.Close()
		if found != len(selectedIDs) {
			return nil, messageStoreError("create compression group", ErrMessageGroupScope, "compression selection is unavailable or already grouped")
		}
	}

	generated, err := kernel.NewPrefixedIDSize(kernel.NamespaceMessageGroups, 12)
	if err != nil {
		return nil, fmt.Errorf("conversation/store: create compression group: generate id: %w", err)
	}
	groupID := generated.String()
	now := s.now()
	createdAt := now
	if newest != nil {
		createdAt = *newest
	}
	descriptionBytes, err := json.Marshal(map[string]any{"originalMessageCount": len(selectedIDs)})
	if err != nil {
		return nil, invalidInputError("create compression group", err.Error())
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	insertBuilder := &queryBuilder{}
	insertQuery := fmt.Sprintf(`
		INSERT INTO message_groups (
			id, topic_id, user_id, parent_group_id, parent_message_id, title,
			description, client_id, accessed_at, created_at, updated_at, type,
			content, editor_data, metadata, workspace_id
		) VALUES (
			%s, %s, %s, NULL, NULL, NULL,
			%s, NULL, %s, %s, %s, 'compression',
			'...', NULL, NULL, %s
		) RETURNING %s`,
		insertBuilder.add(groupID), insertBuilder.add(topicID), insertBuilder.add(s.userID),
		insertBuilder.add(string(descriptionBytes)), insertBuilder.add(now),
		insertBuilder.add(createdAt), insertBuilder.add(now), insertBuilder.add(workspaceArg),
		messageGroupReturningColumns,
	)
	group, err := scanMessageGroup(tx.QueryRowContext(ctx, insertQuery, insertBuilder.args...))
	if err != nil {
		return nil, mapDBError("insert compression group", ctx, err)
	}

	if len(selectedIDs) > 0 {
		updateBuilder := &queryBuilder{}
		placeholders := addStringPlaceholders(updateBuilder, selectedIDs)
		groupExpr := updateBuilder.add(groupID)
		msgScope := s.messageOwnershipSQL(updateBuilder)
		topicExpr := updateBuilder.add(topicID)
		threadCondition := thread.sql(updateBuilder)
		updateQuery := fmt.Sprintf(`
			UPDATE messages SET message_group_id = %s
			WHERE messages.id IN (%s) AND %s AND messages.topic_id = %s
				AND %s AND messages.message_group_id IS NULL`,
			groupExpr, placeholders, msgScope, topicExpr, threadCondition,
		)
		result, err := tx.ExecContext(ctx, updateQuery, updateBuilder.args...)
		if err != nil {
			return nil, mapDBError("mark messages compressed", ctx, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, mapDBError("mark messages compressed", ctx, err)
		}
		if int(affected) != len(selectedIDs) {
			return nil, messageStoreError("create compression group", ErrMessageGroupScope, "compression selection changed concurrently")
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create compression group", ctx, err)
	}

	records := make([]*MessageRecord, 0, len(selectedIDs))
	if len(selectedIDs) > 0 {
		records, err = s.FindByIDs(ctx, selectedIDs)
		if err != nil {
			return nil, err
		}
	}
	var existingSummary *string
	if len(summaryParts) > 0 {
		summary := strings.Join(summaryParts, "\n\n")
		existingSummary = &summary
	}
	return &CreateCompressionGroupResult{
		MessageGroupID:      groupID,
		ExistingSummary:     existingSummary,
		MessagesToSummarize: records,
		Group:               group,
	}, nil
}
