package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func strPtr(value string) *string { return &value }

func TestNormalizeDocumentCommentIDAndContent(t *testing.T) {
	if got, ok := core.NormalizeDocumentCommentID("  docs_1 \n"); !ok || got != "docs_1" {
		t.Fatalf("NormalizeDocumentCommentID = (%q, %v)", got, ok)
	}
	if _, ok := core.NormalizeDocumentCommentID(" \t "); ok {
		t.Fatal("blank id accepted")
	}
	if _, ok := core.NormalizeDocumentCommentID(strings.Repeat("a", 256)); ok {
		t.Fatal("overlong id accepted")
	}
	if got, ok := core.NormalizeDocumentCommentContent("  hello  "); !ok || got != "hello" {
		t.Fatalf("NormalizeDocumentCommentContent = (%q, %v)", got, ok)
	}
	if _, ok := core.NormalizeDocumentCommentContent(strings.Repeat("a", 10001)); ok {
		t.Fatal("overlong content accepted")
	}
	// UTF-16 length counts surrogate pairs as two units.
	if _, ok := core.NormalizeDocumentCommentContent(strings.Repeat("😀", 5001)); ok {
		t.Fatal("overlong surrogate content accepted")
	}
	if _, ok := core.NormalizeDocumentCommentContent(strings.Repeat("😀", 5000)); !ok {
		t.Fatal("5000 surrogate pairs should be exactly 10000 units")
	}
}

func TestValidateDocumentCommentSelectionAnchor(t *testing.T) {
	valid := &core.DocumentCommentSelectionAnchor{
		Quote: "hello", Start: 5, End: 10,
		Prefix: strPtr("before"), Suffix: strPtr("after"),
	}
	if !core.ValidateDocumentCommentSelectionAnchor(valid) {
		t.Fatal("valid anchor rejected")
	}
	if !core.ValidateDocumentCommentSelectionAnchor(nil) {
		t.Fatal("nil anchor rejected")
	}
	cases := map[string]*core.DocumentCommentSelectionAnchor{
		"negative start":     {Quote: "x", Start: -1, End: 0},
		"empty quote":        {Quote: "", Start: 0, End: 0},
		"end mismatch":       {Quote: "abc", Start: 0, End: 2},
		"quote too long":     {Quote: strings.Repeat("x", 2001), Start: 0, End: 2001},
		"prefix too long":    {Quote: "x", Start: 0, End: 1, Prefix: strPtr(strings.Repeat("p", 101))},
		"suffix too long":    {Quote: "x", Start: 0, End: 1, Suffix: strPtr(strings.Repeat("s", 101))},
		"surrogate mismatch": {Quote: "😀", Start: 0, End: 1},
	}
	for name, anchor := range cases {
		t.Run(name, func(t *testing.T) {
			if core.ValidateDocumentCommentSelectionAnchor(anchor) {
				t.Fatalf("anchor %+v accepted", anchor)
			}
		})
	}
	surrogate := &core.DocumentCommentSelectionAnchor{Quote: "😀", Start: 0, End: 2}
	if !core.ValidateDocumentCommentSelectionAnchor(surrogate) {
		t.Fatal("surrogate quote with UTF-16 end rejected")
	}
}

func TestValidateDocumentCommentBodyAttachments(t *testing.T) {
	validEditor := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "paragraph", "children": []any{
					map[string]any{"type": "text", "text": "hi"},
				}},
			},
		},
	}
	if content, ok := core.ValidateDocumentCommentBody(true, "  hi  ", true, validEditor); !ok || content != "hi" {
		t.Fatalf("valid body = (%q, %v)", content, ok)
	}
	incompleteEditor := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "file", "status": "uploading", "fileUrl": "files/x"},
			},
		},
	}
	if _, ok := core.ValidateDocumentCommentBody(true, "hi", true, incompleteEditor); ok {
		t.Fatal("incomplete attachment accepted")
	}
	completedEditor := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{"type": "image", "status": "uploaded", "src": "files/x.png"},
			},
		},
	}
	if content, ok := core.ValidateDocumentCommentBody(true, "   ", true, completedEditor); !ok || content != "" {
		t.Fatalf("completed attachment body = (%q, %v)", content, ok)
	}
	if _, ok := core.ValidateDocumentCommentBody(true, "   ", false, nil); ok {
		t.Fatal("empty content without attachment accepted")
	}
	if _, ok := core.ValidateDocumentCommentBody(false, "", true, map[string]any{
		"root": map[string]any{"type": "root", "children": []any{}},
	}); !ok {
		t.Fatal("editorData-only update without attachments should be accepted")
	}
	tooLarge := map[string]any{"root": strings.Repeat("x", core.DocumentCommentMaxEditorDataBytes)}
	if _, ok := core.ValidateDocumentCommentBody(true, "hi", true, tooLarge); ok {
		t.Fatal("oversized editorData accepted")
	}
}

func TestExtractDocumentCommentMentionedUserIDs(t *testing.T) {
	editor := map[string]any{
		"root": map[string]any{
			"type": "root",
			"children": []any{
				map[string]any{
					"type": "paragraph",
					"children": []any{
						map[string]any{
							"type":     "mention",
							"metadata": map[string]any{"type": "member", "id": "bob"},
						},
						map[string]any{
							"type":     "mention",
							"metadata": map[string]any{"type": "agent", "id": "agent-1"},
						},
						map[string]any{
							"type":     "mention",
							"metadata": map[string]any{"type": "member", "id": "bob"},
						},
						map[string]any{
							"type":     "mention",
							"metadata": map[string]any{"type": "member", "id": "  "},
						},
					},
				},
				map[string]any{
					"type": "quote",
					"children": []any{
						map[string]any{
							"type":     "mention",
							"metadata": map[string]any{"type": "member", "id": "dave"},
						},
					},
				},
			},
		},
	}
	ids := core.ExtractDocumentCommentMentionedUserIDs(editor)
	if len(ids) != 2 || ids[0] != "dave" || ids[1] != "bob" {
		t.Fatalf("mentions = %#v, want [dave bob]", ids)
	}
	if got := core.ExtractDocumentCommentMentionedUserIDs(nil); len(got) != 0 {
		t.Fatalf("nil editor mentions = %#v", got)
	}
}

func TestShareValidationAndExpiry(t *testing.T) {
	for _, v := range []string{"private", "link"} {
		if !core.IsValidShareVisibility(v) {
			t.Fatalf("visibility %q rejected", v)
		}
	}
	for _, v := range []string{"", "public", "card"} {
		if core.IsValidShareVisibility(v) {
			t.Fatalf("visibility %q accepted", v)
		}
	}
	for _, v := range []string{"read", "comment", "edit"} {
		if !core.IsValidDocumentSharePermission(v) {
			t.Fatalf("permission %q rejected", v)
		}
	}
	for _, v := range []string{"", "owner", "admin"} {
		if core.IsValidDocumentSharePermission(v) {
			t.Fatalf("permission %q accepted", v)
		}
	}
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := core.DocumentShareExpiresAt(created, 0); got != nil {
		t.Fatalf("zero TTL expires at %v", got)
	}
	expires := core.DocumentShareExpiresAt(created, time.Hour)
	if expires == nil || !expires.Equal(created.Add(time.Hour)) {
		t.Fatalf("expires = %v", expires)
	}
	if core.IsShareExpired(created.Add(59*time.Minute), created, time.Hour) {
		t.Fatal("share expired early")
	}
	if !core.IsShareExpired(created.Add(time.Hour), created, time.Hour) {
		t.Fatal("share not expired at TTL boundary")
	}
	if core.IsShareExpired(created.Add(24*time.Hour), created, 0) {
		t.Fatal("zero TTL share expired")
	}
}
