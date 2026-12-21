package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
)

const messageTrashTitleLength = 120

// TrashItemRecord mirrors one public.trash_items row.
type TrashItemRecord struct {
	ID              string
	ResourceType    string
	ResourceID      string
	Title           *string
	Meta            map[string]any
	RootID          *string
	UserID          string
	WorkspaceID     *string
	DeletedByUserID *string
	DeletedAt       time.Time
	ExpiresAt       time.Time
	CreatedAt       time.Time
	ProjectID       *string
}

func scanTrashItem(row rowScanner) (*TrashItemRecord, error) {
	var (
		record          TrashItemRecord
		title           sql.NullString
		metaRaw         []byte
		rootID          sql.NullString
		workspaceID     sql.NullString
		deletedByUserID sql.NullString
		projectID       sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&record.ResourceType,
		&record.ResourceID,
		&title,
		&metaRaw,
		&rootID,
		&record.UserID,
		&workspaceID,
		&deletedByUserID,
		&record.DeletedAt,
		&record.ExpiresAt,
		&record.CreatedAt,
		&projectID,
	); err != nil {
		return nil, err
	}
	record.Title = nullableString(title)
	record.RootID = nullableString(rootID)
	record.WorkspaceID = nullableString(workspaceID)
	record.DeletedByUserID = nullableString(deletedByUserID)
	record.ProjectID = nullableString(projectID)
	if len(metaRaw) > 0 {
		var value any
		if err := json.Unmarshal(metaRaw, &value); err != nil {
			return nil, err
		}
		if object, ok := value.(map[string]any); ok {
			record.Meta = object
		}
	}
	return &record, nil
}

const trashItemColumns = `id::text, resource_type, resource_id, title, meta,
	root_id::text, user_id, workspace_id, deleted_by_user_id, deleted_at,
	expires_at, created_at, project_id`

// ListTrashRoots returns registry roots in the caller's scope, newest first.
func (s *AgentStore) ListTrashRoots(ctx context.Context, resourceType string) ([]*TrashItemRecord, error) {
	const op = "list trash roots"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{"root_id IS NULL"}
	conditions = append(conditions, s.trashRootScopeConditions(b, "")...)
	if resourceType != "" {
		conditions = append(conditions, "resource_type = "+b.add(resourceType))
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+trashItemColumns+` FROM trash_items
		WHERE `+joinAnd(conditions)+`
		ORDER BY deleted_at DESC, id ASC`, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*TrashItemRecord, 0)
	for rows.Next() {
		item, err := scanTrashItem(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// TrashRootDeletedBy maps each requested agent id to the member who moved it
// into the caller's recycle bin (trash_items.deleted_by_user_id, falling back
// to the root owner). Agents without a root row are absent from the map.
func (s *AgentStore) TrashRootDeletedBy(
	ctx context.Context,
	agentIDs []string,
) (map[string]string, error) {
	const op = "read trash root deletion attribution"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	ids, err := normalizeIDList(op, agentIDs)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"resource_type = 'agent'",
		"root_id IS NULL",
		addInClause(b, "resource_id", ids),
	}
	conditions = append(conditions, s.trashRootScopeConditions(b, "")...)
	rows, err := s.db.QueryContext(ctx, `
		SELECT resource_id, COALESCE(deleted_by_user_id, user_id)
		FROM trash_items WHERE `+joinAnd(conditions), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	deletedBy := make(map[string]string, len(ids))
	for rows.Next() {
		var resourceID, deleter string
		if scanErr := rows.Scan(&resourceID, &deleter); scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		deletedBy[resourceID] = deleter
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return deletedBy, nil
}

type trashTopicRow struct {
	ID        string
	AgentID   *string
	Title     *string
	ProjectID *string
	Status    *string
	Metadata  map[string]any
}

type trashMessageRow struct {
	ID      string
	AgentID *string
	Role    string
	Content *string
}

func truncateTrashMessageTitle(content *string) *string {
	if content == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*content)
	if trimmed == "" {
		return nil
	}
	runes := []rune(trimmed)
	if len(runes) > messageTrashTitleLength {
		runes = runes[:messageTrashTitleLength]
	}
	title := string(runes)
	return &title
}

// TrashAgents moves agents into the recycle bin: stamps the agent rows, their
// topics and topicless messages and registers each agent root plus its
// cascaded children in trash_items, all in one transaction (baseline
// TrashService.trashAgent).
func (s *AgentStore) TrashAgents(ctx context.Context, agentIDs []string) ([]*AgentRecord, error) {
	const op = "trash agents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	ids, err := normalizeIDList(op, agentIDs)
	if err != nil {
		return nil, err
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
	now := s.now()
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}

	ub := &queryBuilder{}
	nowArg := ub.add(now)
	if err := execMapped(ctx, tx, op, `
		UPDATE agents SET deleted_at = `+nowArg+`, is_deleted = true, updated_at = `+nowArg+`
		WHERE `+addInClause(ub, "id", ids), ub.args...); err != nil {
		return nil, err
	}
	if err := s.invalidatePendingOwnershipRequests(ctx, tx, op, ids); err != nil {
		return nil, err
	}

	tb := &queryBuilder{}
	topicNow := tb.add(now)
	topicConditions := append([]string{
		addInClause(tb, "agent_id", ids),
		"is_deleted IS NOT TRUE",
		"sender_id IS NULL",
	}, s.scopeConditionsOn(tb, "", true, true)...)
	topicRows, err := tx.QueryContext(ctx, `
		UPDATE topics SET deleted_at = `+topicNow+`, is_deleted = true, updated_at = `+topicNow+`
		WHERE `+joinAnd(topicConditions)+`
		RETURNING id, agent_id, title, project_id, status, metadata`, tb.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	topicsByAgent := make(map[string][]trashTopicRow)
	allTopics := make([]trashTopicRow, 0)
	for topicRows.Next() {
		var row trashTopicRow
		var agentID, title, projectID, status sql.NullString
		var metadataRaw []byte
		if err := topicRows.Scan(&row.ID, &agentID, &title, &projectID, &status, &metadataRaw); err != nil {
			topicRows.Close()
			return nil, mapDBError(op, ctx, err)
		}
		row.AgentID = nullableString(agentID)
		row.Title = nullableString(title)
		row.ProjectID = nullableString(projectID)
		row.Status = nullableString(status)
		metadata, decodeErr := decodeJSONObject(metadataRaw)
		if decodeErr != nil {
			topicRows.Close()
			return nil, mapDBError(op, ctx, decodeErr)
		}
		row.Metadata = metadata
		allTopics = append(allTopics, row)
		if row.AgentID != nil {
			topicsByAgent[*row.AgentID] = append(topicsByAgent[*row.AgentID], row)
		}
	}
	if err := topicRows.Err(); err != nil {
		topicRows.Close()
		return nil, mapDBError(op, ctx, err)
	}
	topicRows.Close()
	if err := s.recordTrashedWorktreeCleanupsTx(ctx, tx, op, allTopics, now); err != nil {
		return nil, err
	}
	if err := s.deleteAgentInboundWebhooksTx(ctx, tx, op, ids); err != nil {
		return nil, err
	}

	mb := &queryBuilder{}
	messageNow := mb.add(now)
	messageConditions := append([]string{
		"topic_id IS NULL",
		addInClause(mb, "agent_id", ids),
		"is_deleted IS NOT TRUE",
	}, s.scopeConditionsOn(mb, "", true, false)...)
	messageRows, err := tx.QueryContext(ctx, `
		UPDATE messages SET deleted_at = `+messageNow+`, is_deleted = true, updated_at = `+messageNow+`
		WHERE `+joinAnd(messageConditions)+`
		RETURNING id, agent_id, role, content`, mb.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	messagesByAgent := make(map[string][]trashMessageRow)
	for messageRows.Next() {
		var row trashMessageRow
		var agentID, content sql.NullString
		if err := messageRows.Scan(&row.ID, &agentID, &row.Role, &content); err != nil {
			messageRows.Close()
			return nil, mapDBError(op, ctx, err)
		}
		row.AgentID = nullableString(agentID)
		row.Content = nullableString(content)
		if row.AgentID != nil {
			messagesByAgent[*row.AgentID] = append(messagesByAgent[*row.AgentID], row)
		}
	}
	if err := messageRows.Err(); err != nil {
		messageRows.Close()
		return nil, mapDBError(op, ctx, err)
	}
	messageRows.Close()

	expiresAt := core.TrashExpiresAt(now)
	for _, record := range ordered {
		topics := topicsByAgent[record.ID]
		messages := messagesByAgent[record.ID]
		meta := map[string]any{
			"avatar":          record.Avatar,
			"backgroundColor": record.BackgroundColor,
			"childCount":      len(topics) + len(messages),
		}
		if s.workspaceID != "" {
			meta["private"] = record.Visibility == core.AgentVisibilityPrivate ||
				record.Visibility == core.AgentVisibilityOwner
		}
		metaArg, err := encodeJSONValueArg(meta)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		title := core.AgentTrashTitle(record.Name, record.Title)
		var rootID string
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO trash_items
				(resource_type, resource_id, title, meta, user_id, workspace_id, deleted_by_user_id, deleted_at, expires_at)
			VALUES ('agent', $1, $2, $3::jsonb, $4, $5, $4, $6, $7)
			ON CONFLICT (resource_type, resource_id) DO UPDATE SET
				deleted_at = EXCLUDED.deleted_at,
				deleted_by_user_id = EXCLUDED.deleted_by_user_id,
				expires_at = EXCLUDED.expires_at,
				meta = EXCLUDED.meta,
				root_id = NULL,
				title = EXCLUDED.title
			RETURNING id::text`,
			record.ID, nullableStringArg(title), metaArg, s.userID, workspaceArg, now, expiresAt,
		).Scan(&rootID); err != nil {
			return nil, mapDBError(op, ctx, err)
		}

		for _, topic := range topics {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO trash_items
					(resource_type, resource_id, title, meta, root_id, user_id, workspace_id,
					 deleted_by_user_id, deleted_at, expires_at, project_id)
				VALUES ('topic', $1, $2, NULL, $3::uuid, $4, $5, $4, $6, $7, $8)
				ON CONFLICT (resource_type, resource_id) DO NOTHING`,
				topic.ID, nullableStringArg(topic.Title), rootID, s.userID, workspaceArg,
				now, expiresAt, nullableStringArg(topic.ProjectID),
			); err != nil {
				return nil, mapDBError(op, ctx, err)
			}
		}
		for _, message := range messages {
			messageMeta, err := encodeJSONValueArg(map[string]any{"role": message.Role})
			if err != nil {
				return nil, invalidInputError(op, err.Error())
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO trash_items
					(resource_type, resource_id, title, meta, root_id, user_id, workspace_id,
					 deleted_by_user_id, deleted_at, expires_at)
				VALUES ('message', $1, $2, $3::jsonb, $4::uuid, $5, $6, $5, $7, $8)
				ON CONFLICT (resource_type, resource_id) DO NOTHING`,
				message.ID, nullableStringArg(truncateTrashMessageTitle(message.Content)),
				messageMeta, rootID, s.userID, workspaceArg, now, expiresAt,
			); err != nil {
				return nil, mapDBError(op, ctx, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	for _, record := range ordered {
		deletedAt := now
		isDeleted := true
		record.DeletedAt = &deletedAt
		record.IsDeleted = &isDeleted
		record.UpdatedAt = now
	}
	return ordered, nil
}

// GetTrashedByIDs returns the requested trashed agents visible to the caller,
// in request order, or ErrNotFound when any requested id is missing.
func (s *AgentStore) GetTrashedByIDs(ctx context.Context, agentIDs []string) ([]*AgentRecord, error) {
	const op = "get trashed agents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	ids, err := normalizeIDList(op, agentIDs)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := append([]string{
		addInClause(b, "id", ids),
		"is_deleted = true",
	}, s.scopeConditionsOn(b, "", true, true)...)
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+agentColumns+" FROM agents WHERE "+joinAnd(conditions), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	records, err := scanAgentRows(rows, op, ctx)
	if err != nil {
		return nil, err
	}
	if len(records) != len(ids) {
		return nil, ErrNotFound
	}
	byID := make(map[string]*AgentRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	ordered := make([]*AgentRecord, len(ids))
	for index, id := range ids {
		ordered[index] = byID[id]
	}
	return ordered, nil
}

// RestoreAgents clears the recycle-bin stamps on the requested agents and on
// the topics and topicless messages registered as children of their roots.
func (s *AgentStore) RestoreAgents(ctx context.Context, agentIDs []string) ([]*AgentRecord, error) {
	const op = "restore agents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	ids, err := normalizeIDList(op, agentIDs)
	if err != nil {
		return nil, err
	}
	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	byID, err := s.loadScopedAgentsForUpdate(ctx, tx, op, ids, true)
	if err != nil {
		return nil, err
	}
	ordered := make([]*AgentRecord, len(ids))
	for index, id := range ids {
		ordered[index] = byID[id]
	}
	now := s.now()

	rb := &queryBuilder{}
	rootConditions := append([]string{
		"resource_type = 'agent'",
		addInClause(rb, "resource_id", ids),
	}, s.trashRootScopeConditions(rb, "")...)
	rootRows, err := tx.QueryContext(ctx,
		"SELECT id::text, resource_id FROM trash_items WHERE "+joinAnd(rootConditions)+" AND root_id IS NULL",
		rb.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	var rootIDs []string
	for rootRows.Next() {
		var rootID, resourceID string
		if err := rootRows.Scan(&rootID, &resourceID); err != nil {
			rootRows.Close()
			return nil, mapDBError(op, ctx, err)
		}
		rootIDs = append(rootIDs, rootID)
	}
	if err := rootRows.Err(); err != nil {
		rootRows.Close()
		return nil, mapDBError(op, ctx, err)
	}
	rootRows.Close()

	var childTopics, childMessages []string
	for _, rootID := range rootIDs {
		cb := &queryBuilder{}
		rows, err := tx.QueryContext(ctx, `
			SELECT resource_type, resource_id FROM trash_items
			WHERE root_id = `+cb.add(rootID)+`::uuid AND resource_type IN ('topic', 'message')`,
			cb.args...)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		for rows.Next() {
			var resourceType, resourceID string
			if err := rows.Scan(&resourceType, &resourceID); err != nil {
				rows.Close()
				return nil, mapDBError(op, ctx, err)
			}
			switch resourceType {
			case core.TrashResourceTypeTopic:
				childTopics = append(childTopics, resourceID)
			case core.TrashResourceTypeMessage:
				childMessages = append(childMessages, resourceID)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, mapDBError(op, ctx, err)
		}
		rows.Close()
	}

	ab := &queryBuilder{}
	nowArg := ab.add(now)
	if err := execMapped(ctx, tx, op, `
		UPDATE agents SET deleted_at = NULL, is_deleted = NULL, updated_at = `+nowArg+`
		WHERE `+addInClause(ab, "id", ids), ab.args...); err != nil {
		return nil, err
	}
	if len(childTopics) > 0 {
		tb := &queryBuilder{}
		topicNow := tb.add(now)
		if err := execMapped(ctx, tx, op, `
			UPDATE topics SET deleted_at = NULL, is_deleted = NULL, updated_at = `+topicNow+`
			WHERE is_deleted = true AND `+addInClause(tb, "id", childTopics), tb.args...); err != nil {
			return nil, err
		}
	}
	if len(childMessages) > 0 {
		mb := &queryBuilder{}
		messageNow := mb.add(now)
		if err := execMapped(ctx, tx, op, `
			UPDATE messages SET deleted_at = NULL, is_deleted = NULL, updated_at = `+messageNow+`
			WHERE is_deleted = true AND `+addInClause(mb, "id", childMessages), mb.args...); err != nil {
			return nil, err
		}
	}
	if err := s.clearTrashedWorktreeCleanupsTx(ctx, tx, op, ids, childTopics, now); err != nil {
		return nil, err
	}
	for _, rootID := range rootIDs {
		db := &queryBuilder{}
		if err := execMapped(ctx, tx, op,
			"DELETE FROM trash_items WHERE id = "+db.add(rootID)+"::uuid", db.args...); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	for _, record := range ordered {
		record.DeletedAt = nil
		record.IsDeleted = nil
		record.UpdatedAt = now
	}
	return ordered, nil
}

// PurgeAgents permanently removes the requested trashed agents and their
// cascades, registry rows and source permissions. All requested agents must be
// in the caller's recycle bin, otherwise nothing is deleted.
func (s *AgentStore) PurgeAgents(ctx context.Context, agentIDs []string) ([]string, error) {
	const op = "purge agents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	ids, err := normalizeIDList(op, agentIDs)
	if err != nil {
		return nil, err
	}
	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)
	if _, err := s.loadScopedAgentsForUpdate(ctx, tx, op, ids, true); err != nil {
		return nil, err
	}
	if err := s.purgeAgentsTx(ctx, tx, op, ids); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return ids, nil
}

// EmptyTrash purges every trashed agent visible in the caller's scope. A
// non-empty deletedByUserID restricts the sweep to roots that member deleted.
func (s *AgentStore) EmptyTrash(ctx context.Context, deletedByUserID string) ([]string, error) {
	const op = "empty agent trash"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	b := &queryBuilder{}
	conditions := []string{"a.is_deleted = true"}
	conditions = append(conditions, s.scopeConditionsOn(b, "a.", true, true)...)
	if strings.TrimSpace(deletedByUserID) != "" {
		conditions = append(conditions, `
			EXISTS (
				SELECT 1 FROM trash_items t
				WHERE t.resource_type = 'agent' AND t.resource_id = a.id
					AND COALESCE(t.deleted_by_user_id, t.user_id) = `+b.add(strings.TrimSpace(deletedByUserID))+`
			)`)
	}
	ids, err := queryStringColumn(ctx, tx, op, `
		SELECT a.id FROM agents a
		WHERE `+joinAnd(conditions)+`
		ORDER BY a.id
		FOR UPDATE`, b.args...)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		if err := s.purgeAgentsTx(ctx, tx, op, ids); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return ids, nil
}

func (s *AgentStore) purgeAgentsTx(ctx context.Context, tx *sql.Tx, op string, ids []string) error {
	now := s.now()
	if err := s.assertNoWaitingWorktreeCleanupTx(ctx, tx, op, ids, now); err != nil {
		return err
	}
	toolResultFileIDs, err := s.findToolResultImageFileIDsTx(ctx, tx, op, ids)
	if err != nil {
		return err
	}
	documentFileIDs, err := s.purgeAgentDocumentsTx(ctx, tx, op, ids)
	if err != nil {
		return err
	}
	shareFiles, err := s.findAgentShareFilesTx(ctx, tx, op, ids)
	if err != nil {
		return err
	}
	if err := s.unmountAgentConnectorsTx(ctx, tx, op, ids); err != nil {
		return err
	}
	if err := s.deleteAgentSpacesTx(ctx, tx, op, ids); err != nil {
		return err
	}

	sb := &queryBuilder{}
	sessionIDs, err := queryStringColumn(ctx, tx, op, `
		SELECT DISTINCT session_id FROM agents_to_sessions
		WHERE `+addInClause(sb, "agent_id", ids), sb.args...)
	if err != nil {
		return err
	}

	detachMessages := &queryBuilder{}
	detachedMessages, err := agentMessageFtsRowsByIDTx(ctx, tx, `
		UPDATE messages SET agent_id = NULL
		WHERE `+addInClause(detachMessages, "agent_id", ids)+`
			AND EXISTS (
				SELECT 1 FROM topics t
				WHERE t.id = messages.topic_id
					AND t.group_id IS NULL
					AND (t.agent_id IS NULL OR `+notInCondition(detachMessages, "t.agent_id", ids)+`)
			)
		RETURNING id, role, content, summary`, detachMessages.args...)
	if err != nil {
		return err
	}
	detachItems := make([]ftsoutbox.Item, 0, len(detachedMessages))
	for messageID, row := range detachedMessages {
		old := row
		if len(ids) > 0 {
			old.AgentID = &ids[0]
		}
		if item, ok := ftsoutbox.MessageUpdateItem(messageID, old, row); ok {
			detachItems = append(detachItems, item)
		}
	}
	if err := enqueueAgentFtsItemsTx(ctx, tx, detachItems); err != nil {
		return err
	}
	detachThreads := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE threads SET agent_id = NULL
		WHERE `+addInClause(detachThreads, "agent_id", ids)+`
			AND EXISTS (
				SELECT 1 FROM topics t
				WHERE t.id = threads.topic_id
					AND t.group_id IS NULL
					AND (t.agent_id IS NULL OR `+notInCondition(detachThreads, "t.agent_id", ids)+`)
			)`, detachThreads.args...); err != nil {
		return err
	}

	root := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM trash_items
		WHERE resource_type = 'agent' AND `+addInClause(root, "resource_id", ids), root.args...); err != nil {
		return err
	}
	topicRoots := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM trash_items
		WHERE resource_type = 'topic' AND resource_id IN (
			SELECT id FROM topics WHERE `+addInClause(topicRoots, "agent_id", ids)+`
		)`, topicRoots.args...); err != nil {
		return err
	}
	messageRoots := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM trash_items
		WHERE resource_type = 'message' AND resource_id IN (
			SELECT id FROM messages
			WHERE `+addInClause(messageRoots, "agent_id", ids)+`
				OR topic_id IN (SELECT id FROM topics WHERE `+addInClause(messageRoots, "agent_id", ids)+`)
		)`, messageRoots.args...); err != nil {
		return err
	}
	threadRoots := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM trash_items
		WHERE resource_type = 'thread' AND resource_id IN (
			SELECT id FROM threads
			WHERE `+addInClause(threadRoots, "agent_id", ids)+`
				OR topic_id IN (SELECT id FROM topics WHERE `+addInClause(threadRoots, "agent_id", ids)+`)
		)`, threadRoots.args...); err != nil {
		return err
	}
	commentRoots := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM trash_items
		WHERE resource_type = 'topicComment' AND resource_id IN (
			SELECT id FROM topic_comments
			WHERE topic_id IN (SELECT id FROM topics WHERE `+addInClause(commentRoots, "agent_id", ids)+`)
		)`, commentRoots.args...); err != nil {
		return err
	}
	topicDocumentRoots := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM trash_items
		WHERE resource_type = 'topicDocument'
			AND meta->>'topicId' IN (
				SELECT id FROM topics WHERE `+addInClause(topicDocumentRoots, "agent_id", ids)+`
			)`, topicDocumentRoots.args...); err != nil {
		return err
	}

	perms := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM resource_permissions
		WHERE resource_type = 'agent' AND `+addInClause(perms, "resource_id", ids), perms.args...); err != nil {
		return err
	}

	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{AgentIDs: ids},
	)
	if err != nil {
		return mapDBError(op+" collect cascade", ctx, err)
	}

	agents := &queryBuilder{}
	if err := execMapped(ctx, tx, op,
		"DELETE FROM agents WHERE "+addInClause(agents, "id", ids), agents.args...); err != nil {
		return err
	}
	if err := enqueueAgentFtsItemsTx(ctx, tx, cascadeFtsItems(cascade)); err != nil {
		return err
	}

	if len(sessionIDs) > 0 {
		sessions := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM sessions s
			WHERE `+addInClause(sessions, "s.id", sessionIDs)+`
				AND NOT EXISTS (SELECT 1 FROM agents_to_sessions ats WHERE ats.session_id = s.id)
				AND NOT EXISTS (SELECT 1 FROM topics t WHERE t.session_id = s.id)
				AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.session_id = s.id)`,
			sessions.args...); err != nil {
			return err
		}
	}
	if err := s.purgeFileRowsTx(ctx, tx, op, shareFiles, true); err != nil {
		return err
	}
	if err := s.purgeDocumentFileRowsTx(ctx, tx, op, documentFileIDs); err != nil {
		return err
	}
	if err := s.purgeToolResultFilesTx(ctx, tx, op, toolResultFileIDs); err != nil {
		return err
	}
	return nil
}
