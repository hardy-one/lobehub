package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestMeetingStoreSpeakersAndSegments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clockNow := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	advance := func() { clockNow = clockNow.Add(time.Second) }
	alice := newMeetingStoreFor("alice", nil, &clockNow)
	bob := newMeetingStoreFor("bob", nil, &clockNow)

	m1, err := alice.CreateMeeting(ctx, baseMeetingInput("Meeting One"))
	requireMeetingNoErr(t, err, "create m1")
	m2, err := alice.CreateMeeting(ctx, baseMeetingInput("Meeting Two"))
	requireMeetingNoErr(t, err, "create m2")

	// Speaker validation and ownership.
	if _, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: "  "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank label error = %v", err)
	}
	longLabel := ""
	for len(longLabel) < core.MaxMeetingSpeakerLabelLen+2 {
		longLabel += "l"
	}
	if _, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: longLabel}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long label error = %v", err)
	}
	longName := string(make([]rune, core.MaxMeetingSpeakerNameLen+1))
	if _, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: "Bad", DisplayName: &longName}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long display name error = %v", err)
	}
	advance()
	s1, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{
		MeetingID: m1.ID, Label: " S1 ", DisplayName: ptr("  Alice  "),
	})
	requireMeetingNoErr(t, err, "create speaker s1")
	if s1 == nil || s1.MeetingID != m1.ID || s1.Label != "S1" || s1.DisplayName == nil || *s1.DisplayName != "Alice" {
		t.Fatalf("unexpected s1: %#v", s1)
	}
	if _, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: "S1"}); !errors.Is(err, store.ErrMeetingSpeakerLabelConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate label error = %v", err)
	}
	if got, err := bob.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: "Bob"}); err != nil || got != nil {
		t.Fatalf("bob create speaker = %#v, %v", got, err)
	}
	if got, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: "00000000-0000-0000-0000-000000000099", Label: "X"}); err != nil || got != nil {
		t.Fatalf("missing meeting speaker = %#v, %v", got, err)
	}
	advance()
	s2, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: "S2"})
	requireMeetingNoErr(t, err, "create s2")
	if s2.DisplayName != nil {
		t.Fatalf("s2 display name = %v", s2.DisplayName)
	}
	advance()
	s3, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m1.ID, Label: "A0"})
	requireMeetingNoErr(t, err, "create s3")

	found, err := alice.FindMeetingSpeaker(ctx, m1.ID, s1.ID)
	requireMeetingNoErr(t, err, "find speaker")
	if found == nil || found.ID != s1.ID {
		t.Fatalf("find speaker = %#v", found)
	}
	if got, err := bob.FindMeetingSpeaker(ctx, m1.ID, s1.ID); err != nil || got != nil {
		t.Fatalf("bob find speaker = %#v, %v", got, err)
	}
	if got, err := alice.FindMeetingSpeaker(ctx, m2.ID, s1.ID); err != nil || got != nil {
		t.Fatalf("find speaker wrong meeting = %#v, %v", got, err)
	}
	if got, err := alice.FindMeetingSpeaker(ctx, m1.ID, "not-a-uuid"); err != nil || got != nil {
		t.Fatalf("find speaker bad id = %#v, %v", got, err)
	}

	listed, err := alice.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: m1.ID})
	requireMeetingNoErr(t, err, "list speakers")
	if listed.Total != 3 || len(listed.Items) != 3 ||
		listed.Items[0].ID != s1.ID || listed.Items[1].ID != s2.ID || listed.Items[2].ID != s3.ID {
		t.Fatalf("speaker list = %#v", listed)
	}
	page, err := alice.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: m1.ID, Limit: 1, Offset: 1})
	requireMeetingNoErr(t, err, "list speakers page")
	if page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != s2.ID {
		t.Fatalf("speaker page = %#v", page)
	}
	if _, err := alice.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: m1.ID, Limit: store.MaxSpeakerPageSize + 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("speaker limit overflow error = %v", err)
	}
	if _, err := bob.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: m1.ID}); !errors.Is(err, store.ErrMeetingNotFound) {
		t.Fatalf("bob list speakers error = %v", err)
	}
	if _, err := alice.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: "00000000-0000-0000-0000-000000000099"}); !errors.Is(err, store.ErrMeetingNotFound) {
		t.Fatalf("missing meeting list speakers error = %v", err)
	}

	// Speaker update.
	advance()
	updated, err := alice.UpdateMeetingSpeaker(ctx, m1.ID, s1.ID, store.MeetingSpeakerUpdate{
		Label:       store.SetOptional("Host"),
		DisplayName: store.SetOptional(ptr("  Host Name  ")),
	})
	requireMeetingNoErr(t, err, "update speaker")
	if updated == nil || updated.Label != "Host" || updated.DisplayName == nil || *updated.DisplayName != "Host Name" {
		t.Fatalf("updated speaker = %#v", updated)
	}
	if _, err := alice.UpdateMeetingSpeaker(ctx, m1.ID, s1.ID, store.MeetingSpeakerUpdate{Label: store.SetOptional("S2")}); !errors.Is(err, store.ErrMeetingSpeakerLabelConflict) {
		t.Fatalf("speaker rename conflict error = %v", err)
	}
	cleared, err := alice.UpdateMeetingSpeaker(ctx, m1.ID, s1.ID, store.MeetingSpeakerUpdate{
		DisplayName: store.ClearOptional[*string](),
	})
	requireMeetingNoErr(t, err, "clear speaker display name")
	if cleared == nil || cleared.DisplayName != nil {
		t.Fatalf("cleared speaker = %#v", cleared)
	}
	if got, err := bob.UpdateMeetingSpeaker(ctx, m1.ID, s1.ID, store.MeetingSpeakerUpdate{Label: store.SetOptional("Hack")}); err != nil || got != nil {
		t.Fatalf("bob update speaker = %#v, %v", got, err)
	}
	if got, err := alice.UpdateMeetingSpeaker(ctx, m1.ID, "00000000-0000-0000-0000-000000000099", store.MeetingSpeakerUpdate{Label: store.SetOptional("Missing")}); err != nil || got != nil {
		t.Fatalf("update missing speaker = %#v, %v", got, err)
	}

	// Segment create validation.
	baseSegment := store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, Source: "realtime", Seq: 0, StartMs: 0, EndMs: 1000, Text: "hello", SpeakerLabel: ptr("S1"),
	}
	bad := baseSegment
	bad.EndMs = -1
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative end error = %v", err)
	}
	bad = baseSegment
	bad.EndMs = 999
	bad.StartMs = 1000
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("end before start error = %v", err)
	}
	bad = baseSegment
	bad.Source = "draft"
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad source error = %v", err)
	}
	bad = baseSegment
	bad.Seq = -1
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative seq error = %v", err)
	}
	bad = baseSegment
	bad.Text = string(make([]rune, core.MaxMeetingSegmentTextLen+1))
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long text error = %v", err)
	}
	bad = baseSegment
	bad.SpeakerLabel = nil
	bad.SpeakerID = ptr(s2.ID)
	bad.SpeakerLabel = ptr("S2")
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("both speaker refs error = %v", err)
	}
	bad = baseSegment
	bad.SpeakerLabel = ptr("   ")
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank speaker label error = %v", err)
	}
	bad = baseSegment
	bad.SpeakerLabel = nil
	bad.SpeakerID = ptr("not-a-uuid")
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bad speaker id error = %v", err)
	}
	// Speaker from another meeting is rejected.
	if _, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m2.ID, Source: "realtime", Seq: 0, StartMs: 0, EndMs: 1, Text: "x",
	}); err != nil {
		t.Fatalf("seed m2 segment: %v", err)
	}
	m2Speakers, err := alice.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: m2.ID})
	requireMeetingNoErr(t, err, "list m2 speakers")
	if len(m2Speakers.Items) != 0 {
		t.Fatalf("m2 speakers = %#v", m2Speakers)
	}
	foreignSpeaker, err := alice.CreateMeetingSpeaker(ctx, store.CreateMeetingSpeakerInput{MeetingID: m2.ID, Label: "Other"})
	requireMeetingNoErr(t, err, "create m2 speaker")
	bad = baseSegment
	bad.SpeakerLabel = nil
	bad.SpeakerID = ptr(foreignSpeaker.ID)
	if _, err := alice.CreateMeetingSegment(ctx, bad); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign meeting speaker error = %v", err)
	}
	if got, err := bob.CreateMeetingSegment(ctx, baseSegment); err != nil || got != nil {
		t.Fatalf("bob create segment = %#v, %v", got, err)
	}

	// Create with existing speaker id.
	created, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, ID: "22222222-2222-4222-8222-222222222222", Source: "realtime", Seq: 10,
		SpeakerID: ptr(s2.ID), StartMs: 500, EndMs: 1500, Text: "by speaker id",
	})
	requireMeetingNoErr(t, err, "create segment with speaker id")
	if created == nil || created.ID != "22222222-2222-4222-8222-222222222222" || created.SpeakerID == nil ||
		*created.SpeakerID != s2.ID || created.Seq != 10 {
		t.Fatalf("created segment = %#v", created)
	}
	if _, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, ID: created.ID, Source: "realtime", Seq: 11, StartMs: 0, EndMs: 1, Text: "dup id",
	}); !errors.Is(err, store.ErrMeetingSegmentIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate segment id error = %v", err)
	}
	if _, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, Source: "realtime", Seq: 10, StartMs: 0, EndMs: 1, Text: "dup seq",
	}); !errors.Is(err, store.ErrMeetingSegmentSeqConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate segment seq error = %v", err)
	}

	// Append batch: duplicate key last wins, retry updates instead of duplicating.
	advance()
	appended, err := alice.AppendMeetingSegments(ctx, m1.ID, []store.AppendMeetingSegmentInput{
		{Source: "realtime", Seq: 1, StartMs: 1000, EndMs: 2000, Text: "first", SpeakerLabel: ptr("S1")},
		{Source: "realtime", Seq: 2, StartMs: 2000, EndMs: 3000, Text: "second", SpeakerLabel: ptr("S3")},
		{Source: "realtime", Seq: 1, StartMs: 1000, EndMs: 2500, Text: "first replacement", SpeakerLabel: ptr("S1")},
		{Source: "refine", Seq: 0, StartMs: 0, EndMs: 4000, Text: "refined", SpeakerLabel: ptr("Host")},
	})
	requireMeetingNoErr(t, err, "append segments")
	if len(appended) != 4 {
		t.Fatalf("append count = %d", len(appended))
	}
	if appended[0].ID != appended[2].ID || appended[0].Text != "first replacement" || appended[0].EndMs != 2500 {
		t.Fatalf("duplicate key in batch did not collapse: %#v vs %#v", appended[0], appended[2])
	}
	if appended[1].Text != "second" || appended[3].Source != "refine" {
		t.Fatalf("append order mismatch: %#v", appended)
	}
	// Retry append same (source, seq) updates the stored row.
	advance()
	retried, err := alice.AppendMeetingSegments(ctx, m1.ID, []store.AppendMeetingSegmentInput{
		{Source: "realtime", Seq: 2, StartMs: 2100, EndMs: 3200, Text: "second updated", SpeakerLabel: ptr("S3")},
	})
	requireMeetingNoErr(t, err, "append retry")
	if len(retried) != 1 || retried[0].ID != appended[1].ID || retried[0].Text != "second updated" ||
		retried[0].StartMs != 2100 || retried[0].EndMs != 3200 {
		t.Fatalf("append retry = %#v", retried)
	}
	empty, err := alice.AppendMeetingSegments(ctx, m1.ID, nil)
	requireMeetingNoErr(t, err, "append empty")
	if empty == nil || len(empty) != 0 {
		t.Fatalf("append empty = %#v", empty)
	}
	tooMany := make([]store.AppendMeetingSegmentInput, core.MaxMeetingSegmentsPerAppend+1)
	for i := range tooMany {
		tooMany[i] = store.AppendMeetingSegmentInput{
			Source: "realtime", Seq: 1000 + i, StartMs: 0, EndMs: 1, Text: "x",
		}
	}
	if _, err := alice.AppendMeetingSegments(ctx, m1.ID, tooMany); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("append too many error = %v", err)
	}
	if got, err := bob.AppendMeetingSegments(ctx, m1.ID, []store.AppendMeetingSegmentInput{
		{Source: "realtime", Seq: 99, StartMs: 0, EndMs: 1, Text: "bob"},
	}); err != nil || got != nil {
		t.Fatalf("bob append = %#v, %v", got, err)
	}
	if got, err := alice.AppendMeetingSegments(ctx, "00000000-0000-0000-0000-000000000099", []store.AppendMeetingSegmentInput{
		{Source: "realtime", Seq: 0, StartMs: 0, EndMs: 1, Text: "missing"},
	}); err != nil || got != nil {
		t.Fatalf("append missing meeting = %#v, %v", got, err)
	}

	// Speaker auto-created by labels and reused.
	speakers, err := alice.QueryMeetingSpeakers(ctx, store.QueryMeetingSpeakersParams{MeetingID: m1.ID})
	requireMeetingNoErr(t, err, "list speakers after append")
	labels := map[string]int{}
	for _, item := range speakers.Items {
		labels[item.Label]++
	}
	for _, label := range []string{"Host", "S2", "A0", "S3"} {
		if labels[label] != 1 {
			t.Fatalf("speaker label %q count = %d in %#v", label, labels[label], labels)
		}
	}
	if labels["S1"] != 1 {
		t.Fatalf("append should create label S1 once after rename: %#v", labels)
	}

	// List segments: filters, ordering, pagination.
	allSegs, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID})
	requireMeetingNoErr(t, err, "list segments")
	if allSegs.Total != 4 || len(allSegs.Items) != 4 {
		t.Fatalf("all segments = total %d len %d", allSegs.Total, len(allSegs.Items))
	}
	wantOrder := []string{"refined", "by speaker id", "first replacement", "second updated"}
	for i, want := range wantOrder {
		if allSegs.Items[i].Text != want {
			t.Fatalf("segment order[%d] = %q, want %q", i, allSegs.Items[i].Text, want)
		}
	}
	refineSegs, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID, Source: ptr("refine")})
	requireMeetingNoErr(t, err, "list refine segments")
	if refineSegs.Total != 1 || refineSegs.Items[0].Text != "refined" {
		t.Fatalf("refine segments = %#v", refineSegs)
	}
	bySpeaker, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID, SpeakerID: ptr(s2.ID)})
	requireMeetingNoErr(t, err, "list speaker segments")
	if bySpeaker.Total != 1 || bySpeaker.Items[0].ID != created.ID {
		t.Fatalf("speaker segments = %#v", bySpeaker)
	}
	segPage, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID, Limit: 2, Offset: 1})
	requireMeetingNoErr(t, err, "list segment page")
	if segPage.Total != 4 || len(segPage.Items) != 2 {
		t.Fatalf("segment page = %#v", segPage)
	}
	if _, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID, SpeakerID: ptr("bad")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad speaker filter error = %v", err)
	}
	if _, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID, Limit: store.MaxSegmentPageSize + 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("segment limit overflow error = %v", err)
	}
	if _, err := bob.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m1.ID}); !errors.Is(err, store.ErrMeetingNotFound) {
		t.Fatalf("bob list segments error = %v", err)
	}
	if got, err := alice.FindMeetingSegment(ctx, m1.ID, created.ID); err != nil || got == nil || got.ID != created.ID {
		t.Fatalf("find segment = %#v, %v", got, err)
	}
	if got, err := bob.FindMeetingSegment(ctx, m1.ID, created.ID); err != nil || got != nil {
		t.Fatalf("bob find segment = %#v, %v", got, err)
	}
	if got, err := alice.FindMeetingSegment(ctx, m2.ID, created.ID); err != nil || got != nil {
		t.Fatalf("find segment wrong meeting = %#v, %v", got, err)
	}

	// Update segments: timing/text/speaker and clearing speaker.
	advance()
	segUpdated, err := alice.UpdateMeetingSegment(ctx, m1.ID, created.ID, store.MeetingSegmentUpdate{
		StartMs:   store.SetOptional(600),
		EndMs:     store.SetOptional(1600),
		Text:      store.SetOptional("updated text"),
		SpeakerID: store.SetOptional(ptr(s3.ID)),
	})
	requireMeetingNoErr(t, err, "update segment")
	if segUpdated == nil || segUpdated.StartMs != 600 || segUpdated.EndMs != 1600 ||
		segUpdated.Text != "updated text" || segUpdated.SpeakerID == nil || *segUpdated.SpeakerID != s3.ID {
		t.Fatalf("updated segment = %#v", segUpdated)
	}
	if _, err := alice.UpdateMeetingSegment(ctx, m1.ID, created.ID, store.MeetingSegmentUpdate{
		StartMs: store.SetOptional(2000),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update segment invalid timing error = %v", err)
	}
	if _, err := alice.UpdateMeetingSegment(ctx, m1.ID, created.ID, store.MeetingSegmentUpdate{
		SpeakerID: store.SetOptional(ptr(foreignSpeaker.ID)),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("update segment foreign speaker error = %v", err)
	}
	if _, err := alice.UpdateMeetingSegment(ctx, m1.ID, created.ID, store.MeetingSegmentUpdate{
		Text: store.SetOptional(string(make([]rune, core.MaxMeetingSegmentTextLen+1))),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update segment long text error = %v", err)
	}
	clearedSegment, err := alice.UpdateMeetingSegment(ctx, m1.ID, created.ID, store.MeetingSegmentUpdate{
		SpeakerID: store.ClearOptional[*string](),
	})
	requireMeetingNoErr(t, err, "clear segment speaker")
	if clearedSegment == nil || clearedSegment.SpeakerID != nil {
		t.Fatalf("cleared segment speaker = %#v", clearedSegment)
	}
	if got, err := bob.UpdateMeetingSegment(ctx, m1.ID, created.ID, store.MeetingSegmentUpdate{Text: store.SetOptional("hack")}); err != nil || got != nil {
		t.Fatalf("bob update segment = %#v, %v", got, err)
	}
	if got, err := alice.UpdateMeetingSegment(ctx, m1.ID, "00000000-0000-0000-0000-000000000099", store.MeetingSegmentUpdate{Text: store.SetOptional("x")}); err != nil || got != nil {
		t.Fatalf("update missing segment = %#v, %v", got, err)
	}

	// Deleting a speaker clears speaker_id on its segments via FK.
	linked, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, Source: "realtime", Seq: 20, SpeakerID: ptr(s3.ID), StartMs: 0, EndMs: 10, Text: "linked",
	})
	requireMeetingNoErr(t, err, "create linked segment")
	if linked == nil || linked.SpeakerID == nil || *linked.SpeakerID != s3.ID {
		t.Fatalf("linked segment = %#v", linked)
	}
	if got, err := bob.DeleteMeetingSpeaker(ctx, m1.ID, s3.ID); err != nil || got != nil {
		t.Fatalf("bob delete speaker = %#v, %v", got, err)
	}
	deletedSpeaker, err := alice.DeleteMeetingSpeaker(ctx, m1.ID, s3.ID)
	requireMeetingNoErr(t, err, "delete speaker")
	if deletedSpeaker == nil || deletedSpeaker.ID != s3.ID {
		t.Fatalf("deleted speaker = %#v", deletedSpeaker)
	}
	if again, err := alice.DeleteMeetingSpeaker(ctx, m1.ID, s3.ID); err != nil || again != nil {
		t.Fatalf("delete speaker again = %#v, %v", again, err)
	}
	afterDelete, err := alice.FindMeetingSegment(ctx, m1.ID, linked.ID)
	requireMeetingNoErr(t, err, "find linked segment after speaker delete")
	if afterDelete == nil || afterDelete.SpeakerID != nil {
		t.Fatalf("linked segment speaker after delete = %#v", afterDelete)
	}

	// Delete segment.
	if got, err := bob.DeleteMeetingSegment(ctx, m1.ID, linked.ID); err != nil || got != nil {
		t.Fatalf("bob delete segment = %#v, %v", got, err)
	}
	deletedSegment, err := alice.DeleteMeetingSegment(ctx, m1.ID, linked.ID)
	requireMeetingNoErr(t, err, "delete segment")
	if deletedSegment == nil || deletedSegment.ID != linked.ID {
		t.Fatalf("deleted segment = %#v", deletedSegment)
	}
	if again, err := alice.DeleteMeetingSegment(ctx, m1.ID, linked.ID); err != nil || again != nil {
		t.Fatalf("delete segment again = %#v, %v", again, err)
	}
	if found, err := alice.FindMeetingSegment(ctx, m1.ID, linked.ID); err != nil || found != nil {
		t.Fatalf("find deleted segment = %#v, %v", found, err)
	}
}

func TestMeetingStoreMinutesSaveUpdateVersionListDelete(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clockNow := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	advance := func() { clockNow = clockNow.Add(time.Minute) }
	alice := newMeetingStoreFor("alice", nil, &clockNow)
	bob := newMeetingStoreFor("bob", nil, &clockNow)

	m1, err := alice.CreateMeeting(ctx, baseMeetingInput("Minutes One"))
	requireMeetingNoErr(t, err, "create m1")
	m2, err := alice.CreateMeeting(ctx, baseMeetingInput("Minutes Two"))
	requireMeetingNoErr(t, err, "create m2")
	bobMeeting, err := bob.CreateMeeting(ctx, baseMeetingInput("Bob Meeting"))
	requireMeetingNoErr(t, err, "create bob meeting")

	segRealtime, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, Source: "realtime", Seq: 0, StartMs: 0, EndMs: 1000, Text: "hello",
	})
	requireMeetingNoErr(t, err, "create realtime segment")
	segRefine, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m1.ID, Source: "refine", Seq: 0, StartMs: 0, EndMs: 1000, Text: "hello refined",
	})
	requireMeetingNoErr(t, err, "create refine segment")
	otherSegment, err := alice.CreateMeetingSegment(ctx, store.CreateMeetingSegmentInput{
		MeetingID: m2.ID, Source: "realtime", Seq: 0, StartMs: 0, EndMs: 1, Text: "other",
	})
	requireMeetingNoErr(t, err, "create other segment")

	insertDocumentRow(t, documentFixture{ID: "doc_alice", UserID: "alice"})
	insertDocumentRow(t, documentFixture{ID: "doc_bob", UserID: "bob"})
	insertDocumentRow(t, documentFixture{ID: "doc_trashed", UserID: "alice", IsDeleted: boolPtr(true)})
	insertDocumentRow(t, documentFixture{
		ID: "doc_share", UserID: "alice", Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})

	if found, err := alice.FindMeetingMinutes(ctx, m1.ID); err != nil || found != nil {
		t.Fatalf("initial find minutes = %#v, %v", found, err)
	}

	// Validation errors.
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Chapters: store.SetOptional([]core.MeetingChapter{{StartMs: 10, EndMs: 5, Title: "bad"}}),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid chapter error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Decisions: store.SetOptional([]core.MeetingDecision{{Text: ""}}),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid decision error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		ActionItems: store.SetOptional([]core.MeetingActionItem{{ID: "a", Text: "x", Status: "bad"}}),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid action item error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Keywords: store.SetOptional([]string{""}),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty keyword error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(ptr(string(make([]rune, core.MaxMeetingSummaryLen+1)))),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long summary error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Model: store.SetOptional(ptr(string(make([]rune, core.MaxMeetingModelLen+1)))),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("long model error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		DocumentID: store.SetOptional(ptr("   ")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank document id error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		DocumentID: store.SetOptional(ptr("doc_bob")),
	}); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("foreign document error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		DocumentID: store.SetOptional(ptr("doc_trashed")),
	}); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("trashed document error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		DocumentID: store.SetOptional(ptr("doc_share")),
	}); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("agentShare document error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Chapters: store.SetOptional([]core.MeetingChapter{{
			StartMs: 0, EndMs: 1000, Title: "c", SegmentIDs: []string{otherSegment.ID},
		}}),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign cited segment error = %v", err)
	}
	if _, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Decisions: store.SetOptional([]core.MeetingDecision{{
			Text: "d", SegmentIDs: []string{"not-a-segment"},
		}}),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("unknown cited segment error = %v", err)
	}
	if got, err := bob.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{}); err != nil || got != nil {
		t.Fatalf("bob save minutes = %#v, %v", got, err)
	}
	if got, err := alice.SaveMeetingMinutes(ctx, "00000000-0000-0000-0000-000000000099", store.MeetingMinutesPatch{}); err != nil || got != nil {
		t.Fatalf("missing meeting save minutes = %#v, %v", got, err)
	}

	// Save creates minutes with all fields.
	advance()
	summary := "Weekly summary"
	model := "openai/gpt-5-mini"
	saveOne, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(&summary),
		Chapters: store.SetOptional([]core.MeetingChapter{{
			StartMs: 0, EndMs: 1000, Title: " Intro ", SegmentIDs: []string{segRealtime.ID, segRefine.ID},
		}}),
		Decisions: store.SetOptional([]core.MeetingDecision{{
			Text: "Ship it", SegmentIDs: []string{segRefine.ID},
		}}),
		ActionItems: store.SetOptional([]core.MeetingActionItem{{
			ID: "item-1", Text: "Do the thing", Status: "suggested",
			SegmentIDs: []string{segRealtime.ID}, AssigneeHint: ptr("Alice"),
		}}),
		Keywords:   store.SetOptional([]string{"ship", "weekly"}),
		DocumentID: store.SetOptional(ptr("doc_alice")),
		Model:      store.SetOptional(&model),
	})
	requireMeetingNoErr(t, err, "save minutes")
	if saveOne == nil || saveOne.Minutes == nil || saveOne.Meeting == nil {
		t.Fatalf("saveOne = %#v", saveOne)
	}
	minutes := saveOne.Minutes
	firstUpdatedAt := minutes.UpdatedAt
	if minutes.ID == "" || minutes.MeetingID != m1.ID || minutes.Summary == nil || *minutes.Summary != summary ||
		len(minutes.Chapters) != 1 || minutes.Chapters[0].Title != "Intro" ||
		len(minutes.Chapters[0].SegmentIDs) != 2 || len(minutes.Decisions) != 1 ||
		len(minutes.ActionItems) != 1 || minutes.ActionItems[0].Status != "suggested" ||
		len(minutes.Keywords) != 2 || minutes.DocumentID == nil || *minutes.DocumentID != "doc_alice" ||
		minutes.Model == nil || *minutes.Model != model {
		t.Fatalf("saved minutes = %#v", minutes)
	}

	// Partial save preserves omitted fields and bumps updated_at.
	advance()
	saveTwo, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(ptr("Updated summary")),
	})
	requireMeetingNoErr(t, err, "partial save minutes")
	if saveTwo.Minutes.ID != minutes.ID || saveTwo.Minutes.Summary == nil || *saveTwo.Minutes.Summary != "Updated summary" ||
		len(saveTwo.Minutes.Chapters) != 1 || len(saveTwo.Minutes.Decisions) != 1 ||
		len(saveTwo.Minutes.ActionItems) != 1 || len(saveTwo.Minutes.Keywords) != 2 ||
		saveTwo.Minutes.DocumentID == nil || *saveTwo.Minutes.DocumentID != "doc_alice" ||
		saveTwo.Minutes.Model == nil || *saveTwo.Minutes.Model != model ||
		!saveTwo.Minutes.UpdatedAt.After(firstUpdatedAt) {
		t.Fatalf("partial save minutes = %#v", saveTwo.Minutes)
	}
	// Clearing nullable fields and lists.
	advance()
	clearedSave, err := alice.SaveMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Summary:    store.ClearOptional[*string](),
		DocumentID: store.ClearOptional[*string](),
		Model:      store.ClearOptional[*string](),
		Keywords:   store.SetOptional([]string{}),
	})
	requireMeetingNoErr(t, err, "clear minutes fields")
	if clearedSave.Minutes.Summary != nil || clearedSave.Minutes.DocumentID != nil ||
		clearedSave.Minutes.Model != nil || len(clearedSave.Minutes.Keywords) != 0 {
		t.Fatalf("cleared minutes = %#v", clearedSave.Minutes)
	}

	// Update minutes with optimistic concurrency on updated_at.
	current := clearedSave.Minutes
	staleVersion := current.UpdatedAt
	advance()
	updateSummary := "CAS updated"
	updatedMinutes, err := alice.UpdateMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(&updateSummary),
	}, &staleVersion)
	requireMeetingNoErr(t, err, "update minutes with expected version")
	if updatedMinutes == nil || updatedMinutes.Summary == nil || *updatedMinutes.Summary != updateSummary ||
		!updatedMinutes.UpdatedAt.After(staleVersion) || len(updatedMinutes.Chapters) != 1 {
		t.Fatalf("updated minutes = %#v", updatedMinutes)
	}
	if _, err := alice.UpdateMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(ptr("stale write")),
	}, &staleVersion); !errors.Is(err, store.ErrMeetingMinutesVersionConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("stale minutes update error = %v", err)
	}
	latestVersion := updatedMinutes.UpdatedAt
	advance()
	emptyUpdate, err := alice.UpdateMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{}, &latestVersion)
	requireMeetingNoErr(t, err, "empty minutes update")
	if emptyUpdate == nil || !emptyUpdate.UpdatedAt.After(latestVersion) || emptyUpdate.Summary == nil || *emptyUpdate.Summary != updateSummary {
		t.Fatalf("empty minutes update = %#v", emptyUpdate)
	}
	if _, err := alice.UpdateMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		Chapters: store.SetOptional([]core.MeetingChapter{{StartMs: 5, EndMs: 1, Title: "bad"}}),
	}, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update invalid patch error = %v", err)
	}
	if _, err := alice.UpdateMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{
		DocumentID: store.SetOptional(ptr("doc_bob")),
	}, nil); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("update foreign document error = %v", err)
	}
	// Update requires existing minutes.
	if got, err := alice.UpdateMeetingMinutes(ctx, m2.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(ptr("none")),
	}, nil); err != nil || got != nil {
		t.Fatalf("update missing minutes = %#v, %v", got, err)
	}
	if got, err := bob.UpdateMeetingMinutes(ctx, m1.ID, store.MeetingMinutesPatch{}, nil); err != nil || got != nil {
		t.Fatalf("bob update minutes = %#v, %v", got, err)
	}

	// List minutes across visible meetings with filters and pagination.
	advance()
	_, err = alice.SaveMeetingMinutes(ctx, m2.ID, store.MeetingMinutesPatch{
		Summary:    store.SetOptional(ptr("Second meeting")),
		DocumentID: store.SetOptional(ptr("doc_alice")),
	})
	requireMeetingNoErr(t, err, "save minutes m2")
	advance()
	_, err = bob.SaveMeetingMinutes(ctx, bobMeeting.ID, store.MeetingMinutesPatch{
		Summary: store.SetOptional(ptr("Bob's minutes")),
	})
	requireMeetingNoErr(t, err, "save bob minutes")

	list, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{})
	requireMeetingNoErr(t, err, "list minutes")
	if list.Total != 2 || len(list.Items) != 2 || list.Items[0].MeetingID != m2.ID || list.Items[1].MeetingID != m1.ID {
		t.Fatalf("list minutes = %#v", list)
	}
	byMeeting, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{MeetingID: &m1.ID})
	requireMeetingNoErr(t, err, "list minutes by meeting")
	if byMeeting.Total != 1 || byMeeting.Items[0].MeetingID != m1.ID {
		t.Fatalf("minutes by meeting = %#v", byMeeting)
	}
	byDocument, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{DocumentID: ptr("doc_alice")})
	requireMeetingNoErr(t, err, "list minutes by document")
	if byDocument.Total != 1 || byDocument.Items[0].MeetingID != m2.ID {
		t.Fatalf("minutes by document = %#v", byDocument)
	}
	page, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{Limit: 1, Offset: 1})
	requireMeetingNoErr(t, err, "list minutes page")
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].MeetingID != m1.ID {
		t.Fatalf("minutes page = %#v", page)
	}
	hidden, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{MeetingID: &bobMeeting.ID})
	requireMeetingNoErr(t, err, "list minutes hidden meeting")
	if hidden.Total != 0 || len(hidden.Items) != 0 {
		t.Fatalf("hidden meeting minutes = %#v", hidden)
	}
	if _, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{MeetingID: ptr("bad")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad meeting filter error = %v", err)
	}
	if _, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{DocumentID: ptr(" ")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank document filter error = %v", err)
	}
	if _, err := alice.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{Limit: store.MaxMinutesPageSize + 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("minutes limit overflow error = %v", err)
	}
	bobList, err := bob.QueryMeetingMinutes(ctx, store.QueryMeetingMinutesParams{})
	requireMeetingNoErr(t, err, "bob list minutes")
	if bobList.Total != 1 || bobList.Items[0].MeetingID != bobMeeting.ID {
		t.Fatalf("bob list minutes = %#v", bobList)
	}
	if got, err := alice.FindMeetingMinutes(ctx, m1.ID); err != nil || got == nil || got.MeetingID != m1.ID {
		t.Fatalf("find minutes = %#v, %v", got, err)
	}
	if got, err := bob.FindMeetingMinutes(ctx, m1.ID); err != nil || got != nil {
		t.Fatalf("bob find alice minutes = %#v, %v", got, err)
	}
	if got, err := alice.FindMeetingMinutes(ctx, m2.ID); err != nil || got == nil || got.DocumentID == nil {
		t.Fatalf("find m2 minutes = %#v, %v", got, err)
	}
	if got, err := alice.FindMeetingMinutes(ctx, "not-a-uuid"); err != nil || got != nil {
		t.Fatalf("find minutes bad id = %#v, %v", got, err)
	}

	// Delete minutes (idempotent row delete; meeting stays).
	if _, err := bob.DeleteMeetingMinutes(ctx, m1.ID); !errors.Is(err, store.ErrMeetingNotFound) {
		t.Fatalf("bob delete alice minutes error = %v", err)
	}
	if _, err := alice.DeleteMeetingMinutes(ctx, "00000000-0000-0000-0000-000000000099"); !errors.Is(err, store.ErrMeetingNotFound) {
		t.Fatalf("delete missing meeting minutes error = %v", err)
	}
	deleted, err := alice.DeleteMeetingMinutes(ctx, m1.ID)
	requireMeetingNoErr(t, err, "delete minutes")
	if deleted != 1 {
		t.Fatalf("delete minutes count = %d", deleted)
	}
	deletedAgain, err := alice.DeleteMeetingMinutes(ctx, m1.ID)
	requireMeetingNoErr(t, err, "delete minutes again")
	if deletedAgain != 0 {
		t.Fatalf("delete minutes again count = %d", deletedAgain)
	}
	if got, err := alice.FindMeetingMinutes(ctx, m1.ID); err != nil || got != nil {
		t.Fatalf("find deleted minutes = %#v, %v", got, err)
	}
	if got, err := alice.FindMeetingByID(ctx, m1.ID); err != nil || got == nil {
		t.Fatalf("meeting should remain after minutes delete: %#v, %v", got, err)
	}
}
