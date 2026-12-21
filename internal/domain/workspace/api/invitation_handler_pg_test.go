package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
)

func TestWorkspaceHandlerPGInvitationLifecyclePermissionsAndIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member"} {
		insertUser(t, id)
	}
	insertUserWithEmail(t, "outsider", "outsider@example.com")
	insertUserWithEmail(t, "invitee", "invitee@example.com")
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	admin := startWorkspaceServer(t, testDB, testActor(t, "admin", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	outsider := startWorkspaceServer(t, testDB, testActor(t, "outsider", ""))
	invitee := startWorkspaceServer(t, testDB, testActor(t, "invitee", ""))

	ws1Resp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Invites One",
		Slug: "invites-one",
	}))
	if err != nil {
		t.Fatalf("create ws1: %v", err)
	}
	ws1 := ws1Resp.Msg.GetWorkspace().GetId()
	ws2Resp, err := outsider.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Invites Two",
		Slug: "invites-two",
	}))
	if err != nil {
		t.Fatalf("create ws2: %v", err)
	}
	ws2 := ws2Resp.Msg.GetWorkspace().GetId()
	for _, item := range []struct {
		userID string
		role   workspacev1.WorkspaceMemberRole
	}{
		{"admin", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN},
		{"member", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER},
	} {
		if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: ws1,
			UserId:      item.userID,
			Role:        item.role,
		})); err != nil {
			t.Fatalf("add workspace member %s: %v", item.userID, err)
		}
	}
	adminWS1 := startWorkspaceServer(t, testDB, testActor(t, "admin", ws1))
	outsiderWS2 := startWorkspaceServer(t, testDB, testActor(t, "outsider", ws2))

	requireCode(t, func() error {
		_, err := member.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodeNotFound)

	invite1Resp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: ws1,
		Email:       strPtr("invitee@example.com"),
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
	}))
	if err != nil {
		t.Fatalf("CreateWorkspaceInvitation explicit: %v", err)
	}
	invite1 := invite1Resp.Msg.GetInvitation()
	if invite1.GetId() == "" || invite1.GetWorkspaceId() != ws1 ||
		invite1.GetInviterId() != "owner" || invite1.GetEmail() != "invitee@example.com" ||
		invite1.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN ||
		len(invite1.GetToken()) != 32 ||
		invite1.GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING ||
		invite1.GetReusable() || invite1.GetExpiresAt() == nil ||
		invite1.GetCreatedAt() == nil || invite1.GetUpdatedAt() == nil {
		t.Fatalf("explicit invitation = %+v", invite1)
	}
	if !invite1.GetExpiresAt().AsTime().After(invite1.GetCreatedAt().AsTime()) {
		t.Fatalf("invitation expiry not after creation: %+v", invite1)
	}

	invite2Resp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: ws1,
	}))
	if err != nil {
		t.Fatalf("CreateWorkspaceInvitation default: %v", err)
	}
	invite2 := invite2Resp.Msg.GetInvitation()
	if invite2.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER ||
		invite2.Email != nil || invite2.GetReusable() ||
		invite2.GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
		t.Fatalf("default invitation = %+v", invite2)
	}

	pending, err := admin.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(pending.Msg.GetItems()) != 2 {
		t.Fatalf("ListWorkspacePendingInvitations = %+v err=%v", pending, err)
	}
	pendingIDs := map[string]bool{}
	for _, item := range pending.Msg.GetItems() {
		pendingIDs[item.GetId()] = true
		if item.GetReusable() || item.GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
			t.Fatalf("unexpected pending item = %+v", item)
		}
	}
	if !pendingIDs[invite1.GetId()] || !pendingIDs[invite2.GetId()] {
		t.Fatalf("pending ids = %#v", pendingIDs)
	}
	requireCode(t, func() error {
		_, err := member.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodeNotFound)

	link1Resp, err := admin.client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{
		WorkspaceId: ws1,
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER,
	}))
	if err != nil {
		t.Fatalf("CreateWorkspaceLinkInvitation no expiry: %v", err)
	}
	link1 := link1Resp.Msg.GetInvitation()
	if link1.GetReusable() != true || link1.Email != nil || link1.ExpiresAt != nil ||
		link1.GetInviterId() != "admin" ||
		link1.GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER ||
		len(link1.GetToken()) != 32 ||
		link1.GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
		t.Fatalf("link1 = %+v", link1)
	}
	futureTime := time.Now().Add(24 * time.Hour).Truncate(time.Millisecond)
	future := timestamppb.New(futureTime)
	link2Resp, err := owner.client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{
		WorkspaceId: ws1,
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
		ExpiresAt:   future,
	}))
	if err != nil {
		t.Fatalf("CreateWorkspaceLinkInvitation future expiry: %v", err)
	}
	link2 := link2Resp.Msg.GetInvitation()
	if !link2.GetReusable() || link2.GetExpiresAt() == nil ||
		!link2.GetExpiresAt().AsTime().Equal(futureTime) {
		t.Fatalf("link2 = %+v", link2)
	}
	expiredLinkResp, err := owner.client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{
		WorkspaceId: ws1,
		ExpiresAt:   timestamppb.New(time.Now().Add(-time.Hour)),
	}))
	if err != nil {
		t.Fatalf("CreateWorkspaceLinkInvitation past expiry: %v", err)
	}
	expiredLink := expiredLinkResp.Msg.GetInvitation()

	links, err := owner.client.ListWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspaceLinkInvitationsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(links.Msg.GetItems()) != 2 {
		t.Fatalf("ListWorkspaceLinkInvitations = %+v err=%v", links, err)
	}
	linkIDs := map[string]bool{}
	for _, item := range links.Msg.GetItems() {
		linkIDs[item.GetId()] = true
		if !item.GetReusable() ||
			item.GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
			t.Fatalf("unexpected live link = %+v", item)
		}
	}
	if !linkIDs[link1.GetId()] || !linkIDs[link2.GetId()] || linkIDs[expiredLink.GetId()] {
		t.Fatalf("live link ids = %#v", linkIDs)
	}
	countResp, err := owner.client.CountWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.CountWorkspaceLinkInvitationsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || countResp.Msg.GetCount() != 2 {
		t.Fatalf("CountWorkspaceLinkInvitations = %+v err=%v", countResp, err)
	}
	requireCode(t, func() error {
		_, err := member.client.ListWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspaceLinkInvitationsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := member.client.CountWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.CountWorkspaceLinkInvitationsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)

	found, err := invitee.client.FindWorkspaceInvitationByToken(ctx, connect.NewRequest(&workspacev1.FindWorkspaceInvitationByTokenRequest{
		Token: invite1.GetToken(),
	}))
	if err != nil || found.Msg.GetInvitation().GetId() != invite1.GetId() ||
		found.Msg.GetInvitation().GetEmail() != "invitee@example.com" {
		t.Fatalf("FindWorkspaceInvitationByToken = %+v err=%v", found, err)
	}
	requireCode(t, func() error {
		_, err := invitee.client.FindWorkspaceInvitationByToken(ctx, connect.NewRequest(&workspacev1.FindWorkspaceInvitationByTokenRequest{
			Token: "does-not-exist",
		}))
		return err
	}(), connect.CodeNotFound)

	// A different user cannot accept an email-addressed invitation.
	requireCode(t, func() error {
		_, err := outsider.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: invite1.GetToken(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'outsider'", ws1); got != 0 {
		t.Fatalf("non-target invitation accept leaked membership rows: %d", got)
	}

	accepted, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
		Token: invite1.GetToken(),
	}))
	if err != nil || accepted.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_ACCEPTED {
		t.Fatalf("AcceptWorkspaceInvitation single-use = %+v err=%v", accepted, err)
	}
	if role, deletedAt, config := queryMembership(t, ws1, "invitee"); role != "admin" || deletedAt.Valid || config != "{}" {
		t.Fatalf("accepted invitation membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	requireCode(t, func() error {
		_, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: invite1.GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	pendingAfterAccept, err := owner.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(pendingAfterAccept.Msg.GetItems()) != 1 ||
		pendingAfterAccept.Msg.GetItems()[0].GetId() != invite2.GetId() {
		t.Fatalf("pending after accept = %+v err=%v", pendingAfterAccept, err)
	}

	acceptedLink, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
		Token: link1.GetToken(),
	}))
	if err != nil || acceptedLink.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING ||
		!acceptedLink.Msg.GetInvitation().GetReusable() {
		t.Fatalf("AcceptWorkspaceInvitation link first = %+v err=%v", acceptedLink, err)
	}
	acceptedLinkAgain, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
		Token: link1.GetToken(),
	}))
	if err != nil || acceptedLinkAgain.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
		t.Fatalf("AcceptWorkspaceInvitation link second = %+v err=%v", acceptedLinkAgain, err)
	}
	if role, deletedAt, _ := queryMembership(t, ws1, "invitee"); role != "admin" || deletedAt.Valid {
		t.Fatalf("existing member reused by link accept changed role: role:%q deleted:%v", role, deletedAt)
	}

	requireCode(t, func() error {
		_, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: expiredLink.GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	expiredLinkAfter, err := invitee.client.FindWorkspaceInvitationByToken(ctx, connect.NewRequest(&workspacev1.FindWorkspaceInvitationByTokenRequest{
		Token: expiredLink.GetToken(),
	}))
	if err != nil || expiredLinkAfter.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
		t.Fatalf("expired link status mutated = %+v err=%v", expiredLinkAfter, err)
	}
	execSQL(t, `UPDATE workspace_invitations SET expires_at = now() - interval '1 hour' WHERE token = $1`, invite2.GetToken())
	requireCode(t, func() error {
		_, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: invite2.GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: "does-not-exist",
		}))
		return err
	}(), connect.CodeNotFound)

	invite3Resp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: ws1,
	}))
	if err != nil {
		t.Fatalf("create invite3: %v", err)
	}
	invite3 := invite3Resp.Msg.GetInvitation()
	requireCode(t, func() error {
		_, err := member.client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
			WorkspaceId: ws1,
			Id:          invite3.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	revoked, err := owner.client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
		WorkspaceId: ws1,
		Id:          invite3.GetId(),
	}))
	if err != nil || revoked.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_REVOKED {
		t.Fatalf("RevokeWorkspaceInvitation = %+v err=%v", revoked, err)
	}
	requireCode(t, func() error {
		_, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: invite3.GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := owner.client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
			WorkspaceId: ws1,
			Id:          "inv_missing",
		}))
		return err
	}(), connect.CodeNotFound)

	revokedLink, err := owner.client.RevokeWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceLinkInvitationRequest{
		WorkspaceId: ws1,
		Id:          link1.GetId(),
	}))
	if err != nil || !revokedLink.Msg.GetRevoked() {
		t.Fatalf("RevokeWorkspaceLinkInvitation = %+v err=%v", revokedLink, err)
	}
	revokedLinkAgain, err := owner.client.RevokeWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceLinkInvitationRequest{
		WorkspaceId: ws1,
		Id:          link1.GetId(),
	}))
	if err != nil || revokedLinkAgain.Msg.GetRevoked() {
		t.Fatalf("second RevokeWorkspaceLinkInvitation = %+v err=%v", revokedLinkAgain, err)
	}
	revokeSingleAsLink, err := owner.client.RevokeWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceLinkInvitationRequest{
		WorkspaceId: ws1,
		Id:          invite3.GetId(),
	}))
	if err != nil || revokeSingleAsLink.Msg.GetRevoked() {
		t.Fatalf("revoke single-use as link = %+v err=%v", revokeSingleAsLink, err)
	}
	countAfterRevoke, err := owner.client.CountWorkspaceLinkInvitations(ctx, connect.NewRequest(&workspacev1.CountWorkspaceLinkInvitationsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || countAfterRevoke.Msg.GetCount() != 1 {
		t.Fatalf("CountWorkspaceLinkInvitations after revoke = %+v err=%v", countAfterRevoke, err)
	}

	invite4Resp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: ws1,
	}))
	if err != nil {
		t.Fatalf("create invite4: %v", err)
	}
	invite4 := invite4Resp.Msg.GetInvitation()
	statusResp, err := owner.client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
		WorkspaceId: ws1,
		Id:          invite4.GetId(),
		Status:      workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_EXPIRED,
	}))
	if err != nil || statusResp.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_EXPIRED {
		t.Fatalf("UpdateWorkspaceInvitationStatus = %+v err=%v", statusResp, err)
	}
	requireCode(t, func() error {
		_, err := member.client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
			WorkspaceId: ws1,
			Id:          invite4.GetId(),
			Status:      workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_REVOKED,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := owner.client.UpdateWorkspaceInvitationStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceInvitationStatusRequest{
			WorkspaceId: ws1,
			Id:          "inv_missing",
			Status:      workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_REVOKED,
		}))
		return err
	}(), connect.CodeNotFound)

	ws2InviteResp, err := outsider.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: ws2,
	}))
	if err != nil {
		t.Fatalf("create ws2 invite: %v", err)
	}
	ws2Invite := ws2InviteResp.Msg.GetInvitation()
	requireCode(t, func() error {
		_, err := owner.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
			WorkspaceId: ws2,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := adminWS1.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{
			WorkspaceId: ws2,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := adminWS1.client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
			WorkspaceId: ws2,
			Id:          ws2Invite.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)

	scopedCreate, err := adminWS1.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{}))
	if err != nil || scopedCreate.Msg.GetInvitation().GetWorkspaceId() != ws1 {
		t.Fatalf("scoped CreateWorkspaceInvitation = %+v err=%v", scopedCreate, err)
	}
	scopedList, err := adminWS1.client.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{}))
	if err != nil || len(scopedList.Msg.GetItems()) == 0 {
		t.Fatalf("scoped ListWorkspacePendingInvitations = %+v err=%v", scopedList, err)
	}
	for _, item := range scopedList.Msg.GetItems() {
		if item.GetWorkspaceId() != ws1 {
			t.Fatalf("scoped pending invitation leaked another workspace: %+v", item)
		}
	}

	forged := workspacev1connect.NewWorkspaceServiceClient(adminWS1.h2c, adminWS1.url, withRequestHeaders(map[string]string{
		"X-User-Id":      "outsider",
		"X-Workspace-Id": ws2,
	}))
	forgedList, err := forged.ListWorkspacePendingInvitations(ctx, connect.NewRequest(&workspacev1.ListWorkspacePendingInvitationsRequest{}))
	if err != nil || len(forgedList.Msg.GetItems()) == 0 {
		t.Fatalf("forged header ListWorkspacePendingInvitations = %+v err=%v", forgedList, err)
	}
	for _, item := range forgedList.Msg.GetItems() {
		if item.GetWorkspaceId() != ws1 {
			t.Fatalf("forged header leaked another workspace: %+v", item)
		}
	}
}
