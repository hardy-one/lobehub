package wiring

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

var _ core.MarkdownSnapshotBuilder = (*MarkdownSnapshotBuilder)(nil)

// MarkdownSnapshotBuilder is the production, dependency-free default for
// core.MarkdownSnapshotBuilder.
//
// The baseline builds a full Lexical editor snapshot through the Node
// headless-editor worker (CommonMark plus Lexical node ids and marks). This
// adapter keeps the contract and produces valid Lexical-shaped editor data
// for the common block constructs (headings, paragraphs with line breaks,
// fenced code blocks, quotes, bullet/ordered lists) so writes that carry
// Markdown only persist structured editor state instead of leaving editorData
// empty. It is intentionally deterministic and does not reproduce CommonMark
// inline marks, node ids or full Lexical parity.
type MarkdownSnapshotBuilder struct{}

// NewMarkdownSnapshotBuilder builds the default Markdown snapshot builder.
func NewMarkdownSnapshotBuilder() *MarkdownSnapshotBuilder {
	return &MarkdownSnapshotBuilder{}
}

// CreateMarkdownSnapshot converts Markdown content into a Lexical-shaped
// editorData object. Empty or whitespace-only content yields an empty root
// children list, mirroring the baseline EMPTY_EDITOR_STATE.
func (b *MarkdownSnapshotBuilder) CreateMarkdownSnapshot(
	ctx context.Context,
	content string,
) (core.MarkdownEditorSnapshot, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return core.MarkdownEditorSnapshot{}, err
		}
	}
	return core.MarkdownEditorSnapshot{
		Content:    content,
		EditorData: markdownToLexical(content),
	}, nil
}

func markdownToLexical(content string) map[string]any {
	return map[string]any{
		"root": map[string]any{
			"type":      "root",
			"format":    "",
			"indent":    0,
			"version":   1,
			"direction": "ltr",
			"children":  parseMarkdownBlocks(content),
		},
	}
}

func parseMarkdownBlocks(content string) []any {
	if strings.TrimSpace(content) == "" {
		return []any{}
	}

	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	blocks := make([]any, 0, 8)
	for i := 0; i < len(lines); {
		line := strings.TrimSuffix(lines[i], "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}

		if fence, ok := parseFence(trimmed); ok {
			language := strings.TrimSpace(trimmed[len(fence):])
			i++
			codeLines := make([]string, 0, 4)
			for i < len(lines) {
				candidate := strings.TrimSuffix(lines[i], "\r")
				candidateTrimmed := strings.TrimSpace(candidate)
				if strings.HasPrefix(candidateTrimmed, fence) &&
					strings.TrimSpace(candidateTrimmed[len(fence):]) == "" {
					i++
					break
				}
				codeLines = append(codeLines, candidate)
				i++
			}
			blocks = append(blocks, codeBlockNode(language, strings.Join(codeLines, "\n")))
			continue
		}

		if level, text, ok := parseHeading(line); ok {
			blocks = append(blocks, headingNode(level, text))
			i++
			continue
		}

		if strings.HasPrefix(strings.TrimLeft(line, " \t"), ">") {
			quoteLines := make([]string, 0, 2)
			for i < len(lines) {
				candidate := strings.TrimLeft(strings.TrimSuffix(lines[i], "\r"), " \t")
				if !strings.HasPrefix(candidate, ">") {
					break
				}
				candidate = strings.TrimPrefix(candidate, ">")
				candidate = strings.TrimPrefix(candidate, " ")
				quoteLines = append(quoteLines, candidate)
				i++
			}
			blocks = append(blocks, quoteNode(quoteLines))
			continue
		}

		if item, ok := parseListItem(line); ok {
			items := make([]any, 0, 4)
			position := 0
			for i < len(lines) {
				next, nextOK := parseListItem(strings.TrimSuffix(lines[i], "\r"))
				if !nextOK || next.ordered != item.ordered {
					break
				}
				value := position + 1
				if item.ordered && next.number > 0 {
					value = next.number
				}
				items = append(items, listItemNode(next.text, value))
				position++
				i++
			}
			listType := "bullet"
			tag := "ul"
			start := 1
			if item.ordered {
				listType = "number"
				tag = "ol"
				if item.number > 0 {
					start = item.number
				}
			}
			blocks = append(blocks, map[string]any{
				"type":     "list",
				"listType": listType,
				"tag":      tag,
				"start":    start,
				"version":  1,
				"children": items,
			})
			continue
		}

		paragraphLines := make([]string, 0, 2)
		for i < len(lines) {
			candidate := strings.TrimSuffix(lines[i], "\r")
			candidateTrimmed := strings.TrimSpace(candidate)
			if candidateTrimmed == "" {
				break
			}
			if _, ok := parseFence(candidateTrimmed); ok {
				break
			}
			if _, _, ok := parseHeading(candidate); ok {
				break
			}
			if strings.HasPrefix(strings.TrimLeft(candidate, " \t"), ">") {
				break
			}
			if _, ok := parseListItem(candidate); ok {
				break
			}
			paragraphLines = append(paragraphLines, strings.TrimSpace(candidate))
			i++
		}
		blocks = append(blocks, paragraphNode(paragraphLines))
	}
	return blocks
}

func parseFence(trimmed string) (string, bool) {
	for _, fence := range []string{"```", "~~~"} {
		if strings.HasPrefix(trimmed, fence) {
			return fence, true
		}
	}
	return "", false
}

func parseHeading(line string) (int, string, bool) {
	withoutIndent := strings.TrimLeft(line, " ")
	if len(line)-len(withoutIndent) > 3 {
		return 0, "", false
	}
	level := 0
	for level < len(withoutIndent) && level < 6 && withoutIndent[level] == '#' {
		level++
	}
	if level == 0 {
		return 0, "", false
	}
	rest := withoutIndent[level:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return 0, "", false
	}
	text := strings.TrimSpace(rest)
	withoutClosing := strings.TrimRight(text, "#")
	if len(withoutClosing) < len(text) {
		if withoutClosing == "" || strings.HasSuffix(withoutClosing, " ") ||
			strings.HasSuffix(withoutClosing, "\t") {
			text = strings.TrimSpace(withoutClosing)
		}
	}
	return level, text, true
}

type markdownListItem struct {
	ordered bool
	number  int
	text    string
}

func parseListItem(line string) (markdownListItem, bool) {
	withoutIndent := strings.TrimLeft(line, " \t")
	if len(withoutIndent) >= 2 &&
		(withoutIndent[0] == '-' || withoutIndent[0] == '*' || withoutIndent[0] == '+') &&
		(withoutIndent[1] == ' ' || withoutIndent[1] == '\t') {
		return markdownListItem{text: strings.TrimSpace(withoutIndent[2:])}, true
	}

	digits := 0
	for digits < len(withoutIndent) && withoutIndent[digits] >= '0' && withoutIndent[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits+1 >= len(withoutIndent) {
		return markdownListItem{}, false
	}
	marker := withoutIndent[digits]
	if (marker != '.' && marker != ')') ||
		(withoutIndent[digits+1] != ' ' && withoutIndent[digits+1] != '\t') {
		return markdownListItem{}, false
	}
	number, err := strconv.Atoi(withoutIndent[:digits])
	if err != nil {
		number = 0
	}
	return markdownListItem{
		ordered: true,
		number:  number,
		text:    strings.TrimSpace(withoutIndent[digits+2:]),
	}, true
}

func textNode(text string) map[string]any {
	return map[string]any{"type": "text", "text": text, "version": 1}
}

func paragraphNode(lines []string) map[string]any {
	children := make([]any, 0, len(lines)*2)
	for index, line := range lines {
		if index > 0 {
			children = append(children, map[string]any{"type": "linebreak", "version": 1})
		}
		if line != "" {
			children = append(children, textNode(line))
		}
	}
	return map[string]any{
		"type":     "paragraph",
		"version":  1,
		"children": children,
	}
}

func headingNode(level int, text string) map[string]any {
	children := make([]any, 0, 1)
	if text != "" {
		children = append(children, textNode(text))
	}
	return map[string]any{
		"type":     "heading",
		"tag":      fmt.Sprintf("h%d", level),
		"version":  1,
		"children": children,
	}
}

func codeBlockNode(language, text string) map[string]any {
	return map[string]any{
		"type":     "code",
		"language": language,
		"version":  1,
		"children": []any{
			map[string]any{"type": "code-highlight", "text": text, "version": 1},
		},
	}
}

func quoteNode(lines []string) map[string]any {
	return map[string]any{
		"type":     "quote",
		"version":  1,
		"children": []any{paragraphNode(lines)},
	}
}

func listItemNode(text string, value int) map[string]any {
	return map[string]any{
		"type":    "listitem",
		"value":   value,
		"version": 1,
		"children": []any{
			paragraphNode([]string{text}),
		},
	}
}
