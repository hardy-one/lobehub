package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestWorkspaceExtendedHandlerRequestValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "user_val")
	ctx := workspaceTestContext(t)
	server := startWorkspaceServer(t, testDB, testActor(t, "user_val", ""))
	scoped := startWorkspaceServer(t, testDB, testActor(t, "user_val", "ws_scope"))

	longTeamName := strings.Repeat("a", 256)
	longTeamIdentifier := strings.Repeat("A", 17)
	longTeamDescription := strings.Repeat("d", 1001)
	unknownMemberRole := workspacev1.WorkspaceMemberRole(99)
	unknownInvitationStatus := workspacev1.WorkspaceInvitationStatus(99)
	emptyEmail := ""

	requireInvalid := func(t *testing.T, err error) {
		t.Helper()
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	t.Run("teams", func(t *testing.T) {
		_, err := server.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{}))
		requireInvalid(t, err)
		_, err = server.client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.GetWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
			TeamId:      " ",
		}))
		requireInvalid(t, err)

		createCases := []*workspacev1.CreateWorkspaceTeamRequest{
			{WorkspaceId: "ws_x", Name: " ", Identifier: "ENG"},
			{WorkspaceId: "ws_x", Name: longTeamName, Identifier: "ENG"},
			{WorkspaceId: "ws_x", Name: "Engineering", Identifier: " "},
			{WorkspaceId: "ws_x", Name: "Engineering", Identifier: longTeamIdentifier},
			{WorkspaceId: "ws_x", Name: "Engineering", Identifier: "ENG", Description: strPtr(longTeamDescription)},
			{Name: "Engineering", Identifier: "ENG"},
		}
		for _, msg := range createCases {
			_, err = server.client.CreateWorkspaceTeam(ctx, connect.NewRequest(msg))
			requireInvalid(t, err)
		}

		_, err = server.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
			Name:        strPtr(" "),
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
			Identifier:  strPtr(" "),
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
			Description: &workspacev1.NullableString{Value: strPtr(longTeamDescription)},
		}))
		requireInvalid(t, err)
		_, err = server.client.DeleteWorkspaceTeam(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceTeamRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.CheckWorkspaceTeamIdentifierAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.CheckWorkspaceTeamIdentifierAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceTeamIdentifierAvailableRequest{
			WorkspaceId: "ws_x",
			Identifier:  longTeamIdentifier,
		}))
		requireInvalid(t, err)
	})

	t.Run("team members", func(t *testing.T) {
		_, err := server.client.ListWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamMembersRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.GetWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceTeamMemberRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
		}))
		requireInvalid(t, err)
		_, err = server.client.AddWorkspaceTeamMembers(ctx, connect.NewRequest(&workspacev1.AddWorkspaceTeamMembersRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.RemoveWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceTeamMemberRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.RemoveWorkspaceTeamMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceTeamMemberRequest{
			WorkspaceId: "ws_x",
			UserId:      "u2",
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
			UserId:      "u2",
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
			UserId:      "u2",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER,
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceTeamMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceTeamMemberRoleRequest{
			WorkspaceId: "ws_x",
			TeamId:      "team_x",
			UserId:      "u2",
			Role:        unknownMemberRole,
		}))
		requireInvalid(t, err)
	})

	t.Run("user settings", func(t *testing.T) {
		_, err := server.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{}))
		requireInvalid(t, err)
		_, err = server.client.UpsertWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpsertWorkspaceUserPreferenceRequest{}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{}))
		requireInvalid(t, err)
		_, err = server.client.DeleteWorkspaceUserSettings(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceUserSettingsRequest{}))
		requireInvalid(t, err)
	})

	t.Run("invitations", func(t *testing.T) {
		_, err := server.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{}))
		requireInvalid(t, err)
		_, err = server.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: "ws_x",
			Email:       &emptyEmail,
		}))
		requireInvalid(t, err)
		_, err = server.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: "ws_x",
			Email:       strPtr("not-an-email"),
		}))
		requireInvalid(t, err)
		_, err = server.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: "ws_x",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER,
		}))
		requireInvalid(t, err)
		_, err = server.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: "ws_x",
			Role:        unknownMemberRole,
		}))
		requireInvalid(t, err)
		_, err = server.client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{}))
		requireInvalid(t, err)
		_, err = server.client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{
			WorkspaceId: "ws_x",
			Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER,
		}))
		requireInvalid(t, err)
		_, err = server.client.FindWorkspaceInvitationByToken(ctx, connect.NewRequest(&workspacev1.FindWorkspaceInvitationByTokenRequest{}))
		requireInvalid(t, err)
		_, err = server.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{}))
		requireInvalid(t, err)
		_, err = server.client.ListWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspaceLinkInvitationsRequest{}))
		requireInvalid(t, err)
		_, err = server.client.CountWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.CountWorkspaceLinkInvitationsRequest{}))
		requireInvalid(t, err)
		_, err = server.client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.RevokeWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceLinkInvitationRequest{
			WorkspaceId: "ws_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
			WorkspaceId: "ws_x",
			Id:          "inv_x",
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
			WorkspaceId: "ws_x",
			Id:          "inv_x",
			Status:      workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING,
		}))
		requireInvalid(t, err)
		_, err = server.client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
			WorkspaceId: "ws_x",
			Id:          "inv_x",
			Status:      unknownInvitationStatus,
		}))
		requireInvalid(t, err)
		_, err = server.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{}))
		requireInvalid(t, err)
		_, err = server.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{}))
		requireInvalid(t, err)
	})

	t.Run("scoped actor workspace fallback", func(t *testing.T) {
		_, err := scoped.client.ListWorkspaceTeams(ctx, connect.NewRequest(&workspacev1.ListWorkspaceTeamsRequest{}))
		requireCode(t, err, connect.CodePermissionDenied)
		_, err = scoped.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{}))
		requireCode(t, err, connect.CodePermissionDenied)
		_, err = scoped.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{}))
		requireCode(t, err, connect.CodePermissionDenied)
		_, err = scoped.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{}))
		requireCode(t, err, connect.CodePermissionDenied)
	})
}
