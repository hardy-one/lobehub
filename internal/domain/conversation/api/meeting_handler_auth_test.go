package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validMeetingRPCCalls(t *testing.T, ctx context.Context, client conversationv1connect.MeetingServiceClient) map[string]func() error {
	t.Helper()
	meetingID := "00000000-0000-0000-0000-000000000001"
	speakerID := "00000000-0000-0000-0000-000000000002"
	segmentID := "00000000-0000-0000-0000-000000000003"
	createInput := &conversationv1.MeetingCreateInput{
		Title:            "Weekly",
		Platform:         conversationv1.MeetingPlatform_MEETING_PLATFORM_WEB,
		RealtimeProvider: conversationv1.MeetingRealtimeProvider_MEETING_REALTIME_PROVIDER_CLOUD,
		RefineProvider:   conversationv1.MeetingRefineProvider_MEETING_REFINE_PROVIDER_CLOUD,
	}
	errorValue := &conversationv1.MeetingError{
		Code:  conversationv1.MeetingErrorCode_MEETING_ERROR_CODE_PROVIDER_UNAVAILABLE,
		Stage: conversationv1.MeetingErrorStage_MEETING_ERROR_STAGE_REFINE,
	}
	return map[string]func() error{
		"CreateMeeting": func() error {
			_, err := client.CreateMeeting(ctx, connect.NewRequest(&conversationv1.CreateMeetingRequest{Input: createInput}))
			return err
		},
		"GetMeeting": func() error {
			_, err := client.GetMeeting(ctx, connect.NewRequest(&conversationv1.GetMeetingRequest{Id: meetingID}))
			return err
		},
		"GetMeetingDetail": func() error {
			_, err := client.GetMeetingDetail(ctx, connect.NewRequest(&conversationv1.GetMeetingDetailRequest{Id: meetingID}))
			return err
		},
		"ListMeetings": func() error {
			_, err := client.ListMeetings(ctx, connect.NewRequest(&conversationv1.ListMeetingsRequest{}))
			return err
		},
		"UpdateMeeting": func() error {
			_, err := client.UpdateMeeting(ctx, connect.NewRequest(&conversationv1.UpdateMeetingRequest{Id: meetingID, Title: strPtr("Renamed")}))
			return err
		},
		"DeleteMeeting": func() error {
			_, err := client.DeleteMeeting(ctx, connect.NewRequest(&conversationv1.DeleteMeetingRequest{Id: meetingID}))
			return err
		},
		"PauseMeeting": func() error {
			_, err := client.PauseMeeting(ctx, connect.NewRequest(&conversationv1.PauseMeetingRequest{Id: meetingID}))
			return err
		},
		"ResumeMeeting": func() error {
			_, err := client.ResumeMeeting(ctx, connect.NewRequest(&conversationv1.ResumeMeetingRequest{Id: meetingID}))
			return err
		},
		"FinishMeeting": func() error {
			_, err := client.FinishMeeting(ctx, connect.NewRequest(&conversationv1.FinishMeetingRequest{Id: meetingID}))
			return err
		},
		"AttachMeetingAudio": func() error {
			_, err := client.AttachMeetingAudio(ctx, connect.NewRequest(&conversationv1.AttachMeetingAudioRequest{
				Id: meetingID, LocalAudioPath: strPtr("/tmp/a.wav"),
			}))
			return err
		},
		"CompleteMeetingRefinement": func() error {
			_, err := client.CompleteMeetingRefinement(ctx, connect.NewRequest(&conversationv1.CompleteMeetingRefinementRequest{Id: meetingID}))
			return err
		},
		"StartMeetingRefine": func() error {
			_, err := client.StartMeetingRefine(ctx, connect.NewRequest(&conversationv1.StartMeetingRefineRequest{Id: meetingID}))
			return err
		},
		"CompleteMeetingRefine": func() error {
			_, err := client.CompleteMeetingRefine(ctx, connect.NewRequest(&conversationv1.CompleteMeetingRefineRequest{Id: meetingID}))
			return err
		},
		"FailMeetingRefine": func() error {
			_, err := client.FailMeetingRefine(ctx, connect.NewRequest(&conversationv1.FailMeetingRefineRequest{Id: meetingID, Error: errorValue}))
			return err
		},
		"StartMeetingMinutes": func() error {
			_, err := client.StartMeetingMinutes(ctx, connect.NewRequest(&conversationv1.StartMeetingMinutesRequest{Id: meetingID}))
			return err
		},
		"CompleteMeetingMinutes": func() error {
			_, err := client.CompleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.CompleteMeetingMinutesRequest{Id: meetingID}))
			return err
		},
		"FailMeetingMinutes": func() error {
			_, err := client.FailMeetingMinutes(ctx, connect.NewRequest(&conversationv1.FailMeetingMinutesRequest{Id: meetingID, Error: errorValue}))
			return err
		},
		"CreateMeetingSpeaker": func() error {
			_, err := client.CreateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.CreateMeetingSpeakerRequest{MeetingId: meetingID, Label: "S1"}))
			return err
		},
		"GetMeetingSpeaker": func() error {
			_, err := client.GetMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.GetMeetingSpeakerRequest{MeetingId: meetingID, SpeakerId: speakerID}))
			return err
		},
		"ListMeetingSpeakers": func() error {
			_, err := client.ListMeetingSpeakers(ctx, connect.NewRequest(&conversationv1.ListMeetingSpeakersRequest{MeetingId: meetingID}))
			return err
		},
		"UpdateMeetingSpeaker": func() error {
			_, err := client.UpdateMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSpeakerRequest{MeetingId: meetingID, SpeakerId: speakerID, Label: strPtr("S2")}))
			return err
		},
		"DeleteMeetingSpeaker": func() error {
			_, err := client.DeleteMeetingSpeaker(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSpeakerRequest{MeetingId: meetingID, SpeakerId: speakerID}))
			return err
		},
		"CreateMeetingSegment": func() error {
			_, err := client.CreateMeetingSegment(ctx, connect.NewRequest(&conversationv1.CreateMeetingSegmentRequest{
				MeetingId: meetingID, Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
				Seq: 0, StartMs: 0, EndMs: 1000, Text: "hello",
			}))
			return err
		},
		"AppendMeetingSegments": func() error {
			_, err := client.AppendMeetingSegments(ctx, connect.NewRequest(&conversationv1.AppendMeetingSegmentsRequest{
				MeetingId: meetingID,
				Segments: []*conversationv1.AppendMeetingSegmentInput{{
					Source: conversationv1.MeetingSegmentSource_MEETING_SEGMENT_SOURCE_REALTIME,
					Seq:    0, StartMs: 0, EndMs: 1000, Text: "hello",
				}},
			}))
			return err
		},
		"GetMeetingSegment": func() error {
			_, err := client.GetMeetingSegment(ctx, connect.NewRequest(&conversationv1.GetMeetingSegmentRequest{MeetingId: meetingID, SegmentId: segmentID}))
			return err
		},
		"ListMeetingSegments": func() error {
			_, err := client.ListMeetingSegments(ctx, connect.NewRequest(&conversationv1.ListMeetingSegmentsRequest{MeetingId: meetingID}))
			return err
		},
		"UpdateMeetingSegment": func() error {
			_, err := client.UpdateMeetingSegment(ctx, connect.NewRequest(&conversationv1.UpdateMeetingSegmentRequest{
				MeetingId: meetingID, SegmentId: segmentID, Text: strPtr("updated"),
			}))
			return err
		},
		"DeleteMeetingSegment": func() error {
			_, err := client.DeleteMeetingSegment(ctx, connect.NewRequest(&conversationv1.DeleteMeetingSegmentRequest{MeetingId: meetingID, SegmentId: segmentID}))
			return err
		},
		"GetMeetingMinutes": func() error {
			_, err := client.GetMeetingMinutes(ctx, connect.NewRequest(&conversationv1.GetMeetingMinutesRequest{MeetingId: meetingID}))
			return err
		},
		"ListMeetingMinutes": func() error {
			_, err := client.ListMeetingMinutes(ctx, connect.NewRequest(&conversationv1.ListMeetingMinutesRequest{}))
			return err
		},
		"SaveMeetingMinutes": func() error {
			_, err := client.SaveMeetingMinutes(ctx, connect.NewRequest(&conversationv1.SaveMeetingMinutesRequest{MeetingId: meetingID}))
			return err
		},
		"UpdateMeetingMinutes": func() error {
			_, err := client.UpdateMeetingMinutes(ctx, connect.NewRequest(&conversationv1.UpdateMeetingMinutesRequest{MeetingId: meetingID}))
			return err
		},
		"DeleteMeetingMinutes": func() error {
			_, err := client.DeleteMeetingMinutes(ctx, connect.NewRequest(&conversationv1.DeleteMeetingMinutesRequest{MeetingId: meetingID}))
			return err
		},
	}
}

func TestMeetingHandlerAuth(t *testing.T) {
	ctx := meetingTestContext(t)
	t.Run("missing actor", func(t *testing.T) {
		server := startMeetingServer(t, testDB, nil)
		for name, call := range validMeetingRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startMeetingServer(t, testDB, anonymous)
		for name, call := range validMeetingRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestMeetingHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := meetingTestContext(t)
	server := startMeetingServer(t, nil, testActor(t, "alice", ""))
	for name, call := range validMeetingRPCCalls(t, ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}
