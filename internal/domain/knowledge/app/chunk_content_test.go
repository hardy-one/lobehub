package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestContentChunkDefaultChunkingAndMapping(t *testing.T) {
	content := []byte{1, 2, 3, 4, 5}
	worker := &fakeChunkContentWorker{
		handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
			return []core.DocumentChunk{
				{ID: "chunk-1", Metadata: map[string]any{"source": "test"}, PageContent: "Test content chunk 1"},
				{ID: "chunk-2", Metadata: map[string]any{"source": "test"}, PageContent: "Test content chunk 2"},
			}, nil
		},
	}
	chunker := app.NewContentChunk("", worker)

	result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
		Content:  content,
		Filename: "test-document.pdf",
		FileType: "application/pdf",
	})
	if err != nil {
		t.Fatalf("ChunkContent error: %v", err)
	}
	if worker.callCount() != 1 {
		t.Fatalf("worker calls = %d, want 1", worker.callCount())
	}
	if worker.filename[0] != "test-document.pdf" || !reflect.DeepEqual(worker.contents[0], content) {
		t.Fatalf("worker args = (%q, %v), want filename/content", worker.filename[0], worker.contents[0])
	}
	if len(result.Chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2", len(result.Chunks))
	}
	for index, chunk := range result.Chunks {
		want := core.NewChunkItem{
			ID:       "chunk-" + string(rune('1'+index)),
			Index:    index,
			Metadata: map[string]any{"source": "test"},
			Text:     "Test content chunk " + string(rune('1'+index)),
			Type:     core.ChunkItemTypeDocumentChunk,
		}
		if !reflect.DeepEqual(chunk, want) {
			t.Fatalf("chunk[%d] = %#v, want %#v", index, chunk, want)
		}
	}
	if result.UnstructuredChunks != nil {
		t.Fatalf("unstructuredChunks = %#v, want nil", result.UnstructuredChunks)
	}
}

func TestContentChunkPreservesOrderAndMetadata(t *testing.T) {
	worker := &fakeChunkContentWorker{
		handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
			return []core.DocumentChunk{
				{ID: "elem-3", Metadata: map[string]any{"source": "test.txt"}, PageContent: "Third"},
				{ID: "elem-1", Metadata: map[string]any{"page": 1, "loc": map[string]any{"lines": map[string]any{"from": 1, "to": 10}}}, PageContent: "First"},
				{ID: "elem-2", Metadata: map[string]any{}, PageContent: "Second"},
			}, nil
		},
	}
	chunker := app.NewContentChunk("", worker)
	result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
		Content:  []byte{1, 2, 3},
		Filename: "test.txt",
		FileType: "text/plain",
	})
	if err != nil {
		t.Fatalf("ChunkContent error: %v", err)
	}
	if len(result.Chunks) != 3 {
		t.Fatalf("len(chunks) = %d, want 3", len(result.Chunks))
	}
	texts := []string{result.Chunks[0].Text, result.Chunks[1].Text, result.Chunks[2].Text}
	if !reflect.DeepEqual(texts, []string{"Third", "First", "Second"}) {
		t.Fatalf("texts = %v", texts)
	}
	for index, chunk := range result.Chunks {
		if chunk.Index != index {
			t.Fatalf("chunk[%d].Index = %d", index, chunk.Index)
		}
		if chunk.Type != "DocumentChunk" {
			t.Fatalf("chunk[%d].Type = %q", index, chunk.Type)
		}
	}
	if result.Chunks[0].Metadata["source"] != "test.txt" {
		t.Fatalf("metadata not preserved: %#v", result.Chunks[0].Metadata)
	}
	if _, ok := result.Chunks[1].Metadata["loc"]; !ok {
		t.Fatalf("nested metadata lost: %#v", result.Chunks[1].Metadata)
	}
}

func TestContentChunkEmptyWorkerResult(t *testing.T) {
	worker := &fakeChunkContentWorker{}
	chunker := app.NewContentChunk("", worker)
	result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
		Content:  []byte{1},
		Filename: "test.pdf",
		FileType: "application/pdf",
	})
	if err != nil {
		t.Fatalf("ChunkContent error: %v", err)
	}
	if result.Chunks == nil || len(result.Chunks) != 0 {
		t.Fatalf("chunks = %#v, want non-nil empty slice", result.Chunks)
	}
	if result.UnstructuredChunks != nil {
		t.Fatalf("unstructuredChunks = %#v, want nil", result.UnstructuredChunks)
	}
}

func TestContentChunkExtensionsAndFallback(t *testing.T) {
	cases := []struct {
		name     string
		rules    string
		fileType string
		wantCall string
	}{
		{"no rules unknown type", "", "application/unknown", "application/unknown"},
		{"mime extension case insensitive", "PDF=unstructured,default", "application/PDF", "application/PDF"},
		{"multiple slashes uses last segment", "document=doc2x,default", "application/vnd.openxmlformats-officedocument/wordprocessingml.document", "application/vnd.openxmlformats-officedocument/wordprocessingml/document"},
		{"empty rule falls back to default chunker", "pdf=invalid", "application/pdf", "application/pdf"},
		{"doc2x placeholder falls through to default", "pdf=doc2x", "application/pdf", "application/pdf"},
		{"doc2x before default adds no call", "pdf=doc2x,default", "application/pdf", "application/pdf"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			worker := &fakeChunkContentWorker{
				handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
					return []core.DocumentChunk{{ID: "c1", Metadata: map[string]any{}, PageContent: "ok"}}, nil
				},
			}
			chunker := app.NewContentChunk(tc.rules, worker)
			result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
				Content:  []byte{1},
				Filename: "file",
				FileType: tc.fileType,
			})
			if err != nil {
				t.Fatalf("ChunkContent error: %v", err)
			}
			if worker.callCount() != 1 {
				t.Fatalf("worker calls = %d, want 1", worker.callCount())
			}
			if worker.filename[0] != "file" {
				t.Fatalf("filename = %q, want file", worker.filename[0])
			}
			if len(result.Chunks) != 1 || result.Chunks[0].Text != "ok" {
				t.Fatalf("result = %#v", result)
			}
		})
	}
}

func TestContentChunkServiceRoutingErrors(t *testing.T) {
	t.Run("throws worker error when single default service fails", func(t *testing.T) {
		wantErr := errors.New("LangChain error")
		worker := &fakeChunkContentWorker{
			handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				return nil, wantErr
			},
		}
		chunker := app.NewContentChunk("", worker)
		_, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if err != wantErr {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if worker.callCount() != 1 {
			t.Fatalf("worker calls = %d, want 1", worker.callCount())
		}
	})

	t.Run("shared limit failures stop the next service", func(t *testing.T) {
		refusals := []error{
			&core.FileParseError{Code: core.FileParseErrorCodeInputTooLarge, Message: "too big"},
			&core.FileParseBudgetError{Reason: core.FileParseBudgetReasonZipExpansion, Limit: 1, Actual: 2},
		}
		for _, refusal := range refusals {
			worker := &fakeChunkContentWorker{
				handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
					return nil, refusal
				},
			}
			chunker := app.NewContentChunk("pdf=unstructured,default", worker)
			_, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
				Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
			})
			if err != refusal {
				t.Fatalf("err = %v, want refusal %v", err, refusal)
			}
			if worker.callCount() != 1 {
				t.Fatalf("worker calls = %d, want 1 for %v", worker.callCount(), refusal)
			}
		}
	})

	t.Run("lets the next service try after one service failed on its own", func(t *testing.T) {
		worker := &fakeChunkContentWorker{
			handler: func(call int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				if call == 0 {
					return nil, &core.FileParseError{Code: core.FileParseErrorCodeParseFailed, Message: "first service cannot read it"}
				}
				return []core.DocumentChunk{{ID: "c1", Metadata: map[string]any{}, PageContent: "ok"}}, nil
			},
		}
		chunker := app.NewContentChunk("pdf=unstructured,default", worker)
		result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if err != nil {
			t.Fatalf("ChunkContent error: %v", err)
		}
		if worker.callCount() != 2 {
			t.Fatalf("worker calls = %d, want 2", worker.callCount())
		}
		if len(result.Chunks) != 1 || result.Chunks[0].Text != "ok" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("throws last service error after earlier service failed", func(t *testing.T) {
		firstErr := &core.FileParseError{Code: core.FileParseErrorCodeParseFailed}
		lastErr := errors.New("last service failed")
		worker := &fakeChunkContentWorker{
			handler: func(call int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				if call == 0 {
					return nil, firstErr
				}
				return nil, lastErr
			},
		}
		chunker := app.NewContentChunk("pdf=unstructured,default", worker)
		_, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if err != lastErr {
			t.Fatalf("err = %v, want %v", err, lastErr)
		}
		if worker.callCount() != 2 {
			t.Fatalf("worker calls = %d, want 2", worker.callCount())
		}
	})

	t.Run("compares service value with last service like baseline", func(t *testing.T) {
		ownErr := &core.FileParseError{Code: core.FileParseErrorCodeParseFailed}
		worker := &fakeChunkContentWorker{
			handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				return nil, ownErr
			},
		}
		chunker := app.NewContentChunk("pdf=default,default", worker)
		_, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if err != ownErr {
			t.Fatalf("err = %v, want %v", err, ownErr)
		}
		if worker.callCount() != 1 {
			t.Fatalf("worker calls = %d, want 1 (baseline value comparison)", worker.callCount())
		}
	})

	t.Run("default before trailing doc2x retries default as fallback", func(t *testing.T) {
		worker := &fakeChunkContentWorker{
			handler: func(call int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				if call == 0 {
					return nil, &core.FileParseError{Code: core.FileParseErrorCodeParseFailed}
				}
				return []core.DocumentChunk{{ID: "c1", Metadata: map[string]any{}, PageContent: "ok"}}, nil
			},
		}
		chunker := app.NewContentChunk("pdf=default,doc2x", worker)
		result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if err != nil {
			t.Fatalf("ChunkContent error: %v", err)
		}
		if worker.callCount() != 2 {
			t.Fatalf("worker calls = %d, want 2 (retry default after doc2x placeholder)", worker.callCount())
		}
		if len(result.Chunks) != 1 || result.Chunks[0].Text != "ok" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("fallback default runs when no service succeeded", func(t *testing.T) {
		// The only service is unstructured; its error is not the list's last
		// value only if another service follows, so use an empty rule where
		// the loop body never runs.
		worker := &fakeChunkContentWorker{
			handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				return []core.DocumentChunk{{ID: "c1", Metadata: map[string]any{}, PageContent: "fallback"}}, nil
			},
		}
		chunker := app.NewContentChunk("pdf=invalid", worker)
		result, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if err != nil {
			t.Fatalf("ChunkContent error: %v", err)
		}
		if worker.callCount() != 1 || result.Chunks[0].Text != "fallback" {
			t.Fatalf("calls=%d result=%#v", worker.callCount(), result)
		}
	})
}

func TestContentChunkContextAndConfigErrors(t *testing.T) {
	t.Run("pre-canceled context short-circuits before worker", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		worker := &fakeChunkContentWorker{}
		chunker := app.NewContentChunk("", worker)
		_, err := chunker.ChunkContent(ctx, app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if worker.callCount() != 0 {
			t.Fatalf("worker calls = %d, want 0", worker.callCount())
		}
	})

	t.Run("nil context is treated as background", func(t *testing.T) {
		worker := &fakeChunkContentWorker{
			handler: func(_ int, _ string, _ []byte) ([]core.DocumentChunk, error) {
				return nil, nil
			},
		}
		chunker := app.NewContentChunk("", worker)
		if _, err := chunker.ChunkContent(nil, app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		}); err != nil {
			t.Fatalf("ChunkContent(nil ctx) error: %v", err)
		}
	})

	t.Run("nil worker returns config error", func(t *testing.T) {
		chunker := app.NewContentChunk("", nil)
		_, err := chunker.ChunkContent(context.Background(), app.ChunkContentParams{
			Content: []byte{1}, Filename: "test.pdf", FileType: "application/pdf",
		})
		if !errors.Is(err, app.ErrContentChunkWorkerRequired) {
			t.Fatalf("err = %v, want ErrContentChunkWorkerRequired", err)
		}
		if !app.IsInternal(err) {
			t.Fatalf("config error kind = %v, want INTERNAL", err)
		}
	})
}
