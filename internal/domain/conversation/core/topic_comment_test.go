package core_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func TestTopicCommentNormalizationAndSizeRules(t *testing.T) {
	content, ok := core.NormalizeTopicCommentContent("  hello  ")
	if !ok || content != "hello" {
		t.Fatalf("NormalizeTopicCommentContent = %q, %v", content, ok)
	}
	for _, value := range []string{"", "   ", strings.Repeat("a", 10001), strings.Repeat("😀", 5001)} {
		if _, ok := core.NormalizeTopicCommentContent(value); ok {
			t.Fatalf("NormalizeTopicCommentContent accepted invalid value of length %d", utf8.RuneCountInString(value))
		}
	}
	if _, ok := core.NormalizeTopicCommentContent(strings.Repeat("a", 10000)); !ok {
		t.Fatal("NormalizeTopicCommentContent rejected 10000 chars")
	}
	if _, ok := core.NormalizeTopicCommentContent(strings.Repeat("😀", 5000)); !ok {
		t.Fatal("NormalizeTopicCommentContent rejected 5000 emoji (10000 UTF-16 units)")
	}

	clientID, ok := core.NormalizeTopicCommentClientID("  client  ")
	if !ok || clientID != "client" {
		t.Fatalf("NormalizeTopicCommentClientID = %q, %v", clientID, ok)
	}
	if _, ok := core.NormalizeTopicCommentClientID("  "); ok {
		t.Fatal("NormalizeTopicCommentClientID accepted blank")
	}
	if _, ok := core.NormalizeTopicCommentClientID(strings.Repeat("a", 256)); ok {
		t.Fatal("NormalizeTopicCommentClientID accepted 256 chars")
	}

	if !core.ValidateTopicCommentEditorData(nil) {
		t.Fatal("nil editorData should be valid")
	}
	if !core.ValidateTopicCommentEditorData(map[string]any{"k": "v"}) {
		t.Fatal("small editorData should be valid")
	}
	if core.ValidateTopicCommentEditorData(map[string]any{"big": strings.Repeat("x", core.TopicCommentMaxEditorDataBytes)}) {
		t.Fatal("oversized editorData should be invalid")
	}
	if core.ValidateTopicCommentEditorData(map[string]any{"bad": func() {}}) {
		t.Fatal("unmarshalable editorData should be invalid")
	}
}

func TestTopicCommentTruncateAndAnchorPreview(t *testing.T) {
	if got := core.TruncateSurrogateSafe(strings.Repeat("a", 300), 200); got != strings.Repeat("a", 200) {
		t.Fatalf("plain truncate = %q", got)
	}
	if got := core.TruncateSurrogateSafe("hello 😀", 200); got != "hello 😀" {
		t.Fatalf("short unchanged = %q", got)
	}
	if got := core.TruncateSurrogateSafe(strings.Repeat("a", 199)+"😀tail", 200); got != strings.Repeat("a", 199) {
		t.Fatalf("split emoji truncate = %q", got)
	}
	if got := core.TruncateSurrogateSafe(strings.Repeat("a", 198)+"😀tail", 200); got != strings.Repeat("a", 198)+"😀" {
		t.Fatalf("exact boundary truncate = %q", got)
	}
	if got := core.TruncateSurrogateSafe("anything", 0); got != "" {
		t.Fatalf("zero max = %q", got)
	}

	if got := core.BuildTopicCommentAnchorPreviewExcerpt(nil); got != "" {
		t.Fatalf("nil excerpt = %q", got)
	}
	blank := "  \n\t "
	if got := core.BuildTopicCommentAnchorPreviewExcerpt(&blank); got != "" {
		t.Fatalf("blank excerpt = %q", got)
	}
	loading := "..."
	if got := core.BuildTopicCommentAnchorPreviewExcerpt(&loading); got != "" {
		t.Fatalf("loading excerpt = %q", got)
	}
	long := strings.Repeat("a", 199) + "😀tail"
	if got := core.BuildTopicCommentAnchorPreviewExcerpt(&long); got != strings.Repeat("a", 199) {
		t.Fatalf("long excerpt = %q", got)
	}
	normal := "  keep spaces  "
	if got := core.BuildTopicCommentAnchorPreviewExcerpt(&normal); got != normal {
		t.Fatalf("normal excerpt = %q", got)
	}
}

func TestTopicCommentExtractMentionedUserIDs(t *testing.T) {
	editor := map[string]any{
		"root": map[string]any{
			"type": "paragraph",
			"children": []any{
				map[string]any{"type": "text", "text": "hi"},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "  "}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "agent", "id": "agt"}},
				map[string]any{
					"type": "paragraph",
					"children": []any{
						map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "alice"}},
						map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
					},
				},
			},
		},
	}
	if got := core.ExtractTopicCommentMentionedUserIDs(editor); !reflect.DeepEqual(got, []string{"bob", "alice"}) {
		t.Fatalf("mentions = %v", got)
	}
	if got := core.ExtractTopicCommentMentionedUserIDs(nil); got != nil {
		t.Fatalf("nil mentions = %v", got)
	}
	if got := core.ExtractTopicCommentMentionedUserIDs(map[string]any{}); got != nil {
		t.Fatalf("missing root mentions = %v", got)
	}
}

func TestTopicDocumentFileTypeEquivalence(t *testing.T) {
	for _, kind := range []string{"markdown", "text/markdown", "text/x-markdown", "agent/document", "custom/document"} {
		if !core.IsSameDocumentKind(kind) {
			t.Fatalf("IsSameDocumentKind(%q) = false", kind)
		}
		if got := core.DocumentFileTypesOfKind(kind); len(got) != 5 {
			t.Fatalf("DocumentFileTypesOfKind(%q) = %v, want 5 equivalent kinds", kind, got)
		}
	}
	for _, kind := range []string{"article", "note", "report", "agent/plan", "", "application/pdf"} {
		if core.IsSameDocumentKind(kind) {
			t.Fatalf("IsSameDocumentKind(%q) = true", kind)
		}
		if got := core.DocumentFileTypesOfKind(kind); len(got) != 1 || got[0] != kind {
			t.Fatalf("DocumentFileTypesOfKind(%q) = %v, want itself", kind, got)
		}
	}
	// Returned slice is a defensive copy.
	first := core.DocumentFileTypesOfKind("markdown")
	first[0] = "mutated"
	second := core.DocumentFileTypesOfKind("markdown")
	if second[0] != "markdown" {
		t.Fatalf("DocumentFileTypesOfKind shared backing slice: %v", second)
	}
}
