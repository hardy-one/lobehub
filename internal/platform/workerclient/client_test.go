package workerclient

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestRoundTripAllRPCsPreservesFields(t *testing.T) {
	fake, addr := startTestServer(t)
	client := newTestClient(t, addr, nil)

	parseReq := &internalv1.ParseDocumentRequest{
		Content:  []byte("hello parse"),
		Format:   ptrDocFormat(internalv1.DocumentFormat_DOCUMENT_FORMAT_DOCX),
		Filename: "report.docx",
		ParseOptions: &internalv1.DocumentParseOptions{
			MaxBytes: ptrUint64(1024),
			ZipLimits: &internalv1.ZipLimits{
				MaxEntries:    ptrUint64(10),
				MaxEntryBytes: ptrUint64(20),
				MaxTotalBytes: ptrUint64(30),
			},
		},
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(1500)},
	}
	if resp, err := client.ParseDocument(context.Background(), parseReq); err != nil {
		t.Fatalf("ParseDocument: %v", err)
	} else if !proto.Equal(resp, wantParseDocumentResponse()) {
		t.Fatalf("ParseDocument response = %v, want %v", resp, wantParseDocumentResponse())
	}
	if got, ok := fake.requestFor(opParseDocument).(*internalv1.ParseDocumentRequest); !ok || !proto.Equal(got, parseReq) {
		t.Fatalf("ParseDocument request = %v, want %v", got, parseReq)
	}

	chunkReq := &internalv1.ChunkDocumentRequest{
		Content:  []byte("hello chunk"),
		Format:   ptrDocFormat(internalv1.DocumentFormat_DOCUMENT_FORMAT_HTML),
		Filename: "page.html",
		ParseOptions: &internalv1.DocumentParseOptions{
			MaxBytes: ptrUint64(2048),
		},
		ChunkOptions: &internalv1.ChunkOptions{
			MaxChars:     ptrUint32(800),
			OverlapChars: ptrUint32(100),
			MinChars:     ptrUint32(10),
		},
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(2000)},
	}
	if resp, err := client.ChunkDocument(context.Background(), chunkReq); err != nil {
		t.Fatalf("ChunkDocument: %v", err)
	} else if !proto.Equal(resp, wantChunkDocumentResponse()) {
		t.Fatalf("ChunkDocument response = %v", resp)
	}
	if got, ok := fake.requestFor(opChunkDocument).(*internalv1.ChunkDocumentRequest); !ok || !proto.Equal(got, chunkReq) {
		t.Fatalf("ChunkDocument request = %v", got)
	}

	countReq := &internalv1.CountTokensRequest{
		Model:          "openai/gpt-4o",
		Texts:          []string{"alpha", "beta"},
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(3000)},
	}
	if resp, err := client.CountTokens(context.Background(), countReq); err != nil {
		t.Fatalf("CountTokens: %v", err)
	} else if !proto.Equal(resp, wantCountTokensResponse()) {
		t.Fatalf("CountTokens response = %v", resp)
	}
	if got, ok := fake.requestFor(opCountTokens).(*internalv1.CountTokensRequest); !ok || !proto.Equal(got, countReq) {
		t.Fatalf("CountTokens request = %v", got)
	}

	probeImageReq := &internalv1.ProbeImageRequest{
		Content:        []byte("image-bytes"),
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(4000)},
	}
	if resp, err := client.ProbeImage(context.Background(), probeImageReq); err != nil {
		t.Fatalf("ProbeImage: %v", err)
	} else if !proto.Equal(resp, wantProbeImageResponse()) {
		t.Fatalf("ProbeImage response = %v", resp)
	}
	if got, ok := fake.requestFor(opProbeImage).(*internalv1.ProbeImageRequest); !ok || !proto.Equal(got, probeImageReq) {
		t.Fatalf("ProbeImage request = %v", got)
	}

	resizeReq := &internalv1.ResizeImageRequest{
		Content:        []byte("resize-me"),
		MaxWidth:       320,
		MaxHeight:      240,
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(5000)},
	}
	if resp, err := client.ResizeImage(context.Background(), resizeReq); err != nil {
		t.Fatalf("ResizeImage: %v", err)
	} else if !proto.Equal(resp, wantResizeImageResponse()) {
		t.Fatalf("ResizeImage response = %v", resp)
	}
	if got, ok := fake.requestFor(opResizeImage).(*internalv1.ResizeImageRequest); !ok || !proto.Equal(got, resizeReq) {
		t.Fatalf("ResizeImage request = %v", got)
	}

	thumbReq := &internalv1.ThumbnailImageRequest{
		Content:        []byte("thumbnail-me"),
		MaxEdge:        200,
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(6000)},
	}
	if resp, err := client.ThumbnailImage(context.Background(), thumbReq); err != nil {
		t.Fatalf("ThumbnailImage: %v", err)
	} else if !proto.Equal(resp, wantThumbnailImageResponse()) {
		t.Fatalf("ThumbnailImage response = %v", resp)
	}
	if got, ok := fake.requestFor(opThumbnailImage).(*internalv1.ThumbnailImageRequest); !ok || !proto.Equal(got, thumbReq) {
		t.Fatalf("ThumbnailImage request = %v", got)
	}

	convertReq := &internalv1.ConvertImageRequest{
		Content:        []byte("convert-me"),
		TargetFormat:   internalv1.ImageFormat_IMAGE_FORMAT_WEBP,
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(7000)},
	}
	if resp, err := client.ConvertImage(context.Background(), convertReq); err != nil {
		t.Fatalf("ConvertImage: %v", err)
	} else if !proto.Equal(resp, wantConvertImageResponse()) {
		t.Fatalf("ConvertImage response = %v", resp)
	}
	if got, ok := fake.requestFor(opConvertImage).(*internalv1.ConvertImageRequest); !ok || !proto.Equal(got, convertReq) {
		t.Fatalf("ConvertImage request = %v", got)
	}

	blurHashReq := &internalv1.BlurHashImageRequest{
		Content:        []byte("blurhash-me"),
		ComponentsX:    ptrUint32(5),
		ComponentsY:    ptrUint32(4),
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(8000)},
	}
	if resp, err := client.BlurHashImage(context.Background(), blurHashReq); err != nil {
		t.Fatalf("BlurHashImage: %v", err)
	} else if !proto.Equal(resp, wantBlurHashImageResponse()) {
		t.Fatalf("BlurHashImage response = %v", resp)
	}
	if got, ok := fake.requestFor(opBlurHashImage).(*internalv1.BlurHashImageRequest); !ok || !proto.Equal(got, blurHashReq) {
		t.Fatalf("BlurHashImage request = %v", got)
	}

	probeMediaReq := &internalv1.ProbeMediaRequest{
		Content:        []byte("media-bytes"),
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(9000)},
	}
	if resp, err := client.ProbeMedia(context.Background(), probeMediaReq); err != nil {
		t.Fatalf("ProbeMedia: %v", err)
	} else if !proto.Equal(resp, wantProbeMediaResponse()) {
		t.Fatalf("ProbeMedia response = %v", resp)
	}
	if got, ok := fake.requestFor(opProbeMedia).(*internalv1.ProbeMediaRequest); !ok || !proto.Equal(got, probeMediaReq) {
		t.Fatalf("ProbeMedia request = %v", got)
	}

	extractReq := &internalv1.ExtractFramesRequest{
		Content: []byte("frames-bytes"),
		Selection: &internalv1.ExtractFramesRequest_Timestamps{
			Timestamps: &internalv1.FrameTimestamps{TimestampsMs: []uint64{100, 200}},
		},
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(10000)},
	}
	if resp, err := client.ExtractFrames(context.Background(), extractReq); err != nil {
		t.Fatalf("ExtractFrames: %v", err)
	} else if !proto.Equal(resp, wantExtractFramesResponse()) {
		t.Fatalf("ExtractFrames response = %v", resp)
	}
	if got, ok := fake.requestFor(opExtractFrames).(*internalv1.ExtractFramesRequest); !ok || !proto.Equal(got, extractReq) {
		t.Fatalf("ExtractFrames request = %v", got)
	}

	transcodeReq := &internalv1.TranscodeMediaRequest{
		Content:        []byte("transcode-me"),
		Container:      internalv1.ContainerFormat_CONTAINER_FORMAT_WEBM,
		VideoCodec:     ptrString("vp9"),
		AudioCodec:     ptrString("opus"),
		MaxWidth:       ptrUint32(1280),
		VideoBitrate:   ptrString("1M"),
		AudioBitrate:   ptrString("128k"),
		RequestOptions: &internalv1.RequestOptions{TimeoutMs: ptrUint64(11000)},
	}
	if resp, err := client.TranscodeMedia(context.Background(), transcodeReq); err != nil {
		t.Fatalf("TranscodeMedia: %v", err)
	} else if !proto.Equal(resp, wantTranscodeMediaResponse()) {
		t.Fatalf("TranscodeMedia response = %v", resp)
	}
	if got, ok := fake.requestFor(opTranscodeMedia).(*internalv1.TranscodeMediaRequest); !ok || !proto.Equal(got, transcodeReq) {
		t.Fatalf("TranscodeMedia request = %v", got)
	}
}

func delayOrCancel(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	}
}

func TestDefaultTimeoutTriggers(t *testing.T) {
	fake, addr := startTestServer(t)
	fake.setHook(func(ctx context.Context, method string, _ proto.Message) error {
		if method == opCountTokens {
			return delayOrCancel(ctx, 500*time.Millisecond)
		}
		return nil
	})
	client := newTestClient(t, addr, func(cfg *Config) {
		cfg.DefaultTimeout = 40 * time.Millisecond
	})

	start := time.Now()
	_, err := client.CountTokens(context.Background(), &internalv1.CountTokensRequest{Model: "gpt-4o", Texts: []string{"hi"}})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("CountTokens succeeded, want deadline exceeded")
	}
	var wcErr *Error
	if !errors.As(err, &wcErr) {
		t.Fatalf("error = %T, want *Error", err)
	}
	if wcErr.Op != opCountTokens || wcErr.Code != codes.DeadlineExceeded {
		t.Fatalf("error = %+v, want op %s code DeadlineExceeded", wcErr, opCountTokens)
	}
	if !errors.Is(err, ErrDeadlineExceeded) {
		t.Fatalf("errors.Is(err, ErrDeadlineExceeded) = false: %v", err)
	}
	if !Retryable(err) || !wcErr.Retryable() {
		t.Fatalf("DeadlineExceeded should be retryable: %+v", wcErr)
	}
	if elapsed > time.Second {
		t.Fatalf("default timeout took %s, want ~40ms", elapsed)
	}
}

func TestCallerDeadlineOverridesDefaultTimeout(t *testing.T) {
	t.Run("caller deadline shorter than default", func(t *testing.T) {
		fake, addr := startTestServer(t)
		fake.setHook(func(ctx context.Context, method string, _ proto.Message) error {
			return delayOrCancel(ctx, 300*time.Millisecond)
		})
		client := newTestClient(t, addr, func(cfg *Config) {
			cfg.DefaultTimeout = 5 * time.Second
		})
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := client.CountTokens(ctx, &internalv1.CountTokensRequest{Model: "gpt-4o"})
		if Code(err) != codes.DeadlineExceeded {
			t.Fatalf("Code(err) = %s, want DeadlineExceeded (err=%v)", Code(err), err)
		}
		if time.Since(start) > time.Second {
			t.Fatalf("call took %s, want ~40ms", time.Since(start))
		}
	})

	t.Run("caller deadline longer than default", func(t *testing.T) {
		fake, addr := startTestServer(t)
		fake.setHook(func(ctx context.Context, method string, _ proto.Message) error {
			return delayOrCancel(ctx, 100*time.Millisecond)
		})
		client := newTestClient(t, addr, func(cfg *Config) {
			cfg.DefaultTimeout = 25 * time.Millisecond
		})
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, err := client.CountTokens(ctx, &internalv1.CountTokensRequest{Model: "gpt-4o"}); err != nil {
			t.Fatalf("CountTokens with caller deadline: %v", err)
		}
	})
}

func TestPerCallTimeoutOption(t *testing.T) {
	fake, addr := startTestServer(t)
	fake.setHook(func(ctx context.Context, method string, _ proto.Message) error {
		return delayOrCancel(ctx, 300*time.Millisecond)
	})
	client := newTestClient(t, addr, func(cfg *Config) {
		cfg.DefaultTimeout = 5 * time.Second
	})

	start := time.Now()
	_, err := client.CountTokens(context.Background(), &internalv1.CountTokensRequest{Model: "gpt-4o"}, WithTimeout(40*time.Millisecond))
	if Code(err) != codes.DeadlineExceeded {
		t.Fatalf("Code(err) = %s, want DeadlineExceeded (err=%v)", Code(err), err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("per-call timeout took %s, want ~40ms", time.Since(start))
	}

	beforeCalls := fake.callCount(opCountTokens)
	for _, timeout := range []time.Duration{0, -time.Millisecond} {
		_, err := client.CountTokens(context.Background(), &internalv1.CountTokensRequest{Model: "gpt-4o"}, WithTimeout(timeout))
		if Code(err) != codes.InvalidArgument || !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("WithTimeout(%s) error = %v, want InvalidArgument", timeout, err)
		}
	}
	if got := fake.callCount(opCountTokens); got != beforeCalls {
		t.Fatalf("invalid timeout reached server: calls = %d, want %d", got, beforeCalls)
	}

	// A caller deadline still wins over a per-call timeout option.
	fake.setHook(func(ctx context.Context, method string, _ proto.Message) error {
		return delayOrCancel(ctx, 80*time.Millisecond)
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := client.CountTokens(ctx, &internalv1.CountTokensRequest{Model: "gpt-4o"}, WithTimeout(20*time.Millisecond)); err != nil {
		t.Fatalf("caller deadline should override WithTimeout: %v", err)
	}
}

func TestContextCancellationPropagates(t *testing.T) {
	fake, addr := startTestServer(t)
	started := make(chan struct{})
	observed := make(chan struct{}, 1)
	fake.setHook(func(ctx context.Context, method string, _ proto.Message) error {
		if method != opProbeMedia {
			return nil
		}
		close(started)
		<-ctx.Done()
		select {
		case observed <- struct{}{}:
		default:
		}
		return status.FromContextError(ctx.Err()).Err()
	})
	client := newTestClient(t, addr, func(cfg *Config) {
		cfg.DefaultTimeout = 5 * time.Second
	})

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := client.ProbeMedia(ctx, &internalv1.ProbeMediaRequest{Content: []byte("media")})
		errCh <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("server handler did not start")
	}
	cancel()

	var err error
	select {
	case err = <-errCh:
	case <-time.After(2 * time.Second):
		t.Fatal("client call did not return after cancel")
	}
	if Code(err) != codes.Canceled || !errors.Is(err, ErrCanceled) {
		t.Fatalf("cancel error = %v (code=%s), want Canceled", err, Code(err))
	}
	if Retryable(err) {
		t.Fatalf("Canceled error must not be retryable: %v", err)
	}
	select {
	case <-observed:
	case <-time.After(2 * time.Second):
		t.Fatal("server handler did not observe cancellation")
	}
}

func TestMetadataAndTracePropagation(t *testing.T) {
	fake, addr := startTestServer(t)
	client := newTestClient(t, addr, nil)

	t.Run("caller metadata appends and no span writes no traceparent", func(t *testing.T) {
		ctx := metadata.AppendToOutgoingContext(context.Background(), "x-existing", "base")
		req := &internalv1.CountTokensRequest{Model: "gpt-4o", Texts: []string{"hi"}}
		if _, err := client.CountTokens(
			ctx,
			req,
			WithMetadata(metadata.Pairs("x-call", "a", "x-call", "b")),
		); err != nil {
			t.Fatalf("CountTokens: %v", err)
		}
		md := fake.incomingFor(opCountTokens)
		if got := md.Get("x-existing"); len(got) != 1 || got[0] != "base" {
			t.Fatalf("x-existing = %v, want [base]", got)
		}
		if got := md.Get("x-call"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Fatalf("x-call = %v, want [a b]", got)
		}
		if got := md.Get("traceparent"); len(got) != 0 {
			t.Fatalf("unexpected traceparent without span: %v", got)
		}
		if got := md.Get("tracestate"); len(got) != 0 {
			t.Fatalf("unexpected tracestate without span: %v", got)
		}
	})

	t.Run("valid SDK span propagates W3C traceparent", func(t *testing.T) {
		tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()))
		defer func() {
			if err := tp.Shutdown(context.Background()); err != nil {
				t.Errorf("tracer provider shutdown: %v", err)
			}
		}()
		ctx, span := tp.Tracer("workerclient-test").Start(context.Background(), "call-worker")
		spanCtx := span.SpanContext()
		if _, err := client.CountTokens(ctx, &internalv1.CountTokensRequest{Model: "gpt-4o"}); err != nil {
			span.End()
			t.Fatalf("CountTokens: %v", err)
		}
		span.End()

		md := fake.incomingFor(opCountTokens)
		traceparent := md.Get("traceparent")
		if len(traceparent) != 1 {
			t.Fatalf("traceparent = %v, want exactly one value", traceparent)
		}
		pattern := regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)
		if !pattern.MatchString(traceparent[0]) {
			t.Fatalf("traceparent = %q, does not match W3C format", traceparent[0])
		}
		want := fmt.Sprintf("00-%s-%s-01", spanCtx.TraceID(), spanCtx.SpanID())
		if traceparent[0] != want {
			t.Fatalf("traceparent = %q, want %q", traceparent[0], want)
		}
		extracted := trace.SpanContextFromContext(propagation.TraceContext{}.Extract(
			context.Background(),
			propagation.MapCarrier{"traceparent": traceparent[0]},
		))
		if !extracted.IsValid() || extracted.TraceID() != spanCtx.TraceID() || extracted.SpanID() != spanCtx.SpanID() {
			t.Fatalf("extracted span context = %v, want %v", extracted, spanCtx)
		}
	})

	t.Run("tracestate is propagated with traceparent", func(t *testing.T) {
		traceID, err := trace.TraceIDFromHex("0102030405060708090a0b0c0d0e0f10")
		if err != nil {
			t.Fatalf("trace id: %v", err)
		}
		spanID, err := trace.SpanIDFromHex("0102030405060708")
		if err != nil {
			t.Fatalf("span id: %v", err)
		}
		traceState, err := trace.ParseTraceState("rojo=00f067aa0ba902b7")
		if err != nil {
			t.Fatalf("tracestate: %v", err)
		}
		spanCtx := trace.NewSpanContext(trace.SpanContextConfig{
			TraceID:    traceID,
			SpanID:     spanID,
			TraceFlags: trace.FlagsSampled,
			TraceState: traceState,
		})
		ctx := trace.ContextWithSpanContext(context.Background(), spanCtx)
		if _, err := client.CountTokens(ctx, &internalv1.CountTokensRequest{Model: "gpt-4o"}); err != nil {
			t.Fatalf("CountTokens: %v", err)
		}
		md := fake.incomingFor(opCountTokens)
		if got := md.Get("traceparent"); len(got) != 1 || got[0] != "00-0102030405060708090a0b0c0d0e0f10-0102030405060708-01" {
			t.Fatalf("traceparent = %v", got)
		}
		if got := md.Get("tracestate"); len(got) != 1 || got[0] != "rojo=00f067aa0ba902b7" {
			t.Fatalf("tracestate = %v", got)
		}
	})
}

func TestCloseIsIdempotentAndCallsFailAfterClose(t *testing.T) {
	_, addr := startTestServer(t)
	client := newTestClient(t, addr, nil)

	if err := client.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	_, err := client.CountTokens(context.Background(), &internalv1.CountTokensRequest{Model: "gpt-4o"})
	if err == nil {
		t.Fatal("call after Close succeeded")
	}
	var wcErr *Error
	if !errors.As(err, &wcErr) {
		t.Fatalf("error = %T, want *Error", err)
	}
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("errors.Is(err, ErrClosed) = false: %v", err)
	}
	if wcErr.Op != opCountTokens {
		t.Fatalf("Op = %q, want %q", wcErr.Op, opCountTokens)
	}
	if Retryable(err) {
		t.Fatalf("closed-client error must not be retryable: %v", err)
	}

	var nilClient *Client
	if err := nilClient.Close(); err != nil {
		t.Fatalf("nil Close: %v", err)
	}
	if _, err := nilClient.CountTokens(context.Background(), &internalv1.CountTokensRequest{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil client call error = %v, want ErrClosed", err)
	}
}

func TestMaxMessageSizeErrors(t *testing.T) {
	t.Run("oversized request", func(t *testing.T) {
		_, addr := startTestServer(t)
		client := newTestClient(t, addr, func(cfg *Config) {
			cfg.MaxMessageSize = 256
		})
		_, err := client.CountTokens(context.Background(), &internalv1.CountTokensRequest{
			Model: "gpt-4o",
			Texts: []string{strings.Repeat("x", 2048)},
		})
		if err == nil {
			t.Fatal("oversized request succeeded")
		}
		assertResourceExhaustedSizeError(t, err)
		if !strings.Contains(strings.ToLower(err.Error()), "max") {
			t.Fatalf("error does not mention max size: %v", err)
		}
	})

	t.Run("oversized response", func(t *testing.T) {
		fake, addr := startTestServer(t)
		fake.setConvertResponseSize(2048)
		client := newTestClient(t, addr, func(cfg *Config) {
			cfg.MaxMessageSize = 256
		})
		_, err := client.ConvertImage(context.Background(), &internalv1.ConvertImageRequest{
			Content:      []byte("small"),
			TargetFormat: internalv1.ImageFormat_IMAGE_FORMAT_PNG,
		})
		if err == nil {
			t.Fatal("oversized response succeeded")
		}
		assertResourceExhaustedSizeError(t, err)
		if fake.callCount(opConvertImage) != 1 {
			t.Fatalf("server call count = %d, want 1", fake.callCount(opConvertImage))
		}
		if !strings.Contains(strings.ToLower(err.Error()), "max") {
			t.Fatalf("error does not mention max size: %v", err)
		}
	})
}

func assertResourceExhaustedSizeError(t *testing.T, err error) {
	t.Helper()
	var wcErr *Error
	if !errors.As(err, &wcErr) {
		t.Fatalf("error = %T, want *Error", err)
	}
	if wcErr.Code != codes.ResourceExhausted {
		t.Fatalf("Code = %s, want ResourceExhausted (err=%v)", wcErr.Code, err)
	}
	if !errors.Is(err, ErrResourceExhausted) {
		t.Fatalf("errors.Is(err, ErrResourceExhausted) = false: %v", err)
	}
	if Retryable(err) {
		t.Fatalf("ResourceExhausted must not be retryable: %v", err)
	}
}
