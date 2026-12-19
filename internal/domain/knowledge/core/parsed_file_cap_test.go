package core

import (
	"strings"
	"testing"
)

func parsedFileFixture(content string, fileType string) ParsedFileDocument {
	return ParsedFileDocument{
		Content:        content,
		FileType:       fileType,
		Filename:       "big.txt",
		Metadata:       map[string]any{"source": "big.txt"},
		Pages:          []any{map[string]any{"pageContent": content}},
		TotalCharCount: utf16Len(content),
		TotalLineCount: 1,
	}
}

func TestCapParsedFileDocument(t *testing.T) {
	t.Run("keeps parsed text within the limit untouched", func(t *testing.T) {
		input := parsedFileFixture("hello", "txt")
		result := CapParsedFileDocument(input)
		if result.Content != input.Content || result.FileType != input.FileType || result.Filename != input.Filename {
			t.Fatalf("result = %#v, want unchanged input", result)
		}
		if result.Pages == nil {
			t.Fatal("pages should be preserved for within-limit document")
		}
		if result.Metadata["truncated"] != nil {
			t.Fatalf("metadata unexpectedly changed: %#v", result.Metadata)
		}
	})

	t.Run("does not split a surrogate pair at the cap", func(t *testing.T) {
		content := strings.Repeat("a", ParsedFileContentMaxChars-1) + "🐛"
		result := CapParsedFileDocument(parsedFileFixture(content, "txt"))
		want := strings.Repeat("a", ParsedFileContentMaxChars-1)
		if result.Content != want {
			t.Fatalf("content len = %d, want %d", utf16Len(result.Content), len(want))
		}
	})

	t.Run("closes a PDF page cut by the cap without exceeding it", func(t *testing.T) {
		page := func(n int, body string) string {
			return `<page pageNumber="` + string(rune('0'+n)) + `">` + "\n" + body + "\n</page>\n"
		}
		content := page(1, "first") + page(2, strings.Repeat("b", ParsedFileContentMaxChars))
		result := CapParsedFileDocument(parsedFileFixture(content, "pdf"))
		if !strings.HasPrefix(result.Content, page(1, "first")) {
			t.Fatalf("result does not start with first page: %q", result.Content[:80])
		}
		if !strings.HasSuffix(result.Content, "b\n</page>") {
			t.Fatalf("result tail = %q, want b\\n</page>", result.Content[len(result.Content)-40:])
		}
		if utf16Len(result.Content) > ParsedFileContentMaxChars {
			t.Fatalf("result length = %d, exceeds cap", utf16Len(result.Content))
		}
		if count := strings.Count(result.Content, "<page "); count != 2 {
			t.Fatalf("page opening count = %d, want 2", count)
		}
		if count := strings.Count(result.Content, "</page>"); count != 2 {
			t.Fatalf("page closing count = %d, want 2", count)
		}
	})

	t.Run("drops a page opening tag cut by the cap", func(t *testing.T) {
		first := `<page pageNumber="1">` + "\n" + strings.Repeat("a", ParsedFileContentMaxChars-40) + "\n</page>\n"
		result := CapParsedFileDocument(parsedFileFixture(first+`<page pageNumber="2">`+"\nsecond\n</page>", "pdf"))
		if result.Content != strings.TrimRight(first, " \t\n\r") {
			t.Fatalf("content = %q, want first page only", result.Content)
		}
	})

	t.Run("drops a partially cut page opening tag", func(t *testing.T) {
		prefix := strings.Repeat("a", ParsedFileContentMaxChars-7)
		result := CapParsedFileDocument(parsedFileFixture(prefix+"<page xy", "pdf"))
		if result.Content != prefix {
			t.Fatalf("content len = %d, want trailing partial tag dropped", utf16Len(result.Content))
		}
	})

	t.Run("strips partial closing tag before appending close tag", func(t *testing.T) {
		content := "<page>body" + strings.Repeat("x", ParsedFileContentMaxChars-20) + "</pag" + strings.Repeat("y", 50)
		result := CapParsedFileDocument(parsedFileFixture(content, "pdf"))
		if !strings.HasSuffix(result.Content, "x</page>") && !strings.HasSuffix(result.Content, "\n</page>") {
			t.Fatalf("content tail = %q, want closed page", result.Content[len(result.Content)-20:])
		}
	})

	t.Run("leaves a literal page tag in non-PDF text untouched", func(t *testing.T) {
		content := `<page title="example">` + "\n" + strings.Repeat("c", ParsedFileContentMaxChars)
		result := CapParsedFileDocument(parsedFileFixture(content, "txt"))
		want := content[:ParsedFileContentMaxChars]
		if result.Content != want {
			t.Fatalf("content mismatch: got len %d, want len %d", len(result.Content), len(want))
		}
	})

	t.Run("truncates oversized parsed text and drops duplicated pages", func(t *testing.T) {
		originalLength := ParsedFileContentMaxChars + 10
		content := strings.Repeat("a\n", originalLength/2)
		result := CapParsedFileDocument(parsedFileFixture(content, "txt"))
		if utf16Len(result.Content) != ParsedFileContentMaxChars {
			t.Fatalf("content length = %d, want %d", utf16Len(result.Content), ParsedFileContentMaxChars)
		}
		if result.Pages != nil {
			t.Fatalf("pages = %#v, want nil", result.Pages)
		}
		if result.TotalCharCount != ParsedFileContentMaxChars {
			t.Fatalf("totalCharCount = %d, want %d", result.TotalCharCount, ParsedFileContentMaxChars)
		}
		if result.TotalLineCount != ParsedFileContentMaxChars/2+1 {
			t.Fatalf("totalLineCount = %d, want %d", result.TotalLineCount, ParsedFileContentMaxChars/2+1)
		}
		if result.Metadata["originalCharCount"] != originalLength || result.Metadata["truncated"] != true || result.Metadata["source"] != "big.txt" {
			t.Fatalf("metadata = %#v", result.Metadata)
		}
		// Input metadata must not be mutated.
		if result.Metadata["truncated"] == true && result.Metadata["originalCharCount"] == nil {
			t.Fatal("unexpected metadata state")
		}
	})

	t.Run("does not mutate input metadata", func(t *testing.T) {
		input := parsedFileFixture(strings.Repeat("a", ParsedFileContentMaxChars+1), "txt")
		result := CapParsedFileDocument(input)
		if _, exists := input.Metadata["truncated"]; exists {
			t.Fatalf("input metadata mutated: %#v", input.Metadata)
		}
		if result.Metadata["originalCharCount"] != ParsedFileContentMaxChars+1 {
			t.Fatalf("result metadata = %#v", result.Metadata)
		}
	})

	t.Run("handles multiple complete PDF pages", func(t *testing.T) {
		first := "<page pageNumber=\"1\">\nfirst\n</page>\n"
		content := first + `<page pageNumber="2">` + "\n" + strings.Repeat("d", ParsedFileContentMaxChars-10) + "\n</page>\n"
		result := CapParsedFileDocument(parsedFileFixture(content, "pdf"))
		if utf16Len(result.Content) > ParsedFileContentMaxChars {
			t.Fatalf("content exceeds cap: %d", utf16Len(result.Content))
		}
		if !strings.HasPrefix(result.Content, first) {
			t.Fatalf("first page was altered")
		}
	})
}

func TestStripPageWrappers(t *testing.T) {
	t.Run("returns input unchanged without page tag", func(t *testing.T) {
		input := parsedFileFixture("plain text", "txt")
		result := StripPageWrappers(input)
		if result.Content != input.Content || result.Filename != input.Filename {
			t.Fatalf("result = %#v, want unchanged", result)
		}
	})

	t.Run("strips page wrappers and trims", func(t *testing.T) {
		input := parsedFileFixture("\n<page pageNumber=\"1\">\nfirst\n</page>\n<page pageNumber=\"2\">second</page>\n", "pdf")
		result := StripPageWrappers(input)
		if result.Content != "first\n\nsecond" {
			t.Fatalf("content = %q, want first\\n\\nsecond", result.Content)
		}
		if result.Filename != input.Filename || result.Metadata == nil {
			t.Fatalf("other fields not preserved: %#v", result)
		}
	})

	t.Run("literal incomplete page tag still trims", func(t *testing.T) {
		input := parsedFileFixture("  before <page broken", "txt")
		result := StripPageWrappers(input)
		if result.Content != "before <page broken" {
			t.Fatalf("content = %q, want trimmed literal", result.Content)
		}
	})
}
