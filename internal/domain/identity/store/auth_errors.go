package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// AuthErrorKind classifies persistence failures without exposing SQL text or
// bound values.
type AuthErrorKind string

const (
	// AuthErrorKindInvalidInput marks NOT NULL, CHECK, length and conversion
	// violations on the authentication tables.
	AuthErrorKindInvalidInput AuthErrorKind = "invalid input"
	// AuthErrorKindConflict marks unique constraint violations.
	AuthErrorKindConflict AuthErrorKind = "conflict"
	// AuthErrorKindReference marks foreign-key violations.
	AuthErrorKindReference AuthErrorKind = "missing reference"
	// AuthErrorKindDatabase marks any other database failure.
	AuthErrorKindDatabase AuthErrorKind = "database failure"
)

var (
	// ErrAuthInvalidArgument is returned for malformed store arguments.
	ErrAuthInvalidArgument = errors.New("identity/store: invalid auth argument")
	// ErrAuthEmptyUpdate is returned when an auth update patch has no fields.
	ErrAuthEmptyUpdate = errors.New("identity/store: empty auth update")
	// ErrAuthInvalidInput matches validation and invalid database input errors.
	ErrAuthInvalidInput = errors.New("identity/store: invalid auth input")
	// ErrAuthConflict matches any unique constraint violation.
	ErrAuthConflict = errors.New("identity/store: auth conflict")
	// ErrAuthReferenceViolation matches foreign-key violations.
	ErrAuthReferenceViolation = errors.New("identity/store: missing auth reference")
	// ErrAuthDatabase matches unclassified database errors.
	ErrAuthDatabase = errors.New("identity/store: auth database error")

	// ErrAuthUserIDTaken matches a duplicate users.id.
	ErrAuthUserIDTaken = errors.New("identity/store: user id already exists")
	// ErrAuthEmailTaken matches users_email_unique.
	ErrAuthEmailTaken = errors.New("identity/store: email already exists")
	// ErrAuthUsernameTaken matches users_username_unique.
	ErrAuthUsernameTaken = errors.New("identity/store: username already exists")
	// ErrAuthPhoneTaken matches users_phone_unique.
	ErrAuthPhoneTaken = errors.New("identity/store: phone already exists")
	// ErrAuthNormalizedEmailTaken matches users_normalized_email_unique(_idx).
	ErrAuthNormalizedEmailTaken = errors.New("identity/store: normalized email already exists")
	// ErrAuthAccountIDTaken matches a duplicate accounts.id.
	ErrAuthAccountIDTaken = errors.New("identity/store: account id already exists")
	// ErrAuthAuthSessionIDTaken matches a duplicate auth_sessions.id.
	ErrAuthAuthSessionIDTaken = errors.New("identity/store: auth session id already exists")
	// ErrAuthAuthSessionTokenTaken matches auth_sessions_token_unique.
	ErrAuthAuthSessionTokenTaken = errors.New("identity/store: auth session token already exists")
	// ErrAuthVerificationIDTaken matches a duplicate verifications.id.
	ErrAuthVerificationIDTaken = errors.New("identity/store: verification id already exists")
	// ErrAuthPasskeyIDTaken matches a duplicate passkey.id.
	ErrAuthPasskeyIDTaken = errors.New("identity/store: passkey id already exists")
	// ErrAuthPasskeyCredentialTaken matches the unique passkey credentialID index.
	ErrAuthPasskeyCredentialTaken = errors.New("identity/store: passkey credential id already exists")
	// ErrAuthTwoFactorIDTaken matches a duplicate two_factor.id.
	ErrAuthTwoFactorIDTaken = errors.New("identity/store: two factor id already exists")
)

// AuthError is the typed error returned by auth store operations. Its Error()
// contains only the operation, classification, SQLSTATE and constraint name —
// never SQL text, bound values (tokens, secrets, emails) or driver messages.
type AuthError struct {
	Op         string
	Kind       AuthErrorKind
	SQLState   string
	Constraint string
	Sentinels  []error
	cause      error
}

// Error implements error.
func (e *AuthError) Error() string {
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
func (e *AuthError) Is(target error) bool {
	for _, sentinel := range e.Sentinels {
		if errors.Is(sentinel, target) {
			return true
		}
	}
	return false
}

// Unwrap exposes the sentinels (or the original cause) for errors.Is/errors.As.
func (e *AuthError) Unwrap() error {
	switch len(e.Sentinels) {
	case 0:
		return e.cause
	case 1:
		return e.Sentinels[0]
	default:
		return errors.Join(e.Sentinels...)
	}
}

// Cause returns the original driver error for trusted diagnostics. Never log
// or return it to untrusted surfaces.
func (e *AuthError) Cause() error {
	return e.cause
}

func authContextError(op string, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("identity/store: %s: %w", op, err)
	}
	return nil
}

func mapAuthDBError(op string, ctx context.Context, err error) error {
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
		authErr := &AuthError{
			Op:         op,
			SQLState:   pgErr.Code,
			Constraint: pgErr.ConstraintName,
			cause:      err,
		}
		switch pgErr.Code {
		case "23505":
			authErr.Kind = AuthErrorKindConflict
			authErr.Sentinels = authConflictSentinels(pgErr.ConstraintName)
		case "23503":
			authErr.Kind = AuthErrorKindReference
			authErr.Sentinels = []error{ErrAuthReferenceViolation}
		case "23502", "23514", "22001", "22003", "22P02", "22007", "22008", "22012":
			authErr.Kind = AuthErrorKindInvalidInput
			authErr.Sentinels = []error{ErrAuthInvalidInput}
		default:
			authErr.Kind = AuthErrorKindDatabase
			authErr.Sentinels = []error{ErrAuthDatabase}
		}
		return authErr
	}

	return &AuthError{
		Op:        op,
		Kind:      AuthErrorKindDatabase,
		Sentinels: []error{ErrAuthDatabase},
		cause:     err,
	}
}

func authConflictSentinels(constraint string) []error {
	sentinels := []error{ErrAuthConflict}
	switch constraint {
	case "users_pkey":
		sentinels = append(sentinels, ErrAuthUserIDTaken)
	case "users_email_unique":
		sentinels = append(sentinels, ErrAuthEmailTaken)
	case "users_username_unique":
		sentinels = append(sentinels, ErrAuthUsernameTaken)
	case "users_phone_unique":
		sentinels = append(sentinels, ErrAuthPhoneTaken)
	case "users_normalized_email_unique", "users_normalized_email_unique_idx":
		sentinels = append(sentinels, ErrAuthNormalizedEmailTaken)
	case "accounts_pkey":
		sentinels = append(sentinels, ErrAuthAccountIDTaken)
	case "auth_sessions_pkey":
		sentinels = append(sentinels, ErrAuthAuthSessionIDTaken)
	case "auth_sessions_token_unique":
		sentinels = append(sentinels, ErrAuthAuthSessionTokenTaken)
	case "verifications_pkey":
		sentinels = append(sentinels, ErrAuthVerificationIDTaken)
	case "passkey_pkey":
		sentinels = append(sentinels, ErrAuthPasskeyIDTaken)
	case "passkey_credential_id_unique":
		sentinels = append(sentinels, ErrAuthPasskeyCredentialTaken)
	case "two_factor_pkey":
		sentinels = append(sentinels, ErrAuthTwoFactorIDTaken)
	}
	return sentinels
}
