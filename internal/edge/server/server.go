package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"connectrpc.com/connect"

	identityapi "github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	modelapi "github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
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

	messageAuthUnavailable = "authentication unavailable"
	messageAuthFailed      = "authentication failed"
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

	s := &Server{
		auth:              opts.Authenticator,
		transport:         transport,
		edge:              opts.EdgeResolver,
		errorWriter:       connect.NewErrorWriter(handlerOpts...),
		readHeaderTimeout: resolveDuration(opts.ReadHeaderTimeout, DefaultReadHeaderTimeout),
		idleTimeout:       resolveDuration(opts.IdleTimeout, DefaultIdleTimeout),
		maxHeaderBytes:    resolveInt(opts.MaxHeaderBytes, DefaultMaxHeaderBytes),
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
	return s.mux
}

// ServeHTTP implements http.Handler by delegating to Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Handler().ServeHTTP(w, r)
}

// Mount registers every mounted service on mux at its generated Connect path.
// Each registered handler keeps the authn middleware; nil server or mux is a
// no-op.
func (s *Server) Mount(mux *http.ServeMux) {
	if s == nil || mux == nil {
		return
	}
	for _, r := range s.routes {
		mux.Handle(r.path, r.handler)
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
	status := http.StatusInternalServerError
	if code == connect.CodeUnavailable {
		status = http.StatusServiceUnavailable
	}
	http.Error(w, message, status)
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
