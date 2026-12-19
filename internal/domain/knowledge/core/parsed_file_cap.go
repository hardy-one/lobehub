package core

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

// ParsedFileContentMaxChars mirrors PARSED_FILE_CONTENT_MAX_CHARS in
// apps/server/src/services/document/parsedFileCap.ts: the upper bound, in
// characters, of parsed file text stored in documents.content.
const ParsedFileContentMaxChars = 5_000_000

// ParsedFileDocument is the subset of FileDocument (@lobechat/file-loaders)
// that the capping rules read and preserve. Metadata keys not touched by the
// cap are kept; extra struct fields of the baseline type are not modeled here.
type ParsedFileDocument struct {
	Content        string
	FileType       string
	Filename       string
	Metadata       map[string]any
	Pages          any
	TotalCharCount int
	TotalLineCount int
}

// CapParsedFileDocument mirrors capParsedFileDocument in parsedFileCap.ts:
// truncates oversized parsed text before it is stored. `pages` repeats the
// full text so it is dropped (nil) for truncated documents; `metadata` records
// the original length and truncated flag.
func CapParsedFileDocument(fileDocument ParsedFileDocument) ParsedFileDocument {
	if utf16Len(fileDocument.Content) <= ParsedFileContentMaxChars {
		return fileDocument
	}

	head := sliceHeadUTF16(fileDocument.Content, ParsedFileContentMaxChars)
	content := head
	if fileDocument.FileType == "pdf" {
		content = closeCutPDFPage(head)
	}

	metadata := make(map[string]any, len(fileDocument.Metadata)+2)
	for key, value := range fileDocument.Metadata {
		metadata[key] = value
	}
	metadata["originalCharCount"] = utf16Len(fileDocument.Content)
	metadata["truncated"] = true

	return ParsedFileDocument{
		Content:        content,
		FileType:       fileDocument.FileType,
		Filename:       fileDocument.Filename,
		Metadata:       metadata,
		Pages:          nil,
		TotalCharCount: utf16Len(content),
		TotalLineCount: countJSLines(content),
	}
}

// StripPageWrappers mirrors stripPageWrappers in parsedFileCap.ts: page editor
// text carries no `<page>` wrappers, so strip them before capping. A cut
// inside a page would leave an opening tag with no closing tag, which the strip
// regex can no longer match.
func StripPageWrappers(fileDocument ParsedFileDocument) ParsedFileDocument {
	if !strings.Contains(fileDocument.Content, "<page") {
		return fileDocument
	}
	replaced := pageWrapperPattern.ReplaceAllString(fileDocument.Content, "$1")
	copied := fileDocument
	copied.Content = trimJS(replaced)
	return copied
}

var pageWrapperPattern = regexp.MustCompile(`(?s)<page[^>]*>(.*?)</page>`)

// sliceHeadUTF16 mirrors sliceHead in packages/prompts/src/textWindow/index.ts:
// returns at most maxChars leading UTF-16 code units without splitting a UTF-16
// surrogate pair.
func sliceHeadUTF16(text string, maxChars int) string {
	units := utf16.Encode([]rune(text))
	if len(units) <= maxChars {
		return text
	}
	cutoff := maxChars
	if cutoff < 0 {
		cutoff = 0
	}
	if cutoff > 0 {
		last := units[cutoff-1]
		if last >= 0xd800 && last <= 0xdbff {
			cutoff--
		}
	}
	return string(utf16.Decode(units[:cutoff]))
}

func countJSLines(text string) int {
	return strings.Count(text, "\n") + 1
}

const pageCloseTag = "\n</page>"

var cutTagSuffixes = func() [][]uint16 {
	candidates := []string{
		"</page", "</pag", "</pa", "</p", "</",
		"<page", "<pag", "<pa", "<p", "<",
	}
	suffixes := make([][]uint16, len(candidates))
	for i, candidate := range candidates {
		suffixes[i] = utf16.Encode([]rune(candidate))
	}
	return suffixes
}()

// closeCutPDFPage mirrors closeCutPage in parsedFileCap.ts. PDF loaders wrap
// each page in `<page ...>...</page>`. A cut inside a page leaves an opening
// tag with no closing tag (or a half-written tag at the tail); close the cut
// page, or drop a half-written opening tag, while staying within the cap.
func closeCutPDFPage(content string) string {
	units := utf16.Encode([]rune(content))
	open := lastIndexOfUTF16(units, []uint16{'<', 'p', 'a', 'g', 'e'})
	if open == -1 {
		return content
	}
	closeIndex := lastIndexOfUTF16(units, []uint16{'<', '/', 'p', 'a', 'g', 'e', '>'})
	if open < closeIndex {
		return content
	}

	openEnd := indexOfUTF16(units, []uint16{'>'}, open)
	if openEnd == -1 {
		return strings.TrimRightFunc(string(utf16.Decode(units[:open])), isJSSpace)
	}

	closeLen := utf16Len(pageCloseTag)
	bodyEnd := openEnd + 1
	if len(units)-closeLen > bodyEnd {
		bodyEnd = len(units) - closeLen
	}
	body := stripCutTagSuffix(units[:bodyEnd])
	return string(utf16.Decode(body)) + pageCloseTag
}

func stripCutTagSuffix(body []uint16) []uint16 {
	for _, suffix := range cutTagSuffixes {
		if len(body) < len(suffix) {
			continue
		}
		start := len(body) - len(suffix)
		match := true
		for i := range suffix {
			if body[start+i] != suffix[i] {
				match = false
				break
			}
		}
		if match {
			return body[:start]
		}
	}
	return body
}

func indexOfUTF16(haystack, needle []uint16, from int) int {
	if from < 0 {
		from = 0
	}
	if len(needle) == 0 {
		return from
	}
	for i := from; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func lastIndexOfUTF16(haystack, needle []uint16) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := len(haystack) - len(needle); i >= 0; i-- {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
