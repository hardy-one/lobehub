package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// MeetingService orchestrates the Meeting persistence surface: meeting CRUD,
// lifecycle state transitions, speakers, transcript segments and minutes. The
// PostgreSQL store enforces scope, ownership, workspace role and schema
// constraints; this layer validates required identifiers and forwards calls.
type MeetingService struct {
	repo MeetingRepository
}

// NewMeetingService builds a service over the injected repository port.
func NewMeetingService(repo MeetingRepository) *MeetingService {
	return &MeetingService{repo: repo}
}

func (s *MeetingService) repository() (MeetingRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func requireMeetingValue(field, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("%w: %s is required", store.ErrInvalidInput, field)
	}
	return trimmed, nil
}

func requireMeetingPair(firstField, first, secondField, second string) (string, string, error) {
	a, err := requireMeetingValue(firstField, first)
	if err != nil {
		return "", "", err
	}
	b, err := requireMeetingValue(secondField, second)
	if err != nil {
		return "", "", err
	}
	return a, b, nil
}

func (s *MeetingService) CreateMeeting(ctx context.Context, input store.CreateMeetingInput) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateMeeting(ctx, input)
}

func (s *MeetingService) GetMeeting(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.FindMeetingByID(ctx, id)
}

func (s *MeetingService) GetMeetingDetail(ctx context.Context, id string, source *string) (*store.MeetingDetailRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.GetMeetingDetail(ctx, id, source)
}

func (s *MeetingService) ListMeetings(ctx context.Context, params store.QueryMeetingsParams) (store.QueryMeetingsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryMeetingsResult{}, err
	}
	return repo.QueryMeetings(ctx, params)
}

func (s *MeetingService) UpdateMeeting(ctx context.Context, id string, patch store.MeetingUpdate) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.UpdateMeeting(ctx, id, patch)
}

func (s *MeetingService) DeleteMeeting(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.DeleteMeeting(ctx, id)
}

func (s *MeetingService) PauseMeeting(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.PauseMeeting(ctx, id)
}

func (s *MeetingService) ResumeMeeting(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.ResumeMeeting(ctx, id)
}

func (s *MeetingService) FinishMeeting(ctx context.Context, id string, input store.FinishMeetingInput) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.FinishMeeting(ctx, id, input)
}

func (s *MeetingService) AttachMeetingAudio(ctx context.Context, id string, input store.AttachMeetingAudioInput) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.AttachMeetingAudio(ctx, id, input)
}

func (s *MeetingService) CompleteMeetingRefinement(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.CompleteMeetingRefinement(ctx, id)
}

func (s *MeetingService) StartMeetingRefine(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.StartMeetingRefine(ctx, id)
}

func (s *MeetingService) CompleteMeetingRefine(
	ctx context.Context,
	id string,
	segments []store.AppendMeetingSegmentInput,
	nextStatus *string,
) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	if len(segments) > core.MaxMeetingSegmentsPerAppend {
		return nil, fmt.Errorf("%w: at most %d segments are allowed", store.ErrInvalidInput, core.MaxMeetingSegmentsPerAppend)
	}
	return repo.CompleteMeetingRefine(ctx, id, segments, nextStatus)
}

func (s *MeetingService) FailMeetingRefine(ctx context.Context, id string, meetingErr *core.MeetingError) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.FailMeetingRefine(ctx, id, meetingErr)
}

func (s *MeetingService) StartMeetingMinutes(ctx context.Context, id string) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.StartMeetingMinutes(ctx, id)
}

func (s *MeetingService) CompleteMeetingMinutes(ctx context.Context, id string, patch store.MeetingMinutesPatch) (*store.SaveMeetingMinutesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.CompleteMeetingMinutes(ctx, id, patch)
}

func (s *MeetingService) FailMeetingMinutes(ctx context.Context, id string, meetingErr *core.MeetingError) (*store.MeetingRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	id, err = requireMeetingValue("id", id)
	if err != nil {
		return nil, err
	}
	return repo.FailMeetingMinutes(ctx, id, meetingErr)
}

func (s *MeetingService) CreateSpeaker(ctx context.Context, input store.CreateMeetingSpeakerInput) (*store.MeetingSpeakerRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	input.MeetingID, err = requireMeetingValue("meetingId", input.MeetingID)
	if err != nil {
		return nil, err
	}
	return repo.CreateMeetingSpeaker(ctx, input)
}

func (s *MeetingService) GetSpeaker(ctx context.Context, meetingID, speakerID string) (*store.MeetingSpeakerRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, speakerID, err = requireMeetingPair("meetingId", meetingID, "speakerId", speakerID)
	if err != nil {
		return nil, err
	}
	return repo.FindMeetingSpeaker(ctx, meetingID, speakerID)
}

func (s *MeetingService) ListSpeakers(ctx context.Context, params store.QueryMeetingSpeakersParams) (store.QueryMeetingSpeakersResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryMeetingSpeakersResult{}, err
	}
	params.MeetingID, err = requireMeetingValue("meetingId", params.MeetingID)
	if err != nil {
		return store.QueryMeetingSpeakersResult{}, err
	}
	return repo.QueryMeetingSpeakers(ctx, params)
}

func (s *MeetingService) UpdateSpeaker(ctx context.Context, meetingID, speakerID string, patch store.MeetingSpeakerUpdate) (*store.MeetingSpeakerRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, speakerID, err = requireMeetingPair("meetingId", meetingID, "speakerId", speakerID)
	if err != nil {
		return nil, err
	}
	return repo.UpdateMeetingSpeaker(ctx, meetingID, speakerID, patch)
}

func (s *MeetingService) DeleteSpeaker(ctx context.Context, meetingID, speakerID string) (*store.MeetingSpeakerRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, speakerID, err = requireMeetingPair("meetingId", meetingID, "speakerId", speakerID)
	if err != nil {
		return nil, err
	}
	return repo.DeleteMeetingSpeaker(ctx, meetingID, speakerID)
}

func (s *MeetingService) CreateSegment(ctx context.Context, input store.CreateMeetingSegmentInput) (*store.MeetingSegmentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	input.MeetingID, err = requireMeetingValue("meetingId", input.MeetingID)
	if err != nil {
		return nil, err
	}
	return repo.CreateMeetingSegment(ctx, input)
}

func (s *MeetingService) AppendSegments(ctx context.Context, meetingID string, segments []store.AppendMeetingSegmentInput) ([]*store.MeetingSegmentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, err = requireMeetingValue("meetingId", meetingID)
	if err != nil {
		return nil, err
	}
	if len(segments) > core.MaxMeetingSegmentsPerAppend {
		return nil, fmt.Errorf("%w: at most %d segments are allowed", store.ErrInvalidInput, core.MaxMeetingSegmentsPerAppend)
	}
	return repo.AppendMeetingSegments(ctx, meetingID, segments)
}

func (s *MeetingService) GetSegment(ctx context.Context, meetingID, segmentID string) (*store.MeetingSegmentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, segmentID, err = requireMeetingPair("meetingId", meetingID, "segmentId", segmentID)
	if err != nil {
		return nil, err
	}
	return repo.FindMeetingSegment(ctx, meetingID, segmentID)
}

func (s *MeetingService) ListSegments(ctx context.Context, params store.QueryMeetingSegmentsParams) (store.QueryMeetingSegmentsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryMeetingSegmentsResult{}, err
	}
	params.MeetingID, err = requireMeetingValue("meetingId", params.MeetingID)
	if err != nil {
		return store.QueryMeetingSegmentsResult{}, err
	}
	return repo.QueryMeetingSegments(ctx, params)
}

func (s *MeetingService) UpdateSegment(ctx context.Context, meetingID, segmentID string, patch store.MeetingSegmentUpdate) (*store.MeetingSegmentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, segmentID, err = requireMeetingPair("meetingId", meetingID, "segmentId", segmentID)
	if err != nil {
		return nil, err
	}
	return repo.UpdateMeetingSegment(ctx, meetingID, segmentID, patch)
}

func (s *MeetingService) DeleteSegment(ctx context.Context, meetingID, segmentID string) (*store.MeetingSegmentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, segmentID, err = requireMeetingPair("meetingId", meetingID, "segmentId", segmentID)
	if err != nil {
		return nil, err
	}
	return repo.DeleteMeetingSegment(ctx, meetingID, segmentID)
}

func (s *MeetingService) GetMinutes(ctx context.Context, meetingID string) (*store.MeetingMinutesRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, err = requireMeetingValue("meetingId", meetingID)
	if err != nil {
		return nil, err
	}
	return repo.FindMeetingMinutes(ctx, meetingID)
}

func (s *MeetingService) ListMinutes(ctx context.Context, params store.QueryMeetingMinutesParams) (store.QueryMeetingMinutesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryMeetingMinutesResult{}, err
	}
	return repo.QueryMeetingMinutes(ctx, params)
}

func (s *MeetingService) SaveMinutes(ctx context.Context, meetingID string, patch store.MeetingMinutesPatch) (*store.SaveMeetingMinutesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, err = requireMeetingValue("meetingId", meetingID)
	if err != nil {
		return nil, err
	}
	return repo.SaveMeetingMinutes(ctx, meetingID, patch)
}

func (s *MeetingService) UpdateMinutes(ctx context.Context, meetingID string, patch store.MeetingMinutesPatch, expectedUpdatedAt *time.Time) (*store.MeetingMinutesRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	meetingID, err = requireMeetingValue("meetingId", meetingID)
	if err != nil {
		return nil, err
	}
	return repo.UpdateMeetingMinutes(ctx, meetingID, patch, expectedUpdatedAt)
}

func (s *MeetingService) DeleteMinutes(ctx context.Context, meetingID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	meetingID, err = requireMeetingValue("meetingId", meetingID)
	if err != nil {
		return 0, err
	}
	return repo.DeleteMeetingMinutes(ctx, meetingID)
}
