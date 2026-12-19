package core

import (
	"errors"
	"fmt"
	"strings"
)

// Constants mirrored from packages/const/src/file.ts.
const (
	// MaxFileParseSize is MAX_FILE_PARSE_SIZE (64 MiB).
	MaxFileParseSize int64 = 64 * 1024 * 1024
	// FileParseSizeLimitErrorMessage is FILE_PARSE_SIZE_LIMIT_ERROR_MESSAGE.
	FileParseSizeLimitErrorMessage = "Files larger than 67108864 bytes cannot be parsed in memory"
)

// ChunkingService names a chunking backend in the FILE_TYPE_CHUNKING_RULES
// routing table (baseline ChunkingService in
// apps/server/src/modules/ContentChunk/rules.ts).
type ChunkingService string

const (
	ChunkingServiceUnstructured ChunkingService = "unstructured"
	ChunkingServiceDoc2x        ChunkingService = "doc2x"
	ChunkingServiceDefault      ChunkingService = "default"
)

// ChunkingRules maps a lowercased file-type extension to its ordered chunking
// services, mirroring the Record<string, ChunkingService[]> returned by
// ChunkingRuleParser.parse.
type ChunkingRules map[string][]ChunkingService

func isKnownChunkingService(value string) bool {
	switch ChunkingService(value) {
	case ChunkingServiceUnstructured, ChunkingServiceDoc2x, ChunkingServiceDefault:
		return true
	default:
		return false
	}
}

// ParseChunkingRules mirrors ChunkingRuleParser.parse in
// apps/server/src/modules/ContentChunk/rules.ts.
//
// Rules are separated by ';' and each rule is `fileType=service,service`.
// Malformed rules (missing fileType or services) are skipped; file types are
// lowercased, service names are trimmed, lowercased and filtered against the
// three known services. A rule whose services are all invalid is still stored
// as an empty slice (matching the baseline, where a matched empty array is
// truthy and suppresses the default fallback inside getChunkingServices).
func ParseChunkingRules(rulesStr string) ChunkingRules {
	rules := make(ChunkingRules)
	for _, rule := range strings.Split(rulesStr, ";") {
		parts := strings.Split(rule, "=")
		if len(parts) < 2 {
			continue
		}
		fileType := parts[0]
		services := parts[1]
		if fileType == "" || services == "" {
			continue
		}

		parsed := make([]ChunkingService, 0)
		for _, raw := range strings.Split(services, ",") {
			service := strings.ToLower(strings.TrimSpace(raw))
			if isKnownChunkingService(service) {
				parsed = append(parsed, ChunkingService(service))
			}
		}
		rules[strings.ToLower(fileType)] = parsed
	}
	return rules
}

// ResolveChunkingServices mirrors getChunkingServices in
// apps/server/src/modules/ContentChunk/index.ts: the file type's last
// `/`-separated segment is lowercased and used as a lookup key; an unknown key
// falls back to ['default']. A known key keeps its rule value (including an
// empty slice), matching `this.chunkingRules[ext] || ['default']`.
func ResolveChunkingServices(fileType string, rules ChunkingRules) []ChunkingService {
	ext := ""
	if parts := strings.Split(fileType, "/"); len(parts) > 0 {
		ext = strings.ToLower(parts[len(parts)-1])
	}
	if services, ok := rules[ext]; ok {
		return append([]ChunkingService{}, services...)
	}
	return []ChunkingService{ChunkingServiceDefault}
}

// Chunking loader types returned by ChunkingLoaderType.
const (
	ChunkingLoaderTypeCode     = "code"
	ChunkingLoaderTypePPT      = "ppt"
	ChunkingLoaderTypePDF      = "pdf"
	ChunkingLoaderTypeMarkdown = "markdown"
	ChunkingLoaderTypeDoc      = "doc"
	ChunkingLoaderTypeDocx     = "docx"
	ChunkingLoaderTypeText     = "text"
	ChunkingLoaderTypeLatex    = "latex"
	ChunkingLoaderTypeCSV      = "csv"
	ChunkingLoaderTypeExcel    = "excel"
	ChunkingLoaderTypeEPUB     = "epub"
	ChunkingLoaderTypeIPYNB    = "ipynb"
)

// supportedLanguages mirrors SUPPORTED_LANGUAGES in
// src/libs/document-loaders/splitter/separators.ts.
var supportedLanguages = map[string]struct{}{
	"cpp":      {},
	"go":       {},
	"java":     {},
	"js":       {},
	"php":      {},
	"proto":    {},
	"python":   {},
	"rst":      {},
	"ruby":     {},
	"rust":     {},
	"scala":    {},
	"swift":    {},
	"markdown": {},
	"latex":    {},
	"html":     {},
	"sol":      {},
}

// supportTextList mirrors SUPPORT_TEXT_LIST in
// src/libs/document-loaders/file.ts.
var supportTextList = map[string]struct{}{
	"txt":      {},
	"markdown": {},
	"md":       {},
	"mdx":      {},
	"toml":     {},
	"yaml":     {},
	"yml":      {},
	"json":     {},
	"sh":       {},
	"patch":    {},
	"log":      {},
	"js":       {},
	"jsx":      {},
	"mjs":      {},
	"tsx":      {},
	"ts":       {},
	"less":     {},
	"css":      {},
	"rs":       {},
	"py":       {},
	"java":     {},
	"sql":      {},
	"db":       {},
}

// ChunkingLoaderType mirrors getChunkingLoaderType in
// src/libs/document-loaders/loaderType.ts. It resolves which built-in chunking
// loader handles a filename; an empty result (baseline undefined) means the
// chunking task is guaranteed to fail, so ChunkService must not create one.
func ChunkingLoaderType(filename string) string {
	name := filename
	if index := strings.LastIndexAny(name, `/\`); index >= 0 {
		name = name[index+1:]
	}
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return ""
	}
	extension := strings.ToLower(name[dot+1:])
	switch extension {
	case "csv", "doc", "docx", "epub", "ipynb", "pdf":
		return extension
	case "md", "mdx":
		return ChunkingLoaderTypeMarkdown
	case "pptx":
		return ChunkingLoaderTypePPT
	case "tex":
		return ChunkingLoaderTypeLatex
	case "xlsx":
		return ChunkingLoaderTypeExcel
	}
	if _, ok := supportedLanguages[extension]; ok {
		return ChunkingLoaderTypeCode
	}
	if _, ok := supportTextList[extension]; ok {
		return ChunkingLoaderTypeText
	}
	return ""
}

// IsChunkingUnsupported mirrors isChunkingUnsupported in
// packages/utils/src/isChunkingUnsupported.ts.
func IsChunkingUnsupported(fileType string) bool {
	return strings.HasPrefix(fileType, "image") ||
		strings.HasPrefix(fileType, "video") ||
		strings.HasPrefix(fileType, "audio")
}

// IsChunkingSupported mirrors isChunkingSupported in
// src/libs/document-loaders/loaderType.ts. When name is non-nil and non-empty
// the parser's own filename registry decides; otherwise only the MIME prefix
// heuristic is used. A nil name represents an absent filename.
func IsChunkingSupported(fileType string, name *string) bool {
	if name != nil && *name != "" {
		return ChunkingLoaderType(*name) != ""
	}
	return !IsChunkingUnsupported(fileType)
}

// DocumentChunk mirrors DocumentChunk in
// src/libs/document-loaders/types.ts, the worker's returned chunk shape.
type DocumentChunk struct {
	ID          string
	Metadata    map[string]any
	PageContent string
}

// NewChunkItem mirrors the chunk item ContentChunk maps each worker chunk to:
// `{ id, index, metadata, text, type: 'DocumentChunk' }`.
type NewChunkItem struct {
	ID       string         `json:"id,omitempty"`
	Index    int            `json:"index"`
	Metadata map[string]any `json:"metadata"`
	Text     string         `json:"text"`
	Type     string         `json:"type"`
}

// UnstructuredChunkItem is the unstructured chunk shape referenced by
// ChunkResult. The baseline default chunking path never produces it.
type UnstructuredChunkItem map[string]any

// ChunkResult mirrors ChunkResult in
// apps/server/src/modules/ContentChunk/index.ts.
type ChunkResult struct {
	Chunks             []NewChunkItem          `json:"chunks"`
	UnstructuredChunks []UnstructuredChunkItem `json:"unstructuredChunks,omitempty"`
}

// ChunkItemTypeDocumentChunk is the literal `type` value of every mapped
// chunk item.
const ChunkItemTypeDocumentChunk = "DocumentChunk"

// MapDocumentChunks mirrors chunkByDefault's result mapping in
// apps/server/src/modules/ContentChunk/index.ts: each worker chunk becomes
// `{ id: item.id, index, metadata: item.metadata, text: item.pageContent,
// type: 'DocumentChunk' }`, preserving order and deriving index from position.
func MapDocumentChunks(items []DocumentChunk) []NewChunkItem {
	chunks := make([]NewChunkItem, len(items))
	for index, item := range items {
		chunks[index] = NewChunkItem{
			ID:       item.ID,
			Index:    index,
			Metadata: item.Metadata,
			Text:     item.PageContent,
			Type:     ChunkItemTypeDocumentChunk,
		}
	}
	return chunks
}

// FileParseErrorCode mirrors FileParseErrorCode in
// apps/server/src/services/fileParse/errors.ts.
type FileParseErrorCode string

const (
	FileParseErrorCodeInputTooLarge  FileParseErrorCode = "INPUT_TOO_LARGE"
	FileParseErrorCodeLoadFailed     FileParseErrorCode = "LOAD_FAILED"
	FileParseErrorCodeOutOfMemory    FileParseErrorCode = "OUT_OF_MEMORY"
	FileParseErrorCodeOutputTooLarge FileParseErrorCode = "OUTPUT_TOO_LARGE"
	FileParseErrorCodeQueueFull      FileParseErrorCode = "QUEUE_FULL"
	FileParseErrorCodeQueueTimeout   FileParseErrorCode = "QUEUE_TIMEOUT"
	FileParseErrorCodeStartFailed    FileParseErrorCode = "START_FAILED"
	FileParseErrorCodeTimeout        FileParseErrorCode = "TIMEOUT"
	FileParseErrorCodeUnavailable    FileParseErrorCode = "UNAVAILABLE"
	FileParseErrorCodeWorkerFailed   FileParseErrorCode = "WORKER_FAILED"
	FileParseErrorCodeParseFailed    FileParseErrorCode = "PARSE_FAILED"
)

// FileParseError mirrors FileParseError in
// apps/server/src/services/fileParse/errors.ts.
type FileParseError struct {
	Code    FileParseErrorCode
	Message string
	Cause   error
}

// Error implements error.
func (e *FileParseError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" {
		return e.Message
	}
	return string(e.Code)
}

// Unwrap exposes the wrapped cause.
func (e *FileParseError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Retryable reports whether the failure is saturation rather than a bad file
// (QUEUE_FULL or QUEUE_TIMEOUT), matching FileParseError.retryable.
func (e *FileParseError) Retryable() bool {
	if e == nil {
		return false
	}
	return e.Code == FileParseErrorCodeQueueFull || e.Code == FileParseErrorCodeQueueTimeout
}

// FileParseBudgetReason mirrors FileParseBudgetReason in
// packages/file-loaders/src/fileParseBudget.ts.
type FileParseBudgetReason string

const (
	FileParseBudgetReasonSheetCells   FileParseBudgetReason = "sheet-cells"
	FileParseBudgetReasonSheetXML     FileParseBudgetReason = "sheet-xml"
	FileParseBudgetReasonZipEntries   FileParseBudgetReason = "zip-entries"
	FileParseBudgetReasonZipExpansion FileParseBudgetReason = "zip-expansion"
	FileParseBudgetReasonZipInput     FileParseBudgetReason = "zip-input"
)

// FileParseBudgetError mirrors FileParseBudgetError in
// packages/file-loaders/src/fileParseBudget.ts: a fixed structural budget
// refusal (not a corrupt file). Limit and Actual use the unit of Reason.
type FileParseBudgetError struct {
	Reason FileParseBudgetReason
	Limit  int64
	Actual int64
	Cause  error
}

// Error implements error with the baseline message format.
func (e *FileParseBudgetError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf(
		"File exceeds the parse budget (%s): %d > %d",
		e.Reason,
		e.Actual,
		e.Limit,
	)
}

// Unwrap exposes the wrapped cause.
func (e *FileParseBudgetError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsSharedLimitFailure mirrors isSharedLimitFailure in
// apps/server/src/services/fileParse/failure.ts: it walks the cause chain (at
// most 5 levels, like the baseline's depth guard) and reports whether the
// first recognized parse error is a limit every parser applies to the same
// bytes. Budget reasons sheet-xml, zip-entries, zip-expansion and zip-input
// and the INPUT_TOO_LARGE parse code are shared; sheet-cells and any other
// code are one parser's own failure.
func IsSharedLimitFailure(err error) bool {
	for current, depth := err, 0; current != nil && depth < 5; depth++ {
		switch failure := current.(type) {
		case *FileParseBudgetError:
			if failure != nil {
				return isSharedZipBudgetReason(failure.Reason)
			}
		case *FileParseError:
			if failure != nil {
				return failure.Code == FileParseErrorCodeInputTooLarge
			}
		}
		if errors.Unwrap(current) == nil {
			return false
		}
		current = errors.Unwrap(current)
	}
	return false
}

func isSharedZipBudgetReason(reason FileParseBudgetReason) bool {
	switch reason {
	case FileParseBudgetReasonSheetXML,
		FileParseBudgetReasonZipEntries,
		FileParseBudgetReasonZipExpansion,
		FileParseBudgetReasonZipInput:
		return true
	default:
		return false
	}
}
