package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// statusSortRank mirrors statusSortRank in
// packages/database/src/models/topic/list.ts (without the agent_operations
// live-marker branch, which belongs to tables outside this layer).
const statusSortRankExpr = `CASE
	WHEN status = 'waitingForHuman' THEN 0
	WHEN status = 'failed' THEN 1
	WHEN status = 'unread' THEN 2
	WHEN status = 'running' THEN 3
	WHEN status = 'scheduled' THEN 4
	WHEN status = 'active' THEN 5
	WHEN status = 'completed' THEN 6
	WHEN status = 'archived' THEN 7
	ELSE 5 END`

func pointerNonEmpty(value *string) bool {
	return value != nil && *value != ""
}

func addInCondition(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, len(values))
	for i, value := range values {
		placeholders[i] = b.add(value)
	}
	return fmt.Sprintf("%s IN (%s)", column, strings.Join(placeholders, ", "))
}

func addNotInCondition(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, len(values))
	for i, value := range values {
		placeholders[i] = b.add(value)
	}
	return fmt.Sprintf("%s NOT IN (%s)", column, strings.Join(placeholders, ", "))
}

// Query mirrors the supported main path of TopicModel.query
// (packages/database/src/models/topic/list.ts): ownership + notShareVisitor +
// notChannelTopic, branch precedence openedByTopicId > groupId > agentId >
// containerId fallback, trigger/status filters, favorite-first sorting,
// pagination and total count.
//
// Differences from the baseline (documented in README):
//   - message activity (latest message updated_at) is unavailable in this
//     layer, so ordering uses topics.updated_at;
//   - the agent_operations live-marker status rank branch is omitted;
//   - Favorite and Statuses are native filters;
//   - id ASC is appended as a deterministic tie-breaker;
//   - the full row projection is returned instead of the baseline slim
//     per-branch projection, and withDetails subqueries are not offered.
func (s *TopicStore) Query(
	ctx context.Context,
	params QueryTopicsParams,
) (QueryTopicsResult, error) {
	if s == nil || s.db == nil {
		return QueryTopicsResult{}, ErrNilDB
	}
	if err := contextError("query topics", ctx); err != nil {
		return QueryTopicsResult{}, err
	}
	sortBy, ok := core.NormalizeTopicQuerySortBy(params.SortBy)
	if !ok {
		return QueryTopicsResult{}, invalidInputError("query topics", "unknown sortBy value")
	}
	current := params.Current
	pageSize := params.PageSize
	if pageSize == 0 {
		pageSize = DefaultQueryPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryTopicsResult{}, invalidInputError("query topics", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryTopicsResult{}, invalidInputError("query topics", "pagination offset overflow")
	}

	b := &queryBuilder{}
	conditions := make([]string, 0, 16)
	conditions = append(conditions, s.ownershipSQL(b))
	conditions = append(conditions, "(trigger IS NULL OR trigger <> 'channel')")

	switch {
	case pointerNonEmpty(params.OpenedByTopicID):
		openedExpr := b.add(*params.OpenedByTopicID)
		conditions = append(conditions,
			fmt.Sprintf(
				`(metadata -> 'openedBy' ->> 'topicId' = %s AND COALESCE(metadata -> 'openedBy' ->> 'detachedAt', '') = '')`,
				openedExpr,
			),
		)
		if pointerNonEmpty(params.AgentID) {
			conditions = append(conditions, "agent_id = "+b.add(*params.AgentID))
		}
		if params.OpenedByAgentIDs != nil {
			if len(params.OpenedByAgentIDs) == 0 {
				conditions = append(conditions, "agent_id IS NULL")
			} else {
				conditions = append(conditions,
					"(agent_id IS NULL OR "+addInCondition(b, "agent_id", params.OpenedByAgentIDs)+")",
				)
			}
		}
	case pointerNonEmpty(params.GroupID):
		conditions = append(conditions, "group_id = "+b.add(*params.GroupID))
	case pointerNonEmpty(params.AgentID):
		agentParts := []string{"agent_id = " + b.add(*params.AgentID)}
		if pointerNonEmpty(params.LegacySessionID) {
			agentParts = append(agentParts, fmt.Sprintf(
				"(agent_id IS NULL AND session_id = %s)", b.add(*params.LegacySessionID),
			))
		}
		if params.IsInbox {
			agentParts = append(agentParts,
				"(session_id IS NULL AND group_id IS NULL AND agent_id IS NULL)")
		}
		conditions = append(conditions, "("+strings.Join(agentParts, " OR ")+")")
		if pointerNonEmpty(params.EditingAgentID) {
			conditions = append(conditions,
				"metadata ->> 'editingAgentId' = "+b.add(*params.EditingAgentID))
		}
		if pointerNonEmpty(params.EditingGroupID) {
			conditions = append(conditions,
				"metadata ->> 'editingGroupId' = "+b.add(*params.EditingGroupID))
		}
	default:
		if pointerNonEmpty(params.ContainerID) {
			containerExpr := b.add(*params.ContainerID)
			conditions = append(conditions, fmt.Sprintf(
				"(session_id = %s OR group_id = %s)", containerExpr, containerExpr,
			))
		} else {
			conditions = append(conditions, "(session_id IS NULL AND group_id IS NULL)")
		}
	}

	if len(params.IncludeTriggers) > 0 {
		conditions = append(conditions, addInCondition(b, "trigger", params.IncludeTriggers))
	} else if len(params.ExcludeTriggers) > 0 {
		conditions = append(conditions, fmt.Sprintf(
			"(trigger IS NULL OR %s)", addNotInCondition(b, "trigger", params.ExcludeTriggers),
		))
	}
	if len(params.Triggers) > 0 {
		conditions = append(conditions, addInCondition(b, "trigger", params.Triggers))
	}
	if len(params.ExcludeStatuses) > 0 {
		conditions = append(conditions, fmt.Sprintf(
			"(status IS NULL OR %s)", addNotInCondition(b, "status", params.ExcludeStatuses),
		))
	}
	if len(params.Statuses) > 0 {
		conditions = append(conditions, addInCondition(b, "status", params.Statuses))
	}
	if params.Favorite != nil {
		conditions = append(conditions, "favorite = "+b.add(*params.Favorite))
	}
	if params.OnlyMine {
		conditions = append(conditions, "user_id = "+b.add(s.userID))
	}

	where := strings.Join(conditions, " AND ")

	var total int64
	countQuery := fmt.Sprintf(`SELECT count(*) FROM topics WHERE %s`, where)
	if err := s.db.QueryRowContext(ctx, countQuery, b.args...).Scan(&total); err != nil {
		return QueryTopicsResult{}, mapDBError("count topics", ctx, err)
	}

	var orderBy string
	if sortBy == core.TopicQuerySortByStatus {
		orderBy = fmt.Sprintf("favorite DESC, %s ASC, updated_at DESC, id ASC", statusSortRankExpr)
	} else {
		orderBy = "favorite DESC, updated_at DESC, id ASC"
	}
	itemArgs := append([]any(nil), b.args...)
	limitPlaceholder := fmt.Sprintf("$%d", len(itemArgs)+1)
	itemArgs = append(itemArgs, pageSize)
	offsetPlaceholder := fmt.Sprintf("$%d", len(itemArgs)+1)
	itemArgs = append(itemArgs, offset)
	itemsQuery := fmt.Sprintf(
		`SELECT %s FROM topics WHERE %s ORDER BY %s LIMIT %s OFFSET %s`,
		topicColumns, where, orderBy, limitPlaceholder, offsetPlaceholder,
	)

	rows, err := s.db.QueryContext(ctx, itemsQuery, itemArgs...)
	if err != nil {
		return QueryTopicsResult{}, mapDBError("query topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TopicRecord, 0)
	for rows.Next() {
		rec, scanErr := scanTopic(rows)
		if scanErr != nil {
			return QueryTopicsResult{}, mapDBError("scan topic row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryTopicsResult{}, mapDBError("iterate topic rows", ctx, err)
	}
	return QueryTopicsResult{Items: items, Total: total}, nil
}
