package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	modeldomain "github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// UpdateModelPin mirrors TopicModel.updateModelPin / topic.updateTopicModel:
// under a row lock, drops the persisted reasoningConfig pin, applies the
// provided effort pins and writes model/provider plus updated_at. A supplied
// reasoningConfig is translated with the baseline per-model legacy key rule
// (translateLegacyReasoningConfig) before it is stored.
func (s *TopicStore) UpdateModelPin(
	ctx context.Context,
	id string,
	input UpdateModelPinInput,
) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update topic model", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	if strings.TrimSpace(input.Model) == "" || strings.TrimSpace(input.Provider) == "" {
		return nil, invalidInputError("update topic model", "model and provider are required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update topic model transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockID := lockBuilder.add(id)
	lockScope := s.ownershipSQL(lockBuilder)
	var metadataRaw []byte
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT metadata FROM topics WHERE id = %s AND %s FOR UPDATE`,
		lockID, lockScope,
	), lockBuilder.args...).Scan(&metadataRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lock topic metadata", ctx, err)
	}
	existing, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, mapDBError("decode topic metadata", ctx, err)
	}
	merged := make(map[string]any, len(existing)+3)
	for key, value := range existing {
		if key == "reasoningConfig" {
			continue
		}
		merged[key] = value
	}
	if input.HeteroEffort != nil {
		merged["heteroEffort"] = *input.HeteroEffort
	}
	if input.HeteroSpeed != nil {
		merged["heteroSpeed"] = *input.HeteroSpeed
	}
	if input.HasReasoning {
		reasoning := input.ReasoningRaw
		if config, ok := reasoning.(map[string]any); ok {
			reasoning = modeldomain.TranslateLegacyReasoningConfig(config, input.Model, input.Provider)
		}
		merged["reasoningConfig"] = reasoning
	}
	metadataArg, err := encodeJSONObjectArg(merged)
	if err != nil {
		return nil, invalidInputError("update topic model", err.Error())
	}

	updateBuilder := &queryBuilder{}
	metadataPlaceholder := updateBuilder.add(metadataArg)
	modelPlaceholder := updateBuilder.add(input.Model)
	providerPlaceholder := updateBuilder.add(input.Provider)
	updatedPlaceholder := updateBuilder.add(s.now())
	updateID := updateBuilder.add(id)
	updateScope := s.ownershipSQL(updateBuilder)
	rec, err := scanTopic(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE topics SET metadata = %s::jsonb, model = %s, provider = %s, updated_at = %s
		WHERE id = %s AND %s RETURNING %s`,
		metadataPlaceholder, modelPlaceholder, providerPlaceholder, updatedPlaceholder,
		updateID, updateScope, topicColumns,
	), updateBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update topic model", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update topic model", ctx, err)
	}
	return rec, nil
}

// BatchMoveToAgent preserves the original conversation-only signature: it
// returns the moved topic ids while applying the same goal handoff as
// BatchMoveTopics.
func (s *TopicStore) BatchMoveToAgent(
	ctx context.Context,
	topicIDs []string,
	targetAgentID string,
) ([]string, error) {
	result, err := s.BatchMoveTopics(ctx, topicIDs, targetAgentID)
	if err != nil {
		return nil, err
	}
	return result.MovedTopicIDs, nil
}

// BatchMoveTopics mirrors TopicRepository.batchMoveToAgent /
// topic.batchMoveTopics: verifies the target agent in caller scope and moves
// topics, their messages and threads to it atomically, clearing sessionId so
// rows detach from the previous agent's legacy session. Project membership
// side effects are applied like joinTopicAgentsToProjects, and goals bound to
// the moved topics follow the target agent in the same transaction (planning
// model override dropped, unfinished Tasks moved when the goal has no
// dedicated executor, management conversation re-created on the target).
func (s *TopicStore) BatchMoveTopics(
	ctx context.Context,
	topicIDs []string,
	targetAgentID string,
) (BatchMoveTopicsResult, error) {
	if s == nil || s.db == nil {
		return BatchMoveTopicsResult{}, ErrNilDB
	}
	if err := contextError("batch move topics", ctx); err != nil {
		return BatchMoveTopicsResult{}, err
	}
	if strings.TrimSpace(targetAgentID) == "" {
		return BatchMoveTopicsResult{}, referenceError("batch move topics", "target agent id is required")
	}
	if len(topicIDs) == 0 {
		return BatchMoveTopicsResult{MovedTopicIDs: []string{}, MovedGoalIDs: []string{}}, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BatchMoveTopicsResult{}, mapDBError("begin batch move topics transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	agentBuilder := &queryBuilder{}
	agentIDPlaceholder := agentBuilder.add(targetAgentID)
	agentScope := agentBuilder.agentScopeSQL(s.userID, s.workspaceID)
	var (
		targetAgentIDValue string
		targetVisibility   sql.NullString
		targetModel        sql.NullString
		targetProvider     sql.NullString
		targetWorkspace    sql.NullString
		targetUserID       string
	)
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT agents.id, agents.visibility, agents.model, agents.provider,
		        agents.workspace_id, agents.user_id
		 FROM agents WHERE agents.id = %s AND %s LIMIT 1`,
		agentIDPlaceholder, agentScope,
	), agentBuilder.args...).Scan(
		&targetAgentIDValue, &targetVisibility, &targetModel, &targetProvider,
		&targetWorkspace, &targetUserID,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return BatchMoveTopicsResult{}, referenceError("batch move topics", "target agent not found or not accessible")
		}
		return BatchMoveTopicsResult{}, mapDBError("validate target agent", ctx, err)
	}

	oldTopicBuilder := &queryBuilder{}
	oldTopicPlaceholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		oldTopicPlaceholders[i] = oldTopicBuilder.add(id)
	}
	oldTopicScope := s.ownershipSQL(oldTopicBuilder)
	oldTopics, err := queryTopicFtsSnapshotsTx(ctx, tx, fmt.Sprintf(`
		SELECT id, agent_id, content, description, group_id, session_id, status,
		       title, user_id, workspace_id
		FROM topics
		WHERE id IN (%s) AND %s
		FOR UPDATE`, strings.Join(oldTopicPlaceholders, ", "), oldTopicScope),
		oldTopicBuilder.args...)
	if err != nil {
		return BatchMoveTopicsResult{}, err
	}

	moveBuilder := &queryBuilder{}
	placeholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		placeholders[i] = moveBuilder.add(id)
	}
	nowPlaceholder := moveBuilder.add(s.now())
	agentPlaceholder := moveBuilder.add(targetAgentID)
	moveScope := s.ownershipSQL(moveBuilder)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		UPDATE topics SET agent_id = %s, session_id = NULL, updated_at = %s
		WHERE id IN (%s) AND %s
		RETURNING id`,
		agentPlaceholder, nowPlaceholder, strings.Join(placeholders, ", "), moveScope,
	), moveBuilder.args...)
	if err != nil {
		return BatchMoveTopicsResult{}, mapDBError("move topics", ctx, err)
	}
	moved := make([]string, 0, len(topicIDs))
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return BatchMoveTopicsResult{}, mapDBError("scan moved topic", ctx, scanErr)
		}
		moved = append(moved, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return BatchMoveTopicsResult{}, mapDBError("iterate moved topics", ctx, err)
	}
	_ = rows.Close()
	outboxItems := make([]ftsoutbox.Item, 0, len(moved))
	targetAgent := targetAgentID
	for _, id := range moved {
		old, ok := oldTopics[id]
		if !ok {
			continue
		}
		next := copyTopicSnapshot(old)
		next.AgentID = &targetAgent
		next.SessionID = nil
		if item, ok := ftsoutbox.TopicUpdateItem(id, old, next); ok {
			outboxItems = append(outboxItems, item)
		}
	}

	if len(moved) > 0 {
		if err := joinTopicAgentsToProjectsTx(ctx, tx, moved); err != nil {
			return BatchMoveTopicsResult{}, err
		}
		messageBuilder := &queryBuilder{}
		messagePlaceholders := make([]string, len(topicIDs))
		for i, id := range topicIDs {
			messagePlaceholders[i] = messageBuilder.add(id)
		}
		messageAgent := messageBuilder.add(targetAgentID)
		messageScope := (&MessageStore{
			db:                  s.db,
			userID:              s.userID,
			workspaceID:         s.workspaceID,
			includeShareVisitor: s.includeShareVisitor,
			now:                 s.now,
		}).messageOwnershipSQL(messageBuilder)
		oldMessageBuilder := &queryBuilder{}
		oldMessagePlaceholders := make([]string, len(topicIDs))
		for i, id := range topicIDs {
			oldMessagePlaceholders[i] = oldMessageBuilder.add(id)
		}
		oldMessageScope := (&MessageStore{
			db:                  s.db,
			userID:              s.userID,
			workspaceID:         s.workspaceID,
			includeShareVisitor: s.includeShareVisitor,
			now:                 s.now,
		}).messageOwnershipSQL(oldMessageBuilder)
		oldMessages, err := queryMessageFtsSnapshotsTx(ctx, tx, fmt.Sprintf(`
			SELECT id, role, content, summary, agent_id, group_id, session_id,
			       thread_id, topic_id, user_id, workspace_id
			FROM messages
			WHERE topic_id IN (%s) AND %s
			FOR UPDATE`, strings.Join(oldMessagePlaceholders, ", "), oldMessageScope),
			oldMessageBuilder.args...)
		if err != nil {
			return BatchMoveTopicsResult{}, err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE messages SET agent_id = %s, session_id = NULL
			WHERE topic_id IN (%s) AND %s`,
			messageAgent, strings.Join(messagePlaceholders, ", "), messageScope,
		), messageBuilder.args...); err != nil {
			return BatchMoveTopicsResult{}, mapDBError("move topic messages", ctx, err)
		}
		for id, old := range oldMessages {
			next := copyMessageSnapshot(old)
			next.AgentID = &targetAgent
			next.SessionID = nil
			if item, ok := ftsoutbox.MessageUpdateItem(id, old, next); ok {
				outboxItems = append(outboxItems, item)
			}
		}

		threadBuilder := &queryBuilder{}
		threadPlaceholders := make([]string, len(topicIDs))
		for i, id := range topicIDs {
			threadPlaceholders[i] = threadBuilder.add(id)
		}
		threadAgent := threadBuilder.add(targetAgentID)
		threadScope := threadBuilder.threadScopeSQL(s.userID, s.workspaceID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE threads SET agent_id = %s
			WHERE topic_id IN (%s) AND %s`,
			threadAgent, strings.Join(threadPlaceholders, ", "), threadScope,
		), threadBuilder.args...); err != nil {
			return BatchMoveTopicsResult{}, mapDBError("move topic threads", ctx, err)
		}
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, outboxItems); err != nil {
		return BatchMoveTopicsResult{}, mapDBError("enqueue batch move topics fts outbox", ctx, err)
	}

	movedGoals := []string{}
	if len(moved) > 0 {
		handoff, handoffErr := s.handOverGoalsTx(ctx, tx, moved, batchMoveTargetAgent{
			ID:          targetAgentIDValue,
			UserID:      targetUserID,
			WorkspaceID: nullableString(targetWorkspace),
			Visibility:  nullableString(targetVisibility),
			Model:       nullableString(targetModel),
			Provider:    nullableString(targetProvider),
		}, s.now())
		if handoffErr != nil {
			return BatchMoveTopicsResult{}, handoffErr
		}
		movedGoals = handoff
	}

	if err := tx.Commit(); err != nil {
		return BatchMoveTopicsResult{}, mapDBError("commit batch move topics", ctx, err)
	}
	return BatchMoveTopicsResult{MovedTopicIDs: moved, MovedGoalIDs: movedGoals}, nil
}

func joinTopicAgentsToProjectsTx(ctx context.Context, tx *sql.Tx, topicIDs []string) error {
	if len(topicIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		placeholders[i] = b.add(id)
	}
	query := fmt.Sprintf(`
		INSERT INTO project_agents (project_id, agent_id, workspace_id)
		SELECT DISTINCT topics.project_id, topics.agent_id, projects.workspace_id
		FROM topics
		INNER JOIN projects ON projects.id = topics.project_id
		INNER JOIN agents ON agents.id = topics.agent_id
		WHERE topics.id IN (%s)
			AND topics.agent_id IS NOT NULL
			AND topics.deleted_at IS NULL
			AND (
				(projects.coordinator_agent_id IS NOT NULL AND agents.id <> projects.coordinator_agent_id)
				OR (projects.coordinator_agent_id IS NULL AND agents.slug IS DISTINCT FROM 'inbox')
			)
			AND agents.workspace_id IS NOT DISTINCT FROM projects.workspace_id
			AND (
				projects.workspace_id IS NULL
				OR projects.visibility <> 'public'
				OR agents.visibility = 'public'
			)
		ON CONFLICT (project_id, agent_id) DO NOTHING`,
		strings.Join(placeholders, ", "))
	if _, err := tx.ExecContext(ctx, query, b.args...); err != nil {
		return mapDBError("join topic agents to projects", ctx, err)
	}
	return nil
}

// CancelRateLimitContinuation mirrors TopicModel.cancelRateLimitContinuation:
// cancels an unclaimed scheduled resume_after_rate_limit continuation under a
// row lock, returning unchanged when nothing matched and busy when a run is
// live or the continuation was already claimed.
func (s *TopicStore) CancelRateLimitContinuation(
	ctx context.Context,
	id string,
) (CancelRateLimitResult, error) {
	if s == nil || s.db == nil {
		return CancelRateLimitResult{}, ErrNilDB
	}
	if err := contextError("cancel rate limit continuation", ctx); err != nil {
		return CancelRateLimitResult{}, err
	}
	if strings.TrimSpace(id) == "" {
		return CancelRateLimitResult{Status: "unchanged"}, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CancelRateLimitResult{}, mapDBError("begin cancel rate limit transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockID := lockBuilder.add(id)
	lockScope := s.ownershipSQL(lockBuilder)
	var (
		metadataRaw []byte
		status      sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT metadata, status FROM topics WHERE id = %s AND %s FOR UPDATE`,
		lockID, lockScope,
	), lockBuilder.args...).Scan(&metadataRaw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return CancelRateLimitResult{Status: "unchanged"}, nil
	}
	if err != nil {
		return CancelRateLimitResult{}, mapDBError("lock topic for cancel", ctx, err)
	}
	if status.String == "running" {
		return CancelRateLimitResult{Status: "busy"}, nil
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return CancelRateLimitResult{}, mapDBError("decode topic metadata", ctx, err)
	}
	scheduledRun, _ := objectField(metadata, "scheduledRun")
	kind, _ := stringField(scheduledRun, "kind")
	if status.String != "scheduled" || kind != "resume_after_rate_limit" {
		return CancelRateLimitResult{Status: "unchanged"}, nil
	}
	if claim, exists := scheduledRun["claim"]; exists && jsTruthy(claim) {
		return CancelRateLimitResult{Status: "busy"}, nil
	}

	nextMetadata := cloneMetadataMap(metadata)
	nextMetadata["scheduledRun"] = nil
	metadataArg, err := encodeJSONObjectArg(nextMetadata)
	if err != nil {
		return CancelRateLimitResult{}, invalidInputError("cancel rate limit continuation", err.Error())
	}
	updateBuilder := &queryBuilder{}
	metadataPlaceholder := updateBuilder.add(metadataArg)
	updateID := updateBuilder.add(id)
	updateScope := s.ownershipSQL(updateBuilder)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE topics SET metadata = %s::jsonb, status = 'failed' WHERE id = %s AND %s`,
		metadataPlaceholder, updateID, updateScope,
	), updateBuilder.args...); err != nil {
		return CancelRateLimitResult{}, mapDBError("cancel rate limit continuation", ctx, err)
	}
	if err := enqueueTopicIDsTx(
		ctx, tx, []string{id}, queue.OutboxPriorityDefault,
	); err != nil {
		return CancelRateLimitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return CancelRateLimitResult{}, mapDBError("commit cancel rate limit continuation", ctx, err)
	}
	return CancelRateLimitResult{Status: "cancelled", Metadata: nextMetadata}, nil
}

// SettleRunningOperation mirrors topic.settleRunningOperation /
// TopicModel.settleRunningOperation with rejectInFlightOperation=true: refuses
// to settle an operation another user started, settles the topic's running
// operation marker under a row lock, conflicts on a newer operation and
// rejects in-flight server operations. settleWaitingForHuman is false, matching
// the router call.
func (s *TopicStore) SettleRunningOperation(
	ctx context.Context,
	id string,
	operationID string,
	status *string,
) (SettleRunningOperationResult, error) {
	if s == nil || s.db == nil {
		return SettleRunningOperationResult{}, ErrNilDB
	}
	if err := contextError("settle running operation", ctx); err != nil {
		return SettleRunningOperationResult{}, err
	}
	if strings.TrimSpace(operationID) == "" {
		return SettleRunningOperationResult{}, invalidInputError(
			"settle running operation", "operation id is required",
		)
	}
	targetStatus := "unread"
	if status != nil {
		targetStatus = *status
	}
	if !core.IsValidTopicStatus(targetStatus) {
		return SettleRunningOperationResult{}, invalidInputError(
			"settle running operation", "status must be a known topic status",
		)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SettleRunningOperationResult{}, mapDBError("begin settle running operation", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ownerBuilder := &queryBuilder{}
	ownerOp := ownerBuilder.add(operationID)
	var operationOwner string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT user_id FROM agent_operations WHERE id = %s LIMIT 1`, ownerOp,
	), ownerBuilder.args...).Scan(&operationOwner)
	if err == nil && operationOwner != s.userID {
		active := operationID
		return SettleRunningOperationResult{
			Status:            "not_owner",
			ActiveOperationID: &active,
		}, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SettleRunningOperationResult{}, mapDBError("check operation owner", ctx, err)
	}

	lockBuilder := &queryBuilder{}
	lockID := lockBuilder.add(id)
	lockScope := s.ownershipSQL(lockBuilder)
	var (
		metadataRaw []byte
		topicStatus sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT metadata, status FROM topics WHERE id = %s AND %s FOR UPDATE`,
		lockID, lockScope,
	), lockBuilder.args...).Scan(&metadataRaw, &topicStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return SettleRunningOperationResult{Status: "missing"}, nil
	}
	if err != nil {
		return SettleRunningOperationResult{}, mapDBError("lock topic for settle", ctx, err)
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return SettleRunningOperationResult{}, mapDBError("decode topic metadata", ctx, err)
	}

	currentMessage, _ := objectField(metadata, "heteroCurrentMsgId")
	currentMessageForOperation := func() *string {
		if currentMessage == nil {
			return nil
		}
		currentOp, _ := stringField(currentMessage, "operationId")
		if currentOp != operationID {
			return nil
		}
		msgID, ok := stringField(currentMessage, "msgId")
		if !ok || msgID == "" {
			return nil
		}
		return &msgID
	}

	runningOperation, hasRunning := objectField(metadata, "runningOperation")
	if !hasRunning || runningOperation == nil {
		lastSettled, _ := stringField(metadata, "lastSettledOperationId")
		if lastSettled == operationID && topicStatus.String == "unread" && targetStatus == "active" {
			updateBuilder := &queryBuilder{}
			now := updateBuilder.add(s.now())
			updateID := updateBuilder.add(id)
			updateScope := s.ownershipSQL(updateBuilder)
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(
				`UPDATE topics SET status = 'active', updated_at = %s WHERE id = %s AND %s`,
				now, updateID, updateScope,
			), updateBuilder.args...); err != nil {
				return SettleRunningOperationResult{}, mapDBError("correct settled topic", ctx, err)
			}
			if err := enqueueTopicIDsTx(
				ctx, tx, []string{id}, queue.OutboxPriorityDefault,
			); err != nil {
				return SettleRunningOperationResult{}, err
			}
			if err := tx.Commit(); err != nil {
				return SettleRunningOperationResult{}, mapDBError("commit settle correction", ctx, err)
			}
			return SettleRunningOperationResult{
				Status:             "corrected",
				AssistantMessageID: currentMessageForOperation(),
			}, nil
		}
		return SettleRunningOperationResult{
			Status:             "missing",
			AssistantMessageID: currentMessageForOperation(),
		}, nil
	}

	rootOperationID, _ := stringField(runningOperation, "operationId")
	isRoot := rootOperationID == operationID
	var operation map[string]any
	if isRoot {
		operation = runningOperation
	} else if children, ok := runningOperation["childOperations"].([]any); ok {
		for _, rawChild := range children {
			child, ok := rawChild.(map[string]any)
			if !ok {
				continue
			}
			childID, _ := stringField(child, "operationId")
			if childID == operationID {
				operation = child
				break
			}
		}
	}
	if operation == nil {
		active := rootOperationID
		return SettleRunningOperationResult{
			Status:            "conflict",
			ActiveOperationID: &active,
		}, nil
	}

	if rejectInFlightOperationTx(ctx, tx, operationID) {
		active := rootOperationID
		var opStatus sql.NullString
		rowBuilder := &queryBuilder{}
		opPlaceholder := rowBuilder.add(operationID)
		_ = tx.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT status FROM agent_operations WHERE id = %s LIMIT 1`, opPlaceholder,
		), rowBuilder.args...).Scan(&opStatus)
		result := SettleRunningOperationResult{
			Status:            "in_flight",
			ActiveOperationID: &active,
		}
		if opStatus.Valid {
			statusCopy := opStatus.String
			result.OperationStatus = &statusCopy
		}
		return result, nil
	}

	nextMetadata := cloneMetadataMap(metadata)
	if isRoot {
		nextMetadata["lastSettledOperationId"] = operationID
		nextMetadata["runningOperation"] = nil
	} else {
		remaining := make([]any, 0)
		if children, ok := runningOperation["childOperations"].([]any); ok {
			for _, rawChild := range children {
				child, ok := rawChild.(map[string]any)
				if !ok {
					remaining = append(remaining, rawChild)
					continue
				}
				childID, _ := stringField(child, "operationId")
				if childID == operationID {
					continue
				}
				remaining = append(remaining, child)
			}
		}
		nextRunning := make(map[string]any, len(runningOperation))
		for key, value := range runningOperation {
			nextRunning[key] = value
		}
		nextRunning["childOperations"] = remaining
		nextMetadata["runningOperation"] = nextRunning
	}
	metadataArg, err := encodeJSONObjectArg(nextMetadata)
	if err != nil {
		return SettleRunningOperationResult{}, invalidInputError("settle running operation", err.Error())
	}

	updateBuilder := &queryBuilder{}
	metadataPlaceholder := updateBuilder.add(metadataArg)
	nowPlaceholder := updateBuilder.add(s.now())
	updateID := updateBuilder.add(id)
	updateScope := s.ownershipSQL(updateBuilder)
	sets := []string{
		fmt.Sprintf("metadata = %s::jsonb", metadataPlaceholder),
		fmt.Sprintf("updated_at = %s", nowPlaceholder),
	}
	if isRoot && topicStatus.String == "running" {
		statusPlaceholder := updateBuilder.add(targetStatus)
		sets = append(sets, "status = "+statusPlaceholder)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`UPDATE topics SET %s WHERE id = %s AND %s`,
		strings.Join(sets, ", "), updateID, updateScope,
	), updateBuilder.args...); err != nil {
		return SettleRunningOperationResult{}, mapDBError("settle running operation", ctx, err)
	}
	if isRoot && topicStatus.String == "running" && targetStatus != topicStatus.String {
		if err := enqueueTopicIDsTx(
			ctx, tx, []string{id}, queue.OutboxPriorityDefault,
		); err != nil {
			return SettleRunningOperationResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return SettleRunningOperationResult{}, mapDBError("commit settle running operation", ctx, err)
	}

	result := SettleRunningOperationResult{Status: "settled"}
	if currentMessageID := currentMessageForOperation(); currentMessageID != nil {
		result.AssistantMessageID = currentMessageID
	} else if assistantMessageID, ok := stringField(operation, "assistantMessageId"); ok && assistantMessageID != "" {
		result.AssistantMessageID = &assistantMessageID
	}
	if threadID, ok := stringField(operation, "threadId"); ok && threadID != "" {
		result.ThreadID = &threadID
	}
	if role, ok := stringField(operation, "orchestrationRole"); ok && role != "" {
		result.OrchestrationRole = &role
	}
	if hooks, exists := operation["hooks"]; exists {
		result.Hooks = hooks
	}
	return result, nil
}

func rejectInFlightOperationTx(ctx context.Context, tx *sql.Tx, operationID string) bool {
	b := &queryBuilder{}
	idPlaceholder := b.add(operationID)
	var status sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT status FROM agent_operations WHERE id = %s LIMIT 1`, idPlaceholder,
	), b.args...).Scan(&status)
	if err != nil || !status.Valid {
		return false
	}
	switch status.String {
	case "running", "waiting_for_async_tool", "waiting_for_client":
		return true
	default:
		return false
	}
}
