package app

import "errors"

// ServiceErrorKind classifies the business errors returned by the model
// catalog / generation / usage services.
type ServiceErrorKind string

const (
	// ServiceErrorInvalidInput marks invalid caller input.
	ServiceErrorInvalidInput ServiceErrorKind = "invalid_input"
	// ServiceErrorNotFound marks a missing row inside the caller scope.
	ServiceErrorNotFound ServiceErrorKind = "not_found"
	// ServiceErrorConflict marks a duplicate unique key.
	ServiceErrorConflict ServiceErrorKind = "conflict"
	// ServiceErrorForbidden marks a caller that may not mutate a visible row.
	ServiceErrorForbidden ServiceErrorKind = "forbidden"
	// ServiceErrorFailedPrecondition marks a business precondition failure.
	ServiceErrorFailedPrecondition ServiceErrorKind = "failed_precondition"
	// ServiceErrorInternal marks an unexpected backend failure.
	ServiceErrorInternal ServiceErrorKind = "internal"
)

// ServiceError is the caller-safe error returned by the model business
// services. Message is always safe to expose; Err keeps the wrapped cause for
// internal logging and never reaches the wire.
type ServiceError struct {
	Kind    ServiceErrorKind
	Message string
	Err     error
}

// Error implements error.
func (e *ServiceError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" {
		return e.Message
	}
	return string(e.Kind)
}

// Unwrap returns the wrapped cause.
func (e *ServiceError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AsServiceError extracts a typed service error.
func AsServiceError(err error) (*ServiceError, bool) {
	var typed *ServiceError
	if errors.As(err, &typed) {
		return typed, true
	}
	return nil, false
}

// IsServiceErrorKind reports whether err is a ServiceError of kind.
func IsServiceErrorKind(err error, kind ServiceErrorKind) bool {
	typed, ok := AsServiceError(err)
	return ok && typed.Kind == kind
}

func invalidInputError(message string) error {
	return &ServiceError{Kind: ServiceErrorInvalidInput, Message: message}
}

func notFoundError(message string) error {
	return &ServiceError{Kind: ServiceErrorNotFound, Message: message}
}

func conflictError(message string) error {
	return &ServiceError{Kind: ServiceErrorConflict, Message: message}
}

func forbiddenError(message string) error {
	return &ServiceError{Kind: ServiceErrorForbidden, Message: message}
}

func failedPreconditionError(message string) error {
	return &ServiceError{Kind: ServiceErrorFailedPrecondition, Message: message}
}

func internalServiceError(err error) error {
	return &ServiceError{Kind: ServiceErrorInternal, Message: "internal error", Err: err}
}
