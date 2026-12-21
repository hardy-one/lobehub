package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type batchMoveTargetAgent struct {
	ID          string
	UserID      string
	WorkspaceID *string
	Visibility  *string
	Model       *string
	Provider    *string
}

type goalHandoffRow struct {
	ID          string
	UserID      string
	WorkspaceID *string
	AgentID     *string
	Title       string
	Status      string
	Visibility  string
	ConfigRaw   []byte
}

// handOverGoalsTx mirrors GoalTopicHandoffService + GoalAssignmentService.setAgent
// for the goals bound to the moved topics, inside the topic move transaction:
//   - lock unfinished goals (subject_type='topic', status not terminal) in
//     caller ownership scope;
//   - enforce the baseline owner/admin row-management rule and target-agent
//     usability/visibility compatibility for the goal's owner;
//   - move the goal to the target agent, dropping the stale planning model
//     override (and the task model override when the goal has no dedicated
//     executor);
//   - reassign the goal's unfinished Tasks to the target agent (and pin the
//     target agent's model snapshot, or clear the task override);
//   - re-create the goal management conversation on the target agent when a
//     consumed managerState points at a topic owned by another agent.
//
// It returns the goal ids that followed (goals already on the target agent are
// not included).
func (s *TopicStore) handOverGoalsTx(
	ctx context.Context,
	tx *sql.Tx,
	topicIDs []string,
	target batchMoveTargetAgent,
	now time.Time,
) ([]string, error) {
	if len(topicIDs) == 0 {
		return []string{}, nil
	}

	lockBuilder := &queryBuilder{}
	placeholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		placeholders[i] = lockBuilder.add(id)
	}
	ownership := s.goalHandoffOwnershipSQL(lockBuilder)
	query := fmt.Sprintf(`
		SELECT id, user_id, workspace_id, agent_id, title, status, visibility, config
		FROM goals
		WHERE subject_type = 'topic'
		  AND subject_id IN (%s)
		  AND status NOT IN ('achieved', 'failed', 'canceled')
		  AND %s
		ORDER BY id
		FOR UPDATE`, strings.Join(placeholders, ", "), ownership)
	rows, err := tx.QueryContext(ctx, query, lockBuilder.args...)
	if err != nil {
		return nil, mapDBError("lock goals for topic handoff", ctx, err)
	}
	goals := make([]goalHandoffRow, 0)
	for rows.Next() {
		var (
			row         goalHandoffRow
			workspaceID sql.NullString
			agentID     sql.NullString
			visibility  sql.NullString
			configRaw   []byte
		)
		if scanErr := rows.Scan(
			&row.ID, &row.UserID, &workspaceID, &agentID, &row.Title,
			&row.Status, &visibility, &configRaw,
		); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan goal for topic handoff", ctx, scanErr)
		}
		row.WorkspaceID = nullableString(workspaceID)
		row.AgentID = nullableString(agentID)
		if visibility.Valid {
			row.Visibility = visibility.String
		}
		row.ConfigRaw = configRaw
		goals = append(goals, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate goals for topic handoff", ctx, err)
	}
	_ = rows.Close()

	movedGoalIDs := make([]string, 0, len(goals))
	for _, goal := range goals {
		if goal.AgentID != nil && strings.TrimSpace(*goal.AgentID) == target.ID {
			continue
		}
		if err := s.authorizeGoalHandoffTx(ctx, tx, goal); err != nil {
			return nil, err
		}
		if err := s.validateGoalTargetAgent(goal, target); err != nil {
			return nil, err
		}
		config, err := decodeJSONObject(goal.ConfigRaw)
		if err != nil {
			return nil, mapDBError("decode goal config for topic handoff", ctx, err)
		}
		if config == nil {
			config = map[string]any{}
		}
		dedicatedTaskAgent := ""
		if value, ok := stringField(config, "taskAgentId"); ok {
			dedicatedTaskAgent = strings.TrimSpace(value)
		}
		// Planning model override belonged to the previous goal agent.
		delete(config, "model")
		delete(config, "provider")
		if dedicatedTaskAgent == "" {
			delete(config, "taskModel")
			delete(config, "taskProvider")
		}
		if err := s.moveGoalManagementTopicTx(ctx, tx, &goal, config, target, now); err != nil {
			return nil, err
		}
		configArg, err := encodeJSONObjectArg(config)
		if err != nil {
			return nil, invalidInputError("batch move topics", err.Error())
		}

		if dedicatedTaskAgent == "" {
			if err := s.reassignGoalTasksTx(ctx, tx, goal, target, now); err != nil {
				return nil, err
			}
		}

		updateBuilder := &queryBuilder{}
		configPlaceholder := updateBuilder.add(configArg)
		agentPlaceholder := updateBuilder.add(target.ID)
		nowPlaceholder := updateBuilder.add(now)
		goalIDPlaceholder := updateBuilder.add(goal.ID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE goals SET config = %s::jsonb, agent_id = %s, updated_at = %s
			WHERE id = %s`,
			configPlaceholder, agentPlaceholder, nowPlaceholder, goalIDPlaceholder,
		), updateBuilder.args...); err != nil {
			return nil, mapDBError("update goal agent for topic handoff", ctx, err)
		}
		movedGoalIDs = append(movedGoalIDs, goal.ID)
	}
	return movedGoalIDs, nil
}

func (s *TopicStore) goalHandoffOwnershipSQL(b *queryBuilder) string {
	if s.workspaceID != "" {
		ws := b.add(s.workspaceID)
		user := b.add(s.userID)
		return fmt.Sprintf(
			"(workspace_id = %s AND (visibility IS NULL OR visibility = 'public' OR user_id = %s) AND is_deleted IS NOT TRUE)",
			ws, user,
		)
	}
	user := b.add(s.userID)
	return fmt.Sprintf("(user_id = %s AND workspace_id IS NULL AND is_deleted IS NOT TRUE)", user)
}

// authorizeGoalHandoffTx mirrors assertWorkspaceRowManageable(ctx, goal.userId,
// "goal", {allowAdmin: true}): personal scope passes; workspace owner/admin may
// manage any goal; otherwise the goal creator must be the caller.
func (s *TopicStore) authorizeGoalHandoffTx(
	ctx context.Context,
	tx *sql.Tx,
	goal goalHandoffRow,
) error {
	if s.workspaceID == "" || goal.UserID == s.userID {
		return nil
	}
	var rawRole, primaryOwner string
	err := tx.QueryRowContext(ctx, `
		SELECT wm.role, w.primary_owner_id
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, s.workspaceID, s.userID).Scan(&rawRole, &primaryOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return permissionDeniedError("batch move topics", "actor is not an active workspace member")
	}
	if err != nil {
		return mapDBError("authorize goal handoff", ctx, err)
	}
	role := strings.ToLower(strings.TrimSpace(rawRole))
	isOwner := role == "owner" || role == "workspace_owner"
	isAdmin := role == "admin" || role == "workspace_admin" || (isOwner && primaryOwner != s.userID)
	if isOwner || isAdmin {
		return nil
	}
	return permissionDeniedError(
		"batch move topics",
		"only the creator or a workspace owner or admin can modify this goal",
	)
}

// validateGoalTargetAgent mirrors assertUsableForGoal: the target agent must be
// usable by the goal's owner (when that differs from the caller), and a public
// workspace goal cannot be handed to a private agent.
func (s *TopicStore) validateGoalTargetAgent(
	goal goalHandoffRow,
	target batchMoveTargetAgent,
) error {
	if goal.UserID != s.userID {
		targetWorkspace := ""
		if target.WorkspaceID != nil {
			targetWorkspace = strings.TrimSpace(*target.WorkspaceID)
		}
		visibility := "public"
		if target.Visibility != nil && strings.TrimSpace(*target.Visibility) != "" {
			visibility = strings.TrimSpace(*target.Visibility)
		}
		usable := targetWorkspace == s.workspaceID &&
			(visibility == "public" || target.UserID == goal.UserID)
		if !usable {
			return permissionDeniedError(
				"batch move topics",
				"the goal owner cannot use the target agent",
			)
		}
	}
	goalWorkspace := ""
	if goal.WorkspaceID != nil {
		goalWorkspace = strings.TrimSpace(*goal.WorkspaceID)
	}
	targetVisibility := "public"
	if target.Visibility != nil && strings.TrimSpace(*target.Visibility) != "" {
		targetVisibility = strings.TrimSpace(*target.Visibility)
	}
	if goalWorkspace != "" && goal.Visibility == "public" && targetVisibility == "private" {
		return invalidInputError("batch move topics", "a public goal cannot be run by a private agent")
	}
	return nil
}

// moveGoalManagementTopicTx mirrors GoalManagerService.moveConversationTo:
// when the goal has a consumed managerState whose topic is not already owned
// by the target agent, create a fresh management topic on the target and
// re-point managerState.topicId (recording the old id in previousTopicIds).
func (s *TopicStore) moveGoalManagementTopicTx(
	ctx context.Context,
	tx *sql.Tx,
	goal *goalHandoffRow,
	config map[string]any,
	target batchMoveTargetAgent,
	now time.Time,
) error {
	state, ok := objectField(config, "managerState")
	if !ok || state == nil {
		return nil
	}
	consumed, _ := state["consumed"].(bool)
	if !consumed {
		return nil
	}
	oldTopicID, _ := stringField(state, "topicId")
	if strings.TrimSpace(oldTopicID) == "" {
		return nil
	}

	checkBuilder := &queryBuilder{}
	oldTopicPlaceholder := checkBuilder.add(oldTopicID)
	scope := checkBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	var currentAgent sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT agent_id FROM topics WHERE id = %s AND %s LIMIT 1`,
		oldTopicPlaceholder, scope,
	), checkBuilder.args...).Scan(&currentAgent)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mapDBError("load goal management topic", ctx, err)
	}
	if err == nil && currentAgent.Valid && currentAgent.String == target.ID {
		return nil
	}

	title := "Goal management: " + goal.Title
	trigger := "goal_supervision"
	agentID := target.ID
	created, err := s.insertTopic(ctx, tx, "goal handoff management topic", CreateTopicInput{
		Title:   &title,
		AgentID: &agentID,
		Trigger: &trigger,
	}, now)
	if err != nil {
		return err
	}
	state["topicId"] = created.ID
	previous := make([]any, 0)
	if existing, ok := state["previousTopicIds"].([]any); ok {
		previous = append(previous, existing...)
	}
	found := false
	for _, value := range previous {
		if existingID, ok := value.(string); ok && existingID == oldTopicID {
			found = true
			break
		}
	}
	if !found {
		previous = append(previous, oldTopicID)
	}
	state["previousTopicIds"] = previous
	config["managerState"] = state
	return nil
}

// reassignGoalTasksTx mirrors GoalAssignmentService.reassignUnfinishedTasks:
// unfinished Tasks bound through goal_nodes follow the new executor, pinned to
// the target agent's model snapshot (or cleared when the agent has none).
func (s *TopicStore) reassignGoalTasksTx(
	ctx context.Context,
	tx *sql.Tx,
	goal goalHandoffRow,
	target batchMoveTargetAgent,
	now time.Time,
) error {
	listBuilder := &queryBuilder{}
	goalPlaceholder := listBuilder.add(goal.ID)
	taskScope := s.goalTaskOwnershipSQL(listBuilder, goal)
	query := fmt.Sprintf(`
		SELECT DISTINCT tasks.id
		FROM tasks
		INNER JOIN goal_nodes ON goal_nodes.task_id = tasks.id
		WHERE goal_nodes.goal_id = %s
		  AND goal_nodes.task_id IS NOT NULL
		  AND tasks.status NOT IN ('completed', 'canceled')
		  AND %s
		ORDER BY tasks.id`, goalPlaceholder, taskScope)
	rows, err := tx.QueryContext(ctx, query, listBuilder.args...)
	if err != nil {
		return mapDBError("list goal tasks for topic handoff", ctx, err)
	}
	taskIDs := make([]string, 0)
	for rows.Next() {
		var taskID string
		if scanErr := rows.Scan(&taskID); scanErr != nil {
			_ = rows.Close()
			return mapDBError("scan goal task for topic handoff", ctx, scanErr)
		}
		taskIDs = append(taskIDs, taskID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError("iterate goal tasks for topic handoff", ctx, err)
	}
	_ = rows.Close()
	if len(taskIDs) == 0 {
		return nil
	}

	var patchArg any
	hasModel := target.Model != nil && strings.TrimSpace(*target.Model) != "" &&
		target.Provider != nil && strings.TrimSpace(*target.Provider) != ""
	if hasModel {
		encoded, encErr := encodeJSONObjectArg(map[string]any{
			"model":    *target.Model,
			"provider": *target.Provider,
		})
		if encErr != nil {
			return invalidInputError("batch move topics", encErr.Error())
		}
		patchArg = encoded
	}
	for _, taskID := range taskIDs {
		b := &queryBuilder{}
		agentPlaceholder := b.add(target.ID)
		configExpr := `COALESCE(config, '{}'::jsonb) - 'model' - 'provider'`
		if hasModel {
			patchPlaceholder := b.add(patchArg)
			configExpr = fmt.Sprintf(`COALESCE(config, '{}'::jsonb) || %s::jsonb`, patchPlaceholder)
		}
		nowPlaceholder := b.add(now)
		idPlaceholder := b.add(taskID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE tasks SET assignee_agent_id = %s, config = %s, updated_at = %s
			WHERE id = %s`,
			agentPlaceholder, configExpr, nowPlaceholder, idPlaceholder,
		), b.args...); err != nil {
			return mapDBError("reassign goal task for topic handoff", ctx, err)
		}
	}
	return nil
}

func (s *TopicStore) goalTaskOwnershipSQL(b *queryBuilder, goal goalHandoffRow) string {
	goalWorkspace := ""
	if goal.WorkspaceID != nil {
		goalWorkspace = strings.TrimSpace(*goal.WorkspaceID)
	}
	if goalWorkspace != "" {
		ws := b.add(goalWorkspace)
		user := b.add(goal.UserID)
		return fmt.Sprintf(
			"(tasks.workspace_id = %s AND (tasks.visibility = 'public' OR tasks.created_by_user_id = %s) AND tasks.is_deleted IS NOT TRUE)",
			ws, user,
		)
	}
	user := b.add(goal.UserID)
	return fmt.Sprintf(
		"(tasks.created_by_user_id = %s AND tasks.workspace_id IS NULL AND tasks.is_deleted IS NOT TRUE)",
		user,
	)
}
