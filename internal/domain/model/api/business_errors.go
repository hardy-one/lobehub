package api

import (
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func notFoundWithMessage(message string) error {
	return newConnectError(connect.CodeNotFound, messageOr(message, "not found"))
}

// mapAppError maps a typed app.ServiceError onto its ConnectRPC code without
// forwarding wrapped causes or store details.
func mapAppError(err error) error {
	if err == nil {
		return nil
	}
	var serviceErr *app.ServiceError
	if !errors.As(err, &serviceErr) {
		return internalError()
	}
	switch serviceErr.Kind {
	case app.ServiceErrorInvalidInput:
		return invalidArgument(messageOr(serviceErr.Message, "invalid request"))
	case app.ServiceErrorNotFound:
		return newConnectError(connect.CodeNotFound, messageOr(serviceErr.Message, "not found"))
	case app.ServiceErrorConflict:
		return newConnectError(connect.CodeAlreadyExists, messageOr(serviceErr.Message, "conflict"))
	case app.ServiceErrorForbidden:
		return newConnectError(connect.CodePermissionDenied, messageOr(serviceErr.Message, "forbidden"))
	case app.ServiceErrorFailedPrecondition:
		return newConnectError(connect.CodeFailedPrecondition, messageOr(serviceErr.Message, "failed precondition"))
	default:
		return internalError()
	}
}
