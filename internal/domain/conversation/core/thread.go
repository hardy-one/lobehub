package core

import "strings"

// ThreadType mirrors THREAD_TYPE in
// packages/database/src/schemas/topic.ts and packages/types/src/topic/thread.ts:
// continuation | standalone | isolation | eval.
type ThreadType string

const (
	ThreadTypeContinuation ThreadType = "continuation"
	ThreadTypeStandalone   ThreadType = "standalone"
	ThreadTypeIsolation    ThreadType = "isolation"
	ThreadTypeEval         ThreadType = "eval"
)

var validThreadTypes = map[ThreadType]struct{}{
	ThreadTypeContinuation: {},
	ThreadTypeStandalone:   {},
	ThreadTypeIsolation:    {},
	ThreadTypeEval:         {},
}

// IsValidThreadType reports whether value is one of the baseline THREAD_TYPE
// values.
func IsValidThreadType(value string) bool {
	_, ok := validThreadTypes[ThreadType(value)]
	return ok
}

// ThreadStatus mirrors THREAD_STATUS in packages/database/src/schemas/topic.ts
// and ThreadStatus in packages/types/src/topic/thread.ts:
// active | processing | pending | inReview | todo | cancel | completed | failed.
type ThreadStatus string

const (
	ThreadStatusActive     ThreadStatus = "active"
	ThreadStatusProcessing ThreadStatus = "processing"
	ThreadStatusPending    ThreadStatus = "pending"
	ThreadStatusInReview   ThreadStatus = "inReview"
	ThreadStatusTodo       ThreadStatus = "todo"
	ThreadStatusCancel     ThreadStatus = "cancel"
	ThreadStatusCompleted  ThreadStatus = "completed"
	ThreadStatusFailed     ThreadStatus = "failed"
)

var validThreadStatuses = map[ThreadStatus]struct{}{
	ThreadStatusActive:     {},
	ThreadStatusProcessing: {},
	ThreadStatusPending:    {},
	ThreadStatusInReview:   {},
	ThreadStatusTodo:       {},
	ThreadStatusCancel:     {},
	ThreadStatusCompleted:  {},
	ThreadStatusFailed:     {},
}

// IsValidThreadStatus reports whether value is one of the baseline THREAD_STATUS
// values. The database column is plain text; validation here keeps native
// writes within the TypeScript schema's enum.
func IsValidThreadStatus(value string) bool {
	_, ok := validThreadStatuses[ThreadStatus(value)]
	return ok
}

// DefaultThreadStatus resolves the status used when a create omits one,
// matching ThreadModel.create's `{ status: ThreadStatus.Active, ...params }`.
// An explicit status must be one of the known values.
func DefaultThreadStatus(value *string) (string, bool) {
	if value == nil {
		return string(ThreadStatusActive), true
	}
	if !IsValidThreadStatus(*value) {
		return "", false
	}
	return *value, true
}

// NormalizeThreadQueryType validates an optional type filter. Empty means no
// filter.
func NormalizeThreadQueryType(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", true
	}
	if !IsValidThreadType(trimmed) {
		return "", false
	}
	return trimmed, true
}
