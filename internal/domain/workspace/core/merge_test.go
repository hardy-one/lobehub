package core

import (
	"reflect"
	"testing"
)

func TestDeepMergeJSONSemantics(t *testing.T) {
	base := map[string]any{
		"execution": map[string]any{
			"boundDeviceId": "device-a",
			"repos":         []any{"org/repo"},
		},
		"model": "gpt-4",
		"drop":  "value",
	}
	patch := map[string]any{
		"execution": map[string]any{
			"repos": nil,
			"work":  "new",
		},
		"drop": nil,
		"tags": []any{"a", "b"},
	}
	got := DeepMergeJSON(base, patch)
	want := map[string]any{
		"execution": map[string]any{
			"boundDeviceId": "device-a",
			"work":          "new",
		},
		"model": "gpt-4",
		"tags":  []any{"a", "b"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DeepMergeJSON = %#v, want %#v", got, want)
	}
	if _, ok := base["drop"]; !ok {
		t.Fatalf("DeepMergeJSON mutated base")
	}
	// Arrays replace wholesale instead of merging element-wise.
	gotArr := DeepMergeJSON(map[string]any{"xs": []any{"old", "keep"}}, map[string]any{"xs": []any{"new"}})
	if !reflect.DeepEqual(gotArr["xs"], []any{"new"}) {
		t.Fatalf("array should replace wholesale, got %#v", gotArr["xs"])
	}
}

func TestMergeGoalConfigPreservesRuntimeKeysAndRecipe(t *testing.T) {
	current := map[string]any{
		"model":              "old",
		"supervisorState":    map[string]any{"revision": 3},
		"quotaRetryWakeAt":   "2026-01-01T00:00:00Z",
		"rollout":            map[string]any{"spec": map[string]any{"batch": 3}, "limit": 1},
		"understanding":      map[string]any{"summary": "current"},
		"planningProtocol":   "v1",
		"managerState":       map[string]any{"topicId": "t1"},
		"planningCheckpoint": map[string]any{"step": 1},
	}
	patch := map[string]any{
		"model":            "new",
		"supervisorState":  map[string]any{"revision": 99},
		"quotaRetryWakeAt": nil,
		"rollout":          map[string]any{"spec": map[string]any{"batch": 99}, "limit": 5},
	}
	got := MergeGoalConfig(current, patch)
	if got["model"] != "new" {
		t.Fatalf("client key should win, got %#v", got["model"])
	}
	if !reflect.DeepEqual(got["supervisorState"], map[string]any{"revision": 3}) {
		t.Fatalf("runtime key should be preserved, got %#v", got["supervisorState"])
	}
	if got["quotaRetryWakeAt"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("null patch must not clear runtime key, got %#v", got["quotaRetryWakeAt"])
	}
	rollout := got["rollout"].(map[string]any)
	if rollout["limit"] != 5 {
		t.Fatalf("client rollout setting should win, got %#v", rollout)
	}
	if !reflect.DeepEqual(rollout["spec"], map[string]any{"batch": 3}) {
		t.Fatalf("rollout.spec should be preserved, got %#v", rollout["spec"])
	}
	if MergeGoalConfig(current, nil) != nil {
		t.Fatalf("nil patch should clear config")
	}
}

func TestClearTaskReposSelection(t *testing.T) {
	current := map[string]any{
		"model": "gpt-4",
		"execution": map[string]any{
			"boundDeviceId":          "dev-1",
			"repos":                  []any{"lobehub/lobehub"},
			"workingDirectory":       "lobehub/lobehub",
			"workingDirectoryConfig": map[string]any{"path": "lobehub/lobehub"},
		},
	}
	patch, ok := ClearTaskReposSelection(current)
	if !ok {
		t.Fatalf("expected repo selection to be cleared")
	}
	merged := DeepMergeJSON(current, patch)
	exec := merged["execution"].(map[string]any)
	if exec["boundDeviceId"] != "dev-1" {
		t.Fatalf("device pin should survive, got %#v", exec)
	}
	for _, key := range []string{"repos", "workingDirectory", "workingDirectoryConfig"} {
		if _, exists := exec[key]; exists {
			t.Fatalf("%s should be cleared, got %#v", key, exec)
		}
	}
	if _, ok := ClearTaskReposSelection(map[string]any{"execution": map[string]any{"boundDeviceId": "dev-1"}}); ok {
		t.Fatalf("no repos means nothing to clear")
	}
}

func TestResolveAllowedWorkTypes(t *testing.T) {
	if got := ResolveAllowedWorkTypes(false, false, false); !reflect.DeepEqual(got, []string{"document", "external", "task"}) {
		t.Fatalf("legacy types = %#v", got)
	}
	if got := ResolveAllowedWorkTypes(true, false, false); !IsAllowedWorkType("file", true, false, false) || IsAllowedWorkType("artboard", true, false, false) {
		t.Fatalf("includeFile types = %#v", got)
	}
	if !IsAllowedWorkType("artboard", false, true, false) || !IsAllowedWorkType("live_report", false, false, true) {
		t.Fatalf("opt-in gates failed")
	}
	if IsAllowedWorkType("goal_report", true, true, true) {
		t.Fatalf("goal_report must never be listed")
	}
}
