package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

var (
	// ErrObjectNotFound reports a missing object for Head/Get operations.
	ErrObjectNotFound = errors.New("storage: object not found")
	// ErrMultipartUploadNotFound reports a missing multipart upload id.
	ErrMultipartUploadNotFound = errors.New("storage: multipart upload not found")
	// ErrOperationFailed reports a provider failure that is not otherwise
	// classified. Its cause is retained for diagnostics but is not rendered in
	// Error(), keeping request details and credentials out of logs.
	ErrOperationFailed = errors.New("storage: operation failed")
)

// OperationError classifies an S3 provider failure without exposing provider
// response bodies or request details in its Error string.
type OperationError struct {
	Op    string
	Key   string
	Kind  error
	cause error
}

func (e *OperationError) Error() string {
	return fmt.Sprintf("storage: %s %q: %v", e.Op, e.Key, e.Kind)
}

// Unwrap maps the error to the package sentinel used with errors.Is.
func (e *OperationError) Unwrap() error {
	return e.Kind
}

// Cause returns the provider error for diagnostics.
func (e *OperationError) Cause() error {
	return e.cause
}

func classifyStorageError(op, key string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("storage: %s %q: %w", op, key, err)
	}

	kind := ErrOperationFailed
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound":
			kind = ErrObjectNotFound
		case "NoSuchUpload":
			kind = ErrMultipartUploadNotFound
		}
	}
	var responseErr *smithyhttp.ResponseError
	if errors.As(err, &responseErr) && responseErr.HTTPStatusCode() == http.StatusNotFound {
		if kind == ErrOperationFailed {
			kind = ErrObjectNotFound
		}
	}
	return &OperationError{Op: op, Key: key, Kind: kind, cause: err}
}
