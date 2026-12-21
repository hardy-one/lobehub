package core

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	// DefaultTaskIdentifierPrefix mirrors DEFAULT_TASK_IDENTIFIER_PREFIX in
	// packages/database/src/models/task/utils.ts.
	DefaultTaskIdentifierPrefix = "T"
	// TaskLabelNameMaxLength mirrors TASK_LABEL_NAME_MAX_LENGTH in
	// packages/types/src/task/label.ts.
	TaskLabelNameMaxLength = 64
	// TaskDescriptionMaxLength mirrors tasks.description varchar(255).
	TaskDescriptionMaxLength = 255
	// TaskDefaultPageLimit matches the baseline TaskModel.list default.
	TaskDefaultPageLimit = 50
	// TaskMaxPageLimit bounds a single task page.
	TaskMaxPageLimit = 100
	// TaskPriorityMin and TaskPriorityMax mirror the baseline 0..4 scale.
	TaskPriorityMin = 0
	TaskPriorityMax = 4
	// TaskBatchMaxIDs mirrors TASK_BATCH_MAX_IDS in
	// apps/server/src/services/task/batchLimits.ts.
	TaskBatchMaxIDs = 500
)

var taskLabelColorPattern = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

// IsTaskStatus reports whether status is one of the baseline TaskStatus
// values stored in tasks.status.
func IsTaskStatus(status string) bool {
	switch status {
	case "backlog", "canceled", "completed", "failed", "paused", "running", "scheduled":
		return true
	default:
		return false
	}
}

// IsTaskTerminalStatus reports whether a status closes a task for the purpose
// of automated scheduling and archive guards.
func IsTaskTerminalStatus(status string) bool {
	switch status {
	case "canceled", "completed", "failed":
		return true
	default:
		return false
	}
}

// IsTaskVisibility reports whether visibility is a valid tasks.visibility
// value.
func IsTaskVisibility(visibility string) bool {
	return visibility == "private" || visibility == "public"
}

// IsTaskPriority reports whether priority is within the 0..4 scale.
func IsTaskPriority(priority int32) bool {
	return priority >= TaskPriorityMin && priority <= TaskPriorityMax
}

// IsTaskBatchStatus reports whether status is one a person may set on a batch
// of tasks (baseline TASK_BATCH_STATUSES).
func IsTaskBatchStatus(status string) bool {
	switch status {
	case "backlog", "paused", "completed", "canceled":
		return true
	default:
		return false
	}
}

// IsTaskAutomationMode reports whether mode is a valid tasks.automation_mode.
func IsTaskAutomationMode(mode string) bool {
	return mode == "heartbeat" || mode == "schedule"
}

// IsTaskDependencyType reports whether dependencyType is a valid
// task_dependencies.type value.
func IsTaskDependencyType(dependencyType string) bool {
	return dependencyType == "blocks" || dependencyType == "relates"
}

// IsTaskLabelColorValid matches the hex-only color surface accepted by the
// baseline router: #RGB, #RRGGBB or #RRGGBBAA.
func IsTaskLabelColorValid(color string) bool {
	return taskLabelColorPattern.MatchString(color)
}

// IsTaskLabelNameValid trims and validates a label name against the baseline
// maximum.
func IsTaskLabelNameValid(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed != "" && len([]rune(trimmed)) <= TaskLabelNameMaxLength
}

// TaskIdentifier builds the workspace-scoped human identifier from a project
// prefix and the allocated sequence number (for example T-1 or LOBE-42).
func TaskIdentifier(prefix string, seq int) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = DefaultTaskIdentifierPrefix
	}
	return fmt.Sprintf("%s-%d", prefix, seq)
}

// TaskIdentifierPrefix derives the task identifier prefix for a project
// identifier: an empty or whitespace identifier falls back to "T".
func TaskIdentifierPrefix(projectIdentifier string) string {
	prefix := strings.TrimSpace(projectIdentifier)
	if prefix == "" {
		return DefaultTaskIdentifierPrefix
	}
	return prefix
}

// IsTaskArchiveBlocked mirrors isTaskArchiveBlocked in
// packages/types/src/task/archive.ts: a running task or one whose schedule /
// heartbeat can still fire (a paused schedule cannot) must not be archived.
func IsTaskArchiveBlocked(
	status string,
	automationMode string,
	heartbeatInterval *int32,
	schedulePattern *string,
) bool {
	if status == "running" {
		return true
	}
	if IsTaskTerminalStatus(status) {
		return false
	}
	switch automationMode {
	case "schedule":
		return status != "paused" && schedulePattern != nil && strings.TrimSpace(*schedulePattern) != ""
	case "heartbeat":
		return heartbeatInterval != nil && *heartbeatInterval > 0
	default:
		return false
	}
}

// NormalizeTaskPage bounds and defaults ListTasks pagination.
func NormalizeTaskPage(limit, offset int32) (int, int, error) {
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset must be non-negative")
	}
	if limit < 0 {
		return 0, 0, fmt.Errorf("limit must be non-negative")
	}
	if limit == 0 {
		limit = TaskDefaultPageLimit
	}
	if limit > TaskMaxPageLimit {
		return 0, 0, fmt.Errorf("limit must be at most %d", TaskMaxPageLimit)
	}
	return int(limit), int(offset), nil
}
