package core

import (
	"reflect"
	"testing"
)

func TestOmitServerOwnedMessageMetadata(t *testing.T) {
	input := map[string]any{
		"agentSender":      map[string]any{"id": "a"},
		"conversationMode": "agent",
		"contextReplay":    true,
		"sentAt":           "now",
		"sourceDevice":     "dev",
		"keep":             1,
	}
	got := OmitServerOwnedMessageMetadata(input)
	want := map[string]any{"keep": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	if len(input) != 6 {
		t.Fatal("input mutated")
	}
}

func TestBuildTopicMessageSearchSnippet(t *testing.T) {
	content := "  hello   World\nhello again  "
	snippet := BuildTopicMessageSearchSnippet(content, "hello", 5)
	if snippet.MatchCount != 2 || snippet.Snippet == "" {
		t.Fatalf("snippet = %#v", snippet)
	}
	empty := BuildTopicMessageSearchSnippet("abc", "   ", 0)
	if empty.MatchCount != 0 || empty.Snippet == "" {
		t.Fatalf("empty keyword snippet = %#v", empty)
	}
	if keywordSnippet := BuildMessageKeywordSnippet("The Needle appears here", "needle", false); keywordSnippet == "" {
		t.Fatal("keyword snippet empty")
	}
}

func TestComputeTopicMessageStatsAndHeatmaps(t *testing.T) {
	empty := ComputeTopicMessageStats(nil)
	if empty.Topics != 0 || len(empty.Histogram) != 0 {
		t.Fatalf("empty = %#v", empty)
	}
	stats := ComputeTopicMessageStats([]int64{1, 2, 10})
	if stats.Topics != 3 || stats.TotalMessages != 13 || stats.Oneshot != 1 || stats.Min != 1 || stats.Max != 10 {
		t.Fatalf("stats = %#v", stats)
	}
	if stats.Median != 2 || stats.P90 < 8 || stats.P90 > 9 || stats.P99 < 9 || stats.P99 > 10 {
		t.Fatalf("percentiles = %#v", stats)
	}
	if HeatmapLevel(0) != 0 || HeatmapLevel(1) != 1 || HeatmapLevel(21) != 4 ||
		TokenHeatmapLevel(0, 10) != 0 || TokenHeatmapLevel(10, 10) != 4 || TokenHeatmapLevel(3, 10) != 2 {
		t.Fatal("heatmap levels wrong")
	}
}

func TestExactTermPatternAndSanitizeJSON(t *testing.T) {
	if got := ExactTermPattern("STAMP"); got != `(^|[^A-Za-z0-9_])STAMP([^A-Za-z0-9_]|$)` {
		t.Fatalf("pattern = %q", got)
	}
	if got := ExactTermPattern("C++"); got != `(^|[^A-Za-z0-9_])C\+\+` {
		t.Fatalf("pattern = %q", got)
	}
	value := map[string]any{"a": "x\x00y", "b": []any{"\x00", 1.0}}
	cleaned := SanitizeJSONNullBytes(value).(map[string]any)
	if cleaned["a"] != "xy" || cleaned["b"].([]any)[0] != "" {
		t.Fatalf("sanitized = %#v", cleaned)
	}
}
