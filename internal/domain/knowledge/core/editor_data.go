package core

import (
	"context"
	"errors"
	"strings"
	"unicode"
)

// ErrMarkdownSnapshotBuilderRequired is returned by ResolveDocumentWrite when
// a Markdown-only write needs a Lexical snapshot and no builder was supplied.
var ErrMarkdownSnapshotBuilderRequired = errors.New("knowledge: markdown snapshot builder is required")

// ResolveDocumentWriteParams mirrors ResolveDocumentWriteParams in
// apps/server/src/services/document/editorData.ts.
type ResolveDocumentWriteParams struct {
	// Content is the Markdown/HTML content, or nil when the write did not carry
	// content (metadata-only update).
	Content *string
	// EditorData is the client supplied Lexical state (any JSON-shaped value).
	EditorData any
	// FileType is the document file type; empty means unspecified.
	FileType string
	// Title is the document title after this write; it names the leading
	// heading that repeats the title.
	Title string
}

// ResolvedDocumentWrite is the content/editorData pair to persist. A nil
// Content means no content was supplied; a nil EditorData means the document
// must carry no Lexical state (explicitly undefined in the baseline).
type ResolvedDocumentWrite struct {
	Content    *string
	EditorData any
}

// MarkdownEditorSnapshot mirrors the part of AgentDocumentEditorSnapshot that
// ResolveDocumentWrite consumes. Creating the snapshot is delegated to a
// MarkdownSnapshotBuilder so this package stays pure.
type MarkdownEditorSnapshot struct {
	Content    string
	EditorData any
}

// MarkdownSnapshotBuilder builds a Lexical editor snapshot from Markdown.
// The production implementation lives behind the headless editor / worker
// boundary; tests use a fake.
type MarkdownSnapshotBuilder interface {
	CreateMarkdownSnapshot(ctx context.Context, content string) (MarkdownEditorSnapshot, error)
}

// MarkdownSnapshotBuilderFunc adapts a function to MarkdownSnapshotBuilder.
type MarkdownSnapshotBuilderFunc func(ctx context.Context, content string) (MarkdownEditorSnapshot, error)

// CreateMarkdownSnapshot implements MarkdownSnapshotBuilder.
func (f MarkdownSnapshotBuilderFunc) CreateMarkdownSnapshot(
	ctx context.Context,
	content string,
) (MarkdownEditorSnapshot, error) {
	return f(ctx, content)
}

// IsValidEditorData mirrors isValidEditorData in
// src/libs/editor/isValidEditorData.ts: the value must be an object whose
// `root` is an object with `type === "root"` and a non-empty `children` array.
//
// Note: the baseline treats any non-null non-array object as an object; a
// Go JSON object is map[string]any, while an array cannot carry properties and
// therefore never satisfies the root shape.
func IsValidEditorData(value any) bool {
	record, ok := value.(map[string]any)
	if !ok || record == nil {
		return false
	}
	root, ok := record["root"].(map[string]any)
	if !ok || root == nil {
		return false
	}
	rootType, ok := root["type"].(string)
	if !ok || rootType != "root" {
		return false
	}
	children, ok := root["children"].([]any)
	return ok && len(children) > 0
}

// isJSSpace reports whether r is matched by JavaScript's `\s` / trim
// whitespace set: ECMAScript WhiteSpace plus LineTerminator.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u2028', '\u2029', '\ufeff':
		return true
	default:
		return unicode.Is(unicode.Zs, r)
	}
}

// trimJS mirrors String.prototype.trim().
func trimJS(value string) string {
	return strings.TrimFunc(value, isJSSpace)
}

// utf16Len returns the JavaScript String#length of a Go string (UTF-16 code
// units), not its byte or rune length.
func utf16Len(value string) int {
	count := 0
	for _, r := range value {
		if r > 0xffff {
			count += 2
		} else {
			count++
		}
	}
	return count
}

// splitJSLines splits on /\r?\n/, dropping one trailing CR from each line.
// A lone CR inside the content is preserved, matching String#split.
func splitJSLines(content string) []string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasSuffix(line, "\r") {
			lines[i] = line[:len(line)-1]
		}
	}
	return lines
}

// ExtractMarkdownH1Title mirrors extractMarkdownH1Title in
// packages/database/src/models/agentDocuments/filename.ts.
//
// It extracts a leading CommonMark ATX H1 (`# ` with up to 3 leading spaces),
// skipping preceding blank lines, and returns the remaining content with that
// heading and following blank lines removed. Without a leading H1 it returns
// the original content unchanged.
func ExtractMarkdownH1Title(content string) (remaining string, title string, ok bool) {
	lines := splitJSLines(content)

	i := 0
	for i < len(lines) && trimJS(lines[i]) == "" {
		i++
	}
	if i >= len(lines) {
		return content, "", false
	}

	line := lines[i]
	pos := 0
	for pos < len(line) && pos < 3 && line[pos] == ' ' {
		pos++
	}
	if pos >= len(line) || line[pos] != '#' {
		return content, "", false
	}
	pos++
	spaceStart := pos
	for pos < len(line) && (line[pos] == ' ' || line[pos] == '\t') {
		pos++
	}
	if pos == spaceStart || pos >= len(line) {
		return content, "", false
	}
	// The baseline regex requires `\S` immediately after `#[ \t]+`, so the
	// first character of the heading text must not be JavaScript whitespace.
	first := firstRune(line[pos:])
	if isJSSpace(first) {
		return content, "", false
	}

	title = trimJS(line[pos:])
	j := i + 1
	for j < len(lines) && trimJS(lines[j]) == "" {
		j++
	}
	return strings.Join(lines[j:], "\n"), title, true
}

func firstRune(value string) rune {
	for _, r := range value {
		return r
	}
	return 0
}

// normalizeHeadingText mirrors normalizeHeadingText in editorData.ts:
// strip a trailing run of `#` preceded by whitespace, collapse whitespace to
// single spaces, trim and lowercase.
func normalizeHeadingText(value string) string {
	runes := []rune(value)
	end := len(runes)
	for end > 0 && isJSSpace(runes[end-1]) {
		end--
	}
	hashStart := end
	for hashStart > 0 && runes[hashStart-1] == '#' {
		hashStart--
	}
	if hashStart == end || hashStart == 0 || !isJSSpace(runes[hashStart-1]) {
		// No `\s+#+\s*$` match: reconstruct with trailing whitespace preserved
		// (the following collapse+trim removes it anyway).
	} else {
		start := hashStart - 1
		for start > 0 && isJSSpace(runes[start-1]) {
			start--
		}
		runes = runes[:start]
	}

	var b strings.Builder
	inSpace := false
	for _, r := range runes {
		if isJSSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return strings.ToLower(trimJS(b.String()))
}

// isTitleHeading mirrors isTitleHeading in editorData.ts: a heading repeats
// the title when the normalized texts are equal, or one is the other plus a
// suffix that does not start with a letter or number (word boundary).
func isTitleHeading(heading, title string) bool {
	normalizedHeading := normalizeHeadingText(heading)
	normalizedTitle := normalizeHeadingText(title)
	if normalizedHeading == "" || normalizedTitle == "" {
		return false
	}
	if normalizedHeading == normalizedTitle {
		return true
	}

	shorter, longer := normalizedTitle, normalizedHeading
	if utf16Len(normalizedHeading) < utf16Len(normalizedTitle) {
		shorter, longer = normalizedHeading, normalizedTitle
	}
	if !strings.HasPrefix(longer, shorter) {
		return false
	}
	suffix := longer[len(shorter):]
	if suffix == "" {
		return true
	}
	r := firstRune(suffix)
	return !unicode.IsLetter(r) && !unicode.IsNumber(r)
}

// StripTitleHeading mirrors stripTitleHeading in editorData.ts: drop a leading
// H1 that repeats the document title, keeping headings that name something
// else or when no title is supplied.
func StripTitleHeading(content string, title string) string {
	if title == "" {
		return content
	}
	body, heading, ok := ExtractMarkdownH1Title(content)
	if !ok || !isTitleHeading(heading, title) {
		return content
	}
	return body
}

// CountEditorDataText mirrors countEditorDataText in editorData.ts: count the
// visible text carried by `text` and `code` fields across the whole node tree,
// in UTF-16 code units. Invalid editor data counts as 0.
func CountEditorDataText(editorData any) int {
	if !IsValidEditorData(editorData) {
		return 0
	}
	record := editorData.(map[string]any)
	root := record["root"]

	count := 0
	stack := []any{root}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		var nodeRecord map[string]any
		switch value := node.(type) {
		case map[string]any:
			if value == nil {
				continue
			}
			nodeRecord = value
		default:
			// Primitives (and null) are skipped. JS arrays are objects but
			// JSON arrays carry neither body fields nor a children property.
			continue
		}

		for _, field := range []string{"text", "code"} {
			if text, ok := nodeRecord[field].(string); ok {
				count += utf16Len(text)
			}
		}
		if children, ok := nodeRecord["children"].([]any); ok {
			stack = append(stack, children...)
		}
	}
	return count
}

// MeasureDocumentCharCount mirrors the measurement used by the document
// service: max(content.length, countEditorDataText(editorData)) in UTF-16 code
// units. content may be nil when the write carried no content.
func MeasureDocumentCharCount(content *string, editorData any) int {
	contentLength := 0
	if content != nil {
		contentLength = utf16Len(*content)
	}
	editorLength := CountEditorDataText(editorData)
	if editorLength > contentLength {
		return editorLength
	}
	return contentLength
}

// ResolveDocumentWrite mirrors resolveDocumentWrite in editorData.ts without
// owning the async headless-editor snapshot step:
//
//   - HTML documents never carry editorData;
//   - valid Lexical editorData is kept as-is together with its content;
//   - missing content or a folder/meta-only update is left alone;
//   - Markdown content has a leading title heading dropped and is converted to
//     a Lexical snapshot through builder.
func ResolveDocumentWrite(
	ctx context.Context,
	builder MarkdownSnapshotBuilder,
	params ResolveDocumentWriteParams,
) (ResolvedDocumentWrite, error) {
	if params.FileType == HTMLDocumentFileType {
		return ResolvedDocumentWrite{Content: params.Content, EditorData: nil}, nil
	}
	if IsValidEditorData(params.EditorData) {
		return ResolvedDocumentWrite{Content: params.Content, EditorData: params.EditorData}, nil
	}
	if params.Content == nil || params.FileType == CustomFolderFileType {
		return ResolvedDocumentWrite{Content: params.Content, EditorData: params.EditorData}, nil
	}

	body := StripTitleHeading(*params.Content, params.Title)
	if builder == nil {
		return ResolvedDocumentWrite{}, ErrMarkdownSnapshotBuilderRequired
	}
	snapshot, err := builder.CreateMarkdownSnapshot(ctx, body)
	if err != nil {
		return ResolvedDocumentWrite{}, err
	}
	return ResolvedDocumentWrite{Content: &body, EditorData: snapshot.EditorData}, nil
}
