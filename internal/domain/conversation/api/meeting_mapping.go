package api

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func meetingStatusFromProto(value conversationv1.MeetingStatus) (string, error) {
	switch value {
	case conversationv1.MeetingStatus_MEETING_STATUS_RECORDING:
		return "recording", nil
	case conversationv1.MeetingStatus_MEETING_STATUS_PAUSED:
		return "paused", nil
	case conversationv1.MeetingStatus_MEETING_STATUS_UPLOADING:
		return "uploading", nil
	case conversationv1.MeetingStatus_MEETING_STATUS_TRANSCRIBING:
		return "transcribing", nil
	case conversationv1.MeetingStatus_MEETING_STATUS_SUMMARIZING:
		return "summarizing", nil
	case conversationv1.MeetingStatus_MEETING_STATUS_READY:
		return "ready", nil
	case conversationv1.MeetingStatus_MEETING_STATUS_FAILED:
		return "failed", nil
	default:
		return "", invalidArgument("status must be a known meeting status")
	}
}

func meetingStatusRecordToProto(value string) (conversationv1.MeetingStatus, error) {
	switch value {
	case "recording":
		return conversationv1.MeetingStatus_MEETING_STATUS_RECORDING, nil
	case "paused":
		return conversationv1.MeetingStatus_MEETING_STATUS_PAUSED, nil
	case "uploading":
		return conversationv1.MeetingStatus_MEETING_STATUS_UPLOADING, nil
	case "transcribing":
		return conversationv1.MeetingStatus_MEETING_STATUS_TRANSCRIBING, nil
	case "summarizing":
		return conversationv1.MeetingStatus_MEETING_STATUS_SUMMARIZING, nil
	case "ready":
		return conversationv1.MeetingStatus_MEETING_STATUS_READY, nil
	case "failed":
		return conversationv1.MeetingStatus_MEETING_STATUS_FAILED, nil
	default:
		return conversationv1.MeetingStatus_MEETING_STATUS_UNSPECIFIED, fmt.Errorf("unsupported meeting status %q", value)
	}
}

func meetingPlatformFromProto(value conversationv1.MeetingPlatform) (string, error) {
	switch value {
	case conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB:
		return "web", nil
	case conversationv1.MeetingPlatform_MEETING_PLATFORM_DESKTOP:
		return "desktop", nil
	default:
		return "", invalidArgument("platform must be web or desktop")
	}
}

func meetingPlatformRecordToProto(value string) (conversationv1.MeetingPlatform, error) {
	switch value {
	case "web":
		return conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB, nil
	case "desktop":
		return conversationv1.MeetingPlatform_MEETING_PLATFORM_DESKTOP, nil
	default:
		return conversationv1.MeetingPlatform_MEETING_PLATFORM_UNSPECIFIED, fmt.Errorf("unsupported meeting platform %q", value)
	}
}

func meetingRealtimeProviderFromProto(value conversationv1.MeetingRealtimeProvider) (string, error) {
	switch value {
	case conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD:
		return "cloud", nil
	case conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_LOCAL:
		return "local", nil
	case conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_NONE:
		return "none", nil
	default:
		return "", invalidArgument("realtime provider is not known")
	}
}

func meetingRealtimeProviderRecordToProto(value string) (conversationv1.MeetingRealtimeProvider, error) {
	switch value {
	case "cloud":
		return conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD, nil
	case "local":
		return conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_LOCAL, nil
	case "none":
		return conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_NONE, nil
	default:
		return conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_UNSPECIFIED, fmt.Errorf("unsupported realtime provider %q", value)
	}
}

func meetingRefineProviderFromProto(value conversationv1.MeetingRefineProvider) (string, error) {
	switch value {
	case conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD:
		return "cloud", nil
	case conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_LOCAL:
		return "local", nil
	default:
		return "", invalidArgument("refine provider is not known")
	}
}

func meetingRefineProviderRecordToProto(value string) (conversationv1.MeetingRefineProvider, error) {
	switch value {
	case "cloud":
		return conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD, nil
	case "local":
		return conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_LOCAL, nil
	default:
		return conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_UNSPECIFIED, fmt.Errorf("unsupported refine provider %q", value)
	}
}

func meetingLanguageFromProto(value conversationv1.MeetingLanguage) (string, error) {
	switch value {
	case conversationv1.MeetingLanguage_MEETING_LANGUAGE_AUTO:
		return "auto", nil
	case conversationv1.MeetingLanguage_MEETING_LANGUAGE_EN:
		return "en", nil
	case conversationv1.MeetingLanguage_MEETING_LANGUAGE_ZH:
		return "zh", nil
	default:
		return "", invalidArgument("language is not known")
	}
}

func meetingLanguageRecordToProto(value string) (conversationv1.MeetingLanguage, error) {
	switch value {
	case "auto":
		return conversationv1.MeetingLanguage_MEETING_LANGUAGE_AUTO, nil
	case "en":
		return conversationv1.MeetingLanguage_MEETING_LANGUAGE_EN, nil
	case "zh":
		return conversationv1.MeetingLanguage_MEETING_LANGUAGE_ZH, nil
	default:
		return conversationv1.MeetingLanguage_MEETING_LANGUAGE_UNSPECIFIED, fmt.Errorf("unsupported meeting language %q", value)
	}
}

func meetingVisibilityFromProto(value conversationv1.MeetingVisibility) (string, error) {
	switch value {
	case conversationv1.MeetingVisibility_MEETING_VISIBILITY_PRIVATE:
		return "private", nil
	case conversationv1.MeetingVisibility_MEETING_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func meetingVisibilityRecordToProto(value string) (conversationv1.MeetingVisibility, error) {
	switch value {
	case "private":
		return conversationv1.MeetingVisibility_MEETING_VISIBILITY_PRIVATE, nil
	case "public":
		return conversationv1.MeetingVisibility_MEETING_VISIBILITY_PUBLIC, nil
	default:
		return conversationv1.MeetingVisibility_MEETING_VISIBILITY_UNSPECIFIED, fmt.Errorf("unsupported meeting visibility %q", value)
	}
}

func meetingSegmentSourceFromProto(value conversationv1.MeetingSegmentSource) (string, error) {
	switch value {
	case conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME:
		return "realtime", nil
	case conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REFINE:
		return "refine", nil
	default:
		return "", invalidArgument("source must be realtime or refine")
	}
}

func meetingSegmentSourceRecordToProto(value string) (conversationv1.MeetingSegmentSource, error) {
	switch value {
	case "realtime":
		return conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME, nil
	case "refine":
		return conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REFINE, nil
	default:
		return conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_UNSPECIFIED, fmt.Errorf("unsupported meeting segment source %q", value)
	}
}

func meetingErrorStageFromProto(value conversationv1.MeetingErrorStage) (string, error) {
	switch value {
	case conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_REFINE:
		return "refine", nil
	case conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_MINUTES:
		return "minutes", nil
	default:
		return "", invalidArgument("error stage must be refine or minutes")
	}
}

func meetingErrorStageRecordToProto(value string) (conversationv1.MeetingErrorStage, error) {
	switch value {
	case "refine":
		return conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_REFINE, nil
	case "minutes":
		return conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_MINUTES, nil
	default:
		return conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_UNSPECIFIED, fmt.Errorf("unsupported meeting error stage %q", value)
	}
}

func meetingErrorCodeFromProto(value conversationv1.MeetingErrorCode) (string, error) {
	switch value {
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_AUDIO_MISSING:
		return "audio_missing", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_AUDIO_UNSUPPORTED:
		return "audio_unsupported", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_NOT_CONFIGURED:
		return "provider_not_configured", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_UNAVAILABLE:
		return "provider_unavailable", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_QUOTA_EXCEEDED:
		return "quota_exceeded", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_SUMMARIZATION_FAILED:
		return "summarization_failed", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_TRANSCRIPT_EMPTY:
		return "transcript_empty", nil
	case conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_TRANSCRIPTION_FAILED:
		return "transcription_failed", nil
	default:
		return "", invalidArgument("error code is not known")
	}
}

func meetingErrorCodeRecordToProto(value string) (conversationv1.MeetingErrorCode, error) {
	switch value {
	case "audio_missing":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_AUDIO_MISSING, nil
	case "audio_unsupported":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_AUDIO_UNSUPPORTED, nil
	case "provider_not_configured":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_NOT_CONFIGURED, nil
	case "provider_unavailable":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_UNAVAILABLE, nil
	case "quota_exceeded":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_QUOTA_EXCEEDED, nil
	case "summarization_failed":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_SUMMARIZATION_FAILED, nil
	case "transcript_empty":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_TRANSCRIPT_EMPTY, nil
	case "transcription_failed":
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_TRANSCRIPTION_FAILED, nil
	default:
		return conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_UNSPECIFIED, fmt.Errorf("unsupported meeting error code %q", value)
	}
}

func meetingActionItemStatusFromProto(value conversationv1.MeetingActionItemStatus) (string, error) {
	switch value {
	case conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_SUGGESTED:
		return "suggested", nil
	case conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_CREATED:
		return "created", nil
	case conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_DISMISSED:
		return "dismissed", nil
	default:
		return "", invalidArgument("action item status is not known")
	}
}

func meetingActionItemStatusRecordToProto(value string) (conversationv1.MeetingActionItemStatus, error) {
	switch value {
	case "suggested":
		return conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_SUGGESTED, nil
	case "created":
		return conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_CREATED, nil
	case "dismissed":
		return conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_DISMISSED, nil
	default:
		return conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_UNSPECIFIED, fmt.Errorf("unsupported meeting action item status %q", value)
	}
}

func meetingTimestampFromProto(value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument("invalid timestamp")
	}
	at := value.AsTime()
	return &at, nil
}

func meetingErrorFromProto(value *conversationv1.MeetingError) (*core.MeetingError, error) {
	if value == nil {
		return nil, nil
	}
	code, err := meetingErrorCodeFromProto(value.Code)
	if err != nil {
		return nil, err
	}
	stage, err := meetingErrorStageFromProto(value.Stage)
	if err != nil {
		return nil, err
	}
	message := copyString(value.Message)
	return &core.MeetingError{Code: code, Message: message, Stage: stage}, nil
}

func meetingErrorRecordToProto(value *core.MeetingError) (*conversationv1.MeetingError, error) {
	if value == nil {
		return nil, nil
	}
	code, err := meetingErrorCodeRecordToProto(value.Code)
	if err != nil {
		return nil, err
	}
	stage, err := meetingErrorStageRecordToProto(value.Stage)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MeetingError{
		Code:    code,
		Message: copyString(value.Message),
		Stage:   stage,
	}, nil
}

func meetingRecordToProto(rec *store.MeetingRecord) (*conversationv1.Meeting, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := meetingStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	platform, err := meetingPlatformRecordToProto(rec.Platform)
	if err != nil {
		return nil, err
	}
	realtimeProvider, err := meetingRealtimeProviderRecordToProto(rec.RealtimeProvider)
	if err != nil {
		return nil, err
	}
	refineProvider, err := meetingRefineProviderRecordToProto(rec.RefineProvider)
	if err != nil {
		return nil, err
	}
	language, err := meetingLanguageRecordToProto(rec.Language)
	if err != nil {
		return nil, err
	}
	visibility, err := meetingVisibilityRecordToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	startedAt, err := toProtoTimestamp(rec.StartedAt)
	if err != nil {
		return nil, err
	}
	endedAt, err := toProtoOptionalTimestamp(rec.EndedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	meetingErr, err := meetingErrorRecordToProto(rec.Error)
	if err != nil {
		return nil, err
	}
	var durationMs *int32
	if rec.DurationMs != nil {
		value := int32(*rec.DurationMs)
		durationMs = &value
	}
	return &conversationv1.Meeting{
		Id:               rec.ID,
		UserId:           rec.UserID,
		WorkspaceId:      copyString(rec.WorkspaceID),
		Title:            rec.Title,
		Status:           status,
		Platform:         platform,
		RealtimeProvider: realtimeProvider,
		RefineProvider:   refineProvider,
		Language:         language,
		StartedAt:        startedAt,
		EndedAt:          endedAt,
		DurationMs:       durationMs,
		AudioFileId:      copyString(rec.AudioFileID),
		LocalAudioPath:   copyString(rec.LocalAudioPath),
		Visibility:       visibility,
		AccessedAt:       accessedAt,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
		Error:            meetingErr,
	}, nil
}

func meetingSpeakerRecordToProto(rec *store.MeetingSpeakerRecord) (*conversationv1.MeetingSpeaker, error) {
	if rec == nil {
		return nil, nil
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MeetingSpeaker{
		Id:          rec.ID,
		MeetingId:   rec.MeetingID,
		Label:       rec.Label,
		DisplayName: copyString(rec.DisplayName),
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func meetingSegmentRecordToProto(rec *store.MeetingSegmentRecord) (*conversationv1.MeetingSegment, error) {
	if rec == nil {
		return nil, nil
	}
	source, err := meetingSegmentSourceRecordToProto(rec.Source)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MeetingSegment{
		Id:         rec.ID,
		MeetingId:  rec.MeetingID,
		SpeakerId:  copyString(rec.SpeakerID),
		Source:     source,
		Seq:        int32(rec.Seq),
		StartMs:    int32(rec.StartMs),
		EndMs:      int32(rec.EndMs),
		Text:       rec.Text,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func meetingMinutesRecordToProto(rec *store.MeetingMinutesRecord) (*conversationv1.MeetingMinutes, error) {
	if rec == nil {
		return nil, nil
	}
	chapters := make([]*conversationv1.MeetingChapter, 0, len(rec.Chapters))
	for _, item := range rec.Chapters {
		chapters = append(chapters, &conversationv1.MeetingChapter{
			StartMs:    int32(item.StartMs),
			EndMs:      int32(item.EndMs),
			Title:      item.Title,
			SegmentIds: copyStrings(item.SegmentIDs),
		})
	}
	decisions := make([]*conversationv1.MeetingDecision, 0, len(rec.Decisions))
	for _, item := range rec.Decisions {
		decisions = append(decisions, &conversationv1.MeetingDecision{
			Text:       item.Text,
			SegmentIds: copyStrings(item.SegmentIDs),
		})
	}
	actionItems := make([]*conversationv1.MeetingActionItem, 0, len(rec.ActionItems))
	for _, item := range rec.ActionItems {
		status, err := meetingActionItemStatusRecordToProto(item.Status)
		if err != nil {
			return nil, err
		}
		actionItems = append(actionItems, &conversationv1.MeetingActionItem{
			Id:           item.ID,
			Text:         item.Text,
			Status:       status,
			SegmentIds:   copyStrings(item.SegmentIDs),
			AssigneeHint: copyString(item.AssigneeHint),
			DueDate:      copyString(item.DueDate),
			SpeakerLabel: copyString(item.SpeakerLabel),
			TaskId:       copyString(item.TaskID),
		})
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MeetingMinutes{
		Id:          rec.ID,
		MeetingId:   rec.MeetingID,
		Summary:     copyString(rec.Summary),
		Chapters:    chapters,
		Decisions:   decisions,
		ActionItems: actionItems,
		Keywords:    copyStrings(rec.Keywords),
		DocumentId:  copyString(rec.DocumentID),
		Model:       copyString(rec.Model),
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func meetingCreateInputFromProto(msg *conversationv1.MeetingCreateInput) (store.CreateMeetingInput, error) {
	if msg == nil {
		return store.CreateMeetingInput{}, invalidArgument("input is required")
	}
	platform, err := meetingPlatformFromProto(msg.Platform)
	if err != nil {
		return store.CreateMeetingInput{}, err
	}
	realtimeProvider, err := meetingRealtimeProviderFromProto(msg.RealtimeProvider)
	if err != nil {
		return store.CreateMeetingInput{}, err
	}
	refineProvider, err := meetingRefineProviderFromProto(msg.RefineProvider)
	if err != nil {
		return store.CreateMeetingInput{}, err
	}
	input := store.CreateMeetingInput{
		Title:            msg.Title,
		Platform:         platform,
		RealtimeProvider: realtimeProvider,
		RefineProvider:   refineProvider,
	}
	if msg.Language != nil {
		language, err := meetingLanguageFromProto(*msg.Language)
		if err != nil {
			return store.CreateMeetingInput{}, err
		}
		input.Language = &language
	}
	if msg.Visibility != nil {
		visibility, err := meetingVisibilityFromProto(*msg.Visibility)
		if err != nil {
			return store.CreateMeetingInput{}, err
		}
		input.Visibility = &visibility
	}
	if msg.StartedAt != nil {
		startedAt, err := meetingTimestampFromProto(msg.StartedAt)
		if err != nil {
			return store.CreateMeetingInput{}, err
		}
		input.StartedAt = startedAt
	}
	return input, nil
}

func meetingUpdateFromProto(req *conversationv1.UpdateMeetingRequest) (store.MeetingUpdate, error) {
	patch := store.MeetingUpdate{}
	if req.Title != nil {
		patch.Title = store.SetOptional(*req.Title)
	}
	if req.Visibility != nil {
		visibility, err := meetingVisibilityFromProto(*req.Visibility)
		if err != nil {
			return store.MeetingUpdate{}, err
		}
		patch.Visibility = store.SetOptional(visibility)
	}
	return patch, nil
}

func meetingSpeakerPatchFromProto(req *conversationv1.UpdateMeetingSpeakerRequest) store.MeetingSpeakerUpdate {
	patch := store.MeetingSpeakerUpdate{}
	if req.Label != nil {
		patch.Label = store.SetOptional(*req.Label)
	}
	if req.DisplayName != nil {
		patch.DisplayName = nullableStringPatch(req.DisplayName)
	}
	return patch
}

func meetingSegmentPatchFromProto(req *conversationv1.UpdateMeetingSegmentRequest) store.MeetingSegmentUpdate {
	patch := store.MeetingSegmentUpdate{}
	if req.SpeakerId != nil {
		patch.SpeakerID = nullableStringPatch(req.SpeakerId)
	}
	if req.StartMs != nil {
		patch.StartMs = store.SetOptional(int(*req.StartMs))
	}
	if req.EndMs != nil {
		patch.EndMs = store.SetOptional(int(*req.EndMs))
	}
	if req.Text != nil {
		patch.Text = store.SetOptional(*req.Text)
	}
	return patch
}

func meetingAppendSegmentInputFromProto(msg *conversationv1.AppendMeetingSegmentInput) (store.AppendMeetingSegmentInput, error) {
	if msg == nil {
		return store.AppendMeetingSegmentInput{}, invalidArgument("segment is required")
	}
	source, err := meetingSegmentSourceFromProto(msg.Source)
	if err != nil {
		return store.AppendMeetingSegmentInput{}, err
	}
	return store.AppendMeetingSegmentInput{
		Source:       source,
		Seq:          int(msg.Seq),
		SpeakerLabel: copyString(msg.SpeakerLabel),
		SpeakerID:    copyString(msg.SpeakerId),
		StartMs:      int(msg.StartMs),
		EndMs:        int(msg.EndMs),
		Text:         msg.Text,
	}, nil
}

func meetingSegmentDraftFromProto(msg *conversationv1.MeetingSegmentDraft) (store.AppendMeetingSegmentInput, error) {
	if msg == nil {
		return store.AppendMeetingSegmentInput{}, invalidArgument("segment is required")
	}
	// Ensure the fields are validated even when the caller omitted the source.
	return store.AppendMeetingSegmentInput{
		Source:       "refine",
		Seq:          int(msg.Seq),
		SpeakerLabel: copyString(msg.SpeakerLabel),
		SpeakerID:    copyString(msg.SpeakerId),
		StartMs:      int(msg.StartMs),
		EndMs:        int(msg.EndMs),
		Text:         msg.Text,
	}, nil
}

func meetingChapterFromProto(msg *conversationv1.MeetingChapter) (core.MeetingChapter, error) {
	if msg == nil {
		return core.MeetingChapter{}, invalidArgument("chapter is required")
	}
	return core.MeetingChapter{
		StartMs:    int(msg.StartMs),
		EndMs:      int(msg.EndMs),
		Title:      msg.Title,
		SegmentIDs: copyStrings(msg.SegmentIds),
	}, nil
}

func meetingDecisionFromProto(msg *conversationv1.MeetingDecision) (core.MeetingDecision, error) {
	if msg == nil {
		return core.MeetingDecision{}, invalidArgument("decision is required")
	}
	return core.MeetingDecision{
		Text:       msg.Text,
		SegmentIDs: copyStrings(msg.SegmentIds),
	}, nil
}

func meetingActionItemFromProto(msg *conversationv1.MeetingActionItem) (core.MeetingActionItem, error) {
	if msg == nil {
		return core.MeetingActionItem{}, invalidArgument("action item is required")
	}
	status, err := meetingActionItemStatusFromProto(msg.Status)
	if err != nil {
		return core.MeetingActionItem{}, err
	}
	return core.MeetingActionItem{
		ID:           msg.Id,
		Text:         msg.Text,
		Status:       status,
		SegmentIDs:   copyStrings(msg.SegmentIds),
		AssigneeHint: copyString(msg.AssigneeHint),
		DueDate:      copyString(msg.DueDate),
		SpeakerLabel: copyString(msg.SpeakerLabel),
		TaskID:       copyString(msg.TaskId),
	}, nil
}

func meetingMinutesPatchFromProto(msg *conversationv1.MeetingMinutesPatch) (store.MeetingMinutesPatch, error) {
	patch := store.MeetingMinutesPatch{}
	if msg == nil {
		return patch, nil
	}
	if msg.Summary != nil {
		patch.Summary = nullableStringPatch(msg.Summary)
	}
	if msg.Chapters != nil {
		items := make([]core.MeetingChapter, 0, len(msg.Chapters.Items))
		for _, item := range msg.Chapters.Items {
			converted, err := meetingChapterFromProto(item)
			if err != nil {
				return store.MeetingMinutesPatch{}, err
			}
			items = append(items, converted)
		}
		patch.Chapters = store.SetOptional(items)
	}
	if msg.Decisions != nil {
		items := make([]core.MeetingDecision, 0, len(msg.Decisions.Items))
		for _, item := range msg.Decisions.Items {
			converted, err := meetingDecisionFromProto(item)
			if err != nil {
				return store.MeetingMinutesPatch{}, err
			}
			items = append(items, converted)
		}
		patch.Decisions = store.SetOptional(items)
	}
	if msg.ActionItems != nil {
		items := make([]core.MeetingActionItem, 0, len(msg.ActionItems.Items))
		for _, item := range msg.ActionItems.Items {
			converted, err := meetingActionItemFromProto(item)
			if err != nil {
				return store.MeetingMinutesPatch{}, err
			}
			items = append(items, converted)
		}
		patch.ActionItems = store.SetOptional(items)
	}
	if msg.Keywords != nil {
		patch.Keywords = store.SetOptional(copyStrings(msg.Keywords.Items))
	}
	if msg.DocumentId != nil {
		patch.DocumentID = nullableStringPatch(msg.DocumentId)
	}
	if msg.Model != nil {
		patch.Model = nullableStringPatch(msg.Model)
	}
	return patch, nil
}

func meetingPagination(limit, offset *int32, max int) (int, int, error) {
	limitValue := 0
	if limit != nil {
		if *limit < 1 || int(*limit) > max {
			return 0, 0, invalidArgument(fmt.Sprintf("limit must be between 1 and %d", max))
		}
		limitValue = int(*limit)
	}
	offsetValue := 0
	if offset != nil {
		if *offset < 0 {
			return 0, 0, invalidArgument("offset must be non-negative")
		}
		offsetValue = int(*offset)
	}
	return limitValue, offsetValue, nil
}

func meetingStatusFilterFromProto(value *conversationv1.MeetingStatus) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := meetingStatusFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func meetingPlatformFilterFromProto(value *conversationv1.MeetingPlatform) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := meetingPlatformFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func meetingVisibilityFilterFromProto(value *conversationv1.MeetingVisibility) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := meetingVisibilityFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}

func meetingSegmentSourceFilterFromProto(value *conversationv1.MeetingSegmentSource) (*string, error) {
	if value == nil {
		return nil, nil
	}
	mapped, err := meetingSegmentSourceFromProto(*value)
	if err != nil {
		return nil, err
	}
	return &mapped, nil
}
