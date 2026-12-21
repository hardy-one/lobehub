package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
)

func createMeetingForAPITest(
	t *testing.T,
	ctx context.Context,
	client conversationv1connect.MeetingServiceClient,
	title string,
) *conversationv1.Meeting {
	t.Helper()
	resp, err := client.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{
		Input: &conversationv1.MeetingCreateInput{
			Title:            title,
			Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
			RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
			RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
		},
	}))
	if err != nil {
		t.Fatalf("CreateMeeting %q: %v", title, err)
	}
	return resp.Msg.GetMeeting()
}

func TestMeetingHandlerSpeakersAndSegmentsAPI(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "dave")
	insertWorkspace(t, "ws1", "alice")
	insertMeetingAPIMember(t, "ws1", "alice", "owner")
	insertMeetingAPIMember(t, "ws1", "dave", "viewer")
	ctx := meetingTestContext(t)
	alice := startMeetingServerForUser(t, testDB, "alice", "")
	bob := startMeetingServerForUser(t, testDB, "bob", "")
	daveWS := startMeetingServerForUser(t, testDB, "dave", "ws1")

	m1 := createMeetingForAPITest(t, ctx, alice, "Meeting One")
	m2 := createMeetingForAPITest(t, ctx, alice, "Meeting Two")

	// Speaker validation and CRUD.
	requireCode(t, func() error {
		_, err := alice.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
			MeetingId: m1.GetId(), Label: " ",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	createdSpeaker, err := alice.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
		MeetingId: m1.GetId(), Label: " S1 ", DisplayName: strPtr("  Alice  "),
	}))
	if err != nil || createdSpeaker.Msg.GetSpeaker().GetLabel() != "S1" ||
		createdSpeaker.Msg.GetSpeaker().GetDisplayName() != "Alice" ||
		createdSpeaker.Msg.GetSpeaker().GetMeetingId() != m1.GetId() {
		t.Fatalf("CreateMeetingSpeaker = %v, %v", createdSpeaker, err)
	}
	s1 := createdSpeaker.Msg.GetSpeaker()
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
			MeetingId: m1.GetId(), Label: "S1",
		}))
		return err
	})
	s2Resp, err := alice.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
		MeetingId: m1.GetId(), Label: "S2",
	}))
	if err != nil {
		t.Fatalf("CreateMeetingSpeaker S2: %v", err)
	}
	s2 := s2Resp.Msg.GetSpeaker()
	s3Resp, err := alice.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
		MeetingId: m1.GetId(), Label: "S3",
	}))
	if err != nil {
		t.Fatalf("CreateMeetingSpeaker S3: %v", err)
	}
	_ = s3Resp

	gotSpeaker, err := alice.GetMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.GetMeetingSpeakerRequest{
		MeetingId: m1.GetId(), SpeakerId: s1.GetId(),
	}))
	if err != nil || gotSpeaker.Msg.GetSpeaker().GetId() != s1.GetId() {
		t.Fatalf("GetMeetingSpeaker = %v, %v", gotSpeaker, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.GetMeetingSpeakerRequest{
			MeetingId: m2.GetId(), SpeakerId: s1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.GetMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.GetMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: s1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.GetMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.GetMeetingSpeakerRequest{
			MeetingId: m1.GetId(),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	total := int32(3)
	speakerList, err := alice.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{
		MeetingId: m1.GetId(), Limit: &total,
	}))
	if err != nil || speakerList.Msg.GetTotal() != 3 || len(speakerList.Msg.GetItems()) != 3 {
		t.Fatalf("ListMeetingSpeakers = %v, %v", speakerList, err)
	}
	speakerPage, err := alice.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{
		MeetingId: m1.GetId(), Limit: int32Ptr(1), Offset: int32Ptr(1),
	}))
	if err != nil || speakerPage.Msg.GetTotal() != 3 || len(speakerPage.Msg.GetItems()) != 1 {
		t.Fatalf("ListMeetingSpeakers page = %v, %v", speakerPage, err)
	}
	requireCode(t, func() error {
		_, err := alice.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{
			MeetingId: m1.GetId(), Limit: int32Ptr(0),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{
			MeetingId: m1.GetId(), Limit: int32Ptr(501),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := bob.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{
			MeetingId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{
			MeetingId: "00000000-0000-0000-0000-000000000099",
		}))
		return err
	}(), connect.CodeNotFound)

	// Speaker update, duplicate conflict, clear display name.
	updatedSpeaker, err := alice.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{
		MeetingId:   m1.GetId(),
		SpeakerId:   s1.GetId(),
		Label:       strPtr("Host"),
		DisplayName: &conversationv1.NullableString{Value: strPtr("Host Name")},
	}))
	if err != nil || updatedSpeaker.Msg.GetSpeaker().GetLabel() != "Host" ||
		updatedSpeaker.Msg.GetSpeaker().GetDisplayName() != "Host Name" {
		t.Fatalf("UpdateMeetingSpeaker = %v, %v", updatedSpeaker, err)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: s1.GetId(), Label: strPtr("S2"),
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: s1.GetId(), Label: strPtr(" "),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	clearedSpeaker, err := alice.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{
		MeetingId: m1.GetId(), SpeakerId: s1.GetId(), DisplayName: &conversationv1.NullableString{},
	}))
	if err != nil || clearedSpeaker.Msg.GetSpeaker().DisplayName != nil {
		t.Fatalf("clear speaker display name = %v, %v", clearedSpeaker, err)
	}
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: "00000000-0000-0000-0000-000000000099", Label: strPtr("X"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: s1.GetId(), Label: strPtr("Hack"),
		}))
		return err
	}(), connect.CodeNotFound)

	// Segment create validation and speaker ownership.
	requireCode(t, func() error {
		_, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:       0, StartMs: 100, EndMs: 50, Text: "bad timing",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_UNSPECIFIED,
			Seq:       0, StartMs: 0, EndMs: 100, Text: "bad source",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:       0, SpeakerId: strPtr(s2.GetId()), SpeakerLabel: strPtr("X"),
			StartMs: 0, EndMs: 100, Text: "both refs",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:       0, SpeakerId: strPtr("not-a-uuid"),
			StartMs: 0, EndMs: 100, Text: "bad speaker",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := daveWS.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:       0, StartMs: 0, EndMs: 100, Text: "viewer blocked",
		}))
		return err
	}(), connect.CodePermissionDenied)

	// Create segments including speaker label auto-create.
	seg1Resp, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
		MeetingId:    m1.GetId(),
		Source:       conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
		Seq:          0,
		SpeakerLabel: strPtr("AutoLabel"),
		StartMs:      0,
		EndMs:        500,
		Text:         "first segment",
	}))
	if err != nil || seg1Resp.Msg.GetSegment().GetSpeakerId() == "" ||
		seg1Resp.Msg.GetSegment().GetText() != "first segment" {
		t.Fatalf("CreateMeetingSegment auto label = %v, %v", seg1Resp, err)
	}
	seg1 := seg1Resp.Msg.GetSegment()
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:       0, StartMs: 0, EndMs: 100, Text: "duplicate seq",
		}))
		return err
	})
	seg2Resp, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
		MeetingId: m1.GetId(),
		Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REFINE,
		Seq:       0, SpeakerId: strPtr(s2.GetId()),
		StartMs: 500, EndMs: 1000, Text: "second segment",
	}))
	if err != nil || seg2Resp.Msg.GetSegment().GetSpeakerId() != s2.GetId() ||
		seg2Resp.Msg.GetSegment().GetSource() != conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REFINE {
		t.Fatalf("CreateMeetingSegment refine = %v, %v", seg2Resp, err)
	}
	seg2 := seg2Resp.Msg.GetSegment()
	// Foreign meeting speaker reference is rejected.
	foreignSpeaker := createMeetingForAPITest(t, ctx, alice, "Foreign")
	foreignSpeakerResp, err := alice.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{
		MeetingId: foreignSpeaker.GetId(), Label: "Foreign",
	}))
	if err != nil {
		t.Fatalf("create foreign speaker: %v", err)
	}
	requireCode(t, func() error {
		_, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
			Seq:       9, SpeakerId: strPtr(foreignSpeakerResp.Msg.GetSpeaker().GetId()),
			StartMs: 0, EndMs: 100, Text: "foreign speaker",
		}))
		return err
	}(), connect.CodeNotFound)

	// Append batch idempotency and duplicate key collapse.
	appendResp, err := alice.AppendMeetingSegments(ctx, connect.NewRequest(&conversationv1.AppendMeetingSegmentsRequest{
		MeetingId: m1.GetId(),
		Segments: []*conversationv1.AppendMeetingSegmentInput{
			{
				Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
				Seq:    1, StartMs: 1000, EndMs: 1500, Text: "append one", SpeakerLabel: strPtr("S3"),
			},
			{
				Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
				Seq:    1, StartMs: 1000, EndMs: 1600, Text: "append replacement", SpeakerLabel: strPtr("S3"),
			},
		},
	}))
	if err != nil || len(appendResp.Msg.GetItems()) != 2 ||
		appendResp.Msg.GetItems()[0].GetId() != appendResp.Msg.GetItems()[1].GetId() ||
		appendResp.Msg.GetItems()[0].GetText() != "append replacement" ||
		appendResp.Msg.GetItems()[0].GetEndMs() != 1600 {
		t.Fatalf("AppendMeetingSegments = %v, %v", appendResp, err)
	}
	appendedSeg := appendResp.Msg.GetItems()[0]
	requireCode(t, func() error {
		tooMany := make([]*conversationv1.AppendMeetingSegmentInput, 501)
		for i := range tooMany {
			tooMany[i] = &conversationv1.AppendMeetingSegmentInput{
				Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
				Seq:    int32(100 + i), StartMs: 0, EndMs: 1, Text: "x",
			}
		}
		_, err := alice.AppendMeetingSegments(ctx, connect.NewRequest(&conversationv1.AppendMeetingSegmentsRequest{
			MeetingId: m1.GetId(), Segments: tooMany,
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := bob.AppendMeetingSegments(ctx, connect.NewRequest(&conversationv1.AppendMeetingSegmentsRequest{
			MeetingId: m1.GetId(),
			Segments: []*conversationv1.AppendMeetingSegmentInput{{
				Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
				Seq:    2, StartMs: 0, EndMs: 100, Text: "bob",
			}},
		}))
		return err
	}(), connect.CodeNotFound)

	// List segments: ordering, filters, pagination, errors.
	segList, err := alice.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
		MeetingId: m1.GetId(),
	}))
	if err != nil || segList.Msg.GetTotal() != 3 || len(segList.Msg.GetItems()) != 3 {
		t.Fatalf("ListMeetingSegments = %v, %v", segList, err)
	}
	refineFilter, err := alice.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
		MeetingId: m1.GetId(),
		Source:    &[]conversationv1.MeetingSegmentSource{conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REFINE}[0],
	}))
	if err != nil || refineFilter.Msg.GetTotal() != 1 || refineFilter.Msg.GetItems()[0].GetId() != seg2.GetId() {
		t.Fatalf("refine segment filter = %v, %v", refineFilter, err)
	}
	speakerFilter, err := alice.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
		MeetingId: m1.GetId(),
		SpeakerId: strPtr(s2.GetId()),
	}))
	if err != nil || speakerFilter.Msg.GetTotal() != 1 || speakerFilter.Msg.GetItems()[0].GetId() != seg2.GetId() {
		t.Fatalf("speaker segment filter = %v, %v", speakerFilter, err)
	}
	segPage, err := alice.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
		MeetingId: m1.GetId(), Limit: int32Ptr(1), Offset: int32Ptr(1),
	}))
	if err != nil || segPage.Msg.GetTotal() != 3 || len(segPage.Msg.GetItems()) != 1 {
		t.Fatalf("paged segments = %v, %v", segPage, err)
	}
	requireCode(t, func() error {
		_, err := alice.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
			MeetingId: m1.GetId(), Limit: int32Ptr(0),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
			MeetingId: m1.GetId(), SpeakerId: strPtr("bad"),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := bob.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{
			MeetingId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	gotSegment, err := alice.GetMeetingSegment(ctx, connect.NewRequest(&conversationv1.GetMeetingSegmentRequest{
		MeetingId: m1.GetId(), SegmentId: seg2.GetId(),
	}))
	if err != nil || gotSegment.Msg.GetSegment().GetId() != seg2.GetId() {
		t.Fatalf("GetMeetingSegment = %v, %v", gotSegment, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetMeetingSegment(ctx, connect.NewRequest(&conversationv1.GetMeetingSegmentRequest{
			MeetingId: m1.GetId(), SegmentId: seg2.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.GetMeetingSegment(ctx, connect.NewRequest(&conversationv1.GetMeetingSegmentRequest{
			MeetingId: m2.GetId(), SegmentId: seg2.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	// Update segment and clear speaker.
	updatedSegment, err := alice.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
		MeetingId: m1.GetId(),
		SegmentId: seg2.GetId(),
		Text:      strPtr("updated refined"),
		StartMs:   int32Ptr(600),
		EndMs:     int32Ptr(1200),
		SpeakerId: &conversationv1.NullableString{Value: strPtr(s2.GetId())},
	}))
	if err != nil || updatedSegment.Msg.GetSegment().GetText() != "updated refined" ||
		updatedSegment.Msg.GetSegment().GetStartMs() != 600 ||
		updatedSegment.Msg.GetSegment().GetEndMs() != 1200 ||
		updatedSegment.Msg.GetSegment().GetSpeakerId() != s2.GetId() {
		t.Fatalf("UpdateMeetingSegment = %v, %v", updatedSegment, err)
	}
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
			MeetingId: m1.GetId(), SegmentId: seg2.GetId(), StartMs: int32Ptr(5000),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
			MeetingId: m1.GetId(),
			SegmentId: seg2.GetId(),
			SpeakerId: &conversationv1.NullableString{Value: strPtr(foreignSpeakerResp.Msg.GetSpeaker().GetId())},
		}))
		return err
	}(), connect.CodeNotFound)
	clearedSegment, err := alice.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
		MeetingId: m1.GetId(), SegmentId: seg2.GetId(), SpeakerId: &conversationv1.NullableString{},
	}))
	if err != nil || clearedSegment.Msg.GetSegment().SpeakerId != nil {
		t.Fatalf("clear segment speaker = %v, %v", clearedSegment, err)
	}
	requireCode(t, func() error {
		_, err := bob.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
			MeetingId: m1.GetId(), SegmentId: seg2.GetId(), Text: strPtr("hack"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
			MeetingId: m1.GetId(), SegmentId: "00000000-0000-0000-0000-000000000099", Text: strPtr("x"),
		}))
		return err
	}(), connect.CodeNotFound)

	// Deleting a speaker clears its segment speaker_id, then delete segments.
	requireCode(t, func() error {
		_, err := bob.DeleteMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: s2.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	// Re-link appended segment to S3, then delete S3 and confirm speaker_id clears.
	if _, err := alice.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
		MeetingId: m1.GetId(),
		SegmentId: appendedSeg.GetId(),
		SpeakerId: &conversationv1.NullableString{Value: strPtr(s3Resp.Msg.GetSpeaker().GetId())},
	})); err != nil {
		t.Fatalf("link appended segment to S3: %v", err)
	}
	deletedSpeaker, err := alice.DeleteMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSpeakerRequest{
		MeetingId: m1.GetId(), SpeakerId: s3Resp.Msg.GetSpeaker().GetId(),
	}))
	if err != nil || deletedSpeaker.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteMeetingSpeaker = %v, %v", deletedSpeaker, err)
	}
	requireCode(t, func() error {
		_, err := alice.DeleteMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSpeakerRequest{
			MeetingId: m1.GetId(), SpeakerId: s3Resp.Msg.GetSpeaker().GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	afterSpeakerDelete, err := alice.GetMeetingSegment(ctx, connect.NewRequest(&conversationv1.GetMeetingSegmentRequest{
		MeetingId: m1.GetId(), SegmentId: appendedSeg.GetId(),
	}))
	if err != nil || afterSpeakerDelete.Msg.GetSegment().SpeakerId != nil {
		t.Fatalf("segment speaker after speaker delete = %v, %v", afterSpeakerDelete, err)
	}
	requireCode(t, func() error {
		_, err := bob.DeleteMeetingSegment(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSegmentRequest{
			MeetingId: m1.GetId(), SegmentId: appendedSeg.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	deletedSegment, err := alice.DeleteMeetingSegment(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSegmentRequest{
		MeetingId: m1.GetId(), SegmentId: appendedSeg.GetId(),
	}))
	if err != nil || deletedSegment.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteMeetingSegment = %v, %v", deletedSegment, err)
	}
	requireCode(t, func() error {
		_, err := alice.DeleteMeetingSegment(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSegmentRequest{
			MeetingId: m1.GetId(), SegmentId: appendedSeg.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	// Keep seg1 referenced for minutes tests.
	_ = seg1
}

func TestMeetingHandlerMinutesAPI(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := meetingTestContext(t)
	alice := startMeetingServerForUser(t, testDB, "alice", "")
	bob := startMeetingServerForUser(t, testDB, "bob", "")

	m1 := createMeetingForAPITest(t, ctx, alice, "Minutes One")
	m2 := createMeetingForAPITest(t, ctx, alice, "Minutes Two")
	bobMeeting := createMeetingForAPITest(t, ctx, bob, "Bob Meeting")

	seg1, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
		MeetingId: m1.GetId(),
		Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
		Seq:       0, StartMs: 0, EndMs: 1000, Text: "hello",
	}))
	if err != nil {
		t.Fatalf("create segment m1: %v", err)
	}
	segOther, err := alice.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
		MeetingId: m2.GetId(),
		Source:    conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
		Seq:       0, StartMs: 0, EndMs: 1000, Text: "other",
	}))
	if err != nil {
		t.Fatalf("create segment m2: %v", err)
	}
	insertAPIDocument(t, apiDocumentFixture{ID: "doc_alice", UserID: "alice"})
	insertAPIDocument(t, apiDocumentFixture{ID: "doc_bob", UserID: "bob"})
	insertAPIDocument(t, apiDocumentFixture{ID: "doc_trashed", UserID: "alice", IsDeleted: boolPtr(true)})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_share", UserID: "alice", Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})

	requireCode(t, func() error {
		_, err := alice.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: m1.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
			MeetingId: m1.GetId(),
			Patch: &conversationv1.MeetingMinutesPatch{
				Chapters: &conversationv1.MeetingChapterList{Items: []*conversationv1.MeetingChapter{{
					StartMs: 10, EndMs: 5, Title: "bad",
				}}},
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
			MeetingId: m1.GetId(),
			Patch: &conversationv1.MeetingMinutesPatch{
				DocumentId: &conversationv1.NullableString{Value: strPtr("doc_bob")},
			},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
			MeetingId: m1.GetId(),
			Patch: &conversationv1.MeetingMinutesPatch{
				DocumentId: &conversationv1.NullableString{Value: strPtr("doc_trashed")},
			},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
			MeetingId: m1.GetId(),
			Patch: &conversationv1.MeetingMinutesPatch{
				DocumentId: &conversationv1.NullableString{Value: strPtr("   ")},
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
			MeetingId: m1.GetId(),
			Patch: &conversationv1.MeetingMinutesPatch{
				Chapters: &conversationv1.MeetingChapterList{Items: []*conversationv1.MeetingChapter{{
					StartMs: 0, EndMs: 1000, Title: "Foreign", SegmentIds: []string{segOther.Msg.GetSegment().GetId()},
				}}},
			},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
			MeetingId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	saved, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
		MeetingId: m1.GetId(),
		Patch: &conversationv1.MeetingMinutesPatch{
			Summary: &conversationv1.NullableString{Value: strPtr("Weekly summary")},
			Chapters: &conversationv1.MeetingChapterList{Items: []*conversationv1.MeetingChapter{{
				StartMs: 0, EndMs: 1000, Title: "Intro", SegmentIds: []string{seg1.Msg.GetSegment().GetId()},
			}}},
			Decisions: &conversationv1.MeetingDecisionList{Items: []*conversationv1.MeetingDecision{{
				Text: "Ship it", SegmentIds: []string{seg1.Msg.GetSegment().GetId()},
			}}},
			ActionItems: &conversationv1.MeetingActionItemList{Items: []*conversationv1.MeetingActionItem{{
				Id: "item-1", Text: "Do the thing",
				Status:     conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_SUGGESTED,
				SegmentIds: []string{seg1.Msg.GetSegment().GetId()}, AssigneeHint: strPtr("Alice"),
			}}},
			Keywords:   &conversationv1.MeetingKeywords{Items: []string{"ship", "weekly"}},
			DocumentId: &conversationv1.NullableString{Value: strPtr("doc_alice")},
			Model:      &conversationv1.NullableString{Value: strPtr("openai/gpt-5-mini")},
		},
	}))
	if err != nil {
		t.Fatalf("SaveMeetingMinutes: %v", err)
	}
	minutes := saved.Msg.GetMinutes()
	if minutes.GetId() == "" || minutes.GetMeetingId() != m1.GetId() ||
		minutes.GetSummary() != "Weekly summary" || len(minutes.GetChapters()) != 1 ||
		minutes.GetChapters()[0].GetSegmentIds()[0] != seg1.Msg.GetSegment().GetId() ||
		len(minutes.GetDecisions()) != 1 || len(minutes.GetActionItems()) != 1 ||
		minutes.GetActionItems()[0].GetStatus() != conversationv1.MeetingActionItemStatus_MEETING_ACTION_ITEM_STATUS_SUGGESTED ||
		minutes.GetActionItems()[0].GetAssigneeHint() != "Alice" ||
		len(minutes.GetKeywords()) != 2 || minutes.GetDocumentId() != "doc_alice" ||
		minutes.GetModel() != "openai/gpt-5-mini" || saved.Msg.GetMeeting().GetId() != m1.GetId() {
		t.Fatalf("saved minutes = %v", saved)
	}

	// Partial save preserves fields; clearing fields and lists works.
	partial, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
		MeetingId: m1.GetId(),
		Patch: &conversationv1.MeetingMinutesPatch{
			Summary: &conversationv1.NullableString{Value: strPtr("Partial update")},
		},
	}))
	if err != nil || partial.Msg.GetMinutes().GetSummary() != "Partial update" ||
		len(partial.Msg.GetMinutes().GetChapters()) != 1 ||
		partial.Msg.GetMinutes().GetModel() != "openai/gpt-5-mini" ||
		partial.Msg.GetMinutes().GetDocumentId() != "doc_alice" {
		t.Fatalf("partial SaveMeetingMinutes = %v, %v", partial, err)
	}
	cleared, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
		MeetingId: m1.GetId(),
		Patch: &conversationv1.MeetingMinutesPatch{
			Summary:    &conversationv1.NullableString{},
			DocumentId: &conversationv1.NullableString{},
			Model:      &conversationv1.NullableString{},
			Keywords:   &conversationv1.MeetingKeywords{},
		},
	}))
	if err != nil || cleared.Msg.GetMinutes().Summary != nil ||
		cleared.Msg.GetMinutes().DocumentId != nil ||
		cleared.Msg.GetMinutes().Model != nil ||
		len(cleared.Msg.GetMinutes().GetKeywords()) != 0 {
		t.Fatalf("cleared minutes = %v, %v", cleared, err)
	}

	// Versioned update and stale conflict.
	version := cleared.Msg.GetMinutes().GetUpdatedAt()
	updated, err := alice.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
		MeetingId:         m1.GetId(),
		Patch:             &conversationv1.MeetingMinutesPatch{Summary: &conversationv1.NullableString{Value: strPtr("Versioned")}},
		ExpectedUpdatedAt: version,
	}))
	if err != nil || updated.Msg.GetMinutes().GetSummary() != "Versioned" ||
		len(updated.Msg.GetMinutes().GetChapters()) != 1 {
		t.Fatalf("UpdateMeetingMinutes = %v, %v", updated, err)
	}
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
			MeetingId:         m1.GetId(),
			Patch:             &conversationv1.MeetingMinutesPatch{Summary: &conversationv1.NullableString{Value: strPtr("Stale")}},
			ExpectedUpdatedAt: version,
		}))
		return err
	}(), connect.CodeAborted)
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
			MeetingId: m1.GetId(),
			Patch: &conversationv1.MeetingMinutesPatch{
				Chapters: &conversationv1.MeetingChapterList{Items: []*conversationv1.MeetingChapter{{
					StartMs: 5, EndMs: 1, Title: "bad",
				}}},
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
			MeetingId: m2.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{
			MeetingId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	// List minutes across meetings with filters/pagination.
	if _, err := alice.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
		MeetingId: m2.GetId(),
		Patch: &conversationv1.MeetingMinutesPatch{
			Summary:    &conversationv1.NullableString{Value: strPtr("Second meeting")},
			DocumentId: &conversationv1.NullableString{Value: strPtr("doc_alice")},
		},
	})); err != nil {
		t.Fatalf("save m2 minutes: %v", err)
	}
	if _, err := bob.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{
		MeetingId: bobMeeting.GetId(),
		Patch:     &conversationv1.MeetingMinutesPatch{Summary: &conversationv1.NullableString{Value: strPtr("Bob")}},
	})); err != nil {
		t.Fatalf("save bob minutes: %v", err)
	}
	list, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{}))
	if err != nil || list.Msg.GetTotal() != 2 || len(list.Msg.GetItems()) != 2 {
		t.Fatalf("ListMeetingMinutes = %v, %v", list, err)
	}
	byMeeting, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{
		MeetingId: strPtr(m1.GetId()),
	}))
	if err != nil || byMeeting.Msg.GetTotal() != 1 || byMeeting.Msg.GetItems()[0].GetMeetingId() != m1.GetId() {
		t.Fatalf("ListMeetingMinutes by meeting = %v, %v", byMeeting, err)
	}
	byDocument, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{
		DocumentId: strPtr("doc_alice"),
	}))
	if err != nil || byDocument.Msg.GetTotal() != 1 || byDocument.Msg.GetItems()[0].GetMeetingId() != m2.GetId() {
		t.Fatalf("ListMeetingMinutes by document = %v, %v", byDocument, err)
	}
	page, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{
		Limit: int32Ptr(1), Offset: int32Ptr(1),
	}))
	if err != nil || page.Msg.GetTotal() != 2 || len(page.Msg.GetItems()) != 1 {
		t.Fatalf("paged minutes = %v, %v", page, err)
	}
	requireCode(t, func() error {
		_, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{
			Limit: int32Ptr(0),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{
			MeetingId: strPtr("bad"),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{
			DocumentId: strPtr(" "),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	bobList, err := bob.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 1 || bobList.Msg.GetItems()[0].GetMeetingId() != bobMeeting.GetId() {
		t.Fatalf("bob ListMeetingMinutes = %v, %v", bobList, err)
	}

	gotMinutes, err := alice.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: m1.GetId()}))
	if err != nil || gotMinutes.Msg.GetMinutes().GetSummary() != "Versioned" {
		t.Fatalf("GetMeetingMinutes = %v, %v", gotMinutes, err)
	}

	// Delete minutes: permission, missing, idempotency.
	requireCode(t, func() error {
		_, err := bob.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{MeetingId: m1.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{
			MeetingId: "00000000-0000-0000-0000-000000000099",
		}))
		return err
	}(), connect.CodeNotFound)
	deleted, err := alice.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{MeetingId: m1.GetId()}))
	if err != nil || deleted.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteMeetingMinutes = %v, %v", deleted, err)
	}
	deletedAgain, err := alice.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{MeetingId: m1.GetId()}))
	if err != nil || deletedAgain.Msg.GetDeleted() != 0 {
		t.Fatalf("DeleteMeetingMinutes again = %v, %v", deletedAgain, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: m1.GetId()}))
		return err
	}(), connect.CodeNotFound)
}
