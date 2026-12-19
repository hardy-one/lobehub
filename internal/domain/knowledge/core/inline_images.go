package core

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// ErrAttachmentMetadataLookupRequired is returned by ResolveInlineImages when
// file ids still need metadata resolution and no lookup was supplied.
var ErrAttachmentMetadataLookupRequired = errors.New("knowledge: attachment metadata lookup is required")

// InlineImage is an image the user put inline in a message body, resolved to
// the caller's own model-readable image file with a signed storage URL.
type InlineImage struct {
	ID  string
	URL string
}

// AttachmentMetadata is the subset of ChatFileItem that ResolveInlineImages
// reads: the file id, its MIME file type, and its resolved URL.
type AttachmentMetadata struct {
	ID       string
	FileType string
	URL      string
}

// AttachmentMetadataLookup resolves file ids to attachment metadata within the
// caller's scope. It replaces resolveAttachmentMetadata's DB + URL-signing path
// for the pure inline-image rule; stores/app provide the implementation.
type AttachmentMetadataLookup interface {
	ResolveAttachmentMetadata(
		ctx context.Context,
		scope FileLookupScope,
		fileIDs []string,
	) ([]AttachmentMetadata, error)
}

// IsModelImageFileType mirrors isModelImageFileType in
// packages/database/src/models/message/attachments.ts: only image formats
// vision models accept are model-readable (GIF, JPEG/JPG, PNG, WEBP). The MIME
// type is lowercased, trimmed and stripped of parameters before comparison.
func IsModelImageFileType(fileType string) bool {
	mimeType := fileType
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = mimeType[:index]
	}
	mimeType = strings.ToLower(trimJS(mimeType))
	switch mimeType {
	case "image/gif", "image/jpeg", "image/jpg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}

// CollectMarkdownImageUrls mirrors collectMarkdownImageUrls in
// apps/server/src/services/file/inlineImages.ts: the URLs of every rendered
// Markdown image, in order. Parsed as CommonMark+GFM, so image syntax inside
// fenced code blocks, inline code spans or backslash escapes stays text; plain
// links and reference definitions are not images. Reference images resolve
// against definitions (first definition wins, CommonMark label normalization).
func CollectMarkdownImageUrls(markdown string) []string {
	result := []string{}
	if markdown == "" || !strings.Contains(markdown, "![") {
		return result
	}

	fencedRanges := findFencedCodeRanges(markdown)
	indentedRanges := findIndentedCodeRanges(markdown, fencedRanges)
	codeRanges := mergeSkipRanges(append(fencedRanges, indentedRanges...))
	htmlRanges := findHTMLBlockRanges(markdown, codeRanges)
	codeRanges = mergeSkipRanges(append(codeRanges, htmlRanges...))
	definitions, definitionRanges := collectReferenceDefinitions(markdown, codeRanges)

	skips := mergeSkipRanges(append(codeRanges, definitionRanges...))

	// Fast path for the common case: no definitions means reference syntax
	// cannot resolve, but inline images still can.
	extract := func(start int) (string, int, bool) {
		if start+1 >= len(markdown) || markdown[start] != '!' || markdown[start+1] != '[' {
			return "", start, false
		}
		altEnd, ok := findClosingBracket(markdown, start+2)
		if !ok {
			return "", start, false
		}
		altText := markdown[start+2 : altEnd]
		after := altEnd + 1

		if after < len(markdown) && markdown[after] == '(' {
			url, end, ok := parseInlineImageDestination(markdown, after+1)
			if !ok {
				return "", start, false
			}
			return url, end, true
		}

		if after < len(markdown) && markdown[after] == '[' {
			labelEnd, ok := findClosingReferenceLabel(markdown, after+1)
			if !ok {
				return "", start, false
			}
			label := markdown[after+1 : labelEnd]
			if label == "" {
				label = altText
			}
			if url, ok := definitions[normalizeReferenceLabel(label)]; ok {
				return url, labelEnd + 1, true
			}
			return "", start, false
		}

		// Shortcut reference image: ![alt]
		if url, ok := definitions[normalizeReferenceLabel(altText)]; ok {
			return url, after, true
		}
		return "", start, false
	}

	position := 0
	skipIndex := 0
	for position < len(markdown) {
		for skipIndex < len(skips) && position >= skips[skipIndex][1] {
			skipIndex++
		}
		if skipIndex < len(skips) && position >= skips[skipIndex][0] {
			position = skips[skipIndex][1]
			continue
		}

		character := markdown[position]

		if character == '\\' && position+1 < len(markdown) && isASCIIPunctuation(markdown[position+1]) {
			position += 2
			continue
		}

		if character == '`' {
			runLength := countRun(markdown, position, '`')
			if closeIndex := findCodeSpanClose(markdown, position+runLength, runLength); closeIndex >= 0 {
				position = closeIndex + runLength
				continue
			}
			position += runLength
			continue
		}

		if character == '!' && position+1 < len(markdown) && markdown[position+1] == '[' {
			if url, end, ok := extract(position); ok {
				result = append(result, url)
				position = end
				continue
			}
		}

		position++
	}
	return result
}

// ResolveInlineImages mirrors resolveInlineImages in
// apps/server/src/services/file/inlineImages.ts:
//
//   - collect markdown image URLs in order;
//   - resolve them to caller-scoped file ids (proxy / legacy storage key);
//   - skip ids already delivered as attachments;
//   - resolve metadata and keep only model-readable images with a URL.
//
// Empty inputs never call a lookup.
func ResolveInlineImages(
	ctx context.Context,
	markdown string,
	excludeIDs []string,
	scope FileLookupScope,
	fileLookup FileIDLookup,
	metadataLookup AttachmentMetadataLookup,
) ([]InlineImage, error) {
	urls := CollectMarkdownImageUrls(markdown)
	if len(urls) == 0 {
		return []InlineImage{}, nil
	}

	fileIDs, err := ResolveFileIDsFromURLs(ctx, urls, scope, fileLookup)
	if err != nil {
		return nil, err
	}
	excluded := make(map[string]bool, len(excludeIDs))
	for _, id := range excludeIDs {
		excluded[id] = true
	}
	filtered := make([]string, 0, len(fileIDs))
	for _, id := range fileIDs {
		if !excluded[id] {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 0 {
		return []InlineImage{}, nil
	}
	if metadataLookup == nil {
		return nil, ErrAttachmentMetadataLookupRequired
	}

	items, err := metadataLookup.ResolveAttachmentMetadata(ctx, scope, filtered)
	if err != nil {
		return nil, err
	}
	result := make([]InlineImage, 0, len(items))
	for _, item := range items {
		if IsModelImageFileType(item.FileType) && item.URL != "" {
			result = append(result, InlineImage{ID: item.ID, URL: item.URL})
		}
	}
	return result, nil
}

// -----------------------------------------------------------------------------
// Markdown scanning helpers
// -----------------------------------------------------------------------------

func findFencedCodeRanges(markdown string) [][2]int {
	ranges := make([][2]int, 0)
	inFence := false
	var fenceChar byte
	fenceLength := 0
	fenceStart := 0

	lineStart := 0
	for lineStart <= len(markdown) {
		if lineStart == len(markdown) && len(markdown) > 0 {
			break
		}
		relativeEnd := strings.IndexByte(markdown[lineStart:], '\n')
		lineEnd := len(markdown)
		nextStart := len(markdown) + 1
		if relativeEnd >= 0 {
			lineEnd = lineStart + relativeEnd
			nextStart = lineEnd + 1
		}
		line := strings.TrimSuffix(markdown[lineStart:lineEnd], "\r")

		if !inFence {
			if char, length, ok := parseFenceOpen(line); ok {
				inFence = true
				fenceChar = char
				fenceLength = length
				fenceStart = lineStart
			}
		} else if isFenceClose(line, fenceChar, fenceLength) {
			end := lineEnd
			if relativeEnd >= 0 {
				end = nextStart
			}
			ranges = append(ranges, [2]int{fenceStart, end})
			inFence = false
		}

		if nextStart > len(markdown) {
			break
		}
		lineStart = nextStart
	}
	if inFence {
		ranges = append(ranges, [2]int{fenceStart, len(markdown)})
	}
	return ranges
}

func findIndentedCodeRanges(markdown string, fencedRanges [][2]int) [][2]int {
	ranges := make([][2]int, 0)
	inIndented := false
	rangeStart := 0
	previousBlank := true
	insideFenced := func(position int) bool {
		for _, rng := range fencedRanges {
			if position >= rng[0] && position < rng[1] {
				return true
			}
		}
		return false
	}

	lineStart := 0
	for lineStart <= len(markdown) {
		if lineStart == len(markdown) && len(markdown) > 0 {
			break
		}
		relativeEnd := strings.IndexByte(markdown[lineStart:], '\n')
		lineEnd := len(markdown)
		nextStart := len(markdown) + 1
		if relativeEnd >= 0 {
			lineEnd = lineStart + relativeEnd
			nextStart = lineEnd + 1
		}
		line := strings.TrimSuffix(markdown[lineStart:lineEnd], "\r")

		if insideFenced(lineStart) {
			if inIndented {
				ranges = append(ranges, [2]int{rangeStart, lineStart})
				inIndented = false
			}
			previousBlank = false
		} else if trimJS(line) == "" {
			if !inIndented {
				previousBlank = true
			}
		} else if inIndented {
			if hasIndentedCodePrefix(line) {
				// continue the code block
			} else {
				ranges = append(ranges, [2]int{rangeStart, lineStart})
				inIndented = false
				previousBlank = false
			}
		} else if previousBlank && hasIndentedCodePrefix(line) {
			inIndented = true
			rangeStart = lineStart
			previousBlank = false
		} else {
			previousBlank = false
		}

		if nextStart > len(markdown) {
			break
		}
		lineStart = nextStart
	}
	if inIndented {
		ranges = append(ranges, [2]int{rangeStart, len(markdown)})
	}
	return ranges
}

func hasIndentedCodePrefix(line string) bool {
	return strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
}

var htmlBlockTagNames = map[string]bool{
	"address": true, "article": true, "aside": true, "base": true, "basefont": true,
	"blockquote": true, "body": true, "caption": true, "center": true, "col": true,
	"colgroup": true, "dd": true, "details": true, "dialog": true, "dir": true,
	"div": true, "dl": true, "dt": true, "fieldset": true, "figcaption": true,
	"figure": true, "footer": true, "form": true, "frame": true, "frameset": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"head": true, "header": true, "hr": true, "html": true, "iframe": true,
	"legend": true, "li": true, "link": true, "main": true, "menu": true,
	"menuitem": true, "nav": true, "noframes": true, "ol": true, "optgroup": true,
	"option": true, "p": true, "param": true, "pre": true, "script": true,
	"search": true, "section": true, "style": true, "summary": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true,
	"title": true, "tr": true, "track": true, "ul": true,
}

func findHTMLBlockRanges(markdown string, codeRanges [][2]int) [][2]int {
	ranges := make([][2]int, 0)
	inHTML := false
	rangeStart := 0
	insideCode := func(position int) bool {
		for _, rng := range codeRanges {
			if position >= rng[0] && position < rng[1] {
				return true
			}
		}
		return false
	}

	lineStart := 0
	for lineStart <= len(markdown) {
		if lineStart == len(markdown) && len(markdown) > 0 {
			break
		}
		relativeEnd := strings.IndexByte(markdown[lineStart:], '\n')
		lineEnd := len(markdown)
		nextStart := len(markdown) + 1
		if relativeEnd >= 0 {
			lineEnd = lineStart + relativeEnd
			nextStart = lineEnd + 1
		}
		line := strings.TrimSuffix(markdown[lineStart:lineEnd], "\r")

		if insideCode(lineStart) {
			if inHTML {
				ranges = append(ranges, [2]int{rangeStart, lineStart})
				inHTML = false
			}
		} else if inHTML {
			if trimJS(line) == "" {
				ranges = append(ranges, [2]int{rangeStart, lineStart})
				inHTML = false
			}
		} else if trimJS(line) != "" && isHTMLBlockStart(line) {
			inHTML = true
			rangeStart = lineStart
		}

		if nextStart > len(markdown) {
			break
		}
		lineStart = nextStart
	}
	if inHTML {
		ranges = append(ranges, [2]int{rangeStart, len(markdown)})
	}
	return ranges
}

func isHTMLBlockStart(line string) bool {
	position := 0
	for position < len(line) && position < 3 && line[position] == ' ' {
		position++
	}
	if position >= len(line) || line[position] != '<' {
		return false
	}
	rest := line[position:]
	if strings.HasPrefix(rest, "<!--") || strings.HasPrefix(rest, "<?") || strings.HasPrefix(rest, "<![CDATA[") || strings.HasPrefix(rest, "<!") {
		return true
	}
	position = 1
	if position < len(rest) && rest[position] == '/' {
		position++
	}
	start := position
	for position < len(rest) && ((rest[position] >= 'a' && rest[position] <= 'z') || (rest[position] >= 'A' && rest[position] <= 'Z')) {
		position++
	}
	if position == start {
		return false
	}
	tag := strings.ToLower(rest[start:position])
	if position >= len(rest) || (rest[position] != ' ' && rest[position] != '\t' && rest[position] != '>' && rest[position] != '/') {
		return false
	}
	return htmlBlockTagNames[tag]
}

func parseFenceOpen(line string) (byte, int, bool) {
	position := 0
	for position < len(line) && position < 3 && line[position] == ' ' {
		position++
	}
	if position >= len(line) || (line[position] != '`' && line[position] != '~') {
		return 0, 0, false
	}
	character := line[position]
	runLength := countRun(line, position, character)
	if runLength < 3 {
		return 0, 0, false
	}
	if character == '`' && strings.ContainsRune(line[position+runLength:], '`') {
		return 0, 0, false
	}
	return character, runLength, true
}

func isFenceClose(line string, character byte, minimumLength int) bool {
	position := 0
	for position < len(line) && position < 3 && line[position] == ' ' {
		position++
	}
	if position >= len(line) || line[position] != character {
		return false
	}
	runLength := countRun(line, position, character)
	if runLength < minimumLength {
		return false
	}
	rest := line[position+runLength:]
	for i := 0; i < len(rest); i++ {
		if rest[i] != ' ' && rest[i] != '\t' {
			return false
		}
	}
	return true
}

func countRun(value string, start int, character byte) int {
	length := 0
	for start+length < len(value) && value[start+length] == character {
		length++
	}
	return length
}

func findCodeSpanClose(markdown string, searchFrom int, runLength int) int {
	position := searchFrom
	for position < len(markdown) {
		index := strings.IndexByte(markdown[position:], '`')
		if index < 0 {
			return -1
		}
		position += index
		currentRun := countRun(markdown, position, '`')
		if currentRun == runLength {
			return position
		}
		position += currentRun
	}
	return -1
}

func collectReferenceDefinitions(
	markdown string,
	codeRanges [][2]int,
) (map[string]string, [][2]int) {
	definitions := make(map[string]string)
	definitionRanges := make([][2]int, 0)

	insideCode := func(position int) bool {
		for _, rng := range codeRanges {
			if position >= rng[0] && position < rng[1] {
				return true
			}
		}
		return false
	}

	canStartBlock := true
	lineStart := 0
	for lineStart <= len(markdown) {
		if lineStart == len(markdown) && len(markdown) > 0 {
			break
		}
		relativeEnd := strings.IndexByte(markdown[lineStart:], '\n')
		lineEnd := len(markdown)
		nextStart := len(markdown) + 1
		if relativeEnd >= 0 {
			lineEnd = lineStart + relativeEnd
			nextStart = lineEnd + 1
		}
		rawLine := markdown[lineStart:lineEnd]
		line := strings.TrimSuffix(rawLine, "\r")

		consumedNext := false
		consumedEnd := 0
		if !insideCode(lineStart) {
			if trimJS(line) == "" {
				canStartBlock = true
			} else if canStartBlock {
				if label, destination, ok := parseReferenceDefinition(line); ok {
					key := normalizeReferenceLabel(label)
					if key != "" {
						if _, exists := definitions[key]; !exists {
							definitions[key] = destination
						}
						end := lineEnd
						if relativeEnd >= 0 {
							end = nextStart
						}
						definitionRanges = append(definitionRanges, [2]int{lineStart, end})
					}
				} else if isDefinitionLabelLine(line) && nextStart <= len(markdown) && !insideCode(nextStart) {
					nextRelativeEnd := strings.IndexByte(markdown[nextStart:], '\n')
					nextLineEnd := len(markdown)
					nextNextStart := len(markdown) + 1
					if nextRelativeEnd >= 0 {
						nextLineEnd = nextStart + nextRelativeEnd
						nextNextStart = nextLineEnd + 1
					}
					nextLine := strings.TrimSuffix(markdown[nextStart:nextLineEnd], "\r")
					combined := strings.TrimRight(line, " \t") + " " + trimJSSpaces(stripBlockquotePrefix(nextLine))
					if label, destination, ok := parseReferenceDefinition(combined); ok {
						key := normalizeReferenceLabel(label)
						if key != "" {
							if _, exists := definitions[key]; !exists {
								definitions[key] = destination
							}
							end := nextLineEnd
							if nextRelativeEnd >= 0 {
								end = nextNextStart
							}
							definitionRanges = append(definitionRanges, [2]int{lineStart, end})
							consumedNext = true
							consumedEnd = nextNextStart
						}
					}
				} else if !parseDefinitionBlockLine(line) {
					canStartBlock = false
				}
			} else {
				canStartBlock = false
			}
		}

		if consumedNext {
			if consumedEnd > len(markdown) {
				break
			}
			lineStart = consumedEnd
			continue
		}
		if nextStart > len(markdown) {
			break
		}
		lineStart = nextStart
	}
	return definitions, definitionRanges
}

func trimJSSpaces(value string) string {
	return strings.TrimFunc(value, isJSSpace)
}

func isDefinitionLabelLine(line string) bool {
	candidate := stripBlockquotePrefix(line)
	position := 0
	for position < len(candidate) && position < 3 && candidate[position] == ' ' {
		position++
	}
	if position >= len(candidate) || candidate[position] != '[' {
		return false
	}
	for i := position + 1; i < len(candidate); i++ {
		if candidate[i] == '\\' && i+1 < len(candidate) {
			i++
			continue
		}
		if candidate[i] == '[' {
			return false
		}
		if candidate[i] == ']' {
			return i+1 < len(candidate) && candidate[i+1] == ':' && position+1 < i && trimJSSpaces(candidate[i+1:]) == ":"
		}
	}
	return false
}

func parseDefinitionBlockLine(line string) bool {
	if _, _, ok := parseReferenceDefinition(line); ok {
		return true
	}
	return isDefinitionLabelLine(line)
}

func stripBlockquotePrefix(line string) string {
	start := 0
	for {
		position := start
		spaces := 0
		for position < len(line) && line[position] == ' ' && spaces < 3 {
			position++
			spaces++
		}
		if position < len(line) && line[position] == '>' {
			position++
			if position < len(line) && (line[position] == ' ' || line[position] == '\t') {
				position++
			}
			start = position
			continue
		}
		return line[start:]
	}
}

func parseReferenceDefinition(line string) (string, string, bool) {
	line = stripBlockquotePrefix(line)
	position := 0
	for position < len(line) && position < 3 && line[position] == ' ' {
		position++
	}
	if position >= len(line) || line[position] != '[' {
		return "", "", false
	}
	labelStart := position + 1
	labelEnd := -1
	for i := labelStart; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) {
			i++
			continue
		}
		if line[i] == '[' {
			return "", "", false
		}
		if line[i] == ']' {
			labelEnd = i
			break
		}
	}
	if labelEnd <= labelStart || labelEnd+1 >= len(line) || line[labelEnd+1] != ':' {
		return "", "", false
	}
	label := line[labelStart:labelEnd]
	if normalizeReferenceLabel(label) == "" {
		return "", "", false
	}
	position = labelEnd + 2
	for position < len(line) && (line[position] == ' ' || line[position] == '\t') {
		position++
	}
	if position >= len(line) {
		return "", "", false
	}
	destination, _, ok := parseLinkDestination(line, position)
	if !ok {
		return "", "", false
	}
	return label, destination, true
}

func parseLinkDestination(text string, start int) (string, int, bool) {
	if start >= len(text) {
		return "", start, false
	}
	if text[start] == '<' {
		position := start + 1
		for position < len(text) {
			character := text[position]
			if character == '\\' && position+1 < len(text) {
				position += 2
				continue
			}
			if character == '\n' || character == '\r' || character == '<' {
				return "", start, false
			}
			if character == '>' {
				destination := decodeMarkdownReferences(text[start+1 : position])
				return destination, position + 1, true
			}
			position++
		}
		return "", start, false
	}

	position := start
	depth := 0
	for position < len(text) {
		character := text[position]
		if character == '\\' && position+1 < len(text) && isASCIIPunctuation(text[position+1]) {
			position += 2
			continue
		}
		if character == '(' {
			depth++
			position++
			continue
		}
		if character == ')' {
			if depth == 0 {
				break
			}
			depth--
			position++
			continue
		}
		if isMarkdownWhitespaceByte(character) {
			break
		}
		if character < 0x20 || character == 0x7f {
			return "", start, false
		}
		position++
	}
	if depth != 0 {
		return "", start, false
	}
	destination := decodeMarkdownReferences(text[start:position])
	return destination, position, true
}

func parseInlineImageDestination(markdown string, start int) (string, int, bool) {
	position := start
	for position < len(markdown) && isMarkdownWhitespaceByte(markdown[position]) {
		position++
	}
	if position >= len(markdown) {
		return "", start, false
	}

	destination, next, ok := parseLinkDestination(markdown, position)
	if !ok {
		return "", start, false
	}
	position = next

	whitespaceStart := position
	for position < len(markdown) && isMarkdownWhitespaceByte(markdown[position]) {
		position++
	}
	if position < len(markdown) && markdown[position] == ')' {
		return destination, position + 1, true
	}

	// Optional title, which must be separated from the destination by
	// whitespace.
	if position == whitespaceStart || position >= len(markdown) {
		return "", start, false
	}
	var closing byte
	switch markdown[position] {
	case '"':
		closing = '"'
	case '\'':
		closing = '\''
	case '(':
		closing = ')'
	default:
		return "", start, false
	}
	titleStart := position + 1
	titleEnd := -1
	for i := titleStart; i < len(markdown); i++ {
		if markdown[i] == '\\' && i+1 < len(markdown) {
			i++
			continue
		}
		if markdown[i] == closing {
			titleEnd = i
			break
		}
	}
	if titleEnd < 0 {
		return "", start, false
	}
	position = titleEnd + 1
	for position < len(markdown) && isMarkdownWhitespaceByte(markdown[position]) {
		position++
	}
	if position >= len(markdown) || markdown[position] != ')' {
		return "", start, false
	}
	return destination, position + 1, true
}

func findClosingBracket(markdown string, start int) (int, bool) {
	depth := 0
	for i := start; i < len(markdown); i++ {
		if markdown[i] == '\\' && i+1 < len(markdown) {
			i++
			continue
		}
		if markdown[i] == '`' {
			runLength := countRun(markdown, i, '`')
			if closeIndex := findCodeSpanClose(markdown, i+runLength, runLength); closeIndex >= 0 {
				i = closeIndex + runLength - 1
				continue
			}
			i += runLength - 1
			continue
		}
		if markdown[i] == '[' {
			depth++
			continue
		}
		if markdown[i] == ']' {
			if depth == 0 {
				return i, true
			}
			depth--
		}
	}
	return -1, false
}

func findClosingReferenceLabel(markdown string, start int) (int, bool) {
	for i := start; i < len(markdown); i++ {
		if markdown[i] == '\\' && i+1 < len(markdown) {
			i++
			continue
		}
		if markdown[i] == '[' {
			return -1, false
		}
		if markdown[i] == ']' {
			return i, true
		}
	}
	return -1, false
}

func normalizeReferenceLabel(label string) string {
	decoded := decodeMarkdownReferences(label)
	fields := strings.Fields(decoded)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToUpper(strings.Join(fields, " "))
}

func decodeMarkdownEscapes(value string) string {
	if !strings.Contains(value, "\\") {
		return value
	}
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) && isASCIIPunctuation(value[i+1]) {
			builder.WriteByte(value[i+1])
			i++
			continue
		}
		builder.WriteByte(value[i])
	}
	return builder.String()
}

func decodeMarkdownReferences(value string) string {
	value = decodeMarkdownEscapes(value)
	if !strings.Contains(value, "&") {
		return value
	}
	var builder strings.Builder
	for i := 0; i < len(value); {
		if value[i] != '&' {
			builder.WriteByte(value[i])
			i++
			continue
		}
		semicolon := strings.IndexByte(value[i:], ';')
		if semicolon > 1 && semicolon <= 12 {
			entity := value[i+1 : i+semicolon]
			if decoded, ok := decodeHTMLEntity(entity); ok {
				builder.WriteString(decoded)
				i += semicolon + 1
				continue
			}
		}
		builder.WriteByte('&')
		i++
	}
	return builder.String()
}

var namedHTMLEntities = map[string]string{
	"amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'", "nbsp": "\u00a0",
	"copy": "\u00a9", "reg": "\u00ae", "trade": "\u2122", "hellip": "\u2026",
	"mdash": "\u2014", "ndash": "\u2013", "lsquo": "\u2018", "rsquo": "\u2019",
	"ldquo": "\u201c", "rdquo": "\u201d", "laquo": "\u00ab", "raquo": "\u00bb",
	"times": "\u00d7", "divide": "\u00f7", "deg": "\u00b0", "plusmn": "\u00b1",
	"frac12": "\u00bd", "sup2": "\u00b2", "sup3": "\u00b3", "micro": "\u00b5",
	"para": "\u00b6", "sect": "\u00a7", "middot": "\u00b7", "bull": "\u2022",
	"dagger": "\u2020", "permil": "\u2030", "euro": "\u20ac", "pound": "\u00a3",
	"yen": "\u00a5", "cent": "\u00a2",
}

func decodeHTMLEntity(entity string) (string, bool) {
	if strings.HasPrefix(entity, "#x") || strings.HasPrefix(entity, "#X") {
		return decodeNumericEntity(entity[2:], 16)
	}
	if strings.HasPrefix(entity, "#") {
		return decodeNumericEntity(entity[1:], 10)
	}
	if decoded, ok := namedHTMLEntities[entity]; ok {
		return decoded, true
	}
	return "", false
}

func decodeNumericEntity(digits string, base int) (string, bool) {
	if digits == "" {
		return "", false
	}
	value := 0
	for i := 0; i < len(digits); i++ {
		character := digits[i]
		var digit int
		switch {
		case character >= '0' && character <= '9':
			digit = int(character - '0')
		case base == 16 && character >= 'a' && character <= 'f':
			digit = int(character-'a') + 10
		case base == 16 && character >= 'A' && character <= 'F':
			digit = int(character-'A') + 10
		default:
			return "", false
		}
		if digit >= base {
			return "", false
		}
		value = value*base + digit
		if value > 0x10ffff {
			value = 0x10ffff + 1
		}
	}
	if value == 0 || value > 0x10ffff || (value >= 0xd800 && value <= 0xdfff) {
		return "\ufffd", true
	}
	return string(rune(value)), true
}

func isASCIIPunctuation(character byte) bool {
	switch character {
	case '!', '"', '#', '$', '%', '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
		':', ';', '<', '=', '>', '?', '@', '[', '\\', ']', '^', '_', '`', '{', '|', '}', '~':
		return true
	default:
		return false
	}
}

func isMarkdownWhitespaceByte(character byte) bool {
	return character == ' ' || character == '\t' || character == '\n' || character == '\r'
}

func mergeSkipRanges(ranges [][2]int) [][2]int {
	if len(ranges) == 0 {
		return nil
	}
	sorted := make([][2]int, len(ranges))
	copy(sorted, ranges)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i][0] == sorted[j][0] {
			return sorted[i][1] < sorted[j][1]
		}
		return sorted[i][0] < sorted[j][0]
	})
	merged := make([][2]int, 0, len(sorted))
	for _, rng := range sorted {
		if len(merged) == 0 || rng[0] > merged[len(merged)-1][1] {
			merged = append(merged, rng)
			continue
		}
		if rng[1] > merged[len(merged)-1][1] {
			merged[len(merged)-1][1] = rng[1]
		}
	}
	return merged
}
