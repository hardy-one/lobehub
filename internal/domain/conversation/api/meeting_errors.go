package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// mapMeetingStoreError maps conversation meeting store errors onto ConnectRPC
// codes without forwarding SQL text, bound values, driver messages or the raw
// store error string.
func mapMeetingStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	switch {
	case errors.Is(err, store.ErrMeetingMinutesVersionConflict):
		return newConnectError(connect.CodeAborted, "meeting minutes version conflict")
	case errors.Is(err, store.ErrMeetingState):
		return newConnectError(connect.CodeFailedPrecondition, "meeting state does not allow this operation")
	case errors.Is(err, store.ErrMeetingForbidden):
		return newConnectError(connect.CodePermissionDenied, "permission denied")
	case errors.Is(err, store.ErrMeetingAudioNotFound):
		return notFoundError("meeting audio file not found")
	case errors.Is(err, store.ErrMeetingNotFound):
		return notFoundError("meeting not found")
	case errors.Is(err, store.ErrMeetingSpeakerNotFound):
		return notFoundError("meeting speaker not found")
	case errors.Is(err, store.ErrMeetingSegmentNotFound):
		return notFoundError("meeting segment not found")
	case errors.Is(err, store.ErrMeetingMinutesNotFound):
		return notFoundError("meeting minutes not found")
	case errors.Is(err, store.ErrDocumentNotFound):
		return notFoundError("document not found")
	case errors.Is(err, store.ErrMeetingSpeakerLabelConflict):
		return newConnectError(connect.CodeAlreadyExists, "speaker label already exists for meeting")
	case errors.Is(err, store.ErrMeetingSpeakerIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting speaker id already exists")
	case errors.Is(err, store.ErrMeetingSegmentSeqConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting segment source/seq already exists for meeting")
	case errors.Is(err, store.ErrMeetingSegmentIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting segment id already exists")
	case errors.Is(err, store.ErrMeetingMinutesMeetingConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting minutes already exist for meeting")
	case errors.Is(err, store.ErrMeetingMinutesIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting minutes id already exists")
	case errors.Is(err, store.ErrMeetingIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting id already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "meeting resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid meeting input")
	default:
		return internalError()
	}
}
