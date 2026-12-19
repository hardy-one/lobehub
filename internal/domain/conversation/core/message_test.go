package core_test

import (
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func TestMessageRoleValidation(t *testing.T) {
	for _, role := range []string{
		"user", "system", "assistant", "tool", "task", "supervisor", "verify", "taskCallback",
	} {
		if !core.IsValidMessageRole(role) {
			t.Fatalf("IsValidMessageRole(%q) = false, want true", role)
		}
	}
	for _, role := range []string{"", "compressedGroup", "USER", "moderator"} {
		if core.IsValidMessageRole(role) {
			t.Fatalf("IsValidMessageRole(%q) = true, want false", role)
		}
	}
}

func TestSanitizeNullBytes(t *testing.T) {
	nul := string(rune(0))
	if got := core.SanitizeNullBytes("plain"); got != "plain" {
		t.Fatalf("SanitizeNullBytes(plain) = %q", got)
	}
	if got := core.SanitizeNullBytes("a" + nul + "b"); got != "ab" {
		t.Fatalf("bare NUL = %q, want ab", got)
	}
	if got := core.SanitizeNullBytes(nul + "e9"); got != "é" {
		t.Fatalf("corrupted escape = %q, want é", got)
	}
	if got := core.SanitizeNullBytes("x" + nul + "41y"); got != "xAy" {
		t.Fatalf("corrupted ASCII escape = %q, want xAy", got)
	}
	if got := core.SanitizeNullBytes(nul + "zz"); got != "zz" {
		t.Fatalf("NUL before non-hex = %q, want zz", got)
	}
}

func TestPrepareCreateMessageUsage(t *testing.T) {
	metadata := map[string]any{
		"keep":  "yes",
		"usage": map[string]any{"totalTokens": float64(5)},
	}
	clean, usage := core.PrepareCreateMessageUsage(nil, metadata)
	if _, exists := clean["usage"]; exists {
		t.Fatalf("clean metadata still has usage: %#v", clean)
	}
	if clean["keep"] != "yes" {
		t.Fatalf("clean metadata lost keep: %#v", clean)
	}
	if usage["totalTokens"] != float64(5) {
		t.Fatalf("legacy usage not promoted: %#v", usage)
	}
	if _, exists := metadata["usage"]; !exists {
		t.Fatalf("input metadata mutated: %#v", metadata)
	}

	explicit := map[string]any{"totalTokens": float64(9)}
	clean, usage = core.PrepareCreateMessageUsage(explicit, metadata)
	if usage["totalTokens"] != float64(9) {
		t.Fatalf("explicit usage did not win: %#v", usage)
	}
	if _, exists := clean["usage"]; exists {
		t.Fatalf("clean metadata still has usage: %#v", clean)
	}

	if clean, usage := core.PrepareCreateMessageUsage(nil, nil); clean != nil || usage != nil {
		t.Fatalf("nil inputs = (%#v, %#v), want nil/nil", clean, usage)
	}
	onlyUsage := map[string]any{"usage": map[string]any{"cost": float64(1)}}
	clean, usage = core.PrepareCreateMessageUsage(nil, onlyUsage)
	if clean == nil || len(clean) != 0 {
		t.Fatalf("usage-only metadata = %#v, want non-nil empty map", clean)
	}
	if usage["cost"] != float64(1) {
		t.Fatalf("usage-only promotion = %#v", usage)
	}
}

func TestMergeMessageMetadata(t *testing.T) {
	existing := map[string]any{
		"keep":   "value",
		"nested": map[string]any{"a": float64(1), "b": float64(2)},
		"array":  []any{"old"},
		"u":      map[string]any{"old": true},
	}
	patch := map[string]any{
		"nested": map[string]any{"b": float64(3), "c": float64(4)},
		"array":  []any{"new", "items"},
		"added":  nil,
		"u":      map[string]any{"new": true},
	}
	got := core.MergeMessageMetadata(existing, patch)
	want := map[string]any{
		"keep":   "value",
		"nested": map[string]any{"a": float64(1), "b": float64(3), "c": float64(4)},
		"array":  []any{"new", "items"},
		"added":  nil,
		"u":      map[string]any{"old": true, "new": true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MergeMessageMetadata = %#v, want %#v", got, want)
	}
	// Arrays are replaced, not merged, and inputs remain untouched.
	if len(existing["array"].([]any)) != 1 || existing["nested"].(map[string]any)["b"] != float64(2) {
		t.Fatalf("existing mutated: %#v", existing)
	}
	if got["array"].([]any)[0] != "new" {
		t.Fatalf("array not replaced: %#v", got["array"])
	}
}

func TestMergeMessageMetadataWithUsage(t *testing.T) {
	existing := map[string]any{
		"keep":  "v",
		"usage": map[string]any{"legacy": true},
	}
	patch := map[string]any{
		"added": float64(1),
		"usage": map[string]any{"totalTokens": float64(7)},
	}
	merged, usage := core.MergeMessageMetadataWithUsage(existing, patch, nil)
	if _, exists := merged["usage"]; exists {
		t.Fatalf("merged metadata kept usage: %#v", merged)
	}
	if merged["keep"] != "v" || merged["added"] != float64(1) {
		t.Fatalf("merged metadata = %#v", merged)
	}
	if usage["totalTokens"] != float64(7) {
		t.Fatalf("promoted usage = %#v", usage)
	}

	explicit := map[string]any{"totalTokens": float64(11)}
	merged, usage = core.MergeMessageMetadataWithUsage(existing, patch, explicit)
	if usage["totalTokens"] != float64(11) {
		t.Fatalf("explicit usage = %#v", usage)
	}
	if _, exists := merged["usage"]; exists {
		t.Fatalf("merged metadata kept usage: %#v", merged)
	}

	// No usage in patch or explicit arg leaves existing metadata.usage intact.
	merged, usage = core.MergeMessageMetadataWithUsage(existing, map[string]any{"x": true}, nil)
	if usage != nil {
		t.Fatalf("usage = %#v, want nil", usage)
	}
	if merged["usage"] == nil {
		t.Fatalf("existing metadata.usage was dropped: %#v", merged)
	}
}

func TestExtractMessageToolCallIDs(t *testing.T) {
	tools := []any{
		map[string]any{"id": "call_1"},
		map[string]any{"id": ""},
		map[string]any{"name": "no-id"},
		map[string]any{"id": "call_2"},
		map[string]any{"id": "call_1"},
		"not-an-object",
	}
	got := core.ExtractMessageToolCallIDs(tools)
	want := []string{"call_1", "call_2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractMessageToolCallIDs = %#v, want %#v", got, want)
	}
	if ids := core.ExtractMessageToolCallIDs(nil); len(ids) != 0 {
		t.Fatalf("nil tools = %#v", ids)
	}
	if ids := core.ExtractMessageToolCallIDs(map[string]any{"id": "x"}); len(ids) != 0 {
		t.Fatalf("non-array tools = %#v", ids)
	}
}
