package core

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// GoalTitleMaxLength mirrors GOAL_TITLE_MAX_LENGTH in
	// packages/const/src/goal.ts.
	GoalTitleMaxLength = 255
	// GoalDefaultPageLimit matches the baseline GoalModel.list default limit.
	GoalDefaultPageLimit = 50
	// GoalMaxPageLimit bounds one goal list page.
	GoalMaxPageLimit = 100
	// GoalDefaultEventLimit matches the baseline events read default limit.
	GoalDefaultEventLimit = 50
	// GoalMaxEventLimit matches the baseline events input cap.
	GoalMaxEventLimit = 200
	// GoalGraphEventLimit bounds the events bundled into a graph read.
	GoalGraphEventLimit = 200
	// GoalAcceptanceTaskTitle is the fixed title of the terminal Goal
	// acceptance Task node (GOAL_ACCEPTANCE_TASK_TITLE).
	GoalAcceptanceTaskTitle = "Complete full Goal acceptance"
)

// Goal node kind vocabulary (GoalNodeKind in packages/types/src/goal.ts).
const (
	GoalNodeProblem    = "problem"
	GoalNodeExperiment = "experiment"
	GoalNodeTask       = "task"
	GoalNodeFinding    = "finding"
	GoalNodeDecision   = "decision"
	GoalNodeBatch      = "batch"
	GoalNodePattern    = "pattern"
	GoalNodeTool       = "tool"
	GoalNodeHazard     = "hazard"
	GoalNodeDeadEnd    = "dead_end"
	GoalNodeTemplate   = "template"
)

// Goal edge kind vocabulary (GoalEdgeKind in packages/types/src/goal.ts).
const (
	GoalEdgeContains     = "contains"
	GoalEdgeAnswers      = "answers"
	GoalEdgeDecomposes   = "decomposes"
	GoalEdgeDependsOn    = "depends_on"
	GoalEdgeDerivedFrom  = "derived_from"
	GoalEdgeRevises      = "revises"
	GoalEdgeInvestigates = "investigates"
	GoalEdgeProduces     = "produces"
	GoalEdgeSupports     = "supports"
	GoalEdgeContradicts  = "contradicts"
	GoalEdgeLeadsTo      = "leads_to"
	GoalEdgeConfirms     = "confirms"
	GoalEdgeRefutes      = "refutes"
)

// IsGoalStatus reports whether status is one of the baseline GoalStatus values.
func IsGoalStatus(status string) bool {
	switch status {
	case "draft", "planning", "running", "verifying", "review",
		"paused", "achieved", "failed", "canceled":
		return true
	default:
		return false
	}
}

// IsGoalTerminalStatus reports whether status closes the goal lifecycle.
func IsGoalTerminalStatus(status string) bool {
	return status == "achieved" || status == "failed" || status == "canceled"
}

// IsGoalArchivableStatus reports whether a goal in status may be archived
// (baseline GoalArchiveModel requires achieved or canceled).
func IsGoalArchivableStatus(status string) bool {
	return status == "achieved" || status == "canceled"
}

// IsGoalVisibility reports whether visibility is a valid goals.visibility value.
func IsGoalVisibility(visibility string) bool {
	return visibility == "private" || visibility == "public"
}

// IsGoalSubjectType reports whether subjectType is a valid goal carrier type.
func IsGoalSubjectType(subjectType string) bool {
	return subjectType == "task" || subjectType == "topic" || subjectType == "standalone"
}

// IsGoalNodeKind reports whether kind is a valid goal_nodes.kind value.
func IsGoalNodeKind(kind string) bool {
	switch kind {
	case GoalNodeProblem, GoalNodeExperiment, GoalNodeTask, GoalNodeFinding,
		GoalNodeDecision, GoalNodeBatch, GoalNodePattern, GoalNodeTool,
		GoalNodeHazard, GoalNodeDeadEnd, GoalNodeTemplate:
		return true
	default:
		return false
	}
}

// IsGoalNodeStatus reports whether status is a valid goal_nodes.status value.
func IsGoalNodeStatus(status string) bool {
	switch status {
	case "proposed", "active", "waiting", "resolved", "rejected", "retired":
		return true
	default:
		return false
	}
}

// IsGoalNodeTerminalStatus reports whether the coordinator will never pick the
// node up again.
func IsGoalNodeTerminalStatus(status string) bool {
	return status == "resolved" || status == "rejected" || status == "retired"
}

// IsGoalEdgeKind reports whether kind is a valid goal_edges.kind value.
func IsGoalEdgeKind(kind string) bool {
	switch kind {
	case GoalEdgeContains, GoalEdgeAnswers, GoalEdgeDecomposes, GoalEdgeDependsOn,
		GoalEdgeDerivedFrom, GoalEdgeRevises, GoalEdgeInvestigates, GoalEdgeProduces,
		GoalEdgeSupports, GoalEdgeContradicts, GoalEdgeLeadsTo, GoalEdgeConfirms,
		GoalEdgeRefutes:
		return true
	default:
		return false
	}
}

// IsWritableGoalEdgeKind mirrors the baseline goalGraphEdit writableEdgeKind:
// revises stays internal to exploration.
func IsWritableGoalEdgeKind(kind string) bool {
	return kind != GoalEdgeRevises && IsGoalEdgeKind(kind)
}

// IsGoalDecisionAuthority reports whether authority is valid.
func IsGoalDecisionAuthority(authority string) bool {
	return authority == "agent" || authority == "user" || authority == "project_role"
}

// IsGoalDecisionStatus reports whether status is valid.
func IsGoalDecisionStatus(status string) bool {
	return status == "pending" || status == "resolved" || status == "canceled"
}

// IsGoalNodeWorkVersionRelation reports whether relation is valid.
func IsGoalNodeWorkVersionRelation(relation string) bool {
	switch relation {
	case "input", "produced", "supports", "contradicts":
		return true
	default:
		return false
	}
}

// IsGoalEventType reports whether eventType is valid.
func IsGoalEventType(eventType string) bool {
	switch eventType {
	case "created", "updated", "activated", "resolved", "rejected",
		"retired", "linked", "unlinked":
		return true
	default:
		return false
	}
}

// IsGoalEventEntityType reports whether entityType is valid.
func IsGoalEventEntityType(entityType string) bool {
	switch entityType {
	case "goal", "node", "edge", "decision", "task":
		return true
	default:
		return false
	}
}

// IsGoalEventActorType reports whether actorType is valid.
func IsGoalEventActorType(actorType string) bool {
	switch actorType {
	case "agent", "user", "system":
		return true
	default:
		return false
	}
}

// IsGoalShareVisibility reports whether visibility is a valid goal share
// visibility ('private' | 'link').
func IsGoalShareVisibility(visibility string) bool {
	return visibility == "private" || visibility == "link"
}

// FormatGoalConfidence formats and validates a 0..1 confidence number for
// goal_nodes.confidence numeric(4,3).
func FormatGoalConfidence(value float64) (string, error) {
	if value < 0 || value > 1 {
		return "", fmt.Errorf("confidence must be between 0 and 1")
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", value), "0"), "."), nil
}

// NormalizeGoalConfidence validates a decimal confidence string (numeric(4,3)
// range 0..1) and normalizes it to a fixed 3-decimal representation.
func NormalizeGoalConfidence(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errors.New("confidence is required")
	}
	var parsed float64
	if _, err := fmt.Sscanf(trimmed, "%f", &parsed); err != nil {
		return "", fmt.Errorf("confidence must be a number")
	}
	if parsed < 0 || parsed > 1 {
		return "", fmt.Errorf("confidence must be between 0 and 1")
	}
	return fmt.Sprintf("%.3f", parsed), nil
}

// NormalizeGoalPage bounds and defaults ListGoals pagination.
func NormalizeGoalPage(limit, offset int32) (int, int, error) {
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset must be non-negative")
	}
	if limit < 0 {
		return 0, 0, fmt.Errorf("limit must be non-negative")
	}
	if limit == 0 {
		limit = GoalDefaultPageLimit
	}
	if limit > GoalMaxPageLimit {
		return 0, 0, fmt.Errorf("limit must be at most %d", GoalMaxPageLimit)
	}
	return int(limit), int(offset), nil
}

// NormalizeGoalEventLimit bounds and defaults ListGoalEvents pagination.
func NormalizeGoalEventLimit(limit int32) (int, error) {
	if limit < 0 {
		return 0, fmt.Errorf("limit must be non-negative")
	}
	if limit == 0 {
		limit = GoalDefaultEventLimit
	}
	if limit > GoalMaxEventLimit {
		return 0, fmt.Errorf("limit must be at most %d", GoalMaxEventLimit)
	}
	return int(limit), nil
}

// GoalEventTypeForStatus mirrors GoalGraphModel.recordGoalStatus's transition
// mapping.
func GoalEventTypeForStatus(from, to string) string {
	if from == to {
		return "updated"
	}
	switch to {
	case "running":
		return "activated"
	case "achieved":
		return "resolved"
	case "failed", "canceled":
		return "rejected"
	default:
		return "updated"
	}
}

// GoalGraphNodeRef and GoalGraphEdgeRef are the minimal projections needed by
// the container-edge rules (goalEdgeRules.ts assertContainerEdge).
type GoalGraphNodeRef struct {
	ID   string
	Kind string
}

type GoalGraphEdgeRef struct {
	Kind         string
	SourceNodeID string
	TargetNodeID string
}

func goalExperimentOwner(edges []GoalGraphEdgeRef, nodeID string) string {
	for _, edge := range edges {
		if edge.Kind == GoalEdgeContains && edge.TargetNodeID == nodeID {
			return edge.SourceNodeID
		}
	}
	return ""
}

func goalExperimentMembers(edges []GoalGraphEdgeRef, scopeID string) map[string]struct{} {
	members := make(map[string]struct{})
	queue := []string{scopeID}
	visited := map[string]struct{}{scopeID: {}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, edge := range edges {
			if edge.Kind != GoalEdgeContains || edge.SourceNodeID != current {
				continue
			}
			if _, seen := visited[edge.TargetNodeID]; seen {
				continue
			}
			members[edge.TargetNodeID] = struct{}{}
			visited[edge.TargetNodeID] = struct{}{}
			queue = append(queue, edge.TargetNodeID)
		}
	}
	return members
}

// ValidateContainerEdge mirrors assertContainerEdge in
// packages/database/src/models/goalEdgeRules.ts: it rejects a contains or
// answers edge that would break experiment scoping. Every other kind is
// unconstrained here.
func ValidateContainerEdge(
	nodes []GoalGraphNodeRef,
	edges []GoalGraphEdgeRef,
	sourceNodeID string,
	targetNodeID string,
	kind string,
) error {
	if kind != GoalEdgeContains && kind != GoalEdgeAnswers {
		return nil
	}
	var source, target *GoalGraphNodeRef
	for i := range nodes {
		if nodes[i].ID == sourceNodeID {
			source = &nodes[i]
		}
		if nodes[i].ID == targetNodeID {
			target = &nodes[i]
		}
	}
	if source == nil || target == nil || source.ID == target.ID {
		return errors.New("invalid experiment relationship")
	}
	if source.Kind != GoalNodeExperiment && source.Kind != GoalNodeBatch {
		return errors.New("only a container can contain nodes or answer a question")
	}
	if kind == GoalEdgeAnswers && source.Kind != GoalNodeExperiment {
		return errors.New("only an experiment can answer a question")
	}
	if kind == GoalEdgeContains {
		if owner := goalExperimentOwner(edges, target.ID); owner != "" && owner != source.ID {
			return errors.New("a node can belong to only one experiment")
		}
		if _, member := goalExperimentMembers(edges, target.ID)[source.ID]; member {
			return errors.New("experiment containment cannot form a cycle")
		}
		questionID := ""
		for _, edge := range edges {
			if edge.Kind == GoalEdgeAnswers && edge.SourceNodeID == target.ID {
				questionID = edge.TargetNodeID
				break
			}
		}
		if source.Kind == GoalNodeExperiment {
			for _, edge := range edges {
				if edge.Kind == GoalEdgeAnswers && edge.TargetNodeID == target.ID &&
					goalExperimentOwner(edges, edge.SourceNodeID) != source.ID {
					return errors.New("a question must share its answer scope")
				}
			}
		}
		if source.Kind == GoalNodeExperiment && questionID != "" &&
			goalExperimentOwner(edges, questionID) != source.ID {
			return errors.New("an answer must share its question scope")
		}
		return nil
	}
	if target.Kind != GoalNodeProblem {
		return errors.New("an experiment must answer a question")
	}
	if goalExperimentOwner(edges, source.ID) != goalExperimentOwner(edges, target.ID) {
		return errors.New("an answer must share its question scope")
	}
	for _, edge := range edges {
		if edge.Kind == GoalEdgeAnswers && edge.SourceNodeID == source.ID && edge.TargetNodeID != target.ID {
			return errors.New("an experiment answers one question")
		}
	}
	return nil
}
