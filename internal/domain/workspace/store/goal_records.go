package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const goalColumns = `id, user_id, workspace_id, agent_id, project_id, title,
	requirement, max_rounds, max_total_cost::text, status, subject_type,
	subject_id, started_at, completed_at, created_at, updated_at, config,
	deleted_at, is_deleted, visibility, archived_at`

const goalNodeColumns = `id::text, goal_id, kind, status, title, description,
	task_id, priority, confidence::text, created_by_user_id,
	created_by_agent_id, resolved_at, accessed_at, created_at, updated_at`

const goalEdgeColumns = `id::text, goal_id, source_node_id::text,
	target_node_id::text, kind, created_at`

const goalDecisionColumns = `id::text, node_id::text, authority, status,
	question, options, recommended_option_id, requested_user_id,
	requested_project_role, resolved_option_id, resolution, resolved_by_user_id,
	resolved_by_agent_id, resolved_at, canceled_at, accessed_at, created_at,
	updated_at`

const goalEventColumns = `id::text, goal_id, event_type, entity_type,
	entity_id, actor_type, actor_id, task_id, operation_id, reason, created_at`

const goalWorkVersionColumns = `id::text, node_id::text, work_version_id::text,
	relation, created_at`

const goalShareColumns = `id, goal_id, user_id, workspace_id, page_view_count,
	config, metadata, visibility, accessed_at, created_at, updated_at`

const goalSubscriptionColumns = `id::text, goal_id, widget_id::text,
	metric_id, user_id, workspace_id, enabled, confirmed_version_id::text,
	binding_revision, binding, wake_condition, freshness_policy, cursor,
	accessed_at, created_at, updated_at`

const goalTraceColumns = `goal_id, trace_s3_key, started_at, completed_at,
	final_status, advances_total, ticks_total, advances_by_trigger,
	advances_by_outcome, ticks_by_branch, total_cost::text, work_operations,
	nodes_total, work_resolved, work_retired, findings_total, gates_opened,
	gates_resolved, human_waiting_ms, created_at, updated_at`

// GoalRecord mirrors one row of public.goals.
type GoalRecord struct {
	ID           string
	UserID       string
	WorkspaceID  *string
	AgentID      *string
	ProjectID    *string
	Title        string
	Requirement  *string
	MaxRounds    *int32
	MaxTotalCost *string
	Status       string
	SubjectType  *string
	SubjectID    *string
	StartedAt    *time.Time
	CompletedAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Config       map[string]any
	DeletedAt    *time.Time
	IsDeleted    *bool
	Visibility   string
	ArchivedAt   *time.Time
}

// GoalNodeRecord mirrors one row of public.goal_nodes.
type GoalNodeRecord struct {
	ID               string
	GoalID           string
	Kind             string
	Status           string
	Title            string
	Description      *string
	TaskID           *string
	Priority         int32
	Confidence       *string
	CreatedByUserID  *string
	CreatedByAgentID *string
	ResolvedAt       *time.Time
	AccessedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// GoalEdgeRecord mirrors one row of public.goal_edges.
type GoalEdgeRecord struct {
	ID           string
	GoalID       string
	SourceNodeID string
	TargetNodeID string
	Kind         string
	CreatedAt    time.Time
}

// GoalDecisionRecord mirrors one row of public.goal_node_decisions.
type GoalDecisionRecord struct {
	ID                   string
	NodeID               string
	Authority            string
	Status               string
	Question             string
	Options              any
	RecommendedOptionID  *string
	RequestedUserID      *string
	RequestedProjectRole *string
	ResolvedOptionID     *string
	Resolution           *string
	ResolvedByUserID     *string
	ResolvedByAgentID    *string
	ResolvedAt           *time.Time
	CanceledAt           *time.Time
	AccessedAt           time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// GoalEventRecord mirrors one row of public.goal_events.
type GoalEventRecord struct {
	ID          string
	GoalID      string
	EventType   string
	EntityType  string
	EntityID    string
	ActorType   string
	ActorID     *string
	TaskID      *string
	OperationID *string
	Reason      *string
	CreatedAt   time.Time
}

// GoalWorkVersionLinkRecord mirrors one row of public.goal_node_work_versions.
type GoalWorkVersionLinkRecord struct {
	ID            string
	NodeID        string
	WorkVersionID string
	Relation      string
	CreatedAt     time.Time
	// Hydrated display snapshot from the linked Work and version row.
	WorkID     *string
	WorkType   *string
	Version    *int32
	Title      *string
	Identifier *string
	Status     *string
	URL        *string
}

// GoalShareRecord mirrors one row of public.goal_shares.
type GoalShareRecord struct {
	ID            string
	GoalID        string
	UserID        string
	WorkspaceID   *string
	PageViewCount int32
	Config        map[string]any
	Metadata      map[string]any
	Visibility    string
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// GoalSubscriptionRecord mirrors one row of public.goal_subscriptions.
type GoalSubscriptionRecord struct {
	ID                 string
	GoalID             string
	WidgetID           string
	MetricID           *string
	UserID             string
	WorkspaceID        *string
	Enabled            bool
	ConfirmedVersionID string
	BindingRevision    int32
	Binding            map[string]any
	WakeCondition      map[string]any
	FreshnessPolicy    map[string]any
	Cursor             map[string]any
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// GoalTraceRecord mirrors one row of public.goal_traces.
type GoalTraceRecord struct {
	GoalID            string
	Title             *string
	TraceS3Key        *string
	StartedAt         *time.Time
	CompletedAt       *time.Time
	FinalStatus       *string
	AdvancesTotal     *int32
	TicksTotal        *int32
	AdvancesByTrigger map[string]any
	AdvancesByOutcome map[string]any
	TicksByBranch     map[string]any
	TotalCost         *string
	WorkOperations    *int32
	NodesTotal        *int32
	WorkResolved      *int32
	WorkRetired       *int32
	FindingsTotal     *int32
	GatesOpened       *int32
	GatesResolved     *int32
	HumanWaitingMs    *int32
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// GoalListSummary is one goal list row with the baseline graph roll-up.
type GoalListSummary struct {
	Goal             *GoalRecord
	FindingCount     int64
	PendingDecisions int64
	SignedOff        bool
	TaskDone         int64
	TaskTotal        int64
	TotalRunCost     float64
	TotalRunDuration float64
}

// GoalGraphSnapshot mirrors GoalGraphModel.getGraph.
type GoalGraphSnapshot struct {
	Goal         *GoalRecord
	Nodes        []*GoalNodeRecord
	Edges        []*GoalEdgeRecord
	Decisions    []*GoalDecisionRecord
	Events       []*GoalEventRecord
	WorkVersions []*GoalWorkVersionLinkRecord
}

func scanGoal(row rowScanner) (*GoalRecord, error) {
	var (
		rec         GoalRecord
		workspaceID sql.NullString
		agentID     sql.NullString
		projectID   sql.NullString
		requirement sql.NullString
		maxRounds   sql.NullInt32
		maxCost     sql.NullString
		subjectType sql.NullString
		subjectID   sql.NullString
		startedAt   sql.NullTime
		completedAt sql.NullTime
		configRaw   []byte
		deletedAt   sql.NullTime
		isDeleted   sql.NullBool
		archivedAt  sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&workspaceID,
		&agentID,
		&projectID,
		&rec.Title,
		&requirement,
		&maxRounds,
		&maxCost,
		&rec.Status,
		&subjectType,
		&subjectID,
		&startedAt,
		&completedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&configRaw,
		&deletedAt,
		&isDeleted,
		&rec.Visibility,
		&archivedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.AgentID = nullableString(agentID)
	rec.ProjectID = nullableString(projectID)
	rec.Requirement = nullableString(requirement)
	if maxRounds.Valid {
		v := maxRounds.Int32
		rec.MaxRounds = &v
	}
	rec.MaxTotalCost = nullableString(maxCost)
	rec.SubjectType = nullableString(subjectType)
	rec.SubjectID = nullableString(subjectID)
	rec.StartedAt = nullableTime(startedAt)
	rec.CompletedAt = nullableTime(completedAt)
	if len(configRaw) > 0 {
		config, err := decodeJSONObject(configRaw)
		if err != nil {
			return nil, err
		}
		rec.Config = config
	}
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	rec.ArchivedAt = nullableTime(archivedAt)
	return &rec, nil
}

func scanGoalNode(row rowScanner) (*GoalNodeRecord, error) {
	var (
		rec         GoalNodeRecord
		description sql.NullString
		taskID      sql.NullString
		confidence  sql.NullString
		createdByU  sql.NullString
		createdByA  sql.NullString
		resolvedAt  sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.GoalID,
		&rec.Kind,
		&rec.Status,
		&rec.Title,
		&description,
		&taskID,
		&rec.Priority,
		&confidence,
		&createdByU,
		&createdByA,
		&resolvedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.TaskID = nullableString(taskID)
	rec.Confidence = nullableString(confidence)
	rec.CreatedByUserID = nullableString(createdByU)
	rec.CreatedByAgentID = nullableString(createdByA)
	rec.ResolvedAt = nullableTime(resolvedAt)
	return &rec, nil
}

func scanGoalEdge(row rowScanner) (*GoalEdgeRecord, error) {
	var rec GoalEdgeRecord
	if err := row.Scan(
		&rec.ID, &rec.GoalID, &rec.SourceNodeID, &rec.TargetNodeID, &rec.Kind, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &rec, nil
}

func scanGoalDecision(row rowScanner) (*GoalDecisionRecord, error) {
	var (
		rec         GoalDecisionRecord
		optionsRaw  []byte
		recommended sql.NullString
		reqUser     sql.NullString
		reqRole     sql.NullString
		resolvedOpt sql.NullString
		resolution  sql.NullString
		resolvedU   sql.NullString
		resolvedA   sql.NullString
		resolvedAt  sql.NullTime
		canceledAt  sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.NodeID,
		&rec.Authority,
		&rec.Status,
		&rec.Question,
		&optionsRaw,
		&recommended,
		&reqUser,
		&reqRole,
		&resolvedOpt,
		&resolution,
		&resolvedU,
		&resolvedA,
		&resolvedAt,
		&canceledAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if len(optionsRaw) > 0 {
		value, err := decodeJSONValue(optionsRaw)
		if err != nil {
			return nil, err
		}
		rec.Options = value
	}
	rec.RecommendedOptionID = nullableString(recommended)
	rec.RequestedUserID = nullableString(reqUser)
	rec.RequestedProjectRole = nullableString(reqRole)
	rec.ResolvedOptionID = nullableString(resolvedOpt)
	rec.Resolution = nullableString(resolution)
	rec.ResolvedByUserID = nullableString(resolvedU)
	rec.ResolvedByAgentID = nullableString(resolvedA)
	rec.ResolvedAt = nullableTime(resolvedAt)
	rec.CanceledAt = nullableTime(canceledAt)
	return &rec, nil
}

func scanGoalEvent(row rowScanner) (*GoalEventRecord, error) {
	var (
		rec         GoalEventRecord
		actorID     sql.NullString
		taskID      sql.NullString
		operationID sql.NullString
		reason      sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.GoalID,
		&rec.EventType,
		&rec.EntityType,
		&rec.EntityID,
		&rec.ActorType,
		&actorID,
		&taskID,
		&operationID,
		&reason,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.ActorID = nullableString(actorID)
	rec.TaskID = nullableString(taskID)
	rec.OperationID = nullableString(operationID)
	rec.Reason = nullableString(reason)
	return &rec, nil
}

func scanGoalWorkVersion(row rowScanner) (*GoalWorkVersionLinkRecord, error) {
	var rec GoalWorkVersionLinkRecord
	if err := row.Scan(
		&rec.ID, &rec.NodeID, &rec.WorkVersionID, &rec.Relation, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &rec, nil
}

func scanGoalShare(row rowScanner) (*GoalShareRecord, error) {
	var (
		rec         GoalShareRecord
		workspaceID sql.NullString
		configRaw   []byte
		metadataRaw []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.GoalID,
		&rec.UserID,
		&workspaceID,
		&rec.PageViewCount,
		&configRaw,
		&metadataRaw,
		&rec.Visibility,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	if len(configRaw) > 0 {
		config, err := decodeJSONObject(configRaw)
		if err != nil {
			return nil, err
		}
		rec.Config = config
	}
	if len(metadataRaw) > 0 {
		metadata, err := decodeJSONObject(metadataRaw)
		if err != nil {
			return nil, err
		}
		rec.Metadata = metadata
	}
	return &rec, nil
}

func scanGoalSubscription(row rowScanner) (*GoalSubscriptionRecord, error) {
	var (
		rec          GoalSubscriptionRecord
		metricID     sql.NullString
		workspaceID  sql.NullString
		bindingRaw   []byte
		wakeRaw      []byte
		freshnessRaw []byte
		cursorRaw    []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.GoalID,
		&rec.WidgetID,
		&metricID,
		&rec.UserID,
		&workspaceID,
		&rec.Enabled,
		&rec.ConfirmedVersionID,
		&rec.BindingRevision,
		&bindingRaw,
		&wakeRaw,
		&freshnessRaw,
		&cursorRaw,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.MetricID = nullableString(metricID)
	rec.WorkspaceID = nullableString(workspaceID)
	var err error
	if rec.Binding, err = decodeJSONObjectOptional(bindingRaw); err != nil {
		return nil, err
	}
	if rec.WakeCondition, err = decodeJSONObjectOptional(wakeRaw); err != nil {
		return nil, err
	}
	if rec.FreshnessPolicy, err = decodeJSONObjectOptional(freshnessRaw); err != nil {
		return nil, err
	}
	if rec.Cursor, err = decodeJSONObjectOptional(cursorRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func decodeJSONObjectOptional(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	return decodeJSONObject(raw)
}

func scanGoalTrace(row rowScanner) (*GoalTraceRecord, error) {
	var (
		rec           GoalTraceRecord
		traceS3Key    sql.NullString
		startedAt     sql.NullTime
		completedAt   sql.NullTime
		finalStatus   sql.NullString
		advancesTotal sql.NullInt32
		ticksTotal    sql.NullInt32
		byTriggerRaw  []byte
		byOutcomeRaw  []byte
		byBranchRaw   []byte
		totalCost     sql.NullString
		workOps       sql.NullInt32
		nodesTotal    sql.NullInt32
		workResolved  sql.NullInt32
		workRetired   sql.NullInt32
		findingsTotal sql.NullInt32
		gatesOpened   sql.NullInt32
		gatesResolved sql.NullInt32
		humanWaiting  sql.NullInt32
	)
	if err := row.Scan(
		&rec.GoalID,
		&traceS3Key,
		&startedAt,
		&completedAt,
		&finalStatus,
		&advancesTotal,
		&ticksTotal,
		&byTriggerRaw,
		&byOutcomeRaw,
		&byBranchRaw,
		&totalCost,
		&workOps,
		&nodesTotal,
		&workResolved,
		&workRetired,
		&findingsTotal,
		&gatesOpened,
		&gatesResolved,
		&humanWaiting,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.TraceS3Key = nullableString(traceS3Key)
	rec.StartedAt = nullableTime(startedAt)
	rec.CompletedAt = nullableTime(completedAt)
	rec.FinalStatus = nullableString(finalStatus)
	rec.AdvancesTotal = nullableInt32(advancesTotal)
	rec.TicksTotal = nullableInt32(ticksTotal)
	var err error
	if rec.AdvancesByTrigger, err = decodeJSONObjectOptional(byTriggerRaw); err != nil {
		return nil, err
	}
	if rec.AdvancesByOutcome, err = decodeJSONObjectOptional(byOutcomeRaw); err != nil {
		return nil, err
	}
	if rec.TicksByBranch, err = decodeJSONObjectOptional(byBranchRaw); err != nil {
		return nil, err
	}
	rec.TotalCost = nullableString(totalCost)
	rec.WorkOperations = nullableInt32(workOps)
	rec.NodesTotal = nullableInt32(nodesTotal)
	rec.WorkResolved = nullableInt32(workResolved)
	rec.WorkRetired = nullableInt32(workRetired)
	rec.FindingsTotal = nullableInt32(findingsTotal)
	rec.GatesOpened = nullableInt32(gatesOpened)
	rec.GatesResolved = nullableInt32(gatesResolved)
	rec.HumanWaitingMs = nullableInt32(humanWaiting)
	return &rec, nil
}

func jsonArg(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal json value: %w", err)
	}
	return string(encoded), nil
}

func goalWorkspaceArg(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	return &workspaceID
}

func int32PtrFromNull(value sql.NullInt32) *int32 {
	if !value.Valid {
		return nil
	}
	v := value.Int32
	return &v
}
