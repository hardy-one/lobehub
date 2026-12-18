package tracing_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

func TestComputePromptHashVectors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		systemPrompt string
		schema       any
		want         string
	}{
		{
			name:         "object schema matches JavaScript serialization",
			systemPrompt: "you are a helpful agent",
			schema:       map[string]any{"type": "object"},
			want:         "db3565",
		},
		{
			name:         "nil schema is empty like undefined",
			systemPrompt: "prompt",
			schema:       nil,
			want:         "35a0c7",
		},
		{
			name:         "JSON null schema serializes null",
			systemPrompt: "prompt",
			schema:       json.RawMessage("null"),
			want:         "6d9dc6",
		},
		{
			name:         "string schema serializes with JSON quotes",
			systemPrompt: "prompt",
			schema:       "abc",
			want:         "8a4b0d",
		},
		{
			name:         "map keys are sorted (Go encoding/json)",
			systemPrompt: "prompt",
			schema:       map[string]any{"b": 2, "a": 1},
			want:         "8b690a",
		},
		{
			name:         "HTML characters are escaped (Go encoding/json)",
			systemPrompt: "prompt",
			schema:       map[string]any{"note": "<tag>&"},
			want:         "1472f7",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tracing.ComputePromptHash(tc.systemPrompt, tc.schema)
			if err != nil {
				t.Fatalf("ComputePromptHash: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ComputePromptHash = %q, want %q", got, tc.want)
			}
			if len(got) != 6 {
				t.Fatalf("hash length = %d, want 6", len(got))
			}
		})
	}
}

func TestComputePromptHashDistinguishesMissingAndEmptySchema(t *testing.T) {
	t.Parallel()

	missing, err := tracing.ComputePromptHash("prompt", nil)
	if err != nil {
		t.Fatalf("ComputePromptHash(nil): %v", err)
	}
	empty, err := tracing.ComputePromptHash("prompt", map[string]any{})
	if err != nil {
		t.Fatalf("ComputePromptHash({}): %v", err)
	}
	if missing == empty {
		t.Fatalf("nil schema and empty object schema both hashed to %q", missing)
	}

	changedPrompt, err := tracing.ComputePromptHash("prompt-A", map[string]any{"type": "object"})
	if err != nil {
		t.Fatalf("ComputePromptHash prompt: %v", err)
	}
	changedSchema, err := tracing.ComputePromptHash("prompt-B", map[string]any{"type": "object"})
	if err != nil {
		t.Fatalf("ComputePromptHash schema: %v", err)
	}
	if changedPrompt == changedSchema {
		t.Fatal("changing the system prompt did not change the hash")
	}
}

func TestComputePromptHashStructOrderAndMarshalError(t *testing.T) {
	t.Parallel()

	type orderedSchema struct {
		B int `json:"b"`
		A int `json:"a"`
	}
	fromStruct, err := tracing.ComputePromptHash("prompt", orderedSchema{B: 1, A: 2})
	if err != nil {
		t.Fatalf("ComputePromptHash struct: %v", err)
	}
	fromMap, err := tracing.ComputePromptHash("prompt", map[string]any{"b": 1, "a": 2})
	if err != nil {
		t.Fatalf("ComputePromptHash map: %v", err)
	}
	if fromStruct == fromMap {
		t.Fatal("struct field order and sorted map order unexpectedly produced the same hash")
	}

	if _, err := tracing.ComputePromptHash("prompt", func() {}); err == nil {
		t.Fatal("expected an error for an unmarshalable schema")
	}
}

func TestComputeInputHashVectors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input any
		want  string
	}{
		{
			name:  "string hashed as-is",
			input: "hello",
			want:  "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		},
		{
			name:  "string that looks like JSON is not reserialized",
			input: `{"a": 1}`,
			want:  "f9d86028c6e0d64e225186f96acb69338b2c59764df79162107f5c4bb34d1310",
		},
		{
			name:  "object serialized",
			input: map[string]any{"a": 1},
			want:  "015abd7f5cc57a2dd94b7590f04ad8084273905ee33ec5cebeae62276a97f862",
		},
		{
			name:  "map keys are sorted (Go encoding/json)",
			input: map[string]any{"b": 2, "a": 1},
			want:  "43258cff783fe7036d8a43033f830adfc60ec037382473548ac742b888292777",
		},
		{
			name:  "array serialized",
			input: []any{1, "x"},
			want:  "b1aafb0d4ee706f1fe2ea1f8a4d7d84ec4c24870a2b91d2da6f2ddb0c2249dcf",
		},
		{
			name:  "nil serialized as JSON null",
			input: nil,
			want:  "74234e98afe7498fb5daf1f36ac2d78acc339464f950703b8c019892f982b90b",
		},
		{
			name:  "HTML characters are escaped (Go encoding/json)",
			input: map[string]any{"note": "<tag>&"},
			want:  "e61e00b1e15b648212285f1392b51e0c2499a73edd3237bf686ea769df557071",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tracing.ComputeInputHash(tc.input)
			if err != nil {
				t.Fatalf("ComputeInputHash: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ComputeInputHash = %q, want %q", got, tc.want)
			}
			if len(got) != 64 {
				t.Fatalf("hash length = %d, want 64", len(got))
			}
		})
	}
}

func TestComputeInputHashMarshalError(t *testing.T) {
	t.Parallel()

	if _, err := tracing.ComputeInputHash(func() {}); err == nil {
		t.Fatal("expected an error for an unmarshalable input")
	}
}

func TestResolveInputHintPrecedenceAndTruncation(t *testing.T) {
	t.Parallel()

	input := []any{
		map[string]any{"role": "system", "content": "be helpful"},
		map[string]any{"role": "user", "content": "auto extracted"},
	}

	override := "explicit override"
	if got := tracing.ResolveInputHint(&override, input); got == nil || *got != "explicit override" {
		t.Fatalf("ResolveInputHint override = %v, want explicit override", got)
	}

	empty := ""
	if got := tracing.ResolveInputHint(&empty, input); got == nil || *got != "" {
		t.Fatalf("ResolveInputHint empty override = %v, want empty string", got)
	}

	long := strings.Repeat("x", 500)
	if got := tracing.ResolveInputHint(&long, input); got == nil || len([]rune(*got)) != 200 {
		t.Fatalf("ResolveInputHint long override = %q (runes=%d), want 200 runes", derefString(got), runeLen(got))
	}

	if got := tracing.ResolveInputHint(nil, input); got == nil || *got != "auto extracted" {
		t.Fatalf("ResolveInputHint auto = %v, want auto extracted", got)
	}
}

func TestResolveInputHintUnicodeTruncation(t *testing.T) {
	t.Parallel()

	chinese := strings.Repeat("中", 250)
	got := tracing.ResolveInputHint(nil, chinese)
	if got == nil {
		t.Fatal("ResolveInputHint returned nil")
	}
	if !utf8.ValidString(*got) {
		t.Fatal("truncated hint is not valid UTF-8")
	}
	if runes := []rune(*got); len(runes) != tracing.InputHintMaxLength {
		t.Fatalf("rune count = %d, want %d", len(runes), tracing.InputHintMaxLength)
	}

	emoji := strings.Repeat("😀", 201)
	got = tracing.ResolveInputHint(nil, emoji)
	if got == nil || !utf8.ValidString(*got) {
		t.Fatalf("emoji hint is nil or invalid UTF-8: %v", got)
	}
	if runes := []rune(*got); len(runes) != 200 {
		t.Fatalf("emoji rune count = %d, want 200 (JS slice would count UTF-16 units)", len(runes))
	}
}

func TestExtractInputHintShapes(t *testing.T) {
	t.Parallel()

	type hintMessage struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}

	cases := []struct {
		name       string
		input      any
		want       *string
		wantExists bool
	}{
		{
			name:       "string input",
			input:      "hello",
			want:       strPtr("hello"),
			wantExists: true,
		},
		{
			name: "skips system and assistant messages",
			input: []any{
				map[string]any{"role": "system", "content": "sys"},
				map[string]any{"role": "assistant", "content": "assistant"},
				map[string]any{"role": "user", "content": "first user"},
				map[string]any{"role": "user", "content": "second user"},
			},
			want:       strPtr("first user"),
			wantExists: true,
		},
		{
			name: "typed map slice",
			input: []map[string]any{
				{"role": "user", "content": "typed map"},
			},
			want:       strPtr("typed map"),
			wantExists: true,
		},
		{
			name: "typed struct slice",
			input: []hintMessage{
				{Role: "system", Content: "sys"},
				{Role: "user", Content: "typed struct"},
			},
			want:       strPtr("typed struct"),
			wantExists: true,
		},
		{
			name: "first user with non-string content stops extraction",
			input: []any{
				map[string]any{"role": "user", "content": []any{"part"}},
				map[string]any{"role": "user", "content": "later user"},
			},
		},
		{
			name: "first user with missing content stops extraction",
			input: []any{
				map[string]any{"role": "user"},
				map[string]any{"role": "user", "content": "later user"},
			},
		},
		{
			name:  "no user message",
			input: []any{map[string]any{"role": "assistant", "content": "hi"}},
		},
		{
			name:  "role comparison is exact",
			input: []any{map[string]any{"role": "User", "content": "hi"}},
		},
		{
			name:  "object input",
			input: map[string]any{"role": "user", "content": "hi"},
		},
		{
			name:  "number input",
			input: 42,
		},
		{
			name:  "nil input",
			input: nil,
		},
		{
			name:       "empty string input is preserved",
			input:      "",
			want:       strPtr(""),
			wantExists: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := tracing.ExtractInputHint(tc.input)
			if !tc.wantExists {
				if got != nil {
					t.Fatalf("ExtractInputHint = %q, want nil", *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("ExtractInputHint = nil, want %q", *tc.want)
			}
			if *got != *tc.want {
				t.Fatalf("ExtractInputHint = %q, want %q", *got, *tc.want)
			}
		})
	}
}

func runeLen(value *string) int {
	if value == nil {
		return 0
	}
	return len([]rune(*value))
}

func strPtr(value string) *string {
	return &value
}
