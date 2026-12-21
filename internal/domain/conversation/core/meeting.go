package core

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Meeting status, platform, provider, language, visibility, segment source,
// error and action item enums mirror packages/types/src/meeting/index.ts and
// the text values stored in public.meetings / public.meeting_*.

// MeetingStatus mirrors MEETING_STATUSES.
type MeetingStatus string

const (
	MeetingStatusRecording    MeetingStatus = "recording"
	MeetingStatusPaused       MeetingStatus = "paused"
	MeetingStatusUploading    MeetingStatus = "uploading"
	MeetingStatusTranscribing MeetingStatus = "transcribing"
	MeetingStatusSummarizing  MeetingStatus = "summarizing"
	MeetingStatusReady        MeetingStatus = "ready"
	MeetingStatusFailed       MeetingStatus = "failed"
)

var validMeetingStatuses = map[MeetingStatus]struct{}{
	MeetingStatusRecording:    {},
	MeetingStatusPaused:       {},
	MeetingStatusUploading:    {},
	MeetingStatusTranscribing: {},
	MeetingStatusSummarizing:  {},
	MeetingStatusReady:        {},
	MeetingStatusFailed:       {},
}

// IsValidMeetingStatus reports whether value is one of MEETING_STATUSES.
func IsValidMeetingStatus(value string) bool {
	_, ok := validMeetingStatuses[MeetingStatus(value)]
	return ok
}

// IsLiveMeetingStatus reports whether the recorder is still live
// (MEETING_LIVE_STATUSES).
func IsLiveMeetingStatus(value string) bool {
	return MeetingStatus(value) == MeetingStatusRecording || MeetingStatus(value) == MeetingStatusPaused
}

// IsRefinedMeetingStatus reports whether the refine pass has finished
// (MEETING_REFINED_STATUSES), making the refine transcript authoritative.
func IsRefinedMeetingStatus(value string) bool {
	return MeetingStatus(value) == MeetingStatusSummarizing || MeetingStatus(value) == MeetingStatusReady
}

// IsRefinableMeetingStatus reports whether a refine pass may start.
func IsRefinableMeetingStatus(value string) bool {
	switch MeetingStatus(value) {
	case MeetingStatusFailed, MeetingStatusReady, MeetingStatusTranscribing:
		return true
	default:
		return false
	}
}

// IsSummarizableMeetingStatus reports whether minutes may be generated or
// saved as a lifecycle completion.
func IsSummarizableMeetingStatus(value string) bool {
	return MeetingStatus(value) == MeetingStatusReady || MeetingStatus(value) == MeetingStatusSummarizing
}

// MeetingPlatform mirrors MEETING_PLATFORMS.
type MeetingPlatform string

const (
	MeetingPlatformWeb     MeetingPlatform = "web"
	MeetingPlatformDesktop MeetingPlatform = "desktop"
)

// IsValidMeetingPlatform reports whether value is a known platform.
func IsValidMeetingPlatform(value string) bool {
	return MeetingPlatform(value) == MeetingPlatformWeb || MeetingPlatform(value) == MeetingPlatformDesktop
}

// MeetingRealtimeProvider mirrors MEETING_REALTIME_PROVIDERS.
type MeetingRealtimeProvider string

const (
	MeetingRealtimeProviderCloud MeetingRealtimeProvider = "cloud"
	MeetingRealtimeProviderLocal MeetingRealtimeProvider = "local"
	MeetingRealtimeProviderNone  MeetingRealtimeProvider = "none"
)

// IsValidMeetingRealtimeProvider reports whether value is a known realtime
// provider.
func IsValidMeetingRealtimeProvider(value string) bool {
	switch MeetingRealtimeProvider(value) {
	case MeetingRealtimeProviderCloud, MeetingRealtimeProviderLocal, MeetingRealtimeProviderNone:
		return true
	default:
		return false
	}
}

// MeetingRefineProvider mirrors MEETING_REFINE_PROVIDERS.
type MeetingRefineProvider string

const (
	MeetingRefineProviderCloud MeetingRefineProvider = "cloud"
	MeetingRefineProviderLocal MeetingRefineProvider = "local"
)

// IsValidMeetingRefineProvider reports whether value is a known refine
// provider.
func IsValidMeetingRefineProvider(value string) bool {
	return MeetingRefineProvider(value) == MeetingRefineProviderCloud ||
		MeetingRefineProvider(value) == MeetingRefineProviderLocal
}

// MeetingLanguage mirrors MEETING_LANGUAGES.
type MeetingLanguage string

const (
	MeetingLanguageAuto MeetingLanguage = "auto"
	MeetingLanguageEn   MeetingLanguage = "en"
	MeetingLanguageZh   MeetingLanguage = "zh"
)

// IsValidMeetingLanguage reports whether value is a known language.
func IsValidMeetingLanguage(value string) bool {
	switch MeetingLanguage(value) {
	case MeetingLanguageAuto, MeetingLanguageEn, MeetingLanguageZh:
		return true
	default:
		return false
	}
}

// MeetingVisibility mirrors MEETING_VISIBILITIES.
type MeetingVisibility string

const (
	MeetingVisibilityPrivate MeetingVisibility = "private"
	MeetingVisibilityPublic  MeetingVisibility = "public"
)

// IsValidMeetingVisibility reports whether value is private or public.
func IsValidMeetingVisibility(value string) bool {
	return MeetingVisibility(value) == MeetingVisibilityPrivate ||
		MeetingVisibility(value) == MeetingVisibilityPublic
}

// MeetingSegmentSource mirrors MEETING_SEGMENT_SOURCES.
type MeetingSegmentSource string

const (
	MeetingSegmentSourceRealtime MeetingSegmentSource = "realtime"
	MeetingSegmentSourceRefine   MeetingSegmentSource = "refine"
)

// IsValidMeetingSegmentSource reports whether value is a known segment source.
func IsValidMeetingSegmentSource(value string) bool {
	return MeetingSegmentSource(value) == MeetingSegmentSourceRealtime ||
		MeetingSegmentSource(value) == MeetingSegmentSourceRefine
}

// MeetingErrorStage mirrors MEETING_ERROR_STAGES.
type MeetingErrorStage string

const (
	MeetingErrorStageRefine  MeetingErrorStage = "refine"
	MeetingErrorStageMinutes MeetingErrorStage = "minutes"
)

// IsValidMeetingErrorStage reports whether value is a known error stage.
func IsValidMeetingErrorStage(value string) bool {
	return MeetingErrorStage(value) == MeetingErrorStageRefine ||
		MeetingErrorStage(value) == MeetingErrorStageMinutes
}

// MeetingErrorCode mirrors MEETING_ERROR_CODES.
type MeetingErrorCode string

const (
	MeetingErrorCodeAudioMissing          MeetingErrorCode = "audio_missing"
	MeetingErrorCodeAudioUnsupported      MeetingErrorCode = "audio_unsupported"
	MeetingErrorCodeProviderNotConfigured MeetingErrorCode = "provider_not_configured"
	MeetingErrorCodeProviderUnavailable   MeetingErrorCode = "provider_unavailable"
	MeetingErrorCodeQuotaExceeded         MeetingErrorCode = "quota_exceeded"
	MeetingErrorCodeSummarizationFailed   MeetingErrorCode = "summarization_failed"
	MeetingErrorCodeTranscriptEmpty       MeetingErrorCode = "transcript_empty"
	MeetingErrorCodeTranscriptionFailed   MeetingErrorCode = "transcription_failed"
)

// IsValidMeetingErrorCode reports whether value is a known error code.
func IsValidMeetingErrorCode(value string) bool {
	switch MeetingErrorCode(value) {
	case MeetingErrorCodeAudioMissing,
		MeetingErrorCodeAudioUnsupported,
		MeetingErrorCodeProviderNotConfigured,
		MeetingErrorCodeProviderUnavailable,
		MeetingErrorCodeQuotaExceeded,
		MeetingErrorCodeSummarizationFailed,
		MeetingErrorCodeTranscriptEmpty,
		MeetingErrorCodeTranscriptionFailed:
		return true
	default:
		return false
	}
}

// MeetingActionItemStatus mirrors MEETING_ACTION_ITEM_STATUSES.
type MeetingActionItemStatus string

const (
	MeetingActionItemStatusSuggested MeetingActionItemStatus = "suggested"
	MeetingActionItemStatusCreated   MeetingActionItemStatus = "created"
	MeetingActionItemStatusDismissed MeetingActionItemStatus = "dismissed"
)

// IsValidMeetingActionItemStatus reports whether value is a known action item
// status.
func IsValidMeetingActionItemStatus(value string) bool {
	switch MeetingActionItemStatus(value) {
	case MeetingActionItemStatusSuggested, MeetingActionItemStatusCreated, MeetingActionItemStatusDismissed:
		return true
	default:
		return false
	}
}

// Meeting validation bounds mirror apps/server/src/routers/lambda/meeting.ts.
const (
	MaxMeetingTitleLen          = 255
	MaxMeetingOffsetMs          = 24 * 60 * 60 * 1000
	MaxMeetingSegmentsPerAppend = 500
	MaxMeetingSegmentTextLen    = 10000
	MaxMeetingSpeakerLabelLen   = 64
	MaxMeetingSpeakerNameLen    = 255
	MaxMeetingSegmentIDs        = 200
	MaxMeetingKeywords          = 50
	MaxMeetingKeywordLen        = 64
	MaxMeetingMinutesItems      = 200
	MaxMeetingMinutesTextLen    = 2000
	MaxMeetingSummaryLen        = 20000
	MaxMeetingModelLen          = 255
	MaxMeetingLocalAudioPathLen = 4096
)

// MeetingError mirrors the meetings.error jsonb object.
type MeetingError struct {
	Code    string  `json:"code"`
	Message *string `json:"message,omitempty"`
	Stage   string  `json:"stage"`
}

// MeetingChapter mirrors MeetingChapter in packages/types/src/meeting.
type MeetingChapter struct {
	EndMs      int      `json:"endMs"`
	SegmentIDs []string `json:"segmentIds"`
	StartMs    int      `json:"startMs"`
	Title      string   `json:"title"`
}

// MeetingDecision mirrors MeetingDecision in packages/types/src/meeting.
type MeetingDecision struct {
	SegmentIDs []string `json:"segmentIds"`
	Text       string   `json:"text"`
}

// MeetingActionItem mirrors MeetingActionItem in packages/types/src/meeting.
type MeetingActionItem struct {
	AssigneeHint *string  `json:"assigneeHint,omitempty"`
	DueDate      *string  `json:"dueDate,omitempty"`
	ID           string   `json:"id"`
	SegmentIDs   []string `json:"segmentIds"`
	SpeakerLabel *string  `json:"speakerLabel,omitempty"`
	Status       string   `json:"status"`
	TaskID       *string  `json:"taskId,omitempty"`
	Text         string   `json:"text"`
}

// PreferredMeetingSegmentSource returns the transcript source reads serve when
// no source is requested: the refined transcript once the refine pass has
// finished (MEETING_REFINED_STATUSES), otherwise the realtime draft.
func PreferredMeetingSegmentSource(status string) string {
	if IsRefinedMeetingStatus(status) {
		return string(MeetingSegmentSourceRefine)
	}
	return string(MeetingSegmentSourceRealtime)
}

// CanPauseMeeting reports whether status can transition recording -> paused.
func CanPauseMeeting(status string) bool {
	return MeetingStatus(status) == MeetingStatusRecording
}

// CanResumeMeeting reports whether status can transition paused -> recording.
func CanResumeMeeting(status string) bool {
	return MeetingStatus(status) == MeetingStatusPaused
}

// CanCompleteMeetingRefinement reports whether status can transition
// transcribing -> summarizing.
func CanCompleteMeetingRefinement(status string) bool {
	return MeetingStatus(status) == MeetingStatusTranscribing
}

// CanCompleteMeetingRefine reports whether status allows a refined transcript
// replacement (transcribing only).
func CanCompleteMeetingRefine(status string) bool {
	return MeetingStatus(status) == MeetingStatusTranscribing
}

// CanFailMeetingRefine reports whether status allows recording a refine
// failure (transcribing only).
func CanFailMeetingRefine(status string) bool {
	return MeetingStatus(status) == MeetingStatusTranscribing
}

// ValidateMeetingTitle trims and validates a meeting title.
func ValidateMeetingTitle(value string) (string, error) {
	title := strings.TrimSpace(value)
	if title == "" {
		return "", fmt.Errorf("title is required")
	}
	if utf8.RuneCountInString(title) > MaxMeetingTitleLen {
		return "", fmt.Errorf("title exceeds %d characters", MaxMeetingTitleLen)
	}
	return title, nil
}

// ValidateMeetingSegmentTiming validates [startMs, endMs] offsets.
func ValidateMeetingSegmentTiming(startMs, endMs int) error {
	if startMs < 0 || startMs > MaxMeetingOffsetMs {
		return fmt.Errorf("startMs must be between 0 and %d", MaxMeetingOffsetMs)
	}
	if endMs < 0 || endMs > MaxMeetingOffsetMs {
		return fmt.Errorf("endMs must be between 0 and %d", MaxMeetingOffsetMs)
	}
	if endMs < startMs {
		return fmt.Errorf("endMs must not be before startMs")
	}
	return nil
}

// ValidateMeetingSegmentFields validates one transcript segment payload.
func ValidateMeetingSegmentFields(source string, seq, startMs, endMs int, text string) error {
	if !IsValidMeetingSegmentSource(source) {
		return fmt.Errorf("source must be realtime or refine")
	}
	if seq < 0 {
		return fmt.Errorf("seq must be non-negative")
	}
	if err := ValidateMeetingSegmentTiming(startMs, endMs); err != nil {
		return err
	}
	if utf8.RuneCountInString(text) > MaxMeetingSegmentTextLen {
		return fmt.Errorf("text exceeds %d characters", MaxMeetingSegmentTextLen)
	}
	return nil
}

// ValidateMeetingSpeakerLabel trims and validates a speaker label.
func ValidateMeetingSpeakerLabel(value string) (string, error) {
	label := strings.TrimSpace(value)
	if label == "" {
		return "", fmt.Errorf("label is required")
	}
	if utf8.RuneCountInString(label) > MaxMeetingSpeakerLabelLen {
		return "", fmt.Errorf("label exceeds %d characters", MaxMeetingSpeakerLabelLen)
	}
	return label, nil
}

// ValidateMeetingSpeakerDisplayName trims and validates a non-nil speaker
// display name; a nil or blank name clears the column.
func ValidateMeetingSpeakerDisplayName(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	name := strings.TrimSpace(*value)
	if name == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(name) > MaxMeetingSpeakerNameLen {
		return nil, fmt.Errorf("displayName exceeds %d characters", MaxMeetingSpeakerNameLen)
	}
	return &name, nil
}

// ValidateMeetingError validates a meetings.error jsonb payload.
func ValidateMeetingError(value *MeetingError) error {
	if value == nil {
		return fmt.Errorf("error is required")
	}
	if !IsValidMeetingErrorCode(value.Code) {
		return fmt.Errorf("error code is not known")
	}
	if !IsValidMeetingErrorStage(value.Stage) {
		return fmt.Errorf("error stage must be refine or minutes")
	}
	if value.Message != nil && utf8.RuneCountInString(*value.Message) > 1000 {
		return fmt.Errorf("error message exceeds 1000 characters")
	}
	return nil
}

// ValidateMeetingChapter validates one chapter and returns a normalized copy.
func ValidateMeetingChapter(item MeetingChapter) (MeetingChapter, error) {
	if item.StartMs < 0 || item.StartMs > MaxMeetingOffsetMs {
		return MeetingChapter{}, fmt.Errorf("chapter start_ms must be between 0 and %d", MaxMeetingOffsetMs)
	}
	if item.EndMs < 0 || item.EndMs > MaxMeetingOffsetMs {
		return MeetingChapter{}, fmt.Errorf("chapter end_ms must be between 0 and %d", MaxMeetingOffsetMs)
	}
	if item.EndMs < item.StartMs {
		return MeetingChapter{}, fmt.Errorf("chapter end_ms must not be before start_ms")
	}
	title := strings.TrimSpace(item.Title)
	if title == "" {
		return MeetingChapter{}, fmt.Errorf("chapter title is required")
	}
	if utf8.RuneCountInString(title) > MaxMeetingTitleLen {
		return MeetingChapter{}, fmt.Errorf("chapter title exceeds %d characters", MaxMeetingTitleLen)
	}
	if len(item.SegmentIDs) > MaxMeetingSegmentIDs {
		return MeetingChapter{}, fmt.Errorf("chapter segment_ids exceed %d entries", MaxMeetingSegmentIDs)
	}
	segmentIDs := make([]string, 0, len(item.SegmentIDs))
	for _, id := range item.SegmentIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return MeetingChapter{}, fmt.Errorf("chapter segment id must be non-empty")
		}
		segmentIDs = append(segmentIDs, trimmed)
	}
	item.Title = title
	item.SegmentIDs = segmentIDs
	return item, nil
}

// ValidateMeetingDecision validates one decision and returns a normalized copy.
func ValidateMeetingDecision(item MeetingDecision) (MeetingDecision, error) {
	if item.Text == "" {
		return MeetingDecision{}, fmt.Errorf("decision text is required")
	}
	if utf8.RuneCountInString(item.Text) > MaxMeetingMinutesTextLen {
		return MeetingDecision{}, fmt.Errorf("decision text exceeds %d characters", MaxMeetingMinutesTextLen)
	}
	if len(item.SegmentIDs) > MaxMeetingSegmentIDs {
		return MeetingDecision{}, fmt.Errorf("decision segment_ids exceed %d entries", MaxMeetingSegmentIDs)
	}
	segmentIDs := make([]string, 0, len(item.SegmentIDs))
	for _, id := range item.SegmentIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return MeetingDecision{}, fmt.Errorf("decision segment id must be non-empty")
		}
		segmentIDs = append(segmentIDs, trimmed)
	}
	item.SegmentIDs = segmentIDs
	return item, nil
}

// ValidateMeetingActionItem validates one action item and returns a normalized
// copy.
func ValidateMeetingActionItem(item MeetingActionItem) (MeetingActionItem, error) {
	id := strings.TrimSpace(item.ID)
	if id == "" {
		return MeetingActionItem{}, fmt.Errorf("action item id is required")
	}
	if utf8.RuneCountInString(id) > 64 {
		return MeetingActionItem{}, fmt.Errorf("action item id exceeds 64 characters")
	}
	if item.Text == "" {
		return MeetingActionItem{}, fmt.Errorf("action item text is required")
	}
	if utf8.RuneCountInString(item.Text) > MaxMeetingMinutesTextLen {
		return MeetingActionItem{}, fmt.Errorf("action item text exceeds %d characters", MaxMeetingMinutesTextLen)
	}
	if !IsValidMeetingActionItemStatus(item.Status) {
		return MeetingActionItem{}, fmt.Errorf("action item status is not known")
	}
	if len(item.SegmentIDs) > MaxMeetingSegmentIDs {
		return MeetingActionItem{}, fmt.Errorf("action item segment_ids exceed %d entries", MaxMeetingSegmentIDs)
	}
	segmentIDs := make([]string, 0, len(item.SegmentIDs))
	for _, sid := range item.SegmentIDs {
		trimmed := strings.TrimSpace(sid)
		if trimmed == "" {
			return MeetingActionItem{}, fmt.Errorf("action item segment id must be non-empty")
		}
		segmentIDs = append(segmentIDs, trimmed)
	}
	if item.AssigneeHint != nil && utf8.RuneCountInString(*item.AssigneeHint) > 255 {
		return MeetingActionItem{}, fmt.Errorf("action item assignee_hint exceeds 255 characters")
	}
	if item.DueDate != nil && utf8.RuneCountInString(*item.DueDate) > 64 {
		return MeetingActionItem{}, fmt.Errorf("action item due_date exceeds 64 characters")
	}
	if item.SpeakerLabel != nil && utf8.RuneCountInString(*item.SpeakerLabel) > MaxMeetingSpeakerLabelLen {
		return MeetingActionItem{}, fmt.Errorf("action item speaker_label exceeds %d characters", MaxMeetingSpeakerLabelLen)
	}
	if item.TaskID != nil && utf8.RuneCountInString(*item.TaskID) > 64 {
		return MeetingActionItem{}, fmt.Errorf("action item task_id exceeds 64 characters")
	}
	item.ID = id
	item.SegmentIDs = segmentIDs
	return item, nil
}
