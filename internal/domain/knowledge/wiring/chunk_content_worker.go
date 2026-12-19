package wiring

import (
	"context"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

var _ app.ContentChunkWorker = (*ContentChunkWorker)(nil)

// ContentChunkWorker adapts platform/workerclient.Client.ChunkDocument to
// app.ContentChunkWorker.
//
// It sends the filename and bytes to the Rust lobe-worker ChunkDocument RPC
// (no explicit format; the worker resolves it from the filename) and maps each
// returned chunk to core.DocumentChunk. Proto chunks carry no id or arbitrary
// metadata map, so ID stays empty and the available provenance/size fields are
// projected into Metadata.
//
// The adapter is immutable after construction and safe for concurrent use.
type ContentChunkWorker struct {
	client *workerclient.Client
}

// NewContentChunkWorker builds a worker adapter over client. A nil client is
// accepted; calls then return workerclient's closed-client typed error.
func NewContentChunkWorker(client *workerclient.Client) *ContentChunkWorker {
	return &ContentChunkWorker{client: client}
}

// ChunkContentInWorker calls WorkerService.ChunkDocument and maps the result.
//
// Error semantics:
//   - a pre-canceled/expired context returns ctx.Err() without an RPC;
//   - errors raised while the caller context is done return ctx.Err(), so
//     context.Canceled / context.DeadlineExceeded stay detectable;
//   - other gRPC failures are returned unchanged as *workerclient.Error, with
//     the package sentinels (ErrUnavailable, ErrInvalidArgument, ...),
//     status code and cause intact.
func (w *ContentChunkWorker) ChunkContentInWorker(
	ctx context.Context,
	filename string,
	content []byte,
) ([]core.DocumentChunk, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w == nil {
		return nil, workerclient.ErrClosed
	}

	response, err := w.client.ChunkDocument(ctx, &internalv1.ChunkDocumentRequest{
		Content:  content,
		Filename: filename,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	if response == nil {
		return []core.DocumentChunk{}, nil
	}

	chunks := make([]core.DocumentChunk, 0, len(response.GetChunks()))
	for _, chunk := range response.GetChunks() {
		if chunk == nil {
			continue
		}
		chunks = append(chunks, mapWorkerChunk(chunk))
	}
	return chunks, nil
}

func mapWorkerChunk(chunk *internalv1.DocumentChunk) core.DocumentChunk {
	metadata := map[string]any{
		"index":     chunk.GetIndex(),
		"charCount": chunk.GetCharCount(),
		"byteCount": chunk.GetByteCount(),
	}
	if headingPath := chunk.GetHeadingPath(); len(headingPath) > 0 {
		metadata["headingPath"] = copyStrings(headingPath)
	}
	if location := mapWorkerLocation(chunk.GetLocation()); location != nil {
		metadata["location"] = location
	}
	if chunk.LineStart != nil {
		metadata["lineStart"] = chunk.GetLineStart()
	}
	if chunk.LineEnd != nil {
		metadata["lineEnd"] = chunk.GetLineEnd()
	}
	return core.DocumentChunk{
		Metadata:    metadata,
		PageContent: chunk.GetText(),
	}
}

func mapWorkerLocation(location *internalv1.DocumentLocation) map[string]any {
	if location == nil || location.GetKind() == nil {
		return nil
	}
	switch kind := location.GetKind().(type) {
	case *internalv1.DocumentLocation_PdfPage:
		return map[string]any{
			"type": "pdfPage",
			"page": kind.PdfPage.GetPage(),
		}
	case *internalv1.DocumentLocation_XlsxSheet:
		sheet := kind.XlsxSheet
		if sheet == nil {
			return nil
		}
		result := map[string]any{
			"type": "xlsxSheet",
			"name": sheet.GetName(),
		}
		if sheet.Row != nil {
			result["row"] = *sheet.Row
		}
		return result
	case *internalv1.DocumentLocation_PptxSlide:
		return map[string]any{
			"type":  "pptxSlide",
			"slide": kind.PptxSlide.GetSlide(),
		}
	case *internalv1.DocumentLocation_EpubChapter:
		chapter := kind.EpubChapter
		if chapter == nil {
			return nil
		}
		result := map[string]any{
			"type":  "epubChapter",
			"index": chapter.GetIndex(),
		}
		if chapter.Title != nil {
			result["title"] = *chapter.Title
		}
		return result
	default:
		return nil
	}
}

func copyStrings(values []string) []string {
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}
