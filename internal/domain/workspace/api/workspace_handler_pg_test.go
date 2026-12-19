package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestWorkspaceHandlerPGWorkspaceCRUDListSlugConflictAndDelete(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "outsider"} {
		insertUser(t, id)
	}
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	outsider := startWorkspaceServer(t, testDB, testActor(t, "outsider", ""))

	// Slug probe is global.
	availableResp, err := owner.client.CheckWorkspaceSlugAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceSlugAvailableRequest{
		Slug: "acme-labs",
	}))
	if err != nil || !availableResp.Msg.GetAvailable() {
		t.Fatalf("slug available before create = %+v err=%v", availableResp, err)
	}

	createResp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name:        "Acme Labs",
		Slug:        "acme-labs",
		Description: strPtr("Research lab"),
		Avatar:      strPtr("avatar-a"),
	}))
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	created := createResp.Msg.GetWorkspace()
	if created.GetId() == "" || created.GetSlug() != "acme-labs" || created.GetName() != "Acme Labs" ||
		created.GetDescription() != "Research lab" || created.GetAvatar() != "avatar-a" ||
		created.GetPrimaryOwnerId() != "owner" || created.GetFrozen() ||
		created.GetFrozenAt() != nil || created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil {
		t.Fatalf("created workspace = %+v", created)
	}
	workspaceID := created.GetId()

	// Create seeds owner membership and the default team.
	if role, deletedAt, _ := queryMembership(t, workspaceID, "owner"); role != "owner" || deletedAt.Valid {
		t.Fatalf("owner membership role=%q deleted=%v", role, deletedAt)
	}
	if got := countRows(t, "workspace_teams", "workspace_id = $1", workspaceID); got != 1 {
		t.Fatalf("default team count = %d, want 1", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = $1 AND user_id = 'owner'", workspaceID); got != 0 {
		// The seeded team member row is keyed by team_id; verify via join below.
		if got := countRows(t, `workspace_team_members INNER JOIN workspace_teams ON workspace_teams.id = workspace_team_members.team_id`, "workspace_teams.workspace_id = $1 AND workspace_team_members.user_id = 'owner'", workspaceID); got != 1 {
			t.Fatalf("default team member count = %d, want 1", got)
		}
	} else {
		t.Fatal("seeded default team member unexpectedly absent")
	}

	takenResp, err := owner.client.CheckWorkspaceSlugAvailable(ctx, connect.NewRequest(&workspacev1.CheckWorkspaceSlugAvailableRequest{
		Slug: "acme-labs",
	}))
	if err != nil || takenResp.Msg.GetAvailable() {
		t.Fatalf("slug available after create = %+v err=%v", takenResp, err)
	}

	// Duplicate slug conflict maps to AlreadyExists.
	_, err = outsider.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Duplicate",
		Slug: "acme-labs",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// A second workspace for the slug conflict on update.
	otherResp, err := outsider.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Other",
		Slug: "other-slug",
	}))
	if err != nil {
		t.Fatalf("CreateWorkspace other: %v", err)
	}
	_ = otherResp

	// Get by id / slug visible to the owner, hidden from an outsider.
	getResp, err := owner.client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: workspaceID}))
	if err != nil || getResp.Msg.GetWorkspace().GetName() != "Acme Labs" {
		t.Fatalf("GetWorkspace owner = %+v err=%v", getResp, err)
	}
	slugResp, err := owner.client.GetWorkspaceBySlug(ctx, connect.NewRequest(&workspacev1.GetWorkspaceBySlugRequest{Slug: "acme-labs"}))
	if err != nil || slugResp.Msg.GetWorkspace().GetId() != workspaceID {
		t.Fatalf("GetWorkspaceBySlug owner = %+v err=%v", slugResp, err)
	}
	requireCode(t, func() error {
		_, err := outsider.client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: workspaceID}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsider.client.GetWorkspaceBySlug(ctx, connect.NewRequest(&workspacev1.GetWorkspaceBySlugRequest{Slug: "acme-labs"}))
		return err
	}(), connect.CodeNotFound)

	// List is membership-scoped.
	listResp, err := owner.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(listResp.Msg.GetItems()) != 1 {
		t.Fatalf("owner ListWorkspaces = %+v err=%v", listResp, err)
	}
	if item := listResp.Msg.GetItems()[0]; item.GetWorkspace().GetId() != workspaceID ||
		item.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER {
		t.Fatalf("owner membership item = %+v", item)
	}
	outsiderList, err := outsider.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(outsiderList.Msg.GetItems()) != 1 ||
		outsiderList.Msg.GetItems()[0].GetWorkspace().GetId() != otherResp.Msg.GetWorkspace().GetId() {
		t.Fatalf("outsider ListWorkspaces = %+v err=%v", outsiderList, err)
	}
	memberList, err := member.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(memberList.Msg.GetItems()) != 0 {
		t.Fatalf("member ListWorkspaces before add = %+v err=%v", memberList, err)
	}

	// Add member; the member now sees the workspace in List.
	addResp, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: workspaceID,
		UserId:      "member",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
	}))
	if err != nil || addResp.Msg.GetMember().GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER {
		t.Fatalf("AddWorkspaceMember = %+v err=%v", addResp, err)
	}
	memberList, err = member.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(memberList.Msg.GetItems()) != 1 ||
		memberList.Msg.GetItems()[0].GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER {
		t.Fatalf("member ListWorkspaces after add = %+v err=%v", memberList, err)
	}

	// Update requires Admin/Owner.
	_, err = member.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
		Id:   workspaceID,
		Name: strPtr("Member rename"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	updateResp, err := owner.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
		Id:          workspaceID,
		Name:        strPtr("Acme Updated"),
		Slug:        strPtr("acme-labs-2"),
		Description: &workspacev1.NullableString{},
		Avatar:      &workspacev1.NullableString{Value: strPtr("avatar-b")},
	}))
	if err != nil {
		t.Fatalf("UpdateWorkspace: %v", err)
	}
	updated := updateResp.Msg.GetWorkspace()
	if updated.GetName() != "Acme Updated" || updated.GetSlug() != "acme-labs-2" ||
		updated.GetDescription() != "" || updated.Description != nil || updated.GetAvatar() != "avatar-b" {
		t.Fatalf("updated workspace = %+v", updated)
	}
	// Slug conflict on update.
	_, err = owner.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
		Id:   workspaceID,
		Slug: strPtr("other-slug"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	// Missing workspace on update.
	_, err = owner.client.UpdateWorkspace(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceRequest{
		Id: "ws_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete boundary: non-member NotFound, non-owner member PermissionDenied.
	requireCode(t, func() error {
		_, err := outsider.client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{Id: workspaceID}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := member.client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{Id: workspaceID}))
		return err
	}(), connect.CodePermissionDenied)

	deleteResp, err := owner.client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{Id: workspaceID}))
	if err != nil || !deleteResp.Msg.GetDeleted() || deleteResp.Msg.GetWorkspaceId() != workspaceID {
		t.Fatalf("DeleteWorkspace = %+v err=%v", deleteResp, err)
	}
	// Hard delete cascades memberships, teams and team members.
	if got := countRows(t, "workspaces", "id = $1", workspaceID); got != 0 {
		t.Fatalf("workspace rows after delete = %d", got)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1", workspaceID); got != 0 {
		t.Fatalf("membership rows after delete = %d", got)
	}
	if got := countRows(t, "workspace_teams", "workspace_id = $1", workspaceID); got != 0 {
		t.Fatalf("team rows after delete = %d", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = $1", workspaceID); got != 0 {
		t.Fatalf("team member rows after delete = %d", got)
	}
	requireCode(t, func() error {
		_, err := owner.client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: workspaceID}))
		return err
	}(), connect.CodeNotFound)
}

func TestWorkspaceHandlerPGTransferOwnership(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "outsider"} {
		insertUser(t, id)
	}
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	admin := startWorkspaceServer(t, testDB, testActor(t, "admin", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	outsider := startWorkspaceServer(t, testDB, testActor(t, "outsider", ""))

	createResp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Transfer Co",
		Slug: "transfer-co",
	}))
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	workspaceID := createResp.Msg.GetWorkspace().GetId()
	for _, item := range []struct {
		userID string
		role   workspacev1.WorkspaceMemberRole
	}{
		{"admin", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN},
		{"member", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER},
	} {
		if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: workspaceID,
			UserId:      item.userID,
			Role:        item.role,
		})); err != nil {
			t.Fatalf("add %s: %v", item.userID, err)
		}
	}

	requireCode(t, func() error {
		_, err := member.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			WorkspaceId:           workspaceID,
			NewPrimaryOwnerUserId: "admin",
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := owner.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			WorkspaceId:           workspaceID,
			NewPrimaryOwnerUserId: "member",
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := owner.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			WorkspaceId:           workspaceID,
			NewPrimaryOwnerUserId: "outsider",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := owner.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			WorkspaceId:           workspaceID,
			NewPrimaryOwnerUserId: "owner",
		}))
		return err
	}(), connect.CodeInvalidArgument)

	transferResp, err := owner.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
		WorkspaceId:           workspaceID,
		NewPrimaryOwnerUserId: "admin",
	}))
	if err != nil {
		t.Fatalf("TransferWorkspaceOwnership: %v", err)
	}
	result := transferResp.Msg
	if result.GetWorkspaceId() != workspaceID || result.GetPreviousPrimaryOwnerUserId() != "owner" ||
		result.GetNewPrimaryOwnerUserId() != "admin" || result.GetUpdatedAt() == nil {
		t.Fatalf("transfer result = %+v", result)
	}
	getResp, err := admin.client.GetWorkspace(ctx, connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: workspaceID}))
	if err != nil || getResp.Msg.GetWorkspace().GetPrimaryOwnerId() != "admin" {
		t.Fatalf("workspace after transfer = %+v err=%v", getResp, err)
	}
	ownerList, err := owner.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(ownerList.Msg.GetItems()) != 1 ||
		ownerList.Msg.GetItems()[0].GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN {
		t.Fatalf("old owner list = %+v err=%v", ownerList, err)
	}
	adminList, err := admin.client.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(adminList.Msg.GetItems()) != 1 ||
		adminList.Msg.GetItems()[0].GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_OWNER {
		t.Fatalf("new owner list = %+v err=%v", adminList, err)
	}

	// Old owner lost transfer rights; new owner can transfer back to the admin.
	requireCode(t, func() error {
		_, err := owner.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
			WorkspaceId:           workspaceID,
			NewPrimaryOwnerUserId: "member",
		}))
		return err
	}(), connect.CodePermissionDenied)
	if _, err := admin.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
		WorkspaceId:           workspaceID,
		NewPrimaryOwnerUserId: "owner",
	})); err != nil {
		t.Fatalf("transfer back: %v", err)
	}
	if role, _, _ := queryMembership(t, workspaceID, "owner"); role != "owner" {
		t.Fatalf("owner role after transfer back = %q", role)
	}
	if role, _, _ := queryMembership(t, workspaceID, "admin"); role != "admin" {
		t.Fatalf("admin role after transfer back = %q", role)
	}
	_ = outsider
}
