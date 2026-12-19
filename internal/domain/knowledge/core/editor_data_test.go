package core

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func ptrString(value string) *string { return &value }

func TestIsValidEditorData(t *testing.T) {
	valid := map[string]any{
		"root": map[string]any{
			"type":     "root",
			"children": []any{map[string]any{"type": "paragraph"}},
		},
	}
	cases := []struct {
		name  string
		value any
		want  bool
	}{
		{"valid", valid, true},
		{"nil", nil, false},
		{"array", []any{}, false},
		{"empty object", map[string]any{}, false},
		{"root missing", map[string]any{"content": "x"}, false},
		{"root nil", map[string]any{"root": nil}, false},
		{"root not object", map[string]any{"root": "root"}, false},
		{"root wrong type", map[string]any{"root": map[string]any{"type": "doc", "children": []any{1}}}, false},
		{"children missing", map[string]any{"root": map[string]any{"type": "root"}}, false},
		{"children empty", map[string]any{"root": map[string]any{"type": "root", "children": []any{}}}, false},
		{"children not array", map[string]any{"root": map[string]any{"type": "root", "children": "x"}}, false},
		{"older cli doc shape", map[string]any{"type": "doc", "content": "x"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsValidEditorData(tc.value); got != tc.want {
				t.Fatalf("IsValidEditorData(%#v) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestExtractMarkdownH1Title(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		wantContent string
		wantTitle   string
		wantOK      bool
	}{
		{"leading h1", "# My Title\n\nbody line", "body line", "My Title", true},
		{"leading blank lines", "\n\n# Hi\nbody", "body", "Hi", true},
		{"no h1", "just body\n## Secondary", "just body\n## Secondary", "", false},
		{"h2 is not h1", "## Not H1\nbody", "## Not H1\nbody", "", false},
		{"empty h1 title", "#   \nbody", "#   \nbody", "", false},
		{"trims heading", "#   Spaced Title   \nbody", "body", "Spaced Title", true},
		{"three leading spaces", "   # Spaced Title\nbody", "body", "Spaced Title", true},
		{"four spaces is code", "    # install dependencies\n    npm install", "    # install dependencies\n    npm install", "", false},
		{"tab is code", "\t# install dependencies\n\tnpm install", "\t# install dependencies\n\tnpm install", "", false},
		{"crlf normalized only when stripped", "# Title\r\n\r\nline one\r\nline two", "line one\nline two", "Title", true},
		{"lone cr text preserved when no h1", "#\rnot a heading\nbody", "#\rnot a heading\nbody", "", false},
		{"h1 trailing hashes kept in title", "# Title ###\nbody", "body", "Title ###", true},
		{"empty content", "", "", "", false},
		{"only blank lines", "\n\n  \n", "\n\n  \n", "", false},
		{"whitespace after hash but before tab text", "# \tTabbed Title\nbody", "body", "Tabbed Title", true},
		{"unicode title", "# 集群与设备 — 讨论纪要\n\n来源", "来源", "集群与设备 — 讨论纪要", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotContent, gotTitle, gotOK := ExtractMarkdownH1Title(tc.content)
			if gotContent != tc.wantContent || gotTitle != tc.wantTitle || gotOK != tc.wantOK {
				t.Fatalf(
					"ExtractMarkdownH1Title(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.content, gotContent, gotTitle, gotOK, tc.wantContent, tc.wantTitle, tc.wantOK,
				)
			}
		})
	}
}

func TestStripTitleHeading(t *testing.T) {
	cases := []struct {
		name    string
		content string
		title   string
		want    string
	}{
		{
			"equal ignoring case spacing closing hashes",
			"# Weekly  Report #\n\nbody",
			"weekly report",
			"body",
		},
		{
			"heading differs by suffix",
			"# 任务验证未通过汇总\n\nbody",
			"任务验证未通过汇总（T-77）",
			"body",
		},
		{
			"heading differs by parenthesized suffix",
			"# Report (2026-10-20)\n\nbody",
			"Report",
			"body",
		},
		{
			"heading names something else",
			"# Background\n\nbody",
			"Launch plan",
			"# Background\n\nbody",
		},
		{
			"shared prefix ending mid-word is different",
			"# Plan\n\nbody",
			"Planning notes",
			"# Plan\n\nbody",
		},
		{
			"deeper heading kept",
			"## Report\n\nbody",
			"Report",
			"## Report\n\nbody",
		},
		{
			"no title kept",
			"# Report\n\nbody",
			"",
			"# Report\n\nbody",
		},
		{
			"no heading kept",
			"body",
			"Report",
			"body",
		},
		{
			"title suffix starting with digit kept",
			"# Report2\n\nbody",
			"Report",
			"# Report2\n\nbody",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StripTitleHeading(tc.content, tc.title); got != tc.want {
				t.Fatalf("StripTitleHeading(%q, %q) = %q, want %q", tc.content, tc.title, got, tc.want)
			}
		})
	}
}

func TestCountEditorDataText(t *testing.T) {
	t.Run("sums text across nested nodes", func(t *testing.T) {
		editorData := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{
						"type": "paragraph",
						"children": []any{
							map[string]any{"type": "text", "text": "abc"},
						},
					},
					map[string]any{
						"type": "list",
						"children": []any{
							map[string]any{
								"type": "listitem",
								"children": []any{
									map[string]any{"type": "text", "text": "de"},
								},
							},
						},
					},
				},
			},
		}
		if got := CountEditorDataText(editorData); got != 5 {
			t.Fatalf("CountEditorDataText = %d, want 5", got)
		}
	})

	t.Run("counts code blocks and math body", func(t *testing.T) {
		editorData := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{"type": "code", "code": strings.Repeat("x", 500), "children": []any{}},
					map[string]any{"type": "math", "code": strings.Repeat("y", 40)},
				},
			},
		}
		if got := CountEditorDataText(editorData); got != 540 {
			t.Fatalf("CountEditorDataText = %d, want 540", got)
		}
	})

	t.Run("nested unknown nodes still walked", func(t *testing.T) {
		editorData := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{
						"type": "unknown-node",
						"text": "root-text",
						"children": []any{
							map[string]any{"type": "text", "text": "child"},
							nil,
							"not-a-node",
							[]any{map[string]any{"type": "text", "text": "ignored-array-node"}},
						},
					},
				},
			},
		}
		// The text node inside a JS array is skipped because arrays do not
		// carry fields or a children property.
		if got := CountEditorDataText(editorData); got != len("root-text")+len("child") {
			t.Fatalf("CountEditorDataText = %d, want %d", got, len("root-text")+len("child"))
		}
	})

	t.Run("counts UTF-16 code units", func(t *testing.T) {
		editorData := map[string]any{
			"root": map[string]any{
				"type": "root",
				"children": []any{
					map[string]any{"type": "text", "text": "a🐛b"},
				},
			},
		}
		if got := CountEditorDataText(editorData); got != 4 {
			t.Fatalf("CountEditorDataText = %d, want 4 UTF-16 units", got)
		}
	})

	t.Run("invalid editor data counts zero", func(t *testing.T) {
		if got := CountEditorDataText(nil); got != 0 {
			t.Fatalf("nil = %d, want 0", got)
		}
		if got := CountEditorDataText(map[string]any{"root": map[string]any{}}); got != 0 {
			t.Fatalf("invalid root = %d, want 0", got)
		}
	})
}

func TestMeasureDocumentCharCount(t *testing.T) {
	editorData := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "text", "text": "editor-longer"},
			},
		},
	}
	if got := MeasureDocumentCharCount(nil, nil); got != 0 {
		t.Fatalf("empty = %d, want 0", got)
	}
	content := "abc"
	if got := MeasureDocumentCharCount(&content, nil); got != 3 {
		t.Fatalf("content only = %d, want 3", got)
	}
	if got := MeasureDocumentCharCount(&content, editorData); got != len("editor-longer") {
		t.Fatalf("editor data wins = %d, want %d", got, len("editor-longer"))
	}
	longContent := strings.Repeat("x", 20)
	if got := MeasureDocumentCharCount(&longContent, editorData); got != 20 {
		t.Fatalf("content wins = %d, want 20", got)
	}
	emoji := "🐛"
	if got := MeasureDocumentCharCount(&emoji, nil); got != 2 {
		t.Fatalf("emoji content = %d, want 2 UTF-16 units", got)
	}
}

func TestResolveDocumentWrite(t *testing.T) {
	ctx := context.Background()
	validEditorData := map[string]any{
		"root": map[string]any{
			"type":     "root",
			"children": []any{map[string]any{"type": "paragraph"}},
		},
	}
	builtSnapshot := map[string]any{
		"root": map[string]any{
			"type":     "root",
			"children": []any{map[string]any{"type": "paragraph"}},
		},
	}
	var builtInputs []string
	builder := MarkdownSnapshotBuilderFunc(func(_ context.Context, content string) (MarkdownEditorSnapshot, error) {
		builtInputs = append(builtInputs, content)
		return MarkdownEditorSnapshot{Content: content, EditorData: builtSnapshot}, nil
	})

	t.Run("keeps valid editorData untouched", func(t *testing.T) {
		content := "x"
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content:    &content,
			EditorData: validEditorData,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved.Content == nil || *resolved.Content != "x" {
			t.Fatalf("content = %v, want x", resolved.Content)
		}
		if reflect.ValueOf(resolved.EditorData).Pointer() != reflect.ValueOf(validEditorData).Pointer() {
			t.Fatal("valid editorData was not kept as-is")
		}
		if len(builtInputs) != 0 {
			t.Fatalf("builder called unexpectedly with %v", builtInputs)
		}
	})

	t.Run("replaces older cli doc shape via builder", func(t *testing.T) {
		content := "## Tick Log\n\n- tick 1\n"
		oldShape := map[string]any{"content": content, "type": "doc"}
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content:    &content,
			EditorData: oldShape,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !IsValidEditorData(resolved.EditorData) {
			t.Fatalf("expected a valid snapshot, got %#v", resolved.EditorData)
		}
		if len(builtInputs) != 1 || builtInputs[0] != content {
			t.Fatalf("builder inputs = %v, want [%q]", builtInputs, content)
		}
	})

	t.Run("builds editorData when only content is sent", func(t *testing.T) {
		content := "## Tick Log\n\n- tick 1\n"
		before := len(builtInputs)
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{Content: &content})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(builtInputs) != before+1 {
			t.Fatalf("builder call count = %d, want %d", len(builtInputs), before+1)
		}
		if reflect.ValueOf(resolved.EditorData).Pointer() != reflect.ValueOf(builtSnapshot).Pointer() {
			t.Fatal("resolved editorData was not the snapshot editorData")
		}
	})

	t.Run("leaves folders and metadata-only updates alone", func(t *testing.T) {
		empty := ""
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content:  &empty,
			FileType: CustomFolderFileType,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved.Content == nil || *resolved.Content != "" || resolved.EditorData != nil {
			t.Fatalf("unexpected resolved folder write: %#v", resolved)
		}

		resolved, err = ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved.Content != nil || resolved.EditorData != nil {
			t.Fatalf("unexpected metadata-only result: %#v", resolved)
		}
	})

	t.Run("folder with invalid editorData passes it through", func(t *testing.T) {
		empty := ""
		invalid := map[string]any{"content": "x", "type": "doc"}
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content:    &empty,
			EditorData: invalid,
			FileType:   CustomFolderFileType,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if reflect.ValueOf(resolved.EditorData).Pointer() != reflect.ValueOf(invalid).Pointer() {
			t.Fatal("folder invalid editorData was not returned as-is")
		}
	})

	t.Run("never builds or keeps editorData for an HTML document", func(t *testing.T) {
		content := "<!doctype html><html><body><h1>Report</h1></body></html>"
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content:    &content,
			EditorData: validEditorData,
			FileType:   HTMLDocumentFileType,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved.Content == nil || *resolved.Content != content || resolved.EditorData != nil {
			t.Fatalf("unexpected HTML result: %#v", resolved)
		}
	})

	t.Run("drops title heading before building snapshot", func(t *testing.T) {
		content := "# 集群与设备 — 讨论纪要\n\n来源：eval 频道\n"
		before := len(builtInputs)
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content: &content,
			Title:   "集群与设备 — 讨论纪要",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved.Content == nil || *resolved.Content != "来源：eval 频道\n" {
			t.Fatalf("content = %v, want title heading removed", resolved.Content)
		}
		if len(builtInputs) != before+1 || builtInputs[len(builtInputs)-1] != "来源：eval 频道\n" {
			t.Fatalf("builder input = %q, want stripped body", builtInputs[len(builtInputs)-1])
		}
	})

	t.Run("keeps content saved with valid editorData", func(t *testing.T) {
		content := "# Plan\n\nbody"
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{
			Content:    &content,
			EditorData: validEditorData,
			Title:      "Plan",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved.Content == nil || *resolved.Content != content {
			t.Fatalf("content = %v, want original", resolved.Content)
		}
	})

	t.Run("empty content with pointer still builds", func(t *testing.T) {
		empty := ""
		before := len(builtInputs)
		resolved, err := ResolveDocumentWrite(ctx, builder, ResolveDocumentWriteParams{Content: &empty})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(builtInputs) != before+1 || builtInputs[len(builtInputs)-1] != "" {
			t.Fatalf("builder input = %v, want empty string", builtInputs)
		}
		if resolved.Content == nil || *resolved.Content != "" {
			t.Fatalf("content = %v, want empty", resolved.Content)
		}
	})

	t.Run("builder error propagates", func(t *testing.T) {
		wantErr := errors.New("worker unavailable")
		failing := MarkdownSnapshotBuilderFunc(func(context.Context, string) (MarkdownEditorSnapshot, error) {
			return MarkdownEditorSnapshot{}, wantErr
		})
		content := "body"
		_, err := ResolveDocumentWrite(ctx, failing, ResolveDocumentWriteParams{Content: &content})
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
	})

	t.Run("missing builder returns typed error", func(t *testing.T) {
		content := "body"
		_, err := ResolveDocumentWrite(ctx, nil, ResolveDocumentWriteParams{Content: &content})
		if !errors.Is(err, ErrMarkdownSnapshotBuilderRequired) {
			t.Fatalf("err = %v, want ErrMarkdownSnapshotBuilderRequired", err)
		}
	})
}
