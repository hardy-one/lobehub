package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func meetingProtoTime(value time.Time) *timestamppb.Timestamp {
	return timestamppb.New(value)
}

func meetingErrorProto() *conversationv1.MeetingError {
	return &conversationv1.MeetingError{
		Code:  conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_UNAVAILABLE,
		Stage: conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_REFINE,
	}
}

func TestMeetingHandlerCRUDLifecycleScopeAndRole(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertUser(t, "eve")
	insertWorkspace(t, "ws1", "alice")
	insertMeetingAPIMember(t, "ws1", "alice", "owner")
	insertMeetingAPIMember(t, "ws1", "bob", "member")
	insertMeetingAPIMember(t, "ws1", "dave", "viewer")
	ctx := meetingTestContext(t)

	alice := startMeetingServerForUser(t, testDB, "alice", "")
	aliceWS := startMeetingServerForUser(t, testDB, "alice", "ws1")
	bob := startMeetingServerForUser(t, testDB, "bob", "")
	bobWS := startMeetingServerForUser(t, testDB, "bob", "ws1")
	bobForged := startMeetingServerForUser(t, testDB, "bob", "", withRequestHeaders(map[string]string{
		"X-User-Id": "alice", "X-Workspace-Id": "ws1",
	}))
	daveWS := startMeetingServerForUser(t, testDB, "dave", "ws1")
	eveWS := startMeetingServerForUser(t, testDB, "eve", "ws1")

	// Invalid arguments on create/get/update.
	requireCode(t, func() error {
		_, err := alice.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
			Input: &conversationv1.MeetingCreateInput{
				Title:            " ",
				Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
				RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
				RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
			Input: &conversationv1.MeetingCreateInput{
				Title:            "x",
				Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_UNSPECIFIED,
				RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
				RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{}))
		return err
	}(), connect.CodeInvalidArgument)

	// Create personal meeting with all explicit fields.
	startedAt := time.Date(2026, 5, 1, 8, 30, 0, 0, time.UTC)
	language := conversationv1.MeetingLanguage_MEETING_LANGUAGE_ZH
	visibilityPublic := conversationv1.MeetingVisibility_MEETING_VISIBILITY_PUBLIC
	created, err := alice.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
		Input: &conversationv1.MeetingCreateInput{
			Title:            "  Weekly Sync  ",
			Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
			RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
			RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
			Language:         &language,
			Visibility:       &visibilityPublic,
			StartedAt:        meetingProtoTime(startedAt),
		},
	}))
	if err != nil {
		t.Fatalf("CreateMeeting: %v", err)
	}
	m1 := created.Msg.GetMeeting()
	if m1.GetId() == "" || m1.GetUserId() != "alice" || m1.WorkspaceId != nil ||
		m1.GetTitle() != "Weekly Sync" || m1.GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_RECORDING ||
		m1.GetPlatform() != conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB ||
		m1.GetRealtimeProvider() != conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD ||
		m1.GetRefineProvider() != conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD ||
		m1.GetLanguage() != conversationv1.MeetingLanguage_MEETING_LANGUAGE_ZH ||
		m1.GetVisibility() != conversationv1.MeetingVisibility_MEETING_VISIBILITY_PUBLIC ||
		!m1.GetStartedAt().AsTime().Equal(startedAt) || m1.EndedAt != nil || m1.DurationMs != nil ||
		m1.Error != nil || m1.GetCreatedAt() == nil || m1.GetUpdatedAt() == nil {
		t.Fatalf("unexpected m1: %v", m1)
	}

	gotM1, err := alice.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m1.GetId()}))
	if err != nil || gotM1.Msg.GetMeeting().GetId() != m1.GetId() {
		t.Fatalf("GetMeeting = %v, %v", gotM1, err)
	}
	// Workspace meetings: private + public + bob public.
	createMeeting := func(client interface {
		CreateMeeting(context.Context, *connect.Request[conversationv1.CreateMeetingRequest]) (*connect.Response[conversationv1.CreateMeetingResponse], error)
	}, title string, platform conversationv1.MeetingPlatform, visibility conversationv1.MeetingVisibility) *conversationv1.Meeting {
		t.Helper()
		vis := visibility
		resp, err := client.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
			Input: &conversationv1.MeetingCreateInput{
				Title:            title,
				Platform:         platform,
				RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
				RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
				Visibility:       &vis,
			},
		}))
		if err != nil {
			t.Fatalf("CreateMeeting %q: %v", title, err)
		}
		return resp.Msg.GetMeeting()
	}
	m3 := createMeeting(aliceWS, "WS Private", conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB, conversationv1.MeetingVisibility_MEETING_VISIBILITY_PRIVATE)
	m4 := createMeeting(aliceWS, "WS Public", conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB, conversationv1.MeetingVisibility_MEETING_VISIBILITY_PUBLIC)
	m5 := createMeeting(bobWS, "Bob Public", conversationv1.MeetingPlatform_MEETING_PLATFORM_DESKTOP, conversationv1.MeetingVisibility_MEETING_VISIBILITY_PUBLIC)
	if m3.GetWorkspaceId() != "ws1" || m4.GetWorkspaceId() != "ws1" || m5.GetUserId() != "bob" {
		t.Fatalf("workspace meetings: m3=%v m4=%v m5=%v", m3, m4, m5)
	}

	// Personal/workspace lists with filters and pagination.
	personalList, err := alice.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
	if err != nil || personalList.Msg.GetTotal() != 1 || personalList.Msg.GetItems()[0].GetId() != m1.GetId() {
		t.Fatalf("personal ListMeetings = %v, %v", personalList, err)
	}
	wsList, err := aliceWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
	if err != nil || wsList.Msg.GetTotal() != 3 || len(wsList.Msg.GetItems()) != 3 {
		t.Fatalf("ws ListMeetings = %v, %v", wsList, err)
	}
	for _, item := range wsList.Msg.GetItems() {
		if item.GetWorkspaceId() != "ws1" {
			t.Fatalf("workspace list item has wrong workspace: %v", item)
		}
	}
	statusRec := conversationv1.MeetingStatus_MEETING_STATUS_RECORDING
	wsFiltered, err := aliceWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Status: &statusRec}))
	if err != nil || wsFiltered.Msg.GetTotal() != 3 {
		t.Fatalf("status filtered list = %v, %v", wsFiltered, err)
	}
	visPrivate := conversationv1.MeetingVisibility_MEETING_VISIBILITY_PRIVATE
	wsPrivate, err := aliceWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Visibility: &visPrivate}))
	if err != nil || wsPrivate.Msg.GetTotal() != 1 || wsPrivate.Msg.GetItems()[0].GetId() != m3.GetId() {
		t.Fatalf("private filtered list = %v, %v", wsPrivate, err)
	}
	platformDesktop := conversationv1.MeetingPlatform_MEETING_PLATFORM_DESKTOP
	wsDesktop, err := aliceWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Platform: &platformDesktop}))
	if err != nil || wsDesktop.Msg.GetTotal() != 1 || wsDesktop.Msg.GetItems()[0].GetId() != m5.GetId() {
		t.Fatalf("platform filtered list = %v, %v", wsDesktop, err)
	}
	wsPage, err := aliceWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Limit: int32Ptr(1), Offset: int32Ptr(1)}))
	if err != nil || wsPage.Msg.GetTotal() != 3 || len(wsPage.Msg.GetItems()) != 1 {
		t.Fatalf("paged list = %v, %v", wsPage, err)
	}
	bobList, err := bobWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 2 {
		t.Fatalf("bob ws list = %v, %v", bobList, err)
	}
	daveList, err := daveWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
	if err != nil || daveList.Msg.GetTotal() != 2 {
		t.Fatalf("dave viewer list = %v, %v", daveList, err)
	}
	eveList, err := eveWS.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
	if err != nil || eveList.Msg.GetTotal() != 0 {
		t.Fatalf("eve non-member list = %v, %v", eveList, err)
	}
	forgedList, err := bobForged.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
	if err != nil || forgedList.Msg.GetTotal() != 0 {
		t.Fatalf("forged headers list = %v, %v", forgedList, err)
	}
	requireCode(t, func() error {
		_, err := alice.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Limit: int32Ptr(0)}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Offset: int32Ptr(-1)}))
		return err
	}(), connect.CodeInvalidArgument)
	badLimit := int32(101)
	requireCode(t, func() error {
		_, err := alice.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{Limit: &badLimit}))
		return err
	}(), connect.CodeInvalidArgument)

	// Scope isolation.
	requireCode(t, func() error {
		_, err := bobWS.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m3.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := eveWS.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m4.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := aliceWS.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m1.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m1.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bobForged.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m3.GetId()}))
		return err
	}(), connect.CodeNotFound)
	if got, err := bobWS.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m4.GetId()})); err != nil || got.Msg.GetMeeting().GetId() != m4.GetId() {
		t.Fatalf("bob read public meeting = %v, %v", got, err)
	}

	// Viewer/non-member permission guards and creator ownership.
	requireCode(t, func() error {
		_, err := daveWS.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
			Input: &conversationv1.MeetingCreateInput{
				Title:            "blocked",
				Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
				RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
				RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
			},
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := eveWS.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
			Input: &conversationv1.MeetingCreateInput{
				Title:            "blocked",
				Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
				RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
				RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
			},
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := daveWS.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
			MeetingId: m4.GetId(), Label: "S1",
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := bobWS.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{
			Id: m4.GetId(), Title: strPtr("hack"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bobWS.PauseMeeting(ctx, connect.NewRequest(&conversationv1.PauseMeetingRequest{Id: m4.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bobWS.DeleteMeeting(ctx, connect.NewRequest(&conversationv1.DeleteMeetingRequest{Id: m4.GetId()}))
		return err
	}(), connect.CodeNotFound)

	updated, err := aliceWS.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{
		Id: m4.GetId(), Title: strPtr("  WS Public Updated  "), Visibility: &visPrivate,
	}))
	if err != nil || updated.Msg.GetMeeting().GetTitle() != "WS Public Updated" ||
		updated.Msg.GetMeeting().GetVisibility() != conversationv1.MeetingVisibility_MEETING_VISIBILITY_PRIVATE {
		t.Fatalf("UpdateMeeting = %v, %v", updated, err)
	}
	requireCode(t, func() error {
		_, err := aliceWS.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{Id: m4.GetId(), Title: strPtr(" ")}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := aliceWS.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{
			Id: m4.GetId(), Visibility: &[]conversationv1.MeetingVisibility{conversationv1.MeetingVisibility_MEETING_VISIBILITY_UNSPECIFIED}[0],
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Local audio path redaction and audio attachment validation.
	_, err = aliceWS.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{
		Id: m4.GetId(), Visibility: &visibilityPublic,
	}))
	if err != nil {
		t.Fatalf("restore public: %v", err)
	}
	localPath := "/Users/alice/meetings/m4.wav"
	attachedLocal, err := aliceWS.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{
		Id: m4.GetId(), LocalAudioPath: &localPath,
	}))
	if err != nil || attachedLocal.Msg.GetMeeting().GetLocalAudioPath() != localPath {
		t.Fatalf("Attach local = %v, %v", attachedLocal, err)
	}
	seenByBob, err := bobWS.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m4.GetId()}))
	if err != nil || seenByBob.Msg.GetMeeting().LocalAudioPath != nil {
		t.Fatalf("bob sees local audio path: %v, %v", seenByBob, err)
	}
	seenByAlice, err := aliceWS.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m4.GetId()}))
	if err != nil || seenByAlice.Msg.GetMeeting().GetLocalAudioPath() != localPath {
		t.Fatalf("alice local audio path = %v, %v", seenByAlice, err)
	}
	requireCode(t, func() error {
		_, err := aliceWS.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{Id: m4.GetId()}))
		return err
	}(), connect.CodeInvalidArgument)
	insertMeetingAPIFile(t, "audio-alice-ws", "alice", strPtr("ws1"), "audio/webm")
	insertMeetingAPIFile(t, "pdf-alice-ws", "alice", strPtr("ws1"), "application/pdf")
	insertMeetingAPIFile(t, "audio-carol-personal", "carol", nil, "audio/webm")
	requireCode(t, func() error {
		_, err := aliceWS.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{
			Id: m4.GetId(), AudioFileId: strPtr("pdf-alice-ws"),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := aliceWS.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{
			Id: m4.GetId(), AudioFileId: strPtr("audio-carol-personal"),
		}))
		return err
	}(), connect.CodeNotFound)
	attachedFile, err := aliceWS.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{
		Id: m4.GetId(), AudioFileId: strPtr("audio-alice-ws"),
	}))
	if err != nil || attachedFile.Msg.GetMeeting().GetAudioFileId() != "audio-alice-ws" ||
		attachedFile.Msg.GetMeeting().LocalAudioPath != nil ||
		attachedFile.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_RECORDING {
		t.Fatalf("Attach file = %v, %v", attachedFile, err)
	}

	// Lifecycle + transcript + minutes + cascade through the API.
	insertMeetingAPIFile(t, "audio-alice-personal", "alice", nil, "audio/webm")
	createdLifecycle, err := alice.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
		Input: &conversationv1.MeetingCreateInput{
			Title:            "Lifecycle API",
			Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
			RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
			RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
		},
	}))
	if err != nil {
		t.Fatalf("CreateMeeting lifecycle: %v", err)
	}
	m6 := createdLifecycle.Msg.GetMeeting()
	paused, err := alice.PauseMeeting(ctx, connect.NewRequest(&conversationv1.PauseMeetingRequest{Id: m6.GetId()}))
	if err != nil || paused.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_PAUSED {
		t.Fatalf("PauseMeeting = %v, %v", paused, err)
	}
	requireCode(t, func() error {
		_, err := alice.PauseMeeting(ctx, connect.NewRequest(&conversationv1.PauseMeetingRequest{Id: m6.GetId()}))
		return err
	}(), connect.CodeFailedPrecondition)
	resumed, err := alice.ResumeMeeting(ctx, connect.NewRequest(&conversationv1.ResumeMeetingRequest{Id: m6.GetId()}))
	if err != nil || resumed.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_RECORDING {
		t.Fatalf("ResumeMeeting = %v, %v", resumed, err)
	}
	requireCode(t, func() error {
		_, err := alice.FinishMeeting(ctx, connect.NewRequest(&conversationv1.FinishMeetingRequest{Id: m6.GetId(), DurationMs: int32Ptr(-1)}))
		return err
	}(), connect.CodeInvalidArgument)
	endedAt := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	finished, err := alice.FinishMeeting(ctx, connect.NewRequest(&conversationv1.FinishMeetingRequest{
		Id: m6.GetId(), DurationMs: int32Ptr(60_000), EndedAt: meetingProtoTime(endedAt),
	}))
	if err != nil || finished.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_UPLOADING ||
		finished.Msg.GetMeeting().GetDurationMs() != 60_000 ||
		!finished.Msg.GetMeeting().GetEndedAt().AsTime().Equal(endedAt) {
		t.Fatalf("FinishMeeting = %v, %v", finished, err)
	}
	attached, err := alice.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{
		Id: m6.GetId(), AudioFileId: strPtr("audio-alice-personal"),
	}))
	if err != nil || attached.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_TRANSCRIBING {
		t.Fatalf("Attach life audio = %v, %v", attached, err)
	}
	// Realtime draft segments then refine replacement.
	appended, err := alice.AppendMeetingSegments(ctx, connect.NewRequest(&conversationv1.AppendMeetingSegmentsRequest{
		MeetingId: m6.GetId(),
		Segments: []*conversationv1.AppendMeetingSegmentInput{{
			Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:    0, StartMs: 0, EndMs: 1000, Text: "draft", SpeakerLabel: strPtr("S1"),
		}},
	}))
	if err != nil || len(appended.Msg.GetItems()) != 1 || appended.Msg.GetItems()[0].GetSpeakerId() == "" {
		t.Fatalf("Append realtime = %v, %v", appended, err)
	}
	requireCode(t, func() error {
		_, err := alice.CompleteMeetingRefine(ctx, connect.NewRequest(&conversationv1.CompleteMeetingRefineRequest{
			Id: m6.GetId(), NextStatus: &[]conversationv1.MeetingStatus{conversationv1.MeetingStatus_MEETING_STATUS_FAILED}[0],
		}))
		return err
	}(), connect.CodeInvalidArgument)
	refined, err := alice.CompleteMeetingRefine(ctx, connect.NewRequest(&conversationv1.CompleteMeetingRefineRequest{
		Id: m6.GetId(),
		Segments: []*conversationv1.MeetingSegmentDraft{
			{Seq: 0, SpeakerLabel: strPtr("S1"), StartMs: 0, EndMs: 1000, Text: "refined one"},
			{Seq: 1, SpeakerLabel: strPtr("S2"), StartMs: 1000, EndMs: 2000, Text: "refined two"},
		},
	}))
	if err != nil || refined.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_READY {
		t.Fatalf("CompleteMeetingRefine = %v, %v", refined, err)
	}
	detail, err := alice.GetMeetingDetail(ctx, connect.NewRequest(&conversationv1.GetMeetingDetailRequest{Id: m6.GetId()}))
	if err != nil || detail.Msg.GetDetail().GetSegmentSource() != conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REFINE ||
		len(detail.Msg.GetDetail().GetSegments()) != 2 || len(detail.Msg.GetDetail().GetSpeakers()) != 2 ||
		detail.Msg.GetDetail().GetMinutes() != nil {
		t.Fatalf("GetMeetingDetail = %v, %v", detail, err)
	}
	realtimeDetail, err := alice.GetMeetingDetail(ctx, connect.NewRequest(&conversationv1.GetMeetingDetailRequest{
		Id: m6.GetId(), Source: &[]conversationv1.MeetingSegmentSource{conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME}[0],
	}))
	if err != nil || len(realtimeDetail.Msg.GetDetail().GetSegments()) != 1 ||
		realtimeDetail.Msg.GetDetail().GetSegments()[0].GetText() != "draft" {
		t.Fatalf("realtime detail = %v, %v", realtimeDetail, err)
	}
	// Refine failure and retry.
	if _, err := alice.StartMeetingRefine(ctx, connect.NewRequest(&conversationv1.StartMeetingRefineRequest{Id: m6.GetId()})); err != nil {
		t.Fatalf("StartMeetingRefine: %v", err)
	}
	failedRefine, err := alice.FailMeetingRefine(ctx, connect.NewRequest(&conversationv1.FailMeetingRefineRequest{
		Id: m6.GetId(), Error: meetingErrorProto(),
	}))
	if err != nil || failedRefine.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_FAILED ||
		failedRefine.Msg.GetMeeting().GetError() == nil ||
		failedRefine.Msg.GetMeeting().GetError().GetCode() != conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_UNAVAILABLE {
		t.Fatalf("FailMeetingRefine = %v, %v", failedRefine, err)
	}
	requireCode(t, func() error {
		_, err := alice.FailMeetingRefine(ctx, connect.NewRequest(&conversationv1.FailMeetingRefineRequest{Id: m6.GetId()}))
		return err
	}(), connect.CodeInvalidArgument)
	retriedRefine, err := alice.StartMeetingRefine(ctx, connect.NewRequest(&conversationv1.StartMeetingRefineRequest{Id: m6.GetId()}))
	if err != nil || retriedRefine.Msg.GetMeeting().GetError() != nil {
		t.Fatalf("retry StartMeetingRefine = %v, %v", retriedRefine, err)
	}
	summarizing, err := alice.CompleteMeetingRefinement(ctx, connect.NewRequest(&conversationv1.CompleteMeetingRefinementRequest{Id: m6.GetId()}))
	if err != nil || summarizing.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_SUMMARIZING {
		t.Fatalf("CompleteMeetingRefinement = %v, %v", summarizing, err)
	}
	failedMinutes, err := alice.FailMeetingMinutes(ctx, connect.NewRequest(&conversationv1.FailMeetingMinutesRequest{
		Id: m6.GetId(),
		Error: &conversationv1.MeetingError{
			Code:  conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_SUMMARIZATION_FAILED,
			Stage: conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_MINUTES,
		},
	}))
	if err != nil || failedMinutes.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_READY ||
		failedMinutes.Msg.GetMeeting().GetError() == nil {
		t.Fatalf("FailMeetingMinutes = %v, %v", failedMinutes, err)
	}
	if _, err := alice.StartMeetingMinutes(ctx, connect.NewRequest(&conversationv1.StartMeetingMinutesRequest{Id: m6.GetId()})); err != nil {
		t.Fatalf("StartMeetingMinutes: %v", err)
	}
	segmentID := detail.Msg.GetDetail().GetSegments()[0].GetId()
	completeMinutes, err := alice.CompleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.CompleteMeetingMinutesRequest{
		Id: m6.GetId(),
		Patch: &conversationv1.MeetingMinutesPatch{
			Summary: &conversationv1.NullableString{Value: strPtr("All set")},
			Chapters: &conversationv1.MeetingChapterList{Items: []*conversationv1.MeetingChapter{{
				StartMs: 0, EndMs: 1000, Title: "Intro", SegmentIds: []string{segmentID},
			}}},
			Keywords: &conversationv1.MeetingKeywords{Items: []string{"ship"}},
		},
	}))
	if err != nil || completeMinutes.Msg.GetMeeting().GetStatus() != conversationv1.MeetingStatus_MEETING_STATUS_READY ||
		completeMinutes.Msg.GetMeeting().GetError() != nil ||
		completeMinutes.Msg.GetMinutes().GetSummary() != "All set" ||
		len(completeMinutes.Msg.GetMinutes().GetChapters()) != 1 ||
		completeMinutes.Msg.GetMinutes().GetChapters()[0].GetSegmentIds()[0] != segmentID {
		t.Fatalf("CompleteMeetingMinutes = %v, %v", completeMinutes, err)
	}
	savedMinutes, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
		MeetingId: m6.GetId(),
		Patch: &conversationv1.MeetingMinutesPatch{
			Model: &conversationv1.NullableString{Value: strPtr("openai/gpt-5-mini")},
		},
	}))
	if err != nil || savedMinutes.Msg.GetMinutes().GetModel() != "openai/gpt-5-mini" ||
		savedMinutes.Msg.GetMinutes().GetSummary() != "All set" {
		t.Fatalf("SaveMeetingMinutes = %v, %v", savedMinutes, err)
	}
	// Optimistic concurrency on minutes updated_at.
	version := savedMinutes.Msg.GetMinutes().GetUpdatedAt()
	updatedMinutes, err := alice.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
		MeetingId:         m6.GetId(),
		Patch:             &conversationv1.MeetingMinutesPatch{Summary: &conversationv1.NullableString{Value: strPtr("Updated minutes")}},
		ExpectedUpdatedAt: version,
	}))
	if err != nil || updatedMinutes.Msg.GetMinutes().GetSummary() != "Updated minutes" ||
		updatedMinutes.Msg.GetMinutes().GetModel() != "openai/gpt-5-mini" {
		t.Fatalf("UpdateMeetingMinutes = %v, %v", updatedMinutes, err)
	}
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
			MeetingId:         m6.GetId(),
			Patch:             &conversationv1.MeetingMinutesPatch{Summary: &conversationv1.NullableString{Value: strPtr("Stale")}},
			ExpectedUpdatedAt: version,
		}))
		return err
	}(), connect.CodeAborted)
	gotMinutes, err := alice.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: m6.GetId()}))
	if err != nil || gotMinutes.Msg.GetMinutes().GetSummary() != "Updated minutes" {
		t.Fatalf("GetMeetingMinutes = %v, %v", gotMinutes, err)
	}
	minutesList, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{MeetingId: strPtr(m6.GetId())}))
	if err != nil || minutesList.Msg.GetTotal() != 1 || minutesList.Msg.GetItems()[0].GetMeetingId() != m6.GetId() {
		t.Fatalf("ListMeetingMinutes = %v, %v", minutesList, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: m6.GetId()}))
		return err
	}(), connect.CodeNotFound)

	deletedMinutes, err := alice.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{MeetingId: m6.GetId()}))
	if err != nil || deletedMinutes.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteMeetingMinutes = %v, %v", deletedMinutes, err)
	}
	deletedAgain, err := alice.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{MeetingId: m6.GetId()}))
	if err != nil || deletedAgain.Msg.GetDeleted() != 0 {
		t.Fatalf("DeleteMeetingMinutes again = %v, %v", deletedAgain, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: m6.GetId()}))
		return err
	}(), connect.CodeNotFound)

	// Delete cascades children.
	deletedMeeting, err := alice.DeleteMeeting(ctx, connect.NewRequest(&conversationv1.DeleteMeetingRequest{Id: m6.GetId()}))
	if err != nil || deletedMeeting.Msg.GetDeleted() != 1 || deletedMeeting.Msg.GetMeeting().GetId() != m6.GetId() {
		t.Fatalf("DeleteMeeting = %v, %v", deletedMeeting, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: m6.GetId()}))
		return err
	}(), connect.CodeNotFound)
	var speakerCount, segmentCount, minutesCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM meeting_speakers WHERE meeting_id = $1::uuid`, m6.GetId()).Scan(&speakerCount); err != nil {
		t.Fatalf("count speakers: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM meeting_segments WHERE meeting_id = $1::uuid`, m6.GetId()).Scan(&segmentCount); err != nil {
		t.Fatalf("count segments: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM meeting_minutes WHERE meeting_id = $1::uuid`, m6.GetId()).Scan(&minutesCount); err != nil {
		t.Fatalf("count minutes: %v", err)
	}
	if speakerCount != 0 || segmentCount != 0 || minutesCount != 0 {
		t.Fatalf("cascade left children: speakers=%d segments=%d minutes=%d", speakerCount, segmentCount, minutesCount)
	}
}
