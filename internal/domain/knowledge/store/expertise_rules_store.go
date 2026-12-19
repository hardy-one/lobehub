package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ListRules lists the reviewer's and agents' rule groups with their lessons,
// owner, scopes and lineage hit counts (baseline listRules).
func (s *ExpertiseLessonStore) ListRules(ctx context.Context) ([]ExpertiseRuleGroupRecord, error) {
	const op = "list expertise rules"
	if err := s.ready(op, ctx); err != nil {
		return nil, err
	}
	domains := &ExpertiseDomainStore{db: s.db, scope: s.scope, now: s.now}
	bound, err := domains.listDomainsBoundTo(ctx, op, func(*expertiseSQLBuilder) string {
		return "(b.project_id IS NOT NULL OR b.agent_id IS NOT NULL)"
	}, true)
	if err != nil {
		return nil, err
	}
	if len(bound) == 0 {
		return []ExpertiseRuleGroupRecord{}, nil
	}
	domainIDs := make([]string, 0, len(bound))
	for _, entry := range bound {
		domainIDs = append(domainIDs, entry.Domain.ID)
	}

	lessonBuilder := &expertiseSQLBuilder{args: []any{domainIDs}}
	lessonScope := lessonBuilder.domainPredicate("d", s.scope)
	lessonQuery := fmt.Sprintf(
		`SELECT %s
		 FROM expertise_lessons l
		 INNER JOIN expertise_domains d ON d.id = l.domain_id
		 WHERE l.domain_id = ANY($1::text[])
		   AND l.status IN ('active', 'retired')
		   AND %s
		 ORDER BY l.sort_order ASC NULLS LAST, l.created_at ASC`,
		expertiseLessonSelectColumns, lessonScope,
	)
	lessonRows, err := s.db.QueryContext(ctx, lessonQuery, lessonBuilder.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	lessons := make([]*ExpertiseLessonRecord, 0)
	for lessonRows.Next() {
		rec, scanErr := scanExpertiseLesson(lessonRows)
		if scanErr != nil {
			_ = lessonRows.Close()
			return nil, fmt.Errorf("knowledge/store: %s: scan lesson: %w", op, scanErr)
		}
		if rec == nil {
			continue
		}
		if rec.Enforcement == nil {
			defaultEnforcement := "remind"
			rec.Enforcement = &defaultEnforcement
		}
		lessons = append(lessons, rec)
	}
	if err := lessonRows.Err(); err != nil {
		_ = lessonRows.Close()
		return nil, fmt.Errorf("knowledge/store: %s: iterate lessons: %w", op, err)
	}
	_ = lessonRows.Close()

	lessonIDs := make([]string, 0, len(lessons))
	for _, lesson := range lessons {
		lessonIDs = append(lessonIDs, lesson.ID)
	}
	sourceCounts, err := s.hitsBySource(ctx, lessonIDs)
	if err != nil {
		return nil, err
	}

	type bindingRow struct {
		agentAvatar     *string
		agentBackground *string
		agentID         *string
		agentTitle      *string
		visibleAgentID  *string
		boundUserID     *string
		boundWorkspace  *string
		domainID        string
		projectID       *string
		projectName     *string
	}
	bindingBuilder := &expertiseSQLBuilder{args: []any{domainIDs}}
	bindingScope := bindingBuilder.workspaceVisibilityPredicate("a", s.scope, true)
	bindingQuery := fmt.Sprintf(
		`SELECT a.avatar, a.background_color, b.agent_id, a.title, a.id,
		        b.bound_user_id, b.bound_workspace_id, b.domain_id, b.project_id, p.name
		 FROM expertise_bindings b
		 LEFT JOIN projects p ON p.id = b.project_id
		 LEFT JOIN agents a ON a.id = b.agent_id AND %s
		 WHERE b.domain_id = ANY($1::text[])
		   AND b.enabled = TRUE
		   AND (b.agent_id IS NULL OR a.id IS NOT NULL)
		 ORDER BY b.sort_order ASC`,
		bindingScope,
	)
	bindingRows, err := s.db.QueryContext(ctx, bindingQuery, bindingBuilder.args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	bindings := make([]bindingRow, 0)
	for bindingRows.Next() {
		var (
			row                                bindingRow
			avatar, background, agentID, title sql.NullString
			visibleAgentID, boundUser, boundWS sql.NullString
			projectID, projectName             sql.NullString
		)
		if err := bindingRows.Scan(
			&avatar, &background, &agentID, &title, &visibleAgentID,
			&boundUser, &boundWS, &row.domainID, &projectID, &projectName,
		); err != nil {
			_ = bindingRows.Close()
			return nil, fmt.Errorf("knowledge/store: %s: scan binding: %w", op, err)
		}
		row.agentAvatar = expertiseNullableStringPtr(avatar)
		row.agentBackground = expertiseNullableStringPtr(background)
		row.agentID = expertiseNullableStringPtr(agentID)
		row.agentTitle = expertiseNullableStringPtr(title)
		row.visibleAgentID = expertiseNullableStringPtr(visibleAgentID)
		row.boundUserID = expertiseNullableStringPtr(boundUser)
		row.boundWorkspace = expertiseNullableStringPtr(boundWS)
		row.projectID = expertiseNullableStringPtr(projectID)
		row.projectName = expertiseNullableStringPtr(projectName)
		bindings = append(bindings, row)
	}
	if err := bindingRows.Err(); err != nil {
		_ = bindingRows.Close()
		return nil, fmt.Errorf("knowledge/store: %s: iterate bindings: %w", op, err)
	}
	_ = bindingRows.Close()

	lessonsByDomain := map[string][]*ExpertiseLessonRecord{}
	for _, lesson := range lessons {
		lessonsByDomain[lesson.DomainID] = append(lessonsByDomain[lesson.DomainID], lesson)
	}
	bindingsByDomain := map[string][]bindingRow{}
	for _, binding := range bindings {
		bindingsByDomain[binding.domainID] = append(bindingsByDomain[binding.domainID], binding)
	}
	ownerOf := func(domainID string) *ExpertiseGroupOwnerRecord {
		mounts := bindingsByDomain[domainID]
		if len(mounts) == 0 {
			return nil
		}
		for _, mount := range mounts {
			if mount.agentID == nil {
				return &ExpertiseGroupOwnerRecord{Kind: "mine"}
			}
		}
		for _, mount := range mounts {
			if mount.visibleAgentID == nil || mount.agentID == nil {
				continue
			}
			return &ExpertiseGroupOwnerRecord{
				Kind: "agent",
				Agent: &ExpertiseGroupAgentRecord{
					Avatar:          mount.agentAvatar,
					BackgroundColor: mount.agentBackground,
					ID:              *mount.agentID,
					Title:           mount.agentTitle,
				},
			}
		}
		return nil
	}

	type ownedEntry struct {
		domain *ExpertiseDomainRecord
		owner  ExpertiseGroupOwnerRecord
		index  int
	}
	owned := make([]ownedEntry, 0, len(bound))
	for _, entry := range bound {
		owner := ownerOf(entry.Domain.ID)
		if owner == nil {
			continue
		}
		owned = append(owned, ownedEntry{
			domain: entry.Domain,
			owner:  *owner,
			index:  len(owned),
		})
	}
	agentOrder := make([]string, 0)
	seenAgents := map[string]struct{}{}
	for _, entry := range owned {
		if entry.owner.Kind != "agent" || entry.owner.Agent == nil {
			continue
		}
		if _, ok := seenAgents[entry.owner.Agent.ID]; ok {
			continue
		}
		seenAgents[entry.owner.Agent.ID] = struct{}{}
		agentOrder = append(agentOrder, entry.owner.Agent.ID)
	}
	rank := func(owner ExpertiseGroupOwnerRecord) int {
		if owner.Kind == "mine" {
			return -1
		}
		if owner.Agent == nil {
			return len(agentOrder)
		}
		for i, id := range agentOrder {
			if id == owner.Agent.ID {
				return i
			}
		}
		return len(agentOrder)
	}
	for i := 1; i < len(owned); i++ {
		for j := i; j > 0; j-- {
			left, right := owned[j-1], owned[j]
			if rank(left.owner) < rank(right.owner) ||
				(rank(left.owner) == rank(right.owner) && left.index < right.index) {
				break
			}
			owned[j-1], owned[j] = owned[j], owned[j-1]
		}
	}

	groups := make([]ExpertiseRuleGroupRecord, 0, len(owned))
	for _, entry := range owned {
		domainID := entry.domain.ID
		rules := make([]ExpertiseRuleLessonRecord, 0, len(lessonsByDomain[domainID]))
		for _, lesson := range lessonsByDomain[domainID] {
			counts := sourceCounts[lesson.ID]
			authored := lesson.CreatedByUserID != nil && lesson.OriginRunID == nil
			rules = append(rules, ExpertiseRuleLessonRecord{
				Lesson:               lesson,
				ConversationHitCount: counts.Conversation,
				MaterialHitCount:     counts.Material,
				RejectionHitCount:    counts.Rejection,
				Authored:             authored,
			})
		}
		scopes := make([]ExpertiseRuleScopeRecord, 0, len(bindingsByDomain[domainID]))
		for _, binding := range bindingsByDomain[domainID] {
			switch {
			case binding.projectID != nil:
				scopes = append(scopes, ExpertiseRuleScopeRecord{
					ID: *binding.projectID, Kind: "project", Title: binding.projectName,
				})
			case binding.agentID != nil:
				scopes = append(scopes, ExpertiseRuleScopeRecord{
					ID: *binding.agentID, Kind: "agent", Title: binding.agentTitle,
				})
			case binding.boundWorkspace != nil:
				scopes = append(scopes, ExpertiseRuleScopeRecord{
					ID: *binding.boundWorkspace, Kind: "workspace",
				})
			case binding.boundUserID != nil:
				scopes = append(scopes, ExpertiseRuleScopeRecord{
					ID: *binding.boundUserID, Kind: "user",
				})
			}
		}
		groups = append(groups, ExpertiseRuleGroupRecord{
			Owner:        entry.owner,
			DomainID:     domainID,
			DomainTitle:  entry.domain.Title,
			DomainFilter: entry.domain.DomainFilter,
			OutOfScope:   entry.domain.OutOfScope,
			Rules:        rules,
			Scopes:       scopes,
		})
	}
	return groups, nil
}

type expertiseHitSourceCounts struct {
	Conversation int
	Material     int
	Rejection    int
}

func (s *ExpertiseLessonStore) hitsBySource(
	ctx context.Context,
	lessonIDs []string,
) (map[string]expertiseHitSourceCounts, error) {
	result := make(map[string]expertiseHitSourceCounts, len(lessonIDs))
	if len(lessonIDs) == 0 {
		return result, nil
	}
	lineages, err := s.resolveLessonLineages(ctx, s.db, lessonIDs)
	if err != nil {
		return nil, err
	}
	all := make([]string, 0)
	for _, lineage := range lineages {
		all = append(all, lineage...)
	}
	all = uniqueStrings(all)
	if len(all) == 0 {
		return result, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT h.lesson_id::text,
		        count(*) FILTER (WHERE COALESCE(r.reflection_key, '') NOT LIKE 'acceptance:%'
		                           AND COALESCE(r.reflection_key, '') NOT LIKE 'material:%')::int,
		        count(*) FILTER (WHERE r.reflection_key LIKE 'material:%')::int,
		        count(*) FILTER (WHERE r.reflection_key LIKE 'acceptance:%')::int
		 FROM expertise_hits h
		 INNER JOIN expertise_runs r ON r.id = h.run_id
		 WHERE h.lesson_id::text = ANY($1::text[])
		 GROUP BY h.lesson_id`,
		all,
	)
	if err != nil {
		return nil, fmt.Errorf("knowledge/store: count expertise hit sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	byLesson := make(map[string]expertiseHitSourceCounts, len(all))
	for rows.Next() {
		var lessonID string
		var counts expertiseHitSourceCounts
		if err := rows.Scan(&lessonID, &counts.Conversation, &counts.Material, &counts.Rejection); err != nil {
			return nil, fmt.Errorf("knowledge/store: count expertise hit sources: scan row: %w", err)
		}
		byLesson[lessonID] = counts
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("knowledge/store: count expertise hit sources: iterate rows: %w", err)
	}
	for _, root := range lessonIDs {
		total := expertiseHitSourceCounts{}
		for _, member := range lineages[root] {
			counts := byLesson[member]
			total.Conversation += counts.Conversation
			total.Material += counts.Material
			total.Rejection += counts.Rejection
		}
		result[root] = total
	}
	return result, nil
}

// CountUndistilledRejectionRounds counts rejected rounds in caller scope with
// no distilled run yet (baseline countUndistilledRejectionRounds).
func (s *ExpertiseLessonStore) CountUndistilledRejectionRounds(ctx context.Context) (int, error) {
	const op = "count undistilled rejection rounds"
	if err := s.ready(op, ctx); err != nil {
		return 0, err
	}
	args := []any{s.scope.userID}
	workspaceCondition := "vcr.workspace_id IS NULL"
	if s.scope.workspaceID != "" {
		args = append(args, s.scope.workspaceID)
		workspaceCondition = "vcr.workspace_id = $2"
	}
	query := fmt.Sprintf(
		`SELECT count(DISTINCT vcr.verify_run_id)::int
		 FROM verify_check_results vcr
		 WHERE vcr.user_id = $1
		   AND %s
		   AND vcr.user_decision = 'rejected'
		   AND vcr.verify_run_id IS NOT NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM expertise_runs r
		     WHERE right(r.reflection_key, 36) = vcr.verify_run_id::text
		       AND r.reflection_key LIKE '%%:run:%%'
		   )`,
		workspaceCondition,
	)
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	return count, nil
}
