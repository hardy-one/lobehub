package core

import "testing"

func TestMeetingCoreValidation(t *testing.T) {
	if got, err := ValidateMeetingTitle("  Weekly Sync  "); err != nil || got != "Weekly Sync" {
		t.Fatalf("ValidateMeetingTitle = %q, %v", got, err)
	}
	if _, err := ValidateMeetingTitle("   "); err == nil {
		t.Fatal("blank title should fail")
	}
	if _, err := ValidateMeetingTitle(string(make([]byte, MaxMeetingTitleLen+1))); err == nil {
		t.Fatal("long title should fail")
	}
	if !IsValidMeetingPlatform("web") || !IsValidMeetingPlatform("desktop") || IsValidMeetingPlatform("mobile") {
		t.Fatal("platform validation mismatch")
	}
	if !IsValidMeetingStatus("recording") || IsValidMeetingStatus("unknown") {
		t.Fatal("status validation mismatch")
	}
	if !IsValidMeetingRealtimeProvider("none") || IsValidMeetingRealtimeProvider("bad") {
		t.Fatal("realtime provider validation mismatch")
	}
	if !IsValidMeetingRefineProvider("local") || IsValidMeetingRefineProvider("bad") {
		t.Fatal("refine provider validation mismatch")
	}
	if !IsValidMeetingLanguage("auto") || IsValidMeetingLanguage("fr") {
		t.Fatal("language validation mismatch")
	}
	if !IsValidMeetingVisibility("private") || IsValidMeetingVisibility("shared") {
		t.Fatal("visibility validation mismatch")
	}
	if !IsValidMeetingSegmentSource("realtime") || IsValidMeetingSegmentSource("other") {
		t.Fatal("segment source validation mismatch")
	}
	if err := ValidateMeetingSegmentTiming(100, 100); err != nil {
		t.Fatalf("equal timing should pass: %v", err)
	}
	if err := ValidateMeetingSegmentTiming(100, 99); err == nil {
		t.Fatal("end before start should fail")
	}
	if err := ValidateMeetingSegmentTiming(-1, 10); err == nil {
		t.Fatal("negative start should fail")
	}
	if err := ValidateMeetingSegmentTiming(0, MaxMeetingOffsetMs+1); err == nil {
		t.Fatal("offset beyond max should fail")
	}
	if err := ValidateMeetingSegmentFields("realtime", 0, 0, 10, "hello"); err != nil {
		t.Fatalf("valid segment failed: %v", err)
	}
	if err := ValidateMeetingSegmentFields("bad", 0, 0, 10, "hello"); err == nil {
		t.Fatal("bad source should fail")
	}
	if err := ValidateMeetingSegmentFields("realtime", -1, 0, 10, "hello"); err == nil {
		t.Fatal("negative seq should fail")
	}
	if !IsLiveMeetingStatus("recording") || !IsLiveMeetingStatus("paused") || IsLiveMeetingStatus("ready") {
		t.Fatal("live status mismatch")
	}
	if !IsRefinedMeetingStatus("summarizing") || !IsRefinedMeetingStatus("ready") || IsRefinedMeetingStatus("transcribing") {
		t.Fatal("refined status mismatch")
	}
	if PreferredMeetingSegmentSource("ready") != "refine" || PreferredMeetingSegmentSource("recording") != "realtime" {
		t.Fatal("preferred source mismatch")
	}
	if !CanPauseMeeting("recording") || CanPauseMeeting("paused") {
		t.Fatal("pause transition mismatch")
	}
	if !CanResumeMeeting("paused") || CanResumeMeeting("recording") {
		t.Fatal("resume transition mismatch")
	}
	if !IsRefinableMeetingStatus("failed") || !IsRefinableMeetingStatus("ready") || !IsRefinableMeetingStatus("transcribing") || IsRefinableMeetingStatus("recording") {
		t.Fatal("refinable status mismatch")
	}
	if !IsSummarizableMeetingStatus("summarizing") || !IsSummarizableMeetingStatus("ready") || IsSummarizableMeetingStatus("failed") {
		t.Fatal("summarizable status mismatch")
	}
}

func TestMeetingCoreMinutesValidation(t *testing.T) {
	chapter, err := ValidateMeetingChapter(MeetingChapter{
		StartMs: 0, EndMs: 1000, Title: " Intro ", SegmentIDs: []string{" seg_1 "},
	})
	if err != nil || chapter.Title != "Intro" || len(chapter.SegmentIDs) != 1 || chapter.SegmentIDs[0] != "seg_1" {
		t.Fatalf("ValidateMeetingChapter = %#v, %v", chapter, err)
	}
	if _, err := ValidateMeetingChapter(MeetingChapter{StartMs: 10, EndMs: 5, Title: "Bad"}); err == nil {
		t.Fatal("chapter end before start should fail")
	}
	if _, err := ValidateMeetingDecision(MeetingDecision{}); err == nil {
		t.Fatal("empty decision should fail")
	}
	item, err := ValidateMeetingActionItem(MeetingActionItem{
		ID: "item-1", Text: "Do it", Status: "suggested", SegmentIDs: []string{"seg_1"},
	})
	if err != nil || item.ID != "item-1" {
		t.Fatalf("ValidateMeetingActionItem = %#v, %v", item, err)
	}
	if _, err := ValidateMeetingActionItem(MeetingActionItem{ID: "item-1", Text: "x", Status: "bad"}); err == nil {
		t.Fatal("invalid action item status should fail")
	}
	if err := ValidateMeetingError(&MeetingError{Code: "quota_exceeded", Stage: "refine"}); err != nil {
		t.Fatalf("valid meeting error failed: %v", err)
	}
	if err := ValidateMeetingError(&MeetingError{Code: "quota_exceeded", Stage: "other"}); err == nil {
		t.Fatal("invalid error stage should fail")
	}
	if err := ValidateMeetingError(nil); err == nil {
		t.Fatal("nil meeting error should fail")
	}
	label, err := ValidateMeetingSpeakerLabel(" Speaker 1 ")
	if err != nil || label != "Speaker 1" {
		t.Fatalf("ValidateMeetingSpeakerLabel = %q, %v", label, err)
	}
	clearName, err := ValidateMeetingSpeakerDisplayName(stringPtr("   "))
	if err != nil || clearName != nil {
		t.Fatalf("blank display name should clear: %v, %v", clearName, err)
	}
}

func stringPtr(value string) *string { return &value }
