package wiring

import (
	"context"
	"strings"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

var _ DocumentContentParser = (*DocumentParseWorker)(nil)

// DocumentParseWorker adapts workerclient.Client.ParseDocument to
// DocumentContentParser.
//
// It sends the filename and bytes to the Rust lobe-worker ParseDocument RPC
// (no explicit format; the worker resolves it from the filename), joins the
// non-empty parsed block texts with a blank line, caps the stored content with
// core.CapParsedFileDocument, and records the worker's format/block/byte
// summary in Metadata. The adapter is immutable after construction and safe
// for concurrent use.
type DocumentParseWorker struct {
	client *workerclient.Client
}

// NewDocumentParseWorker builds a parser adapter over client. A nil client is
// accepted; calls then return workerclient's closed-client typed error.
func NewDocumentParseWorker(client *workerclient.Client) *DocumentParseWorker {
	return &DocumentParseWorker{client: client}
}

// ParseFileContent calls WorkerService.ParseDocument and maps the response.
//
// Error semantics match ContentChunkWorker: a pre-canceled context returns
// ctx.Err() without an RPC; an RPC error with a done caller context returns the
// caller's context error; other gRPC failures stay *workerclient.Error.
func (w *DocumentParseWorker) ParseFileContent(
	ctx context.Context,
	filename string,
	content []byte,
) (core.ParsedFileDocument, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return core.ParsedFileDocument{}, err
	}
	if w == nil {
		return core.ParsedFileDocument{}, workerclient.ErrClosed
	}

	response, err := w.client.ParseDocument(ctx, &internalv1.ParseDocumentRequest{
		Content:  content,
		Filename: filename,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.ParsedFileDocument{}, ctxErr
		}
		return core.ParsedFileDocument{}, err
	}
	if response == nil || response.GetDocument() == nil {
		return core.ParsedFileDocument{}, nil
	}

	document := response.GetDocument()
	parts := make([]string, 0, len(document.GetBlocks()))
	for _, block := range document.GetBlocks() {
		if block == nil {
			continue
		}
		text := block.GetText()
		if strings.TrimSpace(text) == "" {
			continue
		}
		parts = append(parts, text)
	}

	parsed := core.ParsedFileDocument{
		Content:  strings.Join(parts, "\n\n"),
		Metadata: map[string]any{},
	}
	if metadata := document.GetMetadata(); metadata != nil {
		if format := documentFormatName(metadata.GetFormat()); format != "" {
			parsed.Metadata["format"] = format
		}
		parsed.Metadata["blockCount"] = metadata.GetBlockCount()
		parsed.Metadata["charCount"] = metadata.GetCharCount()
		parsed.Metadata["byteCount"] = metadata.GetByteCount()
	}

	parsed = core.CapParsedFileDocument(parsed)
	if parsed.Content != "" {
		parsed.TotalCharCount = core.MeasureDocumentCharCount(&parsed.Content, nil)
		parsed.TotalLineCount = strings.Count(parsed.Content, "\n") + 1
	}
	return parsed, nil
}

func documentFormatName(format internalv1.DocumentFormat) string {
	switch format {
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF:
		return "pdf"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_DOCX:
		return "docx"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_XLSX:
		return "xlsx"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_PPTX:
		return "pptx"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_EPUB:
		return "epub"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_HTML:
		return "html"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_MARKDOWN:
		return "markdown"
	case internalv1.DocumentFormat_DOCUMENT_FORMAT_TEXT:
		return "text"
	default:
		return ""
	}
}
