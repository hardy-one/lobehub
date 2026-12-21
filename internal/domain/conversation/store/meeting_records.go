package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// Pagination defaults and upper bounds for MeetingStore list queries. They
// match the baseline meeting router bounds for meetings and extend the same
// explicit upper bounds to child lists.
const (
	DefaultMeetingPageSize = 20
	MaxMeetingPageSize     = 100
	DefaultSpeakerPageSize = 100
	MaxSpeakerPageSize     = 500
	DefaultSegmentPageSize = 200
	MaxSegmentPageSize     = 1000
	DefaultMinutesPageSize = 20
	MaxMinutesPageSize     = 100
)

// MeetingStoreOptions configures a per-request MeetingStore.
type MeetingStoreOptions struct {
	// UserID is the authenticated caller. Personal meetings live in the
	// caller's personal scope (workspace_id IS NULL); workspace meetings are
	// readable according to visibility and writable by their creator.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank value selects personal scope, matching normalizeWorkspaceId.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

const meetingColumns = `meetings.id::text, meetings.user_id, meetings.workspace_id,
	meetings.title, meetings.status, meetings.platform, meetings.realtime_provider,
	meetings.refine_provider, meetings.language, meetings.started_at, meetings.ended_at,
	meetings.duration_ms, meetings.audio_file_id, meetings.local_audio_path,
	meetings.visibility, meetings.accessed_at, meetings.created_at, meetings.updated_at,
	meetings.error::text`

// MeetingRecord mirrors one row of public.meetings.
type MeetingRecord struct {
	ID               string
	UserID           string
	WorkspaceID      *string
	Title            string
	Status           string
	Platform         string
	RealtimeProvider string
	RefineProvider   string
	Language         string
	StartedAt        time.Time
	EndedAt          *time.Time
	DurationMs       *int
	AudioFileID      *string
	LocalAudioPath   *string
	Visibility       string
	AccessedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Error            *core.MeetingError
}

// CreateMeetingInput is the writable payload for CreateMeeting. UserID,
// WorkspaceID, ID generation, status and timestamps are owned by the store.
type CreateMeetingInput struct {
	ID               string
	Title            string
	Platform         string
	RealtimeProvider string
	RefineProvider   string
	Language         *string
	Visibility       *string
	StartedAt        *time.Time
}

// MeetingUpdate is the partial update payload for UpdateMeeting.
type MeetingUpdate struct {
	Title      Optional[string]
	Visibility Optional[string]
}

// QueryMeetingsParams configures QueryMeetings.
type QueryMeetingsParams struct {
	Status     *string
	Platform   *string
	Visibility *string
	Limit      int
	Offset     int
}

// QueryMeetingsResult is a paginated meeting list.
type QueryMeetingsResult struct {
	Items []*MeetingRecord
	Total int64
}

// AttachMeetingAudioInput records exactly one audio location.
type AttachMeetingAudioInput struct {
	AudioFileID    *string
	LocalAudioPath *string
}

// FinishMeetingInput stops a live meeting.
type FinishMeetingInput struct {
	DurationMs *int
	EndedAt    *time.Time
}

const meetingSpeakerColumns = `meeting_speakers.id::text, meeting_speakers.meeting_id::text,
	meeting_speakers.label, meeting_speakers.display_name, meeting_speakers.accessed_at,
	meeting_speakers.created_at, meeting_speakers.updated_at`

// MeetingSpeakerRecord mirrors one row of public.meeting_speakers.
type MeetingSpeakerRecord struct {
	ID          string
	MeetingID   string
	Label       string
	DisplayName *string
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateMeetingSpeakerInput creates one speaker.
type CreateMeetingSpeakerInput struct {
	MeetingID   string
	Label       string
	DisplayName *string
}

// MeetingSpeakerUpdate patches one speaker.
type MeetingSpeakerUpdate struct {
	Label       Optional[string]
	DisplayName Optional[*string]
}

// QueryMeetingSpeakersParams configures QueryMeetingSpeakers.
type QueryMeetingSpeakersParams struct {
	MeetingID string
	Limit     int
	Offset    int
}

// QueryMeetingSpeakersResult is a paginated speaker list.
type QueryMeetingSpeakersResult struct {
	Items []*MeetingSpeakerRecord
	Total int64
}

const meetingSegmentColumns = `meeting_segments.id::text, meeting_segments.meeting_id::text,
	meeting_segments.speaker_id::text, meeting_segments.source, meeting_segments.seq,
	meeting_segments.start_ms, meeting_segments.end_ms, meeting_segments.text,
	meeting_segments.accessed_at, meeting_segments.created_at, meeting_segments.updated_at`

// MeetingSegmentRecord mirrors one row of public.meeting_segments.
type MeetingSegmentRecord struct {
	ID         string
	MeetingID  string
	SpeakerID  *string
	Source     string
	Seq        int
	StartMs    int
	EndMs      int
	Text       string
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// CreateMeetingSegmentInput creates one segment; SpeakerID and SpeakerLabel
// are resolved inside the same meeting and at most one may be set.
type CreateMeetingSegmentInput struct {
	MeetingID    string
	ID           string
	Source       string
	Seq          int
	SpeakerID    *string
	SpeakerLabel *string
	StartMs      int
	EndMs        int
	Text         string
}

// AppendMeetingSegmentInput is one segment in an idempotent append batch.
type AppendMeetingSegmentInput struct {
	Source       string
	Seq          int
	SpeakerLabel *string
	SpeakerID    *string
	StartMs      int
	EndMs        int
	Text         string
}

// MeetingSegmentUpdate patches one segment.
type MeetingSegmentUpdate struct {
	SpeakerID Optional[*string]
	StartMs   Optional[int]
	EndMs     Optional[int]
	Text      Optional[string]
}

// QueryMeetingSegmentsParams configures QueryMeetingSegments.
type QueryMeetingSegmentsParams struct {
	MeetingID string
	Source    *string
	SpeakerID *string
	Limit     int
	Offset    int
}

// QueryMeetingSegmentsResult is a paginated segment list.
type QueryMeetingSegmentsResult struct {
	Items []*MeetingSegmentRecord
	Total int64
}

const meetingMinutesColumns = `meeting_minutes.id::text, meeting_minutes.meeting_id::text,
	meeting_minutes.summary, meeting_minutes.chapters, meeting_minutes.decisions,
	meeting_minutes.action_items, meeting_minutes.keywords, meeting_minutes.document_id,
	meeting_minutes.model, meeting_minutes.accessed_at, meeting_minutes.created_at,
	meeting_minutes.updated_at`

// MeetingMinutesRecord mirrors one row of public.meeting_minutes.
type MeetingMinutesRecord struct {
	ID          string
	MeetingID   string
	Summary     *string
	Chapters    []core.MeetingChapter
	Decisions   []core.MeetingDecision
	ActionItems []core.MeetingActionItem
	Keywords    []string
	DocumentID  *string
	Model       *string
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// MeetingMinutesPatch is the tri-state patch shared by Save, Complete and
// Update minutes. Unset fields keep their stored value; set nullable fields
// replace the column (a nil value clears SQL NULL); set list fields replace the
// whole JSON array.
type MeetingMinutesPatch struct {
	Summary     Optional[*string]
	Chapters    Optional[[]core.MeetingChapter]
	Decisions   Optional[[]core.MeetingDecision]
	ActionItems Optional[[]core.MeetingActionItem]
	Keywords    Optional[[]string]
	DocumentID  Optional[*string]
	Model       Optional[*string]
}

// SaveMeetingMinutesResult carries the stored minutes and the meeting row
// after Save/Complete updated its status.
type SaveMeetingMinutesResult struct {
	Minutes *MeetingMinutesRecord
	Meeting *MeetingRecord
}

// QueryMeetingMinutesParams configures QueryMeetingMinutes.
type QueryMeetingMinutesParams struct {
	MeetingID  *string
	DocumentID *string
	Limit      int
	Offset     int
}

// QueryMeetingMinutesResult is a paginated minutes list.
type QueryMeetingMinutesResult struct {
	Items []*MeetingMinutesRecord
	Total int64
}

// MeetingDetailRecord bundles a meeting with its speakers, one transcript
// source and its minutes.
type MeetingDetailRecord struct {
	Meeting       *MeetingRecord
	Speakers      []*MeetingSpeakerRecord
	Segments      []*MeetingSegmentRecord
	Minutes       *MeetingMinutesRecord
	SegmentSource string
}

func decodeMeetingError(raw sql.NullString) (*core.MeetingError, error) {
	if !raw.Valid {
		return nil, nil
	}
	if raw.String == "" || raw.String == "null" {
		return nil, nil
	}
	var value core.MeetingError
	if err := json.Unmarshal([]byte(raw.String), &value); err != nil {
		return nil, fmt.Errorf("decode meeting error: %w", err)
	}
	return &value, nil
}

func scanMeeting(row rowScanner) (*MeetingRecord, error) {
	var (
		rec                        MeetingRecord
		workspaceID, audioFileID   sql.NullString
		localAudioPath, visibility sql.NullString
		endedAt                    sql.NullTime
		durationMs                 sql.NullInt64
		errorRaw                   sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &rec.UserID, &workspaceID, &rec.Title, &rec.Status, &rec.Platform,
		&rec.RealtimeProvider, &rec.RefineProvider, &rec.Language, &rec.StartedAt,
		&endedAt, &durationMs, &audioFileID, &localAudioPath, &visibility,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt, &errorRaw,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.EndedAt = nullableTime(endedAt)
	rec.DurationMs = nullableIntValue(durationMs)
	rec.AudioFileID = nullableString(audioFileID)
	rec.LocalAudioPath = nullableString(localAudioPath)
	rec.Visibility = visibility.String
	meetingErr, err := decodeMeetingError(errorRaw)
	if err != nil {
		return nil, err
	}
	rec.Error = meetingErr
	return &rec, nil
}

func scanMeetingSpeaker(row rowScanner) (*MeetingSpeakerRecord, error) {
	var (
		rec         MeetingSpeakerRecord
		displayName sql.NullString
	)
	if err := row.Scan(&rec.ID, &rec.MeetingID, &rec.Label, &displayName,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.DisplayName = nullableString(displayName)
	return &rec, nil
}

func scanMeetingSegment(row rowScanner) (*MeetingSegmentRecord, error) {
	var (
		rec       MeetingSegmentRecord
		speakerID sql.NullString
	)
	if err := row.Scan(&rec.ID, &rec.MeetingID, &speakerID, &rec.Source, &rec.Seq,
		&rec.StartMs, &rec.EndMs, &rec.Text, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.SpeakerID = nullableString(speakerID)
	return &rec, nil
}

func decodeMeetingJSONArray[T any](raw []byte) ([]T, error) {
	if len(raw) == 0 {
		return []T{}, nil
	}
	var items []T
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	if items == nil {
		return []T{}, nil
	}
	return items, nil
}

func scanMeetingMinutes(row rowScanner) (*MeetingMinutesRecord, error) {
	var (
		rec                         MeetingMinutesRecord
		summary, documentID, model  sql.NullString
		chaptersRaw, decisionsRaw   []byte
		actionItemsRaw, keywordsRaw []byte
	)
	if err := row.Scan(&rec.ID, &rec.MeetingID, &summary, &chaptersRaw, &decisionsRaw,
		&actionItemsRaw, &keywordsRaw, &documentID, &model, &rec.AccessedAt,
		&rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.Summary = nullableString(summary)
	rec.DocumentID = nullableString(documentID)
	rec.Model = nullableString(model)
	chapters, err := decodeMeetingJSONArray[core.MeetingChapter](chaptersRaw)
	if err != nil {
		return nil, fmt.Errorf("decode meeting chapters: %w", err)
	}
	decisions, err := decodeMeetingJSONArray[core.MeetingDecision](decisionsRaw)
	if err != nil {
		return nil, fmt.Errorf("decode meeting decisions: %w", err)
	}
	actionItems, err := decodeMeetingJSONArray[core.MeetingActionItem](actionItemsRaw)
	if err != nil {
		return nil, fmt.Errorf("decode meeting action items: %w", err)
	}
	keywords, err := decodeMeetingJSONArray[string](keywordsRaw)
	if err != nil {
		return nil, fmt.Errorf("decode meeting keywords: %w", err)
	}
	rec.Chapters = chapters
	rec.Decisions = decisions
	rec.ActionItems = actionItems
	rec.Keywords = keywords
	return &rec, nil
}

func encodeMeetingJSON(value any) (string, error) {
	if value == nil {
		return "null", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
