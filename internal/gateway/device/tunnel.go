package device

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// FrameTransport is the common bidirectional transport under WebSocket and
// gRPC. Each frame contains the JSON wire message used by both clients.
type FrameTransport interface {
	ReadFrame(ctx context.Context) ([]byte, error)
	WriteFrame(ctx context.Context, payload []byte) error
	Close() error
}

// TunnelOptions configures authentication and session behavior.
type TunnelOptions struct {
	AuthTimeout time.Duration
	QueueSize   int
	Logger      *slog.Logger
}

type authSuccessMessage struct {
	Type string `json:"type"`
}

type authFailedMessage struct {
	Reason string `json:"reason"`
	Type   string `json:"type"`
}

// ServeTunnel performs the first-frame authentication, registers the
// connection, and pumps JSON frames until either side closes.
func ServeTunnel(
	ctx context.Context,
	transport FrameTransport,
	params ConnectParams,
	authenticator AuthenticatorInterface,
	registry *Registry,
	opts TunnelOptions,
) error {
	if transport == nil || authenticator == nil || registry == nil {
		return ErrInvalidRequest
	}
	if opts.AuthTimeout <= 0 {
		opts.AuthTimeout = DefaultAuthTimeout
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}

	authCtx, cancelAuth := context.WithTimeout(ctx, opts.AuthTimeout)
	firstFrame, err := transport.ReadFrame(authCtx)
	if err != nil {
		cancelAuth()
		return err
	}
	var handshake authMessage
	if err := json.Unmarshal(firstFrame, &handshake); err != nil || handshake.Type != "auth" {
		_ = writeJSON(authCtx, transport, authFailedMessage{
			Type:   "auth_failed",
			Reason: "invalid handshake",
		})
		cancelAuth()
		return ErrInvalidRequest
	}
	identity, err := authenticator.Authenticate(authCtx, handshake, params)
	cancelAuth()
	if err != nil || identity == nil {
		_ = writeJSON(ctx, transport, authFailedMessage{
			Type:   "auth_failed",
			Reason: "unauthorized",
		})
		if err != nil && !errors.Is(err, ErrUnauthorized) {
			opts.Logger.Warn("device authentication failed",
				"device_id", params.DeviceID,
				"error", err,
			)
		}
		return ErrUnauthorized
	}
	if identity.ConnectionID == "" {
		identity.ConnectionID = uuid.NewString()
	}
	if err := writeJSON(ctx, transport, authSuccessMessage{Type: "auth_success"}); err != nil {
		return err
	}

	conn := newConnection(*identity, registry, opts.QueueSize)
	registry.Register(conn)
	defer registry.Unregister(conn)
	defer conn.Close(ErrClosed)

	stopContextWatch := context.AfterFunc(ctx, func() {
		transport.Close()
		conn.Close(ctx.Err())
	})
	defer stopContextWatch()

	writeDone := make(chan error, 1)
	go func() {
		for {
			select {
			case frame := <-conn.outbound():
				if writeErr := transport.WriteFrame(ctx, frame); writeErr != nil {
					conn.Close(writeErr)
					_ = transport.Close()
					writeDone <- writeErr
					return
				}
			case <-conn.Done():
				_ = transport.Close()
				writeDone <- conn.Err()
				return
			case <-ctx.Done():
				conn.Close(ctx.Err())
				_ = transport.Close()
				writeDone <- ctx.Err()
				return
			}
		}
	}()

	for {
		frame, readErr := transport.ReadFrame(ctx)
		if readErr != nil {
			conn.Close(readErr)
			_ = transport.Close()
			<-writeDone
			if errors.Is(readErr, io.EOF) ||
				errors.Is(readErr, context.Canceled) ||
				errors.Is(readErr, context.DeadlineExceeded) {
				return nil
			}
			return readErr
		}
		var base wireMessage
		if err := json.Unmarshal(frame, &base); err != nil {
			continue
		}
		switch base.Type {
		case "heartbeat":
			conn.sendBestEffort(heartbeatAck{Type: "heartbeat_ack"})
		case "rpc_response":
			var response rpcResponseMessage
			if err := json.Unmarshal(frame, &response); err == nil {
				conn.resolve(response)
			}
		}
	}
}

// AuthenticatorInterface is the handshake verifier used by ServeTunnel.
type AuthenticatorInterface interface {
	Authenticate(ctx context.Context, message authMessage, params ConnectParams) (*Identity, error)
}

func writeJSON(ctx context.Context, transport FrameTransport, value any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	writeCtx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		writeCtx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	return transport.WriteFrame(writeCtx, payload)
}
