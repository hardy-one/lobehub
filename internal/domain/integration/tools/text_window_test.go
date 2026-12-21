package tools

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func numberedLines(count int) string {
	lines := make([]string, 0, count)
	for index := 1; index <= count; index++ {
		lines = append(lines, fmt.Sprintf("row %d", index))
	}
	return strings.Join(lines, "\n")
}

func TestSliceReadWindowPagesWholeLines(t *testing.T) {
	window := SliceReadWindow(numberedLines(1000), 10, 401)
	if window.StartLine != 401 || window.EndLine != 410 {
		t.Fatalf("range = %d-%d, want 401-410", window.StartLine, window.EndLine)
	}
	if window.TotalLines != 1000 || !window.Truncated {
		t.Fatalf("window = %#v", window.TextWindowRange)
	}
	if !strings.HasPrefix(window.Content, "row 401\n") {
		t.Fatalf("content = %q", window.Content)
	}
	if got := strings.Count(window.Content, "\n") + 1; got != 10 {
		t.Fatalf("line count = %d, want 10", got)
	}

	attributes := FormatTextWindowAttributes(window.TextWindowRange, nil)
	if !strings.Contains(attributes, `lines="401-410" total_lines="1000"`) ||
		!strings.Contains(attributes, `truncated="true"`) {
		t.Fatalf("attributes = %q", attributes)
	}
	notice := FormatTextWindowNotice(window.TextWindowRange, TextWindowNoticeOptions{
		ContinueFrom: ReadAttachmentContinuation("file_1"),
	})
	wantNotice := fmt.Sprintf(
		`[Showing lines 401-410 of 1000 lines, %d characters. To continue, call readAttachment with fileId="file_1" and offset=411.]`,
		utf8.RuneCountInString(numberedLines(1000)),
	)
	if notice != wantNotice {
		t.Fatalf("notice = %q", notice)
	}
}

func TestSliceReadWindowDefaultsAndBounds(t *testing.T) {
	window := SliceReadWindow(numberedLines(1000), 0, 0)
	if window.StartLine != 1 || window.EndLine != DefaultReadWindowLines || !window.Truncated {
		t.Fatalf("default window = %#v", window.TextWindowRange)
	}

	clamped := SliceReadWindow(strings.Repeat("\n", 2499), 5000, 1)
	if clamped.EndLine != MaxReadWindowLines || !clamped.Truncated {
		t.Fatalf("clamped window = %#v", clamped.TextWindowRange)
	}

	pastEnd := SliceReadWindow("one\ntwo", 10, 5)
	if pastEnd.EndLine != 0 || pastEnd.StartLine != 5 || pastEnd.Truncated {
		t.Fatalf("past-end window = %#v", pastEnd.TextWindowRange)
	}
	notice := FormatTextWindowNotice(pastEnd.TextWindowRange, TextWindowNoticeOptions{})
	if !strings.Contains(notice, "Line 5 is past the end of this text") {
		t.Fatalf("past-end notice = %q", notice)
	}
}

func TestSliceReadWindowCutsOverlongLine(t *testing.T) {
	content := strings.Repeat("x", MaxReadWindowChars+50)
	window := SliceReadWindow(content, 10, 1)
	if window.CutLine == nil || window.CutLine.Line != 1 ||
		window.CutLine.KeptChars != MaxReadWindowChars ||
		window.CutLine.TotalChars != MaxReadWindowChars+50 {
		t.Fatalf("cut line = %#v", window.CutLine)
	}
	if !window.Truncated || len([]rune(window.Content)) != MaxReadWindowChars {
		t.Fatalf("window = %#v", window.TextWindowRange)
	}
	notice := FormatTextWindowNotice(window.TextWindowRange, TextWindowNoticeOptions{
		ContinueFrom: ReadAttachmentContinuation("file_big"),
	})
	if !strings.Contains(notice, "the rest of that line cannot be paged") {
		t.Fatalf("notice = %q", notice)
	}
}

func TestTextWindowStoredCutNotice(t *testing.T) {
	original := 9000
	window := SliceReadWindow("head", 400, 1)
	attributes := FormatTextWindowAttributes(window.TextWindowRange, &original)
	if !strings.Contains(attributes, `original_chars="9000"`) ||
		!strings.Contains(attributes, `truncated="true"`) {
		t.Fatalf("attributes = %q", attributes)
	}
	notice := FormatTextWindowNotice(window.TextWindowRange, TextWindowNoticeOptions{
		ContinueFrom:  ReadAttachmentContinuation("file_1"),
		OriginalChars: &original,
	})
	if !strings.Contains(notice, "The stored text is incomplete") ||
		!strings.Contains(notice, "the original 9000 characters") {
		t.Fatalf("notice = %q", notice)
	}
}

func TestTextWindowCompleteHasNoNotice(t *testing.T) {
	window := SliceReadWindow("one\ntwo", 10, 1)
	if window.Truncated {
		t.Fatalf("complete window marked truncated: %#v", window.TextWindowRange)
	}
	if notice := FormatTextWindowNotice(window.TextWindowRange, TextWindowNoticeOptions{}); notice != "" {
		t.Fatalf("complete notice = %q", notice)
	}
}
