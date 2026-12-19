package app

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"reflect"
	"strings"
	"time"
)

const (
	// DefaultHealthPath is the built-in liveness endpoint path. Override it
	// with Options.HealthPath.
	DefaultHealthPath = "/healthz"
	// ComfyUIWebAPIPath is the reserved exact path for the ComfyUI webapi
	// handler (mirrors createimagecomfyui.RoutePath; the app package does not
	// import the handler package). It is always reserved even when
	// Options.ComfyUIWebAPI is nil.
	ComfyUIWebAPIPath = "/webapi/create-image/comfyui"

	// DefaultReadHeaderTimeout bounds how long HTTPServer waits for request
	// headers. It mirrors edge/server.DefaultReadHeaderTimeout.
	DefaultReadHeaderTimeout = 10 * time.Second
	// DefaultIdleTimeout bounds idle keep-alive connections on HTTPServer. It
	// mirrors edge/server.DefaultIdleTimeout.
	DefaultIdleTimeout = 120 * time.Second
	// DefaultMaxHeaderBytes limits request header size on HTTPServer. It
	// mirrors edge/server.DefaultMaxHeaderBytes.
	DefaultMaxHeaderBytes = 1 << 20
)

// ErrInvalidConfig matches every configuration error returned by New.
var ErrInvalidConfig = errors.New("edge/app: invalid configuration")

// ConfigError describes one rejected Options field. Messages only contain
// configuration names, paths and reasons; handlers and request data are never
// formatted into errors.
type ConfigError struct {
	Field  string
	Reason string
}

// Error implements error.
func (e *ConfigError) Error() string {
	if e == nil {
		return ErrInvalidConfig.Error()
	}
	if e.Field == "" {
		return fmt.Sprintf("%s: %s", ErrInvalidConfig.Error(), e.Reason)
	}
	return fmt.Sprintf("%s: %s: %s", ErrInvalidConfig.Error(), e.Field, e.Reason)
}

// Unwrap lets errors.Is match ErrInvalidConfig.
func (e *ConfigError) Unwrap() error { return ErrInvalidConfig }

// Route is one extra exact-path route. Handlers are mounted as-is without
// additional middleware or body access.
type Route struct {
	// Pattern must be a clean absolute exact path (no trailing slash, method
	// prefix, wildcard, query or fragment) and must not conflict with the
	// health, ComfyUI or root fallback paths or another extra route.
	Pattern string
	// Handler is required and must not be nil (including typed nil).
	Handler http.Handler
}

// Options configures the composed edge HTTP application. Dependencies are
// fully caller-injected; New never constructs authn, database or domain
// services.
type Options struct {
	// ConnectHandler serves the ConnectRPC surface, normally
	// (*server.Server).Handler(). Required. It is mounted as the root "/"
	// fallback and keeps its own authn wrapping and 404 behavior untouched.
	ConnectHandler http.Handler
	// ComfyUIWebAPI serves POST /webapi/create-image/comfyui, normally a
	// *createimagecomfyui.Handler. Optional; when nil the route is not
	// registered and requests reach the Connect fallback (404 for the real
	// edge server). Its own method/path/authn semantics are preserved.
	ComfyUIWebAPI http.Handler
	// HealthPath overrides the built-in health endpoint path. Empty uses
	// DefaultHealthPath (/healthz). The path must be an exact clean absolute
	// path and must not equal the reserved ComfyUI route path.
	HealthPath string
	// ExtraRoutes optionally mounts additional exact-path handlers. Nil is
	// allowed. Each entry must have a unique valid exact Pattern and a non-nil
	// Handler. Registered extra routes take precedence over the Connect
	// fallback, so callers must not claim paths owned by Connect services.
	ExtraRoutes []Route
}

// App is an immutable composed HTTP handler. It is safe for concurrent use
// after New; Handler never mutates routing state.
type App struct {
	mux *http.ServeMux
}

// New validates opts and builds the unified HTTP mux.
//
// Registration order inside the mux is health path, optional ComfyUI webapi
// path, ExtraRoutes and finally the Connect handler at "/". Go's ServeMux
// resolves exact patterns before the "/" fallback, so health and the webapi
// route always win over Connect; unknown paths and path-prefix variants fall
// through to Connect untouched.
func New(opts Options) (*App, error) {
	if isNilInterface(opts.ConnectHandler) {
		return nil, configError("ConnectHandler", "HTTP handler is required")
	}

	healthPath := opts.HealthPath
	if healthPath == "" {
		healthPath = DefaultHealthPath
	}
	if reason := validateExactPath(healthPath); reason != "" {
		return nil, configError("HealthPath", fmt.Sprintf("%q %s", healthPath, reason))
	}
	if healthPath == ComfyUIWebAPIPath {
		return nil, configError("HealthPath", fmt.Sprintf("%q conflicts with the reserved ComfyUI route path", healthPath))
	}

	// Reserved patterns are tracked even when the optional ComfyUI handler is
	// nil so a future mount cannot be shadowed by a misconfiguration.
	owners := map[string]string{
		healthPath:        "HealthPath",
		ComfyUIWebAPIPath: "ComfyUIWebAPI",
	}

	extras := make([]Route, len(opts.ExtraRoutes))
	for i, route := range opts.ExtraRoutes {
		field := fmt.Sprintf("ExtraRoutes[%d].Pattern", i)
		if reason := validateExactPath(route.Pattern); reason != "" {
			return nil, configError(field, fmt.Sprintf("%q %s", route.Pattern, reason))
		}
		if owner, exists := owners[route.Pattern]; exists {
			return nil, configError(field, fmt.Sprintf("%q conflicts with %s", route.Pattern, owner))
		}
		if isNilInterface(route.Handler) {
			return nil, configError(fmt.Sprintf("ExtraRoutes[%d].Handler", i), "HTTP handler is required")
		}
		owners[route.Pattern] = field
		extras[i] = route
	}

	mux := http.NewServeMux()
	mux.Handle(healthPath, healthHandler{})
	if !isNilInterface(opts.ComfyUIWebAPI) {
		mux.Handle(ComfyUIWebAPIPath, opts.ComfyUIWebAPI)
	}
	for _, route := range extras {
		mux.Handle(route.Pattern, route.Handler)
	}
	mux.Handle("/", opts.ConnectHandler)

	return &App{mux: mux}, nil
}

// Handler returns the composed HTTP handler. A nil receiver or zero App
// returns a 404 handler.
func (a *App) Handler() http.Handler {
	if a == nil || a.mux == nil {
		return http.NotFoundHandler()
	}
	return a.mux
}

// ServeHTTP implements http.Handler by delegating to Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.Handler().ServeHTTP(w, r)
}

// HTTPServer returns an *http.Server serving the App with conservative
// header and idle timeouts. ReadTimeout and WriteTimeout stay unset so
// streaming responses are not cut off; callers may adjust them as needed.
func (a *App) HTTPServer(addr string) *http.Server {
	return NewHTTPServer(addr, a.Handler())
}

// NewHTTPServer builds an *http.Server with the edge server safety defaults
// (ReadHeaderTimeout 10s, IdleTimeout 120s, MaxHeaderBytes 1 MiB). A nil
// handler is replaced with http.NotFoundHandler so http.DefaultServeMux is
// never accidentally exposed.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	if isNilInterface(handler) {
		handler = http.NotFoundHandler()
	}
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: DefaultReadHeaderTimeout,
		IdleTimeout:       DefaultIdleTimeout,
		MaxHeaderBytes:    DefaultMaxHeaderBytes,
	}
}

func configError(field, reason string) error {
	return &ConfigError{Field: field, Reason: reason}
}

func validateExactPath(raw string) string {
	switch {
	case raw == "":
		return "must not be empty"
	case raw == "/":
		return "is reserved for the Connect fallback"
	case !strings.HasPrefix(raw, "/"):
		return "must start with '/'"
	case strings.HasSuffix(raw, "/"):
		return "must not end with '/'"
	case strings.ContainsAny(raw, " \t\r\n?#"):
		return "must not contain whitespace, query or fragment characters"
	case strings.ContainsAny(raw, "{}"):
		return "must not contain path wildcards"
	case strings.Contains(raw, "//"):
		return "must not contain empty path segments"
	case path.Clean(raw) != raw:
		return "must be a clean absolute path"
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "must not contain control characters"
		}
	}
	return ""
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
