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
		"LeaveWorkspace": func() error {
			_, err := client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
				WorkspaceId: "ws_x",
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
		"ListWorkspaceTeams": func() error {
			_, err := client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"GetWorkspaceTeam": func() error {
			_, err := client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
			}))
			return err
		},
		"CreateWorkspaceTeam": func() error {
			_, err := client.CreateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceTeamRequest{
				WorkspaceId: "ws_x",
				Name:        "Engineering",
				Identifier:  "ENG",
			}))
			return err
		},
		"UpdateWorkspaceTeam": func() error {
			_, err := client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
				Name:        strPtr("Engineering"),
			}))
			return err
		},
		"DeleteWorkspaceTeam": func() error {
			_, err := client.DeleteWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceTeamRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
			}))
			return err
		},
		"CheckWorkspaceTeamIdentifierAvailable": func() error {
			_, err := client.CheckWorkspaceTeamIdentifierAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest{
				WorkspaceId: "ws_x",
				Identifier:  "ENG",
			}))
			return err
		},
		"ListWorkspaceTeamMembers": func() error {
			_, err := client.ListWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamMembersRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
			}))
			return err
		},
		"GetWorkspaceTeamMember": func() error {
			_, err := client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
				UserId:      "u2",
			}))
			return err
		},
		"AddWorkspaceTeamMembers": func() error {
			_, err := client.AddWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.AddWorkspaceTeamMembersRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
				UserIds:     []string{"u2"},
			}))
			return err
		},
		"RemoveWorkspaceTeamMember": func() error {
			_, err := client.RemoveWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceTeamMemberRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
				UserId:      "u2",
			}))
			return err
		},
		"UpdateWorkspaceTeamMemberRole": func() error {
			_, err := client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
				WorkspaceId: "ws_x",
				TeamId:      "team_x",
				UserId:      "u2",
				Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
			}))
			return err
		},
		"GetWorkspaceUserPreference": func() error {
			_, err := client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"UpsertWorkspaceUserPreference": func() error {
			_, err := client.UpsertWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpsertWorkspaceUserPreferenceRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"UpdateWorkspaceUserPreference": func() error {
			_, err := client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"DeleteWorkspaceUserSettings": func() error {
			_, err := client.DeleteWorkspaceUserSettings(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceUserSettingsRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"CreateWorkspaceInvitation": func() error {
			_, err := client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
				WorkspaceId: "ws_x",
				Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
			}))
			return err
		},
		"CreateWorkspaceLinkInvitation": func() error {
			_, err := client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{
				WorkspaceId: "ws_x",
				Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER,
			}))
			return err
		},
		"FindWorkspaceInvitationByToken": func() error {
			_, err := client.FindWorkspaceInvitationByToken(ctx, connect.NewRequest(&workspacev1.FindWorkspaceInvitationByTokenRequest{
				Token: "token_x",
			}))
			return err
		},
		"ListWorkspacePendingInvitations": func() error {
			_, err := client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"ListWorkspaceLinkInvitations": func() error {
			_, err := client.ListWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspaceLinkInvitationsRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"CountWorkspaceLinkInvitations": func() error {
			_, err := client.CountWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.CountWorkspaceLinkInvitationsRequest{
				WorkspaceId: "ws_x",
			}))
			return err
		},
		"RevokeWorkspaceInvitation": func() error {
			_, err := client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
				WorkspaceId: "ws_x",
				Id:          "inv_x",
			}))
			return err
		},
		"RevokeWorkspaceLinkInvitation": func() error {
			_, err := client.RevokeWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceLinkInvitationRequest{
				WorkspaceId: "ws_x",
				Id:          "inv_x",
			}))
			return err
		},
		"UpdateWorkspaceInvitationStatus": func() error {
			_, err := client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
				WorkspaceId: "ws_x",
				Id:          "inv_x",
				Status:      workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_ACCEPTED,
			}))
			return err
		},
		"AcceptWorkspaceInvitation": func() error {
			_, err := client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
				Token: "token_x",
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
