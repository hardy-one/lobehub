package core

import (
	"reflect"
	"testing"
)

func TestDeepMergeJSON(t *testing.T) {
	target := map[string]any{
		"chat": map[string]any{
			"enableHistoryCount": true,
			"historyCount":       float64(10),
			"nested": map[string]any{
				"keep": "yes",
			},
		},
		"tags":  []any{"a", "b"},
		"clear": "old",
		"list":  map[string]any{"a": float64(1)},
	}
	patch := map[string]any{
		"chat": map[string]any{
			"enableReasoning": true,
			"nested": map[string]any{
				"added": "ok",
			},
		},
		"tags":  []any{"c"},
		"clear": nil,
		"list":  "replaced",
		"new":   map[string]any{"x": float64(2)},
	}

	got := DeepMergeJSON(target, patch).(map[string]any)
	chat := got["chat"].(map[string]any)
	if chat["enableHistoryCount"] != true || chat["historyCount"] != float64(10) ||
		chat["enableReasoning"] != true {
		t.Fatalf("chat merge = %#v", chat)
	}
	nested := chat["nested"].(map[string]any)
	if nested["keep"] != "yes" || nested["added"] != "ok" {
		t.Fatalf("nested merge = %#v", nested)
	}
	if !reflect.DeepEqual(got["tags"], []any{"c"}) {
		t.Fatalf("array replace = %#v", got["tags"])
	}
	if got["clear"] != nil {
		t.Fatalf("null override = %#v", got["clear"])
	}
	if got["list"] != "replaced" {
		t.Fatalf("type replace = %#v", got["list"])
	}
	if got["new"].(map[string]any)["x"] != float64(2) {
		t.Fatalf("new object = %#v", got["new"])
	}
	// The inputs must not alias or mutate.
	if target["chat"].(map[string]any)["enableReasoning"] != nil {
		t.Fatal("DeepMergeJSON mutated target")
	}
	if patch["new"].(map[string]any)["x"] == nil {
		t.Fatal("DeepMergeJSON mutated patch")
	}
}

func TestDeepMergeJSONReplacesRootScalar(t *testing.T) {
	if got := DeepMergeJSON(map[string]any{"a": 1}, nil); got != nil {
		t.Fatalf("nil root patch = %#v", got)
	}
	if got := DeepMergeJSON(map[string]any{"a": 1}, []any{1, 2}); !reflect.DeepEqual(got, []any{1, 2}) {
		t.Fatalf("array root patch = %#v", got)
	}
}

func TestSanitizeAgentAPIConfig(t *testing.T) {
	if got := SanitizeAgentAPIConfig(nil); got != nil {
		t.Fatalf("nil config = %#v", got)
	}
	unchanged := map[string]any{"executionTarget": "auto"}
	if got := SanitizeAgentAPIConfig(unchanged); &got == &unchanged {
		// Identity is allowed, but content must be preserved.
		t.Fatal("unexpected alias")
	}

	userProvider := map[string]any{
		"heterogeneousProvider": map[string]any{
			"type": "claude-code",
			"apiConfig": map[string]any{
				"apiKey":         "must-not-persist",
				"model":          "claude-primary",
				"providerId":     "anthropic",
				"smallFastModel": nil,
			},
		},
	}
	got := SanitizeAgentAPIConfig(userProvider)
	apiConfig := got["heterogeneousProvider"].(map[string]any)["apiConfig"].(map[string]any)
	want := map[string]any{
		"model":          "claude-primary",
		"providerId":     "anthropic",
		"smallFastModel": nil,
	}
	if !reflect.DeepEqual(apiConfig, want) {
		t.Fatalf("user provider apiConfig = %#v, want %#v", apiConfig, want)
	}
	if _, exists := apiConfig["apiKey"]; exists {
		t.Fatal("apiKey survived sanitization")
	}

	serverDefault := map[string]any{
		"heterogeneousProvider": map[string]any{
			"apiConfig": map[string]any{
				"model":          "claude-server",
				"providerId":     "ignored",
				"smallFastModel": "ignored",
				"source":         "server-default",
			},
		},
	}
	got = SanitizeAgentAPIConfig(serverDefault)
	apiConfig = got["heterogeneousProvider"].(map[string]any)["apiConfig"].(map[string]any)
	if !reflect.DeepEqual(apiConfig, map[string]any{
		"model":  "claude-server",
		"source": "server-default",
	}) {
		t.Fatalf("server-default apiConfig = %#v", apiConfig)
	}

	invalid := map[string]any{
		"heterogeneousProvider": map[string]any{
			"apiConfig": map[string]any{"apiKey": "secret"},
		},
	}
	got = SanitizeAgentAPIConfig(invalid)
	if _, exists := got["heterogeneousProvider"].(map[string]any)["apiConfig"]; exists {
		t.Fatalf("malformed apiConfig survived: %#v", got)
	}
	if _, exists := invalid["heterogeneousProvider"].(map[string]any)["apiConfig"]; !exists {
		t.Fatal("SanitizeAgentAPIConfig mutated input")
	}
}

func TestLookupBuiltinAgentPersist(t *testing.T) {
	verify, ok := LookupBuiltinAgentPersist("verify-agent")
	if !ok || !verify.Known || verify.Slug != "verify-agent" ||
		verify.Model != DefaultModel || verify.Provider != DefaultProvider ||
		verify.ChatConfig["toolMode"] != "custom" {
		t.Fatalf("verify-agent persist = %#v, %v", verify, ok)
	}
	verify.ChatConfig["toolMode"] = "mutated"
	fresh, _ := LookupBuiltinAgentPersist("verify-agent")
	if fresh.ChatConfig["toolMode"] != "custom" {
		t.Fatal("LookupBuiltinAgentPersist returned an aliased template")
	}
	inbox, ok := LookupBuiltinAgentPersist("inbox")
	if !ok || !inbox.Known || inbox.Model != "" || inbox.ChatConfig != nil {
		t.Fatalf("inbox persist = %#v, %v", inbox, ok)
	}
	if _, ok := LookupBuiltinAgentPersist("unknown-slug"); ok {
		t.Fatal("unknown builtin slug was reported as known")
	}
}

func TestPlatformAgentSlugAndModelHelpers(t *testing.T) {
	if got := ToPlatformAgentSlug("writer"); got != "platform:writer" {
		t.Fatalf("ToPlatformAgentSlug = %q", got)
	}
	if id, ok := ParsePlatformAgentSlug("platform:writer"); !ok || id != "writer" {
		t.Fatalf("ParsePlatformAgentSlug = %q, %v", id, ok)
	}
	if _, ok := ParsePlatformAgentSlug("platform:"); ok {
		t.Fatal("empty platform id parsed")
	}
	if IsPlatformAgentSlug("writer") {
		t.Fatal("ordinary slug classified as platform")
	}
	if err := ValidatePlatformAgentID("writer"); err != nil {
		t.Fatalf("valid id rejected: %v", err)
	}
	if err := ValidatePlatformAgentID(""); err == nil {
		t.Fatal("blank platform id accepted")
	}
	if err := ValidatePlatformAgentID(string(make([]byte, 65))); err == nil {
		t.Fatal("overlong platform id accepted")
	}
	if !IsHeterogeneousAgentModelID("claude-code") || IsHeterogeneousAgentModelID("gpt-4o") ||
		IsHeterogeneousAgentModelID("") {
		t.Fatal("heterogeneous model detection mismatch")
	}
}
