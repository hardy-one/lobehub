package core_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestUserMemoryLayerAndStateRules(t *testing.T) {
	for _, layer := range []string{"activity", "context", "experience", "identity", "preference"} {
		normalized, ok := core.NormalizeUserMemoryLayer("  " + layer + " ")
		if !ok || normalized != layer {
			t.Fatalf("NormalizeUserMemoryLayer(%q) = (%q, %v)", layer, normalized, ok)
		}
		if !core.IsValidUserMemoryLayer(layer) {
			t.Fatalf("IsValidUserMemoryLayer(%q) = false", layer)
		}
	}
	if normalized, ok := core.NormalizeUserMemoryLayer(""); !ok || normalized != "" {
		t.Fatalf("empty layer = (%q, %v), want (\"\", true)", normalized, ok)
	}
	if _, ok := core.NormalizeUserMemoryLayer("persona"); ok {
		t.Fatal("persona must not be a user memory layer")
	}

	for _, state := range []string{"hypothesis", "active", "superseded", "rejected"} {
		normalized, ok := core.NormalizeUserMemoryState(" " + state + " ")
		if !ok || normalized != state {
			t.Fatalf("NormalizeUserMemoryState(%q) = (%q, %v)", state, normalized, ok)
		}
	}
	if normalized, ok := core.NormalizeUserMemoryState(""); !ok || normalized != "" {
		t.Fatalf("empty state = (%q, %v), want (\"\", true)", normalized, ok)
	}
	if _, ok := core.NormalizeUserMemoryState("archived"); ok {
		t.Fatal("unknown state accepted")
	}
	if !core.IsVisibleUserMemoryState("") ||
		!core.IsVisibleUserMemoryState("hypothesis") ||
		!core.IsVisibleUserMemoryState("active") ||
		core.IsVisibleUserMemoryState("superseded") ||
		core.IsVisibleUserMemoryState("rejected") {
		t.Fatal("visible state matrix mismatch")
	}
}

func TestIdentityNormalization(t *testing.T) {
	if got := core.NormalizeIdentityRelationship(" COLLEAGUE "); got == nil || *got != "colleague" {
		t.Fatalf("relationship = %v, want colleague", got)
	}
	if got := core.NormalizeIdentityRelationship("boss"); got != nil {
		t.Fatalf("unknown relationship = %v, want nil", *got)
	}
	if got := core.NormalizeIdentityType(" Professional "); got == nil || *got != "professional" {
		t.Fatalf("identity type = %v, want professional", got)
	}
	if got := core.NormalizeIdentityType("unknown"); got != nil {
		t.Fatalf("unknown identity type = %v, want nil", *got)
	}
}

func TestUserMemoryPagingAndLimits(t *testing.T) {
	page, size := core.NormalizeUserMemoryPaging(0, 0)
	if page != 1 || size != 20 {
		t.Fatalf("defaults = (%d, %d), want (1, 20)", page, size)
	}
	page, size = core.NormalizeUserMemoryPaging(-5, 500)
	if page != 1 || size != 100 {
		t.Fatalf("clamped = (%d, %d), want (1, 100)", page, size)
	}
	if limit, err := core.NormalizeUserMemoryListLimit(0, 5); err != nil || limit != 5 {
		t.Fatalf("fallback limit = (%d, %v)", limit, err)
	}
	if limit, err := core.NormalizeUserMemoryListLimit(7, 5); err != nil || limit != 7 {
		t.Fatalf("explicit limit = (%d, %v)", limit, err)
	}
	if _, err := core.NormalizeUserMemoryListLimit(-1, 5); err == nil {
		t.Fatal("negative limit accepted")
	}
	if _, err := core.NormalizeUserMemoryListLimit(101, 5); err == nil {
		t.Fatal("over-max limit accepted")
	}
}

func TestPersonaAndExtractionRules(t *testing.T) {
	if got := core.NormalizePersonaProfile("  "); got != "default" {
		t.Fatalf("empty profile = %q, want default", got)
	}
	if got := core.NormalizePersonaProfile(" work "); got != "work" {
		t.Fatalf("profile = %q, want work", got)
	}
	if got, err := core.ValidatePersonaHistoryID(" hist_1 "); err != nil || got != "hist_1" {
		t.Fatalf("history id = (%q, %v)", got, err)
	}
	if _, err := core.ValidatePersonaHistoryID(" "); err == nil {
		t.Fatal("blank history id accepted")
	}

	from := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := core.ValidateMemoryExtractionRange(&from, &to); err == nil {
		t.Fatal("inverted range accepted")
	}
	if err := core.ValidateMemoryExtractionRange(&to, &from); err != nil {
		t.Fatalf("valid range rejected: %v", err)
	}

	if timeout := core.UserMemoryExtractionTimeout(0); timeout != 0 {
		t.Fatalf("zero-topic timeout = %v", timeout)
	}
	if timeout := core.UserMemoryExtractionTimeout(6); timeout != 30*time.Minute {
		t.Fatalf("six-topic timeout = %v", timeout)
	}
	name, detail := core.BuildMemoryExtractionTimeoutError(6)
	if name != "TaskTimeout" {
		t.Fatalf("timeout name = %q", name)
	}
	want := "User memory extraction timed out after 30 minutes for 6 topics (estimated at 5 minutes per topic). Please retry."
	if detail != want {
		t.Fatalf("timeout detail = %q, want %q", detail, want)
	}

	metadata := core.NormalizeMemoryExtractionMetadata(map[string]any{
		"progress": map[string]any{
			"completedTopics": float64(2),
			"totalTopics":     float64(5),
		},
		"control": map[string]any{
			"cancelRequestedAt": "2024-01-01T00:00:00Z",
			"upstash": map[string]any{
				"entryWorkflowRunId": "wf-entry",
			},
		},
	})
	progress := metadata["progress"].(map[string]any)
	if progress["completedTopics"] != 2 || progress["totalTopics"] != 5 {
		t.Fatalf("normalized progress = %#v", progress)
	}
	if metadata["source"] != "chat_topic" {
		t.Fatalf("normalized source = %v", metadata["source"])
	}
	control := metadata["control"].(map[string]any)
	upstash := control["upstash"].(map[string]any)
	if upstash["entryWorkflowRunId"] != "wf-entry" {
		t.Fatalf("upstash metadata = %#v", upstash)
	}
	if runs, ok := upstash["workflowRunIds"].([]any); !ok || len(runs) != 0 {
		t.Fatalf("workflowRunIds = %#v, want empty []any", upstash["workflowRunIds"])
	}
	if total, ok := core.MemoryExtractionTotalTopics(map[string]any{
		"progress": map[string]any{"totalTopics": 7},
	}); !ok || total != 7 {
		t.Fatalf("total topics = (%d, %v)", total, ok)
	}
}

func TestStatusAndActiveTaskRules(t *testing.T) {
	for input, want := range map[string]string{
		"active":  "active",
		"dormant": "dormant",
		"closed":  "closed",
		"weird":   "closed",
		"":        "closed",
	} {
		if got := core.ResolveDossierStatus(input); got != want {
			t.Fatalf("ResolveDossierStatus(%q) = %q, want %q", input, got, want)
		}
	}
	if !core.IsActiveAsyncTaskStatus("pending") ||
		!core.IsActiveAsyncTaskStatus("processing") ||
		core.IsActiveAsyncTaskStatus("success") ||
		core.IsActiveAsyncTaskStatus("error") {
		t.Fatal("active async task status matrix mismatch")
	}
}
