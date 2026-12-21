package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const defaultCompressedGroupMemberLimit = 300

type compressedMemberCandidate struct {
	id   string
	role string
}

func selectCompressedMembers(candidates []compressedMemberCandidate, limit int) []compressedMemberCandidate {
	if len(candidates) <= limit {
		return candidates
	}
	tail := candidates[len(candidates)-limit:]
	for index, member := range tail {
		if member.role == "user" && index > 0 {
			return tail[index:]
		}
		if member.role == "user" {
			return tail
		}
	}
	return tail
}

// GetCompressedGroupMembers pages backwards through a compression group's
// members ending at untilID (inclusive), returning ascending messages and the
// next until id. A group/untilId outside scope returns an empty page.
func (s *MessageStore) GetCompressedGroupMembers(
	ctx context.Context,
	groupID, topicID, untilID string,
	limit int,
) ([]*MessageRecord, *string, error) {
	if s == nil || s.db == nil {
		return nil, nil, ErrNilDB
	}
	if err := contextError("query compressed group members", ctx); err != nil {
		return nil, nil, err
	}
	if limit <= 0 {
		limit = defaultCompressedGroupMemberLimit
	}
	if limit > defaultCompressedGroupMemberLimit {
		limit = defaultCompressedGroupMemberLimit
	}
	groupID = strings.TrimSpace(groupID)
	topicID = strings.TrimSpace(topicID)
	untilID = strings.TrimSpace(untilID)
	if groupID == "" || topicID == "" || untilID == "" {
		return []*MessageRecord{}, nil, nil
	}
	checkBuilder := &queryBuilder{}
	groupExpr := checkBuilder.add(groupID)
	topicExpr := checkBuilder.add(topicID)
	groupScope := checkBuilder.messageGroupScopeSQL(s.userID, s.workspaceID)
	topicScope := checkBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	groupQuery := fmt.Sprintf(`
		SELECT 1 FROM message_groups
		JOIN topics ON topics.id = message_groups.topic_id AND %s
		WHERE message_groups.id = %s AND message_groups.topic_id = %s
			AND message_groups.type = 'compression' AND %s
		LIMIT 1`,
		topicScope, groupExpr, topicExpr, groupScope,
	)
	var hit int
	err := s.db.QueryRowContext(ctx, groupQuery, checkBuilder.args...).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return []*MessageRecord{}, nil, nil
	}
	if err != nil {
		return nil, nil, mapDBError("lookup compression group", ctx, err)
	}

	untilBuilder := &queryBuilder{}
	untilMsgID := untilBuilder.add(untilID)
	untilGroup := untilBuilder.add(groupID)
	untilScope := s.messageOwnershipSQL(untilBuilder)
	untilQuery := fmt.Sprintf(`
		SELECT messages.created_at FROM messages
		WHERE messages.id = %s AND messages.message_group_id = %s AND %s LIMIT 1`,
		untilMsgID, untilGroup, untilScope,
	)
	var untilCreatedAt time.Time
	err = s.db.QueryRowContext(ctx, untilQuery, untilBuilder.args...).Scan(&untilCreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return []*MessageRecord{}, nil, nil
	}
	if err != nil {
		return nil, nil, mapDBError("lookup compression until message", ctx, err)
	}

	candidateBuilder := &queryBuilder{}
	memberGroup := candidateBuilder.add(groupID)
	memberScope := s.messageOwnershipSQL(candidateBuilder)
	untilExpr := candidateBuilder.add(untilID)
	createdExpr := candidateBuilder.add(untilCreatedAt)
	untilIDExpr := candidateBuilder.add(untilID)
	limitExpr := candidateBuilder.add(limit + 1)
	candidateQuery := fmt.Sprintf(`
		SELECT messages.id, messages.role FROM messages
		WHERE messages.message_group_id = %s AND %s
			AND (messages.id = %s OR (messages.created_at < %s OR (messages.created_at = %s AND messages.id < %s)))
		ORDER BY messages.created_at DESC, messages.id DESC
		LIMIT %s`,
		memberGroup, memberScope, untilExpr, createdExpr, createdExpr, untilIDExpr, limitExpr,
	)
	rows, err := s.db.QueryContext(ctx, candidateQuery, candidateBuilder.args...)
	if err != nil {
		return nil, nil, mapDBError("query compression candidates", ctx, err)
	}
	candidates := make([]compressedMemberCandidate, 0, limit+1)
	for rows.Next() {
		var candidate compressedMemberCandidate
		if scanErr := rows.Scan(&candidate.id, &candidate.role); scanErr != nil {
			_ = rows.Close()
			return nil, nil, mapDBError("scan compression candidate", ctx, scanErr)
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, mapDBError("iterate compression candidates", ctx, err)
	}
	_ = rows.Close()
	if len(candidates) == 0 {
		return []*MessageRecord{}, nil, nil
	}
	for left, right := 0, len(candidates)-1; left < right; left, right = left+1, right-1 {
		candidates[left], candidates[right] = candidates[right], candidates[left]
	}
	page := selectCompressedMembers(candidates, limit)
	var nextUntilID *string
	if index := len(candidates) - len(page) - 1; index >= 0 && index < len(candidates) {
		value := candidates[index].id
		nextUntilID = &value
	}
	if len(page) == 0 {
		return []*MessageRecord{}, nextUntilID, nil
	}
	pageIDs := make([]string, len(page))
	for index, member := range page {
		pageIDs[index] = member.id
	}
	records, err := s.FindByIDs(ctx, pageIDs)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]*MessageRecord, len(records))
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	ordered := make([]*MessageRecord, 0, len(pageIDs))
	for _, id := range pageIDs {
		if rec, ok := byID[id]; ok {
			ordered = append(ordered, rec)
		}
	}
	return ordered, nextUntilID, nil
}
