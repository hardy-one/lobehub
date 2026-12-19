package auth

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// ErrorKind classifies an authentication failure.
type ErrorKind string

const (
	// ErrorKindMissing reports that required provider credentials were absent.
	ErrorKindMissing ErrorKind = "missing"
	// ErrorKindInvalid reports malformed credentials, a signing setup error, or
	// a failed token exchange.
	ErrorKindInvalid ErrorKind = "invalid"
)

// Error is a credential-safe authentication failure. Message and Err must not
// contain credential values.
type Error struct {
	Kind       ErrorKind
	Message    string
	ErrorType  providers.ErrorType
	StatusCode int
	Err        error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" {
		return e.Message
	}
	return "provider authentication failed"
}

// Unwrap returns the sanitized underlying cause when present.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AsError extracts a typed authentication error from err.
func AsError(err error) (*Error, bool) {
	var typed *Error
	if errors.As(err, &typed) {
		return typed, true
	}
	return nil, false
}

func missing(errorType providers.ErrorType, message string) *Error {
	return &Error{
		Kind:      ErrorKindMissing,
		Message:   message,
		ErrorType: errorType,
	}
}

func invalid(
	errorType providers.ErrorType,
	message string,
	statusCode int,
	cause error,
) *Error {
	return &Error{
		Kind:       ErrorKindInvalid,
		Message:    message,
		ErrorType:  errorType,
		StatusCode: statusCode,
		Err:        cause,
	}
}

func exchangeHTTPError(
	errorType providers.ErrorType,
	statusCode int,
	label string,
) *Error {
	status := http.StatusText(statusCode)
	message := fmt.Sprintf("%s (HTTP %d)", label, statusCode)
	if status != "" {
		message = fmt.Sprintf("%s: %d %s", label, statusCode, status)
	}
	return invalid(errorType, message, statusCode, nil)
}
