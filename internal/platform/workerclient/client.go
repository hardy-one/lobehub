package workerclient

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const (
	opParseDocument  = "ParseDocument"
	opChunkDocument  = "ChunkDocument"
	opCountTokens    = "CountTokens"
	opProbeImage     = "ProbeImage"
	opResizeImage    = "ResizeImage"
	opThumbnailImage = "ThumbnailImage"
	opConvertImage   = "ConvertImage"
	opBlurHashImage  = "BlurHashImage"
	opProbeMedia     = "ProbeMedia"
	opExtractFrames  = "ExtractFrames"
	opTranscodeMedia = "TranscodeMedia"
	opFtsSyncDrain   = "FtsSyncDrain"
	opFtsSyncStatus  = "FtsSyncStatus"

	opCreateCollabDocument  = "CreateCollabDocument"
	opApplyCollabUpdates    = "ApplyCollabUpdates"
	opCompressCollabUpdates = "CompressCollabUpdates"
)

// Client is a gRPC client for lobe-worker's WorkerService. It is safe for
// concurrent use and must be closed with Close when no longer needed.
type Client struct {
	cfg  Config
	conn *grpc.ClientConn
	rpc  internalv1.WorkerServiceClient

	closeMu sync.Mutex
	closed  atomic.Bool
}

// New creates a WorkerService client from cfg. It validates cfg and builds the
// underlying grpc.ClientConn with grpc.NewClient (lazy; no network I/O happens
// until the first call). Invalid configuration (empty address, negative
// timeouts/size, conflicting TLS settings, unreadable CA file) returns an error.
func New(cfg Config) (*Client, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	creds, err := cfg.transportCredentials()
	if err != nil {
		return nil, err
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithConnectParams(grpc.ConnectParams{MinConnectTimeout: cfg.DialTimeout}),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallSendMsgSize(cfg.MaxMessageSize),
			grpc.MaxCallRecvMsgSize(cfg.MaxMessageSize),
		),
	}
	conn, err := grpc.NewClient(cfg.Addr, opts...)
	if err != nil {
		return nil, mapError("New", err)
	}
	return &Client{
		cfg:  cfg,
		conn: conn,
		rpc:  internalv1.NewWorkerServiceClient(conn),
	}, nil
}

// Close closes the underlying client connection. It is idempotent and safe to
// call concurrently; calls made after Close return an error matching ErrClosed.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed.Load() {
		return nil
	}
	c.closed.Store(true)
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// Config returns the normalized configuration used by the client.
func (c *Client) Config() Config {
	if c == nil {
		return Config{}
	}
	return c.cfg
}

// CallOption customizes one WorkerService call.
type CallOption func(*callConfig)

type callConfig struct {
	timeout    time.Duration
	timeoutSet bool
	metadata   metadata.MD
}

// WithTimeout overrides Config.DefaultTimeout for calls whose context has no
// deadline. A caller context deadline always takes precedence. Non-positive
// values make the call fail with an InvalidArgument *Error without sending it.
func WithTimeout(timeout time.Duration) CallOption {
	return func(c *callConfig) {
		c.timeout = timeout
		c.timeoutSet = true
	}
}

// WithMetadata appends outgoing gRPC metadata to the call. Keys must be valid
// gRPC metadata keys; multiple values are preserved.
func WithMetadata(md metadata.MD) CallOption {
	copied := md.Copy()
	return func(c *callConfig) {
		if len(copied) == 0 {
			return
		}
		if len(c.metadata) == 0 {
			c.metadata = copied.Copy()
			return
		}
		c.metadata = metadata.Join(c.metadata, copied.Copy())
	}
}

func (c *Client) prepareCall(ctx context.Context, op string, opts []CallOption) (context.Context, context.CancelFunc, error) {
	if c == nil || c.closed.Load() || c.conn == nil || c.rpc == nil {
		return ctx, nil, closedError(op)
	}
	if ctx == nil {
		return ctx, nil, invalidArgumentError(op, "context must not be nil")
	}

	var cfg callConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	timeout := c.cfg.DefaultTimeout
	if cfg.timeoutSet {
		if cfg.timeout <= 0 {
			return ctx, nil, invalidArgumentError(op, "call timeout must be positive")
		}
		timeout = cfg.timeout
	}

	ctx = withOutgoingMetadata(ctx, cfg.metadata)

	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	return ctx, cancel, nil
}

// withOutgoingMetadata preserves existing outgoing metadata, replaces stale
// W3C trace keys with the current valid span context when present, and appends
// per-call metadata.
func withOutgoingMetadata(ctx context.Context, extra metadata.MD) context.Context {
	existing, _ := metadata.FromOutgoingContext(ctx)
	md := existing.Copy()
	if md == nil {
		md = metadata.MD{}
	}

	if spanContext := trace.SpanContextFromContext(ctx); spanContext.IsValid() {
		delete(md, "traceparent")
		delete(md, "tracestate")
		carrier := propagation.MapCarrier{}
		propagation.TraceContext{}.Inject(ctx, carrier)
		for key, value := range carrier {
			md[key] = []string{value}
		}
	}

	for key, values := range extra {
		md.Append(key, values...)
	}
	if len(md) == 0 {
		return ctx
	}
	return metadata.NewOutgoingContext(ctx, md)
}

func invoke[R any](
	c *Client,
	ctx context.Context,
	op string,
	opts []CallOption,
	fn func(context.Context) (R, error),
) (R, error) {
	var zero R
	prepared, cancel, err := c.prepareCall(ctx, op, opts)
	if err != nil {
		return zero, err
	}
	if cancel != nil {
		defer cancel()
	}
	resp, err := fn(prepared)
	if err != nil {
		return zero, mapError(op, err)
	}
	return resp, nil
}

// ParseDocument parses one document into ordered, structure-aware blocks.
func (c *Client) ParseDocument(ctx context.Context, req *internalv1.ParseDocumentRequest, opts ...CallOption) (*internalv1.ParseDocumentResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opParseDocument, "request must not be nil")
	}
	return invoke(c, ctx, opParseDocument, opts, func(callCtx context.Context) (*internalv1.ParseDocumentResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opParseDocument)
		}
		return c.rpc.ParseDocument(callCtx, req)
	})
}

// ChunkDocument parses and chunks one document.
func (c *Client) ChunkDocument(ctx context.Context, req *internalv1.ChunkDocumentRequest, opts ...CallOption) (*internalv1.ChunkDocumentResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opChunkDocument, "request must not be nil")
	}
	return invoke(c, ctx, opChunkDocument, opts, func(callCtx context.Context) (*internalv1.ChunkDocumentResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opChunkDocument)
		}
		return c.rpc.ChunkDocument(callCtx, req)
	})
}

// CountTokens counts BPE tokens for one or more texts.
func (c *Client) CountTokens(ctx context.Context, req *internalv1.CountTokensRequest, opts ...CallOption) (*internalv1.CountTokensResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opCountTokens, "request must not be nil")
	}
	return invoke(c, ctx, opCountTokens, opts, func(callCtx context.Context) (*internalv1.CountTokensResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opCountTokens)
		}
		return c.rpc.CountTokens(callCtx, req)
	})
}

// ProbeImage probes image dimensions and format from the encoded header.
func (c *Client) ProbeImage(ctx context.Context, req *internalv1.ProbeImageRequest, opts ...CallOption) (*internalv1.ProbeImageResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opProbeImage, "request must not be nil")
	}
	return invoke(c, ctx, opProbeImage, opts, func(callCtx context.Context) (*internalv1.ProbeImageResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opProbeImage)
		}
		return c.rpc.ProbeImage(callCtx, req)
	})
}

// ResizeImage resizes an image to fit inside the requested bounding box.
func (c *Client) ResizeImage(ctx context.Context, req *internalv1.ResizeImageRequest, opts ...CallOption) (*internalv1.ResizeImageResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opResizeImage, "request must not be nil")
	}
	return invoke(c, ctx, opResizeImage, opts, func(callCtx context.Context) (*internalv1.ResizeImageResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opResizeImage)
		}
		return c.rpc.ResizeImage(callCtx, req)
	})
}

// ThumbnailImage builds a thumbnail whose longest edge is at most max_edge.
func (c *Client) ThumbnailImage(ctx context.Context, req *internalv1.ThumbnailImageRequest, opts ...CallOption) (*internalv1.ThumbnailImageResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opThumbnailImage, "request must not be nil")
	}
	return invoke(c, ctx, opThumbnailImage, opts, func(callCtx context.Context) (*internalv1.ThumbnailImageResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opThumbnailImage)
		}
		return c.rpc.ThumbnailImage(callCtx, req)
	})
}

// ConvertImage converts an image to another supported container format.
func (c *Client) ConvertImage(ctx context.Context, req *internalv1.ConvertImageRequest, opts ...CallOption) (*internalv1.ConvertImageResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opConvertImage, "request must not be nil")
	}
	return invoke(c, ctx, opConvertImage, opts, func(callCtx context.Context) (*internalv1.ConvertImageResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opConvertImage)
		}
		return c.rpc.ConvertImage(callCtx, req)
	})
}

// BlurHashImage computes a BlurHash placeholder string for an image.
func (c *Client) BlurHashImage(ctx context.Context, req *internalv1.BlurHashImageRequest, opts ...CallOption) (*internalv1.BlurHashImageResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opBlurHashImage, "request must not be nil")
	}
	return invoke(c, ctx, opBlurHashImage, opts, func(callCtx context.Context) (*internalv1.BlurHashImageResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opBlurHashImage)
		}
		return c.rpc.BlurHashImage(callCtx, req)
	})
}

// ProbeMedia probes the duration of an audio/video payload with ffprobe.
func (c *Client) ProbeMedia(ctx context.Context, req *internalv1.ProbeMediaRequest, opts ...CallOption) (*internalv1.ProbeMediaResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opProbeMedia, "request must not be nil")
	}
	return invoke(c, ctx, opProbeMedia, opts, func(callCtx context.Context) (*internalv1.ProbeMediaResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opProbeMedia)
		}
		return c.rpc.ProbeMedia(callCtx, req)
	})
}

// ExtractFrames extracts PNG frames from an audio/video payload with ffmpeg.
func (c *Client) ExtractFrames(ctx context.Context, req *internalv1.ExtractFramesRequest, opts ...CallOption) (*internalv1.ExtractFramesResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opExtractFrames, "request must not be nil")
	}
	return invoke(c, ctx, opExtractFrames, opts, func(callCtx context.Context) (*internalv1.ExtractFramesResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opExtractFrames)
		}
		return c.rpc.ExtractFrames(callCtx, req)
	})
}

// TranscodeMedia transcodes an audio/video payload with ffmpeg.
func (c *Client) TranscodeMedia(ctx context.Context, req *internalv1.TranscodeMediaRequest, opts ...CallOption) (*internalv1.TranscodeMediaResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opTranscodeMedia, "request must not be nil")
	}
	return invoke(c, ctx, opTranscodeMedia, opts, func(callCtx context.Context) (*internalv1.TranscodeMediaResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opTranscodeMedia)
		}
		return c.rpc.TranscodeMedia(callCtx, req)
	})
}

// FtsSyncDrain asks the Rust worker to run one bounded fts_search_sync_outbox
// drain. The request's ClaimLimit is passed through unchanged (nil uses the
// worker default of 100; out-of-range values are rejected by the worker with
// InvalidArgument). Transport, timeout and cancellation errors follow the
// package-wide error mapping and never include request payloads.
func (c *Client) FtsSyncDrain(ctx context.Context, req *internalv1.FtsSyncDrainRequest, opts ...CallOption) (*internalv1.FtsSyncDrainResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opFtsSyncDrain, "request must not be nil")
	}
	return invoke(c, ctx, opFtsSyncDrain, opts, func(callCtx context.Context) (*internalv1.FtsSyncDrainResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opFtsSyncDrain)
		}
		return c.rpc.FtsSyncDrain(callCtx, req)
	})
}

// FtsSyncStatus reports incremental FTS sync readiness, dead-letter presence
// and outbox counters from the Rust worker. Readiness failures are returned
// in-band on the response; transport and outbox-query failures are mapped to
// *Error like every other RPC.
func (c *Client) FtsSyncStatus(ctx context.Context, req *internalv1.FtsSyncStatusRequest, opts ...CallOption) (*internalv1.FtsSyncStatusResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opFtsSyncStatus, "request must not be nil")
	}
	return invoke(c, ctx, opFtsSyncStatus, opts, func(callCtx context.Context) (*internalv1.FtsSyncStatusResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opFtsSyncStatus)
		}
		return c.rpc.FtsSyncStatus(callCtx, req)
	})
}

// CreateCollabDocument materializes Markdown or Block JSON into a fresh Y.Doc.
func (c *Client) CreateCollabDocument(ctx context.Context, req *internalv1.CreateCollabDocumentRequest, opts ...CallOption) (*internalv1.CreateCollabDocumentResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opCreateCollabDocument, "request must not be nil")
	}
	return invoke(c, ctx, opCreateCollabDocument, opts, func(callCtx context.Context) (*internalv1.CreateCollabDocumentResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opCreateCollabDocument)
		}
		return c.rpc.CreateCollabDocument(callCtx, req)
	})
}

// ApplyCollabUpdates applies Yjs v1 updates to a base collaboration document.
func (c *Client) ApplyCollabUpdates(ctx context.Context, req *internalv1.ApplyCollabUpdatesRequest, opts ...CallOption) (*internalv1.ApplyCollabUpdatesResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opApplyCollabUpdates, "request must not be nil")
	}
	return invoke(c, ctx, opApplyCollabUpdates, opts, func(callCtx context.Context) (*internalv1.ApplyCollabUpdatesResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opApplyCollabUpdates)
		}
		return c.rpc.ApplyCollabUpdates(callCtx, req)
	})
}

// CompressCollabUpdates compresses Yjs v1 updates into one deterministic snapshot.
func (c *Client) CompressCollabUpdates(ctx context.Context, req *internalv1.CompressCollabUpdatesRequest, opts ...CallOption) (*internalv1.CompressCollabUpdatesResponse, error) {
	if req == nil {
		return nil, invalidArgumentError(opCompressCollabUpdates, "request must not be nil")
	}
	return invoke(c, ctx, opCompressCollabUpdates, opts, func(callCtx context.Context) (*internalv1.CompressCollabUpdatesResponse, error) {
		if c == nil || c.rpc == nil {
			return nil, closedError(opCompressCollabUpdates)
		}
		return c.rpc.CompressCollabUpdates(callCtx, req)
	})
}
