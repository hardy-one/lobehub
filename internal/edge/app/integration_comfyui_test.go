package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
	edgeapp "github.com/hardy-one/lobehub-native/internal/edge/app"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const comfyInternalSecret = "comfy-internal-secret-value-123"

type comfyAuthStub struct {
	mu            sync.Mutex
	calls         int
	lastTransport authn.Transport
	lastRequest   authn.Request
	lastEdge      authn.EdgeInfo
	fn            func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error)
}

func (s *comfyAuthStub) Authenticate(
	ctx context.Context,
	transport authn.Transport,
	req authn.Request,
	edge authn.EdgeInfo,
) (*authn.AuthOutcome, error) {
	s.mu.Lock()
	s.calls++
	s.lastTransport = transport
	s.lastRequest = req
	s.lastEdge = edge
	fn := s.fn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, transport, req, edge)
	}
	return nil, nil
}

func (s *comfyAuthStub) setFunc(
	fn func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error),
) {
	s.mu.Lock()
	s.fn = fn
	s.mu.Unlock()
}

func (s *comfyAuthStub) snapshot() (int, authn.Transport, authn.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls, s.lastTransport, s.lastRequest
}

type captureImageService struct {
	mu       sync.Mutex
	payloads []comfyui.CreateImagePayload
}

func (s *captureImageService) CreateImage(
	_ context.Context,
	payload comfyui.CreateImagePayload,
) (*comfyui.CreateImageResponse, error) {
	s.mu.Lock()
	s.payloads = append(s.payloads, payload)
	s.mu.Unlock()
	return &comfyui.CreateImageResponse{
		ImageURL: "http://comfy.test/view?filename=out.png",
		Width:    512,
		Height:   256,
		Format:   "png",
		MimeType: "image/png",
		PromptID: "prompt-42",
	}, nil
}

func (s *captureImageService) snapshot() []comfyui.CreateImagePayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]comfyui.CreateImagePayload(nil), s.payloads...)
}

type comfyFactoryCapture struct {
	mu       sync.Mutex
	requests []createimagecomfyui.ServiceRequest
	actors   []*kernel.ActorContext
	service  *captureImageService
}

func (f *comfyFactoryCapture) factory(
	ctx context.Context,
	req createimagecomfyui.ServiceRequest,
) (createimagecomfyui.ImageService, error) {
	actor, _ := kernel.ActorContextFrom(ctx)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.actors = append(f.actors, actor)
	f.mu.Unlock()
	return f.service, nil
}

func (f *comfyFactoryCapture) snapshot() ([]createimagecomfyui.ServiceRequest, []*kernel.ActorContext) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]createimagecomfyui.ServiceRequest(nil), f.requests...),
		append([]*kernel.ActorContext(nil), f.actors...)
}

type comfyTestEnv struct {
	ts             *httptest.Server
	comfyAuth      *comfyAuthStub
	factory        *comfyFactoryCapture
	service        *captureImageService
	connectAuthLen *atomic.Int64
}

func newComfyTestEnv(t *testing.T) *comfyTestEnv {
	t.Helper()
	var connectAuthCalls atomic.Int64
	connectAuth := authenticatorFunc(func(
		context.Context,
		authn.Transport,
		authn.Request,
		authn.EdgeInfo,
	) (*authn.AuthOutcome, error) {
		connectAuthCalls.Add(1)
		return nil, nil
	})
	srv, err := edgeserver.New(edgeserver.Options{
		IdentityService: &fakeIdentityService{getOut: defaultGeneralAccess()},
		ModelService:    &fakeModelService{},
		Authenticator:   connectAuth,
	})
	if err != nil {
		t.Fatalf("edgeserver.New: %v", err)
	}

	comfyAuth := &comfyAuthStub{}
	service := &captureImageService{}
	factory := &comfyFactoryCapture{service: service}
	comfyHandler, err := createimagecomfyui.New(createimagecomfyui.Options{
		Authenticator:    comfyAuth,
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: comfyInternalSecret},
		Timeout:          5 * time.Second,
		ServiceFactory:   factory.factory,
	})
	if err != nil {
		t.Fatalf("createimagecomfyui.New: %v", err)
	}
	app, err := edgeapp.New(edgeapp.Options{
		ConnectHandler: srv.Handler(),
		ComfyUIWebAPI:  comfyHandler,
	})
	if err != nil {
		t.Fatalf("edgeapp.New: %v", err)
	}
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)
	return &comfyTestEnv{
		ts:             ts,
		comfyAuth:      comfyAuth,
		factory:        factory,
		service:        service,
		connectAuthLen: &connectAuthCalls,
	}
}

func TestRealComfyUIWebAPIThroughAppMux(t *testing.T) {
	t.Run("internal bearer bypasses route auth", func(t *testing.T) {
		env := newComfyTestEnv(t)
		body := `{"model":"flux-dev","params":{"prompt":"red fox","width":512,"height":256,"seed":42},"options":{"baseURL":"http://127.0.0.1:9","apiKey":"sk-comfy-secret"}}`
		resp, respBody := doRequest(t, env.ts.Client(), http.MethodPost, env.ts.URL+createimagecomfyui.RoutePath, []byte(body), map[string]string{
			"Content-Type":  "application/json; charset=utf-8",
			"Authorization": "Bearer " + comfyInternalSecret,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST comfy = %d %s", resp.StatusCode, respBody)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
			t.Fatalf("Content-Type = %q, want application/json", ct)
		}
		var decoded map[string]any
		if err := json.Unmarshal(respBody, &decoded); err != nil {
			t.Fatalf("response JSON: %v (%s)", err, respBody)
		}
		if decoded["imageUrl"] != "http://comfy.test/view?filename=out.png" ||
			decoded["width"] != float64(512) ||
			decoded["height"] != float64(256) ||
			decoded["format"] != "png" ||
			decoded["promptId"] != "prompt-42" {
			t.Fatalf("response JSON = %#v", decoded)
		}

		if calls, _, _ := env.comfyAuth.snapshot(); calls != 0 {
			t.Fatalf("comfy authenticator calls = %d, want 0 for internal bearer", calls)
		}
		if got := env.connectAuthLen.Load(); got != 0 {
			t.Fatalf("connect authenticator calls = %d, want 0", got)
		}
		requests, actors := env.factory.snapshot()
		if len(requests) != 1 || len(actors) != 1 || actors[0] == nil {
			t.Fatalf("factory requests/actors = %d/%d", len(requests), len(actors))
		}
		if actors[0].UserID() != createimagecomfyui.InternalServiceUserID ||
			actors[0].PrincipalType() != kernel.PrincipalInternal {
			t.Fatalf("internal actor = (%q, %q)", actors[0].UserID(), actors[0].PrincipalType())
		}
		if requests[0].Model != "flux-dev" || requests[0].Params.Prompt != "red fox" ||
			requests[0].Auth.BaseURL != "http://127.0.0.1:9" || requests[0].Auth.APIKey != "sk-comfy-secret" {
			t.Fatalf("service request = %+v", requests[0])
		}
		if requests[0].Params.Width == nil || *requests[0].Params.Width != 512 ||
			requests[0].Params.Height == nil || *requests[0].Params.Height != 256 ||
			requests[0].Params.Seed == nil || *requests[0].Params.Seed != 42 {
			t.Fatalf("workflow params = %+v", requests[0].Params)
		}
		payloads := env.service.snapshot()
		if len(payloads) != 1 || payloads[0].Model != "flux-dev" || payloads[0].Params.Prompt != "red fox" {
			t.Fatalf("image service payloads = %+v", payloads)
		}
	})

	t.Run("route auth success passes actor and metadata", func(t *testing.T) {
		env := newComfyTestEnv(t)
		env.comfyAuth.setFunc(func(
			_ context.Context,
			transport authn.Transport,
			req authn.Request,
			_ authn.EdgeInfo,
		) (*authn.AuthOutcome, error) {
			if transport != authn.TransportRouteHandler {
				return nil, fmt.Errorf("transport = %q, want route handler", transport)
			}
			if req.Path != createimagecomfyui.RoutePath {
				return nil, fmt.Errorf("authn path = %q", req.Path)
			}
			if len(req.Body) != 0 {
				return nil, fmt.Errorf("authn received %d body bytes", len(req.Body))
			}
			if req.HeaderValue("X-Comfy-Actor") != "comfy-user" {
				return nil, nil
			}
			return browserOutcome("comfy-user", "")
		})

		body := " \n{\"unknownTop\":true,\"model\":\"flux-dev\",\"params\":{\"prompt\":\"a cat\"}}"
		resp, respBody := doRequest(t, env.ts.Client(), http.MethodPost, env.ts.URL+createimagecomfyui.RoutePath+"?trace=2", []byte(body), map[string]string{
			"Content-Type":  "application/json",
			"X-Comfy-Actor": "comfy-user",
			"X-API-Key":     "sk-route-handler-must-ignore",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST comfy route auth = %d %s", resp.StatusCode, respBody)
		}
		calls, transport, authReq := env.comfyAuth.snapshot()
		if calls != 1 || transport != authn.TransportRouteHandler {
			t.Fatalf("comfy auth calls/transport = %d/%q", calls, transport)
		}
		if len(authReq.Body) != 0 {
			t.Fatalf("authn request body = %q, want empty", authReq.Body)
		}
		if authReq.Header.Get("X-API-Key") != "sk-route-handler-must-ignore" ||
			authReq.Query.Get("trace") != "2" {
			t.Fatalf("authn request metadata = header:%v query:%v", authReq.Header, authReq.Query)
		}
		if got := env.connectAuthLen.Load(); got != 0 {
			t.Fatalf("connect authenticator calls = %d, want 0", got)
		}
		requests, actors := env.factory.snapshot()
		if len(requests) != 1 || len(actors) != 1 || actors[0] == nil {
			t.Fatalf("factory requests/actors = %d/%d", len(requests), len(actors))
		}
		if actors[0].UserID() != "comfy-user" || actors[0].PrincipalType() != kernel.PrincipalBrowserSession {
			t.Fatalf("route actor = (%q, %q)", actors[0].UserID(), actors[0].PrincipalType())
		}
		if requests[0].Model != "flux-dev" || requests[0].Params.Prompt != "a cat" {
			t.Fatalf("decoded request = %+v", requests[0])
		}
	})

	t.Run("unauthenticated route keeps 401 shape", func(t *testing.T) {
		env := newComfyTestEnv(t)
		body := `{"model":"flux-dev","params":{"prompt":"a cat"}}`
		resp, respBody := doRequest(t, env.ts.Client(), http.MethodPost, env.ts.URL+createimagecomfyui.RoutePath, []byte(body), map[string]string{
			"Content-Type": "application/json",
		})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401: %s", resp.StatusCode, respBody)
		}
		if resp.Header.Get("X-Auth-Required") != "true" {
			t.Fatalf("X-Auth-Required = %q, want true", resp.Header.Get("X-Auth-Required"))
		}
		var decoded map[string]any
		if err := json.Unmarshal(respBody, &decoded); err != nil {
			t.Fatalf("401 body JSON: %v (%s)", err, respBody)
		}
		if decoded["errorType"] != float64(http.StatusUnauthorized) {
			t.Fatalf("errorType = %#v, want 401", decoded["errorType"])
		}
		if calls, _, _ := env.comfyAuth.snapshot(); calls != 1 {
			t.Fatalf("comfy auth calls = %d, want 1", calls)
		}
		if requests, _ := env.factory.snapshot(); len(requests) != 0 {
			t.Fatalf("factory called %d times without auth", len(requests))
		}
		if payloads := env.service.snapshot(); len(payloads) != 0 {
			t.Fatalf("image service called %d times without auth", len(payloads))
		}
	})

	t.Run("non POST method and content type stay handler owned", func(t *testing.T) {
		env := newComfyTestEnv(t)

		resp, body := doRequest(t, env.ts.Client(), http.MethodGet, env.ts.URL+createimagecomfyui.RoutePath, nil, nil)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("GET comfy = %d %s, want 405", resp.StatusCode, body)
		}
		if allow := resp.Header.Get("Allow"); allow != http.MethodPost {
			t.Fatalf("Allow = %q, want POST", allow)
		}
		var errBody map[string]any
		if err := json.Unmarshal(body, &errBody); err != nil || errBody["error"] != "method not allowed" {
			t.Fatalf("405 body = %q (err %v)", body, err)
		}

		resp, body = doRequest(t, env.ts.Client(), http.MethodPost, env.ts.URL+createimagecomfyui.RoutePath, []byte(`{"model":"m","params":{"prompt":"p"}}`), map[string]string{
			"Content-Type":  "text/plain",
			"Authorization": "Bearer " + comfyInternalSecret,
		})
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("POST text/plain = %d %s, want 415", resp.StatusCode, body)
		}
		errBody = nil
		if err := json.Unmarshal(body, &errBody); err != nil || errBody["error"] != "content type must be application/json" {
			t.Fatalf("415 body = %q (err %v)", body, err)
		}
		if calls, _, _ := env.comfyAuth.snapshot(); calls != 0 {
			t.Fatalf("comfy auth calls = %d, want 0", calls)
		}
		if payloads := env.service.snapshot(); len(payloads) != 0 {
			t.Fatalf("image service called %d times", len(payloads))
		}
	})

	t.Run("path variants fall through to connect 404", func(t *testing.T) {
		env := newComfyTestEnv(t)
		body := `{"model":"m","params":{"prompt":"p"}}`
		for _, path := range []string{
			createimagecomfyui.RoutePath + "/",
			createimagecomfyui.RoutePath + "/extra",
			createimagecomfyui.RoutePath + "2",
		} {
			resp, respBody := doRequest(t, env.ts.Client(), http.MethodPost, env.ts.URL+path, []byte(body), map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bearer " + comfyInternalSecret,
			})
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("POST %s = %d %s, want 404", path, resp.StatusCode, respBody)
			}
		}
		if calls, _, _ := env.comfyAuth.snapshot(); calls != 0 {
			t.Fatalf("comfy auth calls = %d, want 0 for path variants", calls)
		}
		if requests, _ := env.factory.snapshot(); len(requests) != 0 {
			t.Fatalf("comfy factory called %d times for path variants", len(requests))
		}
		if payloads := env.service.snapshot(); len(payloads) != 0 {
			t.Fatalf("comfy service called %d times for path variants", len(payloads))
		}
		if got := env.connectAuthLen.Load(); got != 0 {
			t.Fatalf("connect auth calls = %d, want 0 for unknown paths", got)
		}

		resp, respBody := doRequest(t, env.ts.Client(), http.MethodGet, env.ts.URL+"/healthz", nil, nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(respBody), `"status":"ok"`) {
			t.Fatalf("GET /healthz = %d %q", resp.StatusCode, respBody)
		}
		if calls, _, _ := env.comfyAuth.snapshot(); calls != 0 {
			t.Fatalf("comfy auth calls after health = %d, want 0", calls)
		}
	})
}

func TestNilComfyUIWebAPIRouteUsesRealConnect404(t *testing.T) {
	var connectAuthCalls atomic.Int64
	srv, err := edgeserver.New(edgeserver.Options{
		IdentityService: &fakeIdentityService{getOut: defaultGeneralAccess()},
		ModelService:    &fakeModelService{},
		Authenticator: authenticatorFunc(func(
			context.Context,
			authn.Transport,
			authn.Request,
			authn.EdgeInfo,
		) (*authn.AuthOutcome, error) {
			connectAuthCalls.Add(1)
			return nil, nil
		}),
	})
	if err != nil {
		t.Fatalf("edgeserver.New: %v", err)
	}
	app, err := edgeapp.New(edgeapp.Options{ConnectHandler: srv.Handler()})
	if err != nil {
		t.Fatalf("edgeapp.New: %v", err)
	}
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)

	resp, body := doRequest(t, ts.Client(), http.MethodPost, ts.URL+createimagecomfyui.RoutePath, []byte(`{"model":"m","params":{"prompt":"p"}}`), map[string]string{
		"Content-Type": "application/json",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST comfy route without handler = %d %s, want 404", resp.StatusCode, body)
	}
	if got := connectAuthCalls.Load(); got != 0 {
		t.Fatalf("connect auth calls = %d, want 0 on unknown path", got)
	}
}
