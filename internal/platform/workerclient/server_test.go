package workerclient

import (
	"context"
	"net"
	"sync"
	"testing"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
)

func ptrUint32(v uint32) *uint32                                          { return &v }
func ptrUint64(v uint64) *uint64                                          { return &v }
func ptrString(v string) *string                                          { return &v }
func ptrDocFormat(v internalv1.DocumentFormat) *internalv1.DocumentFormat { return &v }

type hookFunc func(ctx context.Context, method string, req proto.Message) error

type testServer struct {
	internalv1.UnimplementedWorkerServiceServer

	mu                  sync.Mutex
	hook                hookFunc
	incoming            map[string]metadata.MD
	requests            map[string]proto.Message
	calls               map[string]int
	convertResponseSize int
}

func newTestServer() *testServer {
	return &testServer{
		incoming: make(map[string]metadata.MD),
		requests: make(map[string]proto.Message),
		calls:    make(map[string]int),
	}
}

func startTestServer(t *testing.T) (*testServer, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := grpc.NewServer()
	fake := newTestServer()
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
	return fake, listener.Addr().String()
}

func newTestClient(t *testing.T, addr string, mutate func(*Config)) *Client {
	t.Helper()
	cfg := Config{Addr: addr}
	if mutate != nil {
		mutate(&cfg)
	}
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return client
}

func (s *testServer) before(ctx context.Context, method string, req proto.Message) error {
	md, _ := metadata.FromIncomingContext(ctx)
	s.mu.Lock()
	s.incoming[method] = md.Copy()
	if req != nil {
		s.requests[method] = proto.Clone(req)
	}
	s.calls[method] = s.calls[method] + 1
	hook := s.hook
	s.mu.Unlock()
	if hook != nil {
		return hook(ctx, method, req)
	}
	return nil
}

func (s *testServer) setHook(hook hookFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = hook
}

func (s *testServer) setConvertResponseSize(size int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convertResponseSize = size
}

func (s *testServer) incomingFor(method string) metadata.MD {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.incoming[method].Copy()
}

func (s *testServer) requestFor(method string) proto.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[method]
}

func (s *testServer) callCount(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[method]
}

func (s *testServer) ParseDocument(ctx context.Context, req *internalv1.ParseDocumentRequest) (*internalv1.ParseDocumentResponse, error) {
	if err := s.before(ctx, opParseDocument, req); err != nil {
		return nil, err
	}
	return wantParseDocumentResponse(), nil
}

func (s *testServer) ChunkDocument(ctx context.Context, req *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error) {
	if err := s.before(ctx, opChunkDocument, req); err != nil {
		return nil, err
	}
	return wantChunkDocumentResponse(), nil
}

func (s *testServer) CountTokens(ctx context.Context, req *internalv1.CountTokensRequest) (*internalv1.CountTokensResponse, error) {
	if err := s.before(ctx, opCountTokens, req); err != nil {
		return nil, err
	}
	return wantCountTokensResponse(), nil
}

func (s *testServer) ProbeImage(ctx context.Context, req *internalv1.ProbeImageRequest) (*internalv1.ProbeImageResponse, error) {
	if err := s.before(ctx, opProbeImage, req); err != nil {
		return nil, err
	}
	return wantProbeImageResponse(), nil
}

func (s *testServer) ResizeImage(ctx context.Context, req *internalv1.ResizeImageRequest) (*internalv1.ResizeImageResponse, error) {
	if err := s.before(ctx, opResizeImage, req); err != nil {
		return nil, err
	}
	return wantResizeImageResponse(), nil
}

func (s *testServer) ThumbnailImage(ctx context.Context, req *internalv1.ThumbnailImageRequest) (*internalv1.ThumbnailImageResponse, error) {
	if err := s.before(ctx, opThumbnailImage, req); err != nil {
		return nil, err
	}
	return wantThumbnailImageResponse(), nil
}

func (s *testServer) ConvertImage(ctx context.Context, req *internalv1.ConvertImageRequest) (*internalv1.ConvertImageResponse, error) {
	if err := s.before(ctx, opConvertImage, req); err != nil {
		return nil, err
	}
	response := wantConvertImageResponse()
	s.mu.Lock()
	size := s.convertResponseSize
	s.mu.Unlock()
	if size > 0 {
		response.Content = make([]byte, size)
		for i := range response.Content {
			response.Content[i] = byte('c')
		}
	}
	return response, nil
}

func (s *testServer) BlurHashImage(ctx context.Context, req *internalv1.BlurHashImageRequest) (*internalv1.BlurHashImageResponse, error) {
	if err := s.before(ctx, opBlurHashImage, req); err != nil {
		return nil, err
	}
	return wantBlurHashImageResponse(), nil
}

func (s *testServer) ProbeMedia(ctx context.Context, req *internalv1.ProbeMediaRequest) (*internalv1.ProbeMediaResponse, error) {
	if err := s.before(ctx, opProbeMedia, req); err != nil {
		return nil, err
	}
	return wantProbeMediaResponse(), nil
}

func (s *testServer) ExtractFrames(ctx context.Context, req *internalv1.ExtractFramesRequest) (*internalv1.ExtractFramesResponse, error) {
	if err := s.before(ctx, opExtractFrames, req); err != nil {
		return nil, err
	}
	return wantExtractFramesResponse(), nil
}

func (s *testServer) TranscodeMedia(ctx context.Context, req *internalv1.TranscodeMediaRequest) (*internalv1.TranscodeMediaResponse, error) {
	if err := s.before(ctx, opTranscodeMedia, req); err != nil {
		return nil, err
	}
	return wantTranscodeMediaResponse(), nil
}

func wantParseDocumentResponse() *internalv1.ParseDocumentResponse {
	return &internalv1.ParseDocumentResponse{
		Document: &internalv1.Document{
			Format: internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
			Blocks: []*internalv1.DocumentBlock{
				{
					Text:        "parsed text",
					HeadingPath: []string{"Chapter 1", "Section 1.1"},
					Location: &internalv1.DocumentLocation{
						Kind: &internalv1.DocumentLocation_PdfPage{PdfPage: &internalv1.PdfPageLocation{Page: 7}},
					},
					StartLine: ptrUint32(12),
				},
			},
			Metadata: &internalv1.DocumentMetadata{
				Format:     internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
				BlockCount: 1,
				CharCount:  11,
				ByteCount:  12,
			},
		},
	}
}

func wantChunkDocumentResponse() *internalv1.ChunkDocumentResponse {
	return &internalv1.ChunkDocumentResponse{
		Chunks: []*internalv1.DocumentChunk{
			{
				Index:       0,
				Text:        "chunk text",
				CharCount:   10,
				ByteCount:   11,
				HeadingPath: []string{"Chapter 2"},
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_EpubChapter{
						EpubChapter: &internalv1.EpubChapterLocation{Index: 3, Title: ptrString("Title")},
					},
				},
				LineStart: ptrUint32(1),
				LineEnd:   ptrUint32(9),
			},
		},
		Metadata: &internalv1.ChunkMetadata{
			Format:         internalv1.DocumentFormat_DOCUMENT_FORMAT_EPUB,
			ChunkCount:     1,
			TotalCharCount: 10,
			TotalByteCount: 11,
		},
	}
}

func wantCountTokensResponse() *internalv1.CountTokensResponse {
	return &internalv1.CountTokensResponse{
		Items: []*internalv1.TokenCount{
			{
				Tokens:           42,
				BaseTokens:       40,
				Encoding:         internalv1.TokenEncoding_TOKEN_ENCODING_O200K_BASE,
				Accuracy:         internalv1.TokenAccuracy_TOKEN_ACCURACY_EXACT,
				CalibrationRatio: 1.05,
			},
		},
		TotalTokens:     42,
		TotalBaseTokens: 40,
	}
}

func wantProbeImageResponse() *internalv1.ProbeImageResponse {
	return &internalv1.ProbeImageResponse{
		Width:    640,
		Height:   480,
		Format:   internalv1.ImageFormat_IMAGE_FORMAT_WEBP,
		MimeType: "image/webp",
		ByteSize: 2048,
	}
}

func wantResizeImageResponse() *internalv1.ResizeImageResponse {
	return &internalv1.ResizeImageResponse{
		Content:  []byte("resized-image-bytes"),
		Width:    320,
		Height:   240,
		Format:   internalv1.ImageFormat_IMAGE_FORMAT_JPEG,
		MimeType: "image/jpeg",
	}
}

func wantThumbnailImageResponse() *internalv1.ThumbnailImageResponse {
	return &internalv1.ThumbnailImageResponse{
		Content:  []byte("thumbnail-bytes"),
		Width:    160,
		Height:   120,
		Format:   internalv1.ImageFormat_IMAGE_FORMAT_PNG,
		MimeType: "image/png",
	}
}

func wantConvertImageResponse() *internalv1.ConvertImageResponse {
	return &internalv1.ConvertImageResponse{
		Content:  []byte("converted-image-bytes"),
		Width:    100,
		Height:   50,
		Format:   internalv1.ImageFormat_IMAGE_FORMAT_GIF,
		MimeType: "image/gif",
	}
}

func wantBlurHashImageResponse() *internalv1.BlurHashImageResponse {
	return &internalv1.BlurHashImageResponse{
		Blurhash:    "LEHV6nWB2yk8pyo0adR*.7kCMdnj",
		ComponentsX: 4,
		ComponentsY: 3,
	}
}

func wantProbeMediaResponse() *internalv1.ProbeMediaResponse {
	return &internalv1.ProbeMediaResponse{
		DurationMs:      1500,
		DurationSeconds: 1.5,
	}
}

func wantExtractFramesResponse() *internalv1.ExtractFramesResponse {
	return &internalv1.ExtractFramesResponse{
		Frames: []*internalv1.MediaFrame{
			{
				Content:     []byte("frame-png"),
				TimestampMs: 250,
				Width:       320,
				Height:      180,
				MimeType:    "image/png",
			},
		},
	}
}

func wantTranscodeMediaResponse() *internalv1.TranscodeMediaResponse {
	return &internalv1.TranscodeMediaResponse{
		Content:   []byte("transcoded-bytes"),
		Container: internalv1.ContainerFormat_CONTAINER_FORMAT_MP4,
		MimeType:  "video/mp4",
	}
}
