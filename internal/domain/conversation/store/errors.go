package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrorKind classifies persistence failures without exposing SQL text or
// bound values.
type ErrorKind string

const (
	// ErrorKindInvalidInput marks NOT NULL, CHECK, type, length, and numeric
	// conversion violations plus caller-side validation failures.
	ErrorKindInvalidInput ErrorKind = "invalid input"
	// ErrorKindConflict marks unique and exclusion constraint violations.
	ErrorKindConflict ErrorKind = "conflict"
	// ErrorKindReference marks foreign-key violations and missing or
	// out-of-scope referenced rows.
	ErrorKindReference ErrorKind = "missing reference"
	// ErrorKindPermission marks an operation refused by workspace row
	// management rules.
	ErrorKindPermission ErrorKind = "permission denied"
	// ErrorKindDatabase marks any other database failure.
	ErrorKindDatabase ErrorKind = "database failure"
)

var (
	// ErrNilDB is returned when a store has no database handle.
	ErrNilDB = errors.New("conversation/store: nil database")
	// ErrInvalidInput matches validation failures and invalid database input
	// errors (NOT NULL, CHECK, type, length, numeric conversion).
	ErrInvalidInput = errors.New("conversation/store: invalid input")
	// ErrConflict matches any unique/exclusion constraint violation.
	ErrConflict = errors.New("conversation/store: conflict")
	// ErrClientIDConflict matches topics_client_id_user_id_unique.
	ErrClientIDConflict = errors.New("conversation/store: topic client id already exists for user")
	// ErrTopicIDConflict matches topics_pkey.
	ErrTopicIDConflict = errors.New("conversation/store: topic id already exists")
	// ErrMessageClientIDConflict matches message_client_id_user_unique.
	ErrMessageClientIDConflict = errors.New("conversation/store: message client id already exists for user")
	// ErrMessageIDConflict matches messages_pkey.
	ErrMessageIDConflict = errors.New("conversation/store: message id already exists")
	// ErrMessageNotFound marks a visible message lookup/write target that is
	// missing, trashed or outside caller scope.
	ErrMessageNotFound = errors.New("conversation/store: message not found")
	// ErrMessagePluginNotFound marks a message_plugins row that is missing or
	// outside caller scope.
	ErrMessagePluginNotFound = errors.New("conversation/store: message plugin not found")
	// ErrMessageGroupNotFound marks a message_groups row that is missing or
	// outside caller scope.
	ErrMessageGroupNotFound = errors.New("conversation/store: message group not found")
	// ErrMessageGroupScope marks a compression group whose members or source
	// groups belong to another conversation, topic or thread.
	ErrMessageGroupScope = errors.New("conversation/store: message group scope mismatch")
	// ErrToolCallNotFound marks a tool_call_id with no visible plugin row.
	ErrToolCallNotFound = errors.New("conversation/store: tool call not found")
	// ErrExternalServiceUnavailable marks a fail-closed operation that depends
	// on a model/RAG/agent-runtime service absent from the native data plane.
	ErrExternalServiceUnavailable = errors.New("conversation/store: external service unavailable")
	// ErrThreadClientIDConflict matches threads_client_id_user_id_unique.
	ErrThreadClientIDConflict = errors.New("conversation/store: thread client id already exists for user")
	// ErrThreadIDConflict matches threads_pkey.
	ErrThreadIDConflict = errors.New("conversation/store: thread id already exists")
	// ErrTopicShareIDConflict matches topic_shares_pkey.
	ErrTopicShareIDConflict = errors.New("conversation/store: topic share id already exists")
	// ErrTopicShareTopicConflict matches topic_shares_topic_id_unique.
	ErrTopicShareTopicConflict = errors.New("conversation/store: topic share already exists for topic")
	// ErrTopicNotFound marks a missing, soft-deleted or out-of-scope topic
	// referenced by a topic-scoped write such as enabling a share.
	ErrTopicNotFound = errors.New("conversation/store: topic not found")
	// ErrDocumentNotFound marks a missing, soft-deleted or out-of-scope
	// document referenced by a topic document association.
	ErrDocumentNotFound = errors.New("conversation/store: document not found")
	// ErrTrashItemNotFound marks a recycle-bin registry row that is missing,
	// already restored/purged, not a root, unsupported, or outside caller
	// scope.
	ErrTrashItemNotFound = errors.New("conversation/store: trash item not found")
	// ErrTrashParentTrashed marks a restore whose parent resource is still in
	// the recycle bin.
	ErrTrashParentTrashed = errors.New("conversation/store: parent resource is in the recycle bin")
	// ErrTrashPurgeBlocked marks a purge that cannot proceed without touching
	// related live rows (for example a moderated topic comment with replies).
	ErrTrashPurgeBlocked = errors.New("conversation/store: trash purge blocked")
	// ErrModerationExpired marks a moderated comment whose recovery window has
	// already passed.
	ErrModerationExpired = errors.New("conversation/store: moderation recovery window has expired")
	// ErrReferenceViolation matches foreign-key violations and referenced
	// rows missing or outside the caller's scope.
	ErrReferenceViolation = errors.New("conversation/store: missing reference")
	// ErrConversationContextNotFound marks an agent/session lookup that does
	// not resolve inside the caller's scope.
	ErrConversationContextNotFound = errors.New("conversation/store: conversation context not found")
	// ErrConversationContextInvalid marks a group or multi-agent session used
	// where a single agent context is required.
	ErrConversationContextInvalid = errors.New("conversation/store: conversation context is not a single agent")
	// ErrTopicMessageNotFound marks a fork or branch boundary message that is
	// missing from the source topic.
	ErrTopicMessageNotFound = errors.New("conversation/store: topic message not found")
	// ErrImportNoValidMessages marks an import payload with no importable
	// non-system messages or an unrecognized JSON shape.
	ErrImportNoValidMessages = errors.New("conversation/store: import has no valid messages")
	// ErrPermissionDenied marks an operation refused by workspace row
	// management rules (for example a non-admin moving another member's goal).
	ErrPermissionDenied = errors.New("conversation/store: permission denied")
	// ErrDatabase matches unclassified database errors.
	ErrDatabase = errors.New("conversation/store: database error")
)

// Error is the typed error returned by topic store operations. Error() includes
// the operation, classification, SQLSTATE, and constraint name only — never SQL
// text, bound values, or raw driver messages.
type Error struct {
	Op         string
	Kind       ErrorKind
	SQLState   string
	Constraint string
	Sentinels  []error
	cause      error
}

// Error implements error.
func (e *Error) Error() string {
	switch {
	case e.Constraint != "":
		return fmt.Sprintf("conversation/store: %s: %s (constraint %s)", e.Op, e.Kind, e.Constraint)
	case e.SQLState != "":
		return fmt.Sprintf("conversation/store: %s: %s (SQLSTATE %s)", e.Op, e.Kind, e.SQLState)
	default:
		return fmt.Sprintf("conversation/store: %s: %s", e.Op, e.Kind)
	}
}

// Is lets errors.Is match the classification and more specific sentinels.
func (e *Error) Is(target error) bool {
	for _, sentinel := range e.Sentinels {
		if errors.Is(sentinel, target) {
			return true
		}
	}
	return false
}

// Unwrap exposes the sentinels for errors.Is/errors.As.
func (e *Error) Unwrap() error {
	switch len(e.Sentinels) {
	case 0:
		return e.cause
	case 1:
		return e.Sentinels[0]
	default:
		return errors.Join(e.Sentinels...)
	}
}

// Cause returns the original driver error for diagnostics. Do not log it to
// untrusted surfaces.
func (e *Error) Cause() error {
	return e.cause
}

func contextError(op string, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("conversation/store: %s: %w", op, err)
	}
	return nil
}

func mapDBError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("conversation/store: %s: %w", op, err)
	}
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("conversation/store: %s: %w", op, ctx.Err())
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		storeErr := &Error{
			Op:         op,
			SQLState:   pgErr.Code,
			Constraint: pgErr.ConstraintName,
			cause:      err,
		}
		switch pgErr.Code {
		case "23505", "23P01":
			storeErr.Kind = ErrorKindConflict
			storeErr.Sentinels = conflictSentinels(pgErr.ConstraintName)
		case "23503":
			storeErr.Kind = ErrorKindReference
			storeErr.Sentinels = []error{ErrReferenceViolation}
		case "23502", "23514", "22001", "22003", "22P02", "22007", "22008", "22012":
			storeErr.Kind = ErrorKindInvalidInput
			storeErr.Sentinels = []error{ErrInvalidInput}
		default:
			storeErr.Kind = ErrorKindDatabase
			storeErr.Sentinels = []error{ErrDatabase}
		}
		return storeErr
	}

	return &Error{
		Op:        op,
		Kind:      ErrorKindDatabase,
		Sentinels: []error{ErrDatabase},
		cause:     err,
	}
}

func conflictSentinels(constraint string) []error {
	sentinels := []error{ErrConflict}
	sentinels = append(sentinels, channelConflictSentinels(constraint)...)
	sentinels = append(sentinels, meetingConflictSentinels(constraint)...)
	sentinels = append(sentinels, contactConflictSentinels(constraint)...)
	switch constraint {
	case "topics_client_id_user_id_unique":
		sentinels = append(sentinels, ErrClientIDConflict)
	case "topics_pkey":
		sentinels = append(sentinels, ErrTopicIDConflict)
	case "message_client_id_user_unique":
		sentinels = append(sentinels, ErrMessageClientIDConflict)
	case "messages_pkey":
		sentinels = append(sentinels, ErrMessageIDConflict)
	case "threads_client_id_user_id_unique":
		sentinels = append(sentinels, ErrThreadClientIDConflict)
	case "threads_pkey":
		sentinels = append(sentinels, ErrThreadIDConflict)
	case "topic_shares_pkey":
		sentinels = append(sentinels, ErrTopicShareIDConflict)
	case "topic_shares_topic_id_unique":
		sentinels = append(sentinels, ErrTopicShareTopicConflict)
	}
	return sentinels
}

func permissionDeniedError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindPermission,
		Sentinels: []error{ErrPermissionDenied},
		cause:     fmt.Errorf("%s", detail),
	}
}

func invalidInputError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput},
		cause:     fmt.Errorf("%s", detail),
	}
}

func referenceError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation},
		cause:     fmt.Errorf("%s", detail),
	}
}

func topicNotFoundStoreError(op string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, ErrTopicNotFound},
		cause:     fmt.Errorf("topic is missing, soft-deleted or outside scope"),
	}
}

func documentNotFoundStoreError(op string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, ErrDocumentNotFound},
		cause:     fmt.Errorf("document is missing, soft-deleted or outside scope"),
	}
}

func moderationExpiredStoreError(op string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput, ErrModerationExpired},
		cause:     fmt.Errorf("moderation recovery window has expired"),
	}
}

func trashItemNotFoundStoreError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, ErrTrashItemNotFound},
		cause:     fmt.Errorf("%s", detail),
	}
}

func trashParentTrashedStoreError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, ErrTrashParentTrashed},
		cause:     fmt.Errorf("%s", detail),
	}
}

func trashPurgeBlockedStoreError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput, ErrTrashPurgeBlocked},
		cause:     fmt.Errorf("%s", detail),
	}
}

func conversationContextNotFoundError(op string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, ErrConversationContextNotFound},
		cause:     fmt.Errorf("conversation context not found"),
	}
}

func conversationContextInvalidError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput, ErrConversationContextInvalid},
		cause:     fmt.Errorf("%s", detail),
	}
}

func topicMessageNotFoundError(op string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput, ErrTopicMessageNotFound},
		cause:     fmt.Errorf("topic message not found"),
	}
}

func importNoValidMessagesError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput, ErrImportNoValidMessages},
		cause:     fmt.Errorf("%s", detail),
	}
}
