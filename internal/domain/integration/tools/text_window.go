package tools

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Paged-read limits mirror packages/prompts/src/textWindow/index.ts.
const (
	DefaultReadWindowLines = 400
	MaxReadWindowLines     = 2000
	MaxReadWindowChars     = 10_000
)

// TextWindowCutLine describes a line longer than the character budget that
// was cut at the budget's end. Line-based paging cannot reach the rest.
type TextWindowCutLine struct {
	KeptChars  int
	Line       int
	TotalChars int
}

// TextWindowRange is the position of a window inside the full text.
type TextWindowRange struct {
	CutLine    *TextWindowCutLine
	EndLine    int
	StartLine  int
	TotalChars int
	TotalLines int
	Truncated  bool
}

// TextWindow is a window of whole lines plus its position.
type TextWindow struct {
	TextWindowRange
	Content string
}

// TextWindowNoticeOptions controls the model-facing notice. ContinueFrom
// names the call that reads from a 1-based line; OriginalChars is the original
// size when the stored text was capped before storage.
type TextWindowNoticeOptions struct {
	ContinueFrom     func(line int) string
	ContinueMaxChars *int
	OriginalChars    *int
}

// SliceReadWindow cuts one bounded window out of content. limit defaults to
// DefaultReadWindowLines and is clamped to MaxReadWindowLines; offset is
// 1-based and defaults to 1. The character budget is MaxReadWindowChars.
func SliceReadWindow(content string, limit, offset int) TextWindow {
	if limit < 1 {
		limit = DefaultReadWindowLines
	}
	if limit > MaxReadWindowLines {
		limit = MaxReadWindowLines
	}
	if offset < 1 {
		offset = 1
	}
	return sliceTextWindow(content, limit, MaxReadWindowChars, offset)
}

func sliceTextWindow(text string, maxLines, maxChars, startLine int) TextWindow {
	lines := strings.Split(text, "\n")
	totalLines := len(lines)
	totalChars := utf8.RuneCountInString(text)
	if startLine > totalLines {
		return TextWindow{
			TextWindowRange: TextWindowRange{
				EndLine:    0,
				StartLine:  startLine,
				TotalChars: totalChars,
				TotalLines: totalLines,
				Truncated:  false,
			},
		}
	}

	selected := make([]string, 0, maxLines)
	charCount := 0
	var cutLine *TextWindowCutLine
	for index := startLine - 1; index < totalLines && len(selected) < maxLines; index++ {
		line := lines[index]
		separator := 0
		if len(selected) > 0 {
			separator = 1
		}
		lineRunes := []rune(line)
		lineLength := len(lineRunes)
		nextCount := charCount + separator + lineLength
		if nextCount <= maxChars {
			selected = append(selected, line)
			charCount = nextCount
			continue
		}
		remaining := maxChars - charCount - separator
		if lineLength > maxChars && remaining > 0 {
			keptRunes := lineRunes
			if remaining < lineLength {
				keptRunes = lineRunes[:remaining]
			}
			kept := string(keptRunes)
			selected = append(selected, kept)
			cutLine = &TextWindowCutLine{
				KeptChars:  utf8.RuneCountInString(kept),
				Line:       index + 1,
				TotalChars: lineLength,
			}
		}
		break
	}

	endLine := startLine + len(selected) - 1
	return TextWindow{
		TextWindowRange: TextWindowRange{
			CutLine:    cutLine,
			EndLine:    endLine,
			StartLine:  startLine,
			TotalChars: totalChars,
			TotalLines: totalLines,
			Truncated:  endLine < totalLines || cutLine != nil,
		},
		Content: strings.Join(selected, "\n"),
	}
}

func hasStoredCut(window TextWindowRange, originalChars *int) bool {
	return originalChars != nil && *originalChars > window.TotalChars
}

// FormatTextWindowAttributes renders the shared <file> XML attributes.
func FormatTextWindowAttributes(window TextWindowRange, originalChars *int) string {
	truncated := window.Truncated || hasStoredCut(window, originalChars)
	attributes := []string{
		fmt.Sprintf(`lines="%d-%d"`, window.StartLine, window.EndLine),
		fmt.Sprintf(`total_lines="%d"`, window.TotalLines),
		fmt.Sprintf(`total_chars="%d"`, window.TotalChars),
		fmt.Sprintf(`truncated="%t"`, truncated),
	}
	if hasStoredCut(window, originalChars) {
		attributes = append(attributes, fmt.Sprintf(`original_chars="%d"`, *originalChars))
	}
	return " " + strings.Join(attributes, " ")
}

// FormatTextWindowNotice builds the model-facing notice explaining what was
// left out and how to read the next window. It is empty for a complete read.
func FormatTextWindowNotice(window TextWindowRange, options TextWindowNoticeOptions) string {
	parts := make([]string, 0, 2)
	size := fmt.Sprintf("%d lines, %d characters", window.TotalLines, window.TotalChars)

	switch {
	case window.EndLine == 0:
		parts = append(parts, fmt.Sprintf(
			"[Line %d is past the end of this text (%s); nothing was returned. The text is not empty.]",
			window.StartLine, size,
		))
	case window.CutLine != nil:
		cut := window.CutLine
		if options.ContinueFrom != nil && options.ContinueMaxChars != nil &&
			cut.TotalChars <= *options.ContinueMaxChars {
			parts = append(parts, fmt.Sprintf(
				"[Showing lines %d-%d of %s. Line %d is %d characters long and was cut at %d. To read it in full and continue, %s.]",
				window.StartLine, cut.Line, size, cut.Line, cut.TotalChars, cut.KeptChars,
				options.ContinueFrom(cut.Line),
			))
			return withStoredCutNotice(parts, window, options.OriginalChars)
		}
		next := ""
		switch {
		case cut.Line < window.TotalLines && options.ContinueFrom != nil:
			next = fmt.Sprintf(" To continue with the next line, %s.", options.ContinueFrom(cut.Line+1))
		case cut.Line < window.TotalLines:
			next = fmt.Sprintf(" Lines %d-%d were left out.", cut.Line+1, window.TotalLines)
		}
		parts = append(parts, fmt.Sprintf(
			"[Showing lines %d-%d of %s. Line %d is %d characters long and was cut at %d; the rest of that line cannot be paged.%s]",
			window.StartLine, cut.Line, size, cut.Line, cut.TotalChars, cut.KeptChars, next,
		))
	case window.Truncated:
		next := fmt.Sprintf(" Lines %d-%d were left out.", window.EndLine+1, window.TotalLines)
		if options.ContinueFrom != nil {
			next = fmt.Sprintf(" To continue, %s.", options.ContinueFrom(window.EndLine+1))
		}
		parts = append(parts, fmt.Sprintf(
			"[Showing lines %d-%d of %s.%s]",
			window.StartLine, window.EndLine, size, next,
		))
	}
	return withStoredCutNotice(parts, window, options.OriginalChars)
}

func withStoredCutNotice(parts []string, window TextWindowRange, originalChars *int) string {
	if hasStoredCut(window, originalChars) {
		parts = append(parts, fmt.Sprintf(
			"[The stored text is incomplete: only the first %d of the original %d characters were kept, ending at line %d. Paging cannot go past that point. If the task needs the rest (for example aggregating a whole table), process the original file in a code sandbox or at its local path when available.]",
			window.TotalChars, *originalChars, window.TotalLines,
		))
	}
	return strings.Join(parts, "\n")
}

// ReadAttachmentContinuation returns the continue hint baseline attachments
// use for the next window.
func ReadAttachmentContinuation(fileID string) func(int) string {
	return func(line int) string {
		return fmt.Sprintf(`call readAttachment with fileId="%s" and offset=%d`, fileID, line)
	}
}
