package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	identityapp "github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	modelapi "github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	edgeapp "github.com/hardy-one/lobehub-native/internal/edge/app"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type getAccessCall struct {
	actor        identityapp.ActorContext
	resourceType identity.ResourceType
	resourceID   string
}

type fakeIdentityService struct {
	mu       sync.Mutex
	getOut   identityapp.GeneralAccess
	getCalls []getAccessCall
}

var _ api.Service = (*fakeIdentityService)(nil)

func (f *fakeIdentityService) ResolveActor(_ context.Context, userID, workspaceID string) (identityapp.ActorContext, error) {
	return identityapp.ActorContext{UserID: userID, WorkspaceID: workspaceID}, nil
}

func (f *fakeIdentityService) AddCollaborators(
	context.Context,
	identityapp.ActorContext,
	identityapp.AddCollaboratorsInput,
) (identityapp.AddedCollaborators, error) {
	return identityapp.AddedCollaborators{Items: []identityapp.Collaborator{}}, nil
}

func (f *fakeIdentityService) GetGeneralAccess(
	_ context.Context,
	actor identityapp.ActorContext,
	resourceType identity.ResourceType,
	resourceID string,
) (identityapp.GeneralAccess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls = append(f.getCalls, getAccessCall{
		actor:        actor,
		resourceType: resourceType,
		resourceID:   resourceID,
	})
	return f.getOut, nil
}

func (f *fakeIdentityService) ListCollaborators(
	context.Context,
	identityapp.ActorContext,
	identity.ResourceType,
	string,
) ([]identityapp.Collaborator, error) {
	return nil, nil
}

func (f *fakeIdentityService) RemoveCollaborator(
	context.Context,
	identityapp.ActorContext,
	identity.ResourceType,
	string,
	string,
) (identityapp.DeletedResource, error) {
	return identityapp.DeletedResource{}, nil
}

func (f *fakeIdentityService) SetGeneralAccess(
	context.Context,
	identityapp.ActorContext,
	identityapp.SetGeneralAccessInput,
) (identityapp.GeneralAccess, error) {
	return identityapp.GeneralAccess{}, nil
}

func (f *fakeIdentityService) callsSnapshot() []getAccessCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]getAccessCall(nil), f.getCalls...)
}

type recordFeedbackCall struct {
	userID      string
	workspaceID string
	tracingID   string
	params      tracing.FeedbackParams
}

type fakeModelService struct {
	mu    sync.Mutex
	calls []recordFeedbackCall
}

var _ modelapi.Service = (*fakeModelService)(nil)

func (f *fakeModelService) RecordFeedback(
	_ context.Context,
	userID string,
	workspaceID string,
	tracingID string,
	params tracing.FeedbackParams,
) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, recordFeedbackCall{
		userID:      userID,
		workspaceID: workspaceID,
		tracingID:   tracingID,
		params:      params,
	})
	return nil
}

func (f *fakeModelService) FindByID(context.Context, string, string, string) (*tracing.Record, error) {
	return nil, nil
}

func (f *fakeModelService) ListRecent(context.Context, string, string, int) ([]tracing.Record, error) {
	return nil, nil
}

func (f *fakeModelService) callsSnapshot() []recordFeedbackCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordFeedbackCall(nil), f.calls...)
}

type authenticatorFunc func(
	ctx context.Context,
	transport authn.Transport,
	req authn.Request,
	edge authn.EdgeInfo,
) (*authn.AuthOutcome, error)

func (f authenticatorFunc) Authenticate(
	ctx context.Context,
	transport authn.Transport,
	req authn.Request,
	edge authn.EdgeInfo,
) (*authn.AuthOutcome, error) {
	return f(ctx, transport, req, edge)
}

func browserOutcome(userID, workspaceID string) (*authn.AuthOutcome, error) {
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		return nil, err
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		return nil, err
	}
	return &authn.AuthOutcome{
		Actor:         actor,
		PrincipalType: kernel.PrincipalBrowserSession,
		Method:        "test",
	}, nil
}

func withConnectHeaders(headers map[string]string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(
		func(next connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
				for key, value := range headers {
					req.Header().Set(key, value)
				}
				return next(ctx, req)
			}
		},
	))
}

func requireConnectCode(t *testing.T, err error, want connect.Code) *connect.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Connect error %s, got nil", want)
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("expected *connect.Error, got %T: %v", err, err)
	}
	if connectErr.Code() != want {
		t.Fatalf("code = %s, want %s (message: %q)", connectErr.Code(), want, connectErr.Message())
	}
	return connectErr
}

func defaultGeneralAccess() identityapp.GeneralAccess {
	return identityapp.GeneralAccess{
		AccessLevel: identity.AccessEdit,
		CanManage:   true,
		CreatorID:   "owner_1",
		Visibility:  "private",
	}
}

func TestRealConnectServerThroughAppMux(t *testing.T) {
	identitySvc := &fakeIdentityService{getOut: defaultGeneralAccess()}
	modelSvc := &fakeModelService{}
	var authCalls atomic.Int64

	auth := authenticatorFunc(func(
		_ context.Context,
		transport authn.Transport,
		req authn.Request,
		_ authn.EdgeInfo,
	) (*authn.AuthOutcome, error) {
		authCalls.Add(1)
		if transport != authn.TransportTRPC {
			return nil, fmt.Errorf("transport = %q, want trpc", transport)
		}
		user := req.HeaderValue("X-Test-Actor")
		if user == "" {
			return nil, nil
		}
		return browserOutcome(user, "ws-"+user)
	})

	const echoPath = "/lobehub.v1.test.Echo/Echo"
	echoBodies := make(chan []byte, 1)
	echoFactory := func(...connect.HandlerOption) (string, http.Handler) {
		return echoPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read failed", http.StatusBadRequest)
				return
			}
			echoBodies <- body
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "echo-ok")
		})
	}

	srv, err := edgeserver.New(edgeserver.Options{
		IdentityService: identitySvc,
		ModelService:    modelSvc,
		Authenticator:   auth,
		Services:        []edgeserver.ServiceFactory{echoFactory},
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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	identityClient := identityv1connect.NewResourcePermissionServiceClient(ts.Client(), ts.URL)

	// Health is served by app and never invokes the Connect authenticator.
	resp, body := doRequest(t, ts.Client(), http.MethodGet, ts.URL+"/healthz", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("GET /healthz = %d %q", resp.StatusCode, body)
	}
	if got := authCalls.Load(); got != 0 {
		t.Fatalf("auth calls after health = %d, want 0", got)
	}

	// Unauthenticated ConnectRPC call is rejected by the edge server without
	// calling the identity service.
	_, err = identityClient.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
		ResourceId:   "docs_1",
	}))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	if got := authCalls.Load(); got != 1 {
		t.Fatalf("auth calls after anonymous RPC = %d, want 1", got)
	}
	if calls := identitySvc.callsSnapshot(); len(calls) != 0 {
		t.Fatalf("identity service called %d times without actor", len(calls))
	}

	// Authenticated identity RPC keeps the real actor and ignores spoof headers.
	authedIdentity := identityv1connect.NewResourcePermissionServiceClient(
		ts.Client(),
		ts.URL,
		withConnectHeaders(map[string]string{
			"X-Test-Actor":   "alice",
			"X-User-Id":      "mallory",
			"X-Workspace-Id": "evil-workspace",
		}),
	)
	connectResp, err := authedIdentity.GetGeneralAccess(
		ctx,
		connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
			ResourceId:   "docs_1",
		}),
	)
	if err != nil {
		t.Fatalf("GetGeneralAccess: %v", err)
	}
	if connectResp.Msg.GetCreatorId() != "owner_1" || !connectResp.Msg.GetCanManage() {
		t.Fatalf("GetGeneralAccess response = %+v", connectResp.Msg)
	}
	calls := identitySvc.callsSnapshot()
	if len(calls) != 1 {
		t.Fatalf("identity calls = %d, want 1", len(calls))
	}
	if calls[0].actor.UserID != "alice" || calls[0].actor.WorkspaceID != "ws-alice" {
		t.Fatalf("identity actor = %+v, want alice/ws-alice", calls[0].actor)
	}
	if calls[0].resourceType != identity.ResourceDocument || calls[0].resourceID != "docs_1" {
		t.Fatalf("identity params = (%s, %s)", calls[0].resourceType, calls[0].resourceID)
	}

	// Authenticated model RPC succeeds through the same mux.
	authedModel := modelv1connect.NewLLMGenerationTracingServiceClient(
		ts.Client(),
		ts.URL,
		withConnectHeaders(map[string]string{"X-Test-Actor": "bob"}),
	)
	_, err = authedModel.RecordFeedback(
		ctx,
		connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: "00000000-0000-4000-8000-000000000001",
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
			Score:     float64Ptr(0.25),
		}),
	)
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	modelCalls := modelSvc.callsSnapshot()
	if len(modelCalls) != 1 {
		t.Fatalf("model calls = %d, want 1", len(modelCalls))
	}
	if modelCalls[0].userID != "bob" || modelCalls[0].workspaceID != "ws-bob" ||
		modelCalls[0].tracingID != "00000000-0000-4000-8000-000000000001" ||
		modelCalls[0].params.Signal != tracing.FeedbackSignalPositive ||
		modelCalls[0].params.Source != "explicit_thumbs" {
		t.Fatalf("model call = %+v", modelCalls[0])
	}

	// Unknown and webapi-prefixed paths reach the Connect handler's own 404
	// without invoking authn or the optional ComfyUI route (which is nil here).
	authBefore404 := authCalls.Load()
	for _, path := range []string{"/not-found", edgeapp.ComfyUIWebAPIPath, edgeapp.ComfyUIWebAPIPath + "/extra"} {
		resp, body := doRequest(t, ts.Client(), http.MethodPost, ts.URL+path, []byte("{}"), map[string]string{"Content-Type": "application/json"})
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("POST %s = %d %q, want 404", path, resp.StatusCode, body)
		}
	}
	if got := authCalls.Load(); got != authBefore404 {
		t.Fatalf("auth calls after unknown paths = %d, want %d", got, authBefore404)
	}

	// Custom Connect service receives the raw request body byte-for-byte
	// after passing through the app mux and edge authn.
	rawBody := []byte("raw\x00body\nline-\xe2\x9c\x93")
	echoReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+echoPath, bytesReader(rawBody))
	if err != nil {
		t.Fatalf("NewRequest echo: %v", err)
	}
	echoReq.Header.Set("X-Test-Actor", "echo-user")
	echoReq.Header.Set("Content-Type", "application/octet-stream")
	echoResp, err := ts.Client().Do(echoReq)
	if err != nil {
		t.Fatalf("echo request: %v", err)
	}
	echoBody, err := io.ReadAll(echoResp.Body)
	_ = echoResp.Body.Close()
	if err != nil {
		t.Fatalf("read echo response: %v", err)
	}
	if echoResp.StatusCode != http.StatusOK || string(echoBody) != "echo-ok" {
		t.Fatalf("echo response = %d %q", echoResp.StatusCode, echoBody)
	}
	select {
	case got := <-echoBodies:
		if string(got) != string(rawBody) {
			t.Fatalf("echo body = %q, want %q", got, rawBody)
		}
	default:
		t.Fatal("echo service did not receive the request")
	}

	// Concurrent identity RPCs keep actor/request isolation and health checks
	// stay independent of authn.
	const workers = 24
	const healthWorkers = 12
	beforeCalls := len(identitySvc.callsSnapshot())
	authBeforeConcurrent := authCalls.Load()

	errCh := make(chan error, workers+healthWorkers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			user := fmt.Sprintf("user-%02d", i)
			resourceID := fmt.Sprintf("docs_%02d", i)
			reqCtx, reqCancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer reqCancel()
			client := identityv1connect.NewResourcePermissionServiceClient(
				ts.Client(),
				ts.URL,
				withConnectHeaders(map[string]string{
					"X-Test-Actor":   user,
					"X-User-Id":      fmt.Sprintf("spoof-%d", i),
					"X-Workspace-Id": "spoof-workspace",
				}),
			)
			rpcResp, rpcErr := client.GetGeneralAccess(reqCtx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
				ResourceId:   resourceID,
			}))
			if rpcErr != nil {
				errCh <- fmt.Errorf("worker %d GetGeneralAccess: %w", i, rpcErr)
				return
			}
			if rpcResp.Msg.GetCreatorId() != "owner_1" {
				errCh <- fmt.Errorf("worker %d response creator = %q", i, rpcResp.Msg.GetCreatorId())
			}
		}(i)
	}
	for i := 0; i < healthWorkers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			reqCtx, reqCancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer reqCancel()
			req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, ts.URL+"/healthz", nil)
			if reqErr != nil {
				errCh <- reqErr
				return
			}
			hResp, doErr := ts.Client().Do(req)
			if doErr != nil {
				errCh <- fmt.Errorf("health worker %d: %w", i, doErr)
				return
			}
			_, _ = io.Copy(io.Discard, hResp.Body)
			_ = hResp.Body.Close()
			if hResp.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("health worker %d status = %d", i, hResp.StatusCode)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	if got := authCalls.Load() - authBeforeConcurrent; got != int64(workers) {
		t.Fatalf("concurrent auth calls = %d, want %d", got, workers)
	}
	concurrentCalls := identitySvc.callsSnapshot()[beforeCalls:]
	if len(concurrentCalls) != workers {
		t.Fatalf("concurrent identity calls = %d, want %d", len(concurrentCalls), workers)
	}
	for _, call := range concurrentCalls {
		var index int
		if _, scanErr := fmt.Sscanf(call.resourceID, "docs_%d", &index); scanErr != nil {
			t.Fatalf("unexpected resource id %q: %v", call.resourceID, scanErr)
		}
		wantUser := fmt.Sprintf("user-%02d", index)
		if call.actor.UserID != wantUser || call.actor.WorkspaceID != "ws-"+wantUser {
			t.Fatalf("resource %s saw actor %+v, want %s/ws-%s", call.resourceID, call.actor, wantUser, wantUser)
		}
	}
}

func float64Ptr(value float64) *float64 { return &value }

func bytesReader(data []byte) io.Reader { return strings.NewReader(string(data)) }
