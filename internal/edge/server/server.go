package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	identityapi "github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	modelapi "github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// DefaultReadHeaderTimeout bounds how long the returned *http.Server waits
	// for request headers.
	DefaultReadHeaderTimeout = 10 * time.Second
	// DefaultIdleTimeout bounds idle keep-alive connections on the returned
	// *http.Server.
	DefaultIdleTimeout = 120 * time.Second
	// DefaultMaxHeaderBytes limits request header size on the returned
	// *http.Server.
	DefaultMaxHeaderBytes = 1 << 20
	// DefaultMaxRequestBodyBytes limits one ConnectRPC request message by
	// default. Set Options.MaxRequestBodyBytes to override; a negative value
	// falls back to Connect's unlimited default.
	DefaultMaxRequestBodyBytes = 4 << 20

	messageAuthUnavailable   = "authentication unavailable"
	messageAuthFailed        = "authentication failed"
	messageInternal          = "internal error"
	messageScopeDenied       = "API key is missing required scope"
	messageRateLimitExceeded = "rate limit exceeded"
)

// Authenticator is the edge authn port. *authn.Authenticator is the default
// adapter; the ConnectRPC surface passes authn.TransportTRPC by default.
type Authenticator interface {
	Authenticate(
		ctx context.Context,
		transport authn.Transport,
		req authn.Request,
		edge authn.EdgeInfo,
	) (*authn.AuthOutcome, error)
}

// EdgeResolver resolves trusted edge facts (client IP/geo) before authn runs.
// *authn.EdgeResolver satisfies this interface.
type EdgeResolver interface {
	Resolve(ctx context.Context, req authn.Request, peerAddr string) (authn.EdgeInfo, error)
}

// ServiceFactory builds one ConnectRPC service path and handler from the
// server's connect.HandlerOption values. Generated New<Service>Handler helpers
// and handler Handler() methods have this shape, so future services can be
// registered via Options.Services without changing Server.
type ServiceFactory func(opts ...connect.HandlerOption) (string, http.Handler)

// Options configures the edge ConnectRPC server.
type Options struct {
	// IdentityService backs lobehub.v1.identity.ResourcePermissionService.
	IdentityService identityapi.Service
	// ModelService backs lobehub.v1.model.LLMGenerationTracingService.
	ModelService modelapi.Service
	// Authenticator verifies every request before handlers run. Passing a
	// nil authenticator (or a typed nil) is rejected by New.
	Authenticator Authenticator
	// Transport selects authn request semantics. Empty defaults to
	// authn.TransportTRPC because the ConnectRPC surface replaces tRPC.
	Transport authn.Transport
	// EdgeResolver optionally resolves trusted client IP/geo. When nil,
	// authn receives a zero authn.EdgeInfo.
	EdgeResolver EdgeResolver
	// Services optionally registers additional ConnectRPC services. Each
	// factory receives the server's handler options and the resulting handler
	// is wrapped with the same authn middleware.
	Services []ServiceFactory
	// HandlerOptions are passed to generated Connect handlers (and the
	// response error writer), preserving handler error mapping and supporting
	// interceptors, codecs and compression options.
	HandlerOptions []connect.HandlerOption
	// MaxRequestBodyBytes configures connect.WithReadMaxBytes. Zero uses
	// DefaultMaxRequestBodyBytes; a negative value leaves Connect's default
	// (unlimited) in place. Explicit connect.WithReadMaxBytes in
	// HandlerOptions takes precedence because it is applied afterwards.
	MaxRequestBodyBytes int
	// ReadHeaderTimeout, IdleTimeout and MaxHeaderBytes configure HTTPServer.
	// Zero selects the package defaults; a negative value leaves the
	// http.Server field at its zero value.
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	MaxHeaderBytes    int
	// Logger receives structured access and panic-recovery logs. Nil uses
	// slog.Default().
	Logger *slog.Logger
	// Observer optionally receives one access record per completed request for
	// metrics or audit pipelines.
	Observer middleware.Observer
	// ScopeRules overrides the default API key ConnectRPC path-to-scope map.
	// Nil uses middleware.DefaultScopeRules(). The rules are cloned on New.
	ScopeRules *middleware.ScopeRules
	// RateLimit configures the per-actor in-memory token bucket. The zero
	// value keeps the conservative default enabled limiter (50 req/s, burst
	// 100). Set Disabled to turn rate limiting off.
	RateLimit RateLimitOptions
}

// RateLimitOptions configures edge rate limiting. Zero-valued fields use the
// middleware defaults.
type RateLimitOptions struct {
	// Disabled turns off rate limiting completely.
	Disabled bool
	// RatePerSecond is the sustained token refill rate per actor. Zero uses
	// middleware.DefaultRateLimitPerSecond.
	RatePerSecond float64
	// Burst is the per-actor bucket capacity. Zero uses
	// middleware.DefaultRateLimitBurst.
	Burst int
	// Clock injects time for deterministic tests.
	Clock func() time.Time
	// KeyFunc optionally overrides the limiter bucket key. Nil uses
	// middleware.DefaultRateLimitKey.
	KeyFunc middleware.RateLimitKeyFunc
}

func (o RateLimitOptions) middlewareConfig() middleware.RateLimitConfig {
	cfg := middleware.DefaultRateLimitConfig()
	if o.Disabled {
		cfg.Enabled = false
	}
	if o.RatePerSecond != 0 {
		cfg.RatePerSecond = o.RatePerSecond
	}
	if o.Burst != 0 {
		cfg.Burst = o.Burst
	}
	cfg.Clock = o.Clock
	return cfg
}

type route struct {
	path    string
	handler http.Handler
}

// Server is a built edge HTTP handler with authn-wrapped ConnectRPC routes.
// It is immutable after New and safe for concurrent use.
type Server struct {
	routes      []route
	mux         *http.ServeMux
	auth        Authenticator
	transport   authn.Transport
	edge        EdgeResolver
	errorWriter *connect.ErrorWriter

	readHeaderTimeout time.Duration
	idleTimeout       time.Duration
	maxHeaderBytes    int

	handler    http.Handler
	logger     *slog.Logger
	observer   middleware.Observer
	limiter    *middleware.RateLimiter
	rateKey    middleware.RateLimitKeyFunc
	scopeRules *middleware.ScopeRules
}

// New validates dependencies, builds the ConnectRPC handlers and returns a
// server whose routes carry the authn actor-context wiring.
func New(opts Options) (*Server, error) {
	if isNilInterface(opts.IdentityService) {
		return nil, errors.New("server: identity service is required")
	}
	if isNilInterface(opts.ModelService) {
		return nil, errors.New("server: model service is required")
	}
	if isNilInterface(opts.Authenticator) {
		return nil, errors.New("server: authenticator is required")
	}

	transport := opts.Transport
	if transport == "" {
		transport = authn.TransportTRPC
	}

	maxBody := opts.MaxRequestBodyBytes
	if maxBody == 0 {
		maxBody = DefaultMaxRequestBodyBytes
	}
	handlerOpts := make([]connect.HandlerOption, 0, len(opts.HandlerOptions)+1)
	if maxBody > 0 {
		handlerOpts = append(handlerOpts, connect.WithReadMaxBytes(maxBody))
	}
	handlerOpts = append(handlerOpts, opts.HandlerOptions...)

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	limiter, err := middleware.NewRateLimiter(opts.RateLimit.middlewareConfig())
	if err != nil {
		return nil, fmt.Errorf("server: %w", err)
	}
	scopeRules := middleware.DefaultScopeRules()
	if opts.ScopeRules != nil {
		scopeRules = opts.ScopeRules.Clone()
	}
	rateKey := opts.RateLimit.KeyFunc
	if rateKey == nil {
		rateKey = middleware.DefaultRateLimitKey
	}

	s := &Server{
		auth:              opts.Authenticator,
		transport:         transport,
		edge:              opts.EdgeResolver,
		errorWriter:       connect.NewErrorWriter(handlerOpts...),
		readHeaderTimeout: resolveDuration(opts.ReadHeaderTimeout, DefaultReadHeaderTimeout),
		idleTimeout:       resolveDuration(opts.IdleTimeout, DefaultIdleTimeout),
		maxHeaderBytes:    resolveInt(opts.MaxHeaderBytes, DefaultMaxHeaderBytes),
		logger:            logger,
		observer:          opts.Observer,
		limiter:           limiter,
		rateKey:           rateKey,
		scopeRules:        scopeRules,
	}

	identityPath, identityHandler := identityapi.
		NewResourcePermissionHandler(opts.IdentityService).
		Handler(handlerOpts...)
	if err := s.addRoute(identityPath, identityHandler); err != nil {
		return nil, err
	}

	modelPath, modelHandler := modelapi.
		NewLLMGenerationTracingHandler(opts.ModelService).
		Handler(handlerOpts...)
	if err := s.addRoute(modelPath, modelHandler); err != nil {
		return nil, err
	}

	for i, factory := range opts.Services {
		if factory == nil {
			return nil, fmt.Errorf("server: service factory %d is nil", i)
		}
		path, handler := factory(handlerOpts...)
		if err := s.addRoute(path, handler); err != nil {
			return nil, err
		}
	}

	mux := http.NewServeMux()
	for _, r := range s.routes {
		mux.Handle(r.path, r.handler)
	}
	s.mux = mux
	s.handler = s.wrapOuter(mux)
	return s, nil
}

func (s *Server) addRoute(path string, handler http.Handler) error {
	path = strings.TrimSpace(path)
	if path == "" || !strings.HasPrefix(path, "/") {
		return fmt.Errorf("server: invalid service path %q", path)
	}
	if handler == nil {
		return fmt.Errorf("server: nil handler for service path %q", path)
	}
	for _, existing := range s.routes {
		if existing.path == path {
			return fmt.Errorf("server: duplicate service path %q", path)
		}
	}
	s.routes = append(s.routes, route{path: path, handler: s.withAuth(handler)})
	return nil
}

// Handler returns the HTTP handler serving every mounted service with authn
// actor-context wiring. Nil receivers return a 404 handler.
func (s *Server) Handler() http.Handler {
	if s == nil || s.mux == nil {
		return http.NotFoundHandler()
	}
	if s.handler != nil {
		return s.handler
	}
	return s.mux
}

// ServeHTTP implements http.Handler by delegating to Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Handler().ServeHTTP(w, r)
}

// ServicePaths returns the sorted ConnectRPC service paths mounted on the
// server. The returned slice is a copy and can be mutated by the caller.
func (s *Server) ServicePaths() []string {
	if s == nil {
		return nil
	}
	paths := make([]string, 0, len(s.routes))
	for _, r := range s.routes {
		paths = append(paths, r.path)
	}
	sort.Strings(paths)
	return paths
}

// Mount registers every mounted service on mux at its generated Connect path.
// Each registered handler keeps the authn middleware; nil server or mux is a
// no-op.
func (s *Server) Mount(mux *http.ServeMux) {
	if s == nil || mux == nil {
		return
	}
	for _, r := range s.routes {
		mux.Handle(r.path, s.wrapOuter(r.handler))
	}
}

// HTTPServer builds an *http.Server with a handler and conservative header /
// idle timeouts. ReadTimeout and WriteTimeout stay unset so future streaming
// ConnectRPC responses are not cut off; callers may set them on the returned
// server.
func (s *Server) HTTPServer(addr string) *http.Server {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: DefaultReadHeaderTimeout,
		IdleTimeout:       DefaultIdleTimeout,
		MaxHeaderBytes:    DefaultMaxHeaderBytes,
	}
	if s != nil {
		srv.ReadHeaderTimeout = s.readHeaderTimeout
		srv.IdleTimeout = s.idleTimeout
		srv.MaxHeaderBytes = s.maxHeaderBytes
	}
	return srv
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			s.writeAuthError(w, r, connect.CodeUnavailable, messageAuthUnavailable)
			return
		}

		authReq := buildAuthnRequest(r)
		var edge authn.EdgeInfo
		if s.edge != nil {
			resolved, err := s.edge.Resolve(r.Context(), authReq, r.RemoteAddr)
			if err != nil {
				s.writeAuthError(w, r, connect.CodeInternal, messageAuthFailed)
				return
			}
			edge = resolved
		}

		outcome, err := s.auth.Authenticate(r.Context(), s.transport, authReq, edge)
		if err != nil {
			code, message := authnErrorMapping(err)
			s.writeAuthError(w, r, code, message)
			return
		}

		// Only a verified actor produced by authn is injected. Unauthenticated
		// requests keep their original context so handlers answer
		// CodeUnauthenticated. Request headers and body never populate it.
		if outcome != nil && outcome.Actor != nil {
			r = r.WithContext(kernel.WithActorContext(r.Context(), outcome.Actor))
		}

		// Rate limiting runs after authentication so the bucket is keyed by the
		// verified API key or user (or the trusted client identifier for
		// unauthenticated traffic), and before scope authorization so a denied
		// key cannot hammer a forbidden path without consuming tokens.
		if s.limiter != nil {
			rateKey := s.rateKey(r, outcome, edge)
			allowed, retryAfter := s.limiter.Allow(rateKey)
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(middleware.RetryAfterSeconds(retryAfter)))
				s.writeAuthError(w, r, connect.CodeResourceExhausted, messageRateLimitExceeded)
				return
			}
		}

		if err := s.scopeRules.Authorize(outcome, r.URL.Path); err != nil {
			s.writeAuthError(w, r, connect.CodePermissionDenied, messageScopeDenied)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// buildAuthnRequest copies only HTTP metadata into authn.Request. The request
// body is intentionally not read or passed so it remains intact for the
// Connect handler.
func buildAuthnRequest(r *http.Request) authn.Request {
	req := authn.NewRequest(r.Method, r.URL.Path, r.Header, nil)
	req.Query = r.URL.Query()
	return req
}

func authnErrorMapping(err error) (connect.Code, string) {
	if errors.Is(err, authn.ErrMisconfigured) {
		return connect.CodeUnavailable, messageAuthUnavailable
	}
	return connect.CodeInternal, messageAuthFailed
}

func (s *Server) writeAuthError(w http.ResponseWriter, r *http.Request, code connect.Code, message string) {
	connectErr := connect.NewError(code, errors.New(message))
	if s.errorWriter != nil {
		if err := s.errorWriter.Write(w, r, connectErr); err == nil {
			return
		}
	}
	http.Error(w, message, connectCodeHTTPStatus(code))
}

func connectCodeHTTPStatus(code connect.Code) int {
	switch code {
	case connect.CodeUnavailable:
		return http.StatusServiceUnavailable
	case connect.CodePermissionDenied:
		return http.StatusForbidden
	case connect.CodeResourceExhausted:
		return http.StatusTooManyRequests
	case connect.CodeUnauthenticated:
		return http.StatusUnauthorized
	case connect.CodeInvalidArgument:
		return http.StatusBadRequest
	case connect.CodeNotFound:
		return http.StatusNotFound
	case connect.CodeAlreadyExists:
		return http.StatusConflict
	case connect.CodeFailedPrecondition:
		return http.StatusPreconditionFailed
	case connect.CodeUnimplemented:
		return http.StatusNotImplemented
	case connect.CodeDeadlineExceeded:
		return http.StatusGatewayTimeout
	default:
		return http.StatusInternalServerError
	}
}

func (s *Server) wrapOuter(next http.Handler) http.Handler {
	handler := middleware.Recover(next, middleware.RecoverConfig{
		Logger:     s.logger,
		WriteError: s.writePanicResponse,
	})
	handler = middleware.AccessLog(handler, middleware.AccessLogConfig{
		Logger:   s.logger,
		Observer: s.observer,
	})
	return middleware.RequestMeta(handler)
}

func (s *Server) writePanicResponse(w http.ResponseWriter, r *http.Request) {
	if s.errorWriter != nil &&
		(s.errorWriter.IsSupported(r) || strings.HasPrefix(r.URL.Path, "/lobehub.v1.")) {
		connectErr := connect.NewError(connect.CodeInternal, errors.New(messageInternal))
		if err := s.errorWriter.Write(w, r, connectErr); err == nil {
			return
		}
	}
	http.Error(w, messageInternal, http.StatusInternalServerError)
}

func isNilInterface(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

func resolveDuration(value, fallback time.Duration) time.Duration {
	switch {
	case value == 0:
		return fallback
	case value < 0:
		return 0
	default:
		return value
	}
}

func resolveInt(value, fallback int) int {
	switch {
	case value == 0:
		return fallback
	case value < 0:
		return 0
	default:
		return value
	}
}
