package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func seedPermissionFixture(t *testing.T) {
	t.Helper()
	resetDatabase(t)

	insertUser(t, "user_owner")
	insertUserProfile(t, "user_member",
		"https://avatar.example/member.png", "member@example.com", "Member User", "member")
	insertUser(t, "user_member2")
	insertUser(t, "user_removed")
	insertUser(t, "user_other")

	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspace(t, "ws_2", "user_other")

	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_member2", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_removed", "member", true)
	insertWorkspaceMember(t, "ws_2", "user_other", "owner", false)

	ws1 := nullString("ws_1")
	ws2 := nullString("ws_2")
	insertAgent(t, "agent_1", "user_owner", ws1, "public", false)
	insertAgent(t, "agent_private", "user_owner", ws1, "private", false)
	insertAgent(t, "agent_cross", "user_other", ws2, "public", false)
	insertDocument(t, "doc_1", "user_owner", ws1, "public", false)
}

func pgService() *app.ResourcePermissionService {
	return app.NewResourcePermissionService(testDB)
}

func withRequestHeaders(headers map[string]string) connect.ClientOption {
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

func TestResourcePermissionPGUnauthenticatedAndPersonal(t *testing.T) {
	seedPermissionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := pgService()

	validCalls := func(t *testing.T, client identityv1connect.ResourcePermissionServiceClient, wantCode connect.Code, wantMessage string) {
		t.Helper()
		calls := map[string]func() error{
			"AddCollaborators": func() error {
				_, err := client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
					AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT,
					UserIds:      []string{"user_member"},
				}))
				return err
			},
			"GetGeneralAccess": func() error {
				_, err := client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
				}))
				return err
			},
			"ListCollaborators": func() error {
				_, err := client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
				}))
				return err
			},
			"RemoveCollaborator": func() error {
				_, err := client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
					UserId:       "user_member",
				}))
				return err
			},
			"SetGeneralAccess": func() error {
				level := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW
				_, err := client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
					AccessLevel:  &level,
				}))
				return err
			},
		}
		for name, call := range calls {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), wantCode)
				if wantMessage != "" && connectErr.Message() != wantMessage {
					t.Fatalf("message = %q, want %q", connectErr.Message(), wantMessage)
				}
			})
		}
	}

	t.Run("unauthenticated request without injected actor", func(t *testing.T) {
		server := startServer(t, svc, nil)
		validCalls(t, server.client, connect.CodeUnauthenticated, "authentication required")
	})

	t.Run("anonymous actor is unauthenticated", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startServer(t, svc, anonymous)
		validCalls(t, server.client, connect.CodeUnauthenticated, "authentication required")
	})

	t.Run("personal mode is invalid argument through app", func(t *testing.T) {
		personal := testActor(t, "user_owner", "")
		server := startServer(t, svc, personal)
		validCalls(t, server.client, connect.CodeInvalidArgument,
			"Resource permissions only apply inside a workspace")
		if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 0 {
			t.Fatalf("personal mode wrote %d grants", got)
		}
	})
}

func TestResourcePermissionPGOwnerFlow(t *testing.T) {
	seedPermissionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := pgService()
	server := startServer(t, svc, testActor(t, "user_owner", "ws_1"))

	get := func(resourceType identityv1.PermissionResourceType, resourceID string) *identityv1.GetGeneralAccessResponse {
		t.Helper()
		resp, err := server.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: resourceType,
			ResourceId:   resourceID,
		}))
		if err != nil {
			t.Fatalf("GetGeneralAccess(%s, %s): %v", resourceType, resourceID, err)
		}
		return resp.Msg
	}

	initial := get(identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT, "agent_1")
	if initial.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT ||
		!initial.GetCanManage() ||
		initial.GetCreatorId() != "user_owner" ||
		initial.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PUBLIC {
		t.Fatalf("initial general access = %+v", initial)
	}

	addResp, err := server.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
		AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE,
		UserIds:      []string{"user_member", "user_member2", "user_member", "user_owner"},
	}))
	if err != nil {
		t.Fatalf("AddCollaborators: %v", err)
	}
	added := addResp.Msg.GetItems()
	if len(added) != 2 {
		t.Fatalf("added items = %d, want 2: %+v", len(added), added)
	}
	if added[0].GetUserId() != "user_member" || added[1].GetUserId() != "user_member2" {
		t.Fatalf("added order = [%s, %s], want [user_member, user_member2]",
			added[0].GetUserId(), added[1].GetUserId())
	}
	for _, item := range added {
		if item.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE {
			t.Fatalf("item %s access = %s, want use", item.GetUserId(), item.GetAccessLevel())
		}
		if item.GetCreatedAt() == nil || item.GetCreatedAt().AsTime().IsZero() {
			t.Fatalf("item %s createdAt is missing/zero", item.GetUserId())
		}
	}
	memberProfile := added[0].GetUser()
	if memberProfile == nil || memberProfile.GetId() != "user_member" ||
		memberProfile.Avatar == nil || *memberProfile.Avatar != "https://avatar.example/member.png" ||
		memberProfile.Email == nil || *memberProfile.Email != "member@example.com" ||
		memberProfile.FullName == nil || *memberProfile.FullName != "Member User" ||
		memberProfile.Username == nil || *memberProfile.Username != "member" {
		t.Fatalf("member profile = %+v", memberProfile)
	}
	nullProfile := added[1].GetUser()
	if nullProfile == nil || nullProfile.GetId() != "user_member2" ||
		nullProfile.Avatar != nil || nullProfile.Email != nil ||
		nullProfile.FullName != nil || nullProfile.Username != nil {
		t.Fatalf("nullable profile fields must stay unset: %+v", nullProfile)
	}
	if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 2 {
		t.Fatalf("grant count = %d, want 2 (creator skipped, duplicates collapsed)", got)
	}

	listResp, err := server.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
	}))
	if err != nil {
		t.Fatalf("ListCollaborators: %v", err)
	}
	if got := len(listResp.Msg.GetItems()); got != 2 {
		t.Fatalf("listed collaborators = %d, want 2", got)
	}
	if listResp.Msg.GetItems()[0].GetUserId() != "user_member" ||
		listResp.Msg.GetItems()[1].GetUserId() != "user_member2" {
		t.Fatalf("list order = %+v", listResp.Msg.GetItems())
	}

	// Member grants never change the workspace-wide general access level.
	if afterAdd := get(identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT, "agent_1"); afterAdd.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT {
		t.Fatalf("general access changed by adding collaborators: %+v", afterAdd)
	}

	view := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW
	setAgentResp, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
		AccessLevel:  &view,
	}))
	if err != nil {
		t.Fatalf("SetGeneralAccess(agent): %v", err)
	}
	if setAgentResp.Msg.GetAccessLevel() != view || !setAgentResp.Msg.GetCanManage() ||
		setAgentResp.Msg.GetCreatorId() != "user_owner" ||
		setAgentResp.Msg.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PUBLIC {
		t.Fatalf("set agent response = %+v", setAgentResp.Msg)
	}
	if got := get(identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT, "agent_1"); got.GetAccessLevel() != view {
		t.Fatalf("persisted agent general access = %+v, want view", got)
	}

	// Legacy viewer on a document maps to `view` (not the default edit).
	viewer := identityv1.LegacyRole_LEGACY_ROLE_VIEWER
	setDocResp, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
		ResourceId:   "doc_1",
		Role:         &viewer,
	}))
	if err != nil {
		t.Fatalf("SetGeneralAccess(doc viewer): %v", err)
	}
	if setDocResp.Msg.GetAccessLevel() != view {
		t.Fatalf("legacy viewer doc access = %s, want view", setDocResp.Msg.GetAccessLevel())
	}
	if got := get(identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT, "doc_1"); got.GetAccessLevel() != view {
		t.Fatalf("persisted doc access = %+v, want view", got)
	}
	editor := identityv1.LegacyRole_LEGACY_ROLE_EDITOR
	edit := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT
	setDocEditorResp, err := server.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
		ResourceId:   "doc_1",
		AccessLevel:  &edit,
		Role:         &editor,
	}))
	if err != nil {
		t.Fatalf("SetGeneralAccess(doc explicit edit): %v", err)
	}
	if setDocEditorResp.Msg.GetAccessLevel() != edit {
		t.Fatalf("explicit edit over legacy editor = %s, want edit", setDocEditorResp.Msg.GetAccessLevel())
	}

	removeResp, err := server.client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
		UserId:       "user_member",
	}))
	if err != nil {
		t.Fatalf("RemoveCollaborator: %v", err)
	}
	if !removeResp.Msg.GetDeleted() || removeResp.Msg.GetId() != "user_member" {
		t.Fatalf("remove response = %+v", removeResp.Msg)
	}
	listAfterRemove, err := server.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
	}))
	if err != nil {
		t.Fatalf("ListCollaborators after remove: %v", err)
	}
	if len(listAfterRemove.Msg.GetItems()) != 1 ||
		listAfterRemove.Msg.GetItems()[0].GetUserId() != "user_member2" {
		t.Fatalf("after remove items = %+v", listAfterRemove.Msg.GetItems())
	}
	// Removal is idempotent.
	if _, err := server.client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
		ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		ResourceId:   "agent_1",
		UserId:       "user_member",
	})); err != nil {
		t.Fatalf("second RemoveCollaborator: %v", err)
	}
}

func TestResourcePermissionPGScopeAndErrors(t *testing.T) {
	seedPermissionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := pgService()

	ownerServer := startServer(t, svc, testActor(t, "user_owner", "ws_1"))
	memberServer := startServer(t, svc, testActor(t, "user_member", "ws_1"))
	outsiderServer := startServer(t, svc, testActor(t, "user_other", "ws_1"))

	t.Run("cross workspace resource is not found for all five RPCs", func(t *testing.T) {
		client := ownerServer.client
		assertNotFound := func(name string, err error) {
			t.Helper()
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "Resource not found" {
				t.Fatalf("%s message = %q, want Resource not found", name, connectErr.Message())
			}
		}
		_, err := client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
		}))
		assertNotFound("GetGeneralAccess", err)
		_, err = client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
		}))
		assertNotFound("ListCollaborators", err)
		_, err = client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
			AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT,
			UserIds:      []string{"user_member"},
		}))
		assertNotFound("AddCollaborators", err)
		view := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW
		_, err = client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
			AccessLevel:  &view,
		}))
		assertNotFound("SetGeneralAccess", err)
		_, err = client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
			UserId:       "user_member",
		}))
		assertNotFound("RemoveCollaborator", err)
		if got := countGrants(t, "ws_2", "agent", "agent_cross"); got != 0 {
			t.Fatalf("cross workspace call wrote %d grants", got)
		}
	})

	t.Run("workspace comes from authn actor not request headers", func(t *testing.T) {
		spoofServer := startServer(t, svc, testActor(t, "user_owner", "ws_1"), withRequestHeaders(map[string]string{
			"X-Workspace-Id": "ws_2",
			"X-User-Id":      "user_other",
		}))
		// Header claims ws_2/user_other, but actor is ws_1/user_owner: the ws_2
		// resource must still read as NotFound and ws_2 must stay untouched.
		_, err := spoofServer.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
		}))
		requireCode(t, err, connect.CodeNotFound)
		_, err = spoofServer.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_cross",
			AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT,
			UserIds:      []string{"user_other"},
		}))
		requireCode(t, err, connect.CodeNotFound)
		if got := countGrants(t, "ws_2", "agent", "agent_cross"); got != 0 {
			t.Fatalf("spoofed header call wrote %d grants in ws_2", got)
		}
		// Header claims ws_2, yet ws_1 resource still resolves through the actor workspace.
		resp, err := spoofServer.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
		}))
		if err != nil {
			t.Fatalf("ws_1 resource through spoofed headers: %v", err)
		}
		if !resp.Msg.GetCanManage() || resp.Msg.GetCreatorId() != "user_owner" {
			t.Fatalf("response = %+v, want owner manage on ws_1 resource", resp.Msg)
		}
	})

	t.Run("another member private resource is not found", func(t *testing.T) {
		_, err := memberServer.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_private",
		}))
		requireCode(t, err, connect.CodeNotFound)
		_, err = memberServer.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_private",
		}))
		requireCode(t, err, connect.CodeNotFound)
	})

	t.Run("member and non-member cannot manage another member resource", func(t *testing.T) {
		for name, call := range map[string]func() error{
			"ListCollaborators": func() error {
				_, err := memberServer.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
				}))
				return err
			},
			"AddCollaborators": func() error {
				_, err := memberServer.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
					AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW,
					UserIds:      []string{"user_member2"},
				}))
				return err
			},
			"SetGeneralAccess": func() error {
				view := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW
				_, err := memberServer.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
					AccessLevel:  &view,
				}))
				return err
			},
			"RemoveCollaborator": func() error {
				_, err := memberServer.client.RemoveCollaborator(ctx, connect.NewRequest(&identityv1.RemoveCollaboratorRequest{
					ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1",
					UserId:       "user_member",
				}))
				return err
			},
		} {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodePermissionDenied)
				if !strings.Contains(connectErr.Message(), "Only the creator or a workspace owner") {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
		// GetGeneralAccess is readable and reports canManage=false.
		general, err := memberServer.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
		}))
		if err != nil {
			t.Fatalf("member GetGeneralAccess: %v", err)
		}
		if general.Msg.GetCanManage() {
			t.Fatalf("member canManage = true, want false")
		}
		// A non-member of ws_1 gets PermissionDenied on management too.
		_, err = outsiderServer.client.ListCollaborators(ctx, connect.NewRequest(&identityv1.ListCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
		}))
		requireCode(t, err, connect.CodePermissionDenied)
	})

	t.Run("invalid input maps app and handler validation to invalid argument", func(t *testing.T) {
		// App-level BAD_REQUEST: document does not accept `use`.
		_, err := ownerServer.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
			ResourceId:   "doc_1",
			AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE,
			UserIds:      []string{"user_member"},
		}))
		connectErr := requireCode(t, err, connect.CodeInvalidArgument)
		if connectErr.Message() != "use access is not supported for document" {
			t.Fatalf("unsupported access message = %q", connectErr.Message())
		}

		// App-level BAD_REQUEST: inactive member rolls the whole batch back.
		_, err = ownerServer.client.AddCollaborators(ctx, connect.NewRequest(&identityv1.AddCollaboratorsRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
			AccessLevel:  identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_VIEW,
			UserIds:      []string{"user_member", "user_removed"},
		}))
		connectErr = requireCode(t, err, connect.CodeInvalidArgument)
		if connectErr.Message() != "Every collaborator must be an active member of the workspace" {
			t.Fatalf("inactive member message = %q", connectErr.Message())
		}
		if got := countGrants(t, "ws_1", "agent", "agent_1"); got != 0 {
			t.Fatalf("inactive member batch left %d grants (must roll back)", got)
		}

		// App-level BAD_REQUEST on SetGeneralAccess: document + use.
		use := identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_USE
		_, err = ownerServer.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_DOCUMENT,
			ResourceId:   "doc_1",
			AccessLevel:  &use,
		}))
		connectErr = requireCode(t, err, connect.CodeInvalidArgument)
		if connectErr.Message() != "use access is not supported for document" {
			t.Fatalf("set unsupported access message = %q", connectErr.Message())
		}

		// Handler-level validation.
		_, err = ownerServer.client.GetGeneralAccess(ctx, connect.NewRequest(&identityv1.GetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
		_, err = ownerServer.client.SetGeneralAccess(ctx, connect.NewRequest(&identityv1.SetGeneralAccessRequest{
			ResourceType: identityv1.PermissionResourceType_PERMISSION_RESOURCE_TYPE_AGENT,
			ResourceId:   "agent_1",
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
	})
}
