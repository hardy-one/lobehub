package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validSessionRPCCalls(ctx context.Context, client identityv1connect.IdentityServiceClient) map[string]func() error {
	title := "Valid"
	calls := map[string]func() error{
		"ListSessions": func() error {
			_, err := client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{}))
			return err
		},
		"GetSession": func() error {
			_, err := client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{IdOrSlug: "ssn_x"}))
			return err
		},
		"HasMoreThanNSessions": func() error {
			_, err := client.HasMoreThanNSessions(ctx, connect.NewRequest(&identityv1.HasMoreThanNSessionsRequest{N: 1}))
			return err
		},
		"CreateSession": func() error {
			_, err := client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
				Type: identityv1.SessionType_SESSION_TYPE_AGENT,
				Session: &identityv1.SessionCreateFields{
					Title: &title,
				},
				Config: &identityv1.AgentCreateConfig{Title: &title},
			}))
			return err
		},
		"CreateInboxSession": func() error {
			_, err := client.CreateInboxSession(ctx, connect.NewRequest(&identityv1.CreateInboxSessionRequest{}))
			return err
		},
		"UpdateSession": func() error {
			_, err := client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
				Id:    "ssn_x",
				Value: &identityv1.UpdateSessionValue{Title: &identityv1.NullableString{Value: &title}},
			}))
			return err
		},
		"DeleteSession": func() error {
			_, err := client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{Id: "ssn_x"}))
			return err
		},
		"BatchDeleteSessions": func() error {
			_, err := client.BatchDeleteSessions(ctx, connect.NewRequest(&identityv1.BatchDeleteSessionsRequest{Ids: []string{"ssn_x"}}))
			return err
		},
		"DeleteAllSessions": func() error {
			_, err := client.DeleteAllSessions(ctx, connect.NewRequest(&identityv1.DeleteAllSessionsRequest{}))
			return err
		},
		"DeleteEmptySessionShells": func() error {
			_, err := client.DeleteEmptySessionShells(ctx, connect.NewRequest(&identityv1.DeleteEmptySessionShellsRequest{Ids: []string{"ssn_x"}}))
			return err
		},
		"GetSessionGroup": func() error {
			_, err := client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
			return err
		},
		"FindSessionGroup": func() error {
			_, err := client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: "sg_x"}))
			return err
		},
		"CreateSessionGroup": func() error {
			_, err := client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{Name: "Folder"}))
			return err
		},
		"UpdateSessionGroup": func() error {
			_, err := client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
				Id:    "sg_x",
				Value: &identityv1.UpdateSessionGroupValue{Name: &title},
			}))
			return err
		},
		"UpdateSessionGroupOrder": func() error {
			_, err := client.UpdateSessionGroupOrder(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupOrderRequest{
				SortMap: []*identityv1.SessionGroupSortItem{{Id: "sg_x", Sort: 1}},
			}))
			return err
		},
		"RemoveSessionGroup": func() error {
			_, err := client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: "sg_x"}))
			return err
		},
		"DeleteAllSessionGroups": func() error {
			_, err := client.DeleteAllSessionGroups(ctx, connect.NewRequest(&identityv1.DeleteAllSessionGroupsRequest{}))
			return err
		},
		"PublishSessionGroupToWorkspace": func() error {
			_, err := client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: "sg_x"}))
			return err
		},
	}
	return calls
}

func TestSessionHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := sessionTestContext(t)

	t.Run("missing actor context", func(t *testing.T) {
		server := startSessionServer(t, testDB, nil)
		for name, call := range validSessionRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})

	t.Run("anonymous actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startSessionServer(t, testDB, anonymous)
		for name, call := range validSessionRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestSessionHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := sessionTestContext(t)
	server := startSessionServer(t, nil, testActor(t, "user_nil_db", ""))
	for name, call := range validSessionRPCCalls(ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestSessionHandlerRequestValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "user_validation")
	ctx := sessionTestContext(t)
	server := startSessionServer(t, testDB, testActor(t, "user_validation", ""))

	internalOwner := identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_OWNER
	unspecifiedVisibility := identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_UNSPECIFIED
	unknownType := identityv1.SessionType(99)

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "ListSessions negative current",
			call: func() error {
				current := int32(-1)
				_, err := server.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{Current: &current}))
				return err
			},
		},
		{
			name: "ListSessions negative pageSize",
			call: func() error {
				pageSize := int32(-1)
				_, err := server.client.ListSessions(ctx, connect.NewRequest(&identityv1.ListSessionsRequest{PageSize: &pageSize}))
				return err
			},
		},
		{
			name: "GetSession empty idOrSlug",
			call: func() error {
				_, err := server.client.GetSession(ctx, connect.NewRequest(&identityv1.GetSessionRequest{}))
				return err
			},
		},
		{
			name: "HasMoreThanNSessions negative n",
			call: func() error {
				_, err := server.client.HasMoreThanNSessions(ctx, connect.NewRequest(&identityv1.HasMoreThanNSessionsRequest{N: -1}))
				return err
			},
		},
		{
			name: "CreateSession unspecified type",
			call: func() error {
				_, err := server.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{}))
				return err
			},
		},
		{
			name: "CreateSession unknown type",
			call: func() error {
				_, err := server.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{Type: unknownType}))
				return err
			},
		},
		{
			name: "UpdateSession empty id",
			call: func() error {
				_, err := server.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
					Value: &identityv1.UpdateSessionValue{},
				}))
				return err
			},
		},
		{
			name: "UpdateSession missing value",
			call: func() error {
				_, err := server.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{Id: "ssn_x"}))
				return err
			},
		},
		{
			name: "UpdateSession empty patch",
			call: func() error {
				_, err := server.client.UpdateSession(ctx, connect.NewRequest(&identityv1.UpdateSessionRequest{
					Id:    "ssn_x",
					Value: &identityv1.UpdateSessionValue{},
				}))
				return err
			},
		},
		{
			name: "DeleteSession empty id",
			call: func() error {
				_, err := server.client.DeleteSession(ctx, connect.NewRequest(&identityv1.DeleteSessionRequest{}))
				return err
			},
		},
		{
			name: "BatchDeleteSessions empty element",
			call: func() error {
				_, err := server.client.BatchDeleteSessions(ctx, connect.NewRequest(&identityv1.BatchDeleteSessionsRequest{Ids: []string{"ssn_ok", ""}}))
				return err
			},
		},
		{
			name: "DeleteEmptySessionShells empty element",
			call: func() error {
				_, err := server.client.DeleteEmptySessionShells(ctx, connect.NewRequest(&identityv1.DeleteEmptySessionShellsRequest{Ids: []string{""}}))
				return err
			},
		},
		{
			name: "FindSessionGroup empty id",
			call: func() error {
				_, err := server.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{}))
				return err
			},
		},
		{
			name: "CreateSessionGroup empty name",
			call: func() error {
				_, err := server.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{}))
				return err
			},
		},
		{
			name: "CreateSessionGroup unspecified visibility",
			call: func() error {
				_, err := server.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
					Name:       "Folder",
					Visibility: &unspecifiedVisibility,
				}))
				return err
			},
		},
		{
			name: "CreateSessionGroup legacy owner visibility",
			call: func() error {
				_, err := server.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
					Name:       "Folder",
					Visibility: &internalOwner,
				}))
				return err
			},
		},
		{
			name: "UpdateSessionGroup empty id",
			call: func() error {
				_, err := server.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
					Value: &identityv1.UpdateSessionGroupValue{},
				}))
				return err
			},
		},
		{
			name: "UpdateSessionGroup missing value",
			call: func() error {
				_, err := server.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{Id: "sg_x"}))
				return err
			},
		},
		{
			name: "UpdateSessionGroup empty name",
			call: func() error {
				_, err := server.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
					Id:    "sg_x",
					Value: &identityv1.UpdateSessionGroupValue{Name: sptr("")},
				}))
				return err
			},
		},
		{
			name: "UpdateSessionGroupOrder empty id",
			call: func() error {
				_, err := server.client.UpdateSessionGroupOrder(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupOrderRequest{
					SortMap: []*identityv1.SessionGroupSortItem{{Sort: 1}},
				}))
				return err
			},
		},
		{
			name: "RemoveSessionGroup empty id",
			call: func() error {
				_, err := server.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{}))
				return err
			},
		},
		{
			name: "PublishSessionGroupToWorkspace empty id",
			call: func() error {
				_, err := server.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{}))
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}
}
