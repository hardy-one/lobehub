package app

import "errors"

var (
	// ErrTopicNotFound marks a transcript/context topic that is missing or
	// outside the caller's viewable scope.
	ErrTopicNotFound = errors.New("conversation/app: topic not found")
	// ErrOperationNotFound marks an operation id with no persisted row.
	ErrOperationNotFound = errors.New("conversation/app: operation not found")
	// ErrOperationInactive marks an operation whose persisted row is not in a
	// live running state.
	ErrOperationInactive = errors.New("conversation/app: operation is not active")
	// ErrOperationForbidden marks a topic id the operation token may not read.
	ErrOperationForbidden = errors.New("conversation/app: topic is not reachable by this operation")
	// ErrOperationNotOwner marks an operation whose user/workspace does not
	// match the verified actor.
	ErrOperationNotOwner = errors.New("conversation/app: operation is outside the token scope")
)
