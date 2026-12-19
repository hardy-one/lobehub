package createimagecomfyui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	// RoutePath is the baseline webapi route path.
	RoutePath = "/webapi/create-image/comfyui"
	// DefaultMaxRequestBodyBytes caps one request body at 4 MiB.
	DefaultMaxRequestBodyBytes int64 = 4 << 20
	// InternalServiceUserID matches the baseline jwtPayload.userId for
	// requests authenticated with the internal KeyVaults bearer secret.
	InternalServiceUserID = "INTERNAL_SERVICE"
)

// Authenticator is the edge authn port. *authn.Authenticator is the default
// production adapter; this handler always calls it with
// authn.TransportRouteHandler.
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

// ImageService is the per-request ComfyUI operation invoked by Handler.
// *comfyui.ImageService satisfies it.
type ImageService interface {
	CreateImage(
		ctx context.Context,
		payload comfyui.CreateImagePayload,
	) (*comfyui.CreateImageResponse, error)
}

// ServiceRequest is the parsed request handed to a ServiceFactory.
type ServiceRequest struct {
	Model  string
	Params comfyui.WorkflowBuildParams
	Auth   comfyui.AuthOptions
}

// ServiceFactory builds the per-request ComfyUI image service. The default
// factory constructs the real comfyui client/resolver/builder/image service
// stack using the dependencies in Options.
type ServiceFactory func(ctx context.Context, req ServiceRequest) (ImageService, error)

// Options configures a Handler.
type Options struct {
	// Authenticator verifies regular (non-internal) requests using
	// authn.TransportRouteHandler semantics. Required.
	Authenticator Authenticator
	// EdgeResolver optionally resolves trusted client IP/geo before authn.
	EdgeResolver EdgeResolver
	// KeyVaultsSecrets overrides KEY_VAULTS_SECRET / KEY_VAULTS_FALLBACK_SECRET
	// for internal bearer checks. When nil the values are read from the
	// process environment.
	KeyVaultsSecrets *crypto.KeyVaultsSecrets
	// MaxRequestBodyBytes limits one request body. Zero or negative uses
	// DefaultMaxRequestBodyBytes (4 MiB).
	MaxRequestBodyBytes int64
	// Timeout optionally bounds the whole request context. Zero disables the
	// handler-level timeout (the ComfyUI client still applies its own
	// RequestTimeout and PollTimeout).
	Timeout time.Duration
	// ServiceFactory overrides per-request service construction (tests and
	// custom deployments). Nil uses the real comfyui service stack.
	ServiceFactory ServiceFactory

	// Default-service dependencies, forwarded to comfyui.NewClient /
	// comfyui.NewImageService.
	SSRFClient        *ssrf.Client
	HTTPClient        *http.Client
	RequestTimeout    time.Duration
	MaxResponseBytes  int64
	MaxReferenceBytes int64
	PollInterval      time.Duration
	PollTimeout       time.Duration
	Now               func() time.Time
	ExtraHeaders      http.Header
	// Logger receives safe operational fields only (no credentials, headers,
	// request bodies, URLs or raw error causes). Nil uses slog.Default().
	Logger *slog.Logger
}

// Handler is the immutable HTTP handler for /webapi/create-image/comfyui.
// It is safe for concurrent use.
type Handler struct {
	auth           Authenticator
	edge           EdgeResolver
	keyVaults      *crypto.KeyVaultsSecrets
	maxBody        int64
	timeout        time.Duration
	factory        ServiceFactory
	ssrfClient     *ssrf.Client
	httpClient     *http.Client
	requestTimeout time.Duration
	maxResponse    int64
	maxReference   int64
	pollInterval   time.Duration
	pollTimeout    time.Duration
	now            func() time.Time
	extraHeaders   http.Header
	logger         *slog.Logger
}

// New validates opts and returns a ready Handler.
func New(opts Options) (*Handler, error) {
	if isNilInterface(opts.Authenticator) {
		return nil, errors.New("createimagecomfyui: authenticator is required")
	}

	maxBody := opts.MaxRequestBodyBytes
	if maxBody <= 0 {
		maxBody = DefaultMaxRequestBodyBytes
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	h := &Handler{
		auth:           opts.Authenticator,
		edge:           opts.EdgeResolver,
		maxBody:        maxBody,
		timeout:        opts.Timeout,
		factory:        opts.ServiceFactory,
		ssrfClient:     opts.SSRFClient,
		httpClient:     opts.HTTPClient,
		requestTimeout: opts.RequestTimeout,
		maxResponse:    opts.MaxResponseBytes,
		maxReference:   opts.MaxReferenceBytes,
		pollInterval:   opts.PollInterval,
		pollTimeout:    opts.PollTimeout,
		now:            opts.Now,
		extraHeaders:   cloneHeader(opts.ExtraHeaders),
		logger:         logger,
	}
	if opts.KeyVaultsSecrets != nil {
		copied := *opts.KeyVaultsSecrets
		h.keyVaults = &copied
	}
	if h.factory == nil {
		h.factory = h.defaultServiceFactory
	}
	return h, nil
}

// Mount registers the handler on mux at RoutePath.
func (h *Handler) Mount(mux *http.ServeMux) {
	if h == nil || mux == nil {
		return
	}
	mux.Handle(RoutePath, h)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || r == nil || r.URL == nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path != RoutePath {
		writeSimpleError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeSimpleError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	if h.timeout > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
		defer cancel()
		r = r.WithContext(ctx)
	}

	if h.abortOnContext(w, r) {
		return
	}

	authed, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	r = authed

	if h.abortOnContext(w, r) {
		return
	}

	if !isJSONContentType(r.Header.Get("Content-Type")) {
		writeSimpleError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return
	}

	body, status, message := readLimitedBody(w, r, h.maxBody)
	if status != 0 {
		if status == statusAborted {
			h.logCanceled(r)
			return
		}
		writeSimpleError(w, status, message)
		return
	}

	parsed, err := parseRequestBody(body)
	if err != nil {
		writeAgentError(w, http.StatusBadRequest, string(comfyui.RuntimeErrorTypeInvalidComfyUIArgs), err.Error())
		return
	}

	serviceReq := ServiceRequest{
		Model:  parsed.model,
		Params: parsed.params,
		Auth:   parsed.auth,
	}
	service, err := h.factory(r.Context(), serviceReq)
	if err != nil {
		h.writeServiceError(w, r, serviceReq, err)
		return
	}
	if isNilInterface(service) {
		h.writeServiceError(w, r, serviceReq, errors.New("ComfyUI image service is not configured"))
		return
	}

	result, err := service.CreateImage(r.Context(), comfyui.CreateImagePayload{
		Model:  parsed.model,
		Params: parsed.params,
	})
	if err != nil {
		h.writeServiceError(w, r, serviceReq, err)
		return
	}
	if result == nil {
		h.writeServiceError(w, r, serviceReq, errors.New("ComfyUI returned an empty image response"))
		return
	}
	if h.abortOnContext(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	secrets := h.keyVaultsSecrets()
	if crypto.IsKeyVaultsSecretBearerTokenForSecrets(
		r.Header.Get("Authorization"),
		secrets.Active,
		secrets.Fallback,
	) {
		principal, err := kernel.NewInternalPrincipal(InternalServiceUserID, "")
		if err != nil {
			h.logAuthFailure(r, http.StatusInternalServerError)
			writeAgentError(w, http.StatusInternalServerError, "InternalServerError", "authentication failed")
			return nil, false
		}
		actor, err := kernel.NewActorContext(principal)
		if err != nil {
			h.logAuthFailure(r, http.StatusInternalServerError)
			writeAgentError(w, http.StatusInternalServerError, "InternalServerError", "authentication failed")
			return nil, false
		}
		return r.WithContext(kernel.WithActorContext(r.Context(), actor)), true
	}

	authReq := authn.NewRequest(r.Method, r.URL.Path, r.Header, nil)
	authReq.Query = cloneQuery(r.URL.Query())

	var edge authn.EdgeInfo
	if !isNilInterface(h.edge) {
		resolved, err := h.edge.Resolve(r.Context(), authReq, r.RemoteAddr)
		if err != nil {
			h.logAuthFailure(r, http.StatusInternalServerError)
			writeAgentError(w, http.StatusInternalServerError, "InternalServerError", "authentication failed")
			return nil, false
		}
		edge = resolved
	}

	outcome, err := h.auth.Authenticate(r.Context(), authn.TransportRouteHandler, authReq, edge)
	if err != nil {
		if errors.Is(err, authn.ErrMisconfigured) {
			h.logAuthFailure(r, http.StatusServiceUnavailable)
			writeAgentError(w, http.StatusServiceUnavailable, "ServiceUnavailable", "authentication unavailable")
			return nil, false
		}
		h.logAuthFailure(r, http.StatusInternalServerError)
		writeAgentError(w, http.StatusInternalServerError, "InternalServerError", "authentication failed")
		return nil, false
	}
	if outcome == nil || outcome.Actor == nil {
		writeUnauthorized(w)
		return nil, false
	}
	switch outcome.Actor.PrincipalType() {
	case kernel.PrincipalOIDC, kernel.PrincipalBrowserSession:
	default:
		writeUnauthorized(w)
		return nil, false
	}
	return r.WithContext(kernel.WithActorContext(r.Context(), outcome.Actor)), true
}

func (h *Handler) keyVaultsSecrets() crypto.KeyVaultsSecrets {
	if h.keyVaults != nil {
		return crypto.ResolveKeyVaultsSecrets(h.keyVaults.Active, h.keyVaults.Fallback)
	}
	return crypto.GetKeyVaultsSecrets()
}

func (h *Handler) abortOnContext(w http.ResponseWriter, r *http.Request) bool {
	err := r.Context().Err()
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		h.writeTimeout(w, r)
		return true
	}
	h.logCanceled(r)
	return true
}

func (h *Handler) logAuthFailure(r *http.Request, status int) {
	if h == nil || h.logger == nil {
		return
	}
	h.logger.Error("comfyui webapi authentication failed",
		slog.Int("status", status),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
	)
}

func (h *Handler) logServiceFailure(r *http.Request, status int, errorType comfyui.RuntimeErrorType) {
	if h == nil || h.logger == nil {
		return
	}
	h.logger.Error("comfyui webapi request failed",
		slog.Int("status", status),
		slog.String("errorType", string(errorType)),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
	)
}

func (h *Handler) logCanceled(r *http.Request) {
	if h == nil || h.logger == nil {
		return
	}
	h.logger.Debug("comfyui webapi request canceled",
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
	)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeSimpleError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeAgentError(w http.ResponseWriter, status int, errorType, message string) {
	writeJSON(w, status, &comfyui.RuntimeError{
		ErrorType: comfyui.RuntimeErrorType(errorType),
		Provider:  comfyui.ComfyUIProvider,
		ErrorInfo: &comfyui.ComfyUIErrorInfo{Message: message},
	})
}

// writeUnauthorized mirrors the baseline checkAuth 401 response shape:
// createErrorResponse(ChatErrorType.Unauthorized, {error, provider}) produces
// {body: {error: {errorType: 401}, provider: "comfyui"}, errorType: 401} and
// sets X-Auth-Required: true.
func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("X-Auth-Required", "true")
	writeJSON(w, http.StatusUnauthorized, map[string]any{
		"body": map[string]any{
			"error":    map[string]any{"errorType": http.StatusUnauthorized},
			"provider": comfyui.ComfyUIProvider,
		},
		"errorType": http.StatusUnauthorized,
	})
}

func isNilInterface(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
