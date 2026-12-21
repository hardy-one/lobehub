package store

import "errors"

// Meeting-specific store sentinels. They extend the classification sentinels in
// errors.go so API layers can map each failure to a stable ConnectRPC code and
// safe message without inspecting SQL text.
var (
	ErrMeetingNotFound               = errors.New("conversation/store: meeting not found")
	ErrMeetingSpeakerNotFound        = errors.New("conversation/store: meeting speaker not found")
	ErrMeetingSegmentNotFound        = errors.New("conversation/store: meeting segment not found")
	ErrMeetingMinutesNotFound        = errors.New("conversation/store: meeting minutes not found")
	ErrMeetingForbidden              = errors.New("conversation/store: meeting permission denied")
	ErrMeetingState                  = errors.New("conversation/store: invalid meeting state transition")
	ErrMeetingMinutesVersionConflict = errors.New("conversation/store: meeting minutes version conflict")
	ErrMeetingAudioNotFound          = errors.New("conversation/store: meeting audio file not found")
	ErrMeetingIDConflict             = errors.New("conversation/store: meeting id already exists")
	ErrMeetingSpeakerIDConflict      = errors.New("conversation/store: meeting speaker id already exists")
	ErrMeetingSpeakerLabelConflict   = errors.New("conversation/store: meeting speaker label already exists for meeting")
	ErrMeetingSegmentIDConflict      = errors.New("conversation/store: meeting segment id already exists")
	ErrMeetingSegmentSeqConflict     = errors.New("conversation/store: meeting segment source/seq already exists for meeting")
	ErrMeetingMinutesIDConflict      = errors.New("conversation/store: meeting minutes id already exists")
	ErrMeetingMinutesMeetingConflict = errors.New("conversation/store: meeting minutes already exist for meeting")
)

func meetingNotFoundStoreError(op string, sentinel error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, sentinel},
		cause:     errorString(detail),
	}
}

func meetingForbiddenStoreError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrMeetingForbidden},
		cause:     errorString(detail),
	}
}

func meetingStateStoreError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrMeetingState},
		cause:     errorString(detail),
	}
}

func meetingVersionConflictStoreError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{ErrConflict, ErrMeetingMinutesVersionConflict},
		cause:     errorString(detail),
	}
}

func meetingConflictSentinels(constraint string) []error {
	switch constraint {
	case "meetings_pkey":
		return []error{ErrMeetingIDConflict}
	case "meeting_speakers_pkey":
		return []error{ErrMeetingSpeakerIDConflict}
	case "meeting_speakers_meeting_id_label_unique":
		return []error{ErrMeetingSpeakerLabelConflict}
	case "meeting_segments_pkey":
		return []error{ErrMeetingSegmentIDConflict}
	case "meeting_segments_meeting_id_source_seq_unique":
		return []error{ErrMeetingSegmentSeqConflict}
	case "meeting_minutes_pkey":
		return []error{ErrMeetingMinutesIDConflict}
	case "meeting_minutes_meeting_id_unique":
		return []error{ErrMeetingMinutesMeetingConflict}
	default:
		return nil
	}
}
