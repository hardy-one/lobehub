// Package mcpbridge connects the gateway's MCP stdio/cloud/device tunnels to
// the existing L3 MCP client without reimplementing the MCP protocol.
package mcpbridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
)

var (
	// ErrDeviceTunnelUnavailable fails closed when no device tunnel/caller exists.
	ErrDeviceTunnelUnavailable = errors.New("gateway/mcpbridge: device tunnel is unavailable")
	// ErrInvalidStdioRequest rejects malformed device stdio requests.
	ErrInvalidStdioRequest = errors.New("gateway/mcpbridge: invalid stdio request")
)

const defaultStdioRPCTimeout = 30 * time.Second

// DeviceCaller calls one RPC over a device tunnel. *RegistryCaller is the real
// implementation; tests inject a fake.
type DeviceCaller interface {
	Call(
		ctx context.Context,
		target device.Target,
		method string,
		params json.RawMessage,
		timeout time.Duration,
	) (device.RPCResult, error)
}

// RegistryCaller routes a device RPC through the online device registry and
// its authenticated tunnel connection.
type RegistryCaller struct {
	Registry *device.Registry
	Timeout  time.Duration
}

// Call implements DeviceCaller.
func (c *RegistryCaller) Call(
	ctx context.Context,
	target device.Target,
	method string,
	params json.RawMessage,
	timeout time.Duration,
) (device.RPCResult, error) {
	if c == nil || c.Registry == nil {
		return device.RPCResult{}, ErrDeviceTunnelUnavailable
	}
	conn, err := c.Registry.Find(target)
	if err != nil {
		return device.RPCResult{}, err
	}
	if timeout <= 0 {
		timeout = c.Timeout
	}
	if timeout <= 0 {
		timeout = defaultStdioRPCTimeout
	}
	return conn.Call(ctx, method, params, timeout)
}

// DeviceTunnelRelay implements mcp.DeviceStdioRelay over a device tunnel by
// framing an MCP stdio session as RPC calls. It does not manage local
// processes; the desktop/CLI device owns the stdio process.
type DeviceTunnelRelay struct {
	Caller  DeviceCaller
	Timeout time.Duration
}

// NewDeviceTunnelRelay builds the relay.
func NewDeviceTunnelRelay(caller DeviceCaller) *DeviceTunnelRelay {
	return &DeviceTunnelRelay{Caller: caller, Timeout: defaultStdioRPCTimeout}
}

// OpenStdio opens a tunneled stdio stream for request.
func (r *DeviceTunnelRelay) OpenStdio(
	ctx context.Context,
	request mcp.DeviceStdioRequest,
) (io.ReadWriteCloser, error) {
	if r == nil || r.Caller == nil {
		return nil, ErrDeviceTunnelUnavailable
	}
	request.DeviceID = trimSpace(request.DeviceID)
	if request.DeviceID == "" || trimSpace(request.UserID) == "" || trimSpace(request.Command) == "" {
		return nil, fmt.Errorf("%w: device id, user id and command are required", ErrInvalidStdioRequest)
	}
	target := device.Target{
		UserID:      request.UserID,
		WorkspaceID: request.WorkspaceID,
		DeviceID:    request.DeviceID,
	}
	params, err := json.Marshal(map[string]any{
		"command": request.Command,
		"args":    request.Args,
		"env":     request.Env,
	})
	if err != nil {
		return nil, err
	}
	result, err := r.Caller.Call(ctx, target, "mcp.stdio.open", params, r.timeout())
	if err != nil {
		return nil, err
	}
	if !result.Success {
		return nil, fmt.Errorf("%w: %s", ErrDeviceTunnelUnavailable, result.Error)
	}
	var opened struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(result.Data, &opened); err != nil || trimSpace(opened.SessionID) == "" {
		return nil, fmt.Errorf("%w: device did not return a session id", ErrDeviceTunnelUnavailable)
	}
	return &stdioStream{
		caller:    r.Caller,
		target:    target,
		sessionID: opened.SessionID,
		timeout:   r.timeout(),
	}, nil
}

func (r *DeviceTunnelRelay) timeout() time.Duration {
	if r != nil && r.Timeout > 0 {
		return r.Timeout
	}
	return defaultStdioRPCTimeout
}

type stdioStream struct {
	caller    DeviceCaller
	target    device.Target
	sessionID string
	timeout   time.Duration

	mu     sync.Mutex
	buf    bytes.Buffer
	closed bool
}

func (s *stdioStream) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	params, _ := json.Marshal(map[string]any{
		"sessionId":  s.sessionID,
		"dataBase64": base64.StdEncoding.EncodeToString(p),
	})
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	s.mu.Unlock()
	result, err := s.caller.Call(context.Background(), s.target, "mcp.stdio.write", params, s.timeout)
	if err != nil {
		return 0, err
	}
	if !result.Success {
		return 0, fmt.Errorf("%w: %s", ErrDeviceTunnelUnavailable, result.Error)
	}
	return len(p), nil
}

func (s *stdioStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	if s.buf.Len() > 0 {
		n, _ := s.buf.Read(p)
		s.mu.Unlock()
		return n, nil
	}
	if s.closed {
		s.mu.Unlock()
		return 0, io.EOF
	}
	s.mu.Unlock()
	params, _ := json.Marshal(map[string]any{"sessionId": s.sessionID})
	result, err := s.caller.Call(context.Background(), s.target, "mcp.stdio.read", params, s.timeout)
	if err != nil {
		return 0, err
	}
	if !result.Success {
		return 0, fmt.Errorf("%w: %s", ErrDeviceTunnelUnavailable, result.Error)
	}
	var chunk struct {
		DataBase64 string `json:"dataBase64"`
		EOF        bool   `json:"eof"`
	}
	if len(result.Data) > 0 {
		if err := json.Unmarshal(result.Data, &chunk); err != nil {
			return 0, err
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(decoded) > 0 {
		s.buf.Write(decoded)
		n, _ := s.buf.Read(p)
		return n, nil
	}
	if chunk.EOF {
		s.closed = true
	}
	return 0, io.EOF
}

func (s *stdioStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	params, _ := json.Marshal(map[string]any{"sessionId": s.sessionID})
	result, err := s.caller.Call(context.Background(), s.target, "mcp.stdio.close", params, s.timeout)
	if err != nil {
		return err
	}
	if !result.Success {
		return fmt.Errorf("%w: %s", ErrDeviceTunnelUnavailable, result.Error)
	}
	return nil
}

func trimSpace(value string) string {
	start := 0
	for start < len(value) && (value[start] == ' ' || value[start] == '\t' || value[start] == '\n' || value[start] == '\r') {
		start++
	}
	end := len(value)
	for end > start && (value[end-1] == ' ' || value[end-1] == '\t' || value[end-1] == '\n' || value[end-1] == '\r') {
		end--
	}
	return value[start:end]
}
