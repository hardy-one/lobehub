package assembly

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/stdlib"

	agentapi "github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/runtimebridge"
	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	conversationapi "github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	identityapi "github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	identityapp "github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	identitystore "github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	integration "github.com/hardy-one/lobehub-native/internal/domain/integration"
	integrationapi "github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	integrationapp "github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	tools "github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	knowledgeapi "github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	modelapi "github.com/hardy-one/lobehub-native/internal/domain/model/api"
	modelapp "github.com/hardy-one/lobehub-native/internal/domain/model/app"
	tracing "github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	modelstore "github.com/hardy-one/lobehub-native/internal/domain/model/store"
	workspaceapi "github.com/hardy-one/lobehub-native/internal/domain/workspace/api"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
	edgeapp "github.com/hardy-one/lobehub-native/internal/edge/app"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/postgres"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink"
)

type options struct {
	logger                   *slog.Logger
	now                      func() time.Time
	extraRoutes              []edgeapp.Route
	authenticator            edgeserver.Authenticator
	observer                 middleware.Observer
	rateLimit                edgeserver.RateLimitOptions
	extraServices            []edgeserver.ServiceFactory
	interventionResolvedHook app.InterventionResolvedHook
	interventionCancelHook   app.InterventionCancelledHook

	agentInvoker    runtimebridge.Invoker
	skillRunner     integrationwiring.SkillRunner
	agentMarket     agentwiring.MarketToolSearcher
	skillMarket     integrationwiring.SkillMarket
	credsOAuth      agentwiring.CredsOAuthConnector
	liteXMLEditor   agentwiring.LiteXMLNodeEditor
	a2uiSandbox     toolswiring.A2UISandbox
	auvDispatcher   toolswiring.AUVDeviceDispatcher
	artboardBlobs   workspacewiring.ArtboardBlobStore
	canvasBlobs     workspacewiring.CanvasBlobStore
	canvasGuide     workspacewiring.CanvasGuideSource
	canvasValidator workspacewiring.CanvasProjectValidator
	localBlobDir    string
}

// Option customizes New.
type Option func(*options)

// WithLogger sets the startup/operational logger. A nil logger keeps
// slog.Default().
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithClock injects the clock used by API key expiry/last-used and service
// timestamps.
func WithClock(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// WithExtraRoutes mounts additional exact-path handlers through edge/app.
// Production passes none; the option keeps the app layer's extension point
// wired without claiming any delivered REST route.
func WithExtraRoutes(routes ...edgeapp.Route) Option {
	copied := append([]edgeapp.Route(nil), routes...)
	return func(o *options) {
		o.extraRoutes = copied
	}
}

// WithAuthenticator overrides the authenticator built from Config. It is an
// advanced seam for tests and future session/OIDC wiring; production passes
// none and keeps the API-key authenticator built by New. A nil value keeps
// the default.
func WithAuthenticator(authenticator edgeserver.Authenticator) Option {
	return func(o *options) {
		if authenticator != nil {
			o.authenticator = authenticator
		}
	}
}

// WithObserver registers the per-request access observer used by the edge
// middleware chain.
func WithObserver(observer middleware.Observer) Option {
	return func(o *options) {
		o.observer = observer
	}
}

// WithRateLimit configures the edge rate limiter. The zero value keeps the
// middleware's conservative default limiter (50 req/s, burst 100).
func WithRateLimit(opts edgeserver.RateLimitOptions) Option {
	return func(o *options) {
		o.rateLimit = opts
	}
}

// WithServices appends extra ConnectRPC service factories to the mounted
// service list. Production passes none; the option keeps the edge server's
// extension point reachable from tests and future wiring.
func WithServices(factories ...edgeserver.ServiceFactory) Option {
	copied := append([]edgeserver.ServiceFactory(nil), factories...)
	return func(o *options) {
		o.extraServices = append(o.extraServices, copied...)
	}
}

// WithInterventionResolvedHook wires the AgentRuntime continuation hook fired
// by InterventionService.ResolveInterventionBatch after commit.
func WithInterventionResolvedHook(hook app.InterventionResolvedHook) Option {
	return func(o *options) {
		o.interventionResolvedHook = hook
	}
}

// WithInterventionCancelledHook wires the cancellation continuation hook.
func WithInterventionCancelledHook(hook app.InterventionCancelledHook) Option {
	return func(o *options) {
		o.interventionCancelHook = hook
	}
}

// Runtime is an assembled lobe-core process. It owns the PostgreSQL pool and
// database/sql handle created by New and is safe for concurrent HTTP use.
type Runtime struct {
	cfg          Config
	handler      http.Handler
	servicePaths []string
	sqlDB        *sql.DB
	pool         *postgres.Pool
	redisManager *platformredis.Manager
	toolRegistry *tools.Registry
	internalAuth *authn.HeteroOperationVerifier
	opLiveness   authn.OperationLivenessPort
	agentInvoker runtimebridge.Invoker

	closeOnce sync.Once
	closeErr  error
}

// New validates cfg, connects to PostgreSQL, wires authn and every delivered
// ConnectRPC service, and composes the edge HTTP app.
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
		return nil, fmt.Errorf("assembly: connect PostgreSQL: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool.Pool)
	cleanup := func() {
		_ = sqlDB.Close()
		pool.Close()
	}

	gateKeeper, err := newKeyVaultsGateKeeper(cfg)
	if err != nil {
		cleanup()
		return nil, err
	}

	var authenticator edgeserver.Authenticator
	var resolver *authn.EdgeResolver
	if resolved.authenticator != nil {
		authenticator = resolved.authenticator
		resolver, err = buildEdgeResolver(cfg)
	} else {
		authenticator, resolver, err = buildAuthenticator(cfg, sqlDB, resolved.now)
	}
	if err != nil {
		cleanup()
		return nil, err
	}

	tracingStore, err := newTracingStore(cfg)
	if err != nil {
		cleanup()
		return nil, err
	}
	tracingService, err := tracing.NewService(
		modelstore.NewTracingRepository(pool.Pool),
		tracingStore,
		resolved.logger,
	)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("assembly: create LLM tracing service: %w", err)
	}

	cipher, err := integrationapp.NewKeyVaultCipher(gateKeeper)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("assembly: create integration secret cipher: %w", err)
	}

	if resolved.localBlobDir != "" {
		blobs, blobErr := workspacewiring.NewLocalFileBlobStore(resolved.localBlobDir)
		if blobErr != nil {
			cleanup()
			return nil, fmt.Errorf("assembly: configure local blob store: %w", blobErr)
		}
		if resolved.artboardBlobs == nil {
			resolved.artboardBlobs = blobs
		}
		if resolved.canvasBlobs == nil {
			resolved.canvasBlobs = blobs
		}
	}

	toolRegistry, err := buildToolRegistry(sqlDB, resolved.now, resolved.toolRuntime())
	if err != nil {
		cleanup()
		return nil, err
	}

	redisManager := platformredis.NewManager(platformredis.ConfigFromEnv())
	edgeServer, err := buildEdgeServer(
		sqlDB,
		cfg,
		gateKeeper,
		authenticator,
		resolver,
		tracingService,
		cipher,
		resolved.now,
		resolved.logger,
		resolved.observer,
		resolved.rateLimit,
		resolved.extraServices,
		redisManager,
		resolved.interventionResolvedHook,
		resolved.interventionCancelHook,
	)
	if err != nil {
		_ = redisManager.Close()
		cleanup()
		return nil, err
	}

	keyVaults := crypto.KeyVaultsSecrets{
		Active:   cfg.keyVaultsSecret,
		Fallback: cfg.keyVaultsFallbackSecret,
	}
	comfyUIHandler, err := createimagecomfyui.New(createimagecomfyui.Options{
		Authenticator:    authenticator,
		EdgeResolver:     resolver,
		KeyVaultsSecrets: &keyVaults,
		Now:              resolved.now,
		Logger:           resolved.logger,
	})
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("assembly: build ComfyUI webapi handler: %w", err)
	}

	edgeApp, err := edgeapp.New(edgeapp.Options{
		ConnectHandler: edgeServer.Handler(),
		ComfyUIWebAPI:  comfyUIHandler,
		ExtraRoutes:    resolved.extraRoutes,
	})
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("assembly: build edge HTTP app: %w", err)
	}

	resolved.logger.Info("lobe-core runtime assembled",
		"addr", cfg.Addr,
		"tracing_store", cfg.TracingStoreMode,
		"authn", "api_key+internal_operation",
		"browser_session", "disabled",
		"oidc", "disabled",
		"key_vaults", "enabled",
		"comfyui_webapi", true,
		"tier1_tools", len(toolRegistry.Identifiers()),
		"extra_routes", len(resolved.extraRoutes),
		"shutdown_timeout", cfg.ShutdownTimeout.String(),
	)

	var internalVerifier *authn.HeteroOperationVerifier
	if cfg.internalJWKS != nil {
		internalVerifier = &authn.HeteroOperationVerifier{Keys: cfg.internalJWKS, Now: resolved.now}
	}
	liveness, _ := authnstore.NewOperationLivenessStore(sqlDB)
	return &Runtime{
		cfg:          cfg,
		handler:      edgeApp.Handler(),
		servicePaths: edgeServer.ServicePaths(),
		sqlDB:        sqlDB,
		pool:         pool,
		redisManager: redisManager,
		toolRegistry: toolRegistry,
		internalAuth: internalVerifier,
		opLiveness:   liveness,
		agentInvoker: resolved.agentInvoker,
	}, nil
}

// AgentInvoker returns the runtime invoker injected through WithAgentInvoker,
// or nil when callAgent/group dispatch are fail-closed.
func (r *Runtime) AgentInvoker() runtimebridge.Invoker {
	if r == nil {
		return nil
	}
	return r.agentInvoker
}

// Handler returns the composed edge HTTP handler.
func (r *Runtime) Handler() http.Handler {
	if r == nil || r.handler == nil {
		return http.NotFoundHandler()
	}
	return r.handler
}

// TracingStoreMode reports the selected LLM tracing payload store mode.
func (r *Runtime) TracingStoreMode() string {
	if r == nil {
		return ""
	}
	return r.cfg.TracingStoreMode
}

// ServicePaths returns the sorted ConnectRPC service paths mounted on the
// assembled edge server. The returned slice is a copy.
func (r *Runtime) ServicePaths() []string {
	if r == nil {
		return nil
	}
	return append([]string(nil), r.servicePaths...)
}

// ToolRegistry returns the assembled Tier 1 builtin tool registry for
// AgentRuntime and other in-process callers. The returned registry is shared
// by the Runtime and is safe for concurrent use.
func (r *Runtime) ToolRegistry() *tools.Registry {
	if r == nil {
		return nil
	}
	return r.toolRegistry
}

// InternalVerifier returns the assembled HeteroOperationVerifier when
// LOBE_INTERNAL_JWKS is configured, or nil otherwise.
func (r *Runtime) InternalVerifier() *authn.HeteroOperationVerifier {
	if r == nil {
		return nil
	}
	return r.internalAuth
}

// OperationLiveness returns the agent_operations-backed liveness port used by
// operation-token route authorization.
func (r *Runtime) OperationLiveness() authn.OperationLivenessPort {
	if r == nil {
		return nil
	}
	return r.opLiveness
}

// HTTPServer builds the edge HTTP server for addr with the app timeouts.
func (r *Runtime) HTTPServer(addr string) *http.Server {
	return edgeapp.NewHTTPServer(addr, r.Handler())
}

// Serve serves on ln until ctx is canceled or the server fails. Cancellation
// triggers graceful HTTP shutdown bounded by Config.ShutdownTimeout, then
// closes PostgreSQL resources.
func (r *Runtime) Serve(ctx context.Context, ln net.Listener) error {
	if r == nil || ln == nil {
		return errors.New("assembly: runtime and listener are required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	srv := r.HTTPServer(ln.Addr().String())
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), r.cfg.ShutdownTimeout)
		defer cancel()

		shutdownFailure := srv.Shutdown(shutdownCtx)
		if shutdownFailure != nil {
			_ = srv.Close()
		}
		_ = ln.Close()
		if err := <-serveErr; err != nil &&
			!errors.Is(err, http.ErrServerClosed) &&
			!errors.Is(err, net.ErrClosed) {
			shutdownFailure = errors.Join(shutdownFailure, err)
		}
		return errors.Join(shutdownFailure, r.Close())
	case err := <-serveErr:
		closeErr := r.Close()
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return closeErr
		}
		return errors.Join(err, closeErr)
	}
}

// Close closes the database/sql handle and underlying pgx pool. It is
// idempotent; closing the derived *sql.DB does not close the pool, so both are
// closed explicitly.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		var errs []error
		if r.sqlDB != nil {
			if err := r.sqlDB.Close(); err != nil {
				errs = append(errs, fmt.Errorf("assembly: close database/sql handle: %w", err))
			}
		}
		if r.pool != nil {
			r.pool.Close()
		}
		if r.redisManager != nil {
			if err := r.redisManager.Close(); err != nil {
				errs = append(errs, fmt.Errorf("assembly: close redis manager: %w", err))
			}
		}
		r.closeErr = errors.Join(errs...)
	})
	return r.closeErr
}

func buildAuthenticator(
	cfg Config,
	db *sql.DB,
	now func() time.Time,
) (*authn.Authenticator, *authn.EdgeResolver, error) {
	apiKeyStore, err := authnstore.NewAPIKeyStore(
		db,
		authnstore.WithClock(now),
		authnstore.WithHashSecrets(cfg.keyVaultsSecret, cfg.keyVaultsFallbackSecret),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("assembly: create API key store: %w", err)
	}
	workspaceAccess, err := authnstore.NewWorkspaceAccess(db)
	if err != nil {
		return nil, nil, fmt.Errorf("assembly: create workspace access store: %w", err)
	}
	resolver, err := buildEdgeResolver(cfg)
	if err != nil {
		return nil, nil, err
	}

	authenticator := &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store:     apiKeyStore,
			LastUsed:  apiKeyStore,
			Workspace: workspaceAccess,
			Clock:     now,
		},
	}
	if cfg.internalJWKS != nil {
		authenticator.Internal = &authn.HeteroOperationVerifier{
			Keys: cfg.internalJWKS,
			Now:  now,
		}
	}
	return authenticator, resolver, nil
}

func buildEdgeResolver(cfg Config) (*authn.EdgeResolver, error) {
	proxyConfig, err := authn.NewTrustedProxyConfig(cfg.TrustedProxies...)
	if err != nil {
		return nil, configError(
			EnvTrustedProxies,
			"must be a comma-separated list of IP addresses or CIDR ranges",
		)
	}
	return &authn.EdgeResolver{Proxies: proxyConfig}, nil
}

func newTracingStore(cfg Config) (tracing.TracingStore, error) {
	switch cfg.TracingStoreMode {
	case TracingStoreS3:
		store, err := tracing.NewS3TracingStoreFromEnv()
		if err != nil {
			return nil, fmt.Errorf("assembly: configure S3 tracing payload store: %w", err)
		}
		return store, nil
	case TracingStoreFile:
		store, err := tracing.NewFileTracingStore(cfg.TracingDir)
		if err != nil {
			return nil, fmt.Errorf("assembly: configure file tracing payload store: %w", err)
		}
		return store, nil
	case TracingStoreDisabled:
		return nil, nil
	default:
		return nil, configError("TracingStoreMode", "must be s3, file, or disabled")
	}
}

type connectHandler interface {
	Handler(opts ...connect.HandlerOption) (string, http.Handler)
}

func serviceFactory(handler connectHandler) edgeserver.ServiceFactory {
	return func(opts ...connect.HandlerOption) (string, http.Handler) {
		return handler.Handler(opts...)
	}
}
func serviceHandlerFactory(
	fn func(opts ...connect.HandlerOption) (string, http.Handler),
) edgeserver.ServiceFactory {
	return func(opts ...connect.HandlerOption) (string, http.Handler) {
		return fn(opts...)
	}
}

func buildEdgeServer(
	db *sql.DB,
	cfg Config,
	gateKeeper *crypto.KeyVaultsGateKeeper,
	authenticator edgeserver.Authenticator,
	resolver edgeserver.EdgeResolver,
	tracingService modelapi.Service,
	cipher integration.SecretCipher,
	now func() time.Time,
	logger *slog.Logger,
	observer middleware.Observer,
	rateLimit edgeserver.RateLimitOptions,
	extraServices []edgeserver.ServiceFactory,
	redisManager *platformredis.Manager,
	interventionResolvedHook app.InterventionResolvedHook,
	interventionCancelHook app.InterventionCancelledHook,
) (*edgeserver.Server, error) {
	identityService := identityapp.NewResourcePermissionService(db, identityapp.WithClock(now))
	apiKeyService := identityapp.NewAPIKeyService(
		db,
		identityapp.WithAPIKeyHashSecrets(cfg.keyVaultsSecret, cfg.keyVaultsFallbackSecret),
		identityapp.WithAPIKeyGateKeeper(gateKeeper),
		identityapp.WithAPIKeyClock(now),
	)
	authService := identityapp.NewAuthService(db, identityapp.WithAuthClock(now))
	integrationOpts := []integrationapi.HandlerOption{
		integrationapi.WithClock(now),
		integrationapi.WithSecretCipher(cipher),
	}
	if redisManager != nil && redisManager.Config().Enabled() {
		elicitationService := mcp.NewElicitationService(mcp.ElicitationServiceOptions{
			Store:          integrationapp.NewRedisMCPElicitationStore(redisManager),
			Now:            now,
			DefaultTimeout: mcp.DefaultElicitationTimeout,
		})
		integrationOpts = append(integrationOpts,
			integrationapi.WithMCPElicitationService(elicitationService),
			integrationapi.WithMCPElicitationTimeout(mcp.DefaultElicitationTimeout),
			integrationapi.WithMessengerLinkTokenStore(
				messengerlink.New(redisManager, messengerlink.WithClock(now)),
			),
		)
	}
	projectHandler := workspaceapi.NewProjectHandler(db, workspaceapp.WithClock(now))
	projectOpsHandler := workspaceapi.NewProjectOpsHandler(db, workspaceapp.WithClock(now))
	knowledgeBaseHandler := knowledgeapi.NewKnowledgeBaseHandler(db)
	modelCatalogService := modelapp.NewCatalogService(
		db,
		modelapp.WithCatalogClock(now),
		modelapp.WithCatalogGateKeeper(gateKeeper),
		modelapp.WithCatalogLogger(logger),
	)
	modelGenerationService := modelapp.NewGenerationService(
		db,
		modelapp.WithGenerationClock(now),
	)
	modelUsageService := modelapp.NewUsageService(
		db,
		modelapp.WithUsageClock(now),
	)
	knowledgeTrashOptions := make([]knowledgewiring.TrashPortOption, 0, 1)
	agentTrashOptions := make([]agentwiring.TrashPortOption, 0, 1)
	agentHandlerOptions := []agentapi.HandlerOption{
		agentapi.WithClock(now),
		agentapi.WithSecretCipher(cipher),
		agentapi.WithInterventionResolvedHook(interventionResolvedHook),
		agentapi.WithInterventionCancelledHook(interventionCancelHook),
	}
	if objectStorage, err := knowledgewiring.NewS3ObjectStorageFromEnv(); err == nil {
		knowledgeTrashOptions = append(knowledgeTrashOptions, knowledgewiring.WithTrashObjectStorage(objectStorage))
		objectDeleter := knowledgewiring.NewFileObjectDeleter(objectStorage)
		agentTrashOptions = append(agentTrashOptions, agentwiring.WithTrashObjectDeleter(objectDeleter))
		agentHandlerOptions = append(agentHandlerOptions, agentapi.WithObjectDeleter(objectDeleter))
	}
	trashHandler := conversationapi.NewTrashHandler(
		db,
		conversationapi.WithTrashPortFactory(agentwiring.NewTrashPortFactory(db, agentTrashOptions...)),
		conversationapi.WithTrashPortFactory(knowledgewiring.NewTrashPortFactory(db, knowledgeTrashOptions...)),
		conversationapi.WithTrashPortFactory(conversationwiring.NewChannelTrashPortFactory(db)),
	)

	services := []edgeserver.ServiceFactory{
		serviceFactory(modelapi.NewModelHandler(modelCatalogService)),
		serviceFactory(modelapi.NewGenerationHandler(modelGenerationService)),
		serviceFactory(modelapi.NewUsageHandler(modelUsageService)),
		serviceFactory(identityapi.NewSessionHandler(db)),
		serviceFactory(identityapi.NewApiKeyHandlerWithService(apiKeyService)),
		serviceFactory(identityapi.NewAuthHandlerWithService(authService, identityapi.WithAuthHandlerClock(now))),
		serviceFactory(identityapi.NewNotificationHandler(
			db,
			identityapp.WithNotificationClock(now),
		)),
		serviceFactory(identityapi.NewOauthAppHandler(
			db,
			identityapp.WithOAuthAppClock(now),
			identityapp.WithOAuthAppGateKeeper(gateKeeper),
		)),
		serviceFactory(identityapi.NewOauthHandoffHandler(
			db,
			identityapp.WithOAuthHandoffClock(now),
		)),
		serviceFactory(identityapi.NewOauthServerHandler(
			db,
			identityapp.WithOAuthServerClock(now),
			identityapp.WithOAuthServerHashSecrets(identitystore.HashSecrets{
				Active:   cfg.keyVaultsSecret,
				Fallback: cfg.keyVaultsFallbackSecret,
			}),
		)),
		serviceFactory(identityapi.NewPushTokenHandler(
			db,
			identityapp.WithPushTokenClock(now),
		)),
		serviceFactory(identityapi.NewFavoriteHandler(
			db,
			identityapp.WithFavoriteClock(now),
		)),
		serviceFactory(identityapi.NewTransferRequestHandler(
			db,
			identityapp.WithTransferRequestClock(now),
		)),
		serviceFactory(agentapi.NewAgentHandler(db, agentHandlerOptions...)),
		serviceFactory(agentapi.NewDocumentHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewShareHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewLabelHandler(db, agentapi.WithClock(now))),
		serviceFactory(conversationapi.NewConversationHandler(db)),
		serviceFactory(trashHandler),
		serviceFactory(conversationapi.NewChannelHandler(db)),
		serviceFactory(conversationapi.NewChannelOpsHandler(db)),
		serviceFactory(conversationapi.NewMeetingHandler(db)),
		serviceFactory(conversationapi.NewContactHandler(db)),
		serviceFactory(conversationapi.NewContactRequestHandler(db)),
		serviceFactory(conversationapi.NewContactTagHandler(db)),
		serviceFactory(conversationapi.NewEmojiPackHandler(db)),
		serviceFactory(workspaceapi.NewWorkspaceHandler(db)),
		serviceFactory(workspaceapi.NewAuditLogHandler(db, workspaceapp.WithClock(now))),
		serviceFactory(projectHandler),
		serviceHandlerFactory(projectHandler.WorkingDirectoryHandler),
		serviceHandlerFactory(projectOpsHandler.ReviewServiceHandler),
		serviceHandlerFactory(projectOpsHandler.SiteServiceHandler),
		serviceHandlerFactory(projectOpsHandler.AgentServiceHandler),
		serviceHandlerFactory(projectOpsHandler.ChatGroupServiceHandler),
		serviceFactory(workspaceapi.NewTaskHandler(db)),
		serviceFactory(workspaceapi.NewTaskCommentHandler(db, workspaceapp.WithTaskClock(now))),
		serviceFactory(workspaceapi.NewTaskActivityHandler(db, workspaceapp.WithTaskClock(now))),
		serviceFactory(workspaceapi.NewGoalHandler(db)),
		serviceFactory(workspaceapi.NewWorkHandler(db, workspaceapp.WithClock(now))),
		serviceFactory(agentapi.NewQuotaHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewCronJobHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewHistoryJobHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewOperationHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewInterventionHandler(db, agentapi.WithClock(now))),
		serviceFactory(agentapi.NewAgentEvalHandler(db, agentapi.WithClock(now))),
		serviceFactory(knowledgeBaseHandler),
		serviceHandlerFactory(knowledgeBaseHandler.OpsHandler),
		serviceFactory(knowledgeapi.NewDocumentCommentHandler(db, knowledgeapi.WithSocialClock(now))),
		serviceFactory(knowledgeapi.NewDocumentLikeHandler(db, knowledgeapi.WithSocialClock(now))),
		serviceFactory(knowledgeapi.NewDocumentShareHandler(db, knowledgeapi.WithSocialClock(now))),
		serviceFactory(knowledgeapi.NewFileShareHandler(db, knowledgeapi.WithSocialClock(now))),
		serviceFactory(knowledgeapi.NewUserMemoryHandler(db)),
		serviceFactory(knowledgeapi.NewExpertiseHandler(db)),
		serviceFactory(knowledgeapi.NewFileServiceHandler(
			db,
			knowledgeapi.WithFileServiceClock(now),
		)),
		serviceFactory(knowledgeapi.NewUploadServiceHandler(
			db,
			knowledgeapi.WithUploadServiceClock(now),
		)),
		serviceFactory(integrationapi.NewDeviceHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewConnectorHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewConnectorOAuthHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewConnectorToolHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewConnectorScopeHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewInboundWebhookHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewAgentBotProviderHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewSystemBotProviderHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewMessengerInstallationHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewMessengerAccountLinkHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewAgentInboxHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewPluginHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewSkillHandler(db, integrationOpts...)),
		serviceFactory(integrationapi.NewAgentMailHandler(db, integrationOpts...)),
	}
	services = append(services, extraServices...)

	edgeServer, err := edgeserver.New(edgeserver.Options{
		IdentityService: identityService,
		ModelService:    tracingService,
		Authenticator:   authenticator,
		EdgeResolver:    resolver,
		Services:        services,
		Logger:          logger,
		Observer:        observer,
		RateLimit:       rateLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: build edge ConnectRPC server: %w", err)
	}
	return edgeServer, nil
}
