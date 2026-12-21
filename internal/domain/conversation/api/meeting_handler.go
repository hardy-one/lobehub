package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// MeetingHandler adapts the generated MeetingService ConnectRPC interface to
// the PostgreSQL MeetingStore through the app MeetingService. Actor and
// workspace scope come exclusively from the verified kernel.ActorContext.
type MeetingHandler struct {
	db *sql.DB
}

var _ conversationv1connect.MeetingServiceHandler = (*MeetingHandler)(nil)

// NewMeetingHandler builds a meeting handler over the PostgreSQL pool.
func NewMeetingHandler(db *sql.DB) *MeetingHandler {
	return &MeetingHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for
// MeetingService.
func (h *MeetingHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewMeetingServiceHandler(h, opts...)
}

// Mount registers MeetingService on mux at the generated ConnectRPC path.
func (h *MeetingHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *MeetingHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *MeetingHandler) service(actor *kernel.ActorContext) *app.MeetingService {
	repo := store.NewMeetingStore(h.db, store.MeetingStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewMeetingService(repo)
}

func requireMeetingRequest[T any](req *connect.Request[T]) error {
	if req == nil || req.Msg == nil {
		return invalidArgument("request is required")
	}
	return nil
}

func (h *MeetingHandler) CreateMeeting(ctx context.Context, req *connect.Request[conversationv1.CreateMeetingRequest]) (*connect.Response[conversationv1.CreateMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	input, err := meetingCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateMeeting(ctx, input)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	meeting, err := meetingRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateMeetingResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) GetMeeting(ctx context.Context, req *connect.Request[conversationv1.GetMeetingRequest]) (*connect.Response[conversationv1.GetMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).GetMeeting(ctx, req.Msg.Id)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting not found")
	}
	meeting, err := meetingRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMeetingResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) GetMeetingDetail(ctx context.Context, req *connect.Request[conversationv1.GetMeetingDetailRequest]) (*connect.Response[conversationv1.GetMeetingDetailResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	var source *string
	if req.Msg.Source != nil {
		mapped, mapErr := meetingSegmentSourceFromProto(*req.Msg.Source)
		if mapErr != nil {
			return nil, mapErr
		}
		source = &mapped
	}
	detail, err := h.service(actor).GetMeetingDetail(ctx, req.Msg.Id, source)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if detail == nil {
		return nil, notFoundError("meeting not found")
	}
	meeting, err := meetingRecordToProto(detail.Meeting)
	if err != nil {
		return nil, internalError()
	}
	speakers := make([]*conversationv1.MeetingSpeaker, 0, len(detail.Speakers))
	for _, item := range detail.Speakers {
		converted, convErr := meetingSpeakerRecordToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		speakers = append(speakers, converted)
	}
	segments := make([]*conversationv1.MeetingSegment, 0, len(detail.Segments))
	for _, item := range detail.Segments {
		converted, convErr := meetingSegmentRecordToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		segments = append(segments, converted)
	}
	minutes, err := meetingMinutesRecordToProto(detail.Minutes)
	if err != nil {
		return nil, internalError()
	}
	segmentSource, err := meetingSegmentSourceRecordToProto(detail.SegmentSource)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMeetingDetailResponse{
		Detail: &conversationv1.MeetingDetail{
			Meeting:       meeting,
			Speakers:      speakers,
			Segments:      segments,
			Minutes:       minutes,
			SegmentSource: segmentSource,
		},
	}), nil
}

func (h *MeetingHandler) ListMeetings(ctx context.Context, req *connect.Request[conversationv1.ListMeetingsRequest]) (*connect.Response[conversationv1.ListMeetingsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	limit, offset, err := meetingPagination(req.Msg.Limit, req.Msg.Offset, store.MaxMeetingPageSize)
	if err != nil {
		return nil, err
	}
	status, err := meetingStatusFilterFromProto(req.Msg.Status)
	if err != nil {
		return nil, err
	}
	platform, err := meetingPlatformFilterFromProto(req.Msg.Platform)
	if err != nil {
		return nil, err
	}
	visibility, err := meetingVisibilityFilterFromProto(req.Msg.Visibility)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).ListMeetings(ctx, store.QueryMeetingsParams{
		Status:     status,
		Platform:   platform,
		Visibility: visibility,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	items := make([]*conversationv1.Meeting, 0, len(result.Items))
	for _, item := range result.Items {
		converted, convErr := meetingRecordToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&conversationv1.ListMeetingsResponse{Items: items, Total: result.Total}), nil
}

func (h *MeetingHandler) UpdateMeeting(ctx context.Context, req *connect.Request[conversationv1.UpdateMeetingRequest]) (*connect.Response[conversationv1.UpdateMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	patch, err := meetingUpdateFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).UpdateMeeting(ctx, req.Msg.Id, patch)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting not found")
	}
	meeting, err := meetingRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMeetingResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) DeleteMeeting(ctx context.Context, req *connect.Request[conversationv1.DeleteMeetingRequest]) (*connect.Response[conversationv1.DeleteMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).DeleteMeeting(ctx, req.Msg.Id)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting not found")
	}
	meeting, err := meetingRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.DeleteMeetingResponse{Deleted: 1, Meeting: meeting}), nil
}

func (h *MeetingHandler) meetingLifecycleResponse(
	rec *store.MeetingRecord,
	err error,
) (*conversationv1.Meeting, error) {
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting not found")
	}
	meeting, convErr := meetingRecordToProto(rec)
	if convErr != nil {
		return nil, internalError()
	}
	return meeting, nil
}

func (h *MeetingHandler) PauseMeeting(ctx context.Context, req *connect.Request[conversationv1.PauseMeetingRequest]) (*connect.Response[conversationv1.PauseMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).PauseMeeting(ctx, req.Msg.Id)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.PauseMeetingResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) ResumeMeeting(ctx context.Context, req *connect.Request[conversationv1.ResumeMeetingRequest]) (*connect.Response[conversationv1.ResumeMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).ResumeMeeting(ctx, req.Msg.Id)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.ResumeMeetingResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) FinishMeeting(ctx context.Context, req *connect.Request[conversationv1.FinishMeetingRequest]) (*connect.Response[conversationv1.FinishMeetingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	input := store.FinishMeetingInput{}
	if req.Msg.DurationMs != nil {
		value := int(*req.Msg.DurationMs)
		input.DurationMs = &value
	}
	if req.Msg.EndedAt != nil {
		endedAt, mapErr := meetingTimestampFromProto(req.Msg.EndedAt)
		if mapErr != nil {
			return nil, mapErr
		}
		input.EndedAt = endedAt
	}
	rec, err := h.service(actor).FinishMeeting(ctx, req.Msg.Id, input)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.FinishMeetingResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) AttachMeetingAudio(ctx context.Context, req *connect.Request[conversationv1.AttachMeetingAudioRequest]) (*connect.Response[conversationv1.AttachMeetingAudioResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	input := store.AttachMeetingAudioInput{
		AudioFileID:    copyString(req.Msg.AudioFileId),
		LocalAudioPath: copyString(req.Msg.LocalAudioPath),
	}
	rec, err := h.service(actor).AttachMeetingAudio(ctx, req.Msg.Id, input)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.AttachMeetingAudioResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) CompleteMeetingRefinement(ctx context.Context, req *connect.Request[conversationv1.CompleteMeetingRefinementRequest]) (*connect.Response[conversationv1.CompleteMeetingRefinementResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CompleteMeetingRefinement(ctx, req.Msg.Id)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.CompleteMeetingRefinementResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) StartMeetingRefine(ctx context.Context, req *connect.Request[conversationv1.StartMeetingRefineRequest]) (*connect.Response[conversationv1.StartMeetingRefineResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).StartMeetingRefine(ctx, req.Msg.Id)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.StartMeetingRefineResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) CompleteMeetingRefine(ctx context.Context, req *connect.Request[conversationv1.CompleteMeetingRefineRequest]) (*connect.Response[conversationv1.CompleteMeetingRefineResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	segments := make([]store.AppendMeetingSegmentInput, 0, len(req.Msg.Segments))
	for _, draft := range req.Msg.Segments {
		converted, convErr := meetingSegmentDraftFromProto(draft)
		if convErr != nil {
			return nil, convErr
		}
		segments = append(segments, converted)
	}
	var next *string
	if req.Msg.NextStatus != nil {
		mapped, mapErr := meetingStatusFromProto(*req.Msg.NextStatus)
		if mapErr != nil {
			return nil, mapErr
		}
		next = &mapped
	}
	rec, err := h.service(actor).CompleteMeetingRefine(ctx, req.Msg.Id, segments, next)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.CompleteMeetingRefineResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) FailMeetingRefine(ctx context.Context, req *connect.Request[conversationv1.FailMeetingRefineRequest]) (*connect.Response[conversationv1.FailMeetingRefineResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	meetingErr, err := meetingErrorFromProto(req.Msg.Error)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FailMeetingRefine(ctx, req.Msg.Id, meetingErr)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.FailMeetingRefineResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) StartMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.StartMeetingMinutesRequest]) (*connect.Response[conversationv1.StartMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).StartMeetingMinutes(ctx, req.Msg.Id)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.StartMeetingMinutesResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) CompleteMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.CompleteMeetingMinutesRequest]) (*connect.Response[conversationv1.CompleteMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	patch, err := meetingMinutesPatchFromProto(req.Msg.Patch)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).CompleteMeetingMinutes(ctx, req.Msg.Id, patch)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if result == nil {
		return nil, notFoundError("meeting not found")
	}
	meeting, err := meetingRecordToProto(result.Meeting)
	if err != nil {
		return nil, internalError()
	}
	minutes, err := meetingMinutesRecordToProto(result.Minutes)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CompleteMeetingMinutesResponse{Meeting: meeting, Minutes: minutes}), nil
}

func (h *MeetingHandler) FailMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.FailMeetingMinutesRequest]) (*connect.Response[conversationv1.FailMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	meetingErr, err := meetingErrorFromProto(req.Msg.Error)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).FailMeetingMinutes(ctx, req.Msg.Id, meetingErr)
	meeting, err := h.meetingLifecycleResponse(rec, err)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&conversationv1.FailMeetingMinutesResponse{Meeting: meeting}), nil
}

func (h *MeetingHandler) CreateMeetingSpeaker(ctx context.Context, req *connect.Request[conversationv1.CreateMeetingSpeakerRequest]) (*connect.Response[conversationv1.CreateMeetingSpeakerResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateSpeaker(ctx, store.CreateMeetingSpeakerInput{
		MeetingID:   req.Msg.MeetingId,
		Label:       req.Msg.Label,
		DisplayName: copyString(req.Msg.DisplayName),
	})
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting not found")
	}
	speaker, err := meetingSpeakerRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateMeetingSpeakerResponse{Speaker: speaker}), nil
}

func (h *MeetingHandler) GetMeetingSpeaker(ctx context.Context, req *connect.Request[conversationv1.GetMeetingSpeakerRequest]) (*connect.Response[conversationv1.GetMeetingSpeakerResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).GetSpeaker(ctx, req.Msg.MeetingId, req.Msg.SpeakerId)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting speaker not found")
	}
	speaker, err := meetingSpeakerRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMeetingSpeakerResponse{Speaker: speaker}), nil
}

func (h *MeetingHandler) ListMeetingSpeakers(ctx context.Context, req *connect.Request[conversationv1.ListMeetingSpeakersRequest]) (*connect.Response[conversationv1.ListMeetingSpeakersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	limit, offset, err := meetingPagination(req.Msg.Limit, req.Msg.Offset, store.MaxSpeakerPageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).ListSpeakers(ctx, store.QueryMeetingSpeakersParams{
		MeetingID: req.Msg.MeetingId,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	items := make([]*conversationv1.MeetingSpeaker, 0, len(result.Items))
	for _, item := range result.Items {
		converted, convErr := meetingSpeakerRecordToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&conversationv1.ListMeetingSpeakersResponse{Items: items, Total: result.Total}), nil
}

func (h *MeetingHandler) UpdateMeetingSpeaker(ctx context.Context, req *connect.Request[conversationv1.UpdateMeetingSpeakerRequest]) (*connect.Response[conversationv1.UpdateMeetingSpeakerResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).UpdateSpeaker(ctx, req.Msg.MeetingId, req.Msg.SpeakerId, meetingSpeakerPatchFromProto(req.Msg))
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting speaker not found")
	}
	speaker, err := meetingSpeakerRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMeetingSpeakerResponse{Speaker: speaker}), nil
}

func (h *MeetingHandler) DeleteMeetingSpeaker(ctx context.Context, req *connect.Request[conversationv1.DeleteMeetingSpeakerRequest]) (*connect.Response[conversationv1.DeleteMeetingSpeakerResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).DeleteSpeaker(ctx, req.Msg.MeetingId, req.Msg.SpeakerId)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting speaker not found")
	}
	return connect.NewResponse(&conversationv1.DeleteMeetingSpeakerResponse{Deleted: 1}), nil
}

func (h *MeetingHandler) CreateMeetingSegment(ctx context.Context, req *connect.Request[conversationv1.CreateMeetingSegmentRequest]) (*connect.Response[conversationv1.CreateMeetingSegmentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	source, err := meetingSegmentSourceFromProto(req.Msg.Source)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).CreateSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID:    req.Msg.MeetingId,
		Source:       source,
		Seq:          int(req.Msg.Seq),
		SpeakerID:    copyString(req.Msg.SpeakerId),
		SpeakerLabel: copyString(req.Msg.SpeakerLabel),
		StartMs:      int(req.Msg.StartMs),
		EndMs:        int(req.Msg.EndMs),
		Text:         req.Msg.Text,
	})
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting not found")
	}
	segment, err := meetingSegmentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateMeetingSegmentResponse{Segment: segment}), nil
}

func (h *MeetingHandler) AppendMeetingSegments(ctx context.Context, req *connect.Request[conversationv1.AppendMeetingSegmentsRequest]) (*connect.Response[conversationv1.AppendMeetingSegmentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	segments := make([]store.AppendMeetingSegmentInput, 0, len(req.Msg.Segments))
	for _, item := range req.Msg.Segments {
		converted, convErr := meetingAppendSegmentInputFromProto(item)
		if convErr != nil {
			return nil, convErr
		}
		segments = append(segments, converted)
	}
	records, err := h.service(actor).AppendSegments(ctx, req.Msg.MeetingId, segments)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if records == nil {
		return nil, notFoundError("meeting not found")
	}
	items := make([]*conversationv1.MeetingSegment, 0, len(records))
	for _, rec := range records {
		converted, convErr := meetingSegmentRecordToProto(rec)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&conversationv1.AppendMeetingSegmentsResponse{Items: items}), nil
}

func (h *MeetingHandler) GetMeetingSegment(ctx context.Context, req *connect.Request[conversationv1.GetMeetingSegmentRequest]) (*connect.Response[conversationv1.GetMeetingSegmentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).GetSegment(ctx, req.Msg.MeetingId, req.Msg.SegmentId)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting segment not found")
	}
	segment, err := meetingSegmentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMeetingSegmentResponse{Segment: segment}), nil
}

func (h *MeetingHandler) ListMeetingSegments(ctx context.Context, req *connect.Request[conversationv1.ListMeetingSegmentsRequest]) (*connect.Response[conversationv1.ListMeetingSegmentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	limit, offset, err := meetingPagination(req.Msg.Limit, req.Msg.Offset, store.MaxSegmentPageSize)
	if err != nil {
		return nil, err
	}
	source, err := meetingSegmentSourceFilterFromProto(req.Msg.Source)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).ListSegments(ctx, store.QueryMeetingSegmentsParams{
		MeetingID: req.Msg.MeetingId,
		Source:    source,
		SpeakerID: copyString(req.Msg.SpeakerId),
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	items := make([]*conversationv1.MeetingSegment, 0, len(result.Items))
	for _, item := range result.Items {
		converted, convErr := meetingSegmentRecordToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&conversationv1.ListMeetingSegmentsResponse{Items: items, Total: result.Total}), nil
}

func (h *MeetingHandler) UpdateMeetingSegment(ctx context.Context, req *connect.Request[conversationv1.UpdateMeetingSegmentRequest]) (*connect.Response[conversationv1.UpdateMeetingSegmentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).UpdateSegment(ctx, req.Msg.MeetingId, req.Msg.SegmentId, meetingSegmentPatchFromProto(req.Msg))
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting segment not found")
	}
	segment, err := meetingSegmentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMeetingSegmentResponse{Segment: segment}), nil
}

func (h *MeetingHandler) DeleteMeetingSegment(ctx context.Context, req *connect.Request[conversationv1.DeleteMeetingSegmentRequest]) (*connect.Response[conversationv1.DeleteMeetingSegmentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).DeleteSegment(ctx, req.Msg.MeetingId, req.Msg.SegmentId)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting segment not found")
	}
	return connect.NewResponse(&conversationv1.DeleteMeetingSegmentResponse{Deleted: 1}), nil
}

func (h *MeetingHandler) GetMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.GetMeetingMinutesRequest]) (*connect.Response[conversationv1.GetMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	rec, err := h.service(actor).GetMinutes(ctx, req.Msg.MeetingId)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting minutes not found")
	}
	minutes, err := meetingMinutesRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMeetingMinutesResponse{Minutes: minutes}), nil
}

func (h *MeetingHandler) ListMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.ListMeetingMinutesRequest]) (*connect.Response[conversationv1.ListMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	limit, offset, err := meetingPagination(req.Msg.Limit, req.Msg.Offset, store.MaxMinutesPageSize)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).ListMinutes(ctx, store.QueryMeetingMinutesParams{
		MeetingID:  copyString(req.Msg.MeetingId),
		DocumentID: copyString(req.Msg.DocumentId),
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	items := make([]*conversationv1.MeetingMinutes, 0, len(result.Items))
	for _, item := range result.Items {
		converted, convErr := meetingMinutesRecordToProto(item)
		if convErr != nil {
			return nil, internalError()
		}
		items = append(items, converted)
	}
	return connect.NewResponse(&conversationv1.ListMeetingMinutesResponse{Items: items, Total: result.Total}), nil
}

func (h *MeetingHandler) SaveMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.SaveMeetingMinutesRequest]) (*connect.Response[conversationv1.SaveMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	patch, err := meetingMinutesPatchFromProto(req.Msg.Patch)
	if err != nil {
		return nil, err
	}
	result, err := h.service(actor).SaveMinutes(ctx, req.Msg.MeetingId, patch)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if result == nil {
		return nil, notFoundError("meeting not found")
	}
	minutes, err := meetingMinutesRecordToProto(result.Minutes)
	if err != nil {
		return nil, internalError()
	}
	meeting, err := meetingRecordToProto(result.Meeting)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SaveMeetingMinutesResponse{Minutes: minutes, Meeting: meeting}), nil
}

func (h *MeetingHandler) UpdateMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.UpdateMeetingMinutesRequest]) (*connect.Response[conversationv1.UpdateMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	patch, err := meetingMinutesPatchFromProto(req.Msg.Patch)
	if err != nil {
		return nil, err
	}
	expected, err := meetingTimestampFromProto(req.Msg.ExpectedUpdatedAt)
	if err != nil {
		return nil, err
	}
	rec, err := h.service(actor).UpdateMinutes(ctx, req.Msg.MeetingId, patch, expected)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("meeting minutes not found")
	}
	minutes, err := meetingMinutesRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMeetingMinutesResponse{Minutes: minutes}), nil
}

func (h *MeetingHandler) DeleteMeetingMinutes(ctx context.Context, req *connect.Request[conversationv1.DeleteMeetingMinutesRequest]) (*connect.Response[conversationv1.DeleteMeetingMinutesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireMeetingRequest(req); err != nil {
		return nil, err
	}
	deleted, err := h.service(actor).DeleteMinutes(ctx, req.Msg.MeetingId)
	if err != nil {
		return nil, mapMeetingStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteMeetingMinutesResponse{Deleted: deleted}), nil
}
