package wiring_test

import (
	"context"
	"errors"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type chunkDocWorkerServer struct {
	internalv1.UnimplementedWorkerServiceServer

	mu       sync.Mutex
	request  *internalv1.ChunkDocumentRequest
	calls    int
	response *internalv1.ChunkDocumentResponse
	err      error
	hook     func(context.Context, *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error)
}

func (s *chunkDocWorkerServer) ChunkDocument(
	ctx context.Context,
	req *internalv1.ChunkDocumentRequest,
) (*internalv1.ChunkDocumentResponse, error) {
	s.mu.Lock()
	s.request = proto.Clone(req).(*internalv1.ChunkDocumentRequest)
	s.calls++
	hook := s.hook
	response := s.response
	err := s.err
	s.mu.Unlock()
	if hook != nil {
		return hook(ctx, req)
	}
	return response, err
}

func (s *chunkDocWorkerServer) setResponse(
	response *internalv1.ChunkDocumentResponse,
	err error,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.response = response
	s.err = err
}

func (s *chunkDocWorkerServer) setHook(
	hook func(context.Context, *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error),
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = hook
}

func (s *chunkDocWorkerServer) lastRequest() *internalv1.ChunkDocumentRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.request
}

func (s *chunkDocWorkerServer) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// startChunkWorkerServer starts a loopback-only fake WorkerService gRPC server.
// No external network is used.
func startChunkWorkerServer(t *testing.T) (*chunkDocWorkerServer, *workerclient.Client) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	fake := &chunkDocWorkerServer{}
	server := grpc.NewServer()
	internalv1.RegisterWorkerServiceServer(server, fake)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
		<-done
	})

	client, err := workerclient.New(workerclient.Config{Addr: listener.Addr().String()})
	if err != nil {
		t.Fatalf("workerclient.New: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("workerclient close: %v", err)
		}
	})
	return fake, client
}

func TestContentChunkWorkerMapsRequestAndResponse(t *testing.T) {
	fake, client := startChunkWorkerServer(t)
	epubTitle := "Chapter One"
	lineStart := uint32(3)
	lineEnd := uint32(8)
	fake.setResponse(&internalv1.ChunkDocumentResponse{
		Chunks: []*internalv1.DocumentChunk{
			{
				Index:       2,
				Text:        "first chunk",
				CharCount:   11,
				ByteCount:   11,
				HeadingPath: []string{"Book", "Chapter One"},
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_EpubChapter{
						EpubChapter: &internalv1.EpubChapterLocation{
							Index: 4,
							Title: &epubTitle,
						},
					},
				},
				LineStart: &lineStart,
				LineEnd:   &lineEnd,
			},
			{
				Index: 3,
				Text:  "second chunk",
			},
		},
	}, nil)

	worker := wiring.NewContentChunkWorker(client)
	content := []byte("hello chunk")
	chunks, err := worker.ChunkContentInWorker(context.Background(), "report.pdf", content)
	requireNoError(t, err)
	if len(chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2", len(chunks))
	}

	want := []core.DocumentChunk{
		{
			Metadata: map[string]any{
				"index":       uint32(2),
				"charCount":   uint64(11),
				"byteCount":   uint64(11),
				"headingPath": []string{"Book", "Chapter One"},
				"location": map[string]any{
					"type":  "epubChapter",
					"index": uint32(4),
					"title": "Chapter One",
				},
				"lineStart": uint32(3),
				"lineEnd":   uint32(8),
			},
			PageContent: "first chunk",
		},
		{
			Metadata: map[string]any{
				"index":     uint32(3),
				"charCount": uint64(0),
				"byteCount": uint64(0),
			},
			PageContent: "second chunk",
		},
	}
	if !reflect.DeepEqual(chunks, want) {
		t.Fatalf("chunks = %#v, want %#v", chunks, want)
	}

	request := fake.lastRequest()
	if request == nil {
		t.Fatal("fake worker received no request")
	}
	if request.GetFilename() != "report.pdf" || string(request.GetContent()) != "hello chunk" {
		t.Fatalf("request = %+v, want filename/content", request)
	}
	if request.Format != nil || request.ParseOptions != nil ||
		request.ChunkOptions != nil || request.RequestOptions != nil {
		t.Fatalf("request set optional fields unexpectedly: %+v", request)
	}

	// An empty chunk list still returns a non-nil empty slice.
	fake.setResponse(&internalv1.ChunkDocumentResponse{}, nil)
	empty, err := worker.ChunkContentInWorker(context.Background(), "empty.pdf", []byte{1})
	requireNoError(t, err)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty chunks = %#v, want non-nil empty slice", empty)
	}
}

func TestContentChunkWorkerLocationVariants(t *testing.T) {
	row := uint32(7)
	fake, client := startChunkWorkerServer(t)
	fake.setResponse(&internalv1.ChunkDocumentResponse{
		Chunks: []*internalv1.DocumentChunk{
			{
				Index: 0,
				Text:  "pdf",
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_PdfPage{
						PdfPage: &internalv1.PdfPageLocation{Page: 5},
					},
				},
			},
			{
				Index: 1,
				Text:  "xlsx",
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_XlsxSheet{
						XlsxSheet: &internalv1.XlsxSheetLocation{Name: "Pricing", Row: &row},
					},
				},
			},
			{
				Index: 2,
				Text:  "pptx",
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_PptxSlide{
						PptxSlide: &internalv1.PptxSlideLocation{Slide: 9},
					},
				},
			},
		},
	}, nil)

	chunks, err := wiring.NewContentChunkWorker(client).
		ChunkContentInWorker(context.Background(), "slides.pptx", []byte{1})
	requireNoError(t, err)
	if len(chunks) != 3 {
		t.Fatalf("len(chunks) = %d, want 3", len(chunks))
	}
	if got := chunks[0].Metadata["location"]; !reflect.DeepEqual(got, map[string]any{
		"type": "pdfPage", "page": uint32(5),
	}) {
		t.Fatalf("pdf location = %#v", got)
	}
	if got := chunks[1].Metadata["location"]; !reflect.DeepEqual(got, map[string]any{
		"type": "xlsxSheet", "name": "Pricing", "row": row,
	}) {
		t.Fatalf("xlsx location = %#v", got)
	}
	if got := chunks[2].Metadata["location"]; !reflect.DeepEqual(got, map[string]any{
		"type": "pptxSlide", "slide": uint32(9),
	}) {
		t.Fatalf("pptx location = %#v", got)
	}
}

func TestContentChunkWorkerErrorAndContextSemantics(t *testing.T) {
	fake, client := startChunkWorkerServer(t)
	worker := wiring.NewContentChunkWorker(client)

	t.Run("typed grpc error is preserved", func(t *testing.T) {
		fake.setHook(func(context.Context, *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error) {
			return nil, status.Error(codes.Unavailable, "worker down")
		})
		_, err := worker.ChunkContentInWorker(context.Background(), "x.pdf", []byte{1})
		if err == nil {
			t.Fatal("expected error")
		}
		var wcErr *workerclient.Error
		if !errors.As(err, &wcErr) {
			t.Fatalf("error = %T, want *workerclient.Error", err)
		}
		if wcErr.Op != "ChunkDocument" || wcErr.Code != codes.Unavailable ||
			wcErr.Message != "worker down" {
			t.Fatalf("workerclient error = %+v", wcErr)
		}
		if !errors.Is(err, workerclient.ErrUnavailable) {
			t.Fatalf("errors.Is(ErrUnavailable) = false: %v", err)
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("transport error unexpectedly matched context error: %v", err)
		}
	})

	t.Run("pre-canceled context skips rpc", func(t *testing.T) {
		before := fake.callCount()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := worker.ChunkContentInWorker(ctx, "x.pdf", []byte{1})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if fake.callCount() != before {
			t.Fatalf("worker called after canceled context: %d -> %d", before, fake.callCount())
		}
	})

	t.Run("canceled in flight returns context error", func(t *testing.T) {
		started := make(chan struct{})
		fake.setHook(func(ctx context.Context, _ *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error) {
			close(started)
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		})
		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, err := worker.ChunkContentInWorker(ctx, "x.pdf", []byte{1})
			errCh <- err
		}()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("worker rpc did not start")
		}
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("worker call did not return after cancel")
		}
	})

	t.Run("caller deadline returns deadline exceeded", func(t *testing.T) {
		fake.setHook(func(ctx context.Context, _ *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error) {
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := worker.ChunkContentInWorker(ctx, "x.pdf", []byte{1})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want context.DeadlineExceeded", err)
		}
	})

	t.Run("nil context is treated as background", func(t *testing.T) {
		fake.setHook(nil)
		fake.setResponse(&internalv1.ChunkDocumentResponse{}, nil)
		_, err := worker.ChunkContentInWorker(nil, "lifecycle.md", []byte("content"))
		requireNoError(t, err)
	})

	t.Run("nil client keeps closed typed error", func(t *testing.T) {
		_, err := wiring.NewContentChunkWorker(nil).
			ChunkContentInWorker(context.Background(), "x.pdf", []byte{1})
		if !errors.Is(err, workerclient.ErrClosed) {
			t.Fatalf("error = %v, want ErrClosed", err)
		}
		var wcErr *workerclient.Error
		if !errors.As(err, &wcErr) {
			t.Fatalf("error = %T, want *workerclient.Error", err)
		}
	})

	t.Run("nil receiver keeps closed sentinel", func(t *testing.T) {
		var nilWorker *wiring.ContentChunkWorker
		_, err := nilWorker.ChunkContentInWorker(context.Background(), "x.pdf", []byte{1})
		if !errors.Is(err, workerclient.ErrClosed) {
			t.Fatalf("error = %v, want ErrClosed", err)
		}
	})
}

func TestChunkServiceFactoryChunkContentWithFakeWorker(t *testing.T) {
	fake, client := startChunkWorkerServer(t)
	fake.setResponse(&internalv1.ChunkDocumentResponse{
		Chunks: []*internalv1.DocumentChunk{{
			Index: 0,
			Text:  "factory chunk",
		}},
	}, nil)

	service := wiring.NewChunkService(
		nil,
		app.Actor{UserID: "alice", WorkspaceID: "ws_1"},
		"",
		client,
		nil,
	)
	result, err := service.ChunkContent(context.Background(), app.ChunkContentParams{
		Content:  []byte("hello"),
		Filename: "doc.md",
		FileType: "text/markdown",
	})
	requireNoError(t, err)
	if len(result.Chunks) != 1 {
		t.Fatalf("result chunks = %#v", result.Chunks)
	}
	chunk := result.Chunks[0]
	if chunk.ID != "" || chunk.Index != 0 || chunk.Text != "factory chunk" ||
		chunk.Type != core.ChunkItemTypeDocumentChunk {
		t.Fatalf("mapped chunk = %#v", chunk)
	}
	if chunk.Metadata["index"] != uint32(0) {
		t.Fatalf("mapped chunk metadata = %#v", chunk.Metadata)
	}
	if req := fake.lastRequest(); req == nil || req.GetFilename() != "doc.md" ||
		string(req.GetContent()) != "hello" {
		t.Fatalf("worker request = %#v", req)
	}
}
