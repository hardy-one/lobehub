package core

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// DefaultCronTimezone mirrors the baseline agent_cron_jobs.timezone default.
const DefaultCronTimezone = "UTC"

// History job types and statuses mirror packages/database/src/schemas/agentHistoryJob.ts.
const (
	HistoryJobTypeTransfer = "transfer"
	HistoryJobTypeCopy     = "copy"

	HistoryJobStatusPending   = "pending"
	HistoryJobStatusCompleted = "completed"
)

var standardCronParser = cron.NewParser(
	cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow,
)

// ValidateCronPattern accepts a standard five-field cron expression. The
// baseline stores the pattern verbatim; validating it here keeps invalid
// schedules out of persisted rows without implementing an executor.
func ValidateCronPattern(value string) error {
	pattern := strings.TrimSpace(value)
	if pattern == "" {
		return validationErr("cronPattern", "is required")
	}
	if _, err := standardCronParser.Parse(pattern); err != nil {
		return validationErr("cronPattern", "must be a valid five-field cron expression")
	}
	return nil
}

// ValidateCronTimezone accepts an IANA timezone name or "UTC".
func ValidateCronTimezone(value string) error {
	timezone := strings.TrimSpace(value)
	if timezone == "" {
		return validationErr("timezone", "is required")
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return validationErr("timezone", "must be a valid IANA timezone")
	}
	return nil
}

// ValidateCronMaxExecutions validates the nullable execution cap.
func ValidateCronMaxExecutions(value *int) error {
	if value != nil && *value < 0 {
		return validationErr("maxExecutions", "must not be negative")
	}
	return nil
}

// ValidateExecutionConditions validates the known agent_cron_jobs
// execution_conditions JSON object fields while leaving unknown keys intact.
func ValidateExecutionConditions(value map[string]any) error {
	if value == nil {
		return nil
	}
	if days, ok := value["activeDays"]; ok && days != nil {
		values, err := toAnySlice(days)
		if err != nil {
			return validationErr("executionConditions.activeDays", "must be an array of weekdays")
		}
		for _, raw := range values {
			day, err := toExactInt(raw)
			if err != nil || day < 0 || day > 6 {
				return validationErr("executionConditions.activeDays", "must contain integers between 0 and 6")
			}
		}
	}
	if hours, ok := value["activeHours"]; ok && hours != nil {
		object, ok := hours.(map[string]any)
		if !ok {
			return validationErr("executionConditions.activeHours", "must be an object")
		}
		startRaw, hasStart := object["start"]
		endRaw, hasEnd := object["end"]
		if !hasStart || !hasEnd {
			return validationErr("executionConditions.activeHours", "requires start and end")
		}
		start, err := toExactInt(startRaw)
		if err != nil || start < 0 || start > 23 {
			return validationErr("executionConditions.activeHours.start", "must be between 0 and 23")
		}
		end, err := toExactInt(endRaw)
		if err != nil || end < 0 || end > 23 {
			return validationErr("executionConditions.activeHours.end", "must be between 0 and 23")
		}
	}
	if raw, ok := value["maxExecutionsPerDay"]; ok && raw != nil {
		limit, err := toExactInt(raw)
		if err != nil || limit < 0 {
			return validationErr("executionConditions.maxExecutionsPerDay", "must be a non-negative integer")
		}
	}
	return nil
}

func toAnySlice(value any) ([]any, error) {
	switch typed := value.(type) {
	case []any:
		return typed, nil
	case []string:
		values := make([]any, len(typed))
		for index, item := range typed {
			values[index] = item
		}
		return values, nil
	case []int:
		values := make([]any, len(typed))
		for index, item := range typed {
			values[index] = item
		}
		return values, nil
	case []int32:
		values := make([]any, len(typed))
		for index, item := range typed {
			values[index] = item
		}
		return values, nil
	case []int64:
		values := make([]any, len(typed))
		for index, item := range typed {
			values[index] = item
		}
		return values, nil
	case []float64:
		values := make([]any, len(typed))
		for index, item := range typed {
			values[index] = item
		}
		return values, nil
	default:
		return nil, fmt.Errorf("not a slice")
	}
}

func toExactInt(value any) (int, error) {
	switch typed := value.(type) {
	case int:
		return typed, nil
	case int32:
		return int(typed), nil
	case int64:
		return int(typed), nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed {
			return 0, fmt.Errorf("not an integer")
		}
		return int(typed), nil
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, err
		}
		return int(parsed), nil
	default:
		return 0, fmt.Errorf("not a number")
	}
}

// ValidateHistoryJobType validates the job discriminator.
func ValidateHistoryJobType(value string) error {
	switch strings.TrimSpace(value) {
	case HistoryJobTypeTransfer, HistoryJobTypeCopy:
		return nil
	default:
		return validationErr("type", "must be transfer or copy")
	}
}

// ValidateHistoryJobStatus validates the persisted status enum.
func ValidateHistoryJobStatus(value string) error {
	switch strings.TrimSpace(value) {
	case HistoryJobStatusPending, HistoryJobStatusCompleted:
		return nil
	default:
		return validationErr("status", "must be pending or completed")
	}
}

// ValidateHistoryJobPayload validates the type-specific payload shapes that
// the baseline copy/transfer job models rely on.
func ValidateHistoryJobPayload(jobType string, payload map[string]any) error {
	if payload == nil {
		return nil
	}
	switch strings.TrimSpace(jobType) {
	case HistoryJobTypeCopy:
		if raw, ok := payload["agents"]; ok && raw != nil {
			if err := validateAgentIDPairs(raw, "payload.agents"); err != nil {
				return err
			}
		}
		if raw, ok := payload["group"]; ok && raw != nil {
			group, ok := raw.(map[string]any)
			if !ok {
				return validationErr("payload.group", "must be an object")
			}
			if stringValue(group["sourceGroupId"]) == "" || stringValue(group["newGroupId"]) == "" {
				return validationErr("payload.group", "requires sourceGroupId and newGroupId")
			}
		}
	case HistoryJobTypeTransfer:
		if raw, ok := payload["agentIdRemap"]; ok && raw != nil {
			if err := validateAgentIDPairs(raw, "payload.agentIdRemap"); err != nil {
				return err
			}
		}
		if raw, ok := payload["detachSessionIds"]; ok && raw != nil {
			values, err := toAnySlice(raw)
			if err != nil {
				return validationErr("payload.detachSessionIds", "must be an array of session ids")
			}
			for _, item := range values {
				if stringValue(item) == "" {
					return validationErr("payload.detachSessionIds", "values must not be blank")
				}
			}
		}
	}
	return nil
}

func validateAgentIDPairs(raw any, field string) error {
	values, err := toAnySlice(raw)
	if err != nil || len(values) == 0 {
		return validationErr(field, "must be a non-empty array of agent id pairs")
	}
	for _, item := range values {
		pair, ok := item.(map[string]any)
		if !ok {
			return validationErr(field, "entries must be objects")
		}
		if stringValue(pair["sourceAgentId"]) == "" || stringValue(pair["newAgentId"]) == "" {
			return validationErr(field, "entries require sourceAgentId and newAgentId")
		}
	}
	return nil
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

// ValidateHistoryJobProgress validates the completed/total topic counters.
func ValidateHistoryJobProgress(completedTopics, totalTopics int) error {
	if totalTopics < 0 {
		return validationErr("totalTopics", "must not be negative")
	}
	if completedTopics < 0 {
		return validationErr("completedTopics", "must not be negative")
	}
	if completedTopics > totalTopics {
		return validationErr("completedTopics", "must not exceed totalTopics")
	}
	return nil
}
