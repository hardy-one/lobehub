package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// StoreDataErrorKind classifies persistence failures for the OIDC,
// notification, handoff and push-token stores without exposing SQL text or
// bound values.
type StoreDataErrorKind string

const (
	// StoreDataErrorInvalidInput marks NOT NULL, CHECK, length and conversion
	// violations.
	StoreDataErrorInvalidInput StoreDataErrorKind = "invalid input"
	// StoreDataErrorConflict marks unique constraint violations.
	StoreDataErrorConflict StoreDataErrorKind = "conflict"
	// StoreDataErrorReference marks foreign-key violations.
	StoreDataErrorReference StoreDataErrorKind = "missing reference"
	// StoreDataErrorDatabase marks any other database failure.
	StoreDataErrorDatabase StoreDataErrorKind = "database failure"
)

// Sentinel errors for the OIDC / handoff / notification / push-token stores.
var (
	// ErrDataInvalidArgument marks malformed store arguments.
	ErrDataInvalidArgument = errors.New("identity/store: invalid data argument")
	// ErrDataEmptyUpdate marks an update patch with no fields.
	ErrDataEmptyUpdate = errors.New("identity/store: empty data update")
	// ErrDataInvalidInput matches validation and invalid database input errors.
	ErrDataInvalidInput = errors.New("identity/store: invalid data input")
	// ErrDataConflict matches any unique constraint violation.
	ErrDataConflict = errors.New("identity/store: data conflict")
	// ErrDataReferenceViolation matches foreign-key violations.
	ErrDataReferenceViolation = errors.New("identity/store: missing data reference")
	// ErrDataDatabase matches unclassified database errors.
	ErrDataDatabase = errors.New("identity/store: data database error")
	// ErrDataNotFound matches a scoped row lookup that found no visible row.
	ErrDataNotFound = errors.New("identity/store: data not found")

	// ErrOIDCClientIDTaken matches a duplicate oidc_clients.id.
	ErrOIDCClientIDTaken = errors.New("identity/store: oidc client id already exists")
	// ErrOAuthHandoffIDTaken matches a duplicate oauth_handoffs.id.
	ErrOAuthHandoffIDTaken = errors.New("identity/store: oauth handoff id already exists")
	// ErrNotificationIDTaken matches a duplicate notifications.id.
	ErrNotificationIDTaken = errors.New("identity/store: notification id already exists")
	// ErrNotificationDeliveryIDTaken matches a duplicate notification_deliveries.id.
	ErrNotificationDeliveryIDTaken = errors.New("identity/store: notification delivery id already exists")
	// ErrPushTokenIDTaken matches a duplicate push_tokens.id.
	ErrPushTokenIDTaken = errors.New("identity/store: push token id already exists")
	// ErrPushTokenDeviceTaken matches idx_push_tokens_user_device.
	ErrPushTokenDeviceTaken = errors.New("identity/store: push token device already registered")
)

// StoreDataError is the typed error returned by the OIDC, handoff,
// notification and push-token stores. Its Error() contains only the operation,
// classification, SQLSTATE and constraint name — never SQL text, bound values
// (secrets, tokens, payloads) or driver messages.
type StoreDataError struct {
	Op         string
	Kind       StoreDataErrorKind
	SQLState   string
	Constraint string
	sentinels  []error
	cause      error
}

// Error implements error.
func (e *StoreDataError) Error() string {
	switch {
	case e.Constraint != "":
		return fmt.Sprintf("identity/store: %s: %s (constraint %s)", e.Op, e.Kind, e.Constraint)
	case e.SQLState != "":
		return fmt.Sprintf("identity/store: %s: %s (SQLSTATE %s)", e.Op, e.Kind, e.SQLState)
	default:
		return fmt.Sprintf("identity/store: %s: %s", e.Op, e.Kind)
	}
}

// Is lets errors.Is match the classification and specific sentinels.
func (e *StoreDataError) Is(target error) bool {
	for _, sentinel := range e.sentinels {
		if errors.Is(sentinel, target) {
			return true
		}
	}
	return false
}

// Unwrap exposes the sentinels (or the original cause) for errors.Is/As.
func (e *StoreDataError) Unwrap() error {
	switch len(e.sentinels) {
	case 0:
		return e.cause
	case 1:
		return e.sentinels[0]
	default:
		return errors.Join(e.sentinels...)
	}
}

// Cause returns the original driver error for trusted diagnostics. Never log
// or return it to untrusted surfaces.
func (e *StoreDataError) Cause() error {
	return e.cause
}

func dataContextError(op string, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("identity/store: %s: %w", op, err)
	}
	return nil
}

func mapStoreDataError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("identity/store: %s: %w", op, err)
	}
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("identity/store: %s: %w", op, ctx.Err())
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		dataErr := &StoreDataError{
			Op:         op,
			SQLState:   pgErr.Code,
			Constraint: pgErr.ConstraintName,
			cause:      err,
		}
		switch pgErr.Code {
		case "23505":
			dataErr.Kind = StoreDataErrorConflict
			dataErr.sentinels = dataConflictSentinels(pgErr.ConstraintName)
		case "23503":
			dataErr.Kind = StoreDataErrorReference
			dataErr.sentinels = []error{ErrDataReferenceViolation}
		case "23502", "23514", "22001", "22003", "22P02", "22007", "22008", "22012":
			dataErr.Kind = StoreDataErrorInvalidInput
			dataErr.sentinels = []error{ErrDataInvalidInput}
		default:
			dataErr.Kind = StoreDataErrorDatabase
			dataErr.sentinels = []error{ErrDataDatabase}
		}
		return dataErr
	}
	return &StoreDataError{
		Op:        op,
		Kind:      StoreDataErrorDatabase,
		sentinels: []error{ErrDataDatabase},
		cause:     err,
	}
}

func dataConflictSentinels(constraint string) []error {
	sentinels := []error{ErrDataConflict}
	switch constraint {
	case "oidc_clients_pkey":
		sentinels = append(sentinels, ErrOIDCClientIDTaken)
	case "oauth_handoffs_pkey":
		sentinels = append(sentinels, ErrOAuthHandoffIDTaken)
	case "notifications_pkey":
		sentinels = append(sentinels, ErrNotificationIDTaken)
	case "notification_deliveries_pkey":
		sentinels = append(sentinels, ErrNotificationDeliveryIDTaken)
	case "push_tokens_pkey":
		sentinels = append(sentinels, ErrPushTokenIDTaken)
	case "idx_push_tokens_user_device":
		sentinels = append(sentinels, ErrPushTokenDeviceTaken)
	case "resource_transfer_requests_pending_resource_unique":
		sentinels = append(sentinels, ErrTransferRequestAlreadyPending)
	}
	return sentinels
}
