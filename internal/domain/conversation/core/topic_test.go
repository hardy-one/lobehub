package core_test

import (
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func TestTopicStatusAndVisibilityValidation(t *testing.T) {
	for _, status := range []string{
		"active", "running", "waitingForHuman", "scheduled",
		"failed", "completed", "archived", "unread",
	} {
		if !core.IsValidTopicStatus(status) {
			t.Fatalf("IsValidTopicStatus(%q) = false, want true", status)
		}
	}
	for _, status := range []string{"", "paused", "RUNNING"} {
		if core.IsValidTopicStatus(status) {
			t.Fatalf("IsValidTopicStatus(%q) = true, want false", status)
		}
	}
	for _, visibility := range []string{"private", "public"} {
		if !core.IsValidTopicVisibility(visibility) {
			t.Fatalf("IsValidTopicVisibility(%q) = false, want true", visibility)
		}
	}
	for _, visibility := range []string{"", "owner", "team"} {
		if core.IsValidTopicVisibility(visibility) {
			t.Fatalf("IsValidTopicVisibility(%q) = true, want false", visibility)
		}
	}
}

func TestNormalizeTopicQuerySortBy(t *testing.T) {
	cases := map[string]core.TopicQuerySortBy{
		"":          core.TopicQuerySortByUpdatedAt,
		"updatedAt": core.TopicQuerySortByUpdatedAt,
		"status":    core.TopicQuerySortByStatus,
	}
	for input, want := range cases {
		got, ok := core.NormalizeTopicQuerySortBy(input)
		if !ok || got != want {
			t.Fatalf("NormalizeTopicQuerySortBy(%q) = (%q, %v), want (%q, true)", input, got, ok, want)
		}
	}
	if _, ok := core.NormalizeTopicQuerySortBy("createdAt"); ok {
		t.Fatal("NormalizeTopicQuerySortBy(createdAt) accepted unknown sort")
	}
}

func TestMergeTopicMetadata(t *testing.T) {
	existing := map[string]any{
		"keep": "value",
		"onboardingSession": map[string]any{
			"step":    "one",
			"touched": false,
		},
	}
	patch := map[string]any{
		"added": float64(2),
		"null":  nil,
		"onboardingSession": map[string]any{
			"step":    "two",
			"touched": true,
			"extra":   "ok",
		},
	}
	got := core.MergeTopicMetadata(existing, patch)
	want := map[string]any{
		"keep":  "value",
		"added": float64(2),
		"null":  nil,
		"onboardingSession": map[string]any{
			"step":    "two",
			"touched": true,
			"extra":   "ok",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MergeTopicMetadata = %#v, want %#v", got, want)
	}
	// Inputs stay untouched.
	if existing["keep"] != "value" || existing["added"] != nil {
		t.Fatalf("existing mutated: %#v", existing)
	}
	if existing["onboardingSession"].(map[string]any)["step"] != "one" {
		t.Fatalf("existing nested map mutated: %#v", existing)
	}

	// A non-object patch value replaces the nested object.
	replaced := core.MergeTopicMetadata(existing, map[string]any{"onboardingSession": nil})
	if replaced["onboardingSession"] != nil {
		t.Fatalf("onboardingSession = %#v, want nil", replaced["onboardingSession"])
	}

	// nil inputs still produce a non-nil map.
	if empty := core.MergeTopicMetadata(nil, nil); empty == nil || len(empty) != 0 {
		t.Fatalf("MergeTopicMetadata(nil, nil) = %#v, want empty non-nil map", empty)
	}
}
