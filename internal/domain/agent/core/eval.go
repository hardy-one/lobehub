package core

import (
	"math"
	"strings"
	"unicode/utf8"
)

const (
	EvalRunStatusIdle      = "idle"
	EvalRunStatusPending   = "pending"
	EvalRunStatusRunning   = "running"
	EvalRunStatusCompleted = "completed"
	EvalRunStatusFailed    = "failed"
	EvalRunStatusAborted   = "aborted"
	EvalRunStatusExternal  = "external"

	EvalRunTopicStatusPending    = "pending"
	EvalRunTopicStatusRunning    = "running"
	EvalRunTopicStatusPassed     = "passed"
	EvalRunTopicStatusFailed     = "failed"
	EvalRunTopicStatusError      = "error"
	EvalRunTopicStatusTimeout    = "timeout"
	EvalRunTopicStatusExternal   = "external"
	EvalRunTopicStatusCompleted  = "completed"
	EvalRunTopicStatusJudgeError = "judge_error"

	EvalMemoryLayerActivity   = "activity"
	EvalMemoryLayerContext    = "context"
	EvalMemoryLayerIdentity   = "identity"
	EvalMemoryLayerPersona    = "persona"
	EvalMemoryLayerPreference = "preference"

	EvalMemorySourceAgent   = "agent"
	EvalMemorySourceFixture = "fixture"

	EvalFixedMetadataKind   = "lobe-bench"
	EvalEmbeddingDimensions = 1024
	MaxEvalIdentifierLength = 255
	MaxEvalNameLength       = 255
	MaxEvalJSONBytes        = 1 << 20
)

var evalRunStatuses = map[string]struct{}{
	EvalRunStatusIdle:      {},
	EvalRunStatusPending:   {},
	EvalRunStatusRunning:   {},
	EvalRunStatusCompleted: {},
	EvalRunStatusFailed:    {},
	EvalRunStatusAborted:   {},
	EvalRunStatusExternal:  {},
}

var terminalEvalRunStatuses = map[string]struct{}{
	EvalRunStatusCompleted: {},
	EvalRunStatusFailed:    {},
	EvalRunStatusAborted:   {},
	EvalRunStatusExternal:  {},
}

var evalRunTopicStatuses = map[string]struct{}{
	EvalRunTopicStatusPending:    {},
	EvalRunTopicStatusRunning:    {},
	EvalRunTopicStatusPassed:     {},
	EvalRunTopicStatusFailed:     {},
	EvalRunTopicStatusError:      {},
	EvalRunTopicStatusTimeout:    {},
	EvalRunTopicStatusExternal:   {},
	EvalRunTopicStatusCompleted:  {},
	EvalRunTopicStatusJudgeError: {},
}

var evalMemoryLayers = map[string]struct{}{
	EvalMemoryLayerActivity:   {},
	EvalMemoryLayerContext:    {},
	EvalMemoryLayerIdentity:   {},
	EvalMemoryLayerPersona:    {},
	EvalMemoryLayerPreference: {},
}

var evalMemorySources = map[string]struct{}{
	EvalMemorySourceAgent:   {},
	EvalMemorySourceFixture: {},
}

var evalModes = map[string]struct{}{
	"equals":           {},
	"contains":         {},
	"regex":            {},
	"starts-with":      {},
	"ends-with":        {},
	"any-of":           {},
	"numeric":          {},
	"extract-match":    {},
	"json-schema":      {},
	"javascript":       {},
	"python":           {},
	"llm-rubric":       {},
	"rule-checklist":   {},
	"factuality":       {},
	"answer-relevance": {},
	"similar":          {},
	"levenshtein":      {},
	"rubric":           {},
	"external":         {},
}

// ValidateEvalName rejects blank or oversized user-facing names.
func ValidateEvalName(field, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return validationErr(field, "is required")
	}
	if utf8.RuneCountInString(trimmed) > MaxEvalNameLength {
		return validationErr(field, "must be at most 255 characters")
	}
	return nil
}

// ValidateEvalIdentifier rejects blank or oversized stable identifiers.
func ValidateEvalIdentifier(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return validationErr("identifier", "is required")
	}
	if utf8.RuneCountInString(trimmed) > MaxEvalIdentifierLength {
		return validationErr("identifier", "must be at most 255 characters")
	}
	return nil
}

// ValidateOptionalEvalIdentifier validates a nullable environment identifier.
func ValidateOptionalEvalIdentifier(value *string) error {
	if value == nil {
		return nil
	}
	if strings.TrimSpace(*value) == "" {
		return validationErr("identifier", "must not be blank")
	}
	if utf8.RuneCountInString(strings.TrimSpace(*value)) > MaxEvalIdentifierLength {
		return validationErr("identifier", "must be at most 255 characters")
	}
	return nil
}

// IsEvalMode reports whether value is one of the persisted rubric modes.
func IsEvalMode(value string) bool {
	_, ok := evalModes[value]
	return ok
}

// ValidateEvalMode validates an optional eval mode.
func ValidateEvalMode(value *string) error {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	if !IsEvalMode(strings.TrimSpace(*value)) {
		return validationErr("evalMode", "is not a supported evaluation mode")
	}
	return nil
}

// IsEvalRunStatus reports whether value is a persisted run status.
func IsEvalRunStatus(value string) bool {
	_, ok := evalRunStatuses[value]
	return ok
}

// IsTerminalEvalRunStatus reports whether the run can no longer make progress.
func IsTerminalEvalRunStatus(value string) bool {
	_, ok := terminalEvalRunStatuses[value]
	return ok
}

// IsActiveEvalRunStatus reports whether work may still be in flight.
func IsActiveEvalRunStatus(value string) bool {
	return value == EvalRunStatusPending || value == EvalRunStatusRunning
}

// NormalizeEvalRunInitialStatus validates a create-time run status and defaults
// an omitted status to idle. External execution creates a claimable pending run.
func NormalizeEvalRunInitialStatus(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return EvalRunStatusIdle, nil
	}
	switch trimmed {
	case EvalRunStatusIdle, EvalRunStatusPending:
		return trimmed, nil
	default:
		return "", validationErr("status", "must be idle or pending for a new run")
	}
}

// CanTransitionEvalRunStatus defines the persisted run state machine. Terminal
// runs may only reopen through pending for a retry/rerun; equality is
// idempotent.
func CanTransitionEvalRunStatus(from, to string) bool {
	if !IsEvalRunStatus(from) || !IsEvalRunStatus(to) {
		return false
	}
	if from == to {
		return true
	}
	if IsTerminalEvalRunStatus(from) {
		return to == EvalRunStatusPending
	}
	switch from {
	case EvalRunStatusIdle:
		return to == EvalRunStatusPending || to == EvalRunStatusRunning ||
			to == EvalRunStatusAborted
	case EvalRunStatusPending:
		return to == EvalRunStatusRunning || to == EvalRunStatusFailed ||
			to == EvalRunStatusAborted
	case EvalRunStatusRunning:
		return to == EvalRunStatusCompleted || to == EvalRunStatusFailed ||
			to == EvalRunStatusAborted || to == EvalRunStatusExternal
	default:
		return false
	}
}

// IsEvalRunTopicStatus reports whether value is a persisted case-result status.
func IsEvalRunTopicStatus(value string) bool {
	_, ok := evalRunTopicStatuses[value]
	return ok
}

// NormalizeEvalRunTopicInitialStatus defaults an omitted case status to pending.
func NormalizeEvalRunTopicInitialStatus(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return EvalRunTopicStatusPending, nil
	}
	if !IsEvalRunTopicStatus(trimmed) {
		return "", validationErr("status", "is not a supported run topic status")
	}
	return trimmed, nil
}

// CanTransitionEvalRunTopicStatus defines the case-result state machine.
// Re-judging may flip between passed/failed or resolve a judge error, while
// execution errors are retried by replacing the association.
func CanTransitionEvalRunTopicStatus(from, to string) bool {
	if !IsEvalRunTopicStatus(from) || !IsEvalRunTopicStatus(to) {
		return false
	}
	if from == to {
		return true
	}
	switch from {
	case EvalRunTopicStatusPending, EvalRunTopicStatusRunning:
		return to != EvalRunTopicStatusPending
	case EvalRunTopicStatusJudgeError:
		return to == EvalRunTopicStatusPassed || to == EvalRunTopicStatusFailed
	case EvalRunTopicStatusPassed, EvalRunTopicStatusFailed:
		return to == EvalRunTopicStatusPassed || to == EvalRunTopicStatusFailed
	default:
		return false
	}
}

// ValidateEvalMemoryLayer validates a persisted memory layer.
func ValidateEvalMemoryLayer(value string) error {
	if _, ok := evalMemoryLayers[value]; !ok {
		return validationErr("layer", "is not a supported eval memory layer")
	}
	return nil
}

// ValidateEvalMemorySource validates where an eval memory entry came from.
func ValidateEvalMemorySource(value string) error {
	if _, ok := evalMemorySources[value]; !ok {
		return validationErr("source", "must be agent or fixture")
	}
	return nil
}

// ValidateEvalEmbedding checks the fixed 1024-dimension vector contract.
func ValidateEvalEmbedding(values []float64) error {
	if len(values) != 0 && len(values) != EvalEmbeddingDimensions {
		return validationErr("embedding", "must contain 1024 dimensions")
	}
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return validationErr("embedding", "must contain finite values")
		}
	}
	return nil
}

// IsFixedLobeBenchMetadata reports whether metadata classifies a row as a
// fixed Lobe Bench row, mirroring isFixedLobeBenchDataset.
func IsFixedLobeBenchMetadata(metadata map[string]any) bool {
	if metadata == nil {
		return false
	}
	kind, _ := metadata["kind"].(string)
	return kind == EvalFixedMetadataKind
}

// NormalizeExperimentBenchmarkIDs trims and de-duplicates benchmark ids while
// preserving request order.
func NormalizeExperimentBenchmarkIDs(ids []string, requireNonEmpty bool) ([]string, error) {
	if requireNonEmpty && len(ids) == 0 {
		return nil, validationErr("benchmarkIds", "must contain at least one benchmark")
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, validationErr("benchmarkIds", "must not contain a blank value")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	return unique, nil
}
