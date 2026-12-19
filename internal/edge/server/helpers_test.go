package server_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	modelapi "github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type resolveCall struct {
	userID      string
	workspaceID string
}

type getGeneralAccessCall struct {
	actor        app.ActorContext
	resourceType identity.ResourceType
	resourceID   string
}

type fakeIdentityService struct {
	mu           sync.Mutex
	resolveCalls []resolveCall
	resolveErr   error
	resolveOut   *app.ActorContext
	getCalls     []getGeneralAccessCall
	getOut       app.GeneralAccess
	getErr       error
}

var _ api.Service = (*fakeIdentityService)(nil)

func (f *fakeIdentityService) ResolveActor(_ context.Context, userID, workspaceID string) (app.ActorContext, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolveCalls = append(f.resolveCalls, resolveCall{userID: userID, workspaceID: workspaceID})
	if f.resolveErr != nil {
		return app.ActorContext{}, f.resolveErr
	}
	if f.resolveOut != nil {
		return *f.resolveOut, nil
	}
	return app.ActorContext{UserID: userID, WorkspaceID: workspaceID}, nil
}

func (f *fakeIdentityService) AddCollaborators(
	context.Context,
	app.ActorContext,
	app.AddCollaboratorsInput,
) (app.AddedCollaborators, error) {
	return app.AddedCollaborators{Items: []app.Collaborator{}}, nil
}

func (f *fakeIdentityService) GetGeneralAccess(
	_ context.Context,
	actor app.ActorContext,
	resourceType identity.ResourceType,
	resourceID string,
) (app.GeneralAccess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls = append(f.getCalls, getGeneralAccessCall{
		actor:        actor,
		resourceType: resourceType,
		resourceID:   resourceID,
	})
	if f.getErr != nil {
		return app.GeneralAccess{}, f.getErr
	}
	return f.getOut, nil
}

func (f *fakeIdentityService) ListCollaborators(
	context.Context,
	app.ActorContext,
	identity.ResourceType,
	string,
) ([]app.Collaborator, error) {
	return nil, nil
}

func (f *fakeIdentityService) RemoveCollaborator(
	context.Context,
	app.ActorContext,
	identity.ResourceType,
	string,
	string,
) (app.DeletedResource, error) {
	return app.DeletedResource{}, nil
}

func (f *fakeIdentityService) SetGeneralAccess(
	context.Context,
	app.ActorContext,
	app.SetGeneralAccessInput,
) (app.GeneralAccess, error) {
	return app.GeneralAccess{}, nil
}

func (f *fakeIdentityService) resolveSnapshot() []resolveCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]resolveCall(nil), f.resolveCalls...)
}

func (f *fakeIdentityService) getSnapshot() []getGeneralAccessCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]getGeneralAccessCall(nil), f.getCalls...)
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
	err   error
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
	return f.err
}

func (f *fakeModelService) FindByID(context.Context, string, string, string) (*tracing.Record, error) {
	return nil, nil
}

func (f *fakeModelService) ListRecent(context.Context, string, string, int) ([]tracing.Record, error) {
	return nil, nil
}

func (f *fakeModelService) snapshot() []recordFeedbackCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordFeedbackCall(nil), f.calls...)
}

type authnCall struct {
	transport authn.Transport
	req       authn.Request
	edge      authn.EdgeInfo
}

type fakeAuthenticator struct {
	mu     sync.Mutex
	calls  []authnCall
	handle func(ctx context.Context, transport authn.Transport, req authn.Request, edge authn.EdgeInfo) (*authn.AuthOutcome, error)
}

func (f *fakeAuthenticator) Authenticate(
	ctx context.Context,
	transport authn.Transport,
	req authn.Request,
	edge authn.EdgeInfo,
) (*authn.AuthOutcome, error) {
	f.mu.Lock()
	f.calls = append(f.calls, authnCall{transport: transport, req: req, edge: edge})
	handle := f.handle
	f.mu.Unlock()
	if handle != nil {
		return handle(ctx, transport, req, edge)
	}
	return nil, nil
}

func (f *fakeAuthenticator) snapshot() []authnCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]authnCall(nil), f.calls...)
}

type fixedAuthenticator struct {
	outcome *authn.AuthOutcome
	err     error
}

func (f fixedAuthenticator) Authenticate(
	context.Context,
	authn.Transport,
	authn.Request,
	authn.EdgeInfo,
) (*authn.AuthOutcome, error) {
	return f.outcome, f.err
}

type edgeResolverStub struct {
	mu     sync.Mutex
	edge   authn.EdgeInfo
	err    error
	handle func(ctx context.Context, req authn.Request, peerAddr string) (authn.EdgeInfo, error)
	calls  int
}

func (s *edgeResolverStub) Resolve(
	ctx context.Context,
	req authn.Request,
	peerAddr string,
) (authn.EdgeInfo, error) {
	s.mu.Lock()
	s.calls++
	handle := s.handle
	edge := s.edge
	err := s.err
	s.mu.Unlock()
	if handle != nil {
		return handle(ctx, req, peerAddr)
	}
	return edge, err
}

func (s *edgeResolverStub) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func testActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func testOutcome(t *testing.T, userID, workspaceID string) *authn.AuthOutcome {
	t.Helper()
	actor := testActor(t, userID, workspaceID)
	return &authn.AuthOutcome{
		Actor:         actor,
		PrincipalType: actor.PrincipalType(),
		Method:        "test",
	}
}

func newTestServer(t *testing.T, opts edgeserver.Options) (*edgeserver.Server, *httptest.Server) {
	t.Helper()
	srv, err := edgeserver.New(opts)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func baseOptions(auth edgeserver.Authenticator) edgeserver.Options {
	return edgeserver.Options{
		IdentityService: &fakeIdentityService{},
		ModelService:    &fakeModelService{},
		Authenticator:   auth,
	}
}

func withHeaders(headers map[string]string) connect.ClientOption {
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

func requireCode(t *testing.T, err error, want connect.Code) *connect.Error {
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

func float64Ptr(value float64) *float64 { return &value }

func validFeedbackRequest() *modelv1.RecordFeedbackRequest {
	return &modelv1.RecordFeedbackRequest{
		TracingId: "00000000-0000-4000-8000-000000000001",
		Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
		Source:    "explicit_thumbs",
		Score:     float64Ptr(0.5),
	}
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func newModelClient(ts *httptest.Server, opts ...connect.ClientOption) modelv1connect.LLMGenerationTracingServiceClient {
	return modelv1connect.NewLLMGenerationTracingServiceClient(ts.Client(), ts.URL, opts...)
}

func newIdentityClient(ts *httptest.Server, opts ...connect.ClientOption) identityv1connect.ResourcePermissionServiceClient {
	return identityv1connect.NewResourcePermissionServiceClient(ts.Client(), ts.URL, opts...)
}

func validFeedbackData(t *testing.T) *structpb.Struct {
	t.Helper()
	data, err := structpb.NewStruct(map[string]any{
		"accepted_text": "hello",
		"count":         2,
	})
	if err != nil {
		t.Fatalf("NewStruct: %v", err)
	}
	return data
}

func defaultGeneralAccess() app.GeneralAccess {
	return app.GeneralAccess{
		AccessLevel: identity.AccessEdit,
		CanManage:   true,
		CreatorID:   "owner_1",
		Visibility:  "private",
	}
}

func generalAccessRequest() *identityv1.GetGeneralAccessRequest {
	return &identityv1.GetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
		ResourceId:   "docs_1",
	}
}
