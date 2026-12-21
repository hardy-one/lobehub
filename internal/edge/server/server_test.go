package server_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestServicePathsReturnsSortedCopy(t *testing.T) {
	opts := baseOptions(fixedAuthenticator{outcome: testOutcome(t, "user_paths", "ws_paths")})
	opts.Services = []edgeserver.ServiceFactory{
		func(...connect.HandlerOption) (string, http.Handler) {
			return "/lobehub.v1.z.ZService/", http.NotFoundHandler()
		},
	}
	srv, _ := newTestServer(t, opts)
	want := []string{
		"/lobehub.v1.identity.ResourcePermissionService/",
		"/lobehub.v1.model.LLMGenerationTracingService/",
		"/lobehub.v1.z.ZService/",
	}
	got := srv.ServicePaths()
	if !slices.Equal(got, want) {
		t.Fatalf("ServicePaths() = %v, want %v", got, want)
	}
	got[0] = "mutated"
	if srv.ServicePaths()[0] != want[0] {
		t.Fatal("ServicePaths() returned a slice sharing the server's internal storage")
	}
	var nilServer *edgeserver.Server
	if paths := nilServer.ServicePaths(); paths != nil {
		t.Fatalf("nil Server.ServicePaths() = %v, want nil", paths)
	}
}

func TestNewRejectsMissingDependenciesAndInvalidServices(t *testing.T) {
	identityService := &fakeIdentityService{}
	modelService := &fakeModelService{}
	auth := &fakeAuthenticator{}
	dummyHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	var typedNilIdentity *app.ResourcePermissionService
	var typedNilAuthenticator *authn.Authenticator

	cases := []struct {
		name string
		opts edgeserver.Options
	}{
		{
			name: "missing identity",
			opts: edgeserver.Options{ModelService: modelService, Authenticator: auth},
		},
		{
			name: "missing model",
			opts: edgeserver.Options{IdentityService: identityService, Authenticator: auth},
		},
		{
			name: "missing authenticator",
			opts: edgeserver.Options{IdentityService: identityService, ModelService: modelService},
		},
		{
			name: "typed nil identity",
			opts: edgeserver.Options{
				IdentityService: typedNilIdentity,
				ModelService:    modelService,
				Authenticator:   auth,
			},
		},
		{
			name: "typed nil authenticator",
			opts: edgeserver.Options{
				IdentityService: identityService,
				ModelService:    modelService,
				Authenticator:   typedNilAuthenticator,
			},
		},
		{
			name: "nil service factory",
			opts: edgeserver.Options{
				IdentityService: identityService,
				ModelService:    modelService,
				Authenticator:   auth,
				Services:        []edgeserver.ServiceFactory{nil},
			},
		},
		{
			name: "invalid service path",
			opts: edgeserver.Options{
				IdentityService: identityService,
				ModelService:    modelService,
				Authenticator:   auth,
				Services: []edgeserver.ServiceFactory{
					func(...connect.HandlerOption) (string, http.Handler) {
						return "missing-slash", dummyHandler
					},
				},
			},
		},
		{
			name: "nil service handler",
			opts: edgeserver.Options{
				IdentityService: identityService,
				ModelService:    modelService,
				Authenticator:   auth,
				Services: []edgeserver.ServiceFactory{
					func(...connect.HandlerOption) (string, http.Handler) {
						return "/lobehub.v1.test.BrokenService/", nil
					},
				},
			},
		},
		{
			name: "duplicate service path",
			opts: edgeserver.Options{
				IdentityService: identityService,
				ModelService:    modelService,
				Authenticator:   auth,
				Services: []edgeserver.ServiceFactory{
					func(...connect.HandlerOption) (string, http.Handler) {
						return "/" + identityv1connect.ResourcePermissionServiceName + "/", dummyHandler
					},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, err := edgeserver.New(tc.opts)
			if err == nil {
				t.Fatalf("New() succeeded, want error")
			}
			if srv != nil {
				t.Fatalf("New() returned non-nil server on error")
			}
		})
	}
}

func TestHTTPServerDefaultsAndOverrides(t *testing.T) {
	srv, err := edgeserver.New(baseOptions(&fakeAuthenticator{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	defaultHTTP := srv.HTTPServer(":0")
	if defaultHTTP.Addr != ":0" {
		t.Fatalf("Addr = %q, want :0", defaultHTTP.Addr)
	}
	if defaultHTTP.Handler == nil {
		t.Fatal("Handler is nil")
	}
	if defaultHTTP.ReadHeaderTimeout != edgeserver.DefaultReadHeaderTimeout {
		t.Fatalf("ReadHeaderTimeout = %s, want %s", defaultHTTP.ReadHeaderTimeout, edgeserver.DefaultReadHeaderTimeout)
	}
	if defaultHTTP.IdleTimeout != edgeserver.DefaultIdleTimeout {
		t.Fatalf("IdleTimeout = %s, want %s", defaultHTTP.IdleTimeout, edgeserver.DefaultIdleTimeout)
	}
	if defaultHTTP.MaxHeaderBytes != edgeserver.DefaultMaxHeaderBytes {
		t.Fatalf("MaxHeaderBytes = %d, want %d", defaultHTTP.MaxHeaderBytes, edgeserver.DefaultMaxHeaderBytes)
	}

	opts := baseOptions(&fakeAuthenticator{})
	opts.ReadHeaderTimeout = 3 * time.Second
	opts.IdleTimeout = 5 * time.Second
	opts.MaxHeaderBytes = 4096
	custom, err := edgeserver.New(opts)
	if err != nil {
		t.Fatalf("New custom: %v", err)
	}
	customHTTP := custom.HTTPServer("127.0.0.1:3010")
	if customHTTP.Addr != "127.0.0.1:3010" ||
		customHTTP.ReadHeaderTimeout != 3*time.Second ||
		customHTTP.IdleTimeout != 5*time.Second ||
		customHTTP.MaxHeaderBytes != 4096 {
		t.Fatalf("custom HTTP server = %+v", customHTTP)
	}

	opts.ReadHeaderTimeout = -1
	opts.IdleTimeout = -1
	opts.MaxHeaderBytes = -1
	disabled, err := edgeserver.New(opts)
	if err != nil {
		t.Fatalf("New disabled: %v", err)
	}
	disabledHTTP := disabled.HTTPServer("")
	if disabledHTTP.ReadHeaderTimeout != 0 || disabledHTTP.IdleTimeout != 0 || disabledHTTP.MaxHeaderBytes != 0 {
		t.Fatalf("negative options must disable fields, got %+v", disabledHTTP)
	}
}

func TestNilServerAndMountSafety(t *testing.T) {
	var nilServer *edgeserver.Server
	if nilServer.Handler() == nil {
		t.Fatal("nil server Handler() returned nil")
	}
	rec := httptest.NewRecorder()
	nilServer.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/anything", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil server status = %d, want 404", rec.Code)
	}
	nilServer.Mount(nil)
	nilServer.Mount(http.NewServeMux())
	httpSrv := nilServer.HTTPServer(":0")
	if httpSrv.Handler == nil || httpSrv.ReadHeaderTimeout != edgeserver.DefaultReadHeaderTimeout {
		t.Fatalf("nil server HTTPServer = %+v", httpSrv)
	}

	srv, err := edgeserver.New(baseOptions(&fakeAuthenticator{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	srv.Mount(nil)
}

func TestDefaultTransportIsTRPCAndAuthnRequestUsesMetadataOnly(t *testing.T) {
	auth := &fakeAuthenticator{
		handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return testOutcome(t, "authn_user", "authn_ws"), nil
		},
	}
	modelSvc := &fakeModelService{}
	opts := baseOptions(auth)
	opts.ModelService = modelSvc
	_, ts := newTestServer(t, opts)

	client := newModelClient(ts, withHeaders(map[string]string{
		"X-Custom-Header":  "custom-value",
		authn.HeaderAPIKey: "sk-lh-test-key",
	}))
	if _, err := client.RecordFeedback(testContext(t), connect.NewRequest(validFeedbackRequest())); err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}

	calls := auth.snapshot()
	if len(calls) != 1 {
		t.Fatalf("authn calls = %d, want 1", len(calls))
	}
	call := calls[0]
	if call.transport != authn.TransportTRPC {
		t.Fatalf("default transport = %q, want %q", call.transport, authn.TransportTRPC)
	}
	if call.req.Method != http.MethodPost {
		t.Fatalf("authn request method = %q, want POST", call.req.Method)
	}
	if call.req.Path != modelv1connect.LLMGenerationTracingServiceRecordFeedbackProcedure {
		t.Fatalf("authn request path = %q", call.req.Path)
	}
	if call.req.Header.Get("X-Custom-Header") != "custom-value" {
		t.Fatalf("authn request header missing custom value: %v", call.req.Header)
	}
	if call.req.Header.Get(authn.HeaderAPIKey) != "sk-lh-test-key" {
		t.Fatalf("authn request header missing API key: %v", call.req.Header)
	}
	if len(call.req.Body) != 0 {
		t.Fatalf("authn request body must stay empty, got %d bytes", len(call.req.Body))
	}

	t.Run("explicit transport override", func(t *testing.T) {
		overrideAuth := &fakeAuthenticator{
			handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
				return testOutcome(t, "override_user", "override_ws"), nil
			},
		}
		overrideOpts := baseOptions(overrideAuth)
		overrideOpts.Transport = authn.TransportOpenAPI
		_, overrideTS := newTestServer(t, overrideOpts)
		if _, err := newModelClient(overrideTS).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		); err != nil {
			t.Fatalf("RecordFeedback: %v", err)
		}
		overrideCalls := overrideAuth.snapshot()
		if len(overrideCalls) != 1 || overrideCalls[0].transport != authn.TransportOpenAPI {
			t.Fatalf("override transport calls = %+v", overrideCalls)
		}
	})
}

func TestBodyPassThroughAndFutureServiceRegistration(t *testing.T) {
	const body = `{"userId":"forged_user","workspaceId":"forged_ws"}`
	const servicePath = "/lobehub.v1.test.EchoService/"

	auth := &fakeAuthenticator{
		handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return testOutcome(t, "authn_user", "authn_ws"), nil
		},
	}
	var receivedOptions []connect.HandlerOption
	opts := baseOptions(auth)
	opts.Services = []edgeserver.ServiceFactory{
		func(handlerOpts ...connect.HandlerOption) (string, http.Handler) {
			receivedOptions = append([]connect.HandlerOption(nil), handlerOpts...)
			return servicePath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				payload, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, "read body", http.StatusInternalServerError)
					return
				}
				actor, _ := kernel.ActorContextFrom(r.Context())
				if actor == nil {
					_, _ = fmt.Fprintf(w, "no-actor|%s", payload)
					return
				}
				_, _ = fmt.Fprintf(w, "%s|%s|%s", actor.UserID(), actor.WorkspaceID(), payload)
			})
		},
	}
	_, ts := newTestServer(t, opts)

	req, err := http.NewRequestWithContext(
		testContext(t),
		http.MethodPost,
		ts.URL+servicePath+"?foo=bar&baz=1",
		strings.NewReader(body),
	)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("X-Custom", "header-value")
	req.Header.Set("X-User-Id", "forged_user")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	gotBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	wantBody := "authn_user|authn_ws|" + body
	if string(gotBody) != wantBody {
		t.Fatalf("response body = %q, want %q", string(gotBody), wantBody)
	}
	if len(receivedOptions) == 0 {
		t.Fatal("ServiceFactory did not receive connect.HandlerOption values")
	}

	calls := auth.snapshot()
	if len(calls) != 1 {
		t.Fatalf("authn calls = %d, want 1", len(calls))
	}
	call := calls[0]
	if call.req.Method != http.MethodPost ||
		call.req.Path != servicePath ||
		call.req.Query.Get("foo") != "bar" ||
		call.req.Query.Get("baz") != "1" ||
		call.req.Header.Get("X-Custom") != "header-value" ||
		call.req.Header.Get("X-User-Id") != "forged_user" {
		t.Fatalf("authn request = %+v", call.req)
	}
	if len(call.req.Body) != 0 {
		t.Fatalf("authn request body = %q, want empty", string(call.req.Body))
	}

	t.Run("unauthenticated request gets no actor and body stays intact", func(t *testing.T) {
		failureAuth := &fakeAuthenticator{
			handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
				return &authn.AuthOutcome{
					PrincipalType: kernel.PrincipalAnonymous,
					AuthFailure:   "no_token",
				}, nil
			},
		}
		failureOpts := baseOptions(failureAuth)
		failureOpts.Services = opts.Services
		_, failureTS := newTestServer(t, failureOpts)
		req, err := http.NewRequestWithContext(
			testContext(t),
			http.MethodPost,
			failureTS.URL+servicePath,
			strings.NewReader(body),
		)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		failureResp, err := failureTS.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer failureResp.Body.Close()
		got, err := io.ReadAll(failureResp.Body)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if string(got) != "no-actor|"+body {
			t.Fatalf("response body = %q, want actor absent with intact body", string(got))
		}
	})
}

func TestMountRegistersRoutesWithAuthAndUnknownPaths(t *testing.T) {
	auth := &fakeAuthenticator{
		handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return testOutcome(t, "mount_user", "mount_ws"), nil
		},
	}
	modelSvc := &fakeModelService{}
	opts := baseOptions(auth)
	opts.ModelService = modelSvc
	srv, err := edgeserver.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	srv.Mount(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	if _, err := newModelClient(ts).RecordFeedback(
		testContext(t),
		connect.NewRequest(validFeedbackRequest()),
	); err != nil {
		t.Fatalf("RecordFeedback through Mount: %v", err)
	}
	calls := modelSvc.snapshot()
	if len(calls) != 1 || calls[0].userID != "mount_user" || calls[0].workspaceID != "mount_ws" {
		t.Fatalf("model calls = %+v", calls)
	}

	resp, err := ts.Client().Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("/health status = %d, want 204", resp.StatusCode)
	}

	notFound, err := ts.Client().Get(ts.URL + "/not-a-route")
	if err != nil {
		t.Fatalf("GET unknown: %v", err)
	}
	defer notFound.Body.Close()
	if notFound.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown path status = %d, want 404", notFound.StatusCode)
	}

	t.Run("unknown path bypasses authn entirely", func(t *testing.T) {
		brokenOpts := baseOptions(fixedAuthenticator{
			err: fmt.Errorf("%w: secret configuration detail", authn.ErrMisconfigured),
		})
		broken, err := edgeserver.New(brokenOpts)
		if err != nil {
			t.Fatalf("New broken: %v", err)
		}
		brokenTS := httptest.NewServer(broken.Handler())
		t.Cleanup(brokenTS.Close)
		r, err := brokenTS.Client().Get(brokenTS.URL + "/unknown")
		if err != nil {
			t.Fatalf("GET /unknown: %v", err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("unknown path status = %d, want 404", r.StatusCode)
		}
	})

	t.Run("unknown procedure under mounted service prefix returns 404", func(t *testing.T) {
		target := ts.URL + "/" + identityv1connect.ResourcePermissionServiceName + "/NoSuchProcedure"
		req, err := http.NewRequestWithContext(testContext(t), http.MethodPost, target, strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		r, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("POST unknown procedure: %v", err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("unknown procedure status = %d, want 404", r.StatusCode)
		}
	})
}

func TestHandlerOptionsPassThroughAndRequestBodyLimit(t *testing.T) {
	auth := &fakeAuthenticator{
		handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return testOutcome(t, "opts_user", "opts_ws"), nil
		},
	}
	interceptor := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			res, err := next(ctx, req)
			if err == nil {
				res.Header().Set("X-Test-Handler-Option", "applied")
			}
			return res, err
		}
	})
	opts := baseOptions(auth)
	opts.HandlerOptions = []connect.HandlerOption{connect.WithInterceptors(interceptor)}
	_, ts := newTestServer(t, opts)
	resp, err := newModelClient(ts).RecordFeedback(
		testContext(t),
		connect.NewRequest(validFeedbackRequest()),
	)
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	if got := resp.Header().Get("X-Test-Handler-Option"); got != "applied" {
		t.Fatalf("handler option interceptor header = %q, want applied", got)
	}

	t.Run("request body limit maps to resource exhausted", func(t *testing.T) {
		modelSvc := &fakeModelService{}
		limitOpts := baseOptions(auth)
		limitOpts.ModelService = modelSvc
		limitOpts.MaxRequestBodyBytes = 64
		_, limitTS := newTestServer(t, limitOpts)

		request := validFeedbackRequest()
		request.Source = strings.Repeat("a", 512)
		_, err := newModelClient(limitTS).RecordFeedback(
			testContext(t),
			connect.NewRequest(request),
		)
		connectErr := requireCode(t, err, connect.CodeResourceExhausted)
		if strings.Contains(connectErr.Error(), "secret") {
			t.Fatalf("body limit error leaked detail: %q", connectErr.Error())
		}
		if calls := modelSvc.snapshot(); len(calls) != 0 {
			t.Fatalf("model service called %d times for oversized body", len(calls))
		}
	})
}

func TestAuthenticatorErrorsAndEdgeResolverFailureAreSafe(t *testing.T) {
	t.Run("misconfigured authenticator maps to unavailable without leaking", func(t *testing.T) {
		identitySvc := &fakeIdentityService{}
		modelSvc := &fakeModelService{}
		auth := fixedAuthenticator{
			err: fmt.Errorf("%w: missing secret key super-secret-value", authn.ErrMisconfigured),
		}
		opts := edgeserver.Options{
			IdentityService: identitySvc,
			ModelService:    modelSvc,
			Authenticator:   auth,
		}
		_, ts := newTestServer(t, opts)

		_, modelErr := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, modelErr, connect.CodeUnavailable)
		if connectErr.Message() != "authentication unavailable" {
			t.Fatalf("message = %q, want authentication unavailable", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "super-secret") ||
			strings.Contains(connectErr.Error(), "secret key") {
			t.Fatalf("misconfigured error leaked detail: %q", connectErr.Error())
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("error must not carry details: %+v", connectErr.Details())
		}

		_, identityErr := newIdentityClient(ts).GetGeneralAccess(
			testContext(t),
			connect.NewRequest(generalAccessRequest()),
		)
		requireCode(t, identityErr, connect.CodeUnavailable)

		if len(modelSvc.snapshot()) != 0 || len(identitySvc.resolveSnapshot()) != 0 {
			t.Fatal("handlers must not run when authentication fails")
		}
	})

	t.Run("unexpected authenticator error maps to internal without leaking", func(t *testing.T) {
		modelSvc := &fakeModelService{}
		opts := baseOptions(fixedAuthenticator{
			err: errors.New("auth backend exploded payload=leak-value"),
		})
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		_, err := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "authentication failed" {
			t.Fatalf("message = %q, want authentication failed", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "leak-value") ||
			strings.Contains(connectErr.Error(), "exploded") {
			t.Fatalf("internal auth error leaked detail: %q", connectErr.Error())
		}
		if len(modelSvc.snapshot()) != 0 {
			t.Fatal("model handler must not run on authn error")
		}
	})

	t.Run("edge resolver error stops before auth and leaks nothing", func(t *testing.T) {
		auth := &fakeAuthenticator{
			handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
				return testOutcome(t, "should_not_run", ""), nil
			},
		}
		resolver := &edgeResolverStub{err: errors.New("geo database secret=top-secret")}
		modelSvc := &fakeModelService{}
		opts := baseOptions(auth)
		opts.ModelService = modelSvc
		opts.EdgeResolver = resolver
		_, ts := newTestServer(t, opts)

		_, err := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "authentication failed" {
			t.Fatalf("message = %q, want authentication failed", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "top-secret") ||
			strings.Contains(connectErr.Error(), "geo") {
			t.Fatalf("edge resolver error leaked detail: %q", connectErr.Error())
		}
		if resolver.callCount() != 1 {
			t.Fatalf("resolver calls = %d, want 1", resolver.callCount())
		}
		if len(auth.snapshot()) != 0 || len(modelSvc.snapshot()) != 0 {
			t.Fatal("authn and handlers must not run after resolver failure")
		}
	})
}

func TestConnectProtoJSONAndDefaultRequestShape(t *testing.T) {
	auth := &fakeAuthenticator{
		handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return testOutcome(t, "json_user", "json_ws"), nil
		},
	}
	opts := baseOptions(auth)
	modelSvc := &fakeModelService{}
	opts.ModelService = modelSvc
	_, ts := newTestServer(t, opts)

	req := &modelv1.RecordFeedbackRequest{
		TracingId: "00000000-0000-4000-8000-000000000001",
		Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE,
		Source:    "proto_json",
	}
	if _, err := newModelClient(ts, connect.WithProtoJSON()).RecordFeedback(testContext(t), connect.NewRequest(req)); err != nil {
		t.Fatalf("protojson RecordFeedback: %v", err)
	}
	calls := modelSvc.snapshot()
	if len(calls) != 1 ||
		calls[0].userID != "json_user" ||
		calls[0].workspaceID != "json_ws" ||
		calls[0].params.Signal != "negative" ||
		calls[0].params.Source != "proto_json" {
		t.Fatalf("calls = %+v", calls)
	}
}
