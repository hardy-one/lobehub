package app

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeMeetingRepo struct {
	*store.MeetingStore
	getCalls  int
	lastID    string
	listCalls int
}

func (f *fakeMeetingRepo) FindMeetingByID(_ context.Context, id string) (*store.MeetingRecord, error) {
	f.getCalls++
	f.lastID = id
	return &store.MeetingRecord{ID: id, Title: "Fake"}, nil
}

func (f *fakeMeetingRepo) QueryMeetings(_ context.Context, _ store.QueryMeetingsParams) (store.QueryMeetingsResult, error) {
	f.listCalls++
	return store.QueryMeetingsResult{Total: 1}, nil
}

func TestMeetingServiceValidationAndNilRepository(t *testing.T) {
	ctx := context.Background()
	var nilService *MeetingService
	if _, err := nilService.GetMeeting(ctx, "id"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil service error = %v", err)
	}
	if _, err := NewMeetingService(nil).ListMeetings(ctx, store.QueryMeetingsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil repo error = %v", err)
	}
	repo := &fakeMeetingRepo{}
	service := NewMeetingService(repo)
	if _, err := service.GetMeeting(ctx, "   "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank GetMeeting error = %v", err)
	}
	if repo.getCalls != 0 {
		t.Fatalf("repository called for invalid id: %d", repo.getCalls)
	}
	rec, err := service.GetMeeting(ctx, " 00000000-0000-0000-0000-000000000001 ")
	if err != nil || rec == nil || rec.ID != "00000000-0000-0000-0000-000000000001" || repo.lastID != "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("GetMeeting = %#v, %v", rec, err)
	}
	if _, err := service.GetSpeaker(ctx, "meeting", " "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank speaker error = %v", err)
	}
	if _, err := service.UpdateSegment(ctx, "meeting", "", store.MeetingSegmentUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank segment error = %v", err)
	}
	if _, err := service.DeleteMinutes(ctx, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank minutes meeting error = %v", err)
	}
	if _, err := service.AppendSegments(ctx, "meeting", make([]store.AppendMeetingSegmentInput, 501)); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("append overflow error = %v", err)
	}
	if _, err := service.ListMeetings(ctx, store.QueryMeetingsParams{}); err != nil || repo.listCalls != 1 {
		t.Fatalf("ListMeetings = %v calls=%d", err, repo.listCalls)
	}
}
