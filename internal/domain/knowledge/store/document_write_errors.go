package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// WriteErrorKind classifies document write failures without exposing SQL text
// or row values.
type WriteErrorKind string

const (
	// WriteErrorInvalidInput marks NOT NULL, CHECK, type conversion and length
	// violations.
	WriteErrorInvalidInput WriteErrorKind = "invalid input"
	// WriteErrorConflict marks unique and exclusion constraint violations.
	WriteErrorConflict WriteErrorKind = "conflict"
	// WriteErrorReference marks foreign-key violations.
	WriteErrorReference WriteErrorKind = "missing reference"
	// WriteErrorDatabase marks other database failures.
	WriteErrorDatabase WriteErrorKind = "database failure"
)

var (
	// ErrInvalidInput matches writes rejected by NOT NULL, CHECK, type or
	// length constraints.
	ErrInvalidInput = errors.New("knowledge/store: invalid document input")
	// ErrConflict matches unique and exclusion constraint violations.
	ErrConflict = errors.New("knowledge/store: document conflict")
	// ErrReferenceViolation matches foreign-key violations.
	ErrReferenceViolation = errors.New("knowledge/store: document reference violation")
	// ErrDatabase matches database failures that do not fit another category.
	ErrDatabase = errors.New("knowledge/store: document database error")
	// ErrTargetWorkspaceNotFound marks knowledge-base transfer/copy targets
	// whose workspace id does not exist (the baseline relies on the
	// knowledge_bases.workspace_id FK; the API maps it to Connect NotFound).
	// It wraps ErrNotFound so callers checking either sentinel match.
	ErrTargetWorkspaceNotFound = fmt.Errorf("%w: target workspace not found", ErrNotFound)
)

// WriteError is the typed error returned by document write methods. Its
// message contains the operation, classification, SQLSTATE and constraint
// name only; it never includes SQL text, bound values or the driver's raw
// error. Use Cause to inspect the underlying error for diagnostics.
type WriteError struct {
	Op         string
	Kind       WriteErrorKind
	SQLState   string
	Constraint string
	cause      error
}

func (e *WriteError) Error() string {
	switch {
	case e.Constraint != "":
		return fmt.Sprintf("knowledge/store: %s: %s (constraint %s)", e.Op, e.Kind, e.Constraint)
	case e.SQLState != "":
		return fmt.Sprintf("knowledge/store: %s: %s (SQLSTATE %s)", e.Op, e.Kind, e.SQLState)
	default:
		return fmt.Sprintf("knowledge/store: %s: %s", e.Op, e.Kind)
	}
}

// Unwrap maps the error to the package sentinel used with errors.Is.
func (e *WriteError) Unwrap() error {
	switch e.Kind {
	case WriteErrorInvalidInput:
		return ErrInvalidInput
	case WriteErrorConflict:
		return ErrConflict
	case WriteErrorReference:
		return ErrReferenceViolation
	default:
		return ErrDatabase
	}
}

// Cause returns the underlying driver error for diagnostics. The driver text
// is not part of Error(); avoid logging it to untrusted surfaces.
func (e *WriteError) Cause() error {
	return e.cause
}

// mapWriteError classifies a write/read error without leaking SQL details.
// Context cancellation and deadlines propagate as wrapped context errors so
// errors.Is works for callers.
func mapWriteError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("knowledge/store: %s: %w", op, err)
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("knowledge/store: %s: %w", op, ctxErr)
		}
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		kind := WriteErrorDatabase
		switch pgErr.Code {
		case "23505", "23P01":
			kind = WriteErrorConflict
		case "23503":
			kind = WriteErrorReference
		case "23502", "23514", "22001", "22003", "22P02", "22007", "22008", "22012":
			kind = WriteErrorInvalidInput
		}
		return &WriteError{
			Op:         op,
			Kind:       kind,
			SQLState:   pgErr.Code,
			Constraint: pgErr.ConstraintName,
			cause:      err,
		}
	}
	return &WriteError{Op: op, Kind: WriteErrorDatabase, cause: err}
}
