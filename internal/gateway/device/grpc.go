package device

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	gatewayv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/gateway/v1"
)

// GRPCService serves the bidirectional device tunnel over gRPC.
type GRPCService struct {
	gatewayv1.UnimplementedDeviceGatewayServiceServer
	authenticator AuthenticatorInterface
	registry      *Registry
	authTimeout   time.Duration
	queueSize     int
	logger        *slog.Logger
}

// NewGRPCService constructs the gRPC tunnel service.
func NewGRPCService(
	authenticator AuthenticatorInterface,
	registry *Registry,
	opts TunnelOptions,
) (*GRPCService, error) {
	if authenticator == nil || registry == nil {
		return nil, errors.New("device: authenticator and registry are required")
	}
	if opts.AuthTimeout <= 0 {
		opts.AuthTimeout = DefaultAuthTimeout
	}
	if opts.QueueSize <= 0 {
		opts.QueueSize = DefaultQueueSize
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &GRPCService{
		authenticator: authenticator,
		registry:      registry,
		authTimeout:   opts.AuthTimeout,
		queueSize:     opts.QueueSize,
		logger:        opts.Logger,
	}, nil
}

// Tunnel runs one gRPC device tunnel. The first request payload is the same
// JSON auth handshake used on WebSocket, including connection parameters.
func (s *GRPCService) Tunnel(stream gatewayv1.DeviceGatewayService_TunnelServer) error {
	transport := &grpcFrameTransport{
		stream: stream,
		closed: make(chan struct{}),
	}
	err := ServeTunnel(
		stream.Context(),
		transport,
		ConnectParams{},
		s.authenticator,
		s.registry,
		TunnelOptions{
			AuthTimeout: s.authTimeout,
			QueueSize:   s.queueSize,
			Logger:      s.logger,
		},
	)
	if err == nil {
		return nil
	}
	if stream.Context().Err() != nil {
		return status.FromContextError(stream.Context().Err()).Err()
	}
	if errors.Is(err, ErrUnauthorized) {
		return status.Error(codes.Unauthenticated, "device authentication failed")
	}
	if errors.Is(err, ErrInvalidRequest) || errors.Is(err, ErrAmbiguousTransport) {
		return status.Error(codes.InvalidArgument, "invalid device tunnel handshake")
	}
	return status.Error(codes.Unavailable, "device tunnel closed")
}

type grpcFrameTransport struct {
	stream    gatewayv1.DeviceGatewayService_TunnelServer
	closed    chan struct{}
	closeOnce sync.Once
}

func (t *grpcFrameTransport) ReadFrame(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type received struct {
		request *gatewayv1.TunnelRequest
		err     error
	}
	resultCh := make(chan received, 1)
	go func() {
		request, err := t.stream.Recv()
		resultCh <- received{request: request, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.closed:
		return nil, ErrClosed
	case result := <-resultCh:
		if result.err != nil {
			return nil, result.err
		}
		return append([]byte(nil), result.request.GetPayload()...), nil
	}
}

func (t *grpcFrameTransport) WriteFrame(_ context.Context, payload []byte) error {
	frameType := "frame"
	var base wireMessage
	if json.Unmarshal(payload, &base) == nil && base.Type != "" {
		frameType = base.Type
	}
	return t.stream.Send(&gatewayv1.TunnelResponse{
		Type:    frameType,
		Payload: append([]byte(nil), payload...),
	})
}

func (t *grpcFrameTransport) Close() error {
	t.closeOnce.Do(func() { close(t.closed) })
	return nil
}
