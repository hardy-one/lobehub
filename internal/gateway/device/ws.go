package device

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const wsWriteTimeout = 10 * time.Second

// WSHandler accepts devices on GET /ws.
type WSHandler struct {
	authenticator AuthenticatorInterface
	registry      *Registry
	upgrader      websocket.Upgrader
	authTimeout   time.Duration
	queueSize     int
	logger        *slog.Logger
}

// WSOption customizes the WebSocket device handler.
type WSOption func(*WSHandler)

// WithWSLogger sets the handler logger.
func WithWSLogger(logger *slog.Logger) WSOption {
	return func(h *WSHandler) {
		if logger != nil {
			h.logger = logger
		}
	}
}

// WithWSAuthTimeout bounds the first auth frame.
func WithWSAuthTimeout(timeout time.Duration) WSOption {
	return func(h *WSHandler) {
		if timeout > 0 {
			h.authTimeout = timeout
		}
	}
}

// WithWSQueueSize sets the bounded outbound frame queue.
func WithWSQueueSize(size int) WSOption {
	return func(h *WSHandler) {
		if size > 0 {
			h.queueSize = size
		}
	}
}

// WithWSOriginChecker overrides the default same-host browser origin check.
func WithWSOriginChecker(check func(*http.Request) bool) WSOption {
	return func(h *WSHandler) {
		if check != nil {
			h.upgrader.CheckOrigin = check
		}
	}
}

// NewWSHandler builds the/k WS device endpoint.
func NewWSHandler(
	authenticator AuthenticatorInterface,
	registry *Registry,
	opts ...WSOption,
) (*WSHandler, error) {
	if authenticator == nil || registry == nil {
		return nil, errors.New("device: authenticator and registry are required")
	}
	handler := &WSHandler{
		authenticator: authenticator,
		registry:      registry,
		upgrader: websocket.Upgrader{
			CheckOrigin: sameHostWebSocketOrigin,
		},
		authTimeout: DefaultAuthTimeout,
		queueSize:   DefaultQueueSize,
		logger:      slog.Default(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(handler)
		}
	}
	return handler, nil
}

func sameHostWebSocketOrigin(req *http.Request) bool {
	if req == nil || req.Header.Get("Origin") == "" {
		return true
	}
	origin, err := url.Parse(req.Header.Get("Origin"))
	if err != nil {
		return false
	}
	return strings.EqualFold(origin.Host, req.Host)
}

// ServeHTTP upgrades, authenticates, and serves one device tunnel.
func (h *WSHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()
	params := ConnectParams{
		UserID:        strings.TrimSpace(query.Get("userId")),
		WorkspaceID:   strings.TrimSpace(query.Get("workspaceId")),
		DeviceID:      strings.TrimSpace(query.Get("deviceId")),
		ConnectionID:  strings.TrimSpace(query.Get("connectionId")),
		Hostname:      strings.TrimSpace(query.Get("hostname")),
		Platform:      strings.TrimSpace(query.Get("platform")),
		Channel:       strings.TrimSpace(query.Get("channel")),
		ClientVersion: strings.TrimSpace(query.Get("clientVersion")),
	}
	if params.DeviceID == "" {
		http.Error(w, "deviceId is required", http.StatusBadRequest)
		return
	}
	conn, err := h.upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	transport := &wsFrameTransport{conn: conn}
	defer func() { _ = transport.Close() }()

	err = ServeTunnel(
		req.Context(),
		transport,
		params,
		h.authenticator,
		h.registry,
		TunnelOptions{
			AuthTimeout: h.authTimeout,
			QueueSize:   h.queueSize,
			Logger:      h.logger,
		},
	)
	if err != nil && !errors.Is(err, ErrUnauthorized) {
		h.logger.Debug("device WebSocket closed",
			"device_id", params.DeviceID,
			"error", err,
		)
	}
}

type wsFrameTransport struct {
	conn  *websocket.Conn
	close sync.Once
}

func (t *wsFrameTransport) ReadFrame(ctx context.Context) ([]byte, error) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = t.conn.SetReadDeadline(deadline)
	} else {
		_ = t.conn.SetReadDeadline(time.Time{})
	}
	_, payload, err := t.conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), payload...), nil
}

func (t *wsFrameTransport) WriteFrame(_ context.Context, payload []byte) error {
	_ = t.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	return t.conn.WriteMessage(websocket.TextMessage, payload)
}

func (t *wsFrameTransport) Close() error {
	var err error
	t.close.Do(func() {
		err = t.conn.Close()
	})
	return err
}
