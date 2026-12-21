package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// CreateGoalNodeInput is the payload accepted by GoalStore.CreateNode.
type CreateGoalNodeInput struct {
	Kind             string
	Title            string
	Description      *string
	Status           *string
	Priority         *int32
	Confidence       *string
	CreatedByAgentID *string
	ScopeID          *string
	QuestionID       *string
	Reason           *string
}

// GoalNodeUpdate is the partial patch accepted by GoalStore.UpdateNode.
type GoalNodeUpdate struct {
	Title       Optional[*string]
	Description Optional[*string]
	Priority    Optional[*int32]
	Confidence  Optional[*string]
	Status      Optional[string]
	TaskID      Optional[*string]
	Reason      *string
}

// GoalEventCursor is the keyset continuation key of the audit trail.
type GoalEventCursor struct {
	CreatedAt time.Time
	ID        string
}

// GoalEventListOptions carries the filters and keyset cursor of ListEvents.
type GoalEventListOptions struct {
	Cursor     *GoalEventCursor
	EntityType *string
	EventType  *string
	Limit      int32
}

// GoalEventPage is one page of the goal audit trail.
type GoalEventPage struct {
	Events     []*GoalEventRecord
	NextCursor *GoalEventCursor
}

// CreateDecisionInput is the payload accepted by GoalStore.CreateDecision.
type CreateDecisionInput struct {
	Authority            string
	Question             string
	Options              any
	RecommendedOptionID  *string
	RequestedUserID      *string
	RequestedProjectRole *string
}

// GetGraph returns the graph snapshot of one visible goal, or (nil, nil) when
// the goal is absent or outside caller scope.
func (s *GoalStore) GetGraph(ctx context.Context, goalID string) (*GoalGraphSnapshot, error) {
	if err := s.ready("get goal graph"); err != nil {
		return nil, err
	}
	if err := contextError("get goal graph", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize get goal graph", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	goal, err := s.findGoalInScope(ctx, s.db, goalID)
	if err != nil {
		return nil, mapKnownGoalError("find goal for graph", ctx, err)
	}
	if goal == nil {
		return nil, nil
	}
	nodes, err := s.listGoalNodes(ctx, s.db, goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("list goal nodes", ctx, err)
	}
	edges, err := s.listGoalEdges(ctx, s.db, goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("list goal edges", ctx, err)
	}
	decisions, err := s.listGoalDecisions(ctx, s.db, goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("list goal decisions", ctx, err)
	}
	events, err := s.listRecentGoalEvents(ctx, s.db, goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("list goal events", ctx, err)
	}
	links, err := s.listGoalWorkVersions(ctx, s.db, goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("list goal work versions", ctx, err)
	}
	return &GoalGraphSnapshot{
		Goal:         goal,
		Nodes:        nodes,
		Edges:        edges,
		Decisions:    decisions,
		Events:       events,
		WorkVersions: links,
	}, nil
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (s *GoalStore) listGoalNodes(ctx context.Context, q queryer, goalID string) ([]*GoalNodeRecord, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_nodes
		WHERE goal_id = $1
		ORDER BY created_at ASC, id ASC`, goalNodeColumns), goalID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalNodeRecord, 0)
	for rows.Next() {
		rec, err := scanGoalNode(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func (s *GoalStore) listGoalEdges(ctx context.Context, q queryer, goalID string) ([]*GoalEdgeRecord, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_edges
		WHERE goal_id = $1
		ORDER BY created_at ASC, id ASC`, goalEdgeColumns), goalID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalEdgeRecord, 0)
	for rows.Next() {
		rec, err := scanGoalEdge(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func (s *GoalStore) listGoalDecisions(ctx context.Context, q queryer, goalID string) ([]*GoalDecisionRecord, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_node_decisions d
		INNER JOIN goal_nodes n ON d.node_id = n.id
		WHERE n.goal_id = $1
		ORDER BY d.created_at ASC, d.id ASC`,
		prefixColumns(goalDecisionColumns, "d")), goalID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalDecisionRecord, 0)
	for rows.Next() {
		rec, err := scanGoalDecision(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func (s *GoalStore) listRecentGoalEvents(ctx context.Context, q queryer, goalID string) ([]*GoalEventRecord, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_events
		WHERE goal_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, goalEventColumns), goalID, core.GoalGraphEventLimit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalEventRecord, 0)
	for rows.Next() {
		rec, err := scanGoalEvent(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func (s *GoalStore) listGoalWorkVersions(ctx context.Context, q queryer, goalID string) ([]*GoalWorkVersionLinkRecord, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s, v.work_id, w.type, v.version, v.title, v.identifier, v.status, v.url
		FROM goal_node_work_versions l
		INNER JOIN goal_nodes n ON l.node_id = n.id
		LEFT JOIN work_versions v ON v.id = l.work_version_id
		LEFT JOIN works w ON w.id = v.work_id
		WHERE n.goal_id = $1
		ORDER BY l.created_at ASC, l.id ASC`,
		prefixColumns(goalWorkVersionColumns, "l")), goalID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalWorkVersionLinkRecord, 0)
	for rows.Next() {
		var (
			rec        GoalWorkVersionLinkRecord
			workID     sql.NullString
			workType   sql.NullString
			version    sql.NullInt32
			title      sql.NullString
			identifier sql.NullString
			status     sql.NullString
			url        sql.NullString
		)
		if err := rows.Scan(
			&rec.ID, &rec.NodeID, &rec.WorkVersionID, &rec.Relation, &rec.CreatedAt,
			&workID, &workType, &version, &title, &identifier, &status, &url,
		); err != nil {
			return nil, err
		}
		rec.WorkID = nullableString(workID)
		rec.WorkType = nullableString(workType)
		rec.Version = nullableInt32(version)
		rec.Title = nullableString(title)
		rec.Identifier = nullableString(identifier)
		rec.Status = nullableString(status)
		rec.URL = nullableString(url)
		items = append(items, &rec)
	}
	return items, rows.Err()
}

func (s *GoalStore) lockGoalNode(
	ctx context.Context,
	tx *sql.Tx,
	goalID string,
	nodeID string,
) (*GoalNodeRecord, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil, ErrGoalNodeNotFound
	}
	if !isUUID(nodeID) {
		return nil, fmt.Errorf("%w: node id must be a UUID", ErrInvalidInput)
	}
	rec, err := scanGoalNode(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_nodes
		WHERE goal_id = $1 AND id = $2
		LIMIT 1
		FOR UPDATE`, goalNodeColumns), goalID, nodeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalNodeNotFound
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *GoalStore) nodeRefsForGoal(ctx context.Context, tx *sql.Tx, goalID string) ([]core.GoalGraphNodeRef, []core.GoalGraphEdgeRef, error) {
	nodes, err := s.listGoalNodes(ctx, tx, goalID)
	if err != nil {
		return nil, nil, err
	}
	edges, err := s.listGoalEdges(ctx, tx, goalID)
	if err != nil {
		return nil, nil, err
	}
	nodeRefs := make([]core.GoalGraphNodeRef, 0, len(nodes))
	for _, node := range nodes {
		nodeRefs = append(nodeRefs, core.GoalGraphNodeRef{ID: node.ID, Kind: node.Kind})
	}
	edgeRefs := make([]core.GoalGraphEdgeRef, 0, len(edges))
	for _, edge := range edges {
		edgeRefs = append(edgeRefs, core.GoalGraphEdgeRef{
			Kind: edge.Kind, SourceNodeID: edge.SourceNodeID, TargetNodeID: edge.TargetNodeID,
		})
	}
	return nodeRefs, edgeRefs, nil
}

func (s *GoalStore) createEdgeTx(
	ctx context.Context,
	tx *sql.Tx,
	goalID string,
	sourceNodeID string,
	targetNodeID string,
	kind string,
	actorID string,
) (*GoalEdgeRecord, error) {
	sourceNodeID = strings.TrimSpace(sourceNodeID)
	targetNodeID = strings.TrimSpace(targetNodeID)
	if sourceNodeID == "" || targetNodeID == "" {
		return nil, fmt.Errorf("%w: source_node_id and target_node_id are required", ErrGoalEdgeInvalid)
	}
	if !isUUID(sourceNodeID) || !isUUID(targetNodeID) {
		return nil, fmt.Errorf("%w: node ids must be UUIDs", ErrGoalEdgeInvalid)
	}
	if sourceNodeID == targetNodeID {
		return nil, fmt.Errorf("%w: edge nodes must be distinct", ErrGoalEdgeInvalid)
	}
	if !core.IsGoalEdgeKind(kind) {
		return nil, fmt.Errorf("%w: unsupported edge kind %q", ErrGoalEdgeInvalid, kind)
	}
	nodeRefs, edgeRefs, err := s.nodeRefsForGoal(ctx, tx, goalID)
	if err != nil {
		return nil, err
	}
	foundSource, foundTarget := false, false
	for _, node := range nodeRefs {
		if node.ID == sourceNodeID {
			foundSource = true
		}
		if node.ID == targetNodeID {
			foundTarget = true
		}
	}
	if !foundSource || !foundTarget {
		return nil, ErrGoalEdgeNotFound
	}
	if err := core.ValidateContainerEdge(nodeRefs, edgeRefs, sourceNodeID, targetNodeID, kind); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGoalEdgeInvalid, err)
	}
	edge, err := scanGoalEdge(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_edges (goal_id, source_node_id, target_node_id, kind)
		VALUES ($1, $2, $3, $4)
		RETURNING %s`, goalEdgeColumns),
		goalID, sourceNodeID, targetNodeID, kind))
	if err != nil {
		return nil, err
	}
	if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
		EventType:  "linked",
		EntityType: "edge",
		EntityID:   edge.ID,
		ActorType:  "user",
		ActorID:    &actorID,
	}); err != nil {
		return nil, err
	}
	return edge, nil
}

// CreateNode inserts one graph node and its created event, plus optional
// contains/answers edges seeded by scope_id/question_id.
func (s *GoalStore) CreateNode(
	ctx context.Context,
	goalID string,
	input CreateGoalNodeInput,
) (*GoalNodeRecord, error) {
	if err := s.ready("create goal node"); err != nil {
		return nil, err
	}
	if err := contextError("create goal node", ctx); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: node title is required", ErrInvalidInput)
	}
	if !core.IsGoalNodeKind(input.Kind) {
		return nil, fmt.Errorf("%w: unsupported goal node kind %q", ErrInvalidInput, input.Kind)
	}
	status := "proposed"
	if input.Status != nil {
		status = strings.TrimSpace(*input.Status)
	} else {
		status = "proposed"
	}
	if !core.IsGoalNodeStatus(status) {
		return nil, fmt.Errorf("%w: unsupported goal node status %q", ErrInvalidInput, status)
	}
	var confidence *string
	if input.Confidence != nil {
		normalized, err := core.NormalizeGoalConfidence(*input.Confidence)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		confidence = &normalized
	}
	scopeID := trimOptionalString(input.ScopeID)
	questionID := trimOptionalString(input.QuestionID)
	if input.Kind == core.GoalNodeExperiment && questionID == nil {
		return nil, fmt.Errorf("%w: an experiment must answer a question", ErrInvalidInput)
	}
	if input.Kind != core.GoalNodeExperiment && questionID != nil {
		return nil, fmt.Errorf("%w: only experiments can answer questions", ErrInvalidInput)
	}
	if scopeID != nil && !isUUID(*scopeID) {
		return nil, fmt.Errorf("%w: scope_id must be a UUID", ErrInvalidInput)
	}
	if questionID != nil && !isUUID(*questionID) {
		return nil, fmt.Errorf("%w: question_id must be a UUID", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create goal node transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize create goal node", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.lockGoalInScope(ctx, tx, goalID); err != nil {
		return nil, mapKnownGoalError("lock goal for create node", ctx, err)
	}

	var createdByUser *string
	actorType := "user"
	actorID := s.userID
	if input.CreatedByAgentID != nil {
		agentID := strings.TrimSpace(*input.CreatedByAgentID)
		if agentID == "" {
			return nil, fmt.Errorf("%w: created_by_agent_id must not be blank", ErrInvalidInput)
		}
		actorType = "agent"
		actorID = agentID
	} else {
		createdByUser = &s.userID
	}
	priority := int32(0)
	if input.Priority != nil {
		priority = *input.Priority
	}
	now := s.now()
	node, err := scanGoalNode(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_nodes (
			goal_id, kind, status, title, description, priority, confidence,
			created_by_user_id, created_by_agent_id, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $10)
		RETURNING %s`, goalNodeColumns),
		goalID,
		input.Kind,
		status,
		title,
		nullableStringArg(trimOptionalString(input.Description)),
		priority,
		nullableStringArg(confidence),
		nullableStringArg(createdByUser),
		nullableStringArg(trimOptionalString(input.CreatedByAgentID)),
		now,
	))
	if err != nil {
		return nil, mapKnownGoalError("create goal node", ctx, err)
	}
	if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
		EventType:  "created",
		EntityType: "node",
		EntityID:   node.ID,
		ActorType:  actorType,
		ActorID:    &actorID,
		Reason:     trimOptionalString(input.Reason),
	}); err != nil {
		return nil, mapKnownGoalError("append goal node created event", ctx, err)
	}
	eventActor := s.userID
	if scopeID != nil {
		if _, err := s.createEdgeTx(ctx, tx, goalID, *scopeID, node.ID, core.GoalEdgeContains, eventActor); err != nil {
			return nil, mapKnownGoalError("create scope contains edge", ctx, err)
		}
	}
	if questionID != nil {
		if _, err := s.createEdgeTx(ctx, tx, goalID, node.ID, *questionID, core.GoalEdgeAnswers, eventActor); err != nil {
			return nil, mapKnownGoalError("create question answers edge", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create goal node", ctx, err)
	}
	return node, nil
}

func (s *GoalStore) taskAccessible(ctx context.Context, tx *sql.Tx, taskID string) (bool, error) {
	b := &goalSQLBuilder{}
	var where string
	if s.workspaceID != "" {
		ws := b.bind(s.workspaceID)
		user := b.bind(s.userID)
		where = fmt.Sprintf("(workspace_id = %s AND (visibility IS NULL OR visibility = 'public' OR created_by_user_id = %s) AND is_deleted IS NOT TRUE)", ws, user)
	} else {
		user := b.bind(s.userID)
		where = fmt.Sprintf("(created_by_user_id = %s AND workspace_id IS NULL AND is_deleted IS NOT TRUE)", user)
	}
	idExpr := b.bind(strings.TrimSpace(taskID))
	var found int
	err := tx.QueryRowContext(ctx, fmt.Sprintf("SELECT 1 FROM tasks WHERE id = %s AND %s LIMIT 1", idExpr, where), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// UpdateNode patches one node and records the resulting audit events.
func (s *GoalStore) UpdateNode(
	ctx context.Context,
	goalID string,
	nodeID string,
	patch GoalNodeUpdate,
) (*GoalNodeRecord, error) {
	if err := s.ready("update goal node"); err != nil {
		return nil, err
	}
	if err := contextError("update goal node", ctx); err != nil {
		return nil, err
	}
	if patch.Title.Set {
		value := trimOptionalString(patch.Title.Value)
		if value == nil {
			return nil, fmt.Errorf("%w: node title must not be empty", ErrInvalidInput)
		}
		patch.Title = SetOptional(value)
	}
	if patch.Description.Set {
		patch.Description = SetOptional(trimOptionalString(patch.Description.Value))
	}
	if patch.Confidence.Set {
		if patch.Confidence.Value == nil {
			patch.Confidence = ClearOptional[*string]()
		} else {
			normalized, err := core.NormalizeGoalConfidence(*patch.Confidence.Value)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
			}
			patch.Confidence = SetOptional(&normalized)
		}
	}
	if patch.Status.Set && !core.IsGoalNodeStatus(patch.Status.Value) {
		return nil, fmt.Errorf("%w: unsupported goal node status %q", ErrInvalidInput, patch.Status.Value)
	}
	if patch.TaskID.Set {
		patch.TaskID = SetOptional(trimOptionalString(patch.TaskID.Value))
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update goal node transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize update goal node", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.lockGoalInScope(ctx, tx, goalID); err != nil {
		return nil, mapKnownGoalError("lock goal for update node", ctx, err)
	}
	current, err := s.lockGoalNode(ctx, tx, goalID, nodeID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal node", ctx, err)
	}

	now := s.now()
	actorID := s.userID
	statusExplicit := patch.Status.Set && patch.Status.Value != current.Status
	if statusExplicit {
		if current.Status == "retired" && patch.Status.Value != "retired" {
			return nil, fmt.Errorf("%w: retired node status is final", ErrInvalidInput)
		}
	}
	bindTask := patch.TaskID.Set && patch.TaskID.Value != nil
	if bindTask {
		if current.Kind != "task" {
			return nil, fmt.Errorf("%w: only task nodes can bind a task", ErrInvalidInput)
		}
		if core.IsGoalNodeTerminalStatus(current.Status) {
			return nil, fmt.Errorf("%w: a terminal node cannot bind a task", ErrInvalidInput)
		}
		if current.TaskID != nil && *current.TaskID != *patch.TaskID.Value {
			return nil, ErrGoalNodeConflict
		}
		accessible, err := s.taskAccessible(ctx, tx, *patch.TaskID.Value)
		if err != nil {
			return nil, mapKnownGoalError("authorize node task", ctx, err)
		}
		if !accessible {
			return nil, ErrTaskNotFound
		}
	}

	b := &goalSQLBuilder{}
	sets := []string{fmt.Sprintf("updated_at = %s", b.bind(now))}
	updatedFields := false
	if patch.Title.Set {
		sets = append(sets, fmt.Sprintf("title = %s", b.bind(patch.Title.Value)))
		updatedFields = true
	}
	if patch.Description.Set {
		sets = append(sets, fmt.Sprintf("description = %s", b.bind(nullableStringArg(patch.Description.Value))))
		updatedFields = true
	}
	if patch.Priority.Set {
		sets = append(sets, fmt.Sprintf("priority = %s", b.bind(patch.Priority.Value)))
		updatedFields = true
	}
	if patch.Confidence.Set {
		sets = append(sets, fmt.Sprintf("confidence = %s", b.bind(nullableStringArg(patch.Confidence.Value))))
		updatedFields = true
	}
	effectiveStatus := current.Status
	if statusExplicit {
		effectiveStatus = patch.Status.Value
	} else if bindTask && current.TaskID == nil {
		effectiveStatus = "active"
	}
	statusChanged := effectiveStatus != current.Status
	if statusChanged {
		var resolvedAt any
		if effectiveStatus == "resolved" {
			resolvedAt = now
		}
		sets = append(sets, fmt.Sprintf("status = %s", b.bind(effectiveStatus)))
		sets = append(sets, fmt.Sprintf("resolved_at = %s", b.bind(resolvedAt)))
		updatedFields = true
	}
	if patch.TaskID.Set {
		sets = append(sets, fmt.Sprintf("task_id = %s", b.bind(nullableStringArg(patch.TaskID.Value))))
		updatedFields = true
	}
	if !updatedFields && !bindTask {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit update goal node", ctx, err)
		}
		return current, nil
	}
	idExpr := b.bind(current.ID)
	node, err := scanGoalNode(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goal_nodes SET %s
		WHERE goal_id = %s AND id = %s
		RETURNING %s`, strings.Join(sets, ", "), b.bind(goalID), idExpr, goalNodeColumns),
		b.args...,
	))
	if err != nil {
		return nil, mapKnownGoalError("update goal node", ctx, err)
	}

	if statusChanged {
		eventType := "updated"
		switch effectiveStatus {
		case "active":
			eventType = "activated"
		case "resolved":
			eventType = "resolved"
		case "rejected":
			eventType = "rejected"
		case "retired":
			eventType = "retired"
		}
		if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
			EventType:  eventType,
			EntityType: "node",
			EntityID:   node.ID,
			ActorType:  "user",
			ActorID:    &actorID,
			TaskID:     node.TaskID,
			Reason:     trimOptionalString(patch.Reason),
		}); err != nil {
			return nil, mapKnownGoalError("append node status event", ctx, err)
		}
		if effectiveStatus == "retired" && node.TaskID != nil {
			if _, err := tx.ExecContext(ctx, `
				SELECT id FROM acceptances
				WHERE subject_type = 'task' AND subject_id = $1
				FOR UPDATE`, *node.TaskID); err != nil {
				return nil, mapKnownGoalError("lock node task acceptances", ctx, err)
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE acceptances
				SET status = 'closed', completed_at = $2
				WHERE subject_type = 'task' AND subject_id = $1
					AND status IN ('pending', 'planned', 'delivered', 'errored', 'rejected')`,
				*node.TaskID, now); err != nil {
				return nil, mapKnownGoalError("close node task acceptances", ctx, err)
			}
		}
	}
	if bindTask && current.TaskID == nil {
		if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
			EventType:  "linked",
			EntityType: "task",
			EntityID:   *node.TaskID,
			ActorType:  "user",
			ActorID:    &actorID,
			TaskID:     node.TaskID,
		}); err != nil {
			return nil, mapKnownGoalError("append node task linked event", ctx, err)
		}
	} else if updatedFields && !statusChanged {
		reason := trimOptionalString(patch.Reason)
		if reason == nil {
			reason = stringPtr("Node updated")
		}
		if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
			EventType:  "updated",
			EntityType: "node",
			EntityID:   node.ID,
			ActorType:  "user",
			ActorID:    &actorID,
			TaskID:     node.TaskID,
			Reason:     reason,
		}); err != nil {
			return nil, mapKnownGoalError("append node updated event", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update goal node", ctx, err)
	}
	return node, nil
}

// DeleteNodes removes unbound nodes from a draft goal and every edge touching
// them (baseline GoalGraphModel.removeDraftNodes).
func (s *GoalStore) DeleteNodes(
	ctx context.Context,
	goalID string,
	nodeIDs []string,
	reason *string,
) (int64, error) {
	if err := s.ready("delete goal nodes"); err != nil {
		return 0, err
	}
	if err := contextError("delete goal nodes", ctx); err != nil {
		return 0, err
	}
	cleaned := make([]string, 0, len(nodeIDs))
	seen := make(map[string]struct{})
	for _, raw := range nodeIDs {
		id := strings.TrimSpace(raw)
		if id == "" || !isUUID(id) {
			return 0, fmt.Errorf("%w: node ids must be UUIDs", ErrInvalidInput)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete goal nodes transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize delete goal nodes", ctx, s.authorize(ctx, tx, true)); err != nil {
		return 0, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return 0, mapKnownGoalError("lock goal for delete nodes", ctx, err)
	}
	if goal.Status != "draft" {
		return 0, ErrGoalNodeDeleteBlocked
	}
	b := &goalSQLBuilder{}
	goalExpr := b.bind(goal.ID)
	placeholders := make([]string, 0, len(cleaned))
	for _, id := range cleaned {
		placeholders = append(placeholders, b.bind(id))
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		DELETE FROM goal_nodes
		WHERE goal_id = %s AND id IN (%s) AND task_id IS NULL
		RETURNING id::text`, goalExpr, strings.Join(placeholders, ", ")), b.args...)
	if err != nil {
		return 0, mapKnownGoalError("delete goal nodes", ctx, err)
	}
	deletedIDs := make([]string, 0, len(cleaned))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, mapKnownGoalError("scan deleted goal node", ctx, err)
		}
		deletedIDs = append(deletedIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, mapKnownGoalError("iterate deleted goal nodes", ctx, err)
	}
	rows.Close()
	if len(deletedIDs) != len(cleaned) {
		return 0, ErrGoalNodeDeleteBlocked
	}
	actorID := s.userID
	for _, id := range deletedIDs {
		if _, err := insertGoalEvent(ctx, tx, goal.ID, goalEventInput{
			EventType:  "unlinked",
			EntityType: "node",
			EntityID:   id,
			ActorType:  "user",
			ActorID:    &actorID,
			Reason:     trimOptionalString(reason),
		}); err != nil {
			return 0, mapKnownGoalError("append node unlinked event", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete goal nodes", ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

// CreateEdge inserts one directed edge between two nodes of the same visible
// goal, enforcing the container-edge rules.
func (s *GoalStore) CreateEdge(
	ctx context.Context,
	goalID string,
	sourceNodeID string,
	targetNodeID string,
	kind string,
) (*GoalEdgeRecord, error) {
	if err := s.ready("create goal edge"); err != nil {
		return nil, err
	}
	if err := contextError("create goal edge", ctx); err != nil {
		return nil, err
	}
	if !core.IsWritableGoalEdgeKind(kind) {
		return nil, fmt.Errorf("%w: edge kind %q is not writable", ErrGoalEdgeInvalid, kind)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create goal edge transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize create goal edge", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for create edge", ctx, err)
	}
	edge, err := s.createEdgeTx(ctx, tx, goal.ID, sourceNodeID, targetNodeID, kind, s.userID)
	if err != nil {
		return nil, mapKnownGoalError("create goal edge", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create goal edge", ctx, err)
	}
	return edge, nil
}

// DeleteEdges removes draft-only edges matching source/target (and optional
// kind) and appends unlinked events (baseline GoalGraphModel.removeDraftEdges).
func (s *GoalStore) DeleteEdges(
	ctx context.Context,
	goalID string,
	sourceNodeID string,
	targetNodeID string,
	kind *string,
	reason *string,
) ([]string, error) {
	if err := s.ready("delete goal edges"); err != nil {
		return nil, err
	}
	if err := contextError("delete goal edges", ctx); err != nil {
		return nil, err
	}
	sourceNodeID = strings.TrimSpace(sourceNodeID)
	targetNodeID = strings.TrimSpace(targetNodeID)
	if !isUUID(sourceNodeID) || !isUUID(targetNodeID) {
		return nil, fmt.Errorf("%w: node ids must be UUIDs", ErrGoalEdgeInvalid)
	}
	if kind != nil {
		trimmed := strings.TrimSpace(*kind)
		if !core.IsWritableGoalEdgeKind(trimmed) {
			return nil, fmt.Errorf("%w: edge kind %q is not writable", ErrGoalEdgeInvalid, trimmed)
		}
		kind = &trimmed
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin delete goal edges transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize delete goal edges", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for delete edges", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal edges", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return nil, err
	}
	if goal.Status != "draft" {
		return nil, ErrGoalEdgeDeleteBlocked
	}
	b := &goalSQLBuilder{}
	conditions := []string{
		"goal_id = " + b.bind(goal.ID),
		"source_node_id = " + b.bind(sourceNodeID),
		"target_node_id = " + b.bind(targetNodeID),
	}
	if kind != nil {
		conditions = append(conditions, "kind = "+b.bind(*kind))
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		DELETE FROM goal_edges
		WHERE %s
		RETURNING id::text`, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return nil, mapKnownGoalError("delete goal edges", ctx, err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, mapKnownGoalError("scan deleted goal edge", ctx, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapKnownGoalError("iterate deleted goal edges", ctx, err)
	}
	rows.Close()
	if len(ids) == 0 {
		return nil, ErrGoalEdgeNotFound
	}
	actorID := s.userID
	for _, id := range ids {
		if _, err := insertGoalEvent(ctx, tx, goal.ID, goalEventInput{
			EventType:  "unlinked",
			EntityType: "edge",
			EntityID:   id,
			ActorType:  "user",
			ActorID:    &actorID,
			Reason:     trimOptionalString(reason),
		}); err != nil {
			return nil, mapKnownGoalError("append edge unlinked event", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit delete goal edges", ctx, err)
	}
	return ids, nil
}

func (s *GoalStore) workVersionAccessible(ctx context.Context, tx *sql.Tx, workVersionID string) (bool, error) {
	b := &goalSQLBuilder{}
	var ownership string
	if s.workspaceID != "" {
		ws := b.bind(s.workspaceID)
		user := b.bind(s.userID)
		ownership = fmt.Sprintf("(w.workspace_id = %s AND (w.visibility IS NULL OR w.visibility = 'public' OR w.user_id = %s) AND w.is_deleted IS NOT TRUE)", ws, user)
	} else {
		user := b.bind(s.userID)
		ownership = fmt.Sprintf("(w.user_id = %s AND w.workspace_id IS NULL AND w.is_deleted IS NOT TRUE)", user)
	}
	idExpr := b.bind(workVersionID)
	var found int
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT 1 FROM work_versions wv
		INNER JOIN works w ON w.id = wv.work_id
		WHERE wv.id = %s AND %s
		LIMIT 1`, idExpr, ownership), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// AttachWorkVersion pins an immutable Work version to a graph node.
func (s *GoalStore) AttachWorkVersion(
	ctx context.Context,
	goalID string,
	nodeID string,
	workVersionID string,
	relation string,
) (*GoalWorkVersionLinkRecord, error) {
	if err := s.ready("attach goal work version"); err != nil {
		return nil, err
	}
	if err := contextError("attach goal work version", ctx); err != nil {
		return nil, err
	}
	if !core.IsGoalNodeWorkVersionRelation(relation) {
		return nil, fmt.Errorf("%w: invalid work version relation %q", ErrInvalidInput, relation)
	}
	if !isUUID(strings.TrimSpace(workVersionID)) || !isUUID(strings.TrimSpace(nodeID)) {
		return nil, fmt.Errorf("%w: node and work version ids must be UUIDs", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin attach goal work version transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize attach goal work version", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.lockGoalInScope(ctx, tx, goalID); err != nil {
		return nil, mapKnownGoalError("lock goal for attach work version", ctx, err)
	}
	node, err := s.lockGoalNode(ctx, tx, goalID, nodeID)
	if err != nil {
		return nil, mapKnownGoalError("lock node for attach work version", ctx, err)
	}
	accessible, err := s.workVersionAccessible(ctx, tx, strings.TrimSpace(workVersionID))
	if err != nil {
		return nil, mapKnownGoalError("authorize work version", ctx, err)
	}
	if !accessible {
		return nil, ErrGoalWorkVersionNotFound
	}
	link, err := scanGoalWorkVersion(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_node_work_versions (node_id, work_version_id, relation)
		VALUES ($1, $2, $3)
		RETURNING %s`, goalWorkVersionColumns),
		node.ID, strings.TrimSpace(workVersionID), relation))
	if err != nil {
		return nil, mapKnownGoalError("attach work version", ctx, err)
	}
	actorID := s.userID
	if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
		EventType:  "updated",
		EntityType: "node",
		EntityID:   node.ID,
		ActorType:  "user",
		ActorID:    &actorID,
		TaskID:     node.TaskID,
		Reason:     stringPtr(fmt.Sprintf("Attached Work version %s as %s", strings.TrimSpace(workVersionID), relation)),
	}); err != nil {
		return nil, mapKnownGoalError("append work version event", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit attach goal work version", ctx, err)
	}
	return link, nil
}

// CreateDecision inserts the single decision row of a decision node.
func (s *GoalStore) CreateDecision(
	ctx context.Context,
	goalID string,
	nodeID string,
	input CreateDecisionInput,
) (*GoalDecisionRecord, error) {
	if err := s.ready("create goal decision"); err != nil {
		return nil, err
	}
	if err := contextError("create goal decision", ctx); err != nil {
		return nil, err
	}
	if !core.IsGoalDecisionAuthority(input.Authority) {
		return nil, fmt.Errorf("%w: invalid decision authority %q", ErrGoalDecisionInvalid, input.Authority)
	}
	question := strings.TrimSpace(input.Question)
	if question == "" {
		return nil, fmt.Errorf("%w: decision question is required", ErrGoalDecisionInvalid)
	}
	if !isUUID(strings.TrimSpace(nodeID)) {
		return nil, fmt.Errorf("%w: node id must be a UUID", ErrInvalidInput)
	}
	var optionsArg any
	if input.Options != nil {
		encoded, err := jsonArg(input.Options)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrGoalDecisionInvalid, err)
		}
		optionsArg = encoded
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create goal decision transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize create goal decision", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.lockGoalInScope(ctx, tx, goalID); err != nil {
		return nil, mapKnownGoalError("lock goal for create decision", ctx, err)
	}
	var nodeKind string
	err = tx.QueryRowContext(ctx, `
		SELECT kind FROM goal_nodes WHERE goal_id = $1 AND id = $2 LIMIT 1 FOR UPDATE`,
		goalID, strings.TrimSpace(nodeID)).Scan(&nodeKind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalDecisionNotFound
	}
	if err != nil {
		return nil, mapKnownGoalError("load decision node", ctx, err)
	}
	if nodeKind != core.GoalNodeDecision {
		return nil, fmt.Errorf("%w: a decision can only attach to a decision node", ErrGoalDecisionInvalid)
	}
	decision, err := scanGoalDecision(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_node_decisions (
			node_id, authority, question, options, recommended_option_id,
			requested_user_id, requested_project_role
		) VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7)
		RETURNING %s`, goalDecisionColumns),
		strings.TrimSpace(nodeID),
		input.Authority,
		question,
		optionsArg,
		nullableStringArg(trimOptionalString(input.RecommendedOptionID)),
		nullableStringArg(trimOptionalString(input.RequestedUserID)),
		nullableStringArg(trimOptionalString(input.RequestedProjectRole)),
	))
	if err != nil {
		return nil, mapKnownGoalError("create goal decision", ctx, err)
	}
	actorID := s.userID
	if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
		EventType:  "created",
		EntityType: "decision",
		EntityID:   decision.ID,
		ActorType:  "user",
		ActorID:    &actorID,
	}); err != nil {
		return nil, mapKnownGoalError("append decision created event", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create goal decision", ctx, err)
	}
	return decision, nil
}

func (s *GoalStore) lockPendingDecision(
	ctx context.Context,
	tx *sql.Tx,
	goalID string,
	decisionID string,
) (*GoalDecisionRecord, error) {
	decisionID = strings.TrimSpace(decisionID)
	if decisionID == "" || !isUUID(decisionID) {
		return nil, fmt.Errorf("%w: decision id must be a UUID", ErrInvalidInput)
	}
	decision, err := scanGoalDecision(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_node_decisions d
		INNER JOIN goal_nodes n ON d.node_id = n.id
		WHERE d.id = $1 AND d.status = 'pending' AND n.goal_id = $2
		LIMIT 1
		FOR UPDATE OF d`, prefixColumns(goalDecisionColumns, "d")),
		decisionID, goalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalDecisionNotFound
	}
	if err != nil {
		return nil, err
	}
	return decision, nil
}

func settleGoalDecisionBriefs(ctx context.Context, tx *sql.Tx, decisionID, action string, comment *string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE briefs
		SET resolved_action = $1, resolved_at = $2, resolved_comment = $3
		WHERE resolved_at IS NULL
			AND metadata -> 'goal' ->> 'decisionId' = $4`,
		action, time.Now(), nullableStringArg(comment), decisionID)
	return err
}

// ResolveDecision resolves a pending decision and marks its node resolved.
func (s *GoalStore) ResolveDecision(
	ctx context.Context,
	goalID string,
	decisionID string,
	optionID string,
	resolution *string,
) (*GoalDecisionRecord, error) {
	if err := s.ready("resolve goal decision"); err != nil {
		return nil, err
	}
	if err := contextError("resolve goal decision", ctx); err != nil {
		return nil, err
	}
	optionID = strings.TrimSpace(optionID)
	if optionID == "" {
		return nil, fmt.Errorf("%w: option_id is required", ErrGoalDecisionInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin resolve goal decision transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize resolve goal decision", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.lockGoalInScope(ctx, tx, goalID); err != nil {
		return nil, mapKnownGoalError("lock goal for resolve decision", ctx, err)
	}
	current, err := s.lockPendingDecision(ctx, tx, goalID, decisionID)
	if err != nil {
		return nil, mapKnownGoalError("lock pending decision", ctx, err)
	}
	now := s.now()
	decision, err := scanGoalDecision(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goal_node_decisions
		SET resolution = $1, resolved_at = $2, resolved_by_user_id = $3,
			resolved_option_id = $4, status = 'resolved', updated_at = $2
		WHERE id = $5 AND status = 'pending'
		RETURNING %s`, goalDecisionColumns),
		nullableStringArg(trimOptionalString(resolution)),
		now,
		s.userID,
		optionID,
		current.ID,
	))
	if err != nil {
		return nil, mapKnownGoalError("resolve goal decision", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE goal_nodes SET resolved_at = $1, status = 'resolved', updated_at = $1
		WHERE id = $2`, now, decision.NodeID); err != nil {
		return nil, mapKnownGoalError("resolve decision node", ctx, err)
	}
	actorID := s.userID
	if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
		EventType:  "resolved",
		EntityType: "decision",
		EntityID:   decision.ID,
		ActorType:  "user",
		ActorID:    &actorID,
		Reason:     trimOptionalString(resolution),
	}); err != nil {
		return nil, mapKnownGoalError("append decision resolved event", ctx, err)
	}
	if err := settleGoalDecisionBriefs(ctx, tx, decision.ID, optionID, trimOptionalString(resolution)); err != nil {
		return nil, mapKnownGoalError("settle decision briefs", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit resolve goal decision", ctx, err)
	}
	return decision, nil
}

// CancelDecision cancels a pending decision and retires its node.
func (s *GoalStore) CancelDecision(
	ctx context.Context,
	goalID string,
	decisionID string,
	reason *string,
) (*GoalDecisionRecord, error) {
	if err := s.ready("cancel goal decision"); err != nil {
		return nil, err
	}
	if err := contextError("cancel goal decision", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin cancel goal decision transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize cancel goal decision", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.lockGoalInScope(ctx, tx, goalID); err != nil {
		return nil, mapKnownGoalError("lock goal for cancel decision", ctx, err)
	}
	current, err := s.lockPendingDecision(ctx, tx, goalID, decisionID)
	if err != nil {
		return nil, mapKnownGoalError("lock pending decision", ctx, err)
	}
	now := s.now()
	decision, err := scanGoalDecision(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goal_node_decisions
		SET canceled_at = $1, status = 'canceled', updated_at = $1
		WHERE id = $2 AND status = 'pending'
		RETURNING %s`, goalDecisionColumns),
		now, current.ID,
	))
	if err != nil {
		return nil, mapKnownGoalError("cancel goal decision", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE goal_nodes SET status = 'retired', updated_at = $1
		WHERE id = $2`, now, decision.NodeID); err != nil {
		return nil, mapKnownGoalError("retire decision node", ctx, err)
	}
	actorID := s.userID
	if _, err := insertGoalEvent(ctx, tx, goalID, goalEventInput{
		EventType:  "retired",
		EntityType: "decision",
		EntityID:   decision.ID,
		ActorType:  "user",
		ActorID:    &actorID,
		Reason:     trimOptionalString(reason),
	}); err != nil {
		return nil, mapKnownGoalError("append decision retired event", ctx, err)
	}
	if err := settleGoalDecisionBriefs(ctx, tx, decision.ID, "canceled", trimOptionalString(reason)); err != nil {
		return nil, mapKnownGoalError("settle decision briefs", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit cancel goal decision", ctx, err)
	}
	return decision, nil
}

// ListEvents returns one page of a visible goal's audit trail newest first,
// keyset-paged over (created_at truncated to milliseconds, id).
func (s *GoalStore) ListEvents(
	ctx context.Context,
	goalID string,
	options GoalEventListOptions,
) (*GoalEventPage, error) {
	if err := s.ready("list goal events"); err != nil {
		return nil, err
	}
	if err := contextError("list goal events", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize list goal events", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	goal, err := s.findGoalInScope(ctx, s.db, goalID)
	if err != nil {
		return nil, mapKnownGoalError("find goal for events", ctx, err)
	}
	if goal == nil {
		return nil, ErrGoalNotFound
	}
	limit, err := core.NormalizeGoalEventLimit(options.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if options.EntityType != nil && !core.IsGoalEventEntityType(*options.EntityType) {
		return nil, fmt.Errorf("%w: unsupported entity type %q", ErrInvalidInput, *options.EntityType)
	}
	if options.EventType != nil && !core.IsGoalEventType(*options.EventType) {
		return nil, fmt.Errorf("%w: unsupported event type %q", ErrInvalidInput, *options.EventType)
	}
	b := &goalSQLBuilder{}
	conditions := []string{"goal_id = " + b.bind(goal.ID)}
	if options.EntityType != nil {
		conditions = append(conditions, "entity_type = "+b.bind(*options.EntityType))
	}
	if options.EventType != nil {
		conditions = append(conditions, "event_type = "+b.bind(*options.EventType))
	}
	if options.Cursor != nil {
		ts := b.bind(options.Cursor.CreatedAt.UTC())
		id := b.bind(options.Cursor.ID)
		conditions = append(conditions, fmt.Sprintf(`(
			date_trunc('milliseconds', created_at) < %s
			OR (date_trunc('milliseconds', created_at) = %s AND id < %s::uuid)
		)`, ts, ts, id))
	}
	limitExpr := b.bind(limit + 1)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_events
		WHERE %s
		ORDER BY date_trunc('milliseconds', created_at) DESC, id DESC
		LIMIT %s`, goalEventColumns, strings.Join(conditions, " AND "), limitExpr), b.args...)
	if err != nil {
		return nil, mapKnownGoalError("list goal events", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	events := make([]*GoalEventRecord, 0, limit)
	for rows.Next() {
		rec, err := scanGoalEvent(rows)
		if err != nil {
			return nil, mapKnownGoalError("scan goal event", ctx, err)
		}
		events = append(events, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownGoalError("iterate goal events", ctx, err)
	}
	page := &GoalEventPage{Events: events}
	if len(events) > limit {
		page.Events = events[:limit]
		last := page.Events[len(page.Events)-1]
		page.NextCursor = &GoalEventCursor{
			CreatedAt: last.CreatedAt.UTC().Truncate(time.Millisecond),
			ID:        last.ID,
		}
	}
	return page, nil
}
