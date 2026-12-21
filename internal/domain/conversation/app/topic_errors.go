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
	// ErrTopicContentForbidden marks topic content that references a restricted
	// knowledge base document or file.
	ErrTopicContentForbidden = errors.New("conversation/app: topic content is restricted")
	// ErrTopicCommentForbidden marks a topic-comment moderation operation the
	// caller's workspace RBAC does not grant.
	ErrTopicCommentForbidden = errors.New("conversation/app: topic comment moderation is forbidden")
)

// TopicContentForbiddenError carries the caller-safe baseline refusal message
// while matching ErrTopicContentForbidden through errors.Is.
type TopicContentForbiddenError struct {
	message string
}

// NewTopicContentForbiddenError builds a restricted-content refusal.
func NewTopicContentForbiddenError(message string) *TopicContentForbiddenError {
	if message == "" {
		message = "Only knowledge base managers can view this content"
	}
	return &TopicContentForbiddenError{message: message}
}

func (e *TopicContentForbiddenError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Message returns the caller-safe refusal message.
func (e *TopicContentForbiddenError) Message() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Is matches ErrTopicContentForbidden.
func (e *TopicContentForbiddenError) Is(target error) bool {
	return target == ErrTopicContentForbidden
}
