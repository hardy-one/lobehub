package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func insertMeetingMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func insertMeetingFile(t *testing.T, id, userID string, workspaceID *string, fileType string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url)
		VALUES ($1, $2, $3, $4, 'recording.webm', 2048, $5)`,
		id, userID, ws, fileType, "meetings/"+id+".webm")
}

func newMeetingStoreFor(userID string, workspaceID *string, clock *time.Time) *store.MeetingStore {
	opts := store.MeetingStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
	}
	if clock != nil {
		opts.Clock = func() time.Time { return *clock }
	}
	return store.NewMeetingStore(testDB, opts)
}

func baseMeetingInput(title string) store.CreateMeetingInput {
	return store.CreateMeetingInput{
		Title:            title,
		Platform:         "web",
		RealtimeProvider: "cloud",
		RefineProvider:   "cloud",
	}
}

func requireMeetingNoErr(t *testing.T, err error, context string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", context, err)
	}
}

func TestMeetingStoreMeetingsCRUDScopePaginationLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertUser(t, "eve")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertMeetingMember(t, "ws1", "alice", "owner")
	insertMeetingMember(t, "ws1", "bob", "member")
	insertMeetingMember(t, "ws1", "dave", "viewer")
	insertMeetingMember(t, "ws2", "carol", "owner")

	ws1 := "ws1"
	clockNow := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	advance := func() { clockNow = clockNow.Add(time.Minute) }
	ctx := testContext(t)

	alice := newMeetingStoreFor("alice", nil, &clockNow)
	aliceWS := newMeetingStoreFor("alice", &ws1, &clockNow)
	bob := newMeetingStoreFor("bob", nil, &clockNow)
	bobWS := newMeetingStoreFor("bob", &ws1, &clockNow)
	daveWS := newMeetingStoreFor("dave", &ws1, &clockNow)
	eveWS := newMeetingStoreFor("eve", &ws1, &clockNow)
	carolWS2 := newMeetingStoreFor("carol", ptr("ws2"), &clockNow)

	// Creation validation.
	bad := baseMeetingInput("   ")
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank title error = %v", err)
	}
	bad = baseMeetingInput("x")
	bad.Platform = "mobile"
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad platform error = %v", err)
	}
	bad = baseMeetingInput("x")
	bad.RealtimeProvider = "bad"
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad realtime provider error = %v", err)
	}
	bad = baseMeetingInput("x")
	bad.RefineProvider = "bad"
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad refine provider error = %v", err)
	}
	bad = baseMeetingInput("x")
	bad.Language = ptr("fr")
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad language error = %v", err)
	}
	bad = baseMeetingInput("x")
	bad.Visibility = ptr("shared")
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad visibility error = %v", err)
	}
	bad = baseMeetingInput("x")
	bad.ID = "not-a-uuid"
	if _, err := alice.CreateMeeting(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad id error = %v", err)
	}
	if _, err := store.NewMeetingStore(nil, store.MeetingStoreOptions{UserID: "alice"}).CreateMeeting(ctx, baseMeetingInput("x")); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v", err)
	}

	// Personal meeting with explicit fields.
	startedAt := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	input := baseMeetingInput("  Personal Weekly  ")
	input.ID = "11111111-1111-4111-8111-111111111111"
	input.Language = ptr("zh")
	input.StartedAt = &startedAt
	m1, err := alice.CreateMeeting(ctx, input)
	requireMeetingNoErr(t, err, "create personal meeting")
	if m1.ID != input.ID || m1.UserID != "alice" || m1.WorkspaceID != nil ||
		m1.Title != "Personal Weekly" || m1.Status != "recording" || m1.Platform != "web" ||
		m1.RealtimeProvider != "cloud" || m1.RefineProvider != "cloud" || m1.Language != "zh" ||
		m1.Visibility != "private" || !m1.StartedAt.Equal(startedAt) || m1.EndedAt != nil ||
		m1.DurationMs != nil || m1.Error != nil {
		t.Fatalf("unexpected m1: %#v", m1)
	}
	// Duplicate explicit id conflicts.
	if _, err := alice.CreateMeeting(ctx, input); !errors.Is(err, store.ErrMeetingIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate meeting id error = %v", err)
	}
	advance()
	m2Input := baseMeetingInput("Second")
	m2Input.Platform = "desktop"
	m2Input.RealtimeProvider = "local"
	m2Input.RefineProvider = "local"
	m2Input.Language = ptr("en")
	m2Input.Visibility = ptr("public")
	m2, err := alice.CreateMeeting(ctx, m2Input)
	requireMeetingNoErr(t, err, "create m2")
	if m2.Language != "en" || m2.Visibility != "public" || m2.Platform != "desktop" {
		t.Fatalf("unexpected m2: %#v", m2)
	}
	advance()
	m3, err := aliceWS.CreateMeeting(ctx, baseMeetingInput("Workspace Private"))
	requireMeetingNoErr(t, err, "create m3")
	if m3.WorkspaceID == nil || *m3.WorkspaceID != "ws1" || m3.Visibility != "private" {
		t.Fatalf("unexpected m3: %#v", m3)
	}
	advance()
	m4Input := baseMeetingInput("Workspace Public")
	m4Input.Visibility = ptr("public")
	m4, err := aliceWS.CreateMeeting(ctx, m4Input)
	requireMeetingNoErr(t, err, "create m4")
	if m4.WorkspaceID == nil || *m4.WorkspaceID != "ws1" || m4.Visibility != "public" {
		t.Fatalf("unexpected m4: %#v", m4)
	}
	advance()
	m5Input := baseMeetingInput("Bob Public")
	m5Input.Platform = "desktop"
	m5Input.Visibility = ptr("public")
	m5, err := bobWS.CreateMeeting(ctx, m5Input)
	requireMeetingNoErr(t, err, "create m5")
	if m5.UserID != "bob" || m5.WorkspaceID == nil || *m5.WorkspaceID != "ws1" {
		t.Fatalf("unexpected m5: %#v", m5)
	}

	// Personal list ordering, filtering and pagination.
	result, err := alice.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list personal")
	if result.Total != 2 || len(result.Items) != 2 || result.Items[0].ID != m2.ID || result.Items[1].ID != m1.ID {
		t.Fatalf("personal list = total %d items %#v", result.Total, result.Items)
	}
	result, err = alice.QueryMeetings(ctx, store.QueryMeetingsParams{Limit: 1, Offset: 1})
	requireMeetingNoErr(t, err, "list personal page")
	if result.Total != 2 || len(result.Items) != 1 || result.Items[0].ID != m1.ID {
		t.Fatalf("personal page = total %d items %#v", result.Total, result.Items)
	}
	result, err = alice.QueryMeetings(ctx, store.QueryMeetingsParams{Platform: ptr("desktop")})
	requireMeetingNoErr(t, err, "list platform filter")
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].ID != m2.ID {
		t.Fatalf("platform filter = %#v", result)
	}
	if _, err := alice.QueryMeetings(ctx, store.QueryMeetingsParams{Limit: store.MaxMeetingPageSize + 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("limit overflow error = %v", err)
	}
	if _, err := alice.QueryMeetings(ctx, store.QueryMeetingsParams{Offset: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset error = %v", err)
	}
	if _, err := alice.QueryMeetings(ctx, store.QueryMeetingsParams{Status: ptr("bad")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad status filter error = %v", err)
	}

	// Workspace visibility and membership.
	result, err = aliceWS.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list ws alice")
	if result.Total != 3 || len(result.Items) != 3 ||
		result.Items[0].ID != m5.ID || result.Items[1].ID != m4.ID || result.Items[2].ID != m3.ID {
		t.Fatalf("alice ws list = %#v", result)
	}
	result, err = bobWS.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list ws bob")
	if result.Total != 2 || result.Items[0].ID != m5.ID || result.Items[1].ID != m4.ID {
		t.Fatalf("bob ws list = %#v", result)
	}
	result, err = daveWS.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list ws viewer")
	if result.Total != 2 || result.Items[0].ID != m5.ID || result.Items[1].ID != m4.ID {
		t.Fatalf("viewer ws list = %#v", result)
	}
	result, err = eveWS.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list ws non-member")
	if result.Total != 0 || len(result.Items) != 0 {
		t.Fatalf("non-member ws list = %#v", result)
	}
	result, err = aliceWS.QueryMeetings(ctx, store.QueryMeetingsParams{Visibility: ptr("private")})
	requireMeetingNoErr(t, err, "list ws private")
	if result.Total != 1 || result.Items[0].ID != m3.ID {
		t.Fatalf("private filter = %#v", result)
	}
	result, err = aliceWS.QueryMeetings(ctx, store.QueryMeetingsParams{Platform: ptr("desktop")})
	requireMeetingNoErr(t, err, "list ws platform")
	if result.Total != 1 || result.Items[0].ID != m5.ID {
		t.Fatalf("ws platform filter = %#v", result)
	}
	result, err = aliceWS.QueryMeetings(ctx, store.QueryMeetingsParams{Limit: 1, Offset: 1})
	requireMeetingNoErr(t, err, "list ws page")
	if result.Total != 3 || len(result.Items) != 1 || result.Items[0].ID != m4.ID {
		t.Fatalf("ws page = %#v", result)
	}
	result, err = carolWS2.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list ws2")
	if result.Total != 0 {
		t.Fatalf("ws2 list = %#v", result)
	}

	// Cross-scope reads.
	if found, err := bob.FindMeetingByID(ctx, m1.ID); err != nil || found != nil {
		t.Fatalf("bob personal find m1 = %#v, %v", found, err)
	}
	if found, err := aliceWS.FindMeetingByID(ctx, m1.ID); err != nil || found != nil {
		t.Fatalf("alice ws find personal = %#v, %v", found, err)
	}
	if found, err := alice.FindMeetingByID(ctx, m3.ID); err != nil || found != nil {
		t.Fatalf("alice personal find ws = %#v, %v", found, err)
	}
	if found, err := bobWS.FindMeetingByID(ctx, m3.ID); err != nil || found != nil {
		t.Fatalf("bob find private ws = %#v, %v", found, err)
	}
	if found, err := eveWS.FindMeetingByID(ctx, m4.ID); err != nil || found != nil {
		t.Fatalf("non-member find public ws = %#v, %v", found, err)
	}
	if found, err := bobWS.FindMeetingByID(ctx, m4.ID); err != nil || found == nil {
		t.Fatalf("bob find public ws = %#v, %v", found, err)
	}
	if found, err := bob.FindMeetingByID(ctx, "not-a-uuid"); err != nil || found != nil {
		t.Fatalf("malformed id find = %#v, %v", found, err)
	}

	// Permission/role guards.
	if _, err := daveWS.CreateMeeting(ctx, baseMeetingInput("viewer blocked")); !errors.Is(err, store.ErrMeetingForbidden) {
		t.Fatalf("viewer create error = %v", err)
	}
	if _, err := eveWS.CreateMeeting(ctx, baseMeetingInput("non-member blocked")); !errors.Is(err, store.ErrMeetingForbidden) {
		t.Fatalf("non-member create error = %v", err)
	}
	if _, err := bobWS.CreateMeeting(ctx, baseMeetingInput("workspace public")); err != nil {
		t.Fatalf("member create error = %v", err)
	}
	// Clean up bob's second meeting so later list assertions are not needed again.
	bobList, err := bobWS.QueryMeetings(ctx, store.QueryMeetingsParams{})
	requireMeetingNoErr(t, err, "list bob after create")
	if bobList.Total != 3 {
		t.Fatalf("bob list after create = %#v", bobList)
	}
	for _, item := range bobList.Items {
		if item.ID != m5.ID && item.UserID == "bob" {
			if del, delErr := bobWS.DeleteMeeting(ctx, item.ID); delErr != nil || del == nil {
				t.Fatalf("cleanup bob meeting: %#v, %v", del, delErr)
			}
		}
	}

	// Update/delete ownership.
	updated, err := aliceWS.UpdateMeeting(ctx, m4.ID, store.MeetingUpdate{
		Title:      store.SetOptional("  Updated Public  "),
		Visibility: store.SetOptional("private"),
	})
	requireMeetingNoErr(t, err, "update m4")
	if updated == nil || updated.Title != "Updated Public" || updated.Visibility != "private" {
		t.Fatalf("updated m4 = %#v", updated)
	}
	if got, err := bobWS.UpdateMeeting(ctx, m4.ID, store.MeetingUpdate{Title: store.SetOptional("hack")}); err != nil || got != nil {
		t.Fatalf("bob update alice meeting = %#v, %v", got, err)
	}
	if got, err := bobWS.DeleteMeeting(ctx, m4.ID); err != nil || got != nil {
		t.Fatalf("bob delete alice meeting = %#v, %v", got, err)
	}
	if _, err := aliceWS.UpdateMeeting(ctx, m4.ID, store.MeetingUpdate{Title: store.SetOptional(" ")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank update title error = %v", err)
	}
	if _, err := aliceWS.UpdateMeeting(ctx, m4.ID, store.MeetingUpdate{Visibility: store.SetOptional("bad")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad update visibility error = %v", err)
	}
	if got, err := aliceWS.UpdateMeeting(ctx, "00000000-0000-0000-0000-000000000099", store.MeetingUpdate{Title: store.SetOptional("missing")}); err != nil || got != nil {
		t.Fatalf("update missing = %#v, %v", got, err)
	}

	// Workspace local_audio_path redaction.
	publicM4, err := aliceWS.UpdateMeeting(ctx, m4.ID, store.MeetingUpdate{Visibility: store.SetOptional("public")})
	requireMeetingNoErr(t, err, "restore m4 public")
	if publicM4 == nil {
		t.Fatal("restore m4 returned nil")
	}
	localPath := "/Users/alice/Library/meetings/m4.wav"
	attached, err := aliceWS.AttachMeetingAudio(ctx, m4.ID, store.AttachMeetingAudioInput{LocalAudioPath: &localPath})
	requireMeetingNoErr(t, err, "attach local path")
	if attached == nil || attached.LocalAudioPath == nil || *attached.LocalAudioPath != localPath {
		t.Fatalf("attach local path = %#v", attached)
	}
	seenByBob, err := bobWS.FindMeetingByID(ctx, m4.ID)
	requireMeetingNoErr(t, err, "bob find m4")
	if seenByBob == nil || seenByBob.LocalAudioPath != nil {
		t.Fatalf("bob should not see local audio path: %#v", seenByBob)
	}
	seenByAlice, err := aliceWS.FindMeetingByID(ctx, m4.ID)
	requireMeetingNoErr(t, err, "alice find m4")
	if seenByAlice == nil || seenByAlice.LocalAudioPath == nil || *seenByAlice.LocalAudioPath != localPath {
		t.Fatalf("alice should see local audio path: %#v", seenByAlice)
	}

	// Detail defaults to realtime source for recording meetings.
	detail, err := aliceWS.GetMeetingDetail(ctx, m4.ID, nil)
	requireMeetingNoErr(t, err, "detail m4")
	if detail == nil || detail.Meeting.ID != m4.ID || detail.SegmentSource != "realtime" || detail.Minutes != nil {
		t.Fatalf("unexpected detail: %#v", detail)
	}
	if _, err := aliceWS.GetMeetingDetail(ctx, m4.ID, ptr("bad")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad detail source error = %v", err)
	}
	if missing, err := aliceWS.GetMeetingDetail(ctx, "00000000-0000-0000-0000-000000000099", nil); err != nil || missing != nil {
		t.Fatalf("missing detail = %#v, %v", missing, err)
	}
	if detailBob, err := bobWS.GetMeetingDetail(ctx, m4.ID, nil); err != nil || detailBob == nil || detailBob.Meeting.UserID != "alice" {
		t.Fatalf("bob detail readable public = %#v, %v", detailBob, err)
	}

	// Lifecycle and state transitions on one personal meeting.
	advance()
	m6, err := alice.CreateMeeting(ctx, baseMeetingInput("Lifecycle"))
	requireMeetingNoErr(t, err, "create lifecycle meeting")
	paused, err := alice.PauseMeeting(ctx, m6.ID)
	requireMeetingNoErr(t, err, "pause")
	if paused == nil || paused.Status != "paused" {
		t.Fatalf("pause = %#v", paused)
	}
	if _, err := alice.PauseMeeting(ctx, m6.ID); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("double pause error = %v", err)
	}
	if got, err := bob.FindMeetingByID(ctx, m6.ID); err != nil || got != nil {
		t.Fatalf("bob find alice lifecycle = %#v, %v", got, err)
	}
	if got, err := bob.PauseMeeting(ctx, m6.ID); err != nil || got != nil {
		t.Fatalf("bob pause alice meeting = %#v, %v", got, err)
	}
	resumed, err := alice.ResumeMeeting(ctx, m6.ID)
	requireMeetingNoErr(t, err, "resume")
	if resumed == nil || resumed.Status != "recording" {
		t.Fatalf("resume = %#v", resumed)
	}
	if _, err := alice.ResumeMeeting(ctx, m6.ID); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("resume from recording error = %v", err)
	}
	if _, err := alice.FinishMeeting(ctx, m6.ID, store.FinishMeetingInput{DurationMs: intPtr(-1)}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative duration error = %v", err)
	}
	endedAt := time.Date(2026, 2, 3, 5, 6, 7, 0, time.UTC)
	finished, err := alice.FinishMeeting(ctx, m6.ID, store.FinishMeetingInput{DurationMs: intPtr(75_000), EndedAt: &endedAt})
	requireMeetingNoErr(t, err, "finish")
	if finished == nil || finished.Status != "uploading" || finished.DurationMs == nil || *finished.DurationMs != 75_000 ||
		finished.EndedAt == nil || !finished.EndedAt.Equal(endedAt) {
		t.Fatalf("finish = %#v", finished)
	}
	if _, err := alice.FinishMeeting(ctx, m6.ID, store.FinishMeetingInput{}); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("double finish error = %v", err)
	}
	if _, err := alice.CompleteMeetingRefinement(ctx, m6.ID); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("complete refinement from uploading error = %v", err)
	}
	if _, err := alice.AttachMeetingAudio(ctx, m6.ID, store.AttachMeetingAudioInput{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("attach neither error = %v", err)
	}
	fileID := "audio-1"
	if _, err := alice.AttachMeetingAudio(ctx, m6.ID, store.AttachMeetingAudioInput{AudioFileID: &fileID, LocalAudioPath: &localPath}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("attach both error = %v", err)
	}
	insertMeetingFile(t, "audio-1", "alice", nil, "audio/webm")
	insertMeetingFile(t, "audio-pdf", "alice", nil, "application/pdf")
	insertMeetingFile(t, "audio-bob", "bob", nil, "audio/webm")
	if _, err := alice.AttachMeetingAudio(ctx, m6.ID, store.AttachMeetingAudioInput{AudioFileID: ptr("audio-pdf")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("attach non-audio error = %v", err)
	}
	if _, err := alice.AttachMeetingAudio(ctx, m6.ID, store.AttachMeetingAudioInput{AudioFileID: ptr("audio-bob")}); !errors.Is(err, store.ErrMeetingAudioNotFound) {
		t.Fatalf("attach foreign audio error = %v", err)
	}
	if _, err := alice.AttachMeetingAudio(ctx, m6.ID, store.AttachMeetingAudioInput{AudioFileID: ptr("audio-missing")}); !errors.Is(err, store.ErrMeetingAudioNotFound) {
		t.Fatalf("attach missing audio error = %v", err)
	}
	attachedAudio, err := alice.AttachMeetingAudio(ctx, m6.ID, store.AttachMeetingAudioInput{AudioFileID: ptr("audio-1")})
	requireMeetingNoErr(t, err, "attach audio file")
	if attachedAudio == nil || attachedAudio.Status != "transcribing" || attachedAudio.AudioFileID == nil ||
		*attachedAudio.AudioFileID != "audio-1" || attachedAudio.LocalAudioPath != nil {
		t.Fatalf("attach audio = %#v", attachedAudio)
	}

	// Refine lifecycle and detail source switching.
	realtimeSegs, err := alice.AppendMeetingSegments(ctx, m6.ID, []store.AppendMeetingSegmentInput{
		{Source: "realtime", Seq: 0, StartMs: 0, EndMs: 1000, Text: "draft one", SpeakerLabel: ptr("S1")},
	})
	requireMeetingNoErr(t, err, "append realtime")
	if len(realtimeSegs) != 1 {
		t.Fatalf("realtime append = %#v", realtimeSegs)
	}
	advance()
	completed, err := alice.CompleteMeetingRefine(ctx, m6.ID, []store.AppendMeetingSegmentInput{
		{Seq: 0, StartMs: 0, EndMs: 1000, Text: "refined one", SpeakerLabel: ptr("S1")},
		{Seq: 1, StartMs: 1000, EndMs: 2000, Text: "refined two", SpeakerLabel: ptr("S2")},
	}, nil)
	requireMeetingNoErr(t, err, "complete refine")
	if completed == nil || completed.Status != "ready" {
		t.Fatalf("complete refine = %#v", completed)
	}
	detail, err = alice.GetMeetingDetail(ctx, m6.ID, nil)
	requireMeetingNoErr(t, err, "detail after refine")
	if detail == nil || detail.SegmentSource != "refine" || len(detail.Segments) != 2 ||
		detail.Segments[0].Text != "refined one" || detail.Segments[1].Text != "refined two" {
		t.Fatalf("detail after refine = %#v", detail)
	}
	realtimeList, err := alice.QueryMeetingSegments(ctx, store.QueryMeetingSegmentsParams{MeetingID: m6.ID, Source: ptr("realtime")})
	requireMeetingNoErr(t, err, "list realtime segments")
	if realtimeList.Total != 1 || realtimeList.Items[0].Text != "draft one" {
		t.Fatalf("realtime list = %#v", realtimeList)
	}
	if _, err := alice.CompleteMeetingRefine(ctx, m6.ID, nil, nil); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("complete refine from ready error = %v", err)
	}
	if _, err := alice.CompleteMeetingRefine(ctx, m6.ID, nil, ptr("failed")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("complete refine invalid next error = %v", err)
	}
	// Re-run refine replaces old refine segments only.
	started, err := alice.StartMeetingRefine(ctx, m6.ID)
	requireMeetingNoErr(t, err, "start refine from ready")
	if started == nil || started.Status != "transcribing" {
		t.Fatalf("start refine = %#v", started)
	}
	replaced, err := alice.CompleteMeetingRefine(ctx, m6.ID, []store.AppendMeetingSegmentInput{
		{Seq: 0, StartMs: 0, EndMs: 500, Text: "refined replacement"},
	}, nil)
	requireMeetingNoErr(t, err, "complete refine replacement")
	if replaced == nil || replaced.Status != "ready" {
		t.Fatalf("replacement = %#v", replaced)
	}
	detail, err = alice.GetMeetingDetail(ctx, m6.ID, nil)
	requireMeetingNoErr(t, err, "detail replaced")
	if detail == nil || len(detail.Segments) != 1 || detail.Segments[0].Text != "refined replacement" {
		t.Fatalf("detail replaced = %#v", detail)
	}
	// Fail refine, then retry and advance to summarizing.
	if _, err := alice.StartMeetingRefine(ctx, m6.ID); err != nil {
		t.Fatalf("start refine retry: %v", err)
	}
	errMsg := "provider timeout"
	failed, err := alice.FailMeetingRefine(ctx, m6.ID, &core.MeetingError{
		Code: "provider_unavailable", Stage: "refine", Message: &errMsg,
	})
	requireMeetingNoErr(t, err, "fail refine")
	if failed == nil || failed.Status != "failed" || failed.Error == nil ||
		failed.Error.Code != "provider_unavailable" || failed.Error.Stage != "refine" ||
		failed.Error.Message == nil || *failed.Error.Message != errMsg {
		t.Fatalf("failed refine = %#v", failed)
	}
	if _, err := alice.FailMeetingRefine(ctx, m6.ID, &core.MeetingError{Code: "bad", Stage: "refine"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad fail error = %v", err)
	}
	retried, err := alice.StartMeetingRefine(ctx, m6.ID)
	requireMeetingNoErr(t, err, "start refine from failed")
	if retried == nil || retried.Status != "transcribing" || retried.Error != nil {
		t.Fatalf("retried refine = %#v", retried)
	}
	if _, err := alice.StartMeetingRefine(ctx, "00000000-0000-0000-0000-000000000099"); err != nil {
		t.Fatalf("start refine missing: %v", err)
	}
	summarizing, err := alice.CompleteMeetingRefinement(ctx, m6.ID)
	requireMeetingNoErr(t, err, "complete refinement")
	if summarizing == nil || summarizing.Status != "summarizing" {
		t.Fatalf("summarizing = %#v", summarizing)
	}
	if _, err := alice.CompleteMeetingRefinement(ctx, m6.ID); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("double complete refinement error = %v", err)
	}
	// Minutes lifecycle.
	if _, err := alice.FailMeetingMinutes(ctx, m6.ID, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("nil fail minutes error = %v", err)
	}
	failedMinutes, err := alice.FailMeetingMinutes(ctx, m6.ID, &core.MeetingError{Code: "summarization_failed", Stage: "minutes"})
	requireMeetingNoErr(t, err, "fail minutes")
	if failedMinutes == nil || failedMinutes.Status != "ready" || failedMinutes.Error == nil {
		t.Fatalf("failed minutes = %#v", failedMinutes)
	}
	if _, err := alice.StartMeetingMinutes(ctx, "00000000-0000-0000-0000-000000000099"); err != nil {
		t.Fatalf("start minutes missing: %v", err)
	}
	startedMinutes, err := alice.StartMeetingMinutes(ctx, m6.ID)
	requireMeetingNoErr(t, err, "start minutes")
	if startedMinutes == nil || startedMinutes.Status != "summarizing" || startedMinutes.Error != nil {
		t.Fatalf("started minutes = %#v", startedMinutes)
	}
	summary := "Ship it"
	resultMinutes, err := alice.CompleteMeetingMinutes(ctx, m6.ID, store.MeetingMinutesPatch{
		Summary:  store.SetOptional(&summary),
		Keywords: store.SetOptional([]string{"ship"}),
	})
	requireMeetingNoErr(t, err, "complete minutes")
	if resultMinutes == nil || resultMinutes.Meeting.Status != "ready" || resultMinutes.Meeting.Error != nil ||
		resultMinutes.Minutes.Summary == nil || *resultMinutes.Minutes.Summary != "Ship it" ||
		len(resultMinutes.Minutes.Keywords) != 1 {
		t.Fatalf("complete minutes = %#v", resultMinutes)
	}
	if _, err := alice.StartMeetingMinutes(ctx, m6.ID); err != nil {
		t.Fatalf("restart minutes: %v", err)
	}
	saved, err := alice.SaveMeetingMinutes(ctx, m6.ID, store.MeetingMinutesPatch{
		Model: store.SetOptional(ptr("openai/gpt-5-mini")),
	})
	requireMeetingNoErr(t, err, "save minutes finishes summarizing")
	if saved == nil || saved.Meeting.Status != "ready" || saved.Minutes.Model == nil || *saved.Minutes.Model != "openai/gpt-5-mini" {
		t.Fatalf("save minutes = %#v", saved)
	}

	// Delete cascades speakers, segments and minutes.
	if _, err := alice.CompleteMeetingRefine(ctx, m6.ID, []store.AppendMeetingSegmentInput{
		{Seq: 0, StartMs: 0, EndMs: 100, Text: "cleanup"},
	}, nil); !errors.Is(err, store.ErrMeetingState) {
		t.Fatalf("complete refine from ready before delete = %v", err)
	}
	deleted, err := alice.DeleteMeeting(ctx, m6.ID)
	requireMeetingNoErr(t, err, "delete meeting")
	if deleted == nil || deleted.ID != m6.ID {
		t.Fatalf("deleted = %#v", deleted)
	}
	if missing, err := alice.FindMeetingByID(ctx, m6.ID); err != nil || missing != nil {
		t.Fatalf("find deleted = %#v, %v", missing, err)
	}
	if again, err := alice.DeleteMeeting(ctx, m6.ID); err != nil || again != nil {
		t.Fatalf("delete again = %#v, %v", again, err)
	}
	var speakerCount, segmentCount, minutesCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM meeting_speakers WHERE meeting_id = $1::uuid`, m6.ID).Scan(&speakerCount); err != nil {
		t.Fatalf("count speakers: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM meeting_segments WHERE meeting_id = $1::uuid`, m6.ID).Scan(&segmentCount); err != nil {
		t.Fatalf("count segments: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM meeting_minutes WHERE meeting_id = $1::uuid`, m6.ID).Scan(&minutesCount); err != nil {
		t.Fatalf("count minutes: %v", err)
	}
	if speakerCount != 0 || segmentCount != 0 || minutesCount != 0 {
		t.Fatalf("cascade left children: speakers=%d segments=%d minutes=%d", speakerCount, segmentCount, minutesCount)
	}
	// Delete readable-by-others workspace meeting as creator succeeds; bob cannot.
	if got, err := bobWS.DeleteMeeting(ctx, m4.ID); err != nil || got != nil {
		t.Fatalf("bob delete m4 = %#v, %v", got, err)
	}
	if got, err := aliceWS.DeleteMeeting(ctx, m4.ID); err != nil || got == nil {
		t.Fatalf("alice delete m4 = %#v, %v", got, err)
	}
}
