package api

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func goalStatusToProto(status string) (workspacev1.GoalStatus, error) {
	switch status {
	case "draft":
		return workspacev1.GoalStatus_GOAL_STATUS_DRAFT, nil
	case "planning":
		return workspacev1.GoalStatus_GOAL_STATUS_PLANNING, nil
	case "running":
		return workspacev1.GoalStatus_GOAL_STATUS_RUNNING, nil
	case "verifying":
		return workspacev1.GoalStatus_GOAL_STATUS_VERIFYING, nil
	case "review":
		return workspacev1.GoalStatus_GOAL_STATUS_REVIEW, nil
	case "paused":
		return workspacev1.GoalStatus_GOAL_STATUS_PAUSED, nil
	case "achieved":
		return workspacev1.GoalStatus_GOAL_STATUS_ACHIEVED, nil
	case "failed":
		return workspacev1.GoalStatus_GOAL_STATUS_FAILED, nil
	case "canceled":
		return workspacev1.GoalStatus_GOAL_STATUS_CANCELED, nil
	default:
		return workspacev1.GoalStatus_GOAL_STATUS_UNSPECIFIED,
			fmt.Errorf("unsupported goal status %q", status)
	}
}

func goalStatusFromProto(status workspacev1.GoalStatus, allowUnspecified bool) (string, error) {
	switch status {
	case workspacev1.GoalStatus_GOAL_STATUS_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("goal status is required")
	case workspacev1.GoalStatus_GOAL_STATUS_DRAFT:
		return "draft", nil
	case workspacev1.GoalStatus_GOAL_STATUS_PLANNING:
		return "planning", nil
	case workspacev1.GoalStatus_GOAL_STATUS_RUNNING:
		return "running", nil
	case workspacev1.GoalStatus_GOAL_STATUS_VERIFYING:
		return "verifying", nil
	case workspacev1.GoalStatus_GOAL_STATUS_REVIEW:
		return "review", nil
	case workspacev1.GoalStatus_GOAL_STATUS_PAUSED:
		return "paused", nil
	case workspacev1.GoalStatus_GOAL_STATUS_ACHIEVED:
		return "achieved", nil
	case workspacev1.GoalStatus_GOAL_STATUS_FAILED:
		return "failed", nil
	case workspacev1.GoalStatus_GOAL_STATUS_CANCELED:
		return "canceled", nil
	default:
		return "", invalidArgument("unsupported goal status")
	}
}

func goalVisibilityToProto(visibility string) (workspacev1.GoalVisibility, error) {
	switch visibility {
	case "private":
		return workspacev1.GoalVisibility_GOAL_VISIBILITY_PRIVATE, nil
	case "public":
		return workspacev1.GoalVisibility_GOAL_VISIBILITY_PUBLIC, nil
	default:
		return workspacev1.GoalVisibility_GOAL_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported goal visibility %q", visibility)
	}
}

func goalVisibilityFromProto(visibility workspacev1.GoalVisibility, allowUnspecified bool) (string, error) {
	switch visibility {
	case workspacev1.GoalVisibility_GOAL_VISIBILITY_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("goal visibility is required")
	case workspacev1.GoalVisibility_GOAL_VISIBILITY_PRIVATE:
		return "private", nil
	case workspacev1.GoalVisibility_GOAL_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("goal visibility must be private or public")
	}
}

func goalSubjectTypeToProto(subjectType *string) (workspacev1.GoalSubjectType, error) {
	if subjectType == nil {
		return workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_UNSPECIFIED, nil
	}
	switch *subjectType {
	case "task":
		return workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_TASK, nil
	case "topic":
		return workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_TOPIC, nil
	case "standalone":
		return workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_STANDALONE, nil
	default:
		return workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_UNSPECIFIED,
			fmt.Errorf("unsupported goal subject type %q", *subjectType)
	}
}

func goalSubjectTypeFromProto(subjectType workspacev1.GoalSubjectType) (string, error) {
	switch subjectType {
	case workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_TASK:
		return "task", nil
	case workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_TOPIC:
		return "topic", nil
	case workspacev1.GoalSubjectType_GOAL_SUBJECT_TYPE_STANDALONE:
		return "standalone", nil
	default:
		return "", invalidArgument("goal subject type is required")
	}
}

func goalNodeKindToProto(kind string) (workspacev1.GoalNodeKind, error) {
	values := map[string]workspacev1.GoalNodeKind{
		"problem":    workspacev1.GoalNodeKind_GOAL_NODE_KIND_PROBLEM,
		"experiment": workspacev1.GoalNodeKind_GOAL_NODE_KIND_EXPERIMENT,
		"task":       workspacev1.GoalNodeKind_GOAL_NODE_KIND_TASK,
		"finding":    workspacev1.GoalNodeKind_GOAL_NODE_KIND_FINDING,
		"decision":   workspacev1.GoalNodeKind_GOAL_NODE_KIND_DECISION,
		"batch":      workspacev1.GoalNodeKind_GOAL_NODE_KIND_BATCH,
		"pattern":    workspacev1.GoalNodeKind_GOAL_NODE_KIND_PATTERN,
		"tool":       workspacev1.GoalNodeKind_GOAL_NODE_KIND_TOOL,
		"hazard":     workspacev1.GoalNodeKind_GOAL_NODE_KIND_HAZARD,
		"dead_end":   workspacev1.GoalNodeKind_GOAL_NODE_KIND_DEAD_END,
		"template":   workspacev1.GoalNodeKind_GOAL_NODE_KIND_TEMPLATE,
	}
	if value, ok := values[kind]; ok {
		return value, nil
	}
	return workspacev1.GoalNodeKind_GOAL_NODE_KIND_UNSPECIFIED,
		fmt.Errorf("unsupported goal node kind %q", kind)
}

func goalNodeKindFromProto(kind workspacev1.GoalNodeKind) (string, error) {
	switch kind {
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_PROBLEM:
		return "problem", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_EXPERIMENT:
		return "experiment", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_TASK:
		return "task", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_FINDING:
		return "finding", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_DECISION:
		return "decision", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_BATCH:
		return "batch", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_PATTERN:
		return "pattern", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_TOOL:
		return "tool", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_HAZARD:
		return "hazard", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_DEAD_END:
		return "dead_end", nil
	case workspacev1.GoalNodeKind_GOAL_NODE_KIND_TEMPLATE:
		return "template", nil
	default:
		return "", invalidArgument("goal node kind is required")
	}
}

func goalNodeStatusToProto(status string) (workspacev1.GoalNodeStatus, error) {
	values := map[string]workspacev1.GoalNodeStatus{
		"proposed": workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_PROPOSED,
		"active":   workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_ACTIVE,
		"waiting":  workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_WAITING,
		"resolved": workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_RESOLVED,
		"rejected": workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_REJECTED,
		"retired":  workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_RETIRED,
	}
	if value, ok := values[status]; ok {
		return value, nil
	}
	return workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_UNSPECIFIED,
		fmt.Errorf("unsupported goal node status %q", status)
}

func goalNodeStatusFromProto(status workspacev1.GoalNodeStatus) (string, error) {
	switch status {
	case workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_PROPOSED:
		return "proposed", nil
	case workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_ACTIVE:
		return "active", nil
	case workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_WAITING:
		return "waiting", nil
	case workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_RESOLVED:
		return "resolved", nil
	case workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_REJECTED:
		return "rejected", nil
	case workspacev1.GoalNodeStatus_GOAL_NODE_STATUS_RETIRED:
		return "retired", nil
	default:
		return "", invalidArgument("unsupported goal node status")
	}
}

func goalEdgeKindToProto(kind string) (workspacev1.GoalEdgeKind, error) {
	values := map[string]workspacev1.GoalEdgeKind{
		"contains":     workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONTAINS,
		"answers":      workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_ANSWERS,
		"decomposes":   workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DECOMPOSES,
		"depends_on":   workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DEPENDS_ON,
		"derived_from": workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DERIVED_FROM,
		"revises":      workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_REVISES,
		"investigates": workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_INVESTIGATES,
		"produces":     workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_PRODUCES,
		"supports":     workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_SUPPORTS,
		"contradicts":  workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONTRADICTS,
		"leads_to":     workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_LEADS_TO,
		"confirms":     workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONFIRMS,
		"refutes":      workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_REFUTES,
	}
	if value, ok := values[kind]; ok {
		return value, nil
	}
	return workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_UNSPECIFIED,
		fmt.Errorf("unsupported goal edge kind %q", kind)
}

func goalEdgeKindFromProto(kind workspacev1.GoalEdgeKind) (string, error) {
	switch kind {
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONTAINS:
		return "contains", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_ANSWERS:
		return "answers", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DECOMPOSES:
		return "decomposes", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DEPENDS_ON:
		return "depends_on", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_DERIVED_FROM:
		return "derived_from", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_REVISES:
		return "revises", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_INVESTIGATES:
		return "investigates", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_PRODUCES:
		return "produces", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_SUPPORTS:
		return "supports", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONTRADICTS:
		return "contradicts", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_LEADS_TO:
		return "leads_to", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_CONFIRMS:
		return "confirms", nil
	case workspacev1.GoalEdgeKind_GOAL_EDGE_KIND_REFUTES:
		return "refutes", nil
	default:
		return "", invalidArgument("goal edge kind is required")
	}
}

func goalDecisionAuthorityToProto(authority string) (workspacev1.GoalDecisionAuthority, error) {
	switch authority {
	case "agent":
		return workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_AGENT, nil
	case "user":
		return workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_USER, nil
	case "project_role":
		return workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_PROJECT_ROLE, nil
	default:
		return workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_UNSPECIFIED,
			fmt.Errorf("unsupported decision authority %q", authority)
	}
}

func goalDecisionAuthorityFromProto(authority workspacev1.GoalDecisionAuthority) (string, error) {
	switch authority {
	case workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_AGENT:
		return "agent", nil
	case workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_USER:
		return "user", nil
	case workspacev1.GoalDecisionAuthority_GOAL_DECISION_AUTHORITY_PROJECT_ROLE:
		return "project_role", nil
	default:
		return "", invalidArgument("decision authority is required")
	}
}

func goalDecisionStatusToProto(status string) (workspacev1.GoalDecisionStatus, error) {
	switch status {
	case "pending":
		return workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_PENDING, nil
	case "resolved":
		return workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_RESOLVED, nil
	case "canceled":
		return workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_CANCELED, nil
	default:
		return workspacev1.GoalDecisionStatus_GOAL_DECISION_STATUS_UNSPECIFIED,
			fmt.Errorf("unsupported decision status %q", status)
	}
}

func goalWorkVersionRelationToProto(relation string) (workspacev1.GoalNodeWorkVersionRelation, error) {
	switch relation {
	case "input":
		return workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_INPUT, nil
	case "produced":
		return workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_PRODUCED, nil
	case "supports":
		return workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_SUPPORTS, nil
	case "contradicts":
		return workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_CONTRADICTS, nil
	default:
		return workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_UNSPECIFIED,
			fmt.Errorf("unsupported work version relation %q", relation)
	}
}

func goalWorkVersionRelationFromProto(relation workspacev1.GoalNodeWorkVersionRelation) (string, error) {
	switch relation {
	case workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_INPUT:
		return "input", nil
	case workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_PRODUCED:
		return "produced", nil
	case workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_SUPPORTS:
		return "supports", nil
	case workspacev1.GoalNodeWorkVersionRelation_GOAL_NODE_WORK_VERSION_RELATION_CONTRADICTS:
		return "contradicts", nil
	default:
		return "", invalidArgument("work version relation is required")
	}
}

func goalEventTypeToProto(eventType string) (workspacev1.GoalEventType, error) {
	values := map[string]workspacev1.GoalEventType{
		"created":   workspacev1.GoalEventType_GOAL_EVENT_TYPE_CREATED,
		"updated":   workspacev1.GoalEventType_GOAL_EVENT_TYPE_UPDATED,
		"activated": workspacev1.GoalEventType_GOAL_EVENT_TYPE_ACTIVATED,
		"resolved":  workspacev1.GoalEventType_GOAL_EVENT_TYPE_RESOLVED,
		"rejected":  workspacev1.GoalEventType_GOAL_EVENT_TYPE_REJECTED,
		"retired":   workspacev1.GoalEventType_GOAL_EVENT_TYPE_RETIRED,
		"linked":    workspacev1.GoalEventType_GOAL_EVENT_TYPE_LINKED,
		"unlinked":  workspacev1.GoalEventType_GOAL_EVENT_TYPE_UNLINKED,
	}
	if value, ok := values[eventType]; ok {
		return value, nil
	}
	return workspacev1.GoalEventType_GOAL_EVENT_TYPE_UNSPECIFIED,
		fmt.Errorf("unsupported goal event type %q", eventType)
}

func goalEventEntityTypeToProto(entityType string) (workspacev1.GoalEventEntityType, error) {
	values := map[string]workspacev1.GoalEventEntityType{
		"goal":     workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_GOAL,
		"node":     workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_NODE,
		"edge":     workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_EDGE,
		"decision": workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_DECISION,
		"task":     workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_TASK,
	}
	if value, ok := values[entityType]; ok {
		return value, nil
	}
	return workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_UNSPECIFIED,
		fmt.Errorf("unsupported goal event entity type %q", entityType)
}

func goalEventEntityTypeFromProto(entityType workspacev1.GoalEventEntityType) (string, error) {
	switch entityType {
	case workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_GOAL:
		return "goal", nil
	case workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_NODE:
		return "node", nil
	case workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_EDGE:
		return "edge", nil
	case workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_DECISION:
		return "decision", nil
	case workspacev1.GoalEventEntityType_GOAL_EVENT_ENTITY_TYPE_TASK:
		return "task", nil
	default:
		return "", invalidArgument("unsupported goal event entity type")
	}
}

func goalEventTypeFromProto(eventType workspacev1.GoalEventType) (string, error) {
	switch eventType {
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_CREATED:
		return "created", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_UPDATED:
		return "updated", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_ACTIVATED:
		return "activated", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_RESOLVED:
		return "resolved", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_REJECTED:
		return "rejected", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_RETIRED:
		return "retired", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_LINKED:
		return "linked", nil
	case workspacev1.GoalEventType_GOAL_EVENT_TYPE_UNLINKED:
		return "unlinked", nil
	default:
		return "", invalidArgument("unsupported goal event type")
	}
}

func goalEventActorTypeToProto(actorType string) (workspacev1.GoalEventActorType, error) {
	switch actorType {
	case "agent":
		return workspacev1.GoalEventActorType_GOAL_EVENT_ACTOR_TYPE_AGENT, nil
	case "user":
		return workspacev1.GoalEventActorType_GOAL_EVENT_ACTOR_TYPE_USER, nil
	case "system":
		return workspacev1.GoalEventActorType_GOAL_EVENT_ACTOR_TYPE_SYSTEM, nil
	default:
		return workspacev1.GoalEventActorType_GOAL_EVENT_ACTOR_TYPE_UNSPECIFIED,
			fmt.Errorf("unsupported goal event actor type %q", actorType)
	}
}

func goalShareVisibilityToProto(visibility string) (workspacev1.GoalShareVisibility, error) {
	switch visibility {
	case "private":
		return workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_PRIVATE, nil
	case "link":
		return workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_LINK, nil
	default:
		return workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported goal share visibility %q", visibility)
	}
}

func goalShareVisibilityFromProto(visibility workspacev1.GoalShareVisibility, allowUnspecified bool) (string, error) {
	switch visibility {
	case workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("share visibility is required")
	case workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_PRIVATE:
		return "private", nil
	case workspacev1.GoalShareVisibility_GOAL_SHARE_VISIBILITY_LINK:
		return "link", nil
	default:
		return "", invalidArgument("share visibility must be private or link")
	}
}

func toProtoOptionalString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func toProtoValueOrNil(value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	return toProtoValue(value)
}

func goalRecordToProto(rec *store.GoalRecord) (*workspacev1.Goal, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal record")
	}
	status, err := goalStatusToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	visibility, err := goalVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	subjectType, err := goalSubjectTypeToProto(rec.SubjectType)
	if err != nil {
		return nil, err
	}
	config, err := toProtoStruct(rec.Config)
	if err != nil {
		return nil, err
	}
	startedAt, err := toProtoOptionalTimestamp(rec.StartedAt)
	if err != nil {
		return nil, err
	}
	completedAt, err := toProtoOptionalTimestamp(rec.CompletedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	archivedAt, err := toProtoOptionalTimestamp(rec.ArchivedAt)
	if err != nil {
		return nil, err
	}
	out := &workspacev1.Goal{
		Id:           rec.ID,
		UserId:       rec.UserID,
		WorkspaceId:  toProtoOptionalString(rec.WorkspaceID),
		AgentId:      toProtoOptionalString(rec.AgentID),
		ProjectId:    toProtoOptionalString(rec.ProjectID),
		Title:        rec.Title,
		Requirement:  toProtoOptionalString(rec.Requirement),
		Config:       config,
		MaxRounds:    copyInt32(rec.MaxRounds),
		MaxTotalCost: "",
		Status:       status,
		SubjectType:  subjectType,
		SubjectId:    toProtoOptionalString(rec.SubjectID),
		StartedAt:    startedAt,
		CompletedAt:  completedAt,
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
		DeletedAt:    deletedAt,
		IsDeleted:    rec.IsDeleted,
		Visibility:   visibility,
		ArchivedAt:   archivedAt,
	}
	if rec.MaxTotalCost != nil {
		out.MaxTotalCost = *rec.MaxTotalCost
	}
	return out, nil
}

func goalListSummaryToProto(item *store.GoalListSummary) (*workspacev1.GoalListSummary, error) {
	if item == nil || item.Goal == nil {
		return nil, fmt.Errorf("nil goal list item")
	}
	goal, err := goalRecordToProto(item.Goal)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalListSummary{
		Goal:             goal,
		FindingCount:     item.FindingCount,
		PendingDecisions: item.PendingDecisions,
		SignedOff:        item.SignedOff,
		TaskDone:         item.TaskDone,
		TaskTotal:        item.TaskTotal,
		TotalRunCost:     item.TotalRunCost,
		TotalRunDuration: item.TotalRunDuration,
	}, nil
}

func goalNodeRecordToProto(rec *store.GoalNodeRecord) (*workspacev1.GoalNode, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal node record")
	}
	kind, err := goalNodeKindToProto(rec.Kind)
	if err != nil {
		return nil, err
	}
	status, err := goalNodeStatusToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	resolvedAt, err := toProtoOptionalTimestamp(rec.ResolvedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalNode{
		Id:               rec.ID,
		GoalId:           rec.GoalID,
		Kind:             kind,
		Status:           status,
		Title:            rec.Title,
		Description:      toProtoOptionalString(rec.Description),
		TaskId:           toProtoOptionalString(rec.TaskID),
		Priority:         rec.Priority,
		Confidence:       toProtoOptionalString(rec.Confidence),
		CreatedByUserId:  toProtoOptionalString(rec.CreatedByUserID),
		CreatedByAgentId: toProtoOptionalString(rec.CreatedByAgentID),
		ResolvedAt:       resolvedAt,
		AccessedAt:       accessedAt,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	}, nil
}

func goalEdgeRecordToProto(rec *store.GoalEdgeRecord) (*workspacev1.GoalEdge, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal edge record")
	}
	kind, err := goalEdgeKindToProto(rec.Kind)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalEdge{
		Id:           rec.ID,
		GoalId:       rec.GoalID,
		SourceNodeId: rec.SourceNodeID,
		TargetNodeId: rec.TargetNodeID,
		Kind:         kind,
		CreatedAt:    createdAt,
	}, nil
}

func goalDecisionRecordToProto(rec *store.GoalDecisionRecord) (*workspacev1.GoalDecision, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal decision record")
	}
	authority, err := goalDecisionAuthorityToProto(rec.Authority)
	if err != nil {
		return nil, err
	}
	status, err := goalDecisionStatusToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	options, err := toProtoValueOrNil(rec.Options)
	if err != nil {
		return nil, err
	}
	resolvedAt, err := toProtoOptionalTimestamp(rec.ResolvedAt)
	if err != nil {
		return nil, err
	}
	canceledAt, err := toProtoOptionalTimestamp(rec.CanceledAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalDecision{
		Id:                   rec.ID,
		NodeId:               rec.NodeID,
		Authority:            authority,
		Status:               status,
		Question:             rec.Question,
		Options:              options,
		RecommendedOptionId:  toProtoOptionalString(rec.RecommendedOptionID),
		RequestedUserId:      toProtoOptionalString(rec.RequestedUserID),
		RequestedProjectRole: toProtoOptionalString(rec.RequestedProjectRole),
		ResolvedOptionId:     toProtoOptionalString(rec.ResolvedOptionID),
		Resolution:           toProtoOptionalString(rec.Resolution),
		ResolvedByUserId:     toProtoOptionalString(rec.ResolvedByUserID),
		ResolvedByAgentId:    toProtoOptionalString(rec.ResolvedByAgentID),
		ResolvedAt:           resolvedAt,
		CanceledAt:           canceledAt,
		AccessedAt:           accessedAt,
		CreatedAt:            createdAt,
		UpdatedAt:            updatedAt,
	}, nil
}

func goalEventRecordToProto(rec *store.GoalEventRecord) (*workspacev1.GoalEvent, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal event record")
	}
	eventType, err := goalEventTypeToProto(rec.EventType)
	if err != nil {
		return nil, err
	}
	entityType, err := goalEventEntityTypeToProto(rec.EntityType)
	if err != nil {
		return nil, err
	}
	actorType, err := goalEventActorTypeToProto(rec.ActorType)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalEvent{
		Id:          rec.ID,
		GoalId:      rec.GoalID,
		EventType:   eventType,
		EntityType:  entityType,
		EntityId:    rec.EntityID,
		ActorType:   actorType,
		ActorId:     toProtoOptionalString(rec.ActorID),
		TaskId:      toProtoOptionalString(rec.TaskID),
		OperationId: toProtoOptionalString(rec.OperationID),
		Reason:      toProtoOptionalString(rec.Reason),
		CreatedAt:   createdAt,
	}, nil
}

func goalWorkVersionLinkToProto(rec *store.GoalWorkVersionLinkRecord) (*workspacev1.GoalWorkVersionLink, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal work version link")
	}
	relation, err := goalWorkVersionRelationToProto(rec.Relation)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalWorkVersionLink{
		Id:            rec.ID,
		NodeId:        rec.NodeID,
		WorkVersionId: rec.WorkVersionID,
		Relation:      relation,
		CreatedAt:     createdAt,
		WorkId:        rec.WorkID,
		WorkType:      rec.WorkType,
		Version:       rec.Version,
		Title:         rec.Title,
		Identifier:    rec.Identifier,
		Status:        rec.Status,
		Url:           rec.URL,
	}, nil
}

func goalGraphToProto(graph *store.GoalGraphSnapshot) (*workspacev1.GoalGraph, error) {
	if graph == nil || graph.Goal == nil {
		return nil, fmt.Errorf("nil goal graph")
	}
	goal, err := goalRecordToProto(graph.Goal)
	if err != nil {
		return nil, err
	}
	nodes := make([]*workspacev1.GoalNode, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		converted, convErr := goalNodeRecordToProto(node)
		if convErr != nil {
			return nil, convErr
		}
		nodes = append(nodes, converted)
	}
	edges := make([]*workspacev1.GoalEdge, 0, len(graph.Edges))
	for _, edge := range graph.Edges {
		converted, convErr := goalEdgeRecordToProto(edge)
		if convErr != nil {
			return nil, convErr
		}
		edges = append(edges, converted)
	}
	decisions := make([]*workspacev1.GoalDecision, 0, len(graph.Decisions))
	for _, decision := range graph.Decisions {
		converted, convErr := goalDecisionRecordToProto(decision)
		if convErr != nil {
			return nil, convErr
		}
		decisions = append(decisions, converted)
	}
	events := make([]*workspacev1.GoalEvent, 0, len(graph.Events))
	for _, event := range graph.Events {
		converted, convErr := goalEventRecordToProto(event)
		if convErr != nil {
			return nil, convErr
		}
		events = append(events, converted)
	}
	links := make([]*workspacev1.GoalWorkVersionLink, 0, len(graph.WorkVersions))
	for _, link := range graph.WorkVersions {
		converted, convErr := goalWorkVersionLinkToProto(link)
		if convErr != nil {
			return nil, convErr
		}
		links = append(links, converted)
	}
	return &workspacev1.GoalGraph{
		Goal: goal, Nodes: nodes, Edges: edges, Decisions: decisions,
		Events: events, WorkVersions: links,
	}, nil
}

func goalShareRecordToProto(rec *store.GoalShareRecord) (*workspacev1.GoalShare, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal share record")
	}
	visibility, err := goalShareVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	config, err := toProtoStruct(rec.Config)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalShare{
		Id:            rec.ID,
		GoalId:        rec.GoalID,
		UserId:        rec.UserID,
		WorkspaceId:   toProtoOptionalString(rec.WorkspaceID),
		PageViewCount: rec.PageViewCount,
		Config:        config,
		Metadata:      metadata,
		Visibility:    visibility,
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}

func goalSubscriptionRecordToProto(rec *store.GoalSubscriptionRecord) (*workspacev1.GoalSubscription, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal subscription record")
	}
	binding, err := toProtoStruct(rec.Binding)
	if err != nil {
		return nil, err
	}
	wake, err := toProtoStruct(rec.WakeCondition)
	if err != nil {
		return nil, err
	}
	freshness, err := toProtoStruct(rec.FreshnessPolicy)
	if err != nil {
		return nil, err
	}
	cursor, err := toProtoStruct(rec.Cursor)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalSubscription{
		Id:                 rec.ID,
		GoalId:             rec.GoalID,
		WidgetId:           rec.WidgetID,
		MetricId:           toProtoOptionalString(rec.MetricID),
		UserId:             rec.UserID,
		WorkspaceId:        toProtoOptionalString(rec.WorkspaceID),
		Enabled:            rec.Enabled,
		ConfirmedVersionId: rec.ConfirmedVersionID,
		BindingRevision:    rec.BindingRevision,
		Binding:            binding,
		WakeCondition:      wake,
		FreshnessPolicy:    freshness,
		Cursor:             cursor,
		AccessedAt:         accessedAt,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}

func goalTraceRecordToProto(rec *store.GoalTraceRecord) (*workspacev1.GoalTrace, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil goal trace record")
	}
	startedAt, err := toProtoOptionalTimestamp(rec.StartedAt)
	if err != nil {
		return nil, err
	}
	completedAt, err := toProtoOptionalTimestamp(rec.CompletedAt)
	if err != nil {
		return nil, err
	}
	byTrigger, err := toProtoStruct(rec.AdvancesByTrigger)
	if err != nil {
		return nil, err
	}
	byOutcome, err := toProtoStruct(rec.AdvancesByOutcome)
	if err != nil {
		return nil, err
	}
	byBranch, err := toProtoStruct(rec.TicksByBranch)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.GoalTrace{
		GoalId:            rec.GoalID,
		Title:             toProtoOptionalString(rec.Title),
		TraceS3Key:        toProtoOptionalString(rec.TraceS3Key),
		StartedAt:         startedAt,
		CompletedAt:       completedAt,
		FinalStatus:       toProtoOptionalString(rec.FinalStatus),
		AdvancesTotal:     copyInt32(rec.AdvancesTotal),
		TicksTotal:        copyInt32(rec.TicksTotal),
		AdvancesByTrigger: byTrigger,
		AdvancesByOutcome: byOutcome,
		TicksByBranch:     byBranch,
		TotalCost:         toProtoOptionalString(rec.TotalCost),
		WorkOperations:    copyInt32(rec.WorkOperations),
		NodesTotal:        copyInt32(rec.NodesTotal),
		WorkResolved:      copyInt32(rec.WorkResolved),
		WorkRetired:       copyInt32(rec.WorkRetired),
		FindingsTotal:     copyInt32(rec.FindingsTotal),
		GatesOpened:       copyInt32(rec.GatesOpened),
		GatesResolved:     copyInt32(rec.GatesResolved),
		HumanWaitingMs:    copyInt32(rec.HumanWaitingMs),
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}

func goalNullableStringPatch(value *workspacev1.GoalNullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func goalNullableInt32Patch(value *workspacev1.GoalNullableInt32) store.Optional[*int32] {
	if value == nil {
		return store.Optional[*int32]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*int32]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func goalNullableStructPatch(value *workspacev1.GoalNullableStruct) store.Optional[map[string]any] {
	if value == nil {
		return store.Optional[map[string]any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any]()
	}
	return store.SetOptional(structFromProto(value.Value))
}

func goalNullableTimestampValue(value *workspacev1.GoalNullableTimestamp) (*time.Time, error) {
	if value == nil || value.Value == nil {
		return nil, nil
	}
	return timestampFromProto(value.Value)
}
