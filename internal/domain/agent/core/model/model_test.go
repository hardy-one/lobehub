package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRoleAndBlobKeys(t *testing.T) {
	for _, role := range []Role{
		RoleSystem, RoleUser, RoleAssistant, RoleTool, RoleCompressedGroup,
	} {
		if !role.IsValidRole() {
			t.Errorf("role %q should be valid", role)
		}
	}
	if Role("bogus").IsValidRole() {
		t.Fatal("unknown role should be invalid")
	}

	cases := []struct {
		ref  BlobRef
		key  string
		zero bool
	}{
		{BlobRef{FileID: "f1", ID: "i1", StorageKey: "s1", URL: "u1"}, "file:f1", false},
		{BlobRef{ID: "i1", StorageKey: "s1", URL: "u1"}, "id:i1", false},
		{BlobRef{StorageKey: "s1", URL: "u1"}, "key:s1", false},
		{BlobRef{URL: "u1"}, "url:u1", false},
		{BlobRef{}, "", true},
	}
	for _, tc := range cases {
		if got := tc.ref.Key(); got != tc.key {
			t.Errorf("BlobRef%+v.Key() = %q, want %q", tc.ref, got, tc.key)
		}
		if got := tc.ref.IsZero(); got != tc.zero {
			t.Errorf("BlobRef%+v.IsZero() = %v, want %v", tc.ref, got, tc.zero)
		}
	}
}

func TestDisplayNames(t *testing.T) {
	if got := (ToolCall{Identifier: "lobe", APIName: "run"}).DisplayName(); got != "lobe____run" {
		t.Fatalf("DisplayName = %q", got)
	}
	if got := (ToolCall{APIName: "run"}).DisplayName(); got != "run" {
		t.Fatalf("DisplayName = %q", got)
	}
	if got := (ToolCall{Identifier: "lobe"}).DisplayName(); got != "lobe" {
		t.Fatalf("DisplayName = %q", got)
	}
	if got := (ToolManifest{Identifier: "lobe", APIName: "run"}).FullName(); got != "lobe____run" {
		t.Fatalf("FullName = %q", got)
	}
	if got := TrimmedDisplayName("  "); got != "unnamed" {
		t.Fatalf("TrimmedDisplayName = %q", got)
	}
	if got := TrimmedDisplayName("  Lobe  "); got != "Lobe" {
		t.Fatalf("TrimmedDisplayName = %q", got)
	}
}

func TestUsageAdd(t *testing.T) {
	usage := Usage{LLMCalls: 1, PromptTokens: 10}
	usage.Add(Usage{
		LLMCalls:         2,
		PromptTokens:     20,
		CompletionTokens: 5,
		TotalTokens:      25,
		CachedTokens:     3,
		ReasoningTokens:  4,
		ToolCalls:        1,
		SubAgentCalls:    2,
		CostMicroUSD:     7,
	})
	want := Usage{
		LLMCalls:         3,
		PromptTokens:     30,
		CompletionTokens: 5,
		TotalTokens:      25,
		CachedTokens:     3,
		ReasoningTokens:  4,
		ToolCalls:        1,
		SubAgentCalls:    2,
		CostMicroUSD:     7,
	}
	if usage != want {
		t.Fatalf("Usage = %+v, want %+v", usage, want)
	}
	var nilUsage *Usage
	nilUsage.Add(want)
}

func TestCloneFunctionsDeepCopy(t *testing.T) {
	blob := &BlobRef{FileID: "f1"}
	message := Message{
		ID:   "m1",
		Role: RoleUser,
		ContentParts: []ContentPart{{
			Type:     ContentPartImage,
			Blob:     blob,
			Metadata: map[string]any{"nested": map[string]any{"k": "v"}, "list": []any{"a"}},
		}},
		ToolCalls: []ToolCall{{ID: "c1"}},
		Metadata:  map[string]any{"tags": []string{"a", "b"}},
	}
	cloned := CloneMessage(message)
	if !reflect.DeepEqual(cloned, message) {
		t.Fatalf("clone mismatch: %+v vs %+v", cloned, message)
	}
	cloned.ContentParts[0].Blob.FileID = "mutated"
	cloned.ContentParts[0].Metadata["nested"].(map[string]any)["k"] = "changed"
	cloned.Metadata["tags"].([]string)[0] = "changed"
	cloned.ToolCalls[0].ID = "changed"
	if message.ContentParts[0].Blob.FileID != "f1" ||
		message.ContentParts[0].Metadata["nested"].(map[string]any)["k"] != "v" ||
		message.Metadata["tags"].([]string)[0] != "a" ||
		message.ToolCalls[0].ID != "c1" {
		t.Fatal("CloneMessage did not deep-copy nested values")
	}

	manifest := ToolManifest{
		Identifier: "lobe",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}
	manifestClone := CloneToolManifests([]ToolManifest{manifest})
	manifestClone[0].Parameters[0] = 'x'
	if manifest.Parameters[0] != '{' {
		t.Fatal("CloneToolManifests shared raw JSON backing array")
	}

	tasks := []SubAgentTask{{ID: "t1", Instruction: "do"}}
	tasksClone := CloneSubAgentTasks(tasks)
	tasksClone[0].Instruction = "changed"
	if tasks[0].Instruction != "do" {
		t.Fatal("CloneSubAgentTasks shared slice")
	}

	options := []SelectOption{{Label: "A", Value: "a"}}
	optionsClone := CloneSelectOptions(options)
	optionsClone[0].Value = "changed"
	if options[0].Value != "a" {
		t.Fatal("CloneSelectOptions shared slice")
	}

	metadata := map[string]any{
		"strings": []string{"a"},
		"map":     map[string]string{"k": "v"},
	}
	metadataClone := CloneMetadata(metadata)
	metadataClone["strings"].([]string)[0] = "changed"
	metadataClone["map"].(map[string]string)["k"] = "changed"
	if metadata["strings"].([]string)[0] != "a" || metadata["map"].(map[string]string)["k"] != "v" {
		t.Fatal("CloneMetadata did not deep-copy")
	}

}
