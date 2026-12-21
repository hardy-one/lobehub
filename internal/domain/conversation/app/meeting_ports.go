package app

import (
	"context"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// MeetingRepository is the persistence port consumed by MeetingService. The
// PostgreSQL implementation is store.MeetingStore; tests may substitute fakes.
type MeetingRepository interface {
	CreateMeeting(ctx context.Context, input store.CreateMeetingInput) (*store.MeetingRecord, error)
	FindMeetingByID(ctx context.Context, id string) (*store.MeetingRecord, error)
	GetMeetingDetail(ctx context.Context, id string, source *string) (*store.MeetingDetailRecord, error)
	QueryMeetings(ctx context.Context, params store.QueryMeetingsParams) (store.QueryMeetingsResult, error)
	UpdateMeeting(ctx context.Context, id string, patch store.MeetingUpdate) (*store.MeetingRecord, error)
	DeleteMeeting(ctx context.Context, id string) (*store.MeetingRecord, error)

	PauseMeeting(ctx context.Context, id string) (*store.MeetingRecord, error)
	ResumeMeeting(ctx context.Context, id string) (*store.MeetingRecord, error)
	FinishMeeting(ctx context.Context, id string, input store.FinishMeetingInput) (*store.MeetingRecord, error)
	AttachMeetingAudio(ctx context.Context, id string, input store.AttachMeetingAudioInput) (*store.MeetingRecord, error)
	CompleteMeetingRefinement(ctx context.Context, id string) (*store.MeetingRecord, error)
	StartMeetingRefine(ctx context.Context, id string) (*store.MeetingRecord, error)
	CompleteMeetingRefine(ctx context.Context, id string, segments []store.AppendMeetingSegmentInput, nextStatus *string) (*store.MeetingRecord, error)
	FailMeetingRefine(ctx context.Context, id string, meetingErr *core.MeetingError) (*store.MeetingRecord, error)
	StartMeetingMinutes(ctx context.Context, id string) (*store.MeetingRecord, error)
	CompleteMeetingMinutes(ctx context.Context, id string, patch store.MeetingMinutesPatch) (*store.SaveMeetingMinutesResult, error)
	FailMeetingMinutes(ctx context.Context, id string, meetingErr *core.MeetingError) (*store.MeetingRecord, error)

	CreateMeetingSpeaker(ctx context.Context, input store.CreateMeetingSpeakerInput) (*store.MeetingSpeakerRecord, error)
	FindMeetingSpeaker(ctx context.Context, meetingID, speakerID string) (*store.MeetingSpeakerRecord, error)
	QueryMeetingSpeakers(ctx context.Context, params store.QueryMeetingSpeakersParams) (store.QueryMeetingSpeakersResult, error)
	UpdateMeetingSpeaker(ctx context.Context, meetingID, speakerID string, patch store.MeetingSpeakerUpdate) (*store.MeetingSpeakerRecord, error)
	DeleteMeetingSpeaker(ctx context.Context, meetingID, speakerID string) (*store.MeetingSpeakerRecord, error)

	CreateMeetingSegment(ctx context.Context, input store.CreateMeetingSegmentInput) (*store.MeetingSegmentRecord, error)
	AppendMeetingSegments(ctx context.Context, meetingID string, segments []store.AppendMeetingSegmentInput) ([]*store.MeetingSegmentRecord, error)
	FindMeetingSegment(ctx context.Context, meetingID, segmentID string) (*store.MeetingSegmentRecord, error)
	QueryMeetingSegments(ctx context.Context, params store.QueryMeetingSegmentsParams) (store.QueryMeetingSegmentsResult, error)
	UpdateMeetingSegment(ctx context.Context, meetingID, segmentID string, patch store.MeetingSegmentUpdate) (*store.MeetingSegmentRecord, error)
	DeleteMeetingSegment(ctx context.Context, meetingID, segmentID string) (*store.MeetingSegmentRecord, error)

	FindMeetingMinutes(ctx context.Context, meetingID string) (*store.MeetingMinutesRecord, error)
	QueryMeetingMinutes(ctx context.Context, params store.QueryMeetingMinutesParams) (store.QueryMeetingMinutesResult, error)
	SaveMeetingMinutes(ctx context.Context, meetingID string, patch store.MeetingMinutesPatch) (*store.SaveMeetingMinutesResult, error)
	UpdateMeetingMinutes(ctx context.Context, meetingID string, patch store.MeetingMinutesPatch, expectedUpdatedAt *time.Time) (*store.MeetingMinutesRecord, error)
	DeleteMeetingMinutes(ctx context.Context, meetingID string) (int64, error)
}
