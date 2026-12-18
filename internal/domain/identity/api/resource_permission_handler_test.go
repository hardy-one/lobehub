package api_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type resolveCall struct {
	userID      string
	workspaceID string
}

type fakeService struct {
	resolveActor app.ActorContext
	resolveErr   error
	resolveCalls []resolveCall

	opCalls int

	addActor app.ActorContext
	addInput app.AddCollaboratorsInput
	addOut   app.AddedCollaborators
	addErr   error

	getActor        app.ActorContext
	getResourceType identity.ResourceType
	getResourceID   string
	getOut          app.GeneralAccess
	getErr          error

	listActor        app.ActorContext
	listResourceType identity.ResourceType
	listResourceID   string
	listOut          []app.Collaborator
	listErr          error

	removeActor        app.ActorContext
	removeResourceType identity.ResourceType
	removeResourceID   string
	removeUserID       string
	removeOut          app.DeletedResource
	removeErr          error

	setActor app.ActorContext
	setInput app.SetGeneralAccessInput
	setOut   app.GeneralAccess
	setErr   error
}

func (f *fakeService) ResolveActor(_ context.Context, userID, workspaceID string) (app.ActorContext, error) {
	f.resolveCalls = append(f.resolveCalls, resolveCall{userID: userID, workspaceID: workspaceID})
	if f.resolveErr != nil {
		return app.ActorContext{}, f.resolveErr
	}
	actor := f.resolveActor
	if actor.UserID == "" && actor.WorkspaceID == "" {
		actor = app.ActorContext{UserID: userID, WorkspaceID: workspaceID}
	}
	return actor, nil
}

func (f *fakeService) AddCollaborators(_ context.Context, actor app.ActorContext, input app.AddCollaboratorsInput) (app.AddedCollaborators, error) {
	f.opCalls++
	f.addActor = actor
	f.addInput = input
	return f.addOut, f.addErr
}

func (f *fakeService) GetGeneralAccess(_ context.Context, actor app.ActorContext, resourceType identity.ResourceType, resourceID string) (app.GeneralAccess, error) {
	f.opCalls++
	f.getActor = actor
	f.getResourceType = resourceType
	f.getResourceID = resourceID
	return f.getOut, f.getErr
}

func (f *fakeService) ListCollaborators(_ context.Context, actor app.ActorContext, resourceType identity.ResourceType, resourceID string) ([]app.Collaborator, error) {
	f.opCalls++
	f.listActor = actor
	f.listResourceType = resourceType
	f.listResourceID = resourceID
	return f.listOut, f.listErr
}

func (f *fakeService) RemoveCollaborator(_ context.Context, actor app.ActorContext, resourceType identity.ResourceType, resourceID, targetUserID string) (app.DeletedResource, error) {
	f.opCalls++
	f.removeActor = actor
	f.removeResourceType = resourceType
	f.removeResourceID = resourceID
	f.removeUserID = targetUserID
	return f.removeOut, f.removeErr
}

func (f *fakeService) SetGeneralAccess(_ context.Context, actor app.ActorContext, input app.SetGeneralAccessInput) (app.GeneralAccess, error) {
	f.opCalls++
	f.setActor = actor
	f.setInput = input
	return f.setOut, f.setErr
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

func newH2CClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

type testServer struct {
	url    string
	client identityv1connect.ResourcePermissionServiceClient
	h2c    *http.Client
}

func startServer(t *testing.T, svc api.Service, actor *kernel.ActorContext, opts ...connect.ClientOption) testServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewResourcePermissionHandler(svc).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newH2CClient(t)
	client := identityv1connect.NewResourcePermissionServiceClient(httpClient, server.URL, opts...)
	return testServer{url: server.URL, client: client, h2c: httpClient}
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

func TestResourcePermissionConnectRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	created := time.Date(2026, 12, 19, 4, 30, 0, 123456000, time.UTC)
	avatar := "https://avatar.example/u_a.png"
	email := "u_a@example.com"
	fullName := "Member A"
	username := "membera"
	resolvedActor := app.ActorContext{
		UserID:      "actor_resolved",
		WorkspaceID: "ws_actor",
		Membership:  identity.WorkspaceMembership{State: identity.MembershipStateActive, RawRole: "member"},
	}

	fake := &fakeService{
		resolveActor: resolvedActor,
		addOut: app.AddedCollaborators{Items: []app.Collaborator{
			{
				AccessLevel: identity.AccessEdit,
				CreatedAt:   created,
				User: &app.UserProfile{
					Avatar:   &avatar,
					Email:    &email,
					FullName: &fullName,
					ID:       "u_a",
					Username: &username,
				},
				UserID: "u_a",
			},
			{
				AccessLevel: identity.AccessView,
				CreatedAt:   created.Add(time.Second),
				User:        nil,
				UserID:      "u_b",
			},
		}},
		getOut: app.GeneralAccess{
			AccessLevel: identity.AccessUse,
			CanManage:   true,
			CreatorID:   "u_owner",
			Visibility:  "private",
		},
		listOut: []app.Collaborator{
			{
				AccessLevel: identity.AccessView,
				CreatedAt:   created,
				User:        &app.UserProfile{ID: "u_a", Avatar: &avatar},
				UserID:      "u_a",
			},
		},
		removeOut: app.DeletedResource{Deleted: true, ID: "u_a"},
		setOut: app.GeneralAccess{
			AccessLevel: identity.AccessEdit,
			CanManage:   true,
			CreatorID:   "u_owner",
			Visibility:  "public",
		},
	}
	actor := testActor(t, "actor_from_authn", "ws_from_authn")
	server := startServer(t, fake, actor)

	t.Run("addCollaborators", func(t *testing.T) {
		resp, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT_GROUP,
			ResourceId:   "group_1",
			AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE,
			UserIds:      []string{"u_a", "u_b"},
		}))
		if err != nil {
			t.Fatalf("AddCollaborators: %v", err)
		}
		if fake.addInput.ResourceType != identity.ResourceAgentGroup ||
			fake.addInput.ResourceID != "group_1" ||
			fake.addInput.AccessLevel != identity.AccessUse ||
			len(fake.addInput.UserIDs) != 2 ||
			fake.addInput.UserIDs[0] != "u_a" || fake.addInput.UserIDs[1] != "u_b" {
			t.Fatalf("mapped input = %+v", fake.addInput)
		}
		if !reflect.DeepEqual(fake.addActor, resolvedActor) {
			t.Fatalf("operation actor = %+v, want resolved actor %+v", fake.addActor, resolvedActor)
		}
		items := resp.Msg.GetItems()
		if len(items) != 2 {
			t.Fatalf("items = %d, want 2", len(items))
		}
		first := items[0]
		if first.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT ||
			first.GetUserId() != "u_a" {
			t.Fatalf("first = %+v", first)
		}
		if !first.GetCreatedAt().AsTime().Equal(created) {
			t.Fatalf("createdAt = %v, want %v", first.GetCreatedAt().AsTime(), created)
		}
		profile := first.GetUser()
		if profile == nil || profile.GetId() != "u_a" ||
			profile.Avatar == nil || *profile.Avatar != avatar ||
			profile.Email == nil || *profile.Email != email ||
			profile.FullName == nil || *profile.FullName != fullName ||
			profile.Username == nil || *profile.Username != username {
			t.Fatalf("profile = %+v", profile)
		}
		second := items[1]
		if second.GetUser() != nil {
			t.Fatalf("missing profile must map to unset user, got %+v", second.GetUser())
		}
		if second.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW ||
			!second.GetCreatedAt().AsTime().Equal(created.Add(time.Second)) {
			t.Fatalf("second = %+v", second)
		}
	})

	t.Run("getGeneralAccess", func(t *testing.T) {
		resp, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
			ResourceId:   "doc_1",
		}))
		if err != nil {
			t.Fatalf("GetGeneralAccess: %v", err)
		}
		if fake.getResourceType != identity.ResourceDocument || fake.getResourceID != "doc_1" {
			t.Fatalf("mapped request = (%s, %s)", fake.getResourceType, fake.getResourceID)
		}
		if !reflect.DeepEqual(fake.getActor, resolvedActor) {
			t.Fatalf("operation actor = %+v, want %+v", fake.getActor, resolvedActor)
		}
		msg := resp.Msg
		if msg.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE ||
			!msg.GetCanManage() ||
			msg.GetCreatorId() != "u_owner" ||
			msg.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PRIVATE {
			t.Fatalf("response = %+v", msg)
		}
	})

	t.Run("listCollaborators", func(t *testing.T) {
		resp, err := server.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_KNOWLEDGE_BASE,
			ResourceId:   "kb_1",
		}))
		if err != nil {
			t.Fatalf("ListCollaborators: %v", err)
		}
		if fake.listResourceType != identity.ResourceKnowledgeBase || fake.listResourceID != "kb_1" {
			t.Fatalf("mapped request = (%s, %s)", fake.listResourceType, fake.listResourceID)
		}
		items := resp.Msg.GetItems()
		if len(items) != 1 || items[0].GetUserId() != "u_a" ||
			items[0].GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW ||
			items[0].GetUser() == nil || items[0].GetUser().GetId() != "u_a" {
			t.Fatalf("items = %+v", items)
		}
		if items[0].GetUser().Email != nil || items[0].GetUser().FullName != nil {
			t.Fatalf("nil optional profile fields must stay unset: %+v", items[0].GetUser())
		}
	})

	t.Run("removeCollaborator", func(t *testing.T) {
		resp, err := server.client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
			UserId:       "u_a",
		}))
		if err != nil {
			t.Fatalf("RemoveCollaborator: %v", err)
		}
		if fake.removeResourceType != identity.ResourceAgent ||
			fake.removeResourceID != "agent_1" || fake.removeUserID != "u_a" {
			t.Fatalf("mapped request = (%s, %s, %s)", fake.removeResourceType, fake.removeResourceID, fake.removeUserID)
		}
		if !resp.Msg.GetDeleted() || resp.Msg.GetId() != "u_a" {
			t.Fatalf("response = %+v", resp.Msg)
		}
	})

	t.Run("setGeneralAccess legacy role", func(t *testing.T) {
		role := identityv1.LegacyRole_LEGACY_ROLE_VIEWER
		fake.setOut = app.GeneralAccess{
			AccessLevel: identity.AccessView,
			CanManage:   true,
			CreatorID:   "u_owner",
			Visibility:  "private",
		}
		resp, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
			ResourceId:   "doc_1",
			Role:         &role,
		}))
		if err != nil {
			t.Fatalf("SetGeneralAccess: %v", err)
		}
		if fake.setInput.ResourceType != identity.ResourceDocument ||
			fake.setInput.ResourceID != "doc_1" ||
			fake.setInput.AccessLevel != nil ||
			fake.setInput.LegacyRole != "viewer" {
			t.Fatalf("mapped input = %+v", fake.setInput)
		}
		if resp.Msg.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW ||
			!resp.Msg.GetCanManage() ||
			resp.Msg.GetCreatorId() != "u_owner" ||
			resp.Msg.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PRIVATE {
			t.Fatalf("response = %+v", resp.Msg)
		}
	})

	t.Run("setGeneralAccess explicit access level wins and legacy editor maps", func(t *testing.T) {
		level := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE
		role := identityv1.LegacyRole_LEGACY_ROLE_EDITOR
		fake.setOut = app.GeneralAccess{
			AccessLevel: identity.AccessUse,
			CanManage:   true,
			CreatorID:   "u_owner",
			Visibility:  "public",
		}
		resp, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
			AccessLevel:  &level,
			Role:         &role,
		}))
		if err != nil {
			t.Fatalf("SetGeneralAccess: %v", err)
		}
		if fake.setInput.AccessLevel == nil || *fake.setInput.AccessLevel != identity.AccessUse ||
			fake.setInput.LegacyRole != "editor" {
			t.Fatalf("mapped input = %+v", fake.setInput)
		}
		if resp.Msg.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE ||
			resp.Msg.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PUBLIC {
			t.Fatalf("response = %+v", resp.Msg)
		}
	})

	// Every RPC must resolve the actor using the authn-supplied user/workspace,
	// never request data. resolveCalls count matches the six calls above.
	if len(fake.resolveCalls) != 6 {
		t.Fatalf("ResolveActor calls = %d, want 6", len(fake.resolveCalls))
	}
	for _, call := range fake.resolveCalls {
		if call.userID != "actor_from_authn" || call.workspaceID != "ws_from_authn" {
			t.Fatalf("ResolveActor got (%q, %q), want authn actor identity", call.userID, call.workspaceID)
		}
	}
}

func TestResourcePermissionEnumMappings(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fake := &fakeService{
		resolveActor: app.ActorContext{UserID: "user_1", WorkspaceID: "ws_1"},
		getOut: app.GeneralAccess{
			AccessLevel: identity.AccessEdit,
			CanManage:   false,
			CreatorID:   "user_owner",
			Visibility:  "public",
		},
	}
	server := startServer(t, fake, testActor(t, "user_1", "ws_1"))

	resourceTypes := []struct {
		proto identityv1.PermissionResourceType
		want  identity.ResourceType
	}{
		{identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT, identity.ResourceAgent},
		{identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT_GROUP, identity.ResourceAgentGroup},
		{identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT, identity.ResourceDocument},
		{identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_KNOWLEDGE_BASE, identity.ResourceKnowledgeBase},
	}
	for _, tc := range resourceTypes {
		if _, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: tc.proto,
			ResourceId:   "res_1",
		})); err != nil {
			t.Fatalf("GetGeneralAccess(%s): %v", tc.proto, err)
		}
		if fake.getResourceType != tc.want {
			t.Fatalf("resource type %s mapped to %s, want %s", tc.proto, fake.getResourceType, tc.want)
		}
	}

	accessLevels := []struct {
		proto identityv1.ResourceAccessLevel
		want  identity.AccessLevel
	}{
		{identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW, identity.AccessView},
		{identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE, identity.AccessUse},
		{identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT, identity.AccessEdit},
	}
	for _, tc := range accessLevels {
		fake.addOut = app.AddedCollaborators{Items: []app.Collaborator{}}
		if _, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
			AccessLevel:  tc.proto,
			UserIds:      []string{"user_1"},
		})); err != nil {
			t.Fatalf("AddCollaborators(%s): %v", tc.proto, err)
		}
		if fake.addInput.AccessLevel != tc.want {
			t.Fatalf("access level %s mapped to %s, want %s", tc.proto, fake.addInput.AccessLevel, tc.want)
		}
	}
}

func TestResourcePermissionProtoJSONAndRawJSONShape(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	created := time.Date(2026, 12, 19, 4, 30, 0, 0, time.UTC)
	avatar := "https://avatar/a.png"
	fake := &fakeService{
		resolveActor: app.ActorContext{UserID: "user_1", WorkspaceID: "ws_1"},
		getOut: app.GeneralAccess{
			AccessLevel: identity.AccessEdit,
			CanManage:   true,
			CreatorID:   "user_owner",
			Visibility:  "public",
		},
		addOut: app.AddedCollaborators{Items: []app.Collaborator{{
			AccessLevel: identity.AccessView,
			CreatedAt:   created,
			User:        &app.UserProfile{ID: "user_member", Avatar: &avatar},
			UserID:      "user_member",
		}}},
	}
	actor := testActor(t, "user_1", "ws_1")
	server := startServer(t, fake, actor, connect.WithProtoJSON())

	if _, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_KNOWLEDGE_BASE,
		ResourceId:   "kb_json",
	})); err != nil {
		t.Fatalf("GetGeneralAccess JSON: %v", err)
	}
	if fake.getResourceType != identity.ResourceKnowledgeBase || fake.getResourceID != "kb_json" {
		t.Fatalf("JSON request mapped to (%s, %s)", fake.getResourceType, fake.getResourceID)
	}

	addResp, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_json",
		AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW,
		UserIds:      []string{"user_member"},
	}))
	if err != nil {
		t.Fatalf("AddCollaborators JSON: %v", err)
	}
	if len(addResp.Msg.GetItems()) != 1 {
		t.Fatalf("items = %+v", addResp.Msg.GetItems())
	}
	item := addResp.Msg.GetItems()[0]
	if item.GetUser() == nil || item.GetUser().GetId() != "user_member" ||
		item.GetUser().Avatar == nil || *item.GetUser().Avatar != avatar ||
		item.GetUser().Email != nil || item.GetUser().FullName != nil ||
		!item.GetCreatedAt().AsTime().Equal(created) {
		t.Fatalf("json collaborator = %+v", item)
	}

	// Raw Connect JSON body uses baseline camelCase names and returns camelCase
	// response fields.
	rawReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		server.url+"/"+identityv1connect.ResourcePermissionServiceName+"/GetGeneralAccess",
		strings.NewReader(`{"resourceType":"PERMISSION_RESOURCE_TYPE_KNOWLEDGE_BASE","resourceId":"kb_raw"}`))
	if err != nil {
		t.Fatalf("new raw request: %v", err)
	}
	rawReq.Header.Set("Content-Type", "application/json")
	rawReq.Header.Set("Connect-Protocol-Version", "1")
	rawResp, err := server.h2c.Do(rawReq)
	if err != nil {
		t.Fatalf("raw JSON request: %v", err)
	}
	defer rawResp.Body.Close()
	body, err := io.ReadAll(rawResp.Body)
	if err != nil {
		t.Fatalf("read raw response: %v", err)
	}
	if rawResp.StatusCode != http.StatusOK {
		t.Fatalf("raw status = %d body=%s", rawResp.StatusCode, body)
	}
	if fake.getResourceID != "kb_raw" || fake.getResourceType != identity.ResourceKnowledgeBase {
		t.Fatalf("raw JSON request mapped to (%s, %s)", fake.getResourceType, fake.getResourceID)
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode raw JSON response %q: %v", body, err)
	}
	for _, key := range []string{"accessLevel", "canManage", "creatorId", "visibility"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("raw JSON response missing camelCase field %q: %s", key, body)
		}
	}
}

func TestResourcePermissionUnauthenticatedBoundary(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fake := &fakeService{}
	req := &identityv1.GetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
	}

	t.Run("no actor in context", func(t *testing.T) {
		server := startServer(t, fake, nil)
		_, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(req))
		connectErr := requireCode(t, err, connect.CodeUnauthenticated)
		if connectErr.Message() != "authentication required" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if len(fake.resolveCalls) != 0 {
			t.Fatalf("ResolveActor called without actor: %+v", fake.resolveCalls)
		}
	})

	t.Run("anonymous principal actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startServer(t, fake, anonymous)
		_, err = server.client.GetGeneralAccess(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeUnauthenticated)
		if len(fake.resolveCalls) != 0 {
			t.Fatalf("ResolveActor called for anonymous actor: %+v", fake.resolveCalls)
		}
	})
}

func TestResourcePermissionMalformedAndEmptyRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fake := &fakeService{
		resolveActor: app.ActorContext{UserID: "user_1", WorkspaceID: "ws_1"},
	}
	server := startServer(t, fake, testActor(t, "user_1", "ws_1"))
	unknownResourceType := identityv1.PermissionResourceType(99)
	unknownAccessLevel := identityv1.ResourceAccessLevel(99)
	unknownLegacyRole := identityv1.LegacyRole(99)
	unspecifiedAccessLevel := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_UNSPECIFIED
	unspecifiedLegacyRole := identityv1.LegacyRole_LEGACY_ROLE_UNSPECIFIED

	cases := []struct {
		name string
		call func() error
	}{
		{"add empty request", func() error {
			_, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{}))
			return err
		}},
		{"get empty request", func() error {
			_, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{}))
			return err
		}},
		{"list empty request", func() error {
			_, err := server.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{}))
			return err
		}},
		{"remove empty request", func() error {
			_, err := server.client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{}))
			return err
		}},
		{"set empty request", func() error {
			_, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{}))
			return err
		}},
		{"get unknown resource type", func() error {
			_, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
				ResourceType: unknownResourceType,
				ResourceId:   "agent_1",
			}))
			return err
		}},
		{"get empty resource id", func() error {
			_, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			}))
			return err
		}},
		{"add unknown access level", func() error {
			_, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				AccessLevel:  unknownAccessLevel,
				UserIds:      []string{"u1"},
			}))
			return err
		}},
		{"add unspecified access level", func() error {
			_, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				AccessLevel:  unspecifiedAccessLevel,
				UserIds:      []string{"u1"},
			}))
			return err
		}},
		{"add empty user ids", func() error {
			_, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW,
			}))
			return err
		}},
		{"add empty user id entry", func() error {
			_, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW,
				UserIds:      []string{"u1", ""},
			}))
			return err
		}},
		{"list empty resource id", func() error {
			_, err := server.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
			}))
			return err
		}},
		{"remove empty user id", func() error {
			_, err := server.client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
			}))
			return err
		}},
		{"set unknown role", func() error {
			_, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				Role:         &unknownLegacyRole,
			}))
			return err
		}},
		{"set unspecified role", func() error {
			_, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				Role:         &unspecifiedLegacyRole,
			}))
			return err
		}},
		{"set unknown access level", func() error {
			_, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				AccessLevel:  &unknownAccessLevel,
			}))
			return err
		}},
		{"set unspecified access level", func() error {
			_, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
				AccessLevel:  &unspecifiedAccessLevel,
			}))
			return err
		}},
		{"set missing both access level and role", func() error {
			_, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
				ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
				ResourceId:   "agent_1",
			}))
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}
	if fake.opCalls != 0 {
		t.Fatalf("malformed requests reached service %d times", fake.opCalls)
	}
}

func TestResourcePermissionNilRequestAndNilServiceDoNotPanic(t *testing.T) {
	actor := testActor(t, "user_1", "ws_1")
	ctx := kernel.WithActorContext(context.Background(), actor)
	fake := &fakeService{resolveActor: app.ActorContext{UserID: "user_1", WorkspaceID: "ws_1"}}
	handler := api.NewResourcePermissionHandler(fake)
	_, err := handler.GetGeneralAccess(ctx, nil)
	requireCode(t, err, connect.CodeInvalidArgument)

	nilServiceHandler := api.NewResourcePermissionHandler(nil)
	_, err = nilServiceHandler.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
	}))
	requireCode(t, err, connect.CodeInternal)

	var nilHandler *api.ResourcePermissionHandler
	_, err = nilHandler.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
	}))
	requireCode(t, err, connect.CodeInternal)
	nilHandler.Mount(nil)
}

func TestResourcePermissionInternalErrorsDoNotLeak(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("unknown non-app error maps to generic internal", func(t *testing.T) {
		fake := &fakeService{
			resolveActor: app.ActorContext{UserID: "user_1", WorkspaceID: "ws_1"},
			getErr:       errors.New("SELECT secret_column FROM private_table: connection refused"),
		}
		server := startServer(t, fake, testActor(t, "user_1", "ws_1"))
		_, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
		}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want generic internal error", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "SELECT") || strings.Contains(connectErr.Error(), "private_table") {
			t.Fatalf("internal error leaked cause: %q", connectErr.Error())
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error must not attach details: %+v", connectErr.Details())
		}
	})

	t.Run("app internal error through real app service leaks nothing", func(t *testing.T) {
		// A nil DB drives the real app/store path to an internal error whose
		// wrapped cause mentions the nil DB; the handler must return only the
		// generic message.
		svc := app.NewResourcePermissionService(nil)
		server := startServer(t, svc, testActor(t, "user_owner", "ws_1"))
		_, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
		}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want generic internal error", connectErr.Message())
		}
		for _, leaked := range []string{"nil", "sql", "pgx", "database", "LoadActorAccess"} {
			if strings.Contains(strings.ToLower(connectErr.Error()), strings.ToLower(leaked)) {
				t.Fatalf("internal error leaked %q: %q", leaked, connectErr.Error())
			}
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error must not attach details: %+v", connectErr.Details())
		}
	})
}
