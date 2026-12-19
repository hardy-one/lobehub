package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validWorkspaceRPCCalls(ctx context.Context, client workspacev1connect.WorkspaceServiceClient) map[string]func() error {
	return map[string]func() error{
		"CheckWorkspaceSlugAvailable": func() error {
			_, err := client.CheckWorkspaceSlugAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceSlugAvailableRequest{
				Slug: "valid-slug",
			}))
			return err
		},
		"CreateWorkspace": func() error {
			_, err := client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
				Name: "Acme",
				Slug: "valid-slug",
			}))
			return err
		},
		"GetWorkspace": func() error {
			_, err := client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: "ws_x"}))
			return err
		},
		"GetWorkspaceBySlug": func() error {
			_, err := client.GetWorkspaceBySlug(ctx, connect.NewRequest(&workspacev1.GetWorkspaceBySlugRequest{Slug: "valid-slug"}))
			return err
		},
		"ListWorkspaces": func() error {
			_, err := client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
			return err
		},
		"UpdateWorkspace": func() error {
			_, err := client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
				Id:   "ws_x",
				Name: strPtr("Updated"),
			}))
			return err
		},
		"DeleteWorkspace": func() error {
			_, err := client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{Id: "ws_x"}))
			return err
		},
		"TransferWorkspaceOwnership": func() error {
			_, err := client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
				WorkspaceId:           "ws_x",
				NewPrimaryOwnerUserId: "u2",
			}))
			return err
		},
		"GetWorkspaceMember": func() error {
			_, err := client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
			}))
			return err
		},
		"ListWorkspaceMembers": func() error {
			_, err := client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"AddWorkspaceMember": func() error {
			_, err := client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
				Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
			}))
			return err
		},
		"UpdateWorkspaceMemberRole": func() error {
			_, err := client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
				Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
			}))
			return err
		},
		"UpdateWorkspaceMemberProfile": func() error {
			_, err := client.UpdateWorkspaceMemberProfile(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberProfileRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
				Title:       &workspacev1.NullableString{Value: strPtr("Engineer")},
			}))
			return err
		},
		"RemoveWorkspaceMember": func() error {
			_, err := client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
			}))
			return err
		},
		"RestoreWorkspaceMember": func() error {
			_, err := client.RestoreWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RestoreWorkspaceMemberRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
				Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
			}))
			return err
		},
		"PurgeWorkspaceMember": func() error {
			_, err := client.PurgeWorkspaceMember(ctx, connect.NewRequest(&workspacev1.PurgeWorkspaceMemberRequest{
				WorkspaceId: "ws_x",
				UserId:      "u2",
			}))
			return err
		},
	}
}

func TestWorkspaceHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := workspaceTestContext(t)

	t.Run("missing actor context", func(t *testing.T) {
		server := startWorkspaceServer(t, testDB, nil)
		for name, call := range validWorkspaceRPCCalls(ctx, server.client) {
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
		server := startWorkspaceServer(t, testDB, anonymous)
		for name, call := range validWorkspaceRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestWorkspaceHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := workspaceTestContext(t)
	server := startWorkspaceServer(t, nil, testActor(t, "user_nil_db", ""))
	for name, call := range validWorkspaceRPCCalls(ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestWorkspaceHandlerRequestValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "user_val")
	ctx := workspaceTestContext(t)
	server := startWorkspaceServer(t, testDB, testActor(t, "user_val", ""))
	scoped := startWorkspaceServer(t, testDB, testActor(t, "user_val", "ws_scope"))

	longName := strings.Repeat("a", 256)
	longDesc := strings.Repeat("d", 1001)
	unknownRole := workspacev1.WorkspaceMemberRole(99)

	requireInvalid := func(t *testing.T, err error) {
		t.Helper()
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	t.Run("slug available", func(t *testing.T) {
		for _, slug := range []string{"", "ab", "BadSlug", strings.Repeat("a", 33)} {
			_, err := server.client.CheckWorkspaceSlugAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceSlugAvailableRequest{Slug: slug}))
			requireInvalid(t, err)
		}
	})

	t.Run("create workspace", func(t *testing.T) {
		cases := []*workspacev1.CreateWorkspaceRequest{
			{Name: " ", Slug: "valid-slug"},
			{Name: longName, Slug: "valid-slug"},
			{Name: "Acme", Slug: "BadSlug"},
			{Name: "Acme", Slug: ""},
			{Name: "Acme", Slug: "valid-slug", Description: strPtr(longDesc)},
		}
		for _, msg := range cases {
			_, err := server.client.CreateWorkspace(ctx, connect.NewRequest(msg))
			requireInvalid(t, err)
		}
	})

	t.Run("workspace lookup and update", func(t *testing.T) {
		_, err := server.client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{}))
		requireInvalid(t, err)
		_, err = server.client.GetWorkspaceBySlug(ctx, connect.NewRequest(&workspacev1.GetWorkspaceBySlugRequest{}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
			Id: "ws_x", Name: strPtr(""),
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
			Id: "ws_x", Slug: strPtr("Bad"),
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
			Id: "ws_x", Description: &workspacev1.NullableString{Value: strPtr(longDesc)},
		}))
		requireInvalid(t, err)
		_, err = server.client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{}))
		requireInvalid(t, err)
		_, err = server.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			NewPrimaryOwnerUserId: "u2",
		}))
		requireInvalid(t, err)
	})

	t.Run("member requests", func(t *testing.T) {
		_, err := server.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
			UserId: "u2",
		}))
		requireInvalid(t, err)
		_, err = server.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{}))
		requireInvalid(t, err)
		_, err = server.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER,
		}))
		requireInvalid(t, err)
		_, err = server.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
			Role:        unknownRole,
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberRoleRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER,
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceMemberProfile(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceMemberProfileRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.RestoreWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RestoreWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
		}))
		requireInvalid(t, err)
		_, err = server.client.RestoreWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RestoreWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
			Role:        unknownRole,
		}))
		requireInvalid(t, err)
		_, err = server.client.PurgeWorkspaceMember(ctx, connect.NewRequest(&workspacev1.PurgeWorkspaceMemberRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
	})

	// Scoped actors may omit workspace_id and fall back to the actor workspace,
	// reaching the store instead of failing validation.
	t.Run("scoped actor workspace fallback", func(t *testing.T) {
		_, err := scoped.client.ListWorkspaceMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceMembersRequest{}))
		requireCode(t, err, connect.CodePermissionDenied)
	})
}
