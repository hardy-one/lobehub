package eventbus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
)

const (
	DefaultHeartbeatInterval = 15 * time.Second
	DefaultWSReadLimit       = 1 << 20
)

// AuthenticateFunc authenticates an HTTP request into the trusted actor
// context. The gateway assembly adapts the shared edge authn pipeline here.
type AuthenticateFunc func(ctx context.Context, req *http.Request) (*kernel.ActorContext, error)

type handlerOptions struct {
	authenticate AuthenticateFunc
	authorizer   Authorizer
	store        StreamInfoStore
	logger       *slog.Logger
	heartbeat    time.Duration
	wsReadLimit  int64
	checkOrigin  func(*http.Request) bool
}

// HandlerOption customizes HTTP stream handlers.
type HandlerOption func(*handlerOptions)

// WithAuthenticator sets the HTTP authentication adapter.
func WithAuthenticator(authenticate AuthenticateFunc) HandlerOption {
	return func(o *handlerOptions) {
		o.authenticate = authenticate
	}
}

// WithAuthorizer sets the stream authorization policy.
func WithAuthorizer(authorizer Authorizer) HandlerOption {
	return func(o *handlerOptions) {
		o.authorizer = authorizer
	}
}

// StreamInfoStore loads authorization metadata for one stream.
type StreamInfoStore interface {
	StreamInfo(ctx context.Context, streamID string) (*eventstream.StreamInfo, error)
}

// WithStreamInfoStore sets the store used to load stream ownership metadata.
func WithStreamInfoStore(store StreamInfoStore) HandlerOption {
	return func(o *handlerOptions) {
		o.store = store
	}
}

// WithHTTPLogger sets the handler logger.
func WithHTTPLogger(logger *slog.Logger) HandlerOption {
	return func(o *handlerOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithHeartbeatInterval sets the SSE/WS heartbeat cadence.
func WithHeartbeatInterval(interval time.Duration) HandlerOption {
	return func(o *handlerOptions) {
		if interval > 0 {
			o.heartbeat = interval
		}
	}
}

// WithWSReadLimit sets the maximum accepted WebSocket message size.
func WithWSReadLimit(limit int64) HandlerOption {
	return func(o *handlerOptions) {
		if limit > 0 {
			o.wsReadLimit = limit
		}
	}
}

// WithOriginChecker overrides the default same-host browser origin check.
func WithOriginChecker(check func(*http.Request) bool) HandlerOption {
	return func(o *handlerOptions) {
		o.checkOrigin = check
	}
}

// Handler exposes resumable SSE and WebSocket subscriptions.
type Handler struct {
	hub          *Hub
	store        StreamInfoStore
	authenticate AuthenticateFunc
	authorizer   Authorizer
	logger       *slog.Logger
	heartbeat    time.Duration
	wsReadLimit  int64
	upgrader     websocket.Upgrader
}

// NewHTTPHandler builds the SSE/WS handlers over hub.
func NewHTTPHandler(hub *Hub, opts ...HandlerOption) (*Handler, error) {
	if hub == nil {
		return nil, errors.New("eventbus: hub is required")
	}
	resolved := handlerOptions{
		authorizer:  &StreamAuthorizer{},
		logger:      slog.Default(),
		heartbeat:   DefaultHeartbeatInterval,
		wsReadLimit: DefaultWSReadLimit,
	}
	if store, ok := hub.store.(StreamInfoStore); ok {
		resolved.store = store
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	checkOrigin := resolved.checkOrigin
	if checkOrigin == nil {
		checkOrigin = sameHostOrigin
	}
	return &Handler{
		hub:          hub,
		store:        resolved.store,
		authenticate: resolved.authenticate,
		authorizer:   resolved.authorizer,
		logger:       resolved.logger,
		heartbeat:    resolved.heartbeat,
		wsReadLimit:  resolved.wsReadLimit,
		upgrader: websocket.Upgrader{
			CheckOrigin: checkOrigin,
		},
	}, nil
}

func sameHostOrigin(req *http.Request) bool {
	if req == nil || req.Header.Get("Origin") == "" {
		return true
	}
	origin, err := url.Parse(req.Header.Get("Origin"))
	if err != nil {
		return false
	}
	return strings.EqualFold(origin.Host, req.Host)
}

// ServeSSE handles GET /events/{streamID}. last_seq_id (or the standard SSE
// Last-Event-ID header) selects the first event to replay.
func (h *Handler) ServeSSE(w http.ResponseWriter, req *http.Request) {
	streamID := req.PathValue("streamID")
	if streamID == "" {
		streamID = req.URL.Query().Get("stream_id")
	}
	lastSeq, err := parseLastSeq(req)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_last_seq_id", err.Error())
		return
	}
	_, _, status, err := h.authorizeRequest(req, streamID)
	if err != nil {
		writeJSONError(w, status, "stream_access_denied", err.Error())
		return
	}

	sub, err := h.hub.Subscribe(req.Context(), streamID, lastSeq)
	if err != nil {
		if errors.Is(err, eventstream.ErrNotFound) {
			writeJSONError(w, http.StatusNotFound, "stream_not_found", "stream does not exist")
			return
		}
		h.logger.Warn("SSE subscribe failed", "stream_id", streamID, "error", err)
		writeJSONError(w, http.StatusServiceUnavailable, "stream_unavailable", "event stream is unavailable")
		return
	}
	defer h.hub.Unsubscribe(sub)

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming_unsupported", "response streaming is unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 1000\n\n")
	flusher.Flush()

	lastSent := lastSeq
	sendEvent := func(event eventstream.Event) bool {
		if event.SeqID <= lastSent {
			return true
		}
		payload, encodeErr := EncodeEvent(event)
		if encodeErr != nil {
			h.logger.Error("SSE encode failed", "stream_id", streamID, "seq_id", event.SeqID, "error", encodeErr)
			return false
		}
		_, writeErr := fmt.Fprintf(w, "id: %d\nevent: stream\ndata: %s\n\n", event.SeqID, payload)
		if writeErr != nil {
			return false
		}
		lastSent = event.SeqID
		flusher.Flush()
		return true
	}
	for _, event := range sub.Replay {
		if !sendEvent(event) {
			return
		}
	}

	ticker := time.NewTicker(h.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-req.Context().Done():
			return
		case event := <-sub.Events():
			if !sendEvent(event) {
				return
			}
		case <-ticker.C:
			payload, encodeErr := EncodeHeartbeat(streamID, lastSent, time.Now().UTC())
			if encodeErr != nil {
				return
			}
			if _, writeErr := fmt.Fprintf(w, "event: heartbeat\ndata: %s\n\n", payload); writeErr != nil {
				return
			}
			flusher.Flush()
		case <-sub.Done():
			if errors.Is(sub.Err(), ErrSlowConsumer) {
				if payload, encodeErr := EncodeError(
					streamID,
					lastSent,
					"SLOW_CONSUMER",
					"client fell behind; reconnect with last_seq_id",
				); encodeErr == nil {
					_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", payload)
					flusher.Flush()
				}
			}
			return
		}
	}
}

// ServeWS handles GET /events/ws?stream_id=... and
// GET /events/{streamID}/ws.
func (h *Handler) ServeWS(w http.ResponseWriter, req *http.Request) {
	streamID := req.PathValue("streamID")
	if streamID == "" {
		streamID = req.URL.Query().Get("stream_id")
	}
	lastSeq, err := parseLastSeq(req)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_last_seq_id", err.Error())
		return
	}
	_, _, status, err := h.authorizeRequest(req, streamID)
	if err != nil {
		writeJSONError(w, status, "stream_access_denied", err.Error())
		return
	}

	conn, err := h.upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	conn.SetReadLimit(h.wsReadLimit)

	sub, err := h.hub.Subscribe(req.Context(), streamID, lastSeq)
	if err != nil {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "stream unavailable"),
			time.Now().Add(time.Second),
		)
		return
	}
	defer h.hub.Unsubscribe(sub)

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, readErr := conn.ReadMessage(); readErr != nil {
				return
			}
		}
	}()

	lastSent := lastSeq
	writeEnvelope := func(payload []byte) error {
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.TextMessage, payload)
	}
	sendEvent := func(event eventstream.Event) error {
		if event.SeqID <= lastSent {
			return nil
		}
		payload, encodeErr := EncodeEvent(event)
		if encodeErr != nil {
			return encodeErr
		}
		if writeErr := writeEnvelope(payload); writeErr != nil {
			return writeErr
		}
		lastSent = event.SeqID
		return nil
	}
	for _, event := range sub.Replay {
		if err := sendEvent(event); err != nil {
			return
		}
	}

	ticker := time.NewTicker(h.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-req.Context().Done():
			return
		case <-readDone:
			return
		case event := <-sub.Events():
			if err := sendEvent(event); err != nil {
				return
			}
		case <-ticker.C:
			payload, encodeErr := EncodeHeartbeat(streamID, lastSent, time.Now().UTC())
			if encodeErr != nil {
				return
			}
			_ = conn.WriteControl(
				websocket.PingMessage,
				[]byte(strconv.FormatUint(lastSent, 10)),
				time.Now().Add(5*time.Second),
			)
			if err := writeEnvelope(payload); err != nil {
				return
			}
		case <-sub.Done():
			code := websocket.CloseNormalClosure
			reason := "closed"
			if errors.Is(sub.Err(), ErrSlowConsumer) {
				code = websocket.CloseTryAgainLater
				reason = "slow consumer; reconnect with last_seq_id"
				if payload, encodeErr := EncodeError(
					streamID,
					lastSent,
					"SLOW_CONSUMER",
					reason,
				); encodeErr == nil {
					_ = writeEnvelope(payload)
				}
			}
			_ = conn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(code, reason),
				time.Now().Add(time.Second),
			)
			return
		}
	}
}

func (h *Handler) authorizeRequest(
	req *http.Request,
	streamID string,
) (*kernel.ActorContext, *eventstream.StreamInfo, int, error) {
	if strings.TrimSpace(streamID) == "" {
		return nil, nil, http.StatusBadRequest, errors.New("stream_id is required")
	}
	if h.authenticate == nil {
		return nil, nil, http.StatusServiceUnavailable, errors.New("stream authentication is not configured")
	}
	actor, err := h.authenticate(req.Context(), req)
	if err != nil || actor == nil {
		return nil, nil, http.StatusUnauthorized, ErrUnauthorized
	}
	if h.store == nil {
		return nil, nil, http.StatusServiceUnavailable, errors.New("stream metadata store is unavailable")
	}
	info, err := h.store.StreamInfo(req.Context(), streamID)
	if err != nil {
		if errors.Is(err, eventstream.ErrNotFound) {
			return nil, nil, http.StatusNotFound, err
		}
		return nil, nil, http.StatusServiceUnavailable, errors.New("stream metadata is unavailable")
	}
	if h.authorizer == nil {
		return nil, nil, http.StatusForbidden, ErrForbidden
	}
	if err := h.authorizer.Authorize(req.Context(), actor, info); err != nil {
		return nil, nil, http.StatusForbidden, err
	}
	return actor, info, http.StatusOK, nil
}

func parseLastSeq(req *http.Request) (uint64, error) {
	raw := strings.TrimSpace(req.URL.Query().Get("last_seq_id"))
	if raw == "" {
		raw = strings.TrimSpace(req.Header.Get("Last-Event-ID"))
	}
	if raw == "" {
		return 0, nil
	}
	seq, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, errors.New("last_seq_id must be an unsigned integer")
	}
	return seq, nil
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"code":    code,
		"message": message,
	})
}
