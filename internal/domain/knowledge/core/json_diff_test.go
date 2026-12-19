package core

import (
	"reflect"
	"strings"
	"testing"
)

func createTextNode(id, text string) map[string]any {
	return map[string]any{
		"detail":  0,
		"format":  0,
		"id":      id,
		"mode":    "normal",
		"style":   "",
		"text":    text,
		"type":    "text",
		"version": 1,
	}
}

func createParagraphNode(id string, text string) map[string]any {
	children := []any{}
	if text != "" {
		children = []any{createTextNode(id+"-text", text)}
	}
	return map[string]any{
		"children":   children,
		"direction":  nil,
		"format":     "start",
		"id":         id,
		"indent":     0,
		"textFormat": 0,
		"textStyle":  "",
		"type":       "paragraph",
		"version":    1,
	}
}

func TestCreateAndApplyJSONPatchBaselineCases(t *testing.T) {
	t.Run("emits an array delta for semantically matched deletions", func(t *testing.T) {
		base := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("1", ""),
			createParagraphNode("2", ""),
			createParagraphNode("3", "tail"),
		}}}
		current := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("1", ""),
			createParagraphNode("3", "tail"),
		}}}

		patch := CreateJSONPatch(base, current)
		want := map[string]any{
			"root": map[string]any{
				"children": map[string]any{
					"_1": []any{createParagraphNode("2", ""), 0, 0},
					"_t": "a",
				},
			},
		}
		if !reflect.DeepEqual(patch, want) {
			t.Fatalf("patch = %#v, want %#v", patch, want)
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if !reflect.DeepEqual(applied, current) {
			t.Fatalf("applied = %#v, want %#v", applied, current)
		}
	})

	t.Run("emits an array delta for semantically matched insertions", func(t *testing.T) {
		base := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("1", ""),
			createParagraphNode("3", "tail"),
		}}}
		current := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("1", ""),
			createParagraphNode("2", ""),
			createParagraphNode("3", "tail"),
		}}}

		patch := CreateJSONPatch(base, current)
		want := map[string]any{
			"root": map[string]any{
				"children": map[string]any{
					"1":  []any{createParagraphNode("2", "")},
					"_t": "a",
				},
			},
		}
		if !reflect.DeepEqual(patch, want) {
			t.Fatalf("patch = %#v, want %#v", patch, want)
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if !reflect.DeepEqual(applied, current) {
			t.Fatalf("applied = %#v, want %#v", applied, current)
		}
	})

	t.Run("aligns rekeyed lexical nodes without degrading into array removals", func(t *testing.T) {
		base := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("p-1", "alpha"),
			createParagraphNode("p-2", "beta"),
			createParagraphNode("p-3", "gamma"),
		}}}
		current := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("next-1", "alpha"),
			createParagraphNode("next-2", "beta updated"),
			createParagraphNode("next-3", "gamma"),
		}}}

		patch := CreateJSONPatch(base, current)
		if patch == nil {
			t.Fatal("expected a patch")
		}
		childDelta := patch["root"].(map[string]any)["children"].(map[string]any)
		if childDelta["_t"] != "a" {
			t.Fatalf("child delta _t = %v, want a", childDelta["_t"])
		}
		for key := range childDelta {
			if key != "_t" && strings.HasPrefix(key, "_") {
				t.Fatalf("unexpected removal/move key %q in %#v", key, childDelta)
			}
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if !reflect.DeepEqual(applied, current) {
			t.Fatalf("applied = %#v, want %#v", applied, current)
		}
	})

	t.Run("returns nil when documents are identical", func(t *testing.T) {
		document := map[string]any{"root": map[string]any{"children": []any{
			createParagraphNode("1", "alpha"),
		}}}
		if patch := CreateJSONPatch(document, document); patch != nil {
			t.Fatalf("expected nil patch, got %#v", patch)
		}
	})
}

func TestCreateAndApplyJSONPatchAdditional(t *testing.T) {
	t.Run("object property add change remove and null", func(t *testing.T) {
		base := map[string]any{
			"removed": nil,
			"changed": "old",
			"stable":  1,
			"nested":  map[string]any{"a": true},
		}
		current := map[string]any{
			"changed": "new",
			"stable":  1,
			"added":   nil,
			"nested":  map[string]any{"b": false},
		}
		patch := CreateJSONPatch(base, current)
		want := map[string]any{
			"removed": []any{nil, 0, 0},
			"changed": []any{"old", "new"},
			"added":   []any{nil},
			"nested": map[string]any{
				"a": []any{true, 0, 0},
				"b": []any{false},
			},
		}
		if !reflect.DeepEqual(patch, want) {
			t.Fatalf("patch = %#v, want %#v", patch, want)
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if !reflect.DeepEqual(applied, current) {
			t.Fatalf("applied = %#v, want %#v", applied, current)
		}
	})

	t.Run("array primitives insertion deletion and nested value", func(t *testing.T) {
		base := map[string]any{"items": []any{"a", "b", "c"}}
		current := map[string]any{"items": []any{"a", "x", "c", "d"}}
		patch := CreateJSONPatch(base, current)
		if patch == nil {
			t.Fatal("expected patch")
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if !reflect.DeepEqual(applied, current) {
			t.Fatalf("applied = %#v, want %#v", applied, current)
		}
	})

	t.Run("array insertion at head and tail", func(t *testing.T) {
		cases := []struct {
			name    string
			base    []any
			current []any
		}{
			{"prepend", []any{"a", "b"}, []any{"z", "a", "b"}},
			{"append", []any{"a", "b"}, []any{"a", "b", "z"}},
			{"remove head", []any{"a", "b"}, []any{"b"}},
			{"remove tail", []any{"a", "b"}, []any{"a"}},
			{"replace middle", []any{"a", "b", "c"}, []any{"a", "x", "c"}},
			{"empty to values", []any{}, []any{"a", "b"}},
			{"values to empty", []any{"a", "b"}, []any{}},
			{"subsequence reorder", []any{"a", "b", "c", "d"}, []any{"b", "a", "d"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				base := map[string]any{"items": tc.base}
				current := map[string]any{"items": tc.current}
				patch := CreateJSONPatch(base, current)
				applied, err := ApplyJSONPatch(base, patch)
				if err != nil {
					t.Fatalf("ApplyJSONPatch error: %v", err)
				}
				if !reflect.DeepEqual(applied, current) {
					t.Fatalf("applied = %#v, want %#v (patch %#v)", applied, current, patch)
				}
			})
		}
	})

	t.Run("hash ignores id and text at every depth", func(t *testing.T) {
		base := map[string]any{"nodes": []any{
			map[string]any{"id": "a", "text": "old", "type": "text", "keep": 1},
			map[string]any{"id": "b", "text": "same", "type": "text", "keep": 2},
		}}
		current := map[string]any{"nodes": []any{
			map[string]any{"id": "c", "text": "new", "type": "text", "keep": 1},
			map[string]any{"id": "d", "text": "same", "type": "text", "keep": 2},
		}}
		patch := CreateJSONPatch(base, current)
		nodesDelta := patch["nodes"].(map[string]any)
		if _, exists := nodesDelta["_0"]; exists {
			t.Fatalf("rekeyed node was removed: %#v", nodesDelta)
		}
		if _, exists := nodesDelta["_1"]; exists {
			t.Fatalf("rekeyed node was removed: %#v", nodesDelta)
		}
		wantNodes := map[string]any{
			"0":  map[string]any{"id": []any{"a", "c"}, "text": []any{"old", "new"}},
			"1":  map[string]any{"id": []any{"b", "d"}},
			"_t": "a",
		}
		if !reflect.DeepEqual(nodesDelta, wantNodes) {
			t.Fatalf("nodes delta = %#v, want %#v", nodesDelta, wantNodes)
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if !reflect.DeepEqual(applied, current) {
			t.Fatalf("applied = %#v, want %#v", applied, current)
		}
	})

	t.Run("apply clones base and diff clones values", func(t *testing.T) {
		base := map[string]any{"nested": map[string]any{"value": "old"}, "list": []any{"a"}}
		current := map[string]any{"nested": map[string]any{"value": "new"}, "list": []any{"a", "b"}}
		patch := CreateJSONPatch(base, current)
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if base["nested"].(map[string]any)["value"] != "old" {
			t.Fatal("base was mutated by ApplyJSONPatch")
		}
		if len(base["list"].([]any)) != 1 {
			t.Fatal("base list was mutated by ApplyJSONPatch")
		}
		// Mutating applied result must not mutate base.
		applied["nested"].(map[string]any)["value"] = "changed"
		if base["nested"].(map[string]any)["value"] != "old" {
			t.Fatal("applied result shares nested map with base")
		}
		// Mutating current must not mutate the cloned patch value.
		current["nested"].(map[string]any)["value"] = "mutated-current"
		reapplied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch error: %v", err)
		}
		if reapplied["nested"].(map[string]any)["value"] != "new" {
			t.Fatalf("patch value was not cloned: %#v", reapplied)
		}
	})

	t.Run("nil patch returns cloned base and invalid patch errors", func(t *testing.T) {
		base := map[string]any{"a": 1}
		applied, err := ApplyJSONPatch(base, nil)
		if err != nil {
			t.Fatalf("ApplyJSONPatch(nil) error: %v", err)
		}
		if !reflect.DeepEqual(applied, base) {
			t.Fatalf("applied = %#v, want %#v", applied, base)
		}
		_, err = ApplyJSONPatch(base, JSONDelta{"_t": "bad"})
		if err == nil {
			t.Fatal("expected error for invalid type marker")
		}
		_, err = ApplyJSONPatch(base, JSONDelta{"a": []any{1, 2, 3, 4}})
		if err == nil {
			t.Fatal("expected error for invalid leaf delta")
		}
	})

	t.Run("array move delta still applies", func(t *testing.T) {
		base := map[string]any{"items": []any{"a", "b", "c"}}
		patch := JSONDelta{
			"items": map[string]any{
				"_t": "a",
				"_0": []any{"a", 2, 3},
			},
		}
		applied, err := ApplyJSONPatch(base, patch)
		if err != nil {
			t.Fatalf("ApplyJSONPatch move error: %v", err)
		}
		want := map[string]any{"items": []any{"b", "c", "a"}}
		if !reflect.DeepEqual(applied, want) {
			t.Fatalf("applied = %#v, want %#v", applied, want)
		}
	})
}

func TestIsOversizedJSONPatch(t *testing.T) {
	snapshot := map[string]any{"root": map[string]any{"text": "abcdef"}}
	patch := JSONDelta{"root": map[string]any{"text": []any{"abcdef", "ghijkl"}}}
	patchLength := len(`{"root":{"text":["abcdef","ghijkl"]}}`)
	snapshotLength := len(`{"root":{"text":"abcdef"}}`)

	if patchLength != 37 || snapshotLength != 26 {
		t.Fatalf("test fixture lengths changed: patch=%d snapshot=%d", patchLength, snapshotLength)
	}
	if IsOversizedJSONPatch(patch, snapshot, 2) {
		t.Fatal("37 > 26*2 is false, want false")
	}
	if !IsOversizedJSONPatch(patch, snapshot, 1) {
		t.Fatal("37 > 26*1 is true, want true")
	}
	// UTF-16 length for non-BMP characters counts two code units each.
	emojiSnapshot := map[string]any{"x": "🐛"}
	emojiPatch := JSONDelta{"x": []any{"🐛", "a"}}
	if IsOversizedJSONPatch(emojiPatch, emojiSnapshot, 10) {
		t.Fatal("small emoji patch should not be oversized at threshold 10")
	}
}
