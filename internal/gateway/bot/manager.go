package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const defaultRestartBackoff = 250 * time.Millisecond

// ManagerOption customizes a Manager.
type ManagerOption func(*Manager)

// WithManagerLogger sets the structured logger.
func WithManagerLogger(logger *slog.Logger) ManagerOption {
	return func(m *Manager) {
		if logger != nil {
			m.logger = logger
		}
	}
}

// WithInboundSink sets the sink that receives parsed inbound messages. In
// production this is the internal gRPC client to lobe-core.
func WithInboundSink(sink InboundSink) ManagerOption {
	return func(m *Manager) { m.sink = sink }
}

// WithRestartBackoff sets the delay between adapter reconnect attempts.
func WithRestartBackoff(delay time.Duration) ManagerOption {
	return func(m *Manager) {
		if delay > 0 {
			m.backoff = delay
		}
	}
}

// Resolver resolves a bot configuration on demand for webhook requests that
// arrive before the adapter was explicitly registered.
type Resolver interface {
	ResolveBot(ctx context.Context, platform, applicationID string) (Config, error)
}

// Manager owns every BotAdapter instance, supervises their goroutines, routes
// inbound webhooks, and delivers parsed messages to the internal gRPC sink.
type Manager struct {
	mu       sync.RWMutex
	adapters map[string]Adapter
	resolver Resolver
	sink     InboundSink
	logger   *slog.Logger
	backoff  time.Duration

	running bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  bool
}

// NewManager creates an empty bot manager.
func NewManager(opts ...ManagerOption) *Manager {
	m := &Manager{
		adapters: make(map[string]Adapter),
		logger:   slog.Default(),
		backoff:  defaultRestartBackoff,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	if m.logger == nil {
		m.logger = slog.Default()
	}
	return m
}

// WithResolver sets the on-demand bot config resolver.
func (m *Manager) WithResolver(resolver Resolver) *Manager {
	if m != nil {
		m.resolver = resolver
	}
	return m
}

func adapterKey(platform, applicationID string) string {
	return strings.ToLower(strings.TrimSpace(platform)) + "/" + strings.TrimSpace(applicationID)
}

// Register builds and stores an adapter for cfg. When the manager is already
// running the adapter's supervised connection starts immediately.
func (m *Manager) Register(ctx context.Context, cfg Config) (Adapter, error) {
	adapter, err := NewAdapter(cfg)
	if err != nil {
		return nil, err
	}
	if err := m.RegisterAdapter(ctx, adapter); err != nil {
		return nil, err
	}
	return adapter, nil
}

// RegisterAdapter stores an adapter instance and starts supervising it when
// the manager is running.
func (m *Manager) RegisterAdapter(ctx context.Context, adapter Adapter) error {
	if m == nil {
		return ErrInvalidConfig
	}
	if adapter == nil {
		return fmt.Errorf("%w: adapter is nil", ErrInvalidConfig)
	}
	key := adapterKey(adapter.Platform(), adapter.Config().ApplicationID)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ErrClosed
	}
	if _, exists := m.adapters[key]; exists {
		m.mu.Unlock()
		return fmt.Errorf("%w: %s already registered", ErrInvalidConfig, key)
	}
	m.adapters[key] = adapter
	running := m.running
	baseCtx := m.ctx
	m.mu.Unlock()
	if running {
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		m.startAdapter(baseCtx, adapter)
	}
	return nil
}

// Adapter returns the registered adapter for platform/applicationID.
func (m *Manager) Adapter(platform, applicationID string) (Adapter, error) {
	if m == nil {
		return nil, ErrNotRegistered
	}
	m.mu.RLock()
	adapter := m.adapters[adapterKey(platform, applicationID)]
	m.mu.RUnlock()
	if adapter != nil {
		return adapter, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrNotRegistered, adapterKey(platform, applicationID))
}

// List returns the registered adapters for reporting/tests.
func (m *Manager) List() []Adapter {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Adapter, 0, len(m.adapters))
	for _, adapter := range m.adapters {
		out = append(out, adapter)
	}
	return out
}

// Start starts supervising every registered adapter under ctx.
func (m *Manager) Start(ctx context.Context) {
	if m == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	if m.running || m.closed {
		m.mu.Unlock()
		return
	}
	baseCtx, cancel := context.WithCancel(ctx)
	m.ctx = baseCtx
	m.cancel = cancel
	m.running = true
	adapters := make([]Adapter, 0, len(m.adapters))
	for _, adapter := range m.adapters {
		adapters = append(adapters, adapter)
	}
	m.mu.Unlock()
	for _, adapter := range adapters {
		m.startAdapter(baseCtx, adapter)
	}
}

// Close cancels every supervised adapter, waits for their goroutines to exit
// and closes the adapters. It is idempotent.
func (m *Manager) Close(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	m.running = false
	cancel := m.cancel
	adapters := make([]Adapter, 0, len(m.adapters))
	for _, adapter := range m.adapters {
		adapters = append(adapters, adapter)
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	var waitErr error
	select {
	case <-done:
	case <-ctx.Done():
		waitErr = ctx.Err()
	}
	var errs []error
	if waitErr != nil {
		errs = append(errs, waitErr)
	}
	for _, adapter := range adapters {
		if err := adapter.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) startAdapter(ctx context.Context, adapter Adapter) {
	handler := func(ctx context.Context, msg InboundMessage) error {
		return m.deliver(ctx, msg)
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() { _ = adapter.Close(context.Background()) }()
		for {
			if ctx.Err() != nil {
				return
			}
			err := adapter.Connect(ctx, handler)
			if ctx.Err() != nil {
				return
			}
			if err != nil && !errors.Is(err, ErrClosed) {
				m.logger.Warn("bot adapter connection failed",
					"platform", adapter.Platform(),
					"application_id", adapter.Config().ApplicationID,
					"error", err,
				)
			}
			timer := time.NewTimer(m.backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

func (m *Manager) deliver(ctx context.Context, msg InboundMessage) error {
	if m == nil {
		return ErrClosed
	}
	m.mu.RLock()
	sink := m.sink
	m.mu.RUnlock()
	if sink == nil {
		return fmt.Errorf("%w: inbound sink is not configured", ErrSendFailed)
	}
	_, err := sink.DeliverInbound(ctx, msg)
	return err
}

// WebhookResponse is the HTTP response produced by HandleWebhook.
type WebhookResponse struct {
	Status      int
	ContentType string
	Body        []byte
}

// HandleWebhook verifies, parses and delivers one inbound platform webhook.
func (m *Manager) HandleWebhook(
	ctx context.Context,
	platform, applicationID string,
	req *http.Request,
) *WebhookResponse {
	if m == nil {
		return &WebhookResponse{Status: http.StatusServiceUnavailable, ContentType: "text/plain", Body: []byte("bot gateway unavailable")}
	}
	adapter, err := m.Adapter(platform, applicationID)
	if err != nil && m.resolver != nil {
		cfg, resolveErr := m.resolver.ResolveBot(ctx, strings.ToLower(strings.TrimSpace(platform)), strings.TrimSpace(applicationID))
		if resolveErr == nil {
			adapter, err = m.Register(ctx, cfg)
		} else {
			err = resolveErr
		}
	}
	if err != nil {
		if errors.Is(err, ErrNotRegistered) || errors.Is(err, ErrUnsupportedPlatform) {
			return &WebhookResponse{Status: http.StatusNotFound, ContentType: "application/json", Body: []byte(`{"error":"not_found"}`)}
		}
		m.logger.Warn("bot webhook adapter resolution failed", "platform", platform, "application_id", applicationID, "error", err)
		return &WebhookResponse{Status: http.StatusInternalServerError, ContentType: "application/json", Body: []byte(`{"error":"adapter_failed"}`)}
	}
	verified, err := adapter.VerifyWebhook(ctx, req)
	if err != nil {
		status := http.StatusUnauthorized
		if !errors.Is(err, ErrVerification) {
			status = http.StatusBadRequest
		}
		return &WebhookResponse{Status: status, ContentType: "application/json", Body: []byte(`{"error":"verification_failed"}`)}
	}
	if verified.HasCannedResponse() {
		contentType := verified.ResponseType
		if contentType == "" {
			contentType = "application/json"
		}
		return &WebhookResponse{
			Status:      verified.ResponseStatus,
			ContentType: contentType,
			Body:        append([]byte(nil), verified.ResponseBody...),
		}
	}
	messages, err := adapter.ParseInbound(ctx, verified)
	if err != nil {
		return &WebhookResponse{Status: http.StatusBadRequest, ContentType: "application/json", Body: []byte(`{"error":"invalid_payload"}`)}
	}
	for _, message := range messages {
		if err := m.deliver(ctx, message); err != nil {
			m.logger.Warn("bot inbound delivery failed",
				"platform", adapter.Platform(),
				"application_id", adapter.Config().ApplicationID,
				"message_id", message.MessageID,
				"error", err,
			)
			return &WebhookResponse{Status: http.StatusBadGateway, ContentType: "application/json", Body: []byte(`{"error":"delivery_failed"}`)}
		}
	}
	return &WebhookResponse{Status: http.StatusOK, ContentType: "application/json", Body: []byte(`{"ok":true}`)}
}

// WriteWebhookResponse writes a WebhookResponse to w.
func WriteWebhookResponse(w http.ResponseWriter, response *WebhookResponse) {
	if response == nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	contentType := response.ContentType
	if contentType == "" {
		contentType = "application/json"
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(response.Status)
	if len(response.Body) > 0 {
		_, _ = w.Write(response.Body)
	}
}

// RegisterRoutes mounts the baseline-compatible platform webhook routes:
// POST /api/agent/webhooks/{platform} and
// POST /api/agent/webhooks/{platform}/{applicationID}.
func (m *Manager) RegisterRoutes(mux *http.ServeMux) {
	if mux == nil {
		return
	}
	handle := func(w http.ResponseWriter, req *http.Request) {
		platform := req.PathValue("platform")
		appID := req.PathValue("appID")
		if appID == "" {
			// Older platforms may post to a single configured application.
			if adapter, err := m.Adapter(platform, ""); err == nil {
				appID = adapter.Config().ApplicationID
			}
		}
		WriteWebhookResponse(w, m.HandleWebhook(req.Context(), platform, appID, req))
	}
	mux.HandleFunc("POST /api/agent/webhooks/{platform}/{appID}", handle)
	mux.HandleFunc("POST /api/agent/webhooks/{platform}", handle)
}

// ReadBodyAndRestore reads req.Body and restores it for subsequent consumers.
func ReadBodyAndRestore(req *http.Request) ([]byte, error) {
	if req == nil || req.Body == nil {
		return nil, io.EOF
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxWebhookBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxWebhookBodyBytes {
		return nil, fmt.Errorf("%w: body is too large", ErrBadWebhook)
	}
	req.Body = io.NopCloser(strings.NewReader(string(body)))
	return body, nil
}

// DecodeRawJSON keeps raw payloads valid JSON in results.
func DecodeRawJSON(raw []byte) json.RawMessage {
	if !json.Valid(raw) {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}
