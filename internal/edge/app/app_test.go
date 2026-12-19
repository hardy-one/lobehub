package app_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	edgeapp "github.com/hardy-one/lobehub-native/internal/edge/app"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui"
)

type handlerFunc func(http.ResponseWriter, *http.Request)

func (f handlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) { f(w, r) }

type pointerHandler struct{}

func (*pointerHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

type requestCapture struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
	Body     []byte
}

type recordingHandler struct {
	status int
	body   string
	header http.Header
	calls  int
	last   requestCapture
}

func newRecordingHandler(status int, body string) *recordingHandler {
	return &recordingHandler{status: status, body: body, header: http.Header{}}
}

func (h *recordingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	h.calls++
	h.last = requestCapture{
		Method:   r.Method,
		Path:     r.URL.Path,
		RawQuery: r.URL.RawQuery,
		Header:   r.Header.Clone(),
		Body:     data,
	}
	for key, values := range h.header {
		w.Header()[key] = append([]string(nil), values...)
	}
	w.WriteHeader(h.status)
	_, _ = io.WriteString(w, h.body)
}

func TestNewConfigValidation(t *testing.T) {
	validConnect := &recordingHandler{status: http.StatusOK}
	validExtra := handlerFunc(func(http.ResponseWriter, *http.Request) {})
	var typedNilConnect *pointerHandler
	var typedNilExtra *pointerHandler

	cases := []struct {
		name      string
		opts      edgeapp.Options
		wantField string
	}{
		{
			name:      "missing connect handler",
			opts:      edgeapp.Options{},
			wantField: "ConnectHandler",
		},
		{
			name:      "typed nil connect handler",
			opts:      edgeapp.Options{ConnectHandler: typedNilConnect},
			wantField: "ConnectHandler",
		},
		{
			name: "invalid health path missing slash",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "healthz",
			},
			wantField: "HealthPath",
		},
		{
			name: "invalid health path root",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "/",
			},
			wantField: "HealthPath",
		},
		{
			name: "invalid health path trailing slash",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "/healthz/",
			},
			wantField: "HealthPath",
		},
		{
			name: "invalid health path whitespace",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "/health z",
			},
			wantField: "HealthPath",
		},
		{
			name: "invalid health path query",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "/healthz?verbose=1",
			},
			wantField: "HealthPath",
		},
		{
			name: "invalid health path wildcard",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "/health/{id}",
			},
			wantField: "HealthPath",
		},
		{
			name: "health path conflicts with comfyui route",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     edgeapp.ComfyUIWebAPIPath,
			},
			wantField: "HealthPath",
		},
		{
			name: "invalid extra path missing slash",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "extra", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "invalid extra path root",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "invalid extra path trailing slash",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra/", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "invalid extra path method prefix",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "GET /extra", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "invalid extra path wildcard",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra/{id}", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "invalid extra path double slash",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra//nested", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "invalid extra path control character",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra\x01", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "nil extra handler",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra"}},
			},
			wantField: "ExtraRoutes[0].Handler",
		},
		{
			name: "typed nil extra handler",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra", Handler: typedNilExtra}},
			},
			wantField: "ExtraRoutes[0].Handler",
		},
		{
			name: "extra conflicts with default health path",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: edgeapp.DefaultHealthPath, Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "extra conflicts with custom health path",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				HealthPath:     "/readyz",
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/readyz", Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "extra conflicts with reserved comfyui path",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: edgeapp.ComfyUIWebAPIPath, Handler: validExtra}},
			},
			wantField: "ExtraRoutes[0].Pattern",
		},
		{
			name: "extra conflicts with comfyui path even when handler nil",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra", Handler: validExtra}, {Pattern: edgeapp.ComfyUIWebAPIPath, Handler: validExtra}},
			},
			wantField: "ExtraRoutes[1].Pattern",
		},
		{
			name: "duplicate extra routes",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ExtraRoutes: []edgeapp.Route{
					{Pattern: "/extra", Handler: validExtra},
					{Pattern: "/extra", Handler: validExtra},
				},
			},
			wantField: "ExtraRoutes[1].Pattern",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, err := edgeapp.New(tc.opts)
			if err == nil {
				t.Fatalf("New() succeeded (%v), want configuration error", app)
			}
			if !errors.Is(err, edgeapp.ErrInvalidConfig) {
				t.Fatalf("errors.Is(err, ErrInvalidConfig) = false: %v", err)
			}
			var cfgErr *edgeapp.ConfigError
			if !errors.As(err, &cfgErr) {
				t.Fatalf("errors.As(*ConfigError) = false: %T %v", err, err)
			}
			if cfgErr.Field != tc.wantField {
				t.Fatalf("ConfigError.Field = %q, want %q", cfgErr.Field, tc.wantField)
			}
			if cfgErr.Reason == "" {
				t.Fatal("ConfigError.Reason is empty")
			}
			if !strings.Contains(err.Error(), edgeapp.ErrInvalidConfig.Error()) {
				t.Fatalf("error message %q lacks base error text", err.Error())
			}
			if strings.Contains(err.Error(), "pointerHandler") {
				t.Fatalf("error message %q leaks handler type", err.Error())
			}
		})
	}
}

func TestNewValidConfigurations(t *testing.T) {
	validConnect := &recordingHandler{status: http.StatusOK}
	validComfy := &recordingHandler{status: http.StatusOK}
	validExtra := handlerFunc(func(http.ResponseWriter, *http.Request) {})
	var typedNilComfy *pointerHandler

	cases := []struct {
		name string
		opts edgeapp.Options
	}{
		{
			name: "defaults with nil comfy and extra",
			opts: edgeapp.Options{ConnectHandler: validConnect},
		},
		{
			name: "typed nil optional comfy treated as absent",
			opts: edgeapp.Options{ConnectHandler: validConnect, ComfyUIWebAPI: typedNilComfy},
		},
		{
			name: "custom health and extra route",
			opts: edgeapp.Options{
				ConnectHandler: validConnect,
				ComfyUIWebAPI:  validComfy,
				HealthPath:     "/readyz",
				ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra/exact", Handler: validExtra}},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, err := edgeapp.New(tc.opts)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if app == nil || app.Handler() == nil {
				t.Fatalf("New returned nil app or handler")
			}
			healthTarget := tc.opts.HealthPath
			if healthTarget == "" {
				healthTarget = edgeapp.DefaultHealthPath
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, healthTarget, nil)
			app.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("health path %q status = %d, want 200 (body %q)", tc.opts.HealthPath, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestComfyUIWebAPIPathMatchesHandlerContract(t *testing.T) {
	if edgeapp.ComfyUIWebAPIPath != createimagecomfyui.RoutePath {
		t.Fatalf("ComfyUIWebAPIPath = %q, want %q", edgeapp.ComfyUIWebAPIPath, createimagecomfyui.RoutePath)
	}
	if edgeapp.DefaultHealthPath != "/healthz" {
		t.Fatalf("DefaultHealthPath = %q, want /healthz", edgeapp.DefaultHealthPath)
	}
}

func TestNilAndZeroAppHandlersAre404(t *testing.T) {
	check404 := func(t *testing.T, handler http.Handler) {
		t.Helper()
		if handler == nil {
			t.Fatal("handler is nil")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
	}

	var nilApp *edgeapp.App
	check404(t, nilApp.Handler())
	rec := httptest.NewRecorder()
	nilApp.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil App.ServeHTTP status = %d, want 404", rec.Code)
	}
	check404(t, (&edgeapp.App{}).Handler())
}

func TestHTTPServerHelpersUseEdgeDefaults(t *testing.T) {
	connect := &recordingHandler{status: http.StatusTeapot, body: "connect"}
	app, err := edgeapp.New(edgeapp.Options{ConnectHandler: connect})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	srv := app.HTTPServer("127.0.0.1:0")
	if srv.Addr != "127.0.0.1:0" {
		t.Fatalf("Addr = %q", srv.Addr)
	}
	if srv.Handler == nil {
		t.Fatal("Handler is nil")
	}
	if srv.ReadHeaderTimeout != edgeserver.DefaultReadHeaderTimeout ||
		srv.IdleTimeout != edgeserver.DefaultIdleTimeout ||
		srv.MaxHeaderBytes != edgeserver.DefaultMaxHeaderBytes {
		t.Fatalf("timeouts = (%v, %v, %d), want edge/server defaults (%v, %v, %d)",
			srv.ReadHeaderTimeout, srv.IdleTimeout, srv.MaxHeaderBytes,
			edgeserver.DefaultReadHeaderTimeout, edgeserver.DefaultIdleTimeout, edgeserver.DefaultMaxHeaderBytes)
	}
	if srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Fatalf("ReadTimeout/WriteTimeout = (%v, %v), want 0 for streaming", srv.ReadTimeout, srv.WriteTimeout)
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("custom server handler health status = %d, want 200", rec.Code)
	}

	var typedNil *pointerHandler
	notFoundServer := edgeapp.NewHTTPServer(":8080", typedNil)
	if notFoundServer.Handler == nil {
		t.Fatal("NewHTTPServer nil handler result is nil")
	}
	rec = httptest.NewRecorder()
	notFoundServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil handler server status = %d, want 404", rec.Code)
	}
}

func TestHealthContractAndPathBoundaries(t *testing.T) {
	connect := newRecordingHandler(http.StatusTeapot, "connect")
	app, err := edgeapp.New(edgeapp.Options{ConnectHandler: connect})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)

	resp, body := doRequest(t, ts.Client(), http.MethodGet, ts.URL+"/healthz", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, body = %q", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	const wantBody = "{\"status\":\"ok\"}\n"
	if string(body) != wantBody {
		t.Fatalf("health body = %q, want %q", body, wantBody)
	}
	if got := resp.Header.Get("Content-Length"); got != fmt.Sprintf("%d", len(wantBody)) {
		t.Fatalf("Content-Length = %q, want %d", got, len(wantBody))
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("health body is not JSON: %v", err)
	}
	if len(decoded) != 1 || decoded["status"] != "ok" {
		t.Fatalf("health JSON = %#v, want {status: ok}", decoded)
	}
	if connect.calls != 0 {
		t.Fatalf("connect handler called %d times for health request", connect.calls)
	}

	// GET with query/body/headers is still health and never reaches Connect.
	resp, body = doRequest(t, ts.Client(), http.MethodGet, ts.URL+"/healthz?verbose=1", []byte("ignored-body"), map[string]string{
		"Authorization": "Bearer secret-must-not-leak",
		"X-User-Id":     "spoofed",
	})
	if resp.StatusCode != http.StatusOK || string(body) != wantBody {
		t.Fatalf("GET health with query = %d %q", resp.StatusCode, body)
	}
	if connect.calls != 0 {
		t.Fatalf("connect handler called %d times for health query request", connect.calls)
	}

	for _, method := range []string{
		http.MethodHead,
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete,
		http.MethodOptions,
	} {
		t.Run("method "+method, func(t *testing.T) {
			resp, body := doRequest(t, ts.Client(), method, ts.URL+"/healthz", []byte("ignored"), nil)
			if resp.StatusCode != http.StatusMethodNotAllowed {
				t.Fatalf("%s /healthz status = %d, want 405", method, resp.StatusCode)
			}
			if allow := resp.Header.Get("Allow"); allow != http.MethodGet {
				t.Fatalf("Allow = %q, want GET", allow)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", ct)
			}
			if method != http.MethodHead {
				if string(body) != "{\"error\":\"method not allowed\"}\n" {
					t.Fatalf("405 body = %q", body)
				}
			}
			if connect.calls != 0 {
				t.Fatalf("connect handler called %d times for health 405", connect.calls)
			}
		})
	}

	for _, path := range []string{"/healthz/", "/healthz/extra", "/healthzfoo"} {
		resp, body := doRequest(t, ts.Client(), http.MethodGet, ts.URL+path, nil, nil)
		if resp.StatusCode != http.StatusTeapot || string(body) != "connect" {
			t.Fatalf("GET %s = %d %q, want connect fallback", path, resp.StatusCode, body)
		}
		if connect.last.Path != path {
			t.Fatalf("connect saw path %q, want %q", connect.last.Path, path)
		}
	}

	// Custom health path moves the endpoint without leaving the default behind.
	connectCustom := newRecordingHandler(http.StatusTeapot, "connect")
	customApp, err := edgeapp.New(edgeapp.Options{
		ConnectHandler: connectCustom,
		HealthPath:     "/readyz",
	})
	if err != nil {
		t.Fatalf("New custom health: %v", err)
	}
	customTS := httptest.NewServer(customApp.Handler())
	t.Cleanup(customTS.Close)
	resp, body = doRequest(t, customTS.Client(), http.MethodGet, customTS.URL+"/readyz", nil, nil)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, []byte(wantBody)) {
		t.Fatalf("GET /readyz = %d %q", resp.StatusCode, body)
	}
	resp, body = doRequest(t, customTS.Client(), http.MethodGet, customTS.URL+"/healthz", nil, nil)
	if resp.StatusCode != http.StatusTeapot || string(body) != "connect" {
		t.Fatalf("GET /healthz on custom app = %d %q, want connect fallback", resp.StatusCode, body)
	}
}

func TestRoutingPriorityAndBodyPassThrough(t *testing.T) {
	connect := newRecordingHandler(http.StatusTeapot, "connect")
	comfy := newRecordingHandler(http.StatusAccepted, `{"comfy":true}`)
	comfy.header.Set("X-Comfy-Stub", "yes")
	extra := newRecordingHandler(http.StatusCreated, "extra")

	app, err := edgeapp.New(edgeapp.Options{
		ConnectHandler: connect,
		ComfyUIWebAPI:  comfy,
		ExtraRoutes:    []edgeapp.Route{{Pattern: "/extra/exact", Handler: extra}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)

	binaryBody := []byte{'r', 'a', 'w', 0x00, 0x01, 0xff, '\n', 'e', 'n', 'd'}

	// ComfyUI exact route receives its body, method, headers and query as-is.
	resp, body := doRequest(t, ts.Client(), http.MethodPost, ts.URL+edgeapp.ComfyUIWebAPIPath+"?trace=1", binaryBody, map[string]string{
		"Content-Type": "application/json; charset=utf-8",
		"X-Custom":     "comfy",
	})
	if resp.StatusCode != http.StatusAccepted || string(body) != `{"comfy":true}` {
		t.Fatalf("POST comfy = %d %q", resp.StatusCode, body)
	}
	if comfy.header.Get("X-Comfy-Stub") != "yes" || resp.Header.Get("X-Comfy-Stub") != "yes" {
		t.Fatalf("comfy stub response header missing")
	}
	if comfy.calls != 1 {
		t.Fatalf("comfy calls = %d, want 1", comfy.calls)
	}
	if comfy.last.Method != http.MethodPost || comfy.last.Path != edgeapp.ComfyUIWebAPIPath ||
		comfy.last.RawQuery != "trace=1" || !bytes.Equal(comfy.last.Body, binaryBody) ||
		comfy.last.Header.Get("X-Custom") != "comfy" {
		t.Fatalf("comfy captured request = %+v", comfy.last)
	}
	if connect.calls != 0 || extra.calls != 0 {
		t.Fatalf("other handlers called: connect=%d extra=%d", connect.calls, extra.calls)
	}

	// The mux does not apply method filtering of its own; GET still reaches the
	// webapi handler (which owns its 405 behavior).
	resp, body = doRequest(t, ts.Client(), http.MethodGet, ts.URL+edgeapp.ComfyUIWebAPIPath, nil, nil)
	if resp.StatusCode != http.StatusAccepted || comfy.calls != 2 || connect.calls != 0 {
		t.Fatalf("GET comfy = %d body=%q comfyCalls=%d connectCalls=%d", resp.StatusCode, body, comfy.calls, connect.calls)
	}

	// Prefix/trailing-slash/name variants must not reach the ComfyUI handler.
	for _, path := range []string{
		edgeapp.ComfyUIWebAPIPath + "/",
		edgeapp.ComfyUIWebAPIPath + "/extra",
		edgeapp.ComfyUIWebAPIPath + "2",
	} {
		before := comfy.calls
		connectBefore := connect.calls
		resp, body := doRequest(t, ts.Client(), http.MethodPost, ts.URL+path, binaryBody, map[string]string{"Content-Type": "application/json"})
		if resp.StatusCode != http.StatusTeapot || string(body) != "connect" {
			t.Fatalf("POST %s = %d %q, want connect fallback", path, resp.StatusCode, body)
		}
		if comfy.calls != before {
			t.Fatalf("comfy called for variant %q", path)
		}
		if connect.calls != connectBefore+1 || connect.last.Path != path || !bytes.Equal(connect.last.Body, binaryBody) {
			t.Fatalf("connect capture for %q = %+v", path, connect.last)
		}
	}

	// Extra exact route wins over Connect fallback and keeps raw body intact.
	resp, body = doRequest(t, ts.Client(), http.MethodPost, ts.URL+"/extra/exact?x=1", binaryBody, map[string]string{"X-Extra": "yes"})
	if resp.StatusCode != http.StatusCreated || string(body) != "extra" {
		t.Fatalf("POST extra = %d %q", resp.StatusCode, body)
	}
	if extra.calls != 1 || extra.last.Path != "/extra/exact" || extra.last.RawQuery != "x=1" ||
		!bytes.Equal(extra.last.Body, binaryBody) || extra.last.Header.Get("X-Extra") != "yes" {
		t.Fatalf("extra captured = calls:%d %+v", extra.calls, extra.last)
	}

	// Unknown paths reach Connect fallback untouched (method/path/query/body).
	connectBefore := connect.calls
	resp, body = doRequest(t, ts.Client(), http.MethodPut, ts.URL+"/unknown/path?keep=1", binaryBody, map[string]string{"X-Pass": "through"})
	if resp.StatusCode != http.StatusTeapot || string(body) != "connect" {
		t.Fatalf("PUT unknown = %d %q", resp.StatusCode, body)
	}
	if connect.calls != connectBefore+1 || connect.last.Method != http.MethodPut ||
		connect.last.Path != "/unknown/path" || connect.last.RawQuery != "keep=1" ||
		!bytes.Equal(connect.last.Body, binaryBody) || connect.last.Header.Get("X-Pass") != "through" {
		t.Fatalf("connect fallback capture = %+v", connect.last)
	}

	// Extra route variants fall through to Connect instead of prefix matching.
	for _, path := range []string{"/extra/exact/", "/extra/exact/more"} {
		resp, body := doRequest(t, ts.Client(), http.MethodGet, ts.URL+path, nil, nil)
		if resp.StatusCode != http.StatusTeapot || string(body) != "connect" {
			t.Fatalf("GET %s = %d %q, want connect fallback", path, resp.StatusCode, body)
		}
	}

	// The root path goes to Connect fallback as well.
	resp, body = doRequest(t, ts.Client(), http.MethodGet, ts.URL+"/", nil, nil)
	if resp.StatusCode != http.StatusTeapot || string(body) != "connect" || connect.last.Path != "/" {
		t.Fatalf("GET / = %d %q", resp.StatusCode, body)
	}
}

func TestNilComfyUIWebAPIRouteFallsThroughToConnect(t *testing.T) {
	connect := newRecordingHandler(http.StatusNotFound, "connect-404")
	app, err := edgeapp.New(edgeapp.Options{ConnectHandler: connect})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)

	resp, body := doRequest(t, ts.Client(), http.MethodPost, ts.URL+edgeapp.ComfyUIWebAPIPath, []byte(`{"model":"x","params":{"prompt":"y"}}`), map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer secret",
	})
	if resp.StatusCode != http.StatusNotFound || string(body) != "connect-404" {
		t.Fatalf("POST comfy with nil handler = %d %q, want connect fallback", resp.StatusCode, body)
	}
	if connect.calls != 1 || connect.last.Path != edgeapp.ComfyUIWebAPIPath ||
		!bytes.Equal(connect.last.Body, []byte(`{"model":"x","params":{"prompt":"y"}}`)) {
		t.Fatalf("connect capture = calls:%d %+v", connect.calls, connect.last)
	}
}

func TestAppServesConcurrentRequests(t *testing.T) {
	connect := handlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"path":%q,"body":%q}`, r.URL.Path, string(body))
	})
	app, err := edgeapp.New(edgeapp.Options{ConnectHandler: connect})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)

	const workers = 16
	errs := make(chan error, workers*4)
	done := make(chan struct{})
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer func() { done <- struct{}{} }()
			path := fmt.Sprintf("/work/%d", i)
			wantBody := fmt.Sprintf("body-%d", i)
			req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(wantBody))
			if err != nil {
				errs <- err
				return
			}
			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				errs <- err
				return
			}
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("path %s status = %d", path, resp.StatusCode)
				return
			}
			var decoded struct {
				Path string `json:"path"`
				Body string `json:"body"`
			}
			if err := json.Unmarshal(body, &decoded); err != nil {
				errs <- err
				return
			}
			if decoded.Path != path || decoded.Body != wantBody {
				errs <- fmt.Errorf("decoded = %+v, want path=%s body=%s", decoded, path, wantBody)
			}
		}(i)
	}
	for i := 0; i < workers; i++ {
		<-done
	}
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func doRequest(
	t *testing.T,
	client *http.Client,
	method, target string,
	body []byte,
	headers map[string]string,
) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, target, reader)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, target, err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read response body %s %s: %v", method, target, err)
	}
	return resp, data
}
