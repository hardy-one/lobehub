package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
)

// TransferAgentsInput describes one cross-scope agent move. TargetWorkspaceID
// nil or blank means the caller's personal scope. TargetVisibility is applied
// only when landing in a workspace; blank keeps the source visibility.
type TransferAgentsInput struct {
	AgentIDs             []string
	TargetWorkspaceID    *string
	TargetUserID         string
	TargetVisibility     string
	RejectForeignContent bool
}

// TransferAgentResult is one moved agent row and its resolved target slug.
type TransferAgentResult struct {
	AgentID string
	Slug    *string
	Agent   *AgentRecord
}

func (s *AgentStore) loadScopedAgentsForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
	trashed bool,
) (map[string]*AgentRecord, error) {
	b := &queryBuilder{}
	conditions := []string{addInClause(b, "id", ids)}
	conditions = append(conditions, s.scopeConditionsOn(b, "", true, true)...)
	if trashed {
		conditions = append(conditions, "is_deleted = true")
	} else {
		conditions = append(conditions, "is_deleted IS NOT TRUE")
	}
	locked, err := queryStringColumn(ctx, tx, op,
		"SELECT id FROM agents WHERE "+joinAnd(conditions)+" ORDER BY id FOR UPDATE", b.args...)
	if err != nil {
		return nil, err
	}
	if len(locked) != len(ids) {
		return nil, ErrNotFound
	}

	sb := &queryBuilder{}
	rows, err := tx.QueryContext(ctx,
		"SELECT "+agentColumns+" FROM agents WHERE "+addInClause(sb, "id", ids)+" ORDER BY id",
		sb.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	records, err := scanAgentRows(rows, op, ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*AgentRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	return byID, nil
}

// TransferAgents moves agents (and the core cascaded aggregate rows) to the
// target scope in one transaction. Permission checks run in the app layer; the
// store enforces the data guards (pending history jobs, shares, group-owned
// agents, foreign content), resolves target slug collisions and rewrites the
// cascaded rows.
func (s *AgentStore) TransferAgents(
	ctx context.Context,
	input TransferAgentsInput,
) ([]TransferAgentResult, error) {
	const op = "transfer agents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	ids, err := normalizeIDList(op, input.AgentIDs)
	if err != nil {
		return nil, err
	}
	targetUser := strings.TrimSpace(input.TargetUserID)
	if targetUser == "" {
		return nil, invalidInputError(op, "target user id is required")
	}
	targetWorkspace := normalizeWorkspaceID(input.TargetWorkspaceID)
	if input.TargetVisibility != "" &&
		input.TargetVisibility != core.AgentVisibilityPrivate &&
		input.TargetVisibility != core.AgentVisibilityPublic {
		return nil, invalidInputError(op, "target visibility must be private or public")
	}

	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	byID, err := s.loadScopedAgentsForUpdate(ctx, tx, op, ids, false)
	if err != nil {
		return nil, err
	}
	ordered := make([]*AgentRecord, len(ids))
	for index, id := range ids {
		ordered[index] = byID[id]
	}

	if err := s.guardTransferJobs(ctx, tx, op, ids); err != nil {
		return nil, err
	}
	if err := s.guardTransferGroups(ctx, tx, op, ordered); err != nil {
		return nil, err
	}
	if err := s.guardTransferShares(ctx, tx, op, ids); err != nil {
		return nil, err
	}
	if input.RejectForeignContent {
		foreign, err := s.transferHasForeignRows(ctx, tx, op, ids)
		if err != nil {
			return nil, err
		}
		if foreign {
			return nil, &Error{
				Op:        op,
				Kind:      ErrorKindConflict,
				Sentinels: []error{ErrAgentForeignContent},
				cause:     ErrAgentForeignContent,
			}
		}
	}

	slugs, err := resolveTransferSlugs(ctx, tx, op, ordered, ids, targetWorkspace, targetUser)
	if err != nil {
		return nil, err
	}
	configs := make([]any, len(ordered))
	for index, record := range ordered {
		configs[index] = record.AgencyConfig
	}
	if targetWorkspace != "" {
		configs, err = sanitizeAgencyConfigsForWorkspace(
			ctx, tx, targetWorkspace, configs, targetUser,
		)
		if err != nil {
			return nil, err
		}
	}

	workspaceArg := any(nil)
	if targetWorkspace != "" {
		workspaceArg = targetWorkspace
	}
	results := make([]TransferAgentResult, 0, len(ordered))
	for index, record := range ordered {
		visibility := record.Visibility
		if targetWorkspace != "" && input.TargetVisibility != "" {
			visibility = input.TargetVisibility
		}
		agencyArg, encodeErr := encodeJSONValueArg(configs[index])
		if encodeErr != nil {
			return nil, invalidInputError(op, encodeErr.Error())
		}
		updated, updateErr := scanAgent(tx.QueryRowContext(ctx, `
			UPDATE agents
			SET user_id = $1, workspace_id = $2, visibility = $3,
				agency_config = $4::jsonb, pinned = false, session_group_id = NULL,
				slug = $5
			WHERE id = $6
			RETURNING `+agentColumns,
			targetUser, workspaceArg, visibility, agencyArg, nullableStringArg(slugs[record.ID]), record.ID,
		))
		if updateErr != nil {
			return nil, mapDBError(op, ctx, updateErr)
		}
		results = append(results, TransferAgentResult{
			AgentID: updated.ID,
			Slug:    updated.Slug,
			Agent:   updated,
		})
	}

	heldSessionIDs, err := moveTransferSessions(ctx, tx, op, ids, targetUser, workspaceArg)
	if err != nil {
		return nil, err
	}
	topicIDs, err := moveTransferTopics(ctx, tx, op, ids, targetUser, workspaceArg, targetWorkspace, heldSessionIDs)
	if err != nil {
		return nil, err
	}
	if err := moveTransferMessages(ctx, tx, op, ids, topicIDs, targetUser, workspaceArg, heldSessionIDs); err != nil {
		return nil, err
	}
	if err := moveTransferAssociations(ctx, tx, op, ids, topicIDs, targetUser, workspaceArg, targetWorkspace, input.TargetVisibility); err != nil {
		return nil, err
	}
	if err := applyTransferPermissions(ctx, tx, op, ids, s.workspaceID, targetWorkspace, input.TargetVisibility, s.userID); err != nil {
		return nil, err
	}
	if err := s.invalidatePendingOwnershipRequests(ctx, tx, op, ids); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return results, nil
}

func (s *AgentStore) guardTransferJobs(ctx context.Context, tx dbTX, op string, ids []string) error {
	b := &queryBuilder{}
	pending, err := rowExists(ctx, tx, op, `
		SELECT 1 FROM agent_history_job_agents a
		JOIN agent_history_jobs j ON j.id = a.job_id
		WHERE `+addInClause(b, "a.agent_id", ids)+` AND j.status = 'pending'
		LIMIT 1`, b.args...)
	if err != nil {
		return err
	}
	if pending {
		return &Error{
			Op:        op,
			Kind:      ErrorKindConflict,
			Sentinels: []error{ErrAgentTransferInProgress},
			cause:     ErrAgentTransferInProgress,
		}
	}

	cb := &queryBuilder{}
	copySource := "(payload -> 'agents') IS NOT NULL AND EXISTS (" +
		"SELECT 1 FROM jsonb_array_elements(COALESCE(payload -> 'agents', '[]'::jsonb)) AS item " +
		"WHERE item ->> 'sourceAgentId' IN (" + placeholdersFor(cb, ids) + "))"
	pendingCopy, err := rowExists(ctx, tx, op, `
		SELECT 1 FROM agent_history_jobs
		WHERE status = 'pending' AND type = 'copy' AND `+copySource+`
		LIMIT 1`, cb.args...)
	if err != nil {
		return err
	}
	if pendingCopy {
		return &Error{
			Op:        op,
			Kind:      ErrorKindConflict,
			Sentinels: []error{ErrAgentCopyInProgress},
			cause:     ErrAgentCopyInProgress,
		}
	}

	rb := &queryBuilder{}
	remapSource := "(payload -> 'agentIdRemap') IS NOT NULL AND EXISTS (" +
		"SELECT 1 FROM jsonb_array_elements(COALESCE(payload -> 'agentIdRemap', '[]'::jsonb)) AS item " +
		"WHERE item ->> 'sourceAgentId' IN (" + placeholdersFor(rb, ids) + "))"
	pendingRemap, err := rowExists(ctx, tx, op, `
		SELECT 1 FROM agent_history_jobs
		WHERE status = 'pending' AND type = 'transfer' AND `+remapSource+`
		LIMIT 1`, rb.args...)
	if err != nil {
		return err
	}
	if pendingRemap {
		return &Error{
			Op:        op,
			Kind:      ErrorKindConflict,
			Sentinels: []error{ErrAgentTransferInProgress},
			cause:     ErrAgentTransferInProgress,
		}
	}
	return nil
}

func placeholdersFor(b *queryBuilder, values []string) string {
	placeholders := make([]string, len(values))
	for index, value := range values {
		placeholders[index] = b.add(value)
	}
	return strings.Join(placeholders, ", ")
}

func (s *AgentStore) guardTransferGroups(
	ctx context.Context,
	tx dbTX,
	op string,
	agents []*AgentRecord,
) error {
	agentByID := make(map[string]*AgentRecord, len(agents))
	for _, record := range agents {
		agentByID[record.ID] = record
	}
	ids := make([]string, 0, len(agents))
	for _, record := range agents {
		ids = append(ids, record.ID)
	}
	b := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT agent_id, role FROM chat_groups_agents
		WHERE `+addInClause(b, "agent_id", ids), b.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer rows.Close()
	for rows.Next() {
		var agentID string
		var role sql.NullString
		if err := rows.Scan(&agentID, &role); err != nil {
			return mapDBError(op, ctx, err)
		}
		record := agentByID[agentID]
		slug := ""
		if record != nil && record.Slug != nil {
			slug = *record.Slug
		}
		if record != nil && core.IsOwnedGroupMembership(role.String, record.Virtual, slug) {
			return &Error{
				Op:        op,
				Kind:      ErrorKindConflict,
				Sentinels: []error{ErrAgentOwnedGroup},
				cause:     ErrAgentOwnedGroup,
			}
		}
	}
	if err := rows.Err(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *AgentStore) guardTransferShares(ctx context.Context, tx dbTX, op string, ids []string) error {
	b := &queryBuilder{}
	shared, err := rowExists(ctx, tx, op,
		"SELECT 1 FROM agent_shares WHERE "+addInClause(b, "agent_id", ids)+" LIMIT 1", b.args...)
	if err != nil {
		return err
	}
	if shared {
		return &Error{
			Op:        op,
			Kind:      ErrorKindConflict,
			Sentinels: []error{ErrAgentSharedTransfer},
			cause:     ErrAgentSharedTransfer,
		}
	}
	return nil
}

func (s *AgentStore) transferHasForeignRows(ctx context.Context, tx dbTX, op string, ids []string) (bool, error) {
	b := &queryBuilder{}
	sessionRows := `
		SELECT 1 FROM agents_to_sessions ats
		JOIN sessions s ON s.id = ats.session_id
		WHERE ` + addInClause(b, "ats.agent_id", ids) + ` AND s.user_id <> ` + b.add(s.userID) + `
		LIMIT 1`
	if foreign, err := rowExists(ctx, tx, op, sessionRows, b.args...); err != nil || foreign {
		return foreign, err
	}

	tb := &queryBuilder{}
	topicRows := "SELECT 1 FROM topics WHERE " + addInClause(tb, "agent_id", ids) +
		" AND user_id <> " + tb.add(s.userID) + " LIMIT 1"
	if foreign, err := rowExists(ctx, tx, op, topicRows, tb.args...); err != nil || foreign {
		return foreign, err
	}

	cb := &queryBuilder{}
	commentRows := `
		SELECT 1 FROM topic_comments tc
		JOIN topics t ON t.id = tc.topic_id
		WHERE ` + addInClause(cb, "t.agent_id", ids) +
		` AND (tc.author_user_id IS NULL OR tc.author_user_id <> ` + cb.add(s.userID) + `)
		LIMIT 1`
	if foreign, err := rowExists(ctx, tx, op, commentRows, cb.args...); err != nil || foreign {
		return foreign, err
	}

	mt := &queryBuilder{}
	messageRows := `
		SELECT 1 FROM messages
		WHERE topic_id IN (SELECT id FROM topics WHERE ` + addInClause(mt, "agent_id", ids) + `)
			AND user_id <> ` + mt.add(s.userID) + ` LIMIT 1`
	if foreign, err := rowExists(ctx, tx, op, messageRows, mt.args...); err != nil || foreign {
		return foreign, err
	}

	ma := &queryBuilder{}
	messageAgentRows := "SELECT 1 FROM messages WHERE " + addInClause(ma, "agent_id", ids) +
		" AND user_id <> " + ma.add(s.userID) + " LIMIT 1"
	if foreign, err := rowExists(ctx, tx, op, messageAgentRows, ma.args...); err != nil || foreign {
		return foreign, err
	}

	th := &queryBuilder{}
	threadRows := "SELECT 1 FROM threads WHERE " + addInClause(th, "agent_id", ids) +
		" AND user_id <> " + th.add(s.userID) + " LIMIT 1"
	if foreign, err := rowExists(ctx, tx, op, threadRows, th.args...); err != nil || foreign {
		return foreign, err
	}

	ta := &queryBuilder{}
	taskRows := "SELECT 1 FROM tasks WHERE (" +
		addInClause(ta, "assignee_agent_id", ids) + " OR " +
		addInClause(ta, "created_by_agent_id", ids) + ") AND created_by_user_id <> " +
		ta.add(s.userID) + " LIMIT 1"
	return rowExists(ctx, tx, op, taskRows, ta.args...)
}

func resolveTransferSlugs(
	ctx context.Context,
	tx dbTX,
	op string,
	agents []*AgentRecord,
	ids []string,
	targetWorkspace string,
	targetUser string,
) (map[string]*string, error) {
	result := make(map[string]*string, len(agents))
	bases := make([]string, 0, len(agents))
	seenBases := make(map[string]struct{}, len(agents))
	for _, record := range agents {
		if record.Slug == nil {
			result[record.ID] = nil
			continue
		}
		if _, exists := seenBases[*record.Slug]; !exists {
			seenBases[*record.Slug] = struct{}{}
			bases = append(bases, *record.Slug)
		}
	}
	if len(bases) == 0 {
		return result, nil
	}

	b := &queryBuilder{}
	conditions := make([]string, 0, 4)
	if targetWorkspace != "" {
		conditions = append(conditions, "workspace_id = "+b.add(targetWorkspace))
	} else {
		conditions = append(conditions, "user_id = "+b.add(targetUser), "workspace_id IS NULL")
	}
	conditions = append(conditions, "NOT ("+addInClause(b, "id", ids)+")")
	slugConditions := make([]string, 0, len(bases))
	for _, base := range bases {
		arg := b.add(base)
		slugConditions = append(slugConditions,
			"(slug = "+arg+" OR starts_with(slug, "+arg+" || '-'))")
	}
	conditions = append(conditions, "("+strings.Join(slugConditions, " OR ")+")")

	takenList, err := queryStringColumn(ctx, tx, op,
		"SELECT slug FROM agents WHERE "+joinAnd(conditions), b.args...)
	if err != nil {
		return nil, err
	}
	taken := make(map[string]struct{}, len(takenList))
	for _, slug := range takenList {
		taken[slug] = struct{}{}
	}

	for _, record := range agents {
		if record.Slug == nil {
			continue
		}
		base := *record.Slug
		candidate := base
		if _, exists := taken[candidate]; exists {
			found := false
			for suffix := 1; suffix < 100; suffix++ {
				option := slugWithSuffix(base, suffix)
				if _, takenOption := taken[option]; !takenOption {
					candidate = option
					found = true
					break
				}
			}
			if !found {
				return nil, &Error{
					Op:        op,
					Kind:      ErrorKindConflict,
					Sentinels: []error{ErrConflict, ErrAgentSlugConflict},
					cause:     ErrAgentSlugConflict,
				}
			}
		}
		taken[candidate] = struct{}{}
		value := candidate
		result[record.ID] = &value
	}
	return result, nil
}

func slugWithSuffix(base string, suffix int) string {
	suffixText := fmt.Sprintf("-%d", suffix)
	runes := []rune(base)
	maxBase := core.MaxAgentSlugLength - len([]rune(suffixText))
	if len(runes) > maxBase {
		runes = runes[:maxBase]
	}
	trimmed := strings.TrimRight(string(runes), "-")
	if trimmed == "" {
		trimmed = "agent"
	}
	return trimmed + suffixText
}

func moveTransferSessions(
	ctx context.Context,
	tx dbTX,
	op string,
	ids []string,
	targetUser string,
	workspaceArg any,
) ([]string, error) {
	b := &queryBuilder{}
	linked, err := queryStringColumn(ctx, tx, op,
		"SELECT DISTINCT session_id FROM agents_to_sessions WHERE "+addInClause(b, "agent_id", ids),
		b.args...)
	if err != nil {
		return nil, err
	}
	if len(linked) == 0 {
		return nil, nil
	}

	hb := &queryBuilder{}
	condition := `
		SELECT DISTINCT ats.session_id
		FROM agents_to_sessions ats
		WHERE ` + addInClause(hb, "ats.session_id", linked) + `
			AND ` + addInClause(hb, "ats.agent_id", ids) + `
			AND (
				EXISTS (
					SELECT 1 FROM topics t
					WHERE t.session_id = ats.session_id
						AND (t.agent_id IS NULL OR ` + notInCondition(hb, "t.agent_id", ids) + `)
				)
				OR EXISTS (
					SELECT 1 FROM messages m
					LEFT JOIN topics mt ON mt.id = m.topic_id
					WHERE m.session_id = ats.session_id
						AND (m.agent_id IS NULL OR ` + notInCondition(hb, "m.agent_id", ids) + `)
						AND (mt.id IS NULL OR mt.agent_id IS NULL OR ` + notInCondition(hb, "mt.agent_id", ids) + `)
				)
			)`
	held, err := queryStringColumn(ctx, tx, op, condition, hb.args...)
	if err != nil {
		return nil, err
	}
	heldSet := make(map[string]struct{}, len(held))
	for _, id := range held {
		heldSet[id] = struct{}{}
	}
	moved := make([]string, 0, len(linked))
	for _, id := range linked {
		if _, isHeld := heldSet[id]; !isHeld {
			moved = append(moved, id)
		}
	}

	if len(held) > 0 {
		db := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM agents_to_sessions
			WHERE `+addInClause(db, "agent_id", ids)+` AND `+addInClause(db, "session_id", held),
			db.args...); err != nil {
			return nil, err
		}
	}
	if len(moved) > 0 {
		ub := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE sessions SET user_id = `+ub.add(targetUser)+`, workspace_id = `+ub.add(workspaceArg)+`,
				group_id = NULL
			WHERE `+addInClause(ub, "id", moved), ub.args...); err != nil {
			return nil, err
		}
		jb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE agents_to_sessions SET user_id = `+jb.add(targetUser)+`, workspace_id = `+jb.add(workspaceArg)+`
			WHERE `+addInClause(jb, "agent_id", ids)+` AND `+addInClause(jb, "session_id", moved),
			jb.args...); err != nil {
			return nil, err
		}
	}
	return held, nil
}

func notInCondition(b *queryBuilder, column string, values []string) string {
	placeholders := make([]string, len(values))
	for index, value := range values {
		placeholders[index] = b.add(value)
	}
	return column + " NOT IN (" + strings.Join(placeholders, ", ") + ")"
}

func moveTransferTopics(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
	targetUser string,
	workspaceArg any,
	targetWorkspace string,
	heldSessionIDs []string,
) ([]string, error) {
	oldBuilder := &queryBuilder{}
	oldTopics, err := queryAgentTopicFtsSnapshotsTx(ctx, tx, `
		SELECT id, agent_id, content, description, group_id, session_id, status,
		       title, user_id, workspace_id
		FROM topics
		WHERE `+addInClause(oldBuilder, "agent_id", ids)+`
		FOR UPDATE`, oldBuilder.args...)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	topicIDs, err := queryStringColumn(ctx, tx, op, `
		UPDATE topics SET user_id = `+b.add(targetUser)+`, workspace_id = `+b.add(workspaceArg)+`
		WHERE `+addInClause(b, "agent_id", ids)+`
		RETURNING id`, b.args...)
	if err != nil {
		return nil, err
	}
	if len(topicIDs) == 0 {
		return nil, nil
	}
	if len(heldSessionIDs) > 0 {
		hb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE topics SET session_id = NULL
			WHERE `+addInClause(hb, "id", topicIDs)+` AND `+addInClause(hb, "session_id", heldSessionIDs),
			hb.args...); err != nil {
			return nil, err
		}
	}
	heldSessions := make(map[string]struct{}, len(heldSessionIDs))
	for _, sessionID := range heldSessionIDs {
		heldSessions[sessionID] = struct{}{}
	}
	targetWorkspacePtr := workspacePtr(targetWorkspace)
	items := make([]ftsoutbox.Item, 0, len(topicIDs))
	for _, topicID := range topicIDs {
		old, ok := oldTopics[topicID]
		if !ok {
			continue
		}
		next := old
		next.UserID = targetUser
		next.WorkspaceID = targetWorkspacePtr
		if old.SessionID != nil {
			if _, held := heldSessions[*old.SessionID]; held {
				next.SessionID = nil
			}
		}
		if item, ok := ftsoutbox.TopicUpdateItem(topicID, old, next); ok {
			items = append(items, item)
		}
	}
	if err := enqueueAgentFtsItemsTx(ctx, tx, items); err != nil {
		return nil, err
	}
	if targetWorkspace != "" {
		cb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE topic_comments SET workspace_id = `+cb.add(targetWorkspace)+`
			WHERE `+addInClause(cb, "topic_id", topicIDs), cb.args...); err != nil {
			return nil, err
		}
		mb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE topic_comment_mentions SET workspace_id = `+mb.add(targetWorkspace)+`
			WHERE comment_id IN (SELECT id FROM topic_comments WHERE `+addInClause(mb, "topic_id", topicIDs)+`)`,
			mb.args...); err != nil {
			return nil, err
		}
		return topicIDs, nil
	}
	db := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM topic_comments WHERE `+addInClause(db, "topic_id", topicIDs), db.args...); err != nil {
		return nil, err
	}
	return topicIDs, nil
}

func moveTransferMessages(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	topicIDs []string,
	targetUser string,
	workspaceArg any,
	heldSessionIDs []string,
) error {
	if len(topicIDs) == 0 && len(agentIDs) == 0 {
		return nil
	}
	anchor := func(b *queryBuilder, prefix string) string {
		arms := make([]string, 0, 2)
		if len(topicIDs) > 0 {
			arms = append(arms, addInClause(b, prefix+"topic_id", topicIDs))
		}
		arms = append(arms, "("+prefix+"topic_id IS NULL AND "+addInClause(b, prefix+"agent_id", agentIDs)+")")
		return "(" + strings.Join(arms, " OR ") + ")"
	}
	detachSet := func(b *queryBuilder) string {
		if len(heldSessionIDs) == 0 {
			return ""
		}
		return ", session_id = CASE WHEN " + addInClause(b, "session_id", heldSessionIDs) +
			" THEN NULL ELSE session_id END"
	}

	oldBuilder := &queryBuilder{}
	oldMessages, err := queryAgentMessageFtsSnapshotsTx(ctx, tx, `
		SELECT id, role, content, summary, agent_id, group_id, session_id, thread_id,
		       topic_id, user_id, workspace_id
		FROM messages
		WHERE `+anchor(oldBuilder, "")+`
		FOR UPDATE`, oldBuilder.args...)
	if err != nil {
		return err
	}

	mb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE messages SET user_id = `+mb.add(targetUser)+`, workspace_id = `+mb.add(workspaceArg)+detachSet(mb)+`
		WHERE `+anchor(mb, ""), mb.args...); err != nil {
		return err
	}
	heldSessions := make(map[string]struct{}, len(heldSessionIDs))
	for _, sessionID := range heldSessionIDs {
		heldSessions[sessionID] = struct{}{}
	}
	targetWorkspacePtr := anyWorkspacePtr(workspaceArg)
	items := make([]ftsoutbox.Item, 0, len(oldMessages))
	for messageID, old := range oldMessages {
		next := old
		next.UserID = targetUser
		next.WorkspaceID = targetWorkspacePtr
		if old.SessionID != nil {
			if _, held := heldSessions[*old.SessionID]; held {
				next.SessionID = nil
			}
		}
		if item, ok := ftsoutbox.MessageUpdateItem(messageID, old, next); ok {
			items = append(items, item)
		}
	}
	if err := enqueueAgentFtsItemsTx(ctx, tx, items); err != nil {
		return err
	}

	for _, table := range []string{"message_plugins", "message_translates", "message_tts"} {
		cb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE `+table+` c SET user_id = `+cb.add(targetUser)+`, workspace_id = `+cb.add(workspaceArg)+`
			FROM messages m WHERE c.id = m.id AND `+anchor(cb, "m."), cb.args...); err != nil {
			return err
		}
	}
	for _, table := range []string{"messages_files", "message_queries", "message_chunks"} {
		cb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE `+table+` c SET user_id = `+cb.add(targetUser)+`, workspace_id = `+cb.add(workspaceArg)+`
			FROM messages m WHERE c.message_id = m.id AND `+anchor(cb, "m."), cb.args...); err != nil {
			return err
		}
	}
	qc := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE message_query_chunks c SET user_id = `+qc.add(targetUser)+`, workspace_id = `+qc.add(workspaceArg)+`
		FROM message_queries q JOIN messages m ON m.id = q.message_id
		WHERE c.query_id = q.id AND `+anchor(qc, "m."), qc.args...); err != nil {
		return err
	}
	if len(topicIDs) > 0 {
		gb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE message_groups SET user_id = `+gb.add(targetUser)+`, workspace_id = `+gb.add(workspaceArg)+`
			WHERE `+addInClause(gb, "topic_id", topicIDs), gb.args...); err != nil {
			return err
		}
	}
	return nil
}

func moveTransferAssociations(
	ctx context.Context,
	tx dbTX,
	op string,
	agentIDs []string,
	topicIDs []string,
	targetUser string,
	workspaceArg any,
	targetWorkspace string,
	targetVisibility string,
) error {
	updateOwned := func(table string) error {
		b := &queryBuilder{}
		return execMapped(ctx, tx, op, `
			UPDATE `+table+` SET user_id = `+b.add(targetUser)+`, workspace_id = `+b.add(workspaceArg)+`
			WHERE `+addInClause(b, "agent_id", agentIDs), b.args...)
	}
	for _, table := range []string{
		"threads", "agents_files", "agents_knowledge_bases",
		"agent_bot_providers", "agent_cron_jobs",
	} {
		if table == "threads" {
			b := &queryBuilder{}
			err := execMapped(ctx, tx, op, `
				UPDATE threads SET user_id = `+b.add(targetUser)+`, workspace_id = `+b.add(workspaceArg)+`
				WHERE `+addInClause(b, "agent_id", agentIDs)+`
					AND NOT EXISTS (
						SELECT 1 FROM topics t
						WHERE t.id = threads.topic_id
							AND t.group_id IS NULL
							AND (t.agent_id IS NULL OR `+notInCondition(b, "t.agent_id", agentIDs)+`)
					)`, b.args...)
			if err != nil {
				return err
			}
			continue
		}
		if err := updateOwned(table); err != nil {
			return err
		}
	}
	bb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE briefs SET user_id = `+bb.add(targetUser)+`, workspace_id = `+bb.add(workspaceArg)+`
		WHERE `+addInClause(bb, "agent_id", agentIDs), bb.args...); err != nil {
		return err
	}

	label := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM agent_label_assignments WHERE `+addInClause(label, "agent_id", agentIDs),
		label.args...); err != nil {
		return err
	}
	group := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM chat_groups_agents WHERE `+addInClause(group, "agent_id", agentIDs),
		group.args...); err != nil {
		return err
	}

	if err := moveTransferTasks(ctx, tx, op, agentIDs, targetUser, workspaceArg, targetWorkspace, targetVisibility); err != nil {
		return err
	}

	if len(topicIDs) > 0 {
		td := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM topic_documents WHERE `+addInClause(td, "topic_id", topicIDs),
			td.args...); err != nil {
			return err
		}
	}
	return nil
}

func moveTransferTasks(
	ctx context.Context,
	tx dbTX,
	op string,
	agentIDs []string,
	targetUser string,
	workspaceArg any,
	targetWorkspace string,
	targetVisibility string,
) error {
	tb := &queryBuilder{}
	taskIDs, err := queryStringColumn(ctx, tx, op, `
		SELECT id FROM tasks
		WHERE `+addInClause(tb, "assignee_agent_id", agentIDs)+` OR `+addInClause(tb, "created_by_agent_id", agentIDs)+`
		ORDER BY seq, created_at, id
		FOR UPDATE`, tb.args...)
	if err != nil {
		return err
	}
	if len(taskIDs) == 0 {
		return nil
	}

	sb := &queryBuilder{}
	var query string
	var args []any
	if targetWorkspace != "" {
		query = "SELECT COALESCE(MAX(seq), 0) FROM tasks WHERE workspace_id = " + sb.add(targetWorkspace)
	} else {
		query = "SELECT COALESCE(MAX(seq), 0) FROM tasks WHERE created_by_user_id = " +
			sb.add(targetUser) + " AND workspace_id IS NULL"
	}
	args = sb.args
	var maxSeq int
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&maxSeq); err != nil {
		return mapDBError(op, ctx, err)
	}
	baseSeq := maxSeq + 1
	applyVisibility := targetWorkspace != "" && targetVisibility != ""
	for index, taskID := range taskIDs {
		seq := baseSeq + index
		identifier := fmt.Sprintf("%s-%d", core.DefaultTaskIdentifierPrefix, seq)
		ub := &queryBuilder{}
		sets := []string{
			"created_by_user_id = " + ub.add(targetUser),
			"workspace_id = " + ub.add(workspaceArg),
			"identifier = " + ub.add(identifier),
			"seq = " + ub.add(seq),
		}
		if applyVisibility {
			sets = append(sets, "visibility = "+ub.add(targetVisibility))
		}
		if err := execMapped(ctx, tx, op, `
			UPDATE tasks SET `+strings.Join(sets, ", ")+` WHERE `+addInClause(ub, "id", []string{taskID}),
			ub.args...); err != nil {
			return err
		}
	}

	updateChildren := func(table string, withVisibility bool) error {
		cb := &queryBuilder{}
		sets := []string{
			"user_id = " + cb.add(targetUser),
			"workspace_id = " + cb.add(workspaceArg),
		}
		if withVisibility && applyVisibility {
			sets = append(sets, "visibility = "+cb.add(targetVisibility))
		}
		return execMapped(ctx, tx, op, `
			UPDATE `+table+` SET `+strings.Join(sets, ", ")+`
			WHERE `+addInClause(cb, "task_id", taskIDs), cb.args...)
	}
	for _, table := range []string{"task_dependencies", "task_topics", "task_comments", "task_activities"} {
		if err := updateChildren(table, true); err != nil {
			return err
		}
	}
	if err := updateChildren("task_label_links", false); err != nil {
		return err
	}
	bd := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM task_documents WHERE `+addInClause(bd, "task_id", taskIDs), bd.args...); err != nil {
		return err
	}
	br := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE briefs SET user_id = `+br.add(targetUser)+`, workspace_id = `+br.add(workspaceArg)+`
		WHERE `+addInClause(br, "task_id", taskIDs), br.args...); err != nil {
		return err
	}
	return nil
}

func applyTransferPermissions(
	ctx context.Context,
	tx dbTX,
	op string,
	agentIDs []string,
	sourceWorkspace string,
	targetWorkspace string,
	targetVisibility string,
	actorUserID string,
) error {
	if sourceWorkspace != "" {
		b := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM resource_permissions
			WHERE resource_type = 'agent'
				AND workspace_id = `+b.add(sourceWorkspace)+`
				AND `+addInClause(b, "resource_id", agentIDs), b.args...); err != nil {
			return err
		}
	}
	if targetWorkspace == "" || targetVisibility != core.AgentVisibilityPublic {
		return nil
	}
	cleanup := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM resource_permissions
		WHERE resource_type = 'agent' AND workspace_id = `+cleanup.add(targetWorkspace)+`
			AND `+addInClause(cleanup, "resource_id", agentIDs), cleanup.args...); err != nil {
		return err
	}
	for _, agentID := range agentIDs {
		ib := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			INSERT INTO resource_permissions
				(workspace_id, resource_type, resource_id, access_level, created_by)
			VALUES (`+ib.add(targetWorkspace)+`, 'agent', `+ib.add(agentID)+`, 'edit', `+ib.add(actorUserID)+`)`,
			ib.args...); err != nil {
			return err
		}
	}
	return nil
}
