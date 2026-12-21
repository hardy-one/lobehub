package core

import (
	"strings"
	"testing"
	"time"
)

func TestTopicAndStatusRules(t *testing.T) {
	if NormalizeTopicType("") != TopicTypeImage {
		t.Fatal("empty topic type must default to image")
	}
	if NormalizeTopicType("video") != "video" {
		t.Fatal("explicit topic type must pass through")
	}
	for _, valid := range []string{"image", "music", "video"} {
		if !IsValidTopicType(valid) {
			t.Fatalf("%q should be valid", valid)
		}
	}
	if IsValidTopicType("audio") {
		t.Fatal("audio is not a topic type")
	}
	for _, valid := range []string{"private", "public"} {
		if !IsValidVisibility(valid) {
			t.Fatalf("%q should be valid", valid)
		}
	}
	if IsValidVisibility("shared") {
		t.Fatal("shared is not a visibility")
	}
	for _, valid := range []string{"pending", "processing", "success", "error"} {
		if !IsValidAsyncTaskStatus(valid) {
			t.Fatalf("%q should be valid", valid)
		}
	}
	if IsValidAsyncTaskStatus("done") {
		t.Fatal("done is not an async task status")
	}
	if AsyncTaskTimeout != 298*time.Second {
		t.Fatalf("AsyncTaskTimeout = %v, want 298s", AsyncTaskTimeout)
	}
}

func TestMetadataExtraction(t *testing.T) {
	if got := RequestedModelIDFromMetadata(map[string]any{"requestedModelId": "  routed-1 "}); got != "routed-1" {
		t.Fatalf("requestedModelId = %q", got)
	}
	if got := RequestedModelIDFromMetadata(map[string]any{"requestedModelId": "   "}); got != "" {
		t.Fatalf("blank requestedModelId = %q, want empty", got)
	}
	if got := RequestedModelIDFromMetadata(map[string]any{"requestedModelId": 42}); got != "" {
		t.Fatalf("non-string requestedModelId = %q, want empty", got)
	}
	if got := PreviousGenerationIDFromMetadata(map[string]any{"previousGenerationId": "gen-1"}); got != "gen-1" {
		t.Fatalf("previousGenerationId = %q", got)
	}
}

func TestNormalizeRecentBatchLimit(t *testing.T) {
	if got, err := NormalizeRecentBatchLimit(0); err != nil || got != 30 {
		t.Fatalf("limit 0 = (%d, %v), want (30, nil)", got, err)
	}
	if got, err := NormalizeRecentBatchLimit(100); err != nil || got != 100 {
		t.Fatalf("limit 100 = (%d, %v)", got, err)
	}
	if _, err := NormalizeRecentBatchLimit(-1); err == nil {
		t.Fatal("negative limit must be rejected")
	}
	if _, err := NormalizeRecentBatchLimit(101); err == nil {
		t.Fatal("limit above 100 must be rejected")
	}
}

func TestNormalizeCreateTopicTitle(t *testing.T) {
	if got, err := NormalizeCreateTopicTitle("  My Topic  "); err != nil || got != "My Topic" {
		t.Fatalf("title = (%q, %v)", got, err)
	}
	if got, err := NormalizeCreateTopicTitle(""); err != nil || got != "" {
		t.Fatalf("empty title = (%q, %v)", got, err)
	}
	if _, err := NormalizeCreateTopicTitle(strings.Repeat("a", 101)); err == nil {
		t.Fatal("over-long title must be rejected")
	}
}

func TestRecentBatchCursorRoundtrip(t *testing.T) {
	at := time.Date(2026, 5, 1, 10, 11, 12, 123456000, time.UTC)
	cursor := EncodeRecentBatchCursor(at, "batch-1")
	decodedAt, id, err := DecodeRecentBatchCursor(cursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	if !decodedAt.Equal(at.Truncate(time.Millisecond)) {
		t.Fatalf("decoded time = %v, want %v", decodedAt, at.Truncate(time.Millisecond))
	}
	if id != "batch-1" {
		t.Fatalf("decoded id = %q", id)
	}
	for _, bad := range []string{"", "not-base64!!", "aGVsbG8="} {
		if _, _, err := DecodeRecentBatchCursor(bad); err == nil {
			t.Fatalf("cursor %q should be rejected", bad)
		}
	}
}
