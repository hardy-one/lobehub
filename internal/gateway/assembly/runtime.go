package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc"

	gatewayv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/gateway/v1"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	gatewayauth "github.com/hardy-one/lobehub-native/internal/gateway/auth"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
	"github.com/hardy-one/lobehub-native/internal/gateway/eventbus"
	"github.com/hardy-one/lobehub-native/internal/gateway/llmrelay"
	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
	platformrelay "github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay"
)

type options struct {
	logger *slog.Logger
	now    func() time.Time
}

// Option customizes the gateway runtime.
type Option func(*options)

// WithLogger sets the gateway's structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithClock injects the clock used by authn, device presence, and event frames.
func WithClock(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// Runtime is one assembled lobe-gateway process. It owns the database pool,
// Redis manager, event hub, device registry, and graceful-shutdown lifecycle.
type Runtime struct {
	cfg     Config
	handler http.Handler

	sqlDB        *sql.DB
	pool         *postgres.Pool
	redisManager *platformredis.Manager
	eventStore   *eventstream.Store
	hub          *eventbus.Hub
	registry     *device.Registry
	grpcService  *device.GRPCService
	auth         *gatewayauth.Wiring
	logger       *slog.Logger

	closeOnce sync.Once
	closeErr  error
}

// New validates cfg and wires the complete gateway data plane.
func New(ctx context.Context, cfg Config, opts ...Option) (*Runtime, error) {
	resolved := options{logger: slog.Default(), now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	if resolved.logger == nil {
		resolved.logger = slog.Default()
	}
	if resolved.now == nil {
		resolved.now = time.Now
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: cfg.databaseURL})
	if err != nil {
		return nil, fmt.Errorf("gateway assembly: connect PostgreSQL: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool.Pool)
	cleanup := func() {
		_ = sqlDB.Close()
		pool.Close()
	}

	httpAuth, err := gatewayauth.New(gatewayauth.Config{
		DB:               sqlDB,
		Clock:            resolved.now,
		KeyVaultsSecrets: cfg.keyVaults,
		GateKeeper:       cfg.gateKeeper,
		JWKS:             cfg.jwks,
		OIDCIssuer:       cfg.OIDCIssuer,
		OIDCAudiences:    cfg.OIDCAudiences,
		EnableOIDC:       cfg.EnableOIDC,
		CookiePrefix:     cfg.CookiePrefix,
		CookieSecure:     cfg.CookieSecure,
		TrustedProxies:   cfg.TrustedProxies,
		Webhooks: gatewayauth.WebhookVerifiers(gatewayauth.WebhookSecrets{
			Standard:                cfg.WebhookSecrets.Standard,
			LobeHub:                 cfg.WebhookSecrets.LobeHub,
			SlackSigningSecret:      cfg.WebhookSecrets.SlackSigningSecret,
			FeishuVerificationToken: cfg.WebhookSecrets.FeishuVerificationToken,
			FeishuAppSecret:         cfg.WebhookSecrets.FeishuAppSecret,
			FeishuEncryptKey:        cfg.WebhookSecrets.FeishuEncryptKey,
			DingTalkClientSecret:    cfg.WebhookSecrets.DingTalkClientSecret,
			WeComSecret:             cfg.WebhookSecrets.WeComSecret,
			TelegramSecretToken:     cfg.WebhookSecrets.TelegramSecretToken,
			LineChannelSecret:       cfg.WebhookSecrets.LineChannelSecret,
			QQClientSecret:          cfg.WebhookSecrets.QQClientSecret,
			DiscordPublicKeyHex:     cfg.WebhookSecrets.DiscordPublicKeyHex,
			WeChatServiceToken:      cfg.WebhookSecrets.WeChatServiceToken,
			Clock:                   resolved.now,
		}),
		EnableInternal: cfg.jwks != nil,
	})
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("gateway assembly: wire authentication: %w", err)
	}

	redisManager := platformredis.NewManager(cfg.redisConfig)
	eventStore, err := eventstream.NewStore(redisManager, eventstream.WithClock(resolved.now))
	if err != nil {
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create event store: %w", err)
	}
	hub, err := eventbus.NewHub(
		eventStore,
		eventbus.WithLogger(resolved.logger),
		eventbus.WithSubscriberQueue(cfg.SubscriberQueue),
	)
	if err != nil {
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create event hub: %w", err)
	}

	relayStore, err := platformrelay.NewStore(redisManager)
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create LLM relay store: %w", err)
	}
	relayHandler, err := llmrelay.NewHandler(relayStore, &authn.LLMRelayLeaseVerifier{
		Secrets: []string{cfg.keyVaults.Active, cfg.keyVaults.Fallback},
		Clock:   resolved.now,
	})
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create LLM relay handler: %w", err)
	}

	registry := device.NewRegistry(device.WithRegistryClock(resolved.now))
	tickets, err := device.NewTicketService(redisManager)
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create device ticket service: %w", err)
	}
	deviceAuth := &device.Authenticator{
		APIKeys: httpAuth.Authenticator.APIKeys,
		OIDC:    httpAuth.Authenticator.OIDC,
		JWKS:    cfg.jwks,
		Tickets: tickets,
		Clock:   resolved.now,
	}
	if cfg.jwks != nil {
		deviceAuth.ManagedDevice = &authn.ManagedDeviceVerifier{
			Keys: cfg.jwks,
			Now:  resolved.now,
		}
	}
	wsHandler, err := device.NewWSHandler(
		deviceAuth,
		registry,
		device.WithWSLogger(resolved.logger),
		device.WithWSQueueSize(32),
	)
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create device WebSocket handler: %w", err)
	}
	grpcService, err := device.NewGRPCService(deviceAuth, registry, device.TunnelOptions{
		Logger: resolved.logger,
	})
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create device gRPC service: %w", err)
	}
	deviceAPI, err := device.NewAPI(
		registry,
		device.WithHTTPAuthenticator(func(
			ctx context.Context,
			req *http.Request,
		) (device.RequestActor, error) {
			actor, authErr := httpAuth.AuthenticateHTTP(ctx, req)
			if authErr != nil || actor == nil {
				return device.RequestActor{}, authErr
			}
			return device.RequestActor{
				UserID:      actor.UserID(),
				WorkspaceID: actor.WorkspaceID(),
			}, nil
		}),
		device.WithAuthorizer(device.NewIntegrationAuthorizer(sqlDB)),
		device.WithTicketIssuer(tickets),
		device.WithAPILogger(resolved.logger),
	)
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create device API: %w", err)
	}
	eventHTTP, err := eventbus.NewHTTPHandler(
		hub,
		eventbus.WithAuthenticator(httpAuth.AuthenticateHTTP),
		eventbus.WithAuthorizer(&eventbus.StreamAuthorizer{Workspace: httpAuth.Workspace}),
		eventbus.WithStreamInfoStore(eventStore),
		eventbus.WithHTTPLogger(resolved.logger),
		eventbus.WithHeartbeatInterval(cfg.HeartbeatInterval),
		eventbus.WithWSReadLimit(cfg.WSReadLimit),
	)
	if err != nil {
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create event handlers: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler)
	mux.HandleFunc("GET /readyz", readyHandler(sqlDB, eventStore))
	mux.HandleFunc("GET /events/ws", eventHTTP.ServeWS)
	mux.HandleFunc("GET /events/{streamID}", eventHTTP.ServeSSE)
	mux.HandleFunc("GET /events/{streamID}/ws", eventHTTP.ServeWS)
	mux.Handle("GET /ws", wsHandler)
	mux.HandleFunc("GET /llm-relay/{callID}/payload", relayHandler.Payload)
	mux.HandleFunc("POST /llm-relay/{callID}/chunks", relayHandler.Chunks)
	mux.HandleFunc("GET /api/agent/llm-relay/{callID}/payload", relayHandler.Payload)
	mux.HandleFunc("POST /api/agent/llm-relay/{callID}/chunks", relayHandler.Chunks)
	deviceAPI.Register(mux)

	handler := middleware.AccessLog(
		middleware.Recover(
			middleware.RequestMeta(mux),
			middleware.RecoverConfig{Logger: resolved.logger},
		),
		middleware.AccessLogConfig{Logger: resolved.logger, Clock: resolved.now},
	)

	resolved.logger.Info("lobe-gateway runtime assembled",
		"addr", cfg.Addr,
		"grpc_addr", cfg.GRPCAddr,
		"heartbeat", cfg.HeartbeatInterval.String(),
		"subscriber_queue", cfg.SubscriberQueue,
		"browser_session", "enabled",
		"oidc", cfg.EnableOIDC,
		"managed_device_tunnel", true,
		"llm_relay", true,
		"shutdown_timeout", cfg.ShutdownTimeout.String(),
	)

	return &Runtime{
		cfg:          cfg,
		handler:      handler,
		sqlDB:        sqlDB,
		pool:         pool,
		redisManager: redisManager,
		eventStore:   eventStore,
		hub:          hub,
		registry:     registry,
		grpcService:  grpcService,
		auth:         httpAuth,
		logger:       resolved.logger,
	}, nil
}

// Handler returns the composed HTTP handler.
func (r *Runtime) Handler() http.Handler {
	if r == nil || r.handler == nil {
		return http.NotFoundHandler()
	}
	return r.handler
}

// Readiness reports whether the database and Redis are reachable.
func (r *Runtime) Ready(ctx context.Context) error {
	if r == nil || r.sqlDB == nil || r.eventStore == nil {
		return errors.New("gateway: runtime is not configured")
	}
	if err := r.sqlDB.PingContext(ctx); err != nil {
		return fmt.Errorf("gateway: PostgreSQL readiness: %w", err)
	}
	if err := r.eventStore.Ping(ctx); err != nil {
		return fmt.Errorf("gateway: Redis readiness: %w", err)
	}
	return nil
}

// RegisterGRPC registers the device tunnel service on an existing gRPC server
// (used by the runtime server and bufconn tests).
func (r *Runtime) RegisterGRPC(server grpc.ServiceRegistrar) {
	if r == nil || r.grpcService == nil || server == nil {
		return
	}
	gatewayv1.RegisterDeviceGatewayServiceServer(server, r.grpcService)
}

// VerifyWebhook runs the configured platform verifier. Bot Gateway (L4B-2)
// consumes this method instead of rebuilding authn verifiers.
func (r *Runtime) VerifyWebhook(
	ctx context.Context,
	platform string,
	req *http.Request,
) (*authn.WebhookResult, error) {
	if r == nil || r.auth == nil {
		return nil, authn.ErrMisconfigured
	}
	return r.auth.VerifyWebhook(ctx, platform, req)
}

// HTTPServer builds the gateway HTTP server with bounded header/body timeouts.
func (r *Runtime) HTTPServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           r.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

// Serve runs HTTP and gRPC until ctx is canceled or a listener fails. A nil
// grpcLn runs HTTP only, which is useful for focused tests.
func (r *Runtime) Serve(ctx context.Context, httpLn net.Listener, grpcLn net.Listener) error {
	if r == nil || httpLn == nil {
		return errors.New("gateway assembly: runtime and HTTP listener are required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	httpSrv := r.HTTPServer(httpLn.Addr().String())
	httpErr := make(chan error, 1)
	go func() { httpErr <- httpSrv.Serve(httpLn) }()

	var grpcSrv *grpc.Server
	grpcErr := make(chan error, 1)
	if grpcLn != nil {
		grpcSrv = grpc.NewServer()
		r.RegisterGRPC(grpcSrv)
		go func() { grpcErr <- grpcSrv.Serve(grpcLn) }()
	}

	var firstErr error
	httpFinished := false
	grpcFinished := false
	select {
	case <-ctx.Done():
	case err := <-httpErr:
		httpFinished = true
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			firstErr = err
		}
	case err := <-grpcErr:
		grpcFinished = true
		if err != nil && !errors.Is(err, grpc.ErrServerStopped) && !errors.Is(err, net.ErrClosed) {
			firstErr = err
		}
	}

	_ = r.hub.Close()
	r.registry.CloseAll(device.ErrClosed)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), r.cfg.ShutdownTimeout)
	defer cancel()
	shutdownErr := httpSrv.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		_ = httpSrv.Close()
	}
	if grpcSrv != nil && !grpcFinished {
		stopped := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-shutdownCtx.Done():
			grpcSrv.Stop()
			shutdownErr = errors.Join(shutdownErr, shutdownCtx.Err())
		}
	}
	if !httpFinished {
		if err := <-httpErr; err != nil &&
			!errors.Is(err, http.ErrServerClosed) &&
			!errors.Is(err, net.ErrClosed) {
			shutdownErr = errors.Join(shutdownErr, err)
		}
	}
	if grpcSrv != nil && !grpcFinished {
		if err := <-grpcErr; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			shutdownErr = errors.Join(shutdownErr, err)
		}
	}
	return errors.Join(firstErr, shutdownErr, r.Close())
}

// Close stops background readers, closes every tunnel, and releases database
// and Redis resources. It is idempotent.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		var errs []error
		if r.hub != nil {
			errs = append(errs, r.hub.Close())
		}
		if r.registry != nil {
			r.registry.CloseAll(device.ErrClosed)
		}
		if r.sqlDB != nil {
			if err := r.sqlDB.Close(); err != nil {
				errs = append(errs, fmt.Errorf("gateway: close database/sql handle: %w", err))
			}
		}
		if r.pool != nil {
			r.pool.Close()
		}
		if r.redisManager != nil {
			if err := r.redisManager.Close(); err != nil {
				errs = append(errs, fmt.Errorf("gateway: close Redis manager: %w", err))
			}
		}
		r.closeErr = errors.Join(errs...)
	})
	return r.closeErr
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	writeHealthJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func readyHandler(sqlDB *sql.DB, eventStore *eventstream.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := sqlDB.PingContext(ctx); err != nil {
			writeHealthJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "unavailable",
				"error":  "postgres",
			})
			return
		}
		if err := eventStore.Ping(ctx); err != nil {
			writeHealthJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "unavailable",
				"error":  "redis",
			})
			return
		}
		writeHealthJSON(w, http.StatusOK, map[string]any{
			"status":   "ready",
			"postgres": true,
			"redis":    true,
		})
	}
}

func writeHealthJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
