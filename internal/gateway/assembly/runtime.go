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
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	gatewayv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/gateway/v1"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	gatewayauth "github.com/hardy-one/lobehub-native/internal/gateway/auth"
	"github.com/hardy-one/lobehub-native/internal/gateway/bot"
	"github.com/hardy-one/lobehub-native/internal/gateway/collab"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
	"github.com/hardy-one/lobehub-native/internal/gateway/eventbus"
	"github.com/hardy-one/lobehub-native/internal/gateway/llmrelay"
	"github.com/hardy-one/lobehub-native/internal/gateway/mcpbridge"
	gatewaytools "github.com/hardy-one/lobehub-native/internal/gateway/tools"
	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
	platformrelay "github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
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
	botGRPC      *bot.GRPCService
	botManager   *bot.Manager
	collabHub    *collab.Hub
	mcpRelay     *mcpbridge.DeviceTunnelRelay
	tier2        *gatewaytools.Bundle
	workerClient *workerclient.Client
	coreConn     *grpc.ClientConn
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

	// Bot Gateway (L4B-2): adapter manager, dynamic SQL resolver, optional
	// internal gRPC inbound sink to lobe-core, and gRPC control service.
	var coreConn *grpc.ClientConn
	var inboundSink bot.InboundSink
	if strings.TrimSpace(cfg.CoreGRPCAddr) != "" {
		coreConn, err = grpc.NewClient(cfg.CoreGRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			_ = hub.Close()
			_ = redisManager.Close()
			cleanup()
			return nil, fmt.Errorf("gateway assembly: dial core gRPC: %w", err)
		}
		inboundSink = &bot.GRPCInboundSink{Client: gatewayv1.NewBotInboundServiceClient(coreConn)}
	}
	botResolver, err := bot.NewSQLResolver(sqlDB, cfg.gateKeeper, resolved.now)
	if err != nil {
		if coreConn != nil {
			_ = coreConn.Close()
		}
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create bot resolver: %w", err)
	}
	botManager := bot.NewManager(
		bot.WithManagerLogger(resolved.logger),
		bot.WithInboundSink(inboundSink),
	)
	botManager.WithResolver(botResolver)
	botManager.Start(context.Background())
	botGRPC := bot.NewGRPCService(botManager)

	// Collab Room Proxy (L4B-2): room hub + WS + lobe-collab gRPC port.
	workerCfg, err := workerclient.ConfigFromEnv()
	if err != nil {
		_ = botManager.Close(context.Background())
		if coreConn != nil {
			_ = coreConn.Close()
		}
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: load worker client config: %w", err)
	}
	workerClient, err := workerclient.New(workerCfg)
	if err != nil {
		_ = botManager.Close(context.Background())
		if coreConn != nil {
			_ = coreConn.Close()
		}
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create worker client: %w", err)
	}
	collabMerger, err := collab.NewWorkerMerger(workerClient)
	if err != nil {
		_ = workerClient.Close()
		_ = botManager.Close(context.Background())
		if coreConn != nil {
			_ = coreConn.Close()
		}
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create collab merger: %w", err)
	}
	collabHub := collab.NewHub(
		collab.WithMerger(collabMerger),
		collab.WithAuthenticator(func(ctx context.Context, req *http.Request) (collab.Actor, error) {
			actor, authErr := httpAuth.AuthenticateHTTP(ctx, req)
			if authErr != nil || actor == nil {
				return collab.Actor{}, authErr
			}
			return collab.Actor{
				UserID:      actor.UserID(),
				WorkspaceID: actor.WorkspaceID(),
			}, nil
		}),
		collab.WithAuthorizer(collab.NewDocumentAuthorizer(sqlDB, resolved.now)),
		collab.WithLogger(resolved.logger),
		collab.WithClock(resolved.now),
	)

	// MCP device stdio relay + Tier 2/3 tool ports (real HTTP runner, device
	// relay, SSRF-safe HTTP and parked/approval service).
	mcpRelay := mcpbridge.NewDeviceTunnelRelay(&mcpbridge.RegistryCaller{Registry: registry})
	runnerCfg := gatewaytools.HTTPRunnerConfig{Now: resolved.now}
	if strings.TrimSpace(cfg.RunnerURL) != "" {
		runnerCfg.Default = &gatewaytools.RunnerEndpoint{BaseURL: cfg.RunnerURL}
	}
	tier2Bundle, err := gatewaytools.NewBundle(gatewaytools.BundleConfig{
		DeviceRegistry: registry,
		Runner:         runnerCfg,
		HTTP:           ssrf.ConfigFromEnv(),
		HTTPMaxBody:    8 << 20,
		Now:            resolved.now,
	})
	if err != nil {
		_ = collabHub.Close(context.Background())
		_ = workerClient.Close()
		_ = botManager.Close(context.Background())
		if coreConn != nil {
			_ = coreConn.Close()
		}
		_ = hub.Close()
		_ = redisManager.Close()
		cleanup()
		return nil, fmt.Errorf("gateway assembly: create Tier 2/3 tool bundle: %w", err)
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
	botManager.RegisterRoutes(mux)
	collabHub.RegisterRoutes(mux)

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
		"bot_gateway", true,
		"collab_room", true,
		"tier2_tools", len(tier2Bundle.Registry.Identifiers()),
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
		botGRPC:      botGRPC,
		botManager:   botManager,
		collabHub:    collabHub,
		mcpRelay:     mcpRelay,
		tier2:        tier2Bundle,
		workerClient: workerClient,
		coreConn:     coreConn,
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
	if r == nil || server == nil {
		return
	}
	if r.grpcService != nil {
		gatewayv1.RegisterDeviceGatewayServiceServer(server, r.grpcService)
	}
	if r.botGRPC != nil {
		gatewayv1.RegisterBotGatewayServiceServer(server, r.botGRPC)
	}
}

// BotManager exposes the assembled bot adapter manager.
func (r *Runtime) BotManager() *bot.Manager {
	if r == nil {
		return nil
	}
	return r.botManager
}

// CollabHub exposes the assembled Collab Room WS hub.
func (r *Runtime) CollabHub() *collab.Hub {
	if r == nil {
		return nil
	}
	return r.collabHub
}

// MCPRelay exposes the device stdio MCP relay.
func (r *Runtime) MCPRelay() *mcpbridge.DeviceTunnelRelay {
	if r == nil {
		return nil
	}
	return r.mcpRelay
}

// Tier2Tools exposes the assembled Tier 2/3 tool registry bundle.
func (r *Runtime) Tier2Tools() *gatewaytools.Bundle {
	if r == nil {
		return nil
	}
	return r.tier2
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
	if r.botManager != nil {
		_ = r.botManager.Close(shutdownCtx)
	}
	if r.collabHub != nil {
		_ = r.collabHub.Close(shutdownCtx)
	}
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
		if r.botManager != nil {
			errs = append(errs, r.botManager.Close(context.Background()))
		}
		if r.collabHub != nil {
			errs = append(errs, r.collabHub.Close(context.Background()))
		}
		if r.hub != nil {
			errs = append(errs, r.hub.Close())
		}
		if r.registry != nil {
			r.registry.CloseAll(device.ErrClosed)
		}
		if r.workerClient != nil {
			errs = append(errs, r.workerClient.Close())
		}
		if r.coreConn != nil {
			errs = append(errs, r.coreConn.Close())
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
